package insights

import (
	"testing"

	"github.com/matthewmc1/darkfactory/internal/services"
	"github.com/matthewmc1/darkfactory/internal/store"
	"github.com/matthewmc1/darkfactory/internal/tasks"
)

func TestComputeActionableInsights(t *testing.T) {
	snap := Snapshot{
		Repos: []store.RegisteredRepo{
			{ID: "repo_1", Name: "org/billing-api", PreferredBackend: "herdr", MaxParallelRuns: 4},
		},
		Runs: []store.Run{
			{ID: "run_1", Repo: "org/billing-api", State: "blocked_approval"},
		},
		Approvals: []store.Approval{
			{ID: "apr_1", RunID: "run_1", Status: "pending", Summary: "Apply migration"},
		},
		Locks: []tasks.ScopeLock{
			{TaskID: "DF-1", RunID: "run_1", Repo: "org/billing-api", PathGlob: "internal/payments/**"},
		},
		Tasks: []tasks.Task{
			{ID: "DF-1", Repo: "org/billing-api", Title: "Idempotency", Status: tasks.StatusInProgress, ClaimedByRunID: "run_1", ScopePaths: []string{"org/billing-api:internal/payments/**"}},
			{ID: "DF-2", Repo: "org/billing-api", Title: "Retry backoff", Status: tasks.StatusPlanned, ScopePaths: []string{"org/billing-api:internal/payments/stripe.go"}},
			{ID: "DF-3", Repo: "org/billing-api", Title: "Metrics exporter", Status: tasks.StatusPlanned, ScopePaths: []string{"org/billing-api:internal/metrics/**"}},
			{ID: "DF-4", Repo: "org/billing-api", Title: "OpenAPI docs", Status: tasks.StatusPlanned, ScopePaths: []string{"org/billing-api:docs/openapi/**"}},
		},
		Issues: []store.ProjectIssue{
			{ID: "iss_1", RepoName: "org/billing-api", GitHubNumber: 42, Title: "Audit retry headers", State: "open", Priority: 1},
		},
		ADRs: []store.ProjectADR{
			{ID: "adr_1", RepoName: "org/billing-api", Number: 2, Title: "Adopt structured tracing", Status: "proposed"},
		},
		Rollouts: []store.Rollout{
			{ID: "rel_1", RepoName: "org/billing-api", Version: "v1.4.0", Stage: "staging", Status: "verifying"},
		},
		Services: []services.ServiceStatus{
			{ID: "svc_1", Name: "billing-staging", Repo: "org/billing-api", Status: "healthy"},
		},
	}

	got := Compute(snap)
	seen := map[string]bool{}
	for _, ins := range got {
		seen[ins.Category] = true
	}
	for _, want := range []string{"approval", "parallelism", "scope_contention", "rollout", "github", "architecture"} {
		if !seen[want] {
			t.Fatalf("expected insight category %q in %+v", want, got)
		}
	}
	if got[0].Severity != "critical" {
		t.Fatalf("expected critical insight first, got %+v", got[0])
	}
}
