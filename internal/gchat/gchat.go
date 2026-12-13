// Package gchat sends messages to a Google Chat incoming webhook.
package gchat

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
)

// Client posts text messages to a single Google Chat webhook URL.
type Client struct {
	webhookURL string
	http       *http.Client
}

// New returns a Client for webhookURL. If httpClient is nil,
// http.DefaultClient is used.
func New(webhookURL string, httpClient *http.Client) *Client {
	if httpClient == nil {
		httpClient = http.DefaultClient
	}
	return &Client{webhookURL: webhookURL, http: httpClient}
}

// SendMessage posts message as a plain text Google Chat message.
func (c *Client) SendMessage(ctx context.Context, message string) error {
	body, err := json.Marshal(map[string]string{"text": message})
	if err != nil {
		return err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.webhookURL, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json; charset=UTF-8")

	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("send google chat message: %w", err)
	}
	defer resp.Body.Close()

	slog.InfoContext(ctx, fmt.Sprintf("HTTP %d - POST %s", resp.StatusCode, req.URL.Path))

	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		slog.InfoContext(ctx, "google chat error response",
			"headers", resp.Header,
			"body", string(respBody),
		)
		return fmt.Errorf("google chat webhook returned HTTP %d", resp.StatusCode)
	}

	_, _ = io.Copy(io.Discard, resp.Body)
	return nil
}
