package main

import (
	"context"
	"fmt"
	"os"
	"time"

	"ekdbot/control-plane/internal/config"
	"ekdbot/control-plane/internal/store"
)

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
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	applied, err := store.Migrate(ctx, databaseURL)
	if err != nil {
		return err
	}
	fmt.Printf("Migrations applied: %d\n", applied)
	return nil
}
