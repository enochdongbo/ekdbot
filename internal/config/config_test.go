package config

import (
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadReadsProtectedLocalConfiguration(t *testing.T) {
	clearConfigEnv(t)
	directory := t.TempDir()
	databaseFile := writeCredential(t, directory, "database-url", "postgresql://localhost/ekdbot")
	tokenFile := writeCredential(t, directory, "api-token", strings.Repeat("t", 32))

	t.Setenv("DATABASE_URL", "")
	t.Setenv("EKDBOT_DATABASE_URL_FILE", databaseFile)
	t.Setenv("EKDBOT_API_TOKEN_FILE", tokenFile)
	t.Setenv("EKDBOT_OWNER_EMAIL", "owner@example.test")
	t.Setenv("EKDBOT_PUBLIC_URL", "")
	t.Setenv("APP_BASE_URL", "")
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
	if config.OwnerEmail != "owner@example.test" || config.PublicURL != "https://ekdbot.ekddigital.com" {
		t.Fatalf("unexpected auth configuration: owner=%q public_url=%q", config.OwnerEmail, config.PublicURL)
	}
}

func TestLoadRejectsNonLoopbackAddress(t *testing.T) {
	clearConfigEnv(t)
	directory := t.TempDir()
	t.Setenv("EKDBOT_DATABASE_URL_FILE", writeCredential(t, directory, "database-url", "postgresql://localhost/ekdbot"))
	t.Setenv("EKDBOT_API_TOKEN_FILE", writeCredential(t, directory, "api-token", strings.Repeat("t", 32)))
	t.Setenv("EKDBOT_OWNER_EMAIL", "owner@example.test")
	t.Setenv("EKDBOT_TENANT_ID", "owner")
	t.Setenv("EKDBOT_ACTOR_ID", "owner")
	t.Setenv("EKDBOT_LISTEN_ADDR", "0.0.0.0:8080")

	if _, err := Load(); err == nil {
		t.Fatal("Load accepted a non-loopback listen address")
	}
}

func TestLoadRejectsReadableCredentialFile(t *testing.T) {
	clearConfigEnv(t)
	directory := t.TempDir()
	databaseFile := writeCredential(t, directory, "database-url", "postgresql://localhost/ekdbot")
	tokenFile := writeCredential(t, directory, "api-token", strings.Repeat("t", 32))
	if err := os.Chmod(tokenFile, 0o644); err != nil {
		t.Fatal(err)
	}

	t.Setenv("EKDBOT_DATABASE_URL_FILE", databaseFile)
	t.Setenv("EKDBOT_API_TOKEN_FILE", tokenFile)
	t.Setenv("EKDBOT_OWNER_EMAIL", "owner@example.test")
	t.Setenv("EKDBOT_TENANT_ID", "owner")
	t.Setenv("EKDBOT_ACTOR_ID", "owner")
	t.Setenv("EKDBOT_LISTEN_ADDR", "")

	if _, err := Load(); err == nil {
		t.Fatal("Load accepted a credential file readable by other users")
	}
}

func TestReadDatabaseURLRequiresTLSForRemoteHost(t *testing.T) {
	clearConfigEnv(t)
	directory := t.TempDir()
	path := writeCredential(t, directory, "database-url", "postgresql://db.example.test/ekdbot")
	t.Setenv("DATABASE_URL", "")
	t.Setenv("EKDBOT_DATABASE_URL_FILE", path)

	value, err := ReadDatabaseURL()
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := url.Parse(value)
	if err != nil || parsed.Query().Get("sslmode") != "require" {
		t.Fatalf("remote PostgreSQL URL did not require TLS: %q", value)
	}
}

func TestReadDatabaseURLRejectsExplicitTLSDisable(t *testing.T) {
	clearConfigEnv(t)
	t.Setenv("DATABASE_URL", "postgresql://db.example.test/ekdbot?sslmode=disable")
	t.Setenv("EKDBOT_DATABASE_URL_FILE", "")

	if _, err := ReadDatabaseURL(); err == nil {
		t.Fatal("ReadDatabaseURL accepted a remote PostgreSQL URL with TLS disabled")
	}
}

func TestLoadUsesVercelPortAndEKDSendSettings(t *testing.T) {
	clearConfigEnv(t)
	t.Setenv("DATABASE_URL", "postgresql://db.example.test/ekdbot?sslmode=require")
	t.Setenv("EKDBOT_DATABASE_URL_FILE", "")
	t.Setenv("EKDBOT_API_TOKEN", "")
	t.Setenv("EKDBOT_API_TOKEN_FILE", "")
	t.Setenv("EKDBOT_AGENT_WORKER_TOKEN", strings.Repeat("a", 32))
	t.Setenv("EKDBOT_SPEECH_WORKER_TOKEN", strings.Repeat("s", 32))
	t.Setenv("EKDBOT_OWNER_EMAIL", "Enoch.Dongbo@ekddigital.com")
	t.Setenv("EKDBOT_PUBLIC_URL", "https://ekdbot.ekddigital.com")
	t.Setenv("PORT", "3000")
	t.Setenv("EKDBOT_LISTEN_ADDR", "")
	t.Setenv("EKDBOT_TENANT_ID", "")
	t.Setenv("EKDBOT_ACTOR_ID", "")
	t.Setenv("EKDSEND_API_KEY", "test-api-key")
	t.Setenv("EKDSEND_API_URL", "https://es.ekddigital.com/api/v1")
	t.Setenv("EKDSEND_FROM", "EKDBot <no-reply@ekddigital.com>")

	config, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if config.ListenAddr != ":3000" || config.OwnerEmail != "enoch.dongbo@ekddigital.com" {
		t.Fatalf("unexpected Vercel settings: address=%q owner=%q", config.ListenAddr, config.OwnerEmail)
	}
	if config.TenantID != "owner" || config.ActorID != "owner" {
		t.Fatalf("unexpected single-owner identity: tenant=%q actor=%q", config.TenantID, config.ActorID)
	}
	if config.EmailAPIKey != "test-api-key" || config.EmailAPIURL != "https://es.ekddigital.com/api/v1" {
		t.Fatal("EKDSend configuration was not loaded")
	}
	if config.AgentWorkerToken != strings.Repeat("a", 32) || config.SpeechWorkerToken != strings.Repeat("s", 32) {
		t.Fatal("worker credentials were not loaded")
	}
}

func TestLoadAllowsAnEKDSendURLWithoutEmailCredentials(t *testing.T) {
	clearConfigEnv(t)
	t.Setenv("DATABASE_URL", "postgresql://localhost/ekdbot")
	t.Setenv("EKDBOT_OWNER_EMAIL", "owner@example.test")
	t.Setenv("EKDSEND_API_URL", "https://es.ekddigital.com/api/v1")

	config, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if config.EmailAPIKey != "" || config.EmailFrom != "" {
		t.Fatal("email credentials unexpectedly enabled without a key and sender")
	}
}

func TestLoadRejectsShortWorkerTokens(t *testing.T) {
	clearConfigEnv(t)
	t.Setenv("DATABASE_URL", "postgresql://localhost/ekdbot")
	t.Setenv("EKDBOT_OWNER_EMAIL", "owner@example.test")
	t.Setenv("EKDBOT_AGENT_WORKER_TOKEN", "short")

	if _, err := Load(); err == nil {
		t.Fatal("Load accepted a worker token shorter than 32 bytes")
	}
}

func clearConfigEnv(t *testing.T) {
	t.Helper()
	for _, name := range []string{
		"DATABASE_URL",
		"EKDBOT_DATABASE_URL_FILE",
		"EKDBOT_API_TOKEN",
		"EKDBOT_API_TOKEN_FILE",
		"EKDBOT_AGENT_WORKER_TOKEN",
		"EKDBOT_AGENT_WORKER_TOKEN_FILE",
		"EKDBOT_SPEECH_WORKER_TOKEN",
		"EKDBOT_SPEECH_WORKER_TOKEN_FILE",
		"EKDBOT_TENANT_ID",
		"EKDBOT_ACTOR_ID",
		"EKDBOT_OWNER_EMAIL",
		"EKDBOT_PUBLIC_URL",
		"APP_BASE_URL",
		"EKDBOT_LISTEN_ADDR",
		"PORT",
		"EKDSEND_API_KEY",
		"EKDSEND_API_URL",
		"EKDSEND_FROM",
	} {
		t.Setenv(name, "")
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
