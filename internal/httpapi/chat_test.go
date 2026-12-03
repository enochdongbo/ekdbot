package httpapi

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"ekdbot/control-plane/internal/auth"
	"ekdbot/control-plane/internal/chat"
	"ekdbot/control-plane/internal/task"
)

func TestCreateChatMessageStoresTypedMessageAndSupportsIdempotency(t *testing.T) {
	repository := &testChatRepository{}
	server := newChatTestServer(repository)
	request := httptest.NewRequest(http.MethodPost, "/v1/chat/messages", strings.NewReader(`{"content":"Help me review this Go function."}`))
	request.Header.Set("Authorization", "Bearer "+testToken)
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Idempotency-Key", "chat-message-1")
	response := httptest.NewRecorder()
	server.ServeHTTP(response, request)

	if response.Code != http.StatusCreated {
		t.Fatalf("create message status = %d, body=%s", response.Code, response.Body)
	}
	if repository.createCalls != 1 || repository.input.Content != "Help me review this Go function." {
		t.Fatalf("repository create input = %+v, calls=%d", repository.input, repository.createCalls)
	}
	var result struct {
		Conversation chat.Conversation `json:"conversation"`
		Message      chat.Message      `json:"message"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.Conversation.ID != repository.conversation.ID || result.Message.Status != chat.StatusPending {
		t.Fatalf("unexpected chat response: %+v", result)
	}
}

func TestCreateChatMessageRejectsNULBeforePersistence(t *testing.T) {
	repository := &testChatRepository{}
	server := newChatTestServer(repository)
	request := httptest.NewRequest(http.MethodPost, "/v1/chat/messages", strings.NewReader(`{"content":"unsafe\u0000text"}`))
	request.Header.Set("Authorization", "Bearer "+testToken)
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Idempotency-Key", "chat-message-nul")
	response := httptest.NewRecorder()
	server.ServeHTTP(response, request)

	if response.Code != http.StatusBadRequest || repository.createCalls != 0 {
		t.Fatalf("NUL message status/calls = %d/%d, body=%s", response.Code, repository.createCalls, response.Body)
	}
}

func TestCreateChatMessageReportsFullAgentQueue(t *testing.T) {
	repository := &testChatRepository{createErr: chat.ErrAgentQueueFull}
	server := newChatTestServer(repository)
	request := httptest.NewRequest(http.MethodPost, "/v1/chat/messages", strings.NewReader(`{"content":"Run a background analysis."}`))
	request.Header.Set("Authorization", "Bearer "+testToken)
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Idempotency-Key", "chat-message-queue-full")
	response := httptest.NewRecorder()
	server.ServeHTTP(response, request)

	if response.Code != http.StatusTooManyRequests || !strings.Contains(response.Body.String(), "at most 8") {
		t.Fatalf("full queue status/body = %d/%s", response.Code, response.Body)
	}
}

func TestCreateVoiceMessageAcceptsOnlyBoundedWAVInput(t *testing.T) {
	repository := &testChatRepository{}
	server := newChatTestServer(repository)
	audio := make([]byte, 44)
	copy(audio[:4], "RIFF")
	copy(audio[8:12], "WAVE")
	body, err := json.Marshal(map[string]string{"audio_base64": base64.StdEncoding.EncodeToString(audio)})
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPost, "/v1/chat/messages", strings.NewReader(string(body)))
	request.Header.Set("Authorization", "Bearer "+testToken)
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Idempotency-Key", "voice-message-1")
	response := httptest.NewRecorder()
	server.ServeHTTP(response, request)
	if response.Code != http.StatusCreated || len(repository.input.Audio) != len(audio) {
		t.Fatalf("voice message status/input = %d/%d, body=%s", response.Code, len(repository.input.Audio), response.Body)
	}

	request = httptest.NewRequest(http.MethodPost, "/v1/chat/messages", strings.NewReader(`{"audio_base64":"bm90LXJpZmY="}`))
	request.Header.Set("Authorization", "Bearer "+testToken)
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Idempotency-Key", "voice-message-2")
	response = httptest.NewRecorder()
	server.ServeHTTP(response, request)
	if response.Code != http.StatusBadRequest {
		t.Fatalf("invalid WAV status = %d, body=%s", response.Code, response.Body)
	}
}

func TestWorkerTokensAreRoleScopedAndClaimJobs(t *testing.T) {
	repository := &testChatRepository{
		claimFound: true,
		job: chat.Job{
			ID:             "00000000-0000-4000-8000-000000000001",
			ConversationID: "00000000-0000-4000-8000-000000000002",
			Kind:           chat.KindSpeech,
		},
	}
	server := newChatTestServer(repository)

	wrongRole := httptest.NewRequest(http.MethodPost, "/v1/worker/speech/jobs/claim", strings.NewReader(`{"worker_id":"spark-whisper"}`))
	wrongRole.Header.Set("Authorization", "Bearer "+strings.Repeat("a", 32))
	wrongRole.Header.Set("Content-Type", "application/json")
	wrongRoleResponse := httptest.NewRecorder()
	server.ServeHTTP(wrongRoleResponse, wrongRole)
	if wrongRoleResponse.Code != http.StatusUnauthorized {
		t.Fatalf("agent token on speech route status = %d", wrongRoleResponse.Code)
	}

	claim := httptest.NewRequest(http.MethodPost, "/v1/worker/speech/jobs/claim", strings.NewReader(`{"worker_id":"spark-whisper"}`))
	claim.Header.Set("Authorization", "Bearer "+strings.Repeat("s", 32))
	claim.Header.Set("Content-Type", "application/json")
	claimResponse := httptest.NewRecorder()
	server.ServeHTTP(claimResponse, claim)
	if claimResponse.Code != http.StatusOK || repository.claimKind != chat.KindSpeech {
		t.Fatalf("speech claim status/kind = %d/%q, body=%s", claimResponse.Code, repository.claimKind, claimResponse.Body)
	}

	complete := httptest.NewRequest(http.MethodPost,
		"/v1/worker/speech/jobs/00000000-0000-4000-8000-000000000001/complete",
		strings.NewReader(`{"worker_id":"spark-whisper","output":"local transcription"}`))
	complete.Header.Set("Authorization", "Bearer "+strings.Repeat("s", 32))
	complete.Header.Set("Content-Type", "application/json")
	completeResponse := httptest.NewRecorder()
	server.ServeHTTP(completeResponse, complete)
	if completeResponse.Code != http.StatusNoContent || repository.completedOutput != "local transcription" {
		t.Fatalf("speech completion status/output = %d/%q, body=%s", completeResponse.Code, repository.completedOutput, completeResponse.Body)
	}
}

func TestChatRoutesRequireUserSessionAndConfiguredWorkerToken(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	server := NewWithOptions(
		newMemoryRepository(),
		testToken,
		auth.Principal{TenantID: "tenant-a", ActorID: "owner-a"},
		logger,
		Options{ChatRepository: &testChatRepository{}},
	).Handler()
	request := httptest.NewRequest(http.MethodGet, "/v1/chat/conversations", nil)
	response := httptest.NewRecorder()
	server.ServeHTTP(response, request)
	if response.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated chat status = %d", response.Code)
	}

	request = httptest.NewRequest(http.MethodPost, "/v1/worker/agent/jobs/claim", strings.NewReader(`{"worker_id":"dongbo-gpu3"}`))
	request.Header.Set("Content-Type", "application/json")
	response = httptest.NewRecorder()
	server.ServeHTTP(response, request)
	if response.Code != http.StatusServiceUnavailable {
		t.Fatalf("unconfigured worker status = %d", response.Code)
	}
}

func newChatTestServer(repository *testChatRepository) http.Handler {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	return NewWithOptions(
		newMemoryRepository(),
		testToken,
		auth.Principal{TenantID: "tenant-a", ActorID: "owner-a"},
		logger,
		Options{
			ChatRepository:    repository,
			AgentWorkerToken:  strings.Repeat("a", 32),
			SpeechWorkerToken: strings.Repeat("s", 32),
		},
	).Handler()
}

type testChatRepository struct {
	conversation    chat.Conversation
	input           chat.CreateInput
	createCalls     int
	createErr       error
	claimKind       string
	claimFound      bool
	job             chat.Job
	completedOutput string
}

func (r *testChatRepository) CreateMessage(_ context.Context, _, _, _, _ string, input chat.CreateInput, _ [32]byte) (chat.Conversation, chat.Message, bool, error) {
	r.createCalls++
	r.input = input
	if r.createErr != nil {
		return chat.Conversation{}, chat.Message{}, false, r.createErr
	}
	r.conversation = chat.Conversation{
		ID:        "00000000-0000-4000-8000-000000000002",
		Title:     "Chat test",
		CreatedAt: time.Now(),
		UpdatedAt: time.Now(),
	}
	return r.conversation, chat.Message{
		ID:             "00000000-0000-4000-8000-000000000003",
		ConversationID: r.conversation.ID,
		Role:           "user",
		Content:        input.Content,
		Status:         chat.StatusPending,
		CreatedAt:      time.Now(),
		UpdatedAt:      time.Now(),
	}, false, nil
}

func (r *testChatRepository) ListConversations(context.Context, string, *task.Cursor, int) ([]chat.Conversation, error) {
	return []chat.Conversation{}, nil
}

func (r *testChatRepository) GetConversation(context.Context, string, string) (chat.Conversation, error) {
	return r.conversation, nil
}

func (r *testChatRepository) ListMessages(context.Context, string, string, *task.Cursor, int) ([]chat.Message, error) {
	return []chat.Message{}, nil
}

func (r *testChatRepository) ClaimJob(_ context.Context, _, _, kind string, _ time.Duration) (chat.Job, bool, error) {
	r.claimKind = kind
	return r.job, r.claimFound, nil
}

func (r *testChatRepository) CompleteJob(_ context.Context, _, _, _, _, output string) error {
	r.completedOutput = output
	return nil
}

func (r *testChatRepository) FailJob(context.Context, string, string, string, string) error {
	return nil
}
