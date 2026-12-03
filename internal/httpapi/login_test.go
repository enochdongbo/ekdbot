package httpapi

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"ekdbot/control-plane/internal/auth"
)

func TestMagicLinkLoginProtectsTaskRoutesAndLogoutRevokesSession(t *testing.T) {
	server, mailer := newLoginTestServer(t, true)
	request := httptest.NewRequest(http.MethodPost, "/v1/auth/magic-links", strings.NewReader(`{"email":"enoch.dongbo@ekddigital.com"}`))
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	server.ServeHTTP(response, request)
	if response.Code != http.StatusAccepted {
		t.Fatalf("magic link request status = %d, body=%s", response.Code, response.Body)
	}
	if strings.Contains(response.Body.String(), "token") || len(mailer.links) != 1 {
		t.Fatal("request response exposed a token or did not send one email")
	}

	link, err := url.Parse(mailer.links[0])
	if err != nil {
		t.Fatal(err)
	}
	verify := httptest.NewRequest(http.MethodGet, link.RequestURI(), nil)
	verifyResponse := httptest.NewRecorder()
	server.ServeHTTP(verifyResponse, verify)
	if verifyResponse.Code != http.StatusSeeOther || verifyResponse.Header().Get("Location") != "/" {
		t.Fatalf("verification status/location = %d/%q, body=%s", verifyResponse.Code, verifyResponse.Header().Get("Location"), verifyResponse.Body)
	}
	if verifyResponse.Header().Get("Cache-Control") != "no-store" || verifyResponse.Header().Get("Referrer-Policy") != "no-referrer" {
		t.Fatal("verification response did not protect the one-time token URL")
	}
	cookies := verifyResponse.Result().Cookies()
	if len(cookies) != 1 || cookies[0].Name != auth.SessionCookieName ||
		!cookies[0].HttpOnly || !cookies[0].Secure || cookies[0].SameSite != http.SameSiteLaxMode {
		t.Fatalf("unexpected session cookie: %#v", cookies)
	}

	sessionRequest := httptest.NewRequest(http.MethodGet, "/v1/auth/session", nil)
	sessionRequest.AddCookie(cookies[0])
	sessionResponse := httptest.NewRecorder()
	server.ServeHTTP(sessionResponse, sessionRequest)
	if sessionResponse.Code != http.StatusOK {
		t.Fatalf("session status = %d, body=%s", sessionResponse.Code, sessionResponse.Body)
	}
	var session struct {
		Email string `json:"email"`
	}
	if err := json.Unmarshal(sessionResponse.Body.Bytes(), &session); err != nil || session.Email != "enoch.dongbo@ekddigital.com" {
		t.Fatalf("unexpected session response: %+v, error=%v", session, err)
	}

	taskRequest := httptest.NewRequest(http.MethodGet, "/v1/tasks", nil)
	taskRequest.AddCookie(cookies[0])
	taskResponse := httptest.NewRecorder()
	server.ServeHTTP(taskResponse, taskRequest)
	if taskResponse.Code != http.StatusOK {
		t.Fatalf("session-authenticated task request status = %d, body=%s", taskResponse.Code, taskResponse.Body)
	}

	logoutRequest := httptest.NewRequest(http.MethodPost, "/v1/auth/logout", nil)
	logoutRequest.AddCookie(cookies[0])
	logoutResponse := httptest.NewRecorder()
	server.ServeHTTP(logoutResponse, logoutRequest)
	if logoutResponse.Code != http.StatusNoContent {
		t.Fatalf("logout status = %d, body=%s", logoutResponse.Code, logoutResponse.Body)
	}
	taskAfterLogout := httptest.NewRequest(http.MethodGet, "/v1/tasks", nil)
	taskAfterLogout.AddCookie(cookies[0])
	unauthorized := httptest.NewRecorder()
	server.ServeHTTP(unauthorized, taskAfterLogout)
	if unauthorized.Code != http.StatusUnauthorized {
		t.Fatalf("task after logout status = %d, want 401", unauthorized.Code)
	}
}

func TestMagicLinkRequestDoesNotRevealUnauthorizedAccounts(t *testing.T) {
	server, mailer := newLoginTestServer(t, false)
	request := httptest.NewRequest(http.MethodPost, "/v1/auth/magic-links", strings.NewReader(`{"email":"other@example.com"}`))
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	server.ServeHTTP(response, request)

	if response.Code != http.StatusAccepted || len(mailer.links) != 0 {
		t.Fatalf("unauthorized address response = %d, messages=%d", response.Code, len(mailer.links))
	}
	if !strings.Contains(response.Body.String(), "If the address is authorized") {
		t.Fatal("response does not use a generic account-enumeration-safe message")
	}
}

func TestMagicLinkEndpointReportsConfigurationAndInputErrors(t *testing.T) {
	repository := newMemoryRepository()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	server := New(repository, testToken, auth.Principal{TenantID: "tenant-a", ActorID: "owner-a"}, logger).Handler()

	request := httptest.NewRequest(http.MethodPost, "/v1/auth/magic-links", strings.NewReader(`{"email":"owner@example.test"}`))
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	server.ServeHTTP(response, request)
	if response.Code != http.StatusServiceUnavailable {
		t.Fatalf("unconfigured magic link status = %d", response.Code)
	}

	server, _ = newLoginTestServer(t, false)
	request = httptest.NewRequest(http.MethodPost, "/v1/auth/magic-links", strings.NewReader(`not json`))
	request.Header.Set("Content-Type", "application/json")
	response = httptest.NewRecorder()
	server.ServeHTTP(response, request)
	if response.Code != http.StatusBadRequest {
		t.Fatalf("invalid request body status = %d", response.Code)
	}

	request = httptest.NewRequest(http.MethodPost, "/v1/auth/magic-links", strings.NewReader(`{"email":"owner@example.test"}`))
	response = httptest.NewRecorder()
	server.ServeHTTP(response, request)
	if response.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("invalid content type status = %d", response.Code)
	}

	server, _ = newLoginTestServer(t, false)
	oversizedBody := `{"email":"` + strings.Repeat("a", maxLoginRequestBody) + `"}`
	request = httptest.NewRequest(http.MethodPost, "/v1/auth/magic-links", strings.NewReader(oversizedBody))
	request.Header.Set("Content-Type", "application/json")
	response = httptest.NewRecorder()
	server.ServeHTTP(response, request)
	if response.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized request body status = %d", response.Code)
	}

	trailingOversizedBody := `{"email":"owner@example.test"}` + strings.Repeat(" ", maxLoginRequestBody)
	request = httptest.NewRequest(http.MethodPost, "/v1/auth/magic-links", strings.NewReader(trailingOversizedBody))
	request.Header.Set("Content-Type", "application/json")
	response = httptest.NewRecorder()
	server.ServeHTTP(response, request)
	if response.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized trailing data status = %d", response.Code)
	}
}

func TestMagicLinkRouteRejectsWrongMethodAndMalformedToken(t *testing.T) {
	server, _ := newLoginTestServer(t, false)
	methodResponse := httptest.NewRecorder()
	server.ServeHTTP(methodResponse, httptest.NewRequest(http.MethodPost, "/v1/auth/verify?token=bad", nil))
	if methodResponse.Code != http.StatusMethodNotAllowed {
		t.Fatalf("wrong method status = %d", methodResponse.Code)
	}
	tokenResponse := httptest.NewRecorder()
	server.ServeHTTP(tokenResponse, httptest.NewRequest(http.MethodGet, "/v1/auth/verify?token=bad", nil))
	if tokenResponse.Code != http.StatusBadRequest {
		t.Fatalf("malformed token status = %d", tokenResponse.Code)
	}
}

func newLoginTestServer(t *testing.T, secure bool) (http.Handler, *testMagicLinkMailer) {
	t.Helper()
	store := &testLoginStore{sessions: make(map[auth.TokenHash]testSession)}
	mailer := &testMagicLinkMailer{}
	login, err := auth.NewMagicLinkService(store, mailer, "enoch.dongbo@ekddigital.com", "https://ekdbot.ekddigital.com")
	if err != nil {
		t.Fatal(err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	return NewWithOptions(
		newMemoryRepository(),
		testToken,
		auth.Principal{TenantID: "tenant-a", ActorID: "owner-a"},
		logger,
		Options{Login: login, SecureCookie: secure},
	).Handler(), mailer
}

type testMagicLinkMailer struct {
	mu    sync.Mutex
	links []string
}

func (m *testMagicLinkMailer) SendMagicLink(_ context.Context, _, link string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.links = append(m.links, link)
	return nil
}

type testLoginStore struct {
	mu        sync.Mutex
	challenge *testChallenge
	sessions  map[auth.TokenHash]testSession
}

type testChallenge struct {
	hash      auth.TokenHash
	expiresAt time.Time
	requested time.Time
}

type testSession struct {
	email     string
	expiresAt time.Time
}

func (s *testLoginStore) CreateMagicLink(
	_ context.Context,
	_ string,
	hash auth.TokenHash,
	expiresAt, requestedAt, cooldownBefore time.Time,
) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.challenge != nil && s.challenge.requested.After(cooldownBefore) {
		return false, nil
	}
	s.challenge = &testChallenge{hash: hash, expiresAt: expiresAt, requested: requestedAt}
	return true, nil
}

func (s *testLoginStore) DeleteMagicLink(_ context.Context, _ string, hash auth.TokenHash) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.challenge != nil && s.challenge.hash == hash {
		s.challenge = nil
	}
	return nil
}

func (s *testLoginStore) ConsumeMagicLink(
	_ context.Context,
	_ string,
	linkHash, sessionHash auth.TokenHash,
	now, sessionExpiry time.Time,
) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.challenge == nil || s.challenge.hash != linkHash || !s.challenge.expiresAt.After(now) {
		return false, nil
	}
	s.challenge = nil
	s.sessions[sessionHash] = testSession{email: "enoch.dongbo@ekddigital.com", expiresAt: sessionExpiry}
	return true, nil
}

func (s *testLoginStore) GetSession(_ context.Context, hash auth.TokenHash, now time.Time) (string, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	session, exists := s.sessions[hash]
	if !exists || !session.expiresAt.After(now) {
		return "", false, nil
	}
	return session.email, true, nil
}

func (s *testLoginStore) RevokeSession(_ context.Context, hash auth.TokenHash) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.sessions, hash)
	return nil
}

var _ auth.LoginStore = (*testLoginStore)(nil)
