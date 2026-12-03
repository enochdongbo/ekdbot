package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"ekdbot/control-plane/internal/auth"
	"ekdbot/control-plane/internal/ident"
	"ekdbot/control-plane/internal/task"
)

const testToken = "test-token-for-http-api-at-least-32-bytes"

func TestTaskRoutesRequireBearerToken(t *testing.T) {
	server, _ := newTestServer()
	request := httptest.NewRequest(http.MethodGet, "/v1/tasks", nil)
	response := httptest.NewRecorder()
	server.ServeHTTP(response, request)

	if response.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusUnauthorized)
	}
	if response.Header().Get("Content-Type") != "application/problem+json" {
		t.Fatalf("Content-Type = %q", response.Header().Get("Content-Type"))
	}
	if response.Header().Get("X-Request-ID") == "" {
		t.Fatal("request ID header was not set")
	}
}

func TestCreateTaskIsTenantScopedAndIdempotent(t *testing.T) {
	server, repository := newTestServer()
	wrongTenantBody := `{"title":"keep this","tenant_id":"other"}`
	response := send(server, http.MethodPost, "/v1/tasks", wrongTenantBody, "create-1")
	if response.Code != http.StatusBadRequest {
		t.Fatalf("body-supplied tenant status = %d, want %d", response.Code, http.StatusBadRequest)
	}

	body := `{"title":"  Review the proposal  ","description":"  First pass  "}`
	response = send(server, http.MethodPost, "/v1/tasks", body, "create-1")
	if response.Code != http.StatusCreated {
		t.Fatalf("create status = %d, body=%s", response.Code, response.Body)
	}
	var result struct {
		Task task.Task `json:"task"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.Task.Title != "Review the proposal" || result.Task.Description != "First pass" || result.Task.Status != task.StatusPending {
		t.Fatalf("unexpected task: %+v", result.Task)
	}
	if repository.createdCount() != 1 {
		t.Fatalf("created tasks = %d, want 1", repository.createdCount())
	}

	replay := send(server, http.MethodPost, "/v1/tasks", `{"title":"Review the proposal","description":"First pass"}`, "create-1")
	if replay.Code != http.StatusOK || replay.Header().Get("Idempotency-Replayed") != "true" {
		t.Fatalf("replay status/header = %d/%q, body=%s", replay.Code, replay.Header().Get("Idempotency-Replayed"), replay.Body)
	}
	if repository.createdCount() != 1 {
		t.Fatalf("idempotent replay created another task: %d", repository.createdCount())
	}

	conflict := send(server, http.MethodPost, "/v1/tasks", `{"title":"Different task"}`, "create-1")
	if conflict.Code != http.StatusConflict {
		t.Fatalf("conflicting replay status = %d, want %d", conflict.Code, http.StatusConflict)
	}
}

func TestTaskListUsesBoundedCursorPagination(t *testing.T) {
	server, _ := newTestServer()
	for index, title := range []string{"First", "Second"} {
		response := send(server, http.MethodPost, "/v1/tasks", `{"title":"`+title+`"}`, "page-"+string(rune('1'+index)))
		if response.Code != http.StatusCreated {
			t.Fatalf("create status = %d, body=%s", response.Code, response.Body)
		}
	}

	firstPage := authorizedRequest(server, http.MethodGet, "/v1/tasks?limit=1", "", "")
	if firstPage.Code != http.StatusOK {
		t.Fatalf("first page status = %d, body=%s", firstPage.Code, firstPage.Body)
	}
	var first struct {
		Tasks      []task.Task `json:"tasks"`
		NextCursor string      `json:"next_cursor"`
	}
	if err := json.Unmarshal(firstPage.Body.Bytes(), &first); err != nil {
		t.Fatal(err)
	}
	if len(first.Tasks) != 1 || first.NextCursor == "" {
		t.Fatalf("first page = %+v, want one task and next cursor", first)
	}

	secondPage := authorizedRequest(server, http.MethodGet, "/v1/tasks?limit=1&cursor="+first.NextCursor, "", "")
	if secondPage.Code != http.StatusOK {
		t.Fatalf("second page status = %d, body=%s", secondPage.Code, secondPage.Body)
	}
	var second struct {
		Tasks      []task.Task `json:"tasks"`
		NextCursor string      `json:"next_cursor"`
	}
	if err := json.Unmarshal(secondPage.Body.Bytes(), &second); err != nil {
		t.Fatal(err)
	}
	if len(second.Tasks) != 1 || second.NextCursor != "" || second.Tasks[0].ID == first.Tasks[0].ID {
		t.Fatalf("second page = %+v, want the other task and no next cursor", second)
	}

	for _, path := range []string{"/v1/tasks?limit=0", "/v1/tasks?limit=", "/v1/tasks?limit=1&limit=2", "/v1/tasks?unknown=1"} {
		response := authorizedRequest(server, http.MethodGet, path, "", "")
		if response.Code != http.StatusBadRequest {
			t.Errorf("GET %s status = %d, want %d", path, response.Code, http.StatusBadRequest)
		}
	}
}

func TestGetTaskDoesNotRevealOtherTenantTasks(t *testing.T) {
	repository := newMemoryRepository()
	hash := sha256.Sum256([]byte("private"))
	other, _, err := repository.Create(context.Background(), "tenant-b", "owner-b", "request-b", "key-b", task.CreateInput{Title: "Private"}, hash)
	if err != nil {
		t.Fatal(err)
	}
	server := newTestServerWithRepository(repository)

	response := authorizedRequest(server, http.MethodGet, "/v1/tasks/"+other.ID, "", "")
	if response.Code != http.StatusNotFound {
		t.Fatalf("cross-tenant status = %d, want %d", response.Code, http.StatusNotFound)
	}
}

func TestCreateTaskRejectsBadContentTypeAndOversizedBody(t *testing.T) {
	server, _ := newTestServer()
	request := httptest.NewRequest(http.MethodPost, "/v1/tasks", strings.NewReader(`{"title":"A"}`))
	request.Header.Set("Authorization", "Bearer "+testToken)
	request.Header.Set("Idempotency-Key", "content-type")
	response := httptest.NewRecorder()
	server.ServeHTTP(response, request)
	if response.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("missing content type status = %d, want %d", response.Code, http.StatusUnsupportedMediaType)
	}

	largeBody := `{"title":"` + strings.Repeat("x", maxRequestBody) + `"}`
	response = send(server, http.MethodPost, "/v1/tasks", largeBody, "large-body")
	if response.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized body status = %d, want %d", response.Code, http.StatusRequestEntityTooLarge)
	}
}

func newTestServer() (http.Handler, *memoryRepository) {
	repository := newMemoryRepository()
	return newTestServerWithRepository(repository), repository
}

func newTestServerWithRepository(repository *memoryRepository) http.Handler {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	return New(repository, testToken, auth.Principal{TenantID: "tenant-a", ActorID: "owner-a"}, logger).Handler()
}

func send(server http.Handler, method, path, body, idempotencyKey string) *httptest.ResponseRecorder {
	return authorizedRequest(server, method, path, body, idempotencyKey)
}

func authorizedRequest(server http.Handler, method, path, body, idempotencyKey string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, path, strings.NewReader(body))
	request.Header.Set("Authorization", "Bearer "+testToken)
	if method == http.MethodPost {
		request.Header.Set("Content-Type", "application/json")
		request.Header.Set("Idempotency-Key", idempotencyKey)
	}
	response := httptest.NewRecorder()
	server.ServeHTTP(response, request)
	return response
}

type memoryRepository struct {
	mu      sync.Mutex
	tasks   map[string]task.Task
	tenants map[string]string
	hashes  map[string][32]byte
	keys    map[string]string
}

func newMemoryRepository() *memoryRepository {
	return &memoryRepository{
		tasks:   make(map[string]task.Task),
		tenants: make(map[string]string),
		hashes:  make(map[string][32]byte),
		keys:    make(map[string]string),
	}
}

func (m *memoryRepository) Ping(context.Context) error {
	return nil
}

func (m *memoryRepository) Create(
	_ context.Context,
	tenantID, actorID, requestID, idempotencyKey string,
	input task.CreateInput,
	requestHash [32]byte,
) (task.Task, bool, error) {
	_ = actorID
	_ = requestID
	m.mu.Lock()
	defer m.mu.Unlock()

	scopedKey := tenantID + "\x00" + idempotencyKey
	if id, exists := m.keys[scopedKey]; exists {
		if m.hashes[id] != requestHash {
			return task.Task{}, false, task.ErrIdempotencyConflict
		}
		return m.tasks[id], true, nil
	}
	id, err := ident.NewUUID()
	if err != nil {
		return task.Task{}, false, err
	}
	createdAt := time.Unix(1, int64(len(m.tasks)+1)).UTC()
	item := task.Task{
		ID:          id,
		Title:       input.Title,
		Description: input.Description,
		Status:      task.StatusPending,
		CreatedAt:   createdAt,
		UpdatedAt:   createdAt,
	}
	m.tasks[id] = item
	m.tenants[id] = tenantID
	m.hashes[id] = requestHash
	m.keys[scopedKey] = id
	return item, false, nil
}

func (m *memoryRepository) Get(_ context.Context, tenantID, id string) (task.Task, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	item, exists := m.tasks[id]
	if !exists || m.tenants[id] != tenantID {
		return task.Task{}, task.ErrNotFound
	}
	return item, nil
}

func (m *memoryRepository) List(_ context.Context, tenantID string, cursor *task.Cursor, limit int) ([]task.Task, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	items := make([]task.Task, 0)
	for id, item := range m.tasks {
		if m.tenants[id] != tenantID {
			continue
		}
		if cursor != nil && !(item.CreatedAt.Before(cursor.CreatedAt) || (item.CreatedAt.Equal(cursor.CreatedAt) && item.ID < cursor.ID)) {
			continue
		}
		items = append(items, item)
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].CreatedAt.Equal(items[j].CreatedAt) {
			return items[i].ID > items[j].ID
		}
		return items[i].CreatedAt.After(items[j].CreatedAt)
	})
	if len(items) > limit {
		items = items[:limit]
	}
	return items, nil
}

func (m *memoryRepository) createdCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.tasks)
}
