package chat

import (
	"context"
	"errors"
	"time"

	"ekdbot/control-plane/internal/task"
)

var (
	ErrNotFound               = errors.New("conversation or message not found")
	ErrIdempotencyConflict    = errors.New("idempotency key reused with different content")
	ErrJobConflict            = errors.New("job is not leased to this worker")
	ErrAgentQueueFull         = errors.New("agent queue is full")
	ErrVoiceSessionConflict   = errors.New("voice session is not open")
	ErrVoiceWorkerOffline     = errors.New("speech worker is offline")
	ErrVoiceQueueFull         = errors.New("speech worker queue is full")
	ErrInvalidVoiceRequest    = errors.New("invalid voice request")
	ErrVoiceTranscriptTooLong = errors.New("voice transcript is too long")
)

const (
	KindAgent  = "agent"
	KindSpeech = "speech"

	StatusPending   = "pending"
	StatusLeased    = "leased"
	StatusCompleted = "completed"
	StatusFailed    = "failed"

	MaxMessageCharacters = 20000
	MaxAudioBytes        = 2 << 20
	MaxPendingAgentJobs  = 8
)

type Conversation struct {
	ID        string    `json:"id"`
	Title     string    `json:"title"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

type Message struct {
	ID             string    `json:"id"`
	ConversationID string    `json:"conversation_id"`
	Role           string    `json:"role"`
	Content        string    `json:"content"`
	Status         string    `json:"status"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}

type ContextMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type Job struct {
	ID             string           `json:"id"`
	ConversationID string           `json:"conversation_id"`
	Kind           string           `json:"kind"`
	Messages       []ContextMessage `json:"messages,omitempty"`
	Audio          []byte           `json:"audio,omitempty"`
}

type CreateInput struct {
	ConversationID string
	Content        string
	Audio          []byte
}

type Repository interface {
	CreateMessage(context.Context, string, string, string, string, CreateInput, [32]byte) (Conversation, Message, bool, error)
	ListConversations(context.Context, string, *task.Cursor, int) ([]Conversation, error)
	GetConversation(context.Context, string, string) (Conversation, error)
	ListMessages(context.Context, string, string, *task.Cursor, int) ([]Message, error)
	ClaimJob(context.Context, string, string, string, time.Duration) (Job, bool, error)
	CompleteJob(context.Context, string, string, string, string, string) error
	FailJob(context.Context, string, string, string, string) error
}
