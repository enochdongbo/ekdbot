package httpapi

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strings"
	"unicode/utf8"

	"ekdbot/control-plane/internal/auth"
	"ekdbot/control-plane/internal/task"
)

const maxRequestBody = 1 << 20

type problem struct {
	Type      string `json:"type"`
	Title     string `json:"title"`
	Status    int    `json:"status"`
	Detail    string `json:"detail"`
	Instance  string `json:"instance"`
	RequestID string `json:"request_id"`
}

func (s *Server) createTask(w http.ResponseWriter, r *http.Request) {
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		writeProblem(w, r, http.StatusUnsupportedMediaType, "Unsupported Media Type", "Content-Type must be application/json.", requestIDFromContext(r.Context()))
		return
	}
	input, status, err := decodeCreateTask(w, r)
	if err != nil {
		detail := "The request body is invalid."
		title := "Bad Request"
		if status == http.StatusRequestEntityTooLarge {
			title = "Content Too Large"
			detail = "The request body exceeds the allowed size."
		} else if errors.Is(err, errInvalidTask) {
			detail = err.Error()
		}
		writeProblem(w, r, status, title, detail, requestIDFromContext(r.Context()))
		return
	}

	idempotencyKey := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if !validIdempotencyKey(idempotencyKey) {
		writeProblem(w, r, http.StatusBadRequest, "Bad Request", "Idempotency-Key must contain 1-128 letters, digits, or . _ : - characters.", requestIDFromContext(r.Context()))
		return
	}
	principal, ok := auth.PrincipalFromContext(r.Context())
	if !ok {
		writeProblem(w, r, http.StatusUnauthorized, "Unauthorized", "A valid session or bearer token is required.", requestIDFromContext(r.Context()))
		return
	}
	canonical, err := json.Marshal(input)
	if err != nil {
		s.storageError(w, r, "hash_task_request", err)
		return
	}
	requestHash := sha256.Sum256(canonical)
	item, replayed, err := s.repository.Create(
		r.Context(),
		principal.TenantID,
		principal.ActorID,
		requestIDFromContext(r.Context()),
		idempotencyKey,
		input,
		requestHash,
	)
	if errors.Is(err, task.ErrIdempotencyConflict) {
		writeProblem(w, r, http.StatusConflict, "Conflict", "The Idempotency-Key was already used with different task content.", requestIDFromContext(r.Context()))
		return
	}
	if err != nil {
		s.storageError(w, r, "create_task", err)
		return
	}

	statusCode := http.StatusCreated
	if replayed {
		statusCode = http.StatusOK
		w.Header().Set("Idempotency-Replayed", "true")
	}
	w.Header().Set("Location", "/v1/tasks/"+url.PathEscape(item.ID))
	writeJSON(w, statusCode, map[string]task.Task{"task": item})
}

func (s *Server) listTasks(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	for key := range query {
		if key != "limit" && key != "cursor" {
			writeProblem(w, r, http.StatusBadRequest, "Bad Request", "Only limit and cursor query parameters are supported.", requestIDFromContext(r.Context()))
			return
		}
	}
	if values, exists := query["limit"]; exists && (len(values) != 1 || values[0] == "") {
		writeProblem(w, r, http.StatusBadRequest, "Bad Request", "limit must be supplied at most once and must not be empty.", requestIDFromContext(r.Context()))
		return
	}
	if values, exists := query["cursor"]; exists && (len(values) != 1 || values[0] == "") {
		writeProblem(w, r, http.StatusBadRequest, "Bad Request", "cursor must be supplied once and must not be empty.", requestIDFromContext(r.Context()))
		return
	}
	limit, err := parseLimit(query.Get("limit"))
	if err != nil {
		writeProblem(w, r, http.StatusBadRequest, "Bad Request", err.Error(), requestIDFromContext(r.Context()))
		return
	}
	cursor, err := task.DecodeCursor(query.Get("cursor"))
	if err != nil {
		writeProblem(w, r, http.StatusBadRequest, "Bad Request", "The pagination cursor is invalid.", requestIDFromContext(r.Context()))
		return
	}
	principal, ok := auth.PrincipalFromContext(r.Context())
	if !ok {
		writeProblem(w, r, http.StatusUnauthorized, "Unauthorized", "A valid session or bearer token is required.", requestIDFromContext(r.Context()))
		return
	}
	items, err := s.repository.List(r.Context(), principal.TenantID, cursor, limit+1)
	if err != nil {
		s.storageError(w, r, "list_tasks", err)
		return
	}

	var nextCursor string
	if len(items) > limit {
		items = items[:limit]
		last := items[len(items)-1]
		nextCursor, err = task.EncodeCursor(task.Cursor{CreatedAt: last.CreatedAt, ID: last.ID})
		if err != nil {
			s.storageError(w, r, "encode_cursor", err)
			return
		}
	}
	if items == nil {
		items = []task.Task{}
	}
	writeJSON(w, http.StatusOK, struct {
		Tasks      []task.Task `json:"tasks"`
		NextCursor string      `json:"next_cursor,omitempty"`
	}{Tasks: items, NextCursor: nextCursor})
}

func (s *Server) notFound(w http.ResponseWriter, r *http.Request) {
	writeProblem(w, r, http.StatusNotFound, "Not Found", "The requested resource does not exist.", requestIDFromContext(r.Context()))
}

func (s *Server) storageError(w http.ResponseWriter, r *http.Request, operation string, err error) {
	s.logger.Error("task API operation failed",
		"request_id", requestIDFromContext(r.Context()),
		"operation", operation,
		"error", err,
	)
	writeProblem(w, r, http.StatusInternalServerError, "Internal Server Error", "The request could not be completed.", requestIDFromContext(r.Context()))
}

func decodeCreateTask(w http.ResponseWriter, r *http.Request) (task.CreateInput, int, error) {
	r.Body = http.MaxBytesReader(w, r.Body, maxRequestBody)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	var input task.CreateInput
	if err := decoder.Decode(&input); err != nil {
		var maxBytesError *http.MaxBytesError
		if errors.As(err, &maxBytesError) {
			return task.CreateInput{}, http.StatusRequestEntityTooLarge, err
		}
		return task.CreateInput{}, http.StatusBadRequest, err
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		return task.CreateInput{}, http.StatusBadRequest, fmt.Errorf("request must contain one JSON object")
	}

	input.Title = strings.TrimSpace(input.Title)
	input.Description = strings.TrimSpace(input.Description)
	if input.Title == "" || !utf8.ValidString(input.Title) || utf8.RuneCountInString(input.Title) > 160 {
		return task.CreateInput{}, http.StatusBadRequest, fmt.Errorf("%w: title must contain 1-160 characters", errInvalidTask)
	}
	if !utf8.ValidString(input.Description) || utf8.RuneCountInString(input.Description) > 20000 {
		return task.CreateInput{}, http.StatusBadRequest, fmt.Errorf("%w: description must not exceed 20000 characters", errInvalidTask)
	}
	return input, http.StatusOK, nil
}

var errInvalidTask = errors.New("invalid task")

func validIdempotencyKey(value string) bool {
	if len(value) < 1 || len(value) > 128 {
		return false
	}
	for _, char := range value {
		if !(char >= 'a' && char <= 'z') &&
			!(char >= 'A' && char <= 'Z') &&
			!(char >= '0' && char <= '9') &&
			!strings.ContainsRune("._:-", char) {
			return false
		}
	}
	return true
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func writeProblem(w http.ResponseWriter, r *http.Request, status int, title, detail, requestID string) {
	response := problem{
		Type:      "about:blank",
		Title:     title,
		Status:    status,
		Detail:    detail,
		Instance:  r.URL.Path,
		RequestID: requestID,
	}
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(response)
}
