package worker

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"time"

	"ekdbot/control-plane/internal/chat"
)

type AgentConfig struct {
	APIBaseURL   string
	Token        string
	WorkerID     string
	Model        string
	OllamaURL    string
	OllamaToken  string
	OllamaLaunch string
	Logger       *slog.Logger
}

type responseGenerator interface {
	Generate(context.Context, []chat.ContextMessage) (string, error)
}

type ollamaMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type ollamaResponse struct {
	Message ollamaMessage `json:"message"`
}

type ollamaTags struct {
	Models []struct {
		Name string `json:"name"`
	} `json:"models"`
}

func RunAgent(ctx context.Context, config AgentConfig) error {
	if config.Logger == nil {
		config.Logger = slog.Default()
	}
	if config.WorkerID == "" {
		config.WorkerID = "spark-agent"
	}
	if config.Model == "" {
		config.Model = "qwen3-coder:30b"
	}
	if config.OllamaURL == "" {
		config.OllamaURL = "http://127.0.0.1:11434"
	}
	if config.OllamaLaunch == "" {
		config.OllamaLaunch = "/data/dongbo/bin/ollama-serve.sh"
	}
	api, err := NewAPIClient(config.APIBaseURL, config.Token)
	if err != nil {
		return err
	}
	generator, err := newConfiguredOllamaGenerator(config.OllamaURL, config.OllamaToken, config.OllamaLaunch, config.Model)
	if err != nil {
		return err
	}
	config.Logger.Info("agent worker started", "worker_id", config.WorkerID, "model", config.Model)
	for {
		if err := ctx.Err(); err != nil {
			return nil
		}
		job, found, err := api.Claim(ctx, chat.KindAgent, config.WorkerID)
		if err != nil {
			config.Logger.Error("claiming agent job failed", "error", err)
			if !wait(ctx, 5*time.Second) {
				return nil
			}
			continue
		}
		if !found {
			if !wait(ctx, 5*time.Second) {
				return nil
			}
			continue
		}
		config.Logger.Info("processing chat job", "job_id", job.ID, "worker_id", config.WorkerID)
		generateContext, cancel := context.WithTimeout(ctx, 5*time.Minute)
		output, generateErr := generator.Generate(generateContext, job.Messages)
		cancel()
		if generateErr != nil {
			config.Logger.Error("generating chat response failed", "job_id", job.ID, "error", generateErr)
			if err := api.Fail(ctx, chat.KindAgent, config.WorkerID, job.ID, "inference_failed"); err != nil {
				config.Logger.Error("reporting failed chat job failed", "job_id", job.ID, "error", err)
			}
			if !wait(ctx, 5*time.Second) {
				return nil
			}
			continue
		}
		if err := api.Complete(ctx, chat.KindAgent, config.WorkerID, job.ID, output); err != nil {
			config.Logger.Error("submitting chat response failed", "job_id", job.ID, "error", err)
		}
	}
}

type ollamaGenerator struct {
	endpoint string
	launcher string
	model    string
	client   *http.Client
}

func newOllamaGenerator(endpoint, launcher, model string) (*ollamaGenerator, error) {
	parsed, err := url.Parse(endpoint)
	if err != nil || parsed.Scheme != "http" || parsed.Host == "" || parsed.User != nil ||
		parsed.RawQuery != "" || parsed.Fragment != "" ||
		(parsed.Path != "" && parsed.Path != "/") || !isLoopback(parsed.Hostname()) {
		return nil, fmt.Errorf("Ollama URL must use HTTP on loopback")
	}
	if strings.TrimSpace(launcher) == "" || strings.TrimSpace(model) == "" {
		return nil, fmt.Errorf("Ollama launcher and model are required")
	}
	return &ollamaGenerator{
		endpoint: strings.TrimRight(endpoint, "/"),
		launcher: launcher,
		model:    model,
		client:   &http.Client{Timeout: 5 * time.Minute},
	}, nil
}

func newConfiguredOllamaGenerator(endpoint, token, launcher, model string) (responseGenerator, error) {
	parsed, err := url.Parse(endpoint)
	if err != nil {
		return nil, fmt.Errorf("parse Ollama URL: %w", err)
	}
	if parsed.Scheme == "http" && isLoopback(parsed.Hostname()) {
		if strings.TrimSpace(token) != "" {
			return nil, fmt.Errorf("do not configure a remote Ollama token for loopback inference")
		}
		return newOllamaGenerator(endpoint, launcher, model)
	}
	return newRemoteOllamaGenerator(endpoint, token, model)
}

func (g *ollamaGenerator) Generate(ctx context.Context, history []chat.ContextMessage) (string, error) {
	address := strings.TrimPrefix(g.endpoint, "http://")
	connection, err := net.DialTimeout("tcp", address, 500*time.Millisecond)
	if err == nil {
		_ = connection.Close()
		return "", fmt.Errorf("Ollama is already listening on loopback; refusing to use an unverified server")
	}
	var operationError net.Error
	if !errors.As(err, &operationError) && !errors.Is(err, os.ErrNotExist) {
		return "", fmt.Errorf("check local Ollama endpoint: %w", err)
	}

	command := exec.CommandContext(ctx, g.launcher)
	command.Stdout = io.Discard
	command.Stderr = io.Discard
	command.Env = append(os.Environ(), "OLLAMA_KEEP_ALIVE=0")
	if err := command.Start(); err != nil {
		return "", fmt.Errorf("start the loopback-only Ollama launcher: %w", err)
	}
	done := make(chan error, 1)
	go func() {
		defer close(done)
		done <- command.Wait()
	}()
	defer stopProcess(command, done)

	tags, err := g.waitForReady(ctx, done)
	if err != nil {
		return "", err
	}
	foundModel := false
	for _, model := range tags.Models {
		if model.Name == g.model {
			foundModel = true
			break
		}
	}
	if !foundModel {
		return "", fmt.Errorf("local Ollama model %q is not installed; refusing a registry pull", g.model)
	}

	return generateOllama(ctx, g.client, g.endpoint, g.model, "", history)
}

type remoteOllamaGenerator struct {
	endpoint string
	token    string
	model    string
	client   *http.Client
}

func newRemoteOllamaGenerator(endpoint, token, model string) (*remoteOllamaGenerator, error) {
	parsed, err := url.Parse(endpoint)
	if err != nil || parsed.Scheme != "https" || parsed.Host == "" || parsed.User != nil ||
		parsed.RawQuery != "" || parsed.Fragment != "" ||
		(parsed.Path != "" && parsed.Path != "/") {
		return nil, fmt.Errorf("remote Ollama URL must use HTTPS and cannot contain credentials, a path, query, or fragment")
	}
	if len(strings.TrimSpace(token)) < 32 {
		return nil, fmt.Errorf("remote Ollama bearer token must contain at least 32 bytes")
	}
	if strings.TrimSpace(model) == "" {
		return nil, fmt.Errorf("Ollama model is required")
	}
	return &remoteOllamaGenerator{
		endpoint: strings.TrimRight(endpoint, "/"),
		token:    strings.TrimSpace(token),
		model:    model,
		client: &http.Client{
			Timeout:   5 * time.Minute,
			Transport: &http.Transport{Proxy: nil},
			CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}, nil
}

func (g *remoteOllamaGenerator) Generate(ctx context.Context, history []chat.ContextMessage) (string, error) {
	return generateOllama(ctx, g.client, g.endpoint, g.model, g.token, history)
}

func generateOllama(
	ctx context.Context,
	client *http.Client,
	endpoint, model, token string,
	history []chat.ContextMessage,
) (string, error) {
	messages := make([]ollamaMessage, 0, len(history)+1)
	messages = append(messages, ollamaMessage{
		Role: "system",
		Content: "You are EKDBot, a coding assistant. Answer clearly and helpfully. " +
			"You cannot edit files, run commands, or inspect a repository in this chat; never claim that you have done so. " +
			"Do not request secrets. If a request needs workspace access or an external action, state that it requires a separately approved worker capability.",
	})
	for _, message := range history {
		if (message.Role == "user" || message.Role == "assistant") && strings.TrimSpace(message.Content) != "" {
			messages = append(messages, ollamaMessage{Role: message.Role, Content: message.Content})
		}
	}
	payload, err := json.Marshal(map[string]any{
		"model":    model,
		"messages": messages,
		"stream":   false,
		"options":  map[string]any{"num_predict": 1024, "temperature": 0.2},
	})
	if err != nil {
		return "", fmt.Errorf("encode Ollama request: %w", err)
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint+"/api/chat", bytes.NewReader(payload))
	if err != nil {
		return "", fmt.Errorf("create Ollama request: %w", err)
	}
	request.Header.Set("Content-Type", "application/json")
	if token != "" {
		request.Header.Set("Authorization", "Bearer "+token)
	}
	response, err := client.Do(request)
	if err != nil {
		return "", fmt.Errorf("call Ollama model: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return "", fmt.Errorf("Ollama model returned HTTP %d", response.StatusCode)
	}
	var result ollamaResponse
	if err := decodeOllamaResponse(response.Body, &result); err != nil {
		return "", fmt.Errorf("decode Ollama response: %w", err)
	}
	output := strings.TrimSpace(result.Message.Content)
	if output == "" {
		return "", fmt.Errorf("Ollama model returned an empty response")
	}
	return output, nil
}

func (g *ollamaGenerator) waitForReady(ctx context.Context, done <-chan error) (ollamaTags, error) {
	deadline := time.NewTimer(90 * time.Second)
	defer deadline.Stop()
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return ollamaTags{}, ctx.Err()
		case err := <-done:
			if err == nil {
				return ollamaTags{}, fmt.Errorf("Ollama exited before becoming ready")
			}
			return ollamaTags{}, fmt.Errorf("Ollama exited before becoming ready: %w", err)
		case <-deadline.C:
			return ollamaTags{}, fmt.Errorf("Ollama did not become ready within 90 seconds")
		case <-ticker.C:
			request, err := http.NewRequestWithContext(ctx, http.MethodGet, g.endpoint+"/api/tags", nil)
			if err != nil {
				return ollamaTags{}, fmt.Errorf("create Ollama health request: %w", err)
			}
			response, err := g.client.Do(request)
			if err != nil {
				continue
			}
			var tags ollamaTags
			decodeErr := decodeOllamaResponse(response.Body, &tags)
			_ = response.Body.Close()
			if response.StatusCode == http.StatusOK && decodeErr == nil {
				return tags, nil
			}
		}
	}
}

func decodeOllamaResponse(body io.Reader, target any) error {
	decoder := json.NewDecoder(io.LimitReader(body, 4<<20))
	return decoder.Decode(target)
}

func stopProcess(command *exec.Cmd, done <-chan error) {
	if command.Process == nil {
		return
	}
	_ = command.Process.Signal(os.Interrupt)
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		_ = command.Process.Kill()
		<-done
	}
}

func wait(ctx context.Context, duration time.Duration) bool {
	timer := time.NewTimer(duration)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}
