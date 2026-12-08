package notify

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
)

type rtFunc func(*http.Request) (*http.Response, error)

func (f rtFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestVAPIDKeysRedactionAndSlack(t *testing.T) {
	dir := t.TempDir()
	keyPath := filepath.Join(dir, "vapid-keys.json")
	keys1, err := LoadOrCreateVAPIDKeys(keyPath, "mailto:ops@darkfactory.invalid")
	if err != nil || keys1.PublicKey == "" || keys1.PrivateKey == "" {
		t.Fatalf("LoadOrCreateVAPIDKeys failed: %+v err=%v", keys1, err)
	}
	keys2, err := LoadOrCreateVAPIDKeys(keyPath, "mailto:ops@darkfactory.invalid")
	if err != nil || keys2.PublicKey != keys1.PublicKey {
		t.Fatalf("expected persisted VAPID keys to match, got %+v vs %+v", keys1, keys2)
	}

	p, err := NewRedactedPayload("Approval needed · billing-api", "Run run_123 paused\nwaiting for review", "apr-1", "runs/run_123")
	if err != nil {
		t.Fatalf("NewRedactedPayload: %v", err)
	}
	if strings.Contains(p.Body, "\n") || p.URL != "/runs/run_123" {
		t.Fatalf("unexpected redacted payload: %+v", p)
	}

	var sentBody string
	slack := NewSlackNotifier("https://hooks.slack.invalid/services/T0/B0/XX", "https://df.tailnet.ts.net")
	slack.HTTPClient = &http.Client{Transport: rtFunc(func(r *http.Request) (*http.Response, error) {
		raw, _ := io.ReadAll(r.Body)
		sentBody = string(raw)
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewBufferString("ok")), Header: make(http.Header)}, nil
	})}
	if err := slack.SendRedacted(context.Background(), p); err != nil {
		t.Fatalf("Slack SendRedacted: %v", err)
	}
	if !strings.Contains(sentBody, "https://df.tailnet.ts.net/runs/run_123") {
		t.Fatalf("expected tailscale deep link in Slack payload, got %s", sentBody)
	}
}
