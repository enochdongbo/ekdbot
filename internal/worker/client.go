package worker

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"ekdbot/control-plane/internal/chat"
	"ekdbot/control-plane/internal/ident"
)

type APIClient struct {
	baseURL string
	token   string
	client  *http.Client
}

func NewAPIClient(baseURL, token string) (*APIClient, error) {
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	parsed, err := url.Parse(baseURL)
	if err != nil || parsed.Host == "" || parsed.User != nil || parsed.RawQuery != "" ||
		parsed.Fragment != "" || (parsed.Path != "" && parsed.Path != "/") ||
		(parsed.Scheme != "https" && !(parsed.Scheme == "http" && isLoopback(parsed.Hostname()))) {
		return nil, fmt.Errorf("worker API URL must use HTTPS except for loopback development")
	}
	if len(token) < 32 {
		return nil, fmt.Errorf("worker token must contain at least 32 bytes")
	}
	return &APIClient{
		baseURL: baseURL,
		token:   token,
		client:  &http.Client{Timeout: 20 * time.Second},
	}, nil
}

func (c *APIClient) Claim(ctx context.Context, kind, workerID string) (chat.Job, bool, error) {
	if kind != chat.KindAgent && kind != chat.KindSpeech {
		return chat.Job{}, false, fmt.Errorf("unsupported worker kind %q", kind)
	}
	payload, err := json.Marshal(map[string]string{"worker_id": workerID})
	if err != nil {
		return chat.Job{}, false, fmt.Errorf("encode claim request: %w", err)
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/v1/worker/"+kind+"/jobs/claim", bytes.NewReader(payload))
	if err != nil {
		return chat.Job{}, false, fmt.Errorf("create claim request: %w", err)
	}
	request.Header.Set("Authorization", "Bearer "+c.token)
	request.Header.Set("Content-Type", "application/json")
	response, err := c.client.Do(request)
	if err != nil {
		return chat.Job{}, false, fmt.Errorf("claim %s job: %w", kind, err)
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusNoContent {
		return chat.Job{}, false, nil
	}
	if response.StatusCode != http.StatusOK {
		return chat.Job{}, false, fmt.Errorf("claim %s job returned HTTP %d", kind, response.StatusCode)
	}
	var result struct {
		Job chat.Job `json:"job"`
	}
	if err := decodeResponse(response.Body, &result); err != nil {
		return chat.Job{}, false, fmt.Errorf("decode claimed %s job: %w", kind, err)
	}
	if !ident.IsUUID(result.Job.ID) || !ident.IsUUID(result.Job.ConversationID) || result.Job.Kind != kind {
		return chat.Job{}, false, fmt.Errorf("server returned an invalid %s job", kind)
	}
	if kind == chat.KindAgent && len(result.Job.Messages) == 0 {
		return chat.Job{}, false, fmt.Errorf("server returned an agent job without conversation context")
	}
	if kind == chat.KindSpeech && len(result.Job.Audio) == 0 {
		return chat.Job{}, false, fmt.Errorf("server returned a speech job without audio")
	}
	return result.Job, true, nil
}

func (c *APIClient) Complete(ctx context.Context, kind, workerID, jobID, output string) error {
	return c.postJobAction(ctx, kind, workerID, jobID, "complete", map[string]string{
		"worker_id": workerID,
		"output":    output,
	})
}

func (c *APIClient) Fail(ctx context.Context, kind, workerID, jobID, code string) error {
	return c.postJobAction(ctx, kind, workerID, jobID, "fail", map[string]string{
		"worker_id": workerID,
		"code":      code,
	})
}

func (c *APIClient) postJobAction(ctx context.Context, kind, workerID, jobID, action string, payload any) error {
	if kind != chat.KindAgent && kind != chat.KindSpeech {
		return fmt.Errorf("unsupported worker kind %q", kind)
	}
	if !ident.IsUUID(jobID) {
		return fmt.Errorf("job ID must be a UUID")
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("encode worker job response: %w", err)
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost,
		c.baseURL+"/v1/worker/"+kind+"/jobs/"+jobID+"/"+action, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("create worker job response: %w", err)
	}
	request.Header.Set("Authorization", "Bearer "+c.token)
	request.Header.Set("Content-Type", "application/json")
	response, err := c.client.Do(request)
	if err != nil {
		return fmt.Errorf("send worker job response: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusNoContent {
		return fmt.Errorf("worker job response returned HTTP %d", response.StatusCode)
	}
	return nil
}

func decodeResponse(body io.Reader, target any) error {
	decoder := json.NewDecoder(io.LimitReader(body, 4<<20))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return err
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		return fmt.Errorf("response contains trailing JSON")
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
