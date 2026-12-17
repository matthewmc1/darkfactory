package factory

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"testing"

	"github.com/matthewmc1/darkfactory/internal/store"
	"github.com/matthewmc1/darkfactory/internal/tasks"
)

func TestGitHubWebhookHMACAndReactiveDispatch(t *testing.T) {
	secret := "whsec_test_secret_123"
	body := []byte(`{"action":"labeled","label":{"name":"ai-ready"},"repository":{"full_name":"acme/monorepo"}}`)

	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	goodSig := "sha256=" + hex.EncodeToString(mac.Sum(nil))

	if !VerifyGitHubWebhookSignature(secret, body, goodSig) {
		t.Fatalf("expected valid HMAC signature to verify")
	}
	if VerifyGitHubWebhookSignature(secret, body, "sha256=deadbeef") {
		t.Fatalf("expected invalid HMAC signature to fail")
	}
	if VerifyGitHubWebhookSignature("", body, goodSig) {
		t.Fatalf("expected empty secret to fail closed")
	}

	st, err := store.Open(":memory:", "")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	_ = st.UpsertRepo(ctx, &store.RegisteredRepo{Name: "acme/monorepo", DisplayName: "Acme"})

	gh := newFakeGitHub()
	gh.issues = []GitHubIssue{
		{Number: 88, Title: "Webhook triggered ai-ready", Labels: []string{"ai-ready"}},
	}
	eng := &Engine{
		Store:    st,
		Tasks:    tasks.NewEngine(st, 0),
		GitHub:   gh,
		Reviewer: &fakeAdversarialReviewer{results: map[int]AdversarialReviewResult{}},
		OwnerUID: 501,
	}

	out, err := eng.HandleGitHubWebhook(ctx, "issues", body)
	if err != nil {
		t.Fatalf("HandleGitHubWebhook: %v", err)
	}
	if out.Triggered != "tick" || out.Report == nil || len(out.Report.AIReadyQueued) != 1 {
		t.Fatalf("expected immediate tick queuing #88, got %+v", out)
	}
}

func TestObjectiveMetricsIngestAndSLOBreachAutoIncident(t *testing.T) {
	st, err := store.Open(":memory:", "")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()

	obj, err := st.UpsertAppObjective(ctx, store.AppObjective{
		RepoName:         "acme/monorepo",
		AppName:          "constellation",
		DisplayName:      "AstraSign",
		NorthStarMetric:  "d7_retention",
		NorthStarTarget:  15.0,
		NorthStarCurrent: 0.0,
		KPIs: []store.AppKPI{
			{ID: "activation_rate", Label: "Activation", Target: 40.0, Current: 0.0, Unit: "%", Workstream: "growth"},
		},
		SLO:           store.AppSLOGuardrails{ErrorRateMaxPct: 0.5, P95LatencyMs: 400, UptimeMinPct: 99.9},
		Observability: store.AppObservabilityConfig{GCPService: "web"},
	})
	if err != nil {
		t.Fatal(err)
	}

	eng := NewEngine(st, tasks.NewEngine(st, 0), nil, 501)
	ns := 12.0
	errRate := 2.4 // breaches 0.5% SLO!
	updated, inc, err := eng.IngestObjectiveMetrics(ctx, obj.ID, ObjectiveMetricsUpdate{
		NorthStarCurrent: &ns,
		KPIValues:        map[string]float64{"activation_rate": 32.0},
		ObservedErrorPct: &errRate,
		Source:           "posthog",
	})
	if err != nil {
		t.Fatalf("IngestObjectiveMetrics: %v", err)
	}
	if updated.NorthStarCurrent != 12.0 || updated.GapScore != 20 {
		t.Fatalf("expected updated north star 12.0 and gap 20, got ns=%.1f gap=%d", updated.NorthStarCurrent, updated.GapScore)
	}
	if inc == nil || inc.Severity != "P1" || inc.AppName != "constellation" {
		t.Fatalf("expected automatic P1 SRE incident on SLO breach, got %+v", inc)
	}
}
