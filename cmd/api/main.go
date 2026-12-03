package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"ekdbot/control-plane/internal/auth"
	"ekdbot/control-plane/internal/config"
	"ekdbot/control-plane/internal/email"
	"ekdbot/control-plane/internal/httpapi"
	"ekdbot/control-plane/internal/store"
	"ekdbot/control-plane/internal/website"
)

func main() {
	if err := run(); err != nil {
		slog.Error("EKDBot API stopped", "error", err)
		os.Exit(1)
	}
}

func run() error {
	if err := config.LoadLocalEnv(); err != nil {
		return err
	}

	logger := slog.New(slog.NewJSONHandler(os.Stderr, nil))
	cfg, err := config.Load()
	if err != nil {
		return err
	}

	startupContext, cancelStartup := context.WithTimeout(context.Background(), 10*time.Second)
	repository, err := store.NewPostgres(startupContext, cfg.DatabaseURL)
	cancelStartup()
	if err != nil {
		return err
	}
	defer repository.Close()

	var mailer auth.MagicLinkMailer
	if cfg.EmailAPIKey != "" {
		emailClient, err := email.NewClient(email.Config{
			APIKey: cfg.EmailAPIKey,
			APIURL: cfg.EmailAPIURL,
			From:   cfg.EmailFrom,
		})
		if err != nil {
			return err
		}
		mailer = emailClient
	}
	login, err := auth.NewMagicLinkService(repository, mailer, cfg.OwnerEmail, cfg.PublicURL)
	if err != nil {
		return err
	}
	site, err := website.New()
	if err != nil {
		return err
	}

	handler := httpapi.NewWithOptions(
		repository,
		cfg.APIToken,
		auth.Principal{TenantID: cfg.TenantID, ActorID: cfg.ActorID},
		logger,
		httpapi.Options{
			Login:             login,
			ChatRepository:    repository,
			AgentWorkerToken:  cfg.AgentWorkerToken,
			SpeechWorkerToken: cfg.SpeechWorkerToken,
			Frontend:          site,
			SecureCookie:      strings.HasPrefix(cfg.PublicURL, "https://"),
		},
	).Handler()
	server := &http.Server{
		Addr:              cfg.ListenAddr,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    1 << 20,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	serveErrors := make(chan error, 1)
	go func() {
		logger.Info("EKDBot API listening", "address", cfg.ListenAddr)
		serveErrors <- server.ListenAndServe()
	}()

	select {
	case <-ctx.Done():
		shutdownContext, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdownContext); err != nil {
			return err
		}
		err := <-serveErrors
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		return nil
	case err := <-serveErrors:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	}
}
