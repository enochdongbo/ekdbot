package email

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"net/mail"
	"net/url"
	"strings"
	"time"
)

const (
	defaultAPIURL    = "https://es.ekddigital.com/api/v1"
	maxResponseBytes = 32 * 1024
)

var ErrNotConfigured = errors.New("EKDSend is not configured")

type Config struct {
	APIKey  string
	APIURL  string
	From    string
	Timeout time.Duration
}

type Client struct {
	apiKey     string
	endpoint   string
	from       string
	httpClient *http.Client
}

type requestError struct {
	statusCode int
	requestID  string
}

func (e *requestError) Error() string {
	if e.requestID == "" {
		return fmt.Sprintf("EKDSend returned HTTP %d", e.statusCode)
	}
	return fmt.Sprintf("EKDSend returned HTTP %d (request ID %s)", e.statusCode, e.requestID)
}

func NewClient(config Config) (*Client, error) {
	apiKey := strings.TrimSpace(config.APIKey)
	if apiKey == "" {
		return nil, ErrNotConfigured
	}
	if len(apiKey) > 512 || strings.ContainsAny(apiKey, " \t\r\n") {
		return nil, errors.New("invalid EKDSend API key configuration")
	}

	from, err := canonicalAddress(strings.TrimSpace(config.From))
	if err != nil {
		return nil, fmt.Errorf("invalid EKDSEND_FROM: %w", err)
	}
	apiURL := strings.TrimSpace(config.APIURL)
	if apiURL == "" {
		apiURL = defaultAPIURL
	}
	parsed, err := url.Parse(apiURL)
	if err != nil || parsed.Host == "" || parsed.User != nil ||
		parsed.RawQuery != "" || parsed.Fragment != "" {
		return nil, errors.New("invalid EKDSEND_API_URL")
	}
	if parsed.Scheme != "https" && !(parsed.Scheme == "http" && isLoopback(parsed.Hostname())) {
		return nil, errors.New("EKDSEND_API_URL must use HTTPS except for loopback development")
	}

	timeout := config.Timeout
	if timeout == 0 {
		timeout = 10 * time.Second
	}
	if timeout < time.Second || timeout > time.Minute {
		return nil, errors.New("EKDSend timeout must be between 1 second and 1 minute")
	}
	client := &http.Client{
		Timeout: timeout,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	return &Client{
		apiKey:     apiKey,
		endpoint:   strings.TrimRight(parsed.String(), "/") + "/send",
		from:       from,
		httpClient: client,
	}, nil
}

func (c *Client) SendMagicLink(ctx context.Context, recipient, link string) error {
	if _, err := canonicalAddress(recipient); err != nil {
		return fmt.Errorf("invalid sign-in recipient: %w", err)
	}
	if !strings.HasPrefix(link, "https://") && !strings.HasPrefix(link, "http://127.0.0.1") &&
		!strings.HasPrefix(link, "http://localhost") {
		return errors.New("sign-in link must use HTTPS except for loopback development")
	}
	digest := sha256.Sum256([]byte(link))
	return c.send(ctx, struct {
		Type           string   `json:"type"`
		To             []string `json:"to"`
		From           string   `json:"from"`
		Subject        string   `json:"subject"`
		Body           string   `json:"body"`
		Text           string   `json:"text"`
		Tags           []string `json:"tags"`
		IdempotencyKey string   `json:"idempotencyKey"`
	}{
		Type:           "email",
		To:             []string{recipient},
		From:           c.from,
		Subject:        "Your EKDBot sign-in link",
		Body:           "<p>Use this one-time link to sign in to EKDBot:</p><p><a href=\"" + html.EscapeString(link) + "\">Sign in to EKDBot</a></p><p>This link expires in 15 minutes and can only be used once. If you did not request it, you can ignore this email.</p>",
		Text:           "Use this one-time link to sign in to EKDBot: " + link + "\n\nThis link expires in 15 minutes and can only be used once. If you did not request it, you can ignore this email.",
		Tags:           []string{"ekdbot", "sign-in"},
		IdempotencyKey: "ekdbot-magic-link-" + hex.EncodeToString(digest[:]),
	})
}

func (c *Client) send(ctx context.Context, payload any) error {
	body, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("encode EKDSend request: %w", err)
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("create EKDSend request: %w", err)
	}
	request.Header.Set("Authorization", "Bearer "+c.apiKey)
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "application/json")

	response, err := c.httpClient.Do(request)
	if err != nil {
		return fmt.Errorf("send transactional email: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		requestID := response.Header.Get("X-Request-ID")
		if len(requestID) > 128 {
			requestID = ""
		}
		return &requestError{statusCode: response.StatusCode, requestID: requestID}
	}
	responseBody, err := io.ReadAll(io.LimitReader(response.Body, maxResponseBytes+1))
	if err != nil {
		return fmt.Errorf("read EKDSend response: %w", err)
	}
	if len(responseBody) > maxResponseBytes {
		return errors.New("EKDSend response exceeded the size limit")
	}
	var result struct {
		ID        string `json:"id"`
		MessageID string `json:"messageId"`
		Status    string `json:"status"`
		Success   *bool  `json:"success"`
	}
	if err := json.Unmarshal(responseBody, &result); err != nil {
		return fmt.Errorf("decode EKDSend response: %w", err)
	}
	if result.Success != nil && !*result.Success {
		return errors.New("EKDSend did not accept the email")
	}
	if result.ID == "" && result.MessageID == "" {
		return errors.New("EKDSend response is missing the message ID")
	}
	if result.Status == "" && result.Success == nil {
		return errors.New("EKDSend response is missing the message status")
	}
	return nil
}

func canonicalAddress(value string) (string, error) {
	if value == "" || strings.ContainsAny(value, "\r\n") {
		return "", errors.New("address is required")
	}
	parsed, err := mail.ParseAddress(value)
	if err != nil || parsed.Address == "" {
		return "", errors.New("address is invalid")
	}
	return parsed.Address, nil
}

func isLoopback(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
