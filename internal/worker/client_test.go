package worker

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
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

func TestRemoteOllamaGeneratorRequiresAuthenticatedHTTPS(t *testing.T) {
	token := strings.Repeat("x", 32)
	for _, endpoint := range []string{
		"http://dongbo.example.test",
		"https://user:password@dongbo.example.test",
		"https://dongbo.example.test/path",
		"https://dongbo.example.test?token=secret",
	} {
		if _, err := newRemoteOllamaGenerator(endpoint, token, "qwen3-coder:30b"); err == nil {
			t.Errorf("generator accepted unsafe endpoint %q", endpoint)
		}
	}
	if _, err := newRemoteOllamaGenerator("https://dongbo.example.test", "short", "qwen3-coder:30b"); err == nil {
		t.Fatal("generator accepted a short bearer token")
	}
	if _, err := newConfiguredOllamaGenerator("http://127.0.0.1:11434", token, "/tmp/ollama", "qwen3-coder:30b", "", ""); err == nil {
		t.Fatal("local inference accepted a remote bearer token")
	}
}

func TestSSHTunnelOllamaGeneratorRequiresPinnedHostAndForwardsOnlyLoopbackOllama(t *testing.T) {
	keyFile, knownHostsFile := createSSHTestFiles(t)
	generator, err := newConfiguredOllamaGenerator(
		"ssh://dongbo@172.16.227.22",
		"",
		"/data/dongbo/bin/ekdbot-ollama-session.sh",
		"qwen3-coder:30b",
		keyFile,
		knownHostsFile,
	)
	if err != nil {
		t.Fatal(err)
	}
	tunnel, ok := generator.(*sshTunnelOllamaGenerator)
	if !ok {
		t.Fatalf("generator type = %T, want SSH tunnel", generator)
	}
	args := strings.Join(tunnel.sshArgs(), " ")
	for _, required := range []string{
		"StrictHostKeyChecking=yes",
		"GlobalKnownHostsFile=/dev/null",
		"UserKnownHostsFile=" + knownHostsFile,
		"IdentitiesOnly=yes",
		"PasswordAuthentication=no",
		"ForwardAgent=no",
		"PermitLocalCommand=no",
		"RequestTTY=no",
		"ExitOnForwardFailure=yes",
		"-p 22",
		"-L " + ollamaSSHTunnelForward,
		"dongbo@172.16.227.22",
		"OLLAMA_KEEP_ALIVE=0 /data/dongbo/bin/ekdbot-ollama-session.sh",
		"/data/dongbo/bin/ekdbot-ollama-session.sh",
	} {
		if !strings.Contains(args, required) {
			t.Errorf("SSH args %q do not contain %q", args, required)
		}
	}
	for _, forbidden := range []string{"StrictHostKeyChecking=no", "0.0.0.0", "GatewayPorts"} {
		if strings.Contains(args, forbidden) {
			t.Errorf("SSH args unexpectedly contain %q: %s", forbidden, args)
		}
	}
}

func TestSSHTunnelOllamaGeneratorRejectsUnsafeConfiguration(t *testing.T) {
	keyFile, knownHostsFile := createSSHTestFiles(t)
	for _, endpoint := range []string{
		"ssh://dongbo@8.8.8.8",
		"ssh://dongbo:password@172.16.227.22",
		"ssh://dongbo@example.test",
		"ssh://dongbo@172.16.227.22:2222",
		"ssh://dongbo@172.16.227.22?ProxyCommand=unsafe",
	} {
		if _, err := newConfiguredOllamaGenerator(endpoint, "", "/data/dongbo/bin/ekdbot-ollama-session.sh", "qwen3-coder:30b", keyFile, knownHostsFile); err == nil {
			t.Errorf("generator accepted unsafe SSH endpoint %q", endpoint)
		}
	}
	if _, err := newConfiguredOllamaGenerator("ssh://dongbo@172.16.227.22", "unexpected-token", "/data/dongbo/bin/ekdbot-ollama-session.sh", "qwen3-coder:30b", keyFile, knownHostsFile); err == nil {
		t.Fatal("SSH tunnel accepted an unused model bearer token")
	}
	if _, err := newConfiguredOllamaGenerator("ssh://dongbo@172.16.227.22", "", "/data/dongbo/bin/ekdbot-ollama-session.sh;id", "qwen3-coder:30b", keyFile, knownHostsFile); err == nil {
		t.Fatal("SSH tunnel accepted a launcher containing shell syntax")
	}

	if err := os.Chmod(keyFile, 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := newConfiguredOllamaGenerator("ssh://dongbo@172.16.227.22", "", "/data/dongbo/bin/ekdbot-ollama-session.sh", "qwen3-coder:30b", keyFile, knownHostsFile); err == nil {
		t.Fatal("SSH tunnel accepted a private key readable by other users")
	}
}

func createSSHTestFiles(t *testing.T) (string, string) {
	t.Helper()
	dir := t.TempDir()
	keyFile := filepath.Join(dir, "id_ed25519")
	knownHostsFile := filepath.Join(dir, "known_hosts")
	if err := os.WriteFile(keyFile, []byte("test private key"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(knownHostsFile, []byte("172.16.227.22 ssh-ed25519 AAAATEST\n"), 0600); err != nil {
		t.Fatal(err)
	}
	return keyFile, knownHostsFile
}

func TestStopSSHTunnelClosesRemoteSessionInput(t *testing.T) {
	command := exec.Command("sh", "-c", "cat >/dev/null")
	stdin, err := command.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := command.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		defer close(done)
		done <- command.Wait()
	}()
	if err := stopSSHTunnel(command, stdin, done); err != nil {
		t.Fatalf("stopSSHTunnel() = %v", err)
	}
}

func TestRemoteOllamaGeneratorUsesBearerToken(t *testing.T) {
	token := strings.Repeat("x", 32)
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/chat" {
			t.Errorf("model request = %s %s", r.Method, r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer "+token {
			t.Error("model request did not use the configured bearer token")
		}
		var payload struct {
			Model    string `json:"model"`
			Messages []struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			} `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Errorf("decode model request: %v", err)
		}
		if payload.Model != "qwen3-coder:30b" || len(payload.Messages) != 2 {
			t.Errorf("model request payload = %#v", payload)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"message":{"role":"assistant","content":"ready"}}`))
	}))
	defer server.Close()

	generator, err := newRemoteOllamaGenerator(server.URL, token, "qwen3-coder:30b")
	if err != nil {
		t.Fatal(err)
	}
	generator.client = server.Client()
	output, err := generator.Generate(context.Background(), []chat.ContextMessage{{Role: "user", Content: "hello"}})
	if err != nil {
		t.Fatal(err)
	}
	if output != "ready" {
		t.Fatalf("Generate() = %q, want ready", output)
	}
}

func TestRemoteOllamaGeneratorDoesNotFollowRedirects(t *testing.T) {
	var redirected int
	target := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		redirected++
		_, _ = w.Write([]byte(`{"message":{"role":"assistant","content":"unexpected"}}`))
	}))
	defer target.Close()
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Location", target.URL+"/api/chat")
		w.WriteHeader(http.StatusTemporaryRedirect)
	}))
	defer server.Close()

	generator, err := newRemoteOllamaGenerator(server.URL, strings.Repeat("x", 32), "qwen3-coder:30b")
	if err != nil {
		t.Fatal(err)
	}
	client := server.Client()
	client.CheckRedirect = generator.client.CheckRedirect
	generator.client = client
	if _, err := generator.Generate(context.Background(), []chat.ContextMessage{{Role: "user", Content: "hello"}}); err == nil {
		t.Fatal("generator followed a redirect")
	}
	if redirected != 0 {
		t.Fatalf("redirect target received %d requests", redirected)
	}
}
