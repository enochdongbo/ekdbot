package config

import (
	"fmt"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"
)

type Config struct {
	ListenAddr  string
	DatabaseURL string
	APIToken    string
	TenantID    string
	ActorID     string
}

func Load() (Config, error) {
	databaseURL, err := ReadDatabaseURL()
	if err != nil {
		return Config{}, err
	}
	apiToken, err := readSecretFile("EKDBOT_API_TOKEN_FILE")
	if err != nil {
		return Config{}, err
	}
	if len(apiToken) < 32 {
		return Config{}, fmt.Errorf("EKDBOT_API_TOKEN_FILE must contain at least 32 bytes")
	}

	tenantID, err := requiredIdentifier("EKDBOT_TENANT_ID")
	if err != nil {
		return Config{}, err
	}
	actorID, err := requiredIdentifier("EKDBOT_ACTOR_ID")
	if err != nil {
		return Config{}, err
	}

	listenAddr := strings.TrimSpace(os.Getenv("EKDBOT_LISTEN_ADDR"))
	if listenAddr == "" {
		listenAddr = "127.0.0.1:8080"
	}
	if err := validateLoopbackAddress(listenAddr); err != nil {
		return Config{}, err
	}

	return Config{
		ListenAddr:  listenAddr,
		DatabaseURL: databaseURL,
		APIToken:    apiToken,
		TenantID:    tenantID,
		ActorID:     actorID,
	}, nil
}

func ReadDatabaseURL() (string, error) {
	value, err := readSecretFile("EKDBOT_DATABASE_URL_FILE")
	if err != nil {
		return "", err
	}
	parsed, err := url.Parse(value)
	if err != nil || (parsed.Scheme != "postgres" && parsed.Scheme != "postgresql") || parsed.Host == "" {
		return "", fmt.Errorf("EKDBOT_DATABASE_URL_FILE must contain a PostgreSQL URL")
	}
	host := parsed.Hostname()
	ip := net.ParseIP(host)
	if !strings.EqualFold(host, "localhost") && (ip == nil || !ip.IsLoopback()) {
		return "", fmt.Errorf("EKDBOT_DATABASE_URL_FILE must point to a PostgreSQL service on this host")
	}
	return value, nil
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

func requiredIdentifier(variable string) (string, error) {
	value := strings.TrimSpace(os.Getenv(variable))
	if value == "" || len(value) > 128 {
		return "", fmt.Errorf("%s must be set to an identifier of 1-128 characters", variable)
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

func validateLoopbackAddress(address string) error {
	host, portText, err := net.SplitHostPort(address)
	if err != nil {
		return fmt.Errorf("EKDBOT_LISTEN_ADDR must be a loopback IP and port")
	}
	ip := net.ParseIP(host)
	if ip == nil || !ip.IsLoopback() {
		return fmt.Errorf("EKDBOT_LISTEN_ADDR must use a loopback IP; network exposure is disabled")
	}
	port, err := strconv.Atoi(portText)
	if err != nil || port < 1 || port > 65535 {
		return fmt.Errorf("EKDBOT_LISTEN_ADDR must include a valid port")
	}
	return nil
}
