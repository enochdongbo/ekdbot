package email

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSendMagicLinkUsesEKDSendContract(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/v1/send" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer test-key" {
			t.Error("authorization header did not contain configured bearer key")
		}
		var payload struct {
			Type           string   `json:"type"`
			To             []string `json:"to"`
			From           string   `json:"from"`
			Subject        string   `json:"subject"`
			Body           string   `json:"body"`
			Text           string   `json:"text"`
			IdempotencyKey string   `json:"idempotencyKey"`
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Errorf("decode request: %v", err)
		}
		if payload.Type != "email" || len(payload.To) != 1 || payload.To[0] != "owner@example.test" ||
			payload.From != "no-reply@example.test" || payload.Subject == "" ||
			!strings.Contains(payload.Body, "https://ekdbot.ekddigital.com/v1/auth/verify") ||
			!strings.Contains(payload.Text, "https://ekdbot.ekddigital.com/v1/auth/verify") ||
			payload.IdempotencyKey == "" {
			t.Errorf("unexpected EKDSend payload: %+v", payload)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"message-1","status":"queued"}`))
	}))
	defer server.Close()

	client, err := NewClient(Config{
		APIKey: "test-key",
		APIURL: server.URL + "/api/v1",
		From:   "EKDBot <no-reply@example.test>",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := client.SendMagicLink(context.Background(), "owner@example.test", "https://ekdbot.ekddigital.com/v1/auth/verify?token=sample"); err != nil {
		t.Fatal(err)
	}
}

func TestSendMagicLinkDoesNotExposeProviderResponseBody(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"secret":"must-not-be-returned"}`))
	}))
	defer server.Close()

	client, err := NewClient(Config{
		APIKey: "test-key",
		APIURL: server.URL,
		From:   "no-reply@example.test",
	})
	if err != nil {
		t.Fatal(err)
	}
	err = client.SendMagicLink(context.Background(), "owner@example.test", "https://ekdbot.ekddigital.com/v1/auth/verify?token=sample")
	if err == nil || strings.Contains(err.Error(), "must-not-be-returned") {
		t.Fatalf("provider failure exposed response data: %v", err)
	}
}

func TestNewClientRejectsInsecureNonLoopbackEmailEndpoint(t *testing.T) {
	if _, err := NewClient(Config{
		APIKey: "test-key",
		APIURL: "http://mail.example.test/api/v1",
		From:   "no-reply@example.test",
	}); err == nil {
		t.Fatal("NewClient accepted an insecure remote endpoint")
	}
}
