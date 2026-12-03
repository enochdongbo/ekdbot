package chat

import (
	"context"
	"time"
)

const (
	VoiceStatusRecording    = "recording"
	VoiceStatusFinalizing   = "finalizing"
	VoiceStatusCompleted    = "completed"
	VoiceStatusFailed       = "failed"
	VoiceStatusCancelled    = "cancelled"
	MaxVoiceSessionDuration = 30 * time.Minute
	VoiceChunkDuration      = 5 * time.Second
	MaxVoiceChunkBytes      = 256 << 10
	MaxPendingVoiceChunks   = 24
	MaxVoiceTranscriptChars = 100000
	MaxVoiceChunkTextChars  = 4000
)

type VoiceSession struct {
	ID             string    `json:"id"`
	ConversationID string    `json:"conversation_id"`
	Status         string    `json:"status"`
	Transcript     string    `json:"transcript"`
	LastSequence   int       `json:"last_sequence"`
	MessageID      string    `json:"message_id,omitempty"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}

type VoiceChunk struct {
	SessionID string
	Sequence  int
	Audio     []byte
}

type WorkerStatus struct {
	AgentOnline  bool `json:"agent_online"`
	SpeechOnline bool `json:"speech_online"`
}

type StreamRepository interface {
	StartVoiceSession(context.Context, string, string, string, string, string, [32]byte) (VoiceSession, bool, error)
	AppendVoiceChunk(context.Context, string, string, string, int, []byte, [32]byte) (VoiceSession, bool, error)
	GetVoiceSession(context.Context, string, string, string) (VoiceSession, error)
	FinishVoiceSession(context.Context, string, string, string, int, string) (VoiceSession, error)
	CancelVoiceSession(context.Context, string, string, string) error
	ClaimVoiceChunk(context.Context, string, string, time.Duration) (VoiceChunk, bool, error)
	CompleteVoiceChunk(context.Context, string, string, string, int, string) error
	FailVoiceChunk(context.Context, string, string, string, int) error
	HeartbeatWorker(context.Context, string, string, string) error
	ListWorkerStatus(context.Context, string) (WorkerStatus, error)
}
