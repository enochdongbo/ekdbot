package httpapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"ekdbot/control-plane/internal/auth"
	"ekdbot/control-plane/internal/chat"
	"ekdbot/control-plane/internal/ident"
)

const maxWorkerRequestBody = 64 << 10
const workerLease = 6 * time.Minute

type workerClaimRequest struct {
	WorkerID string `json:"worker_id"`
}

type workerCompleteRequest struct {
	WorkerID string `json:"worker_id"`
	Output   string `json:"output"`
}

type workerFailRequest struct {
	WorkerID string `json:"worker_id"`
	Code     string `json:"code"`
}

func (s *Server) workerOperations(w http.ResponseWriter, r *http.Request) {
	if s.chatRepository == nil {
		writeProblem(w, r, http.StatusServiceUnavailable, "Service Unavailable", "Worker jobs are not configured.", requestIDFromContext(r.Context()))
		return
	}
	if r.Method != http.MethodPost {
		methodNotAllowed(w, r, http.MethodPost)
		return
	}
	parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	if len(parts) < 5 || parts[0] != "v1" || parts[1] != "worker" || parts[3] != "jobs" {
		writeProblem(w, r, http.StatusNotFound, "Not Found", "The requested resource does not exist.", requestIDFromContext(r.Context()))
		return
	}
	kind := parts[2]
	if kind != chat.KindAgent && kind != chat.KindSpeech {
		writeProblem(w, r, http.StatusNotFound, "Not Found", "The requested resource does not exist.", requestIDFromContext(r.Context()))
		return
	}
	token := s.workerToken(kind)
	if token == "" {
		writeProblem(w, r, http.StatusServiceUnavailable, "Service Unavailable", "This worker role is not configured.", requestIDFromContext(r.Context()))
		return
	}
	if !auth.ValidateBearer(r.Header.Get("Authorization"), token) {
		w.Header().Set("WWW-Authenticate", "Bearer")
		writeProblem(w, r, http.StatusUnauthorized, "Unauthorized", "A valid worker credential is required.", requestIDFromContext(r.Context()))
		return
	}
	if len(parts) == 5 && parts[4] == "claim" {
		s.claimWorkerJob(w, r, kind)
		return
	}
	if len(parts) != 6 || !ident.IsUUID(parts[4]) {
		writeProblem(w, r, http.StatusNotFound, "Not Found", "The requested worker job does not exist.", requestIDFromContext(r.Context()))
		return
	}
	switch parts[5] {
	case "complete":
		s.completeWorkerJob(w, r, kind, parts[4])
	case "fail":
		s.failWorkerJob(w, r, kind, parts[4])
	default:
		writeProblem(w, r, http.StatusNotFound, "Not Found", "The requested resource does not exist.", requestIDFromContext(r.Context()))
	}
}

func (s *Server) workerToken(kind string) string {
	switch kind {
	case chat.KindAgent:
		return s.agentWorkerToken
	case chat.KindSpeech:
		return s.speechWorkerToken
	default:
		return ""
	}
}

func (s *Server) claimWorkerJob(w http.ResponseWriter, r *http.Request, kind string) {
	var request workerClaimRequest
	if !decodeWorkerJSON(w, r, &request) {
		return
	}
	request.WorkerID = strings.TrimSpace(request.WorkerID)
	if !validIdempotencyKey(request.WorkerID) || len(request.WorkerID) > 64 {
		writeProblem(w, r, http.StatusBadRequest, "Bad Request", "worker_id must contain 1-64 letters, digits, or . _ : - characters.", requestIDFromContext(r.Context()))
		return
	}
	job, found, err := s.chatRepository.ClaimJob(r.Context(), s.principal.TenantID, request.WorkerID, kind, workerLease)
	if err != nil {
		s.storageError(w, r, "claim_worker_job", err)
		return
	}
	if !found {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	writeJSON(w, http.StatusOK, map[string]chat.Job{"job": job})
}

func (s *Server) completeWorkerJob(w http.ResponseWriter, r *http.Request, kind, jobID string) {
	var request workerCompleteRequest
	if !decodeWorkerJSON(w, r, &request) {
		return
	}
	request.WorkerID = strings.TrimSpace(request.WorkerID)
	request.Output = strings.TrimSpace(request.Output)
	if !validIdempotencyKey(request.WorkerID) || len(request.WorkerID) > 64 {
		writeProblem(w, r, http.StatusBadRequest, "Bad Request", "worker_id must contain 1-64 letters, digits, or . _ : - characters.", requestIDFromContext(r.Context()))
		return
	}
	if !utf8.ValidString(request.Output) || strings.ContainsRune(request.Output, '\x00') ||
		request.Output == "" || utf8.RuneCountInString(request.Output) > chat.MaxMessageCharacters {
		writeProblem(w, r, http.StatusBadRequest, "Bad Request",
			fmt.Sprintf("output must contain 1-%d valid characters and cannot contain NUL.", chat.MaxMessageCharacters),
			requestIDFromContext(r.Context()))
		return
	}
	err := s.chatRepository.CompleteJob(r.Context(), s.principal.TenantID, request.WorkerID, kind, jobID, request.Output)
	if s.writeWorkerRepositoryError(w, r, "complete_worker_job", err) {
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) failWorkerJob(w http.ResponseWriter, r *http.Request, kind, jobID string) {
	var request workerFailRequest
	if !decodeWorkerJSON(w, r, &request) {
		return
	}
	request.WorkerID = strings.TrimSpace(request.WorkerID)
	request.Code = strings.TrimSpace(request.Code)
	if !validIdempotencyKey(request.WorkerID) || len(request.WorkerID) > 64 {
		writeProblem(w, r, http.StatusBadRequest, "Bad Request", "worker_id must contain 1-64 letters, digits, or . _ : - characters.", requestIDFromContext(r.Context()))
		return
	}
	if !validIdempotencyKey(request.Code) || len(request.Code) > 64 {
		writeProblem(w, r, http.StatusBadRequest, "Bad Request", "code must contain 1-64 letters, digits, or . _ : - characters.", requestIDFromContext(r.Context()))
		return
	}
	err := s.chatRepository.FailJob(r.Context(), s.principal.TenantID, request.WorkerID, kind, jobID)
	if s.writeWorkerRepositoryError(w, r, "fail_worker_job", err) {
		return
	}
	s.logger.Warn("chat worker job failed",
		"request_id", requestIDFromContext(r.Context()),
		"job_id", jobID,
		"worker_id", request.WorkerID,
		"kind", kind,
		"code", request.Code,
	)
	w.WriteHeader(http.StatusNoContent)
}

func decodeWorkerJSON(w http.ResponseWriter, r *http.Request, target any) bool {
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		writeProblem(w, r, http.StatusUnsupportedMediaType, "Unsupported Media Type", "Content-Type must be application/json.", requestIDFromContext(r.Context()))
		return false
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxWorkerRequestBody)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		var maxBytesError *http.MaxBytesError
		if errors.As(err, &maxBytesError) {
			writeProblem(w, r, http.StatusRequestEntityTooLarge, "Content Too Large", "The request body exceeds the allowed size.", requestIDFromContext(r.Context()))
			return false
		}
		writeProblem(w, r, http.StatusBadRequest, "Bad Request", "The worker request body is invalid.", requestIDFromContext(r.Context()))
		return false
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		writeProblem(w, r, http.StatusBadRequest, "Bad Request", "The request must contain one JSON object.", requestIDFromContext(r.Context()))
		return false
	}
	return true
}

func (s *Server) writeWorkerRepositoryError(w http.ResponseWriter, r *http.Request, operation string, err error) bool {
	if err == nil {
		return false
	}
	switch {
	case errors.Is(err, chat.ErrNotFound):
		writeProblem(w, r, http.StatusNotFound, "Not Found", "The worker job does not exist.", requestIDFromContext(r.Context()))
	case errors.Is(err, chat.ErrJobConflict):
		writeProblem(w, r, http.StatusConflict, "Conflict", "The job is not currently leased to this worker.", requestIDFromContext(r.Context()))
	default:
		s.storageError(w, r, operation, err)
	}
	return true
}
