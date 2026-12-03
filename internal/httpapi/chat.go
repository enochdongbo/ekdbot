package httpapi

import (
	"crypto/sha256"
	"encoding/base64"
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
	"ekdbot/control-plane/internal/chat"
	"ekdbot/control-plane/internal/ident"
	"ekdbot/control-plane/internal/task"
)

const maxChatRequestBody = 3 << 20

type createChatMessageRequest struct {
	ConversationID string `json:"conversation_id,omitempty"`
	Content        string `json:"content,omitempty"`
	AudioBase64    string `json:"audio_base64,omitempty"`
}

func (s *Server) createChatMessage(w http.ResponseWriter, r *http.Request) {
	if s.chatRepository == nil {
		writeProblem(w, r, http.StatusServiceUnavailable, "Service Unavailable", "Chat is not configured.", requestIDFromContext(r.Context()))
		return
	}
	if r.Method != http.MethodPost {
		methodNotAllowed(w, r, http.MethodPost)
		return
	}
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		writeProblem(w, r, http.StatusUnsupportedMediaType, "Unsupported Media Type", "Content-Type must be application/json.", requestIDFromContext(r.Context()))
		return
	}
	input, status, err := decodeCreateChatMessage(w, r)
	if err != nil {
		title, detail := "Bad Request", "The chat message is invalid."
		if status == http.StatusRequestEntityTooLarge {
			title, detail = "Content Too Large", "The request body exceeds the allowed size."
		} else if errors.Is(err, errInvalidChatMessage) {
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
		s.storageError(w, r, "hash_chat_message", err)
		return
	}
	requestHash := sha256.Sum256(canonical)
	conversation, message, replayed, err := s.chatRepository.CreateMessage(
		r.Context(),
		principal.TenantID,
		principal.ActorID,
		requestIDFromContext(r.Context()),
		idempotencyKey,
		input,
		requestHash,
	)
	if errors.Is(err, chat.ErrIdempotencyConflict) {
		writeProblem(w, r, http.StatusConflict, "Conflict", "The Idempotency-Key was already used with different chat content.", requestIDFromContext(r.Context()))
		return
	}
	if errors.Is(err, chat.ErrNotFound) {
		writeProblem(w, r, http.StatusNotFound, "Not Found", "The conversation does not exist.", requestIDFromContext(r.Context()))
		return
	}
	if errors.Is(err, chat.ErrAgentQueueFull) {
		writeProblem(w, r, http.StatusTooManyRequests, "Too Many Requests",
			fmt.Sprintf("The agent queue is full; at most %d requests may be pending or running for this workspace.", chat.MaxPendingAgentJobs),
			requestIDFromContext(r.Context()))
		return
	}
	if err != nil {
		s.storageError(w, r, "create_chat_message", err)
		return
	}

	statusCode := http.StatusCreated
	if replayed {
		statusCode = http.StatusOK
		w.Header().Set("Idempotency-Replayed", "true")
	}
	w.Header().Set("Location", "/v1/chat/conversations/"+url.PathEscape(conversation.ID))
	writeJSON(w, statusCode, map[string]any{"conversation": conversation, "message": message})
}

func (s *Server) chatConversations(w http.ResponseWriter, r *http.Request) {
	if s.chatRepository == nil {
		writeProblem(w, r, http.StatusServiceUnavailable, "Service Unavailable", "Chat is not configured.", requestIDFromContext(r.Context()))
		return
	}
	if r.Method != http.MethodGet {
		methodNotAllowed(w, r, http.MethodGet)
		return
	}
	query := r.URL.Query()
	for key := range query {
		if key != "limit" && key != "cursor" {
			writeProblem(w, r, http.StatusBadRequest, "Bad Request", "Only limit and cursor query parameters are supported.", requestIDFromContext(r.Context()))
			return
		}
	}
	limit, cursor, ok := s.chatPageQuery(w, r)
	if !ok {
		return
	}
	principal, ok := auth.PrincipalFromContext(r.Context())
	if !ok {
		writeProblem(w, r, http.StatusUnauthorized, "Unauthorized", "A valid session or bearer token is required.", requestIDFromContext(r.Context()))
		return
	}
	items, err := s.chatRepository.ListConversations(r.Context(), principal.TenantID, cursor, limit+1)
	if err != nil {
		s.storageError(w, r, "list_chat_conversations", err)
		return
	}
	nextCursor := ""
	if len(items) > limit {
		items = items[:limit]
		last := items[len(items)-1]
		nextCursor, err = task.EncodeCursor(task.Cursor{CreatedAt: last.UpdatedAt, ID: last.ID})
		if err != nil {
			s.storageError(w, r, "encode_chat_cursor", err)
			return
		}
	}
	if items == nil {
		items = []chat.Conversation{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"conversations": items, "next_cursor": nextCursor})
}

func (s *Server) chatConversation(w http.ResponseWriter, r *http.Request) {
	if s.chatRepository == nil {
		writeProblem(w, r, http.StatusServiceUnavailable, "Service Unavailable", "Chat is not configured.", requestIDFromContext(r.Context()))
		return
	}
	path := strings.Trim(strings.TrimPrefix(r.URL.Path, "/v1/chat/conversations/"), "/")
	parts := strings.Split(path, "/")
	if len(parts) == 0 || !ident.IsUUID(parts[0]) {
		writeProblem(w, r, http.StatusBadRequest, "Bad Request", "The conversation ID must be a UUID.", requestIDFromContext(r.Context()))
		return
	}
	if len(parts) == 1 {
		if r.Method != http.MethodGet {
			methodNotAllowed(w, r, http.MethodGet)
			return
		}
		principal, ok := auth.PrincipalFromContext(r.Context())
		if !ok {
			writeProblem(w, r, http.StatusUnauthorized, "Unauthorized", "A valid session or bearer token is required.", requestIDFromContext(r.Context()))
			return
		}
		conversation, err := s.chatRepository.GetConversation(r.Context(), principal.TenantID, parts[0])
		if errors.Is(err, chat.ErrNotFound) {
			writeProblem(w, r, http.StatusNotFound, "Not Found", "The conversation does not exist.", requestIDFromContext(r.Context()))
			return
		}
		if err != nil {
			s.storageError(w, r, "get_chat_conversation", err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]chat.Conversation{"conversation": conversation})
		return
	}
	if len(parts) != 2 || parts[1] != "messages" {
		writeProblem(w, r, http.StatusNotFound, "Not Found", "The requested resource does not exist.", requestIDFromContext(r.Context()))
		return
	}
	if r.Method != http.MethodGet {
		methodNotAllowed(w, r, http.MethodGet)
		return
	}
	query := r.URL.Query()
	for key := range query {
		if key != "limit" && key != "cursor" {
			writeProblem(w, r, http.StatusBadRequest, "Bad Request", "Only limit and cursor query parameters are supported.", requestIDFromContext(r.Context()))
			return
		}
	}
	limit, cursor, ok := s.chatPageQuery(w, r)
	if !ok {
		return
	}
	principal, ok := auth.PrincipalFromContext(r.Context())
	if !ok {
		writeProblem(w, r, http.StatusUnauthorized, "Unauthorized", "A valid session or bearer token is required.", requestIDFromContext(r.Context()))
		return
	}
	if _, err := s.chatRepository.GetConversation(r.Context(), principal.TenantID, parts[0]); errors.Is(err, chat.ErrNotFound) {
		writeProblem(w, r, http.StatusNotFound, "Not Found", "The conversation does not exist.", requestIDFromContext(r.Context()))
		return
	} else if err != nil {
		s.storageError(w, r, "get_chat_conversation", err)
		return
	}
	messages, err := s.chatRepository.ListMessages(r.Context(), principal.TenantID, parts[0], cursor, limit+1)
	if err != nil {
		s.storageError(w, r, "list_chat_messages", err)
		return
	}
	nextCursor := ""
	if len(messages) > limit {
		messages = messages[:limit]
		oldest := messages[0]
		nextCursor, err = task.EncodeCursor(task.Cursor{CreatedAt: oldest.CreatedAt, ID: oldest.ID})
		if err != nil {
			s.storageError(w, r, "encode_chat_cursor", err)
			return
		}
	}
	if messages == nil {
		messages = []chat.Message{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"messages": messages, "next_cursor": nextCursor})
}

func (s *Server) chatPageQuery(w http.ResponseWriter, r *http.Request) (int, *task.Cursor, bool) {
	query := r.URL.Query()
	if values, exists := query["limit"]; exists && (len(values) != 1 || values[0] == "") {
		writeProblem(w, r, http.StatusBadRequest, "Bad Request", "limit must be supplied at most once and must not be empty.", requestIDFromContext(r.Context()))
		return 0, nil, false
	}
	if values, exists := query["cursor"]; exists && (len(values) != 1 || values[0] == "") {
		writeProblem(w, r, http.StatusBadRequest, "Bad Request", "cursor must be supplied once and must not be empty.", requestIDFromContext(r.Context()))
		return 0, nil, false
	}
	limit, err := parseLimit(query.Get("limit"))
	if err != nil {
		writeProblem(w, r, http.StatusBadRequest, "Bad Request", err.Error(), requestIDFromContext(r.Context()))
		return 0, nil, false
	}
	cursor, err := task.DecodeCursor(query.Get("cursor"))
	if err != nil {
		writeProblem(w, r, http.StatusBadRequest, "Bad Request", "The pagination cursor is invalid.", requestIDFromContext(r.Context()))
		return 0, nil, false
	}
	return limit, cursor, true
}

func decodeCreateChatMessage(w http.ResponseWriter, r *http.Request) (chat.CreateInput, int, error) {
	r.Body = http.MaxBytesReader(w, r.Body, maxChatRequestBody)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	var request createChatMessageRequest
	if err := decoder.Decode(&request); err != nil {
		var maxBytesError *http.MaxBytesError
		if errors.As(err, &maxBytesError) {
			return chat.CreateInput{}, http.StatusRequestEntityTooLarge, err
		}
		return chat.CreateInput{}, http.StatusBadRequest, err
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		return chat.CreateInput{}, http.StatusBadRequest, fmt.Errorf("request must contain one JSON object")
	}

	request.ConversationID = strings.TrimSpace(request.ConversationID)
	if request.ConversationID != "" && !ident.IsUUID(request.ConversationID) {
		return chat.CreateInput{}, http.StatusBadRequest, fmt.Errorf("%w: conversation_id must be a UUID", errInvalidChatMessage)
	}
	request.Content = strings.TrimSpace(request.Content)
	request.AudioBase64 = strings.TrimSpace(request.AudioBase64)
	hasContent := request.Content != ""
	hasAudio := request.AudioBase64 != ""
	if hasContent == hasAudio {
		return chat.CreateInput{}, http.StatusBadRequest, fmt.Errorf("%w: provide either content or audio_base64", errInvalidChatMessage)
	}
	input := chat.CreateInput{ConversationID: request.ConversationID, Content: request.Content}
	if hasContent {
		if !utf8.ValidString(request.Content) || strings.ContainsRune(request.Content, '\x00') ||
			utf8.RuneCountInString(request.Content) > chat.MaxMessageCharacters {
			return chat.CreateInput{}, http.StatusBadRequest, fmt.Errorf(
				"%w: content must contain 1-%d valid characters and cannot contain NUL",
				errInvalidChatMessage,
				chat.MaxMessageCharacters,
			)
		}
		return input, http.StatusOK, nil
	}
	audio, err := base64.StdEncoding.DecodeString(request.AudioBase64)
	if err != nil {
		return chat.CreateInput{}, http.StatusBadRequest, fmt.Errorf("%w: audio_base64 must be valid base64", errInvalidChatMessage)
	}
	if len(audio) < 44 || len(audio) > chat.MaxAudioBytes {
		return chat.CreateInput{}, http.StatusBadRequest, fmt.Errorf("%w: audio must be a WAV file no larger than %d bytes", errInvalidChatMessage, chat.MaxAudioBytes)
	}
	if string(audio[:4]) != "RIFF" || string(audio[8:12]) != "WAVE" {
		return chat.CreateInput{}, http.StatusBadRequest, fmt.Errorf("%w: audio_base64 must contain a WAV file", errInvalidChatMessage)
	}
	input.Audio = audio
	return input, http.StatusOK, nil
}

var errInvalidChatMessage = errors.New("invalid chat message")
