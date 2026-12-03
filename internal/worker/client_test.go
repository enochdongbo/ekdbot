package worker

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"ekdbot/control-plane/internal/chat"
)

func TestNewAPIClientRequiresTLSOrLoopbackAndStrongToken(t *testing.T) {
	token := strings.Repeat("x", 32)
	if _, err := NewAPIClient("http://example.test", token); err == nil {
		t.Fatal("NewAPIClient accepted non-TLS remote transport")
	}
	if _, err := NewAPIClient("https://example.test", "short"); err == nil {
		t.Fatal("NewAPIClient accepted a short worker token")
	}
	if _, err := NewAPIClient("http://127.0.0.1:8080", token); err != nil {
		t.Fatalf("NewAPIClient rejected loopback development: %v", err)
	}
}

func TestAPIClientClaimSendsRoleScopedBearerRequest(t *testing.T) {
	token := strings.Repeat("x", 32)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v1/worker/agent/jobs/claim" {
			t.Errorf("claim request = %s %s", r.Method, r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer "+token {
			t.Error("claim request did not use the worker bearer token")
		}
		if r.Header.Get("Content-Type") != "application/json" {
			t.Error("claim request did not set JSON content type")
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()

	client, err := NewAPIClient(server.URL, token)
	if err != nil {
		t.Fatal(err)
	}
	_, found, err := client.Claim(context.Background(), chat.KindAgent, "dongbo-gpu3")
	if err != nil || found {
		t.Fatalf("Claim() = found %v, error %v", found, err)
	}
}

func TestOllamaGeneratorRejectsNonLoopbackEndpoint(t *testing.T) {
	if _, err := newOllamaGenerator("http://192.0.2.10:11434", "/tmp/ollama", "qwen3-coder:30b"); err == nil {
		t.Fatal("generator accepted a non-loopback Ollama endpoint")
	}
	if _, err := newOllamaGenerator("http://127.0.0.1:11434", "/tmp/ollama", "qwen3-coder:30b"); err != nil {
		t.Fatalf("generator rejected loopback Ollama endpoint: %v", err)
	}
}
