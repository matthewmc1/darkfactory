package factory

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"strings"
	"time"

	"github.com/matthewmc1/darkfactory/internal/harness"
	"github.com/matthewmc1/darkfactory/internal/store"
)

// AdversarialReviewRequest passes full PR context + static floor + app objective into the cross-harness reviewer.
type AdversarialReviewRequest struct {
	RepoName         string
	PRNumber         int
	Title            string
	Branch           string
	HeadSHA          string
	BuilderRunner    string
	TouchedPaths     []string
	DiffExcerpt      string
	StaticFloor      StaticRiskResult
	ObjectiveContext string
}

// AdversarialReviewResult is the structured JSON output required from the adversarial reviewer.
type AdversarialReviewResult struct {
	ReviewerRunner string                  `json:"reviewer_runner"`
	Verdict        string                  `json:"verdict"` // approve | request_changes | needs_human
	RiskLevel      string                  `json:"risk_level"` // low | medium | high
	ObjectiveScore int                     `json:"objective_score"`
	Summary        string                  `json:"summary"`
	Findings       []store.PRReviewFinding `json:"findings"`
}

// AdversarialReviewer runs an independent cross-harness risk & correctness review on a PR.
type AdversarialReviewer interface {
	ReviewPR(ctx context.Context, req AdversarialReviewRequest) (AdversarialReviewResult, error)
}

// CLIAdversarialReviewer invokes the alternate licensed harness CLI (claude-max <-> gemini-ultra)
// with subscription-safe env scrubbing and strict fail-closed parsing.
type CLIAdversarialReviewer struct {
	Store *store.Store
}

// PickAdversarialRunner selects a different licensed harness than the PR builder whenever possible.
func PickAdversarialRunner(builderRunner string) string {
	switch strings.TrimSpace(builderRunner) {
	case harness.RunnerClaudeMax:
		return harness.RunnerGeminiUltra
	case harness.RunnerGeminiUltra:
		return harness.RunnerClaudeMax
	default:
		return harness.RunnerClaudeMax
	}
}

func (r *CLIAdversarialReviewer) ReviewPR(ctx context.Context, req AdversarialReviewRequest) (AdversarialReviewResult, error) {
	preferred := PickAdversarialRunner(req.BuilderRunner)
	candidates := []string{preferred, harness.AlternateRunner(preferred)}

	var chosenRunner, binPath string
	stripKeys := true
	modelOverride := ""

	for _, cand := range candidates {
		customBin := ""
		if r.Store != nil {
			if lic, err := r.Store.GetHarnessLicense(ctx, cand); err == nil {
				if !lic.Enabled {
					continue
				}
				customBin = lic.CustomBinary
				stripKeys = lic.StripAPIKeys
				modelOverride = lic.ModelOverride
			}
		}
		probe := harness.ProbeHarnessAuth(ctx, cand, customBin)
		if probe.Installed && probe.Authenticated && probe.BinaryPath != "" {
			chosenRunner = cand
			binPath = probe.BinaryPath
			break
		}
	}

	// Fail-closed: if no licensed CLI is currently authenticated, NEVER rubber-stamp auto-merge.
	if chosenRunner == "" {
		return AdversarialReviewResult{
			ReviewerRunner: preferred + " (offline)",
			Verdict:        "needs_human",
			RiskLevel:      MaxRisk(req.StaticFloor.Floor, RiskMedium),
			ObjectiveScore: 0,
			Summary:        fmt.Sprintf("Cross-harness adversarial review could not run because neither %s nor %s CLI is currently authenticated. Failing closed to human review.", candidates[0], candidates[1]),
			Findings: []store.PRReviewFinding{
				{
					Severity: "medium",
					Category: "scope",
					Message:  "Authenticate Claude Code (`claude auth login`) and/or Antigravity CLI (`agy`) to enable automated cross-harness adversarial PR reviews.",
				},
			},
		}, nil
	}

	prompt := buildAdversarialPrompt(req)
	args := buildAdversarialCLIArgs(chosenRunner, binPath, modelOverride, prompt)
	wrapped := harness.WrapSubscriptionEnv(args, stripKeys)

	runCtx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	cmd := exec.CommandContext(runCtx, wrapped[0], wrapped[1:]...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	if err != nil {
		return AdversarialReviewResult{
			ReviewerRunner: chosenRunner,
			Verdict:        "needs_human",
			RiskLevel:      MaxRisk(req.StaticFloor.Floor, RiskMedium),
			Summary:        fmt.Sprintf("Adversarial reviewer (%s) exited with error (%v); failing closed to human review.", chosenRunner, err),
			Findings: []store.PRReviewFinding{
				{Severity: "medium", Category: "correctness", Message: strings.TrimSpace(stderr.String())},
			},
		}, nil
	}

	parsed, parseErr := ParseAdversarialJSON(stdout.String())
	if parseErr != nil {
		return AdversarialReviewResult{
			ReviewerRunner: chosenRunner,
			Verdict:        "needs_human",
			RiskLevel:      MaxRisk(req.StaticFloor.Floor, RiskMedium),
			Summary:        fmt.Sprintf("Adversarial reviewer (%s) returned non-JSON output (%v); failing closed to human review.", chosenRunner, parseErr),
			Findings: []store.PRReviewFinding{
				{Severity: "medium", Category: "correctness", Message: truncateText(strings.TrimSpace(stdout.String()), 400)},
			},
		}, nil
	}
	parsed.ReviewerRunner = chosenRunner
	return parsed, nil
}

func buildAdversarialCLIArgs(runner, binPath, modelOverride, prompt string) []string {
	switch runner {
	case harness.RunnerClaudeMax:
		args := []string{binPath, "-p", prompt, "--output-format", "text"}
		if modelOverride != "" {
			args = append(args, "--model", modelOverride)
		}
		return args
	case harness.RunnerGeminiUltra:
		return []string{binPath, "-p", prompt}
	default:
		return []string{binPath, "-p", prompt}
	}
}

func buildAdversarialPrompt(req AdversarialReviewRequest) string {
	diff := truncateText(req.DiffExcerpt, 16000)
	var b strings.Builder
	b.WriteString("You are an adversarial senior staff security & reliability reviewer for darkfactory.\n")
	b.WriteString("Your job is to catch subtle bugs, security/privacy regressions, missing tests, scope drift, or goal misalignment.\n")
	b.WriteString("Respond with ONLY a single valid JSON object matching this exact schema (no markdown fences, no prose):\n")
	b.WriteString(`{"verdict":"approve|request_changes|needs_human","risk_level":"low|medium|high","objective_score":0,"summary":"...","findings":[{"severity":"low|medium|high|critical","category":"security|correctness|objective|tests|scope|infra","path":"...","message":"..."}]}`)
	b.WriteString("\n\nRules:\n")
	b.WriteString("- Return verdict=\"approve\" and risk_level=\"low\" ONLY for clean, well-tested, narrow changes with no security, auth, billing, infra, or breaking UX risk.\n")
	b.WriteString("- Return risk_level=\"medium\" or \"high\" whenever human eyes should verify the PR before merging.\n")
	fmt.Fprintf(&b, "\nPR #%d: %s (repo: %s, branch: %s, builder: %s)\n", req.PRNumber, req.Title, req.RepoName, req.Branch, req.BuilderRunner)
	fmt.Fprintf(&b, "Static Risk Floor: %s (reasons: %s)\n", req.StaticFloor.Floor, strings.Join(req.StaticFloor.Reasons, "; "))
	if req.ObjectiveContext != "" {
		b.WriteString("\n" + req.ObjectiveContext + "\n")
	}
	fmt.Fprintf(&b, "\nTouched Paths (%d): %s\n", len(req.TouchedPaths), strings.Join(req.TouchedPaths, ", "))
	b.WriteString("\nDiff:\n")
	b.WriteString(diff)
	return b.String()
}

// ParseAdversarialJSON extracts and validates the JSON object from CLI stdout (tolerating surrounding noise).
func ParseAdversarialJSON(raw string) (AdversarialReviewResult, error) {
	s := strings.TrimSpace(raw)
	start := strings.Index(s, "{")
	end := strings.LastIndex(s, "}")
	if start < 0 || end <= start {
		return AdversarialReviewResult{}, fmt.Errorf("no JSON object found in output")
	}
	var out AdversarialReviewResult
	if err := json.Unmarshal([]byte(s[start:end+1]), &out); err != nil {
		return AdversarialReviewResult{}, err
	}
	switch strings.ToLower(strings.TrimSpace(out.Verdict)) {
	case "approve", "request_changes", "needs_human":
		out.Verdict = strings.ToLower(strings.TrimSpace(out.Verdict))
	default:
		out.Verdict = "needs_human"
	}
	switch strings.ToLower(strings.TrimSpace(out.RiskLevel)) {
	case RiskLow, RiskMedium, RiskHigh:
		out.RiskLevel = strings.ToLower(strings.TrimSpace(out.RiskLevel))
	default:
		out.RiskLevel = RiskMedium
	}
	if out.ObjectiveScore < 0 {
		out.ObjectiveScore = 0
	}
	if out.ObjectiveScore > 100 {
		out.ObjectiveScore = 100
	}
	if out.Findings == nil {
		out.Findings = []store.PRReviewFinding{}
	}
	return out, nil
}

// FormatPRReviewComment renders the structured GitHub PR review comment posted by darkfactory.
func FormatPRReviewComment(pr store.PRReview, disp PRDisposition) string {
	var b strings.Builder
	b.WriteString("<!-- darkfactory-adversarial-review -->\n")
	fmt.Fprintf(&b, "### darkfactory Adversarial Risk Review — **%s** (`%s`)\n\n", strings.ToUpper(disp.EffectiveRisk), disp.Action)
	fmt.Fprintf(&b, "| Check | Result |\n| :--- | :--- |\n")
	fmt.Fprintf(&b, "| **Builder -> Reviewer** | `%s` -> `%s` |\n", nonEmpty(pr.BuilderRunner, "agent"), nonEmpty(pr.ReviewerRunner, "pending"))
	fmt.Fprintf(&b, "| **Static Risk Floor** | `%s` %s |\n", pr.StaticRiskFloor, formatReasonsInline(pr.StaticReasons))
	fmt.Fprintf(&b, "| **Adversarial Verdict** | `%s` (AI risk: `%s`, objective fit: **%d/100**) |\n", pr.AIVerdict, pr.AIRiskLevel, pr.ObjectiveScore)
	fmt.Fprintf(&b, "| **Effective Risk** | **`%s`** |\n", disp.EffectiveRisk)
	fmt.Fprintf(&b, "| **CI Status** | `%s` (retries: %d) |\n", pr.CIStatus, pr.CIRetryCount)
	fmt.Fprintf(&b, "| **Disposition** | %s |\n\n", disp.Reason)

	if pr.ReviewSummary != "" {
		fmt.Fprintf(&b, "**Summary:** %s\n\n", pr.ReviewSummary)
	}
	if len(pr.Findings) > 0 {
		b.WriteString("**Findings:**\n")
		for _, f := range pr.Findings {
			loc := ""
			if f.Path != "" {
				loc = fmt.Sprintf(" (`%s`)", f.Path)
			}
			fmt.Fprintf(&b, "- `[%s/%s]`%s %s\n", f.Severity, f.Category, loc, f.Message)
		}
		b.WriteString("\n")
	}
	if disp.RequiresHuman {
		b.WriteString("> **Human Review Required:** Auto-merge was blocked by defense-in-depth policy. Review this PR in GitHub or tap **Approve & Merge** in darkfactory.\n")
	}
	return b.String()
}

func formatReasonsInline(reasons []string) string {
	if len(reasons) == 0 {
		return "(no sensitive path triggers)"
	}
	return "(" + strings.Join(reasons, "; ") + ")"
}

func nonEmpty(v, fallback string) string {
	if strings.TrimSpace(v) == "" {
		return fallback
	}
	return v
}

func truncateText(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max] + "\n... [truncated]"
}
