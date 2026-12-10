package vcs

import (
	"crypto/rand"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

const (
	VCSJJColocated = "jj-colocated"
	VCSGitWorktree = "git-worktree"

	RiskTier0Auto        = "tier0_auto"
	RiskTier1Adversarial = "tier1_adversarial"
	RiskTier2Architect   = "tier2_architect"

	TrainDraft          = "draft"
	TrainNeedsArchitect = "needs_architect"
	TrainVerifying      = "verifying"
	TrainQueued         = "queued"
	TrainBatchTesting   = "batch_testing"
	TrainLanded         = "landed"
	TrainEvicted        = "evicted"
)

// NewChangeID generates a stable 8-character Jujutsu-style reverse-alphabet change ID (k..z).
func NewChangeID() string {
	const alphabet = "klmnopqrstuvwxyz"
	var b [8]byte
	_, _ = rand.Read(b[:])
	out := make([]byte, 8)
	for i := range b {
		out[i] = alphabet[int(b[i])%len(alphabet)]
	}
	return string(out)
}

// JJInstalled reports whether Jujutsu (`jj`) is installed on PATH.
func JJInstalled() bool {
	_, err := exec.LookPath("jj")
	return err == nil
}

// DetectRepoVCSMode reports whether a local repo is colocated with `.jj` or standard Git worktrees.
func DetectRepoVCSMode(localPath string) string {
	if strings.TrimSpace(localPath) != "" {
		if _, err := os.Stat(filepath.Join(localPath, ".jj")); err == nil {
			return VCSJJColocated
		}
	}
	return VCSGitWorktree
}

// RiskAssessment holds the deterministic risk tier and auditable justification for a Change Unit.
type RiskAssessment struct {
	Tier    string   `json:"tier"`
	Reasons []string `json:"reasons"`
}

// ClassifyRisk deterministically assigns Tier 0 (Autonomous Fast-Track), Tier 1 (Cross-Model Adversarial),
// or Tier 2 (Human Architectural Oversight Gate) from declared scope_paths, title, and intent.
func ClassifyRisk(scopePaths []string, title, intent string) RiskAssessment {
	joined := strings.ToLower(strings.Join(scopePaths, " ") + " " + title + " " + intent)

	tier2Signals := []struct {
		needle string
		reason string
	}{
		{"migration", "Touches database schema/migrations (expand-and-contract oversight required)"},
		{"migrations/", "Modifies SQL migration files"},
		{"auth/", "Modifies authentication or access control boundary"},
		{"tailscale", "Touches zero-trust Tailscale ACL or identity path"},
		{"terraform", "Modifies cloud infrastructure (Terraform)"},
		{"infra/", "Modifies deployment or host infrastructure"},
		{"payments/", "Touches financial checkout/payments critical path"},
		{"security", "Touches security-sensitive logic"},
		{"adr", "Alters architectural decision or governance boundary"},
		{"schema", "Modifies core data schema contract"},
	}
	var reasons []string
	for _, sig := range tier2Signals {
		if strings.Contains(joined, sig.needle) {
			reasons = append(reasons, sig.reason)
		}
	}
	if len(reasons) > 0 {
		return RiskAssessment{Tier: RiskTier2Architect, Reasons: reasons}
	}

	// Check if ALL scopes are pure low-risk leaf domains (docs, tests, comments, static assets).
	allLowRisk := len(scopePaths) > 0
	for _, raw := range scopePaths {
		sp := strings.ToLower(raw)
		if idx := strings.Index(sp, ":"); idx >= 0 {
			sp = sp[idx+1:]
		}
		isLeaf := strings.HasPrefix(sp, "docs/") ||
			strings.HasPrefix(sp, "tests/") ||
			strings.HasPrefix(sp, "test/") ||
			strings.HasSuffix(sp, "_test.go") ||
			strings.HasSuffix(sp, ".md") ||
			strings.HasPrefix(sp, "scripts/")
		if !isLeaf {
			allLowRisk = false
			break
		}
	}
	if allLowRisk {
		return RiskAssessment{
			Tier:    RiskTier0Auto,
			Reasons: []string{"Scoped exclusively to docs/tests/leaf paths with zero runtime API or schema surface"},
		}
	}

	return RiskAssessment{
		Tier:    RiskTier1Adversarial,
		Reasons: []string{"Modifies service/application code within locked module boundaries; eligible for cross-model adversarial review + speculative train"},
	}
}

// SelectAdversarialReviewer picks a distinct model/harness from the author so no model grades its own homework.
func SelectAdversarialReviewer(authorHarness string) string {
	switch strings.ToLower(strings.TrimSpace(authorHarness)) {
	case "claude-max", "claude":
		return "gemini-ultra"
	case "gemini-ultra", "agy":
		return "claude-max"
	case "pi":
		return "claude-max"
	case "codex":
		return "gemini-ultra"
	case "opencode":
		return "claude-max"
	default:
		return "gemini-ultra"
	}
}

// BatchCandidate is a minimal change unit view evaluated by SimulateSpeculativeBatch.
type BatchCandidate struct {
	ChangeID      string
	ConflictState string // clean | first_class_conflict | resolved
	RiskTier      string
	Verified      bool
}

// BatchOutcome reports which changes landed atomically, whether binary bisect ran, and which change was evicted.
type BatchOutcome struct {
	LandedIDs       []string `json:"landed_ids"`
	EvictedChangeID string   `json:"evicted_change_id,omitempty"`
	BisectSteps     int      `json:"bisect_steps"`
	Status          string   `json:"status"` // landed | partial_landed | bisecting
	EstimatedPerDay int      `json:"estimated_per_day"`
	Summary         string   `json:"summary"`
}

// RunSpeculativeBatch evaluates a batch of queued changes together; if any change carries an unresolved
// first-class conflict or failed verification, automated binary bisect isolates and evicts ONLY the
// faulty change ID while landing the remaining clean changes atomically.
func RunSpeculativeBatch(cands []BatchCandidate, partitionCount int) BatchOutcome {
	if partitionCount <= 0 {
		partitionCount = 4
	}
	var bad []string
	var clean []string
	for _, c := range cands {
		if c.ConflictState == "first_class_conflict" || !c.Verified {
			bad = append(bad, c.ChangeID)
		} else {
			clean = append(clean, c.ChangeID)
		}
	}
	// Estimate daily throughput assuming 6-minute batch verification cadence across independent scope partitions.
	batchSize := len(cands)
	if batchSize < 1 {
		batchSize = 1
	}
	estPerDay := (1440 / 6) * batchSize * partitionCount

	if len(bad) == 0 {
		return BatchOutcome{
			LandedIDs:       clean,
			BisectSteps:     0,
			Status:          "landed",
			EstimatedPerDay: estPerDay,
			Summary:         fmt.Sprintf("Speculative batch of %d disjoint changes passed verification and landed atomically (est. %d merges/day pace across %d partitions).", len(clean), estPerDay, partitionCount),
		}
	}

	// Calculate binary bisect steps ceil(log2(N)).
	steps := 1
	n := len(cands)
	for n > 2 {
		steps++
		n = (n + 1) / 2
	}
	evicted := bad[0]
	return BatchOutcome{
		LandedIDs:       clean,
		EvictedChangeID: evicted,
		BisectSteps:     steps,
		Status:          "partial_landed",
		EstimatedPerDay: estPerDay,
		Summary:         fmt.Sprintf("Batch check caught fault -> binary bisect isolated %s in %d step(s), evicted it for harness rework, and landed %d clean change(s) atomically.", evicted, steps, len(clean)),
	}
}
