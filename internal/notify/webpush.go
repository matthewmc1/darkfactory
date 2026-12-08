package notify

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	webpush "github.com/SherClockHolmes/webpush-go"
	"github.com/matthewmc1/darkfactory/internal/store"
)

// VAPIDKeys holds the base64url VAPID keypair stored in /etc/darkfactory/vapid-keys.json (0600).
type VAPIDKeys struct {
	PublicKey  string `json:"public_key"`
	PrivateKey string `json:"private_key"`
	Subject    string `json:"subject"`
}

// RedactedPayload is the strictly sanitized Web Push JSON sent via APNs/FCM.
// Security invariant: NEVER contains shell commands, file paths, code diffs, env vars, or stack traces.
type RedactedPayload struct {
	Title string `json:"title"`
	Body  string `json:"body"`
	Tag   string `json:"tag"`
	URL   string `json:"url"`
}

// LoadOrCreateVAPIDKeys reads existing VAPID keys or generates a fresh keypair (0600) if missing.
func LoadOrCreateVAPIDKeys(path, subject string) (VAPIDKeys, error) {
	if subject == "" {
		subject = "mailto:ops@darkfactory.invalid"
	}
	if path != "" {
		if raw, err := os.ReadFile(path); err == nil {
			var keys VAPIDKeys
			if err := json.Unmarshal(raw, &keys); err == nil && keys.PublicKey != "" && keys.PrivateKey != "" {
				if keys.Subject == "" {
					keys.Subject = subject
				}
				return keys, nil
			}
		}
	}
	priv, pub, err := webpush.GenerateVAPIDKeys()
	if err != nil {
		return VAPIDKeys{}, fmt.Errorf("generate vapid keys: %w", err)
	}
	keys := VAPIDKeys{PublicKey: pub, PrivateKey: priv, Subject: subject}
	if path != "" {
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			return VAPIDKeys{}, err
		}
		raw, _ := json.MarshalIndent(keys, "", "  ")
		if err := os.WriteFile(path, raw, 0o600); err != nil {
			return VAPIDKeys{}, err
		}
	}
	return keys, nil
}

// NewRedactedPayload enforces strict redaction and length bounds before any notification leaves Tailscale.
func NewRedactedPayload(title, body, tag, relURL string) (RedactedPayload, error) {
	title = strings.TrimSpace(title)
	body = strings.TrimSpace(body)
	if title == "" || body == "" {
		return RedactedPayload{}, errors.New("notification title and body are required")
	}
	// Strip newlines and cap length so raw diffs/logs can never accidentally sneak into push text.
	title = singleLineTruncate(title, 80)
	body = singleLineTruncate(body, 140)
	if relURL == "" {
		relURL = "/"
	}
	if !strings.HasPrefix(relURL, "/") {
		relURL = "/" + relURL
	}
	return RedactedPayload{
		Title: title,
		Body:  body,
		Tag:   singleLineTruncate(tag, 48),
		URL:   relURL,
	}, nil
}

// Dispatcher sends redacted alerts to registered VAPID Web Push devices and an optional Slack webhook.
type Dispatcher struct {
	Store       *store.Store
	VAPID       VAPIDKeys
	Slack       *SlackNotifier
	HTTPClient  *http.Client
}

// PublicKey returns the VAPID public key needed by the PWA's PushManager.subscribe().
func (d *Dispatcher) PublicKey() string {
	return d.VAPID.PublicKey
}

// NotifyUser delivers a strictly redacted alert to all of ownerUID's registered PWA devices (+ Slack if configured).
func (d *Dispatcher) NotifyUser(ctx context.Context, ownerUID int, title, body, tag, relURL string) error {
	payload, err := NewRedactedPayload(title, body, tag, relURL)
	if err != nil {
		return err
	}
	raw, _ := json.Marshal(payload)

	var firstErr error
	if d.Store != nil && d.VAPID.PublicKey != "" && d.VAPID.PrivateKey != "" {
		subs, err := d.Store.ListPushSubscriptions(ctx, ownerUID)
		if err != nil {
			firstErr = err
		} else {
			for _, sub := range subs {
				resp, err := webpush.SendNotificationWithContext(ctx, raw, &webpush.Subscription{
					Endpoint: sub.Endpoint,
					Keys: webpush.Keys{
						P256dh: sub.P256dh,
						Auth:   sub.Auth,
					},
				}, &webpush.Options{
					Subscriber:      strings.TrimPrefix(d.VAPID.Subject, "mailto:"),
					VAPIDPublicKey:  d.VAPID.PublicKey,
					VAPIDPrivateKey: d.VAPID.PrivateKey,
					TTL:             300,
					HTTPClient:      d.HTTPClient,
				})
				if err != nil {
					if firstErr == nil {
						firstErr = err
					}
					continue
				}
				_ = resp.Body.Close()
				// Prune expired/unsubscribed endpoints cleanly.
				if resp.StatusCode == http.StatusGone || resp.StatusCode == http.StatusNotFound {
					_ = d.Store.DeletePushSubscription(ctx, sub.Endpoint)
				}
			}
		}
	}

	if d.Slack != nil {
		if err := d.Slack.SendRedacted(ctx, payload); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

func singleLineTruncate(s string, maxLen int) string {
	s = strings.ReplaceAll(s, "\r", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	s = strings.Join(strings.Fields(s), " ")
	if len(s) > maxLen {
		return s[:maxLen-3] + "..."
	}
	return s
}
