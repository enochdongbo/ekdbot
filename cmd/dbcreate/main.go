package main

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"time"

	"ekdbot/control-plane/internal/config"
	"github.com/jackc/pgx/v5"
)

const databaseName = "ekdbot"

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	if err := config.LoadLocalEnv(); err != nil {
		return err
	}
	databaseURL, err := config.ReadDatabaseURL()
	if err != nil {
		return err
	}
	parsed, err := url.Parse(databaseURL)
	if err != nil {
		return errors.New("DATABASE_URL must be a valid PostgreSQL URL")
	}
	if parsed.Path != "/"+databaseName {
		return errors.New("DATABASE_URL must target the database named ekdbot")
	}
	parsed.Path = "/postgres"
	parsed.RawPath = ""

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	connection, err := pgx.Connect(ctx, parsed.String())
	if err != nil {
		return fmt.Errorf("connect to PostgreSQL maintenance database: %w", err)
	}
	defer func() {
		_ = connection.Close(context.Background())
	}()

	var exists bool
	if err := connection.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM pg_database WHERE datname = $1
		)
	`, databaseName).Scan(&exists); err != nil {
		return fmt.Errorf("check EKDBot database: %w", err)
	}
	if exists {
		fmt.Println("Database ekdbot already exists; no change made.")
		return nil
	}
	if _, err := connection.Exec(ctx, "CREATE DATABASE ekdbot"); err != nil {
		return fmt.Errorf("create EKDBot database: %w", err)
	}
	fmt.Println("Database ekdbot created.")
	return nil
}
