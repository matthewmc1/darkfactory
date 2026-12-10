package vcs

import "testing"

func TestClassifyRiskAndSpeculativeBatchBisect(t *testing.T) {
	r0 := ClassifyRisk([]string{"org/repo:docs/setup.md", "org/repo:tests/unit_test.go"}, "Update docs", "Clarify setup")
	if r0.Tier != RiskTier0Auto {
		t.Fatalf("expected tier0_auto, got %+v", r0)
	}
	r1 := ClassifyRisk([]string{"org/repo:internal/metrics/**"}, "Add p95 histogram", "Compute latency percentiles")
	if r1.Tier != RiskTier1Adversarial {
		t.Fatalf("expected tier1_adversarial, got %+v", r1)
	}
	r2 := ClassifyRisk([]string{"org/repo:internal/payments/**"}, "Checkout migration", "Add SQL replay table")
	if r2.Tier != RiskTier2Architect {
		t.Fatalf("expected tier2_architect, got %+v", r2)
	}

	if rev := SelectAdversarialReviewer("claude-max"); rev != "gemini-ultra" {
		t.Fatalf("expected distinct reviewer gemini-ultra for claude-max, got %s", rev)
	}
	if rev := SelectAdversarialReviewer("pi"); rev != "claude-max" {
		t.Fatalf("expected distinct reviewer claude-max for pi, got %s", rev)
	}

	out := RunSpeculativeBatch([]BatchCandidate{
		{ChangeID: "kxyr1111", ConflictState: "clean", Verified: true},
		{ChangeID: "mnpq2222", ConflictState: "first_class_conflict", Verified: false},
		{ChangeID: "rstu3333", ConflictState: "clean", Verified: true},
		{ChangeID: "vwxy4444", ConflictState: "clean", Verified: true},
	}, 5)
	if out.Status != "partial_landed" || out.EvictedChangeID != "mnpq2222" || len(out.LandedIDs) != 3 || out.BisectSteps < 2 {
		t.Fatalf("unexpected bisect outcome: %+v", out)
	}
}
