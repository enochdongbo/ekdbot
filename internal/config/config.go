package config

import (
	"errors"
	"fmt"
	"net"
	"net/mail"
	"net/url"
	"os"
	"strconv"
	"strings"

	"github.com/joho/godotenv"
)

type Config struct {
	ListenAddr        string
	DatabaseURL       string
	APIToken          string
	AgentWorkerToken  string
	SpeechWorkerToken string
	TenantID          string
	ActorID           string
	OwnerEmail        string
	PublicURL         string
	EmailAPIKey       string
	EmailAPIURL       string
	EmailFrom         string
}

func LoadLocalEnv() error {
	err := godotenv.Load()
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

func Load() (Config, error) {
	databaseURL, err := ReadDatabaseURL()
	if err != nil {
		return Config{}, err
	}
	apiToken, err := ReadOptionalSecret("EKDBOT_API_TOKEN", "EKDBOT_API_TOKEN_FILE")
	if err != nil {
		return Config{}, err
	}
	if apiToken != "" && len(apiToken) < 32 {
		return Config{}, fmt.Errorf("EKDBOT_API_TOKEN or its credential file must contain at least 32 bytes")
	}
	agentWorkerToken, err := ReadOptionalSecret("EKDBOT_AGENT_WORKER_TOKEN", "EKDBOT_AGENT_WORKER_TOKEN_FILE")
	if err != nil {
		return Config{}, err
	}
	if agentWorkerToken != "" && len(agentWorkerToken) < 32 {
		return Config{}, fmt.Errorf("EKDBOT_AGENT_WORKER_TOKEN or its credential file must contain at least 32 bytes")
	}
	speechWorkerToken, err := ReadOptionalSecret("EKDBOT_SPEECH_WORKER_TOKEN", "EKDBOT_SPEECH_WORKER_TOKEN_FILE")
	if err != nil {
		return Config{}, err
	}
	if speechWorkerToken != "" && len(speechWorkerToken) < 32 {
		return Config{}, fmt.Errorf("EKDBOT_SPEECH_WORKER_TOKEN or its credential file must contain at least 32 bytes")
	}

	tenantID, err := configuredIdentifier("EKDBOT_TENANT_ID", "owner")
	if err != nil {
		return Config{}, err
	}
	actorID, err := configuredIdentifier("EKDBOT_ACTOR_ID", "owner")
	if err != nil {
		return Config{}, err
	}

	listenAddr, err := listenAddress()
	if err != nil {
		return Config{}, err
	}

	ownerEmail, err := configuredEmail("EKDBOT_OWNER_EMAIL", "")
	if err != nil {
		return Config{}, err
	}
	publicURL := strings.TrimRight(strings.TrimSpace(os.Getenv("EKDBOT_PUBLIC_URL")), "/")
	if publicURL == "" {
		publicURL = strings.TrimRight(strings.TrimSpace(os.Getenv("APP_BASE_URL")), "/")
	}
	if publicURL == "" {
		publicURL = "https://ekdbot.ekddigital.com"
	}
	if err := validatePublicURL(publicURL); err != nil {
		return Config{}, err
	}

	emailAPIKey := strings.TrimSpace(os.Getenv("EKDSEND_API_KEY"))
	emailAPIURL := strings.TrimSpace(os.Getenv("EKDSEND_API_URL"))
	emailFrom := strings.TrimSpace(os.Getenv("EKDSEND_FROM"))
	if emailAPIKey != "" || emailFrom != "" {
		if emailAPIKey == "" || emailFrom == "" {
			return Config{}, fmt.Errorf("EKDSEND_API_KEY and EKDSEND_FROM must be configured together")
		}
		if _, err := mail.ParseAddress(emailFrom); err != nil || strings.ContainsAny(emailFrom, "\r\n") {
			return Config{}, fmt.Errorf("EKDSEND_FROM must be a valid email address")
		}
	}

	return Config{
		ListenAddr:        listenAddr,
		DatabaseURL:       databaseURL,
		APIToken:          apiToken,
		AgentWorkerToken:  agentWorkerToken,
		SpeechWorkerToken: speechWorkerToken,
		TenantID:          tenantID,
		ActorID:           actorID,
		OwnerEmail:        ownerEmail,
		PublicURL:         publicURL,
		EmailAPIKey:       emailAPIKey,
		EmailAPIURL:       emailAPIURL,
		EmailFrom:         emailFrom,
	}, nil
}

func ReadDatabaseURL() (string, error) {
	value := strings.TrimSpace(os.Getenv("DATABASE_URL"))
	if value == "" {
		var err error
		value, err = readSecretFile("EKDBOT_DATABASE_URL_FILE")
		if err != nil {
			return "", err
		}
	}
	parsed, err := url.Parse(value)
	if err != nil || (parsed.Scheme != "postgres" && parsed.Scheme != "postgresql") || parsed.Host == "" {
		return "", fmt.Errorf("DATABASE_URL or EKDBOT_DATABASE_URL_FILE must contain a PostgreSQL URL")
	}
	host := parsed.Hostname()
	ip := net.ParseIP(host)
	isLocal := strings.EqualFold(host, "localhost") || (ip != nil && ip.IsLoopback())
	if !isLocal {
		query := parsed.Query()
		switch strings.ToLower(query.Get("sslmode")) {
		case "require", "verify-ca", "verify-full":
		case "":
			query.Set("sslmode", "require")
			parsed.RawQuery = query.Encode()
			value = parsed.String()
		default:
			return "", fmt.Errorf("remote DATABASE_URL must use PostgreSQL TLS")
		}
	}
	return value, nil
}

func ReadOptionalSecret(environmentVariable, fileVariable string) (string, error) {
	value := strings.TrimSpace(os.Getenv(environmentVariable))
	if value != "" {
		return value, nil
	}
	if strings.TrimSpace(os.Getenv(fileVariable)) == "" {
		return "", nil
	}
	return readSecretFile(fileVariable)
}

func readSecretFile(variable string) (string, error) {
	path := strings.TrimSpace(os.Getenv(variable))
	if path == "" {
		return "", fmt.Errorf("%s is required", variable)
	}

	info, err := os.Lstat(path)
	if err != nil {
		return "", fmt.Errorf("read %s: credential file is unavailable", variable)
	}
	if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
		return "", fmt.Errorf("%s must point to a regular, non-symlink file", variable)
	}
	if info.Mode().Perm()&0o077 != 0 {
		return "", fmt.Errorf("%s credential file must not be accessible by group or other users", variable)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("read %s: credential file is unavailable", variable)
	}
	value := strings.TrimSpace(string(data))
	if value == "" {
		return "", fmt.Errorf("%s credential file is empty", variable)
	}
	return value, nil
}

func configuredIdentifier(variable, fallback string) (string, error) {
	value := strings.TrimSpace(os.Getenv(variable))
	if value == "" {
		value = fallback
	}
	if len(value) > 128 {
		return "", fmt.Errorf("%s must be an identifier of 1-128 characters", variable)
	}
	for _, char := range value {
		if !(char >= 'a' && char <= 'z') &&
			!(char >= 'A' && char <= 'Z') &&
			!(char >= '0' && char <= '9') &&
			!strings.ContainsRune("._:-", char) {
			return "", fmt.Errorf("%s contains an unsupported character", variable)
		}
	}
	return value, nil
}

func configuredEmail(variable, fallback string) (string, error) {
	value := strings.TrimSpace(os.Getenv(variable))
	if value == "" {
		value = fallback
	}
	if value == "" {
		return "", fmt.Errorf("%s must be set to enable email sign-in", variable)
	}
	if strings.ContainsAny(value, "\r\n") {
		return "", fmt.Errorf("%s must be a valid email address", variable)
	}
	parsed, err := mail.ParseAddress(value)
	if err != nil || !strings.EqualFold(parsed.Address, value) {
		return "", fmt.Errorf("%s must be a valid email address", variable)
	}
	return strings.ToLower(parsed.Address), nil
}

func listenAddress() (string, error) {
	address := strings.TrimSpace(os.Getenv("EKDBOT_LISTEN_ADDR"))
	if address == "" {
		if port := strings.TrimSpace(os.Getenv("PORT")); port != "" {
			address = ":" + port
		} else {
			address = "127.0.0.1:8080"
		}
	}
	if err := validateListenAddress(address); err != nil {
		return "", err
	}
	return address, nil
}

func validateListenAddress(address string) error {
	host, portText, err := net.SplitHostPort(address)
	if err != nil {
		return fmt.Errorf("EKDBOT_LISTEN_ADDR or PORT must contain a valid host and port")
	}
	if host != "" {
		ip := net.ParseIP(host)
		if ip == nil || !ip.IsLoopback() {
			return fmt.Errorf("EKDBOT_LISTEN_ADDR must use a loopback IP; use platform PORT binding for hosted runtime")
		}
	}
	port, err := strconv.Atoi(portText)
	if err != nil || port < 1 || port > 65535 {
		return fmt.Errorf("EKDBOT_LISTEN_ADDR or PORT must include a valid port")
	}
	return nil
}

func validatePublicURL(value string) error {
	parsed, err := url.Parse(value)
	if err != nil || parsed.Host == "" || parsed.User != nil || parsed.RawQuery != "" ||
		parsed.Fragment != "" || (parsed.Path != "" && parsed.Path != "/") {
		return fmt.Errorf("EKDBOT_PUBLIC_URL must be an origin without credentials, path, query, or fragment")
	}
	if parsed.Scheme != "https" && !(parsed.Scheme == "http" && isLoopback(parsed.Hostname())) {
		return fmt.Errorf("EKDBOT_PUBLIC_URL must use HTTPS except for loopback development")
	}
	return nil
}

func isLoopback(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
