package factory

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
)

// VerifyGitHubWebhookSignature verifies GitHub's `X-Hub-Signature-256: sha256=<hex>` HMAC header.
func VerifyGitHubWebhookSignature(secret string, body []byte, signatureHeader string) bool {
	secret = strings.TrimSpace(secret)
	if secret == "" {
		return false
	}
	sig := strings.TrimSpace(signatureHeader)
	if !strings.HasPrefix(sig, "sha256=") {
		return false
	}
	wantHex := strings.TrimPrefix(sig, "sha256=")
	want, err := hex.DecodeString(wantHex)
	if err != nil {
		return false
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	got := mac.Sum(nil)
	return hmac.Equal(got, want)
}

// GitHubWebhookOutcome reports what reactive action the factory took on an incoming GitHub App event.
type GitHubWebhookOutcome struct {
	Event     string          `json:"event"`
	Repo      string          `json:"repo"`
	Action    string          `json:"action"`
	Triggered string          `json:"triggered"` // tick | pr_review | ignored
	Report    *LoopTickReport `json:"report,omitempty"`
}

// HandleGitHubWebhook reacts in real time (Stage 2 GCP Hub) to GitHub `issues`, `pull_request`, and `check_suite` events.
func (e *Engine) HandleGitHubWebhook(ctx context.Context, eventType string, body []byte) (GitHubWebhookOutcome, error) {
	var payload struct {
		Action     string `json:"action"`
		Repository struct {
			FullName string `json:"full_name"`
		} `json:"repository"`
		Label struct {
			Name string `json:"name"`
		} `json:"label"`
		PullRequest struct {
			Number int  `json:"number"`
			Draft  bool `json:"draft"`
		} `json:"pull_request"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return GitHubWebhookOutcome{}, fmt.Errorf("decode github webhook: %w", err)
	}
	repo := strings.TrimSpace(payload.Repository.FullName)
	out := GitHubWebhookOutcome{
		Event:     eventType,
		Repo:      repo,
		Action:    payload.Action,
		Triggered: "ignored",
	}
	if repo == "" {
		return out, nil
	}

	switch eventType {
	case "issues":
		if payload.Action == "labeled" && strings.EqualFold(payload.Label.Name, LabelAIReady) {
			rep := e.Tick(ctx, repo)
			e.recordTickReport(rep)
			out.Triggered = "tick"
			out.Report = &rep
		}
	case "pull_request":
		if !payload.PullRequest.Draft && payload.PullRequest.Number > 0 &&
			(payload.Action == "opened" || payload.Action == "synchronize" || payload.Action == "reopened" || payload.Action == "ready_for_review") {
			_, _, err := e.ReviewSinglePR(ctx, repo, payload.PullRequest.Number)
			if err != nil {
				return out, err
			}
			out.Triggered = "pr_review"
		}
	case "check_suite", "check_run":
		if payload.Action == "completed" {
			rep := e.Tick(ctx, repo)
			e.recordTickReport(rep)
			out.Triggered = "tick"
			out.Report = &rep
		}
	}
	return out, nil
}
