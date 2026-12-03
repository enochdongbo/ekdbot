package auth

import (
	"context"
	"crypto/sha256"
	"errors"
	"net/url"
	"sync"
	"testing"
	"time"
)

func TestMagicLinkIsSingleUseAndCreatesRevocableSession(t *testing.T) {
	now := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	store := newMemoryLoginStore()
	mailer := &memoryMagicLinkMailer{}
	service := newTestMagicLinkService(t, store, mailer)
	service.now = func() time.Time { return now }

	if err := service.Request(context.Background(), "ENoch.Dongbo@ekddigital.com"); err != nil {
		t.Fatal(err)
	}
	if len(mailer.links) != 1 {
		t.Fatalf("sent links = %d, want 1", len(mailer.links))
	}
	parsed, err := url.Parse(mailer.links[0])
	if err != nil || parsed.Host != "ekdbot.ekddigital.com" {
		t.Fatal("magic link did not use configured EKDBot origin")
	}
	token := parsed.Query().Get("token")
	if token == "" || !store.hasChallengeHash(sha256.Sum256([]byte(token))) {
		t.Fatal("magic link token was missing or the store did not retain only its hash")
	}

	session, err := service.Verify(context.Background(), token)
	if err != nil {
		t.Fatal(err)
	}
	if session.Email != "enoch.dongbo@ekddigital.com" || session.ExpiresAt.Sub(now) != SessionLifetime {
		t.Fatalf("unexpected session metadata: email=%q expiry=%s", session.Email, session.ExpiresAt)
	}
	email, valid, err := service.LookupSession(context.Background(), session.Token)
	if err != nil || !valid || email != session.Email {
		t.Fatalf("session lookup = %q, %t, %v", email, valid, err)
	}
	if _, err := service.Verify(context.Background(), token); !errors.Is(err, ErrInvalidMagicLink) {
		t.Fatalf("second verification error = %v, want invalid magic link", err)
	}
	if err := service.RevokeSession(context.Background(), session.Token); err != nil {
		t.Fatal(err)
	}
	if _, valid, err := service.LookupSession(context.Background(), session.Token); err != nil || valid {
		t.Fatalf("revoked session lookup = %t, %v; want invalid", valid, err)
	}
}

func TestMagicLinkRequestIsOwnerOnlyAndRateLimited(t *testing.T) {
	store := newMemoryLoginStore()
	mailer := &memoryMagicLinkMailer{}
	service := newTestMagicLinkService(t, store, mailer)

	if err := service.Request(context.Background(), "other@example.com"); err != nil {
		t.Fatal(err)
	}
	if len(mailer.links) != 0 {
		t.Fatal("unauthorized address received a sign-in link")
	}
	if err := service.Request(context.Background(), "enoch.dongbo@ekddigital.com"); err != nil {
		t.Fatal(err)
	}
	if err := service.Request(context.Background(), "enoch.dongbo@ekddigital.com"); err != nil {
		t.Fatal(err)
	}
	if len(mailer.links) != 1 {
		t.Fatalf("sent links = %d, want one within cooldown", len(mailer.links))
	}
}

func TestMagicLinkRequestDeletesUnsentChallenge(t *testing.T) {
	store := newMemoryLoginStore()
	mailer := &memoryMagicLinkMailer{err: errors.New("provider unavailable")}
	service := newTestMagicLinkService(t, store, mailer)

	if err := service.Request(context.Background(), "enoch.dongbo@ekddigital.com"); err == nil {
		t.Fatal("expected email send failure")
	}
	if store.hasChallenge() {
		t.Fatal("unsent magic link remained usable")
	}
}

func TestMagicLinkRejectsMalformedExpiredAndUnconfiguredRequests(t *testing.T) {
	store := newMemoryLoginStore()
	service := newTestMagicLinkService(t, store, nil)
	if err := service.Request(context.Background(), "enoch.dongbo@ekddigital.com"); !errors.Is(err, ErrEmailAuthDisabled) {
		t.Fatalf("unconfigured request error = %v", err)
	}
	if _, err := service.Verify(context.Background(), "not-a-token"); !errors.Is(err, ErrInvalidMagicLink) {
		t.Fatalf("malformed verification error = %v", err)
	}

	mailer := &memoryMagicLinkMailer{}
	service = newTestMagicLinkService(t, store, mailer)
	now := time.Now().UTC()
	service.now = func() time.Time { return now }
	if err := service.Request(context.Background(), "enoch.dongbo@ekddigital.com"); err != nil {
		t.Fatal(err)
	}
	parsed, err := url.Parse(mailer.links[0])
	if err != nil {
		t.Fatal(err)
	}
	service.now = func() time.Time { return now.Add(MagicLinkLifetime) }
	if _, err := service.Verify(context.Background(), parsed.Query().Get("token")); !errors.Is(err, ErrInvalidMagicLink) {
		t.Fatalf("expired verification error = %v", err)
	}
}

func newTestMagicLinkService(t *testing.T, store *memoryLoginStore, mailer MagicLinkMailer) *MagicLinkService {
	t.Helper()
	service, err := NewMagicLinkService(store, mailer, "enoch.dongbo@ekddigital.com", "https://ekdbot.ekddigital.com")
	if err != nil {
		t.Fatal(err)
	}
	return service
}

type memoryMagicLinkMailer struct {
	mu    sync.Mutex
	links []string
	err   error
}

func (m *memoryMagicLinkMailer) SendMagicLink(_ context.Context, _, link string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.links = append(m.links, link)
	return m.err
}

type memoryLoginStore struct {
	mu        sync.Mutex
	challenge *memoryChallenge
	sessions  map[TokenHash]memorySession
}

type memoryChallenge struct {
	hash      TokenHash
	expiresAt time.Time
	requested time.Time
}

type memorySession struct {
	email     string
	expiresAt time.Time
}

func newMemoryLoginStore() *memoryLoginStore {
	return &memoryLoginStore{sessions: make(map[TokenHash]memorySession)}
}

func (m *memoryLoginStore) CreateMagicLink(
	_ context.Context,
	_ string,
	hash TokenHash,
	expiresAt, requestedAt, cooldownBefore time.Time,
) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.challenge != nil && m.challenge.requested.After(cooldownBefore) {
		return false, nil
	}
	m.challenge = &memoryChallenge{hash: hash, expiresAt: expiresAt, requested: requestedAt}
	return true, nil
}

func (m *memoryLoginStore) DeleteMagicLink(_ context.Context, _ string, hash TokenHash) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.challenge != nil && m.challenge.hash == hash {
		m.challenge = nil
	}
	return nil
}

func (m *memoryLoginStore) ConsumeMagicLink(
	_ context.Context,
	_ string,
	linkHash, sessionHash TokenHash,
	now, sessionExpiresAt time.Time,
) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.challenge == nil || m.challenge.hash != linkHash || !m.challenge.expiresAt.After(now) {
		return false, nil
	}
	m.challenge = nil
	m.sessions[sessionHash] = memorySession{email: "enoch.dongbo@ekddigital.com", expiresAt: sessionExpiresAt}
	return true, nil
}

func (m *memoryLoginStore) GetSession(_ context.Context, hash TokenHash, now time.Time) (string, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	session, ok := m.sessions[hash]
	if !ok || !session.expiresAt.After(now) {
		return "", false, nil
	}
	return session.email, true, nil
}

func (m *memoryLoginStore) RevokeSession(_ context.Context, hash TokenHash) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.sessions, hash)
	return nil
}

func (m *memoryLoginStore) hasChallenge() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.challenge != nil
}

func (m *memoryLoginStore) hasChallengeHash(hash [32]byte) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.challenge != nil && m.challenge.hash == TokenHash(hash)
}
