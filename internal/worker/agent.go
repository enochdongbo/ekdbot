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
	"path/filepath"
	"strings"
	"time"

	"ekdbot/control-plane/internal/chat"
)

type AgentConfig struct {
	APIBaseURL              string
	Token                   string
	WorkerID                string
	Model                   string
	OllamaURL               string
	OllamaToken             string
	OllamaLaunch            string
	OllamaSSHKeyFile        string
	OllamaSSHKnownHostsFile string
	Logger                  *slog.Logger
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

const (
	ollamaSSHTunnelLocalEndpoint = "http://127.0.0.1:11435"
	ollamaSSHTunnelForward       = "127.0.0.1:11435:127.0.0.1:11434"
	ollamaSSHSessionLauncher     = "/data/dongbo/bin/ekdbot-ollama-session.sh"
)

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
		if strings.HasPrefix(config.OllamaURL, "ssh://") {
			config.OllamaLaunch = ollamaSSHSessionLauncher
		}
	}
	api, err := NewAPIClient(config.APIBaseURL, config.Token)
	if err != nil {
		return err
	}
	generator, err := newConfiguredOllamaGenerator(
		config.OllamaURL,
		config.OllamaToken,
		config.OllamaLaunch,
		config.Model,
		config.OllamaSSHKeyFile,
		config.OllamaSSHKnownHostsFile,
	)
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

type sshTunnelOllamaGenerator struct {
	target         string
	remoteCommand  string
	keyFile        string
	knownHostsFile string
	sshPath        string
	model          string
	client         *http.Client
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

func newConfiguredOllamaGenerator(endpoint, token, launcher, model, sshKeyFile, knownHostsFile string) (responseGenerator, error) {
	parsed, err := url.Parse(endpoint)
	if err != nil {
		return nil, fmt.Errorf("parse Ollama URL: %w", err)
	}
	if parsed.Scheme == "ssh" {
		if strings.TrimSpace(token) != "" {
			return nil, fmt.Errorf("do not configure an Ollama bearer token for SSH tunnel inference")
		}
		return newSSHTunnelOllamaGenerator(endpoint, sshKeyFile, knownHostsFile, launcher, model)
	}
	if parsed.Scheme == "http" && isLoopback(parsed.Hostname()) {
		if strings.TrimSpace(token) != "" {
			return nil, fmt.Errorf("do not configure a remote Ollama token for loopback inference")
		}
		return newOllamaGenerator(endpoint, launcher, model)
	}
	return newRemoteOllamaGenerator(endpoint, token, model)
}

func newSSHTunnelOllamaGenerator(endpoint, keyFile, knownHostsFile, remoteCommand, model string) (*sshTunnelOllamaGenerator, error) {
	parsed, err := url.Parse(endpoint)
	if err != nil || parsed.Scheme != "ssh" || parsed.Host == "" ||
		parsed.User == nil || parsed.User.Username() == "" || parsed.User.Username() != parsed.User.String() ||
		parsed.RawQuery != "" || parsed.ForceQuery || parsed.Fragment != "" ||
		(parsed.Path != "" && parsed.Path != "/") ||
		(parsed.Port() != "" && parsed.Port() != "22") {
		return nil, fmt.Errorf("Ollama SSH URL must be ssh://user@private-ip with no credentials, path, query, or custom port")
	}
	username := parsed.User.Username()
	if !validSSHUsername(username) {
		return nil, fmt.Errorf("Ollama SSH URL contains an invalid user")
	}
	hostIP := net.ParseIP(parsed.Hostname())
	if hostIP == nil || hostIP.To4() == nil || !hostIP.IsPrivate() {
		return nil, fmt.Errorf("Ollama SSH host must be a private IPv4 address")
	}
	if strings.TrimSpace(model) == "" {
		return nil, fmt.Errorf("Ollama model is required")
	}
	if !validRemoteCommand(remoteCommand) {
		return nil, fmt.Errorf("Ollama SSH launcher must be a safe absolute executable path")
	}
	if err := validateSSHIdentityFile(keyFile); err != nil {
		return nil, err
	}
	if err := validateKnownHostsFile(knownHostsFile); err != nil {
		return nil, err
	}
	sshPath, err := exec.LookPath("ssh")
	if err != nil {
		return nil, fmt.Errorf("find OpenSSH client: %w", err)
	}
	return &sshTunnelOllamaGenerator{
		target:         username + "@" + hostIP.String(),
		remoteCommand:  remoteCommand,
		keyFile:        keyFile,
		knownHostsFile: knownHostsFile,
		sshPath:        sshPath,
		model:          model,
		client: &http.Client{
			Timeout:   5 * time.Minute,
			Transport: &http.Transport{Proxy: nil},
		},
	}, nil
}

func validSSHUsername(username string) bool {
	for index, char := range username {
		letter := char >= 'a' && char <= 'z' || char >= 'A' && char <= 'Z'
		if index == 0 {
			if !letter && char != '_' {
				return false
			}
			continue
		}
		if !letter && (char < '0' || char > '9') && char != '_' && char != '-' {
			return false
		}
	}
	return username != ""
}

func validRemoteCommand(command string) bool {
	if !filepath.IsAbs(command) || filepath.Clean(command) != command || command == "/" {
		return false
	}
	for _, char := range command {
		if (char >= 'a' && char <= 'z') || (char >= 'A' && char <= 'Z') ||
			(char >= '0' && char <= '9') || char == '/' || char == '.' || char == '_' || char == '-' {
			continue
		}
		return false
	}
	return true
}

func validateSSHIdentityFile(path string) error {
	if !filepath.IsAbs(path) {
		return fmt.Errorf("Ollama SSH identity file must be an absolute path")
	}
	info, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("read Ollama SSH identity file: %w", err)
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
		return fmt.Errorf("Ollama SSH identity file must be a regular file with mode 0600 or stricter")
	}
	return nil
}

func validateKnownHostsFile(path string) error {
	if !filepath.IsAbs(path) {
		return fmt.Errorf("Ollama SSH known-hosts file must be an absolute path")
	}
	info, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("read Ollama SSH known-hosts file: %w", err)
	}
	if !info.Mode().IsRegular() || info.Size() == 0 || info.Mode().Perm()&0022 != 0 {
		return fmt.Errorf("Ollama SSH known-hosts file must be a non-empty regular file not writable by group or others")
	}
	return nil
}

func (g *sshTunnelOllamaGenerator) sshArgs() []string {
	return []string{
		"-F", "/dev/null",
		"-T",
		"-o", "BatchMode=yes",
		"-o", "StrictHostKeyChecking=yes",
		"-o", "GlobalKnownHostsFile=/dev/null",
		"-o", "UserKnownHostsFile=" + g.knownHostsFile,
		"-o", "UpdateHostKeys=no",
		"-o", "IdentitiesOnly=yes",
		"-o", "PasswordAuthentication=no",
		"-o", "KbdInteractiveAuthentication=no",
		"-o", "PreferredAuthentications=publickey",
		"-o", "ForwardAgent=no",
		"-o", "PermitLocalCommand=no",
		"-o", "RequestTTY=no",
		"-o", "ExitOnForwardFailure=yes",
		"-o", "ConnectTimeout=10",
		"-o", "ServerAliveInterval=30",
		"-o", "ServerAliveCountMax=3",
		"-i", g.keyFile,
		"-p", "22",
		"-L", ollamaSSHTunnelForward,
		g.target,
		"OLLAMA_KEEP_ALIVE=0 " + g.remoteCommand,
	}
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

	tags, err := waitForOllamaReady(ctx, g.client, g.endpoint, done)
	if err != nil {
		return "", err
	}
	if err := requireInstalledModel(tags, g.model); err != nil {
		return "", err
	}

	return generateOllama(ctx, g.client, g.endpoint, g.model, "", history)
}

func (g *sshTunnelOllamaGenerator) Generate(ctx context.Context, history []chat.ContextMessage) (output string, generateErr error) {
	address := strings.TrimPrefix(ollamaSSHTunnelLocalEndpoint, "http://")
	connection, err := net.DialTimeout("tcp", address, 500*time.Millisecond)
	if err == nil {
		_ = connection.Close()
		return "", fmt.Errorf("Ollama SSH tunnel port is already in use; refusing an unverified local service")
	}
	var operationError net.Error
	if !errors.As(err, &operationError) && !errors.Is(err, os.ErrNotExist) {
		return "", fmt.Errorf("check Ollama SSH tunnel port: %w", err)
	}

	command := exec.CommandContext(ctx, g.sshPath, g.sshArgs()...)
	command.Stdout = io.Discard
	command.Stderr = io.Discard
	stdin, err := command.StdinPipe()
	if err != nil {
		return "", fmt.Errorf("open Ollama SSH session input: %w", err)
	}
	if err := command.Start(); err != nil {
		_ = stdin.Close()
		return "", fmt.Errorf("start Ollama SSH tunnel: %w", err)
	}
	done := make(chan error, 1)
	go func() {
		defer close(done)
		done <- command.Wait()
	}()
	defer func() {
		g.client.CloseIdleConnections()
		if err := stopSSHTunnel(command, stdin, done); err != nil {
			resultErr := fmt.Errorf("close Ollama SSH session: %w", err)
			generateErr = errors.Join(generateErr, resultErr)
		}
	}()

	tags, err := waitForOllamaReady(ctx, g.client, ollamaSSHTunnelLocalEndpoint, done)
	if err != nil {
		return "", err
	}
	if err := requireInstalledModel(tags, g.model); err != nil {
		return "", err
	}
	return generateOllama(ctx, g.client, ollamaSSHTunnelLocalEndpoint, g.model, "", history)
}

func requireInstalledModel(tags ollamaTags, modelName string) error {
	for _, model := range tags.Models {
		if model.Name == modelName {
			return nil
		}
	}
	return fmt.Errorf("Ollama model %q is not installed; refusing a registry pull", modelName)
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

func waitForOllamaReady(ctx context.Context, client *http.Client, endpoint string, done <-chan error) (ollamaTags, error) {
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
			request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint+"/api/tags", nil)
			if err != nil {
				return ollamaTags{}, fmt.Errorf("create Ollama health request: %w", err)
			}
			response, err := client.Do(request)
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

func stopSSHTunnel(command *exec.Cmd, stdin io.Closer, done <-chan error) error {
	var closeErr error
	if err := stdin.Close(); err != nil && !errors.Is(err, os.ErrClosed) {
		closeErr = fmt.Errorf("close remote session input: %w", err)
	}
	select {
	case processErr := <-done:
		return errors.Join(closeErr, processErr)
	case <-time.After(10 * time.Second):
	}

	var signalErr error
	if err := command.Process.Signal(os.Interrupt); err != nil && !errors.Is(err, os.ErrProcessDone) {
		signalErr = fmt.Errorf("interrupt SSH process: %w", err)
	}
	select {
	case processErr := <-done:
		return errors.Join(closeErr, signalErr, processErr)
	case <-time.After(5 * time.Second):
	}

	killErr := command.Process.Kill()
	processErr := <-done
	return errors.Join(
		closeErr,
		signalErr,
		fmt.Errorf("SSH session did not stop after closing remote input"),
		killErr,
		processErr,
	)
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
