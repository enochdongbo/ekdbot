package main

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"ekdbot/control-plane/internal/config"
	"ekdbot/control-plane/internal/worker"
)

func main() {
	if err := run(); err != nil {
		slog.Error("EKDBot agent worker stopped", "error", err)
		os.Exit(1)
	}
}

func run() error {
	token, err := config.ReadOptionalSecret("EKDBOT_AGENT_WORKER_TOKEN", "EKDBOT_AGENT_WORKER_TOKEN_FILE")
	if err != nil {
		return err
	}
	if len(token) < 32 {
		return errors.New("EKDBOT_AGENT_WORKER_TOKEN or its protected file is required and must contain at least 32 bytes")
	}
	modelToken, err := config.ReadOptionalSecret("EKDBOT_OLLAMA_API_TOKEN", "EKDBOT_OLLAMA_API_TOKEN_FILE")
	if err != nil {
		return err
	}
	apiURL := strings.TrimSpace(os.Getenv("EKDBOT_API_URL"))
	if apiURL == "" {
		apiURL = "https://ekdbot.ekddigital.com"
	}
	ollamaURL := envOrDefault("EKDBOT_OLLAMA_URL", "http://127.0.0.1:11434")
	ollamaLauncher := strings.TrimSpace(os.Getenv("EKDBOT_OLLAMA_LAUNCHER"))
	if ollamaLauncher == "" {
		ollamaLauncher = "/data/dongbo/bin/ollama-serve.sh"
		if strings.HasPrefix(ollamaURL, "ssh://") {
			ollamaLauncher = "/data/dongbo/bin/ekdbot-ollama-session.sh"
		}
	}
	logger := slog.New(slog.NewJSONHandler(os.Stderr, nil))
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return worker.RunAgent(ctx, worker.AgentConfig{
		APIBaseURL:              apiURL,
		Token:                   token,
		WorkerID:                envOrDefault("EKDBOT_WORKER_ID", "spark-agent"),
		Model:                   envOrDefault("EKDBOT_OLLAMA_MODEL", "qwen3-coder:30b"),
		OllamaURL:               ollamaURL,
		OllamaToken:             modelToken,
		OllamaLaunch:            ollamaLauncher,
		OllamaSSHKeyFile:        strings.TrimSpace(os.Getenv("EKDBOT_OLLAMA_SSH_KEY_FILE")),
		OllamaSSHKnownHostsFile: strings.TrimSpace(os.Getenv("EKDBOT_OLLAMA_SSH_KNOWN_HOSTS_FILE")),
		Logger:                  logger,
	})
}

func envOrDefault(name, fallback string) string {
	value := strings.TrimSpace(os.Getenv(name))
	if value == "" {
		return fallback
	}
	return value
}
