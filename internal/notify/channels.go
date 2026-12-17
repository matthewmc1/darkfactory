package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os/exec"
	"runtime"
	"strings"
	"time"
)

// ChannelOptions configures optional runtime alert sinks persisted in factory_ops_config.
type ChannelOptions struct {
	NtfyTopic       string
	SlackWebhookURL string
	PublicBaseURL   string
	MacOSNotify     bool
}

// SendNtfyRedacted delivers a strictly redacted alert to https://ntfy.sh/<topic> for instant mobile push.
func SendNtfyRedacted(ctx context.Context, client *http.Client, topic string, payload RedactedPayload) error {
	topic = strings.TrimSpace(strings.TrimPrefix(topic, "https://ntfy.sh/"))
	topic = strings.Trim(topic, "/")
	if topic == "" {
		return nil
	}
	if client == nil {
		client = &http.Client{Timeout: 8 * time.Second}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://ntfy.sh/"+topic, bytes.NewBufferString(payload.Body))
	if err != nil {
		return err
	}
	req.Header.Set("Title", "darkfactory: "+payload.Title)
	req.Header.Set("Priority", "high")
	req.Header.Set("Tags", "robot")
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("ntfy returned status %d", resp.StatusCode)
	}
	return nil
}

// SendMacOSRedacted triggers a native macOS Notification Center alert via osascript (no-op on non-darwin).
func SendMacOSRedacted(ctx context.Context, payload RedactedPayload) error {
	if runtime.GOOS != "darwin" {
		return nil
	}
	osascript, err := exec.LookPath("osascript")
	if err != nil {
		return err
	}
	bodyJSON, _ := json.Marshal(payload.Body)
	titleJSON, _ := json.Marshal("darkfactory: " + payload.Title)
	script := fmt.Sprintf(`display notification %s with title %s sound name "Glass"`, string(bodyJSON), string(titleJSON))
	tCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	return exec.CommandContext(tCtx, osascript, "-e", script).Run()
}

// NotifyChannels sends a strictly redacted alert across Web Push, Slack, ntfy.sh, and macOS Notification Center,
// returning a per-channel delivery summary ("ok", "skipped", or error text).
func (d *Dispatcher) NotifyChannels(ctx context.Context, ownerUID int, title, body, tag, relURL string, opts ChannelOptions) map[string]string {
	results := map[string]string{}
	payload, err := NewRedactedPayload(title, body, tag, relURL)
	if err != nil {
		results["error"] = err.Error()
		return results
	}

	// 1. Web Push (VAPID)
	if d != nil && d.Store != nil && d.VAPID.PublicKey != "" && d.VAPID.PrivateKey != "" {
		subs, err := d.Store.ListPushSubscriptions(ctx, ownerUID)
		if err != nil {
			results["web_push"] = "error: " + err.Error()
		} else if len(subs) == 0 {
			results["web_push"] = "no subscribed browsers"
		} else {
			if err := d.NotifyUser(ctx, ownerUID, title, body, tag, relURL); err != nil {
				results["web_push"] = "error: " + err.Error()
			} else {
				results["web_push"] = fmt.Sprintf("sent (%d device)", len(subs))
			}
		}
	} else {
		results["web_push"] = "not configured"
	}

	// 2. Slack Webhook (runtime override or host config)
	webhook := strings.TrimSpace(opts.SlackWebhookURL)
	if webhook == "" && d != nil && d.Slack != nil {
		webhook = d.Slack.WebhookURL
	}
	if webhook != "" {
		base := opts.PublicBaseURL
		if base == "" && d != nil && d.Slack != nil {
			base = d.Slack.PublicBaseURL
		}
		sn := NewSlackNotifier(webhook, base)
		if d != nil && d.HTTPClient != nil {
			sn.HTTPClient = d.HTTPClient
		}
		if err := sn.SendRedacted(ctx, payload); err != nil {
			results["slack"] = "error: " + err.Error()
		} else {
			results["slack"] = "sent"
		}
	} else {
		results["slack"] = "not configured"
	}

	// 3. ntfy.sh instant phone alerts
	if strings.TrimSpace(opts.NtfyTopic) != "" {
		var hc *http.Client
		if d != nil {
			hc = d.HTTPClient
		}
		if err := SendNtfyRedacted(ctx, hc, opts.NtfyTopic, payload); err != nil {
			results["ntfy"] = "error: " + err.Error()
		} else {
			results["ntfy"] = "sent"
		}
	} else {
		results["ntfy"] = "not configured"
	}

	// 4. Native macOS notification
	if opts.MacOSNotify && runtime.GOOS == "darwin" {
		if err := SendMacOSRedacted(ctx, payload); err != nil {
			results["macos"] = "error: " + err.Error()
		} else {
			results["macos"] = "sent"
		}
	} else if runtime.GOOS != "darwin" {
		results["macos"] = "linux host"
	} else {
		results["macos"] = "disabled"
	}

	return results
}
