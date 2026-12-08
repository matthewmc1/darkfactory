package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"
)

// SlackNotifier forwards redacted darkfactory alerts with private Tailscale deep-links to a Slack webhook.
type SlackNotifier struct {
	WebhookURL    string
	PublicBaseURL string
	HTTPClient    *http.Client
}

// NewSlackNotifier creates an optional Slack webhook forwarder (returns nil if webhookURL is empty).
func NewSlackNotifier(webhookURL, publicBaseURL string) *SlackNotifier {
	if strings.TrimSpace(webhookURL) == "" {
		return nil
	}
	return &SlackNotifier{
		WebhookURL:    strings.TrimSpace(webhookURL),
		PublicBaseURL: strings.TrimRight(strings.TrimSpace(publicBaseURL), "/"),
		HTTPClient:    &http.Client{Timeout: 8 * time.Second},
	}
}

// SendRedacted posts a sanitized title, short summary, and Tailscale link to Slack.
func (s *SlackNotifier) SendRedacted(ctx context.Context, payload RedactedPayload) error {
	if s == nil || s.WebhookURL == "" {
		return nil
	}
	link := s.PublicBaseURL + payload.URL
	body, _ := json.Marshal(map[string]any{
		"text": fmt.Sprintf("*%s*\n%s\n<%s|Open in darkfactory (Tailscale)>", payload.Title, payload.Body, link),
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.WebhookURL, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	client := s.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 8 * time.Second}
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("slack webhook returned status %d", resp.StatusCode)
	}
	return nil
}
