package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadRequiresLoopbackAndProtectedCredentials(t *testing.T) {
	directory := t.TempDir()
	databaseFile := writeCredential(t, directory, "database-url", "postgresql://localhost/ekdbot")
	tokenFile := writeCredential(t, directory, "api-token", strings.Repeat("t", 32))

	t.Setenv("EKDBOT_DATABASE_URL_FILE", databaseFile)
	t.Setenv("EKDBOT_API_TOKEN_FILE", tokenFile)
	t.Setenv("EKDBOT_TENANT_ID", "owner")
	t.Setenv("EKDBOT_ACTOR_ID", "owner")
	t.Setenv("EKDBOT_LISTEN_ADDR", "")

	config, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if config.ListenAddr != "127.0.0.1:8080" {
		t.Fatalf("ListenAddr = %q", config.ListenAddr)
	}
	if config.APIToken != strings.Repeat("t", 32) {
		t.Fatal("API token was not loaded from the protected credential file")
	}
}

func TestLoadRejectsNonLoopbackAddress(t *testing.T) {
	directory := t.TempDir()
	t.Setenv("EKDBOT_DATABASE_URL_FILE", writeCredential(t, directory, "database-url", "postgresql://localhost/ekdbot"))
	t.Setenv("EKDBOT_API_TOKEN_FILE", writeCredential(t, directory, "api-token", strings.Repeat("t", 32)))
	t.Setenv("EKDBOT_TENANT_ID", "owner")
	t.Setenv("EKDBOT_ACTOR_ID", "owner")
	t.Setenv("EKDBOT_LISTEN_ADDR", "0.0.0.0:8080")

	if _, err := Load(); err == nil {
		t.Fatal("Load accepted a non-loopback listen address")
	}
}

func TestLoadRejectsReadableCredentialFile(t *testing.T) {
	directory := t.TempDir()
	databaseFile := writeCredential(t, directory, "database-url", "postgresql://localhost/ekdbot")
	tokenFile := writeCredential(t, directory, "api-token", strings.Repeat("t", 32))
	if err := os.Chmod(tokenFile, 0o644); err != nil {
		t.Fatal(err)
	}

	t.Setenv("EKDBOT_DATABASE_URL_FILE", databaseFile)
	t.Setenv("EKDBOT_API_TOKEN_FILE", tokenFile)
	t.Setenv("EKDBOT_TENANT_ID", "owner")
	t.Setenv("EKDBOT_ACTOR_ID", "owner")
	t.Setenv("EKDBOT_LISTEN_ADDR", "")

	if _, err := Load(); err == nil {
		t.Fatal("Load accepted a credential file readable by other users")
	}
}

func TestReadDatabaseURLRejectsRemoteHost(t *testing.T) {
	directory := t.TempDir()
	path := writeCredential(t, directory, "database-url", "postgresql://db.example.test/ekdbot")
	t.Setenv("EKDBOT_DATABASE_URL_FILE", path)

	if _, err := ReadDatabaseURL(); err == nil {
		t.Fatal("ReadDatabaseURL accepted a remote PostgreSQL host")
	}
}

func writeCredential(t *testing.T, directory, name, value string) string {
	t.Helper()
	path := filepath.Join(directory, name)
	if err := os.WriteFile(path, []byte(value), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}
