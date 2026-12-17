package factory

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"github.com/matthewmc1/darkfactory/internal/store"
)

const (
	RiskLow    = "low"
	RiskMedium = "medium"
	RiskHigh   = "high"
)

// StaticRiskResult captures the deterministic defense-in-depth static floor that no LLM can override.
type StaticRiskResult struct {
	Floor       string   `json:"floor"` // low | medium | high
	Reasons     []string `json:"reasons"`
	TouchedApps []string `json:"touched_apps"`
}

// PRDisposition is the auditable merge vs escalation decision combining static floor + adversarial review + CI.
type PRDisposition struct {
	EffectiveRisk   string `json:"effective_risk"` // low | medium | high
	Action          string `json:"action"`         // auto_merge | escalate_human | retry_ci | wait_ci | wait_review
	Reason          string `json:"reason"`
	RequiresHuman   bool   `json:"requires_human"`
	EligibleAutoMrg bool   `json:"eligible_auto_merge"`
}

var highRiskPathSubstrings = []struct {
	needle string
	reason string
}{
	{"infra/", "touches infrastructure definitions (infra/)"},
	{"terraform/", "touches Terraform IaC definitions"},
	{".github/workflows/", "modifies GitHub Actions CI/CD workflows"},
	{"cloudbuild/", "modifies Cloud Build deployment pipelines"},
	{"migrations/", "touches database schema migrations"},
	{"/auth/", "touches authentication logic"},
	{"auth/", "touches authentication logic"},
	{"identity/", "touches identity/session service"},
	{"billing/", "touches billing / checkout code"},
	{"stripe/", "touches Stripe payment integration"},
	{"payment", "touches payment processing"},
	{"privacy/", "touches privacy / data handling"},
	{"consent/", "touches GDPR / user consent gating"},
	{"/prod/", "touches production environment config"},
	{"deploy-prod", "touches production deployment pipeline"},
	{"campaigns/", "touches external marketing campaign dispatch"},
	{"marketing/dispatch", "touches external marketing distribution"},
	{"resend", "touches outbound email dispatch"},
}

var mediumRiskPathSubstrings = []struct {
	needle string
	reason string
}{
	{"packages/", "modifies shared workspace packages affecting multiple apps"},
	{"services/", "modifies shared backend service code"},
	{"nginx.conf", "modifies web server / CSP configuration"},
	{"dockerfile", "modifies container build definition"},
	{"package-lock.json", "modifies dependency lockfile"},
	{"pnpm-lock.yaml", "modifies dependency lockfile"},
	{"go.mod", "modifies Go module dependencies"},
	{"go.sum", "modifies Go module checksums"},
}

func riskRank(level string) int {
	switch strings.ToLower(strings.TrimSpace(level)) {
	case RiskHigh:
		return 3
	case RiskMedium:
		return 2
	case RiskLow:
		return 1
	default:
		return 2 // fail-closed: unknown risk defaults to medium
	}
}

// MaxRisk returns the stricter of two risk levels (fail-closed on unknown values).
func MaxRisk(a, b string) string {
	ra, rb := riskRank(a), riskRank(b)
	if ra >= rb {
		return rankToRisk(ra)
	}
	return rankToRisk(rb)
}

func rankToRisk(rank int) string {
	switch {
	case rank >= 3:
		return RiskHigh
	case rank == 2:
		return RiskMedium
	default:
		return RiskLow
	}
}

// EvaluateStaticRiskFloor computes a hard deterministic risk floor from changed file paths and diff size.
// Even if an AI reviewer scores a PR as "low", a high/medium static floor ALWAYS prevents auto-merge.
func EvaluateStaticRiskFloor(paths []string, filesChanged, linesChanged int, extraSensitive []string) StaticRiskResult {
	floorRank := 1 // low
	reasonSet := map[string]bool{}
	reasons := []string{}
	addReason := func(rank int, msg string) {
		if rank > floorRank {
			floorRank = rank
		}
		if !reasonSet[msg] {
			reasonSet[msg] = true
			reasons = append(reasons, msg)
		}
	}

	appSet := map[string]bool{}
	for _, raw := range paths {
		p := filepath.ToSlash(strings.TrimSpace(raw))
		if p == "" {
			continue
		}
		pl := strings.ToLower(p)

		// Detect app ownership (apps/<name>/...)
		if strings.HasPrefix(pl, "apps/") {
			parts := strings.Split(p, "/")
			if len(parts) >= 2 && parts[1] != "" {
				appSet[parts[1]] = true
			}
		}

		// File extension checks
		if strings.HasSuffix(pl, ".tf") || strings.HasSuffix(pl, ".tfvars") {
			addReason(3, "touches Terraform (.tf/.tfvars) infrastructure")
		}
		if strings.HasSuffix(pl, ".sql") && strings.Contains(pl, "migration") {
			addReason(3, "touches SQL migration file")
		}

		// Built-in high-risk paths
		for _, rule := range highRiskPathSubstrings {
			if strings.Contains(pl, rule.needle) {
				addReason(3, rule.reason)
			}
		}
		// Built-in medium-risk paths
		for _, rule := range mediumRiskPathSubstrings {
			if strings.Contains(pl, rule.needle) {
				addReason(2, rule.reason)
			}
		}

		// Extra repo/app-specific sensitive glob/prefix rules
		for _, pat := range extraSensitive {
			pat = strings.TrimSpace(filepath.ToSlash(pat))
			if pat == "" {
				continue
			}
			if matchSensitivePattern(p, pat) {
				addReason(3, fmt.Sprintf("matches app/repo sensitive rule %q", pat))
			}
		}
	}

	touchedApps := make([]string, 0, len(appSet))
	for app := range appSet {
		touchedApps = append(touchedApps, app)
	}
	sort.Strings(touchedApps)
	if len(touchedApps) > 1 {
		addReason(2, fmt.Sprintf("spans multiple apps (%s)", strings.Join(touchedApps, ", ")))
	}

	// Blast-radius thresholds
	effectiveFiles := filesChanged
	if len(paths) > effectiveFiles {
		effectiveFiles = len(paths)
	}
	if effectiveFiles > 25 || linesChanged > 1200 {
		addReason(3, fmt.Sprintf("large blast radius (%d files, %d changed lines)", effectiveFiles, linesChanged))
	} else if effectiveFiles > 12 || linesChanged > 450 {
		addReason(2, fmt.Sprintf("moderate blast radius (%d files, %d changed lines)", effectiveFiles, linesChanged))
	}

	return StaticRiskResult{
		Floor:       rankToRisk(floorRank),
		Reasons:     reasons,
		TouchedApps: touchedApps,
	}
}

func matchSensitivePattern(path, pattern string) bool {
	pl := strings.ToLower(path)
	pat := strings.ToLower(pattern)
	if strings.HasSuffix(pat, "/**") {
		prefix := strings.TrimSuffix(pat, "/**")
		return pl == prefix || strings.HasPrefix(pl, prefix+"/")
	}
	if strings.HasPrefix(pat, "**/") {
		suffix := strings.TrimPrefix(pat, "**/")
		if strings.HasSuffix(suffix, "/**") {
			mid := strings.TrimSuffix(suffix, "/**")
			return strings.Contains("/"+pl+"/", "/"+mid+"/")
		}
		return strings.HasSuffix(pl, "/"+suffix) || pl == suffix
	}
	ok, _ := filepath.Match(pat, pl)
	return ok || strings.Contains(pl, strings.Trim(pat, "*"))
}

// DecidePRDisposition computes the final deterministic disposition for a PR review record.
func DecidePRDisposition(pr store.PRReview, cfg store.FactoryLoopConfig, autoMergedToday int, appDailyCap int) PRDisposition {
	// Effective risk fails closed if AI review has not completed yet.
	aiRisk := pr.AIRiskLevel
	if aiRisk == "" || aiRisk == "pending" {
		aiRisk = RiskMedium
	}
	effective := MaxRisk(pr.StaticRiskFloor, aiRisk)

	// 1. If adversarial reviewer explicitly escalated needs_human (or reviewer offline), escalate immediately.
	if pr.AIVerdict == "needs_human" {
		reason := fmt.Sprintf("Adversarial reviewer (%s) flagged needs_human with risk=%s", pr.ReviewerRunner, effective)
		if len(pr.StaticReasons) > 0 {
			reason += " · static floor: " + strings.Join(pr.StaticReasons, "; ")
		}
		return PRDisposition{
			EffectiveRisk: effective,
			Action:        "escalate_human",
			Reason:        reason,
			RequiresHuman: true,
		}
	}

	// 2. Check CI failure & retry budget.
	if pr.CIStatus == "failing" {
		if pr.CIRetryCount >= cfg.MaxCIRetries {
			return PRDisposition{
				EffectiveRisk: effective,
				Action:        "escalate_human",
				Reason:        fmt.Sprintf("CI failed after %d/%d automatic retries — escalating to human review", pr.CIRetryCount, cfg.MaxCIRetries),
				RequiresHuman: true,
			}
		}
		return PRDisposition{
			EffectiveRisk: effective,
			Action:        "retry_ci",
			Reason:        fmt.Sprintf("CI failing (attempt %d/%d) — eligible for automated fix retry", pr.CIRetryCount+1, cfg.MaxCIRetries),
		}
	}

	// 2. If adversarial review hasn't completed yet, wait.
	if pr.AIVerdict == "" || pr.AIVerdict == "pending" {
		return PRDisposition{
			EffectiveRisk: effective,
			Action:        "wait_review",
			Reason:        "Awaiting cross-harness adversarial review",
		}
	}

	// 3. Adversarial reviewer explicitly rejected or flagged needs_human.
	if pr.AIVerdict == "request_changes" || pr.AIVerdict == "needs_human" {
		return PRDisposition{
			EffectiveRisk: effective,
			Action:        "escalate_human",
			Reason:        fmt.Sprintf("Adversarial reviewer (%s) returned %s with risk=%s", pr.ReviewerRunner, pr.AIVerdict, effective),
			RequiresHuman: true,
		}
	}

	// 4. Medium or High effective risk ALWAYS escalates to humans.
	if effective != RiskLow {
		reason := fmt.Sprintf("Effective risk is %s (static_floor=%s, ai_risk=%s)", effective, pr.StaticRiskFloor, pr.AIRiskLevel)
		if len(pr.StaticReasons) > 0 {
			reason += ": " + strings.Join(pr.StaticReasons, "; ")
		}
		return PRDisposition{
			EffectiveRisk: effective,
			Action:        "escalate_human",
			Reason:        reason,
			RequiresHuman: true,
		}
	}

	// 5. Low risk + adversarial approve, wait for CI to finish passing.
	if pr.CIStatus != "passing" {
		return PRDisposition{
			EffectiveRisk:   RiskLow,
			Action:          "wait_ci",
			Reason:          "Low-risk PR approved by adversarial review; waiting for GitHub CI checks to pass",
			EligibleAutoMrg: true,
		}
	}

	// 6. Enforce global toggle + daily auto-merge cap.
	if !cfg.AutoMergeEnabled {
		return PRDisposition{
			EffectiveRisk:   RiskLow,
			Action:          "escalate_human",
			Reason:          "Low-risk PR passed CI & adversarial review, but auto-merge is currently paused (dry-run mode)",
			RequiresHuman:   true,
			EligibleAutoMrg: true,
		}
	}

	capLimit := cfg.DailyAutoMergeCap
	if appDailyCap > 0 && (capLimit == 0 || appDailyCap < capLimit) {
		capLimit = appDailyCap
	}
	if capLimit > 0 && autoMergedToday >= capLimit {
		return PRDisposition{
			EffectiveRisk:   RiskLow,
			Action:          "escalate_human",
			Reason:          fmt.Sprintf("Daily auto-merge cap reached (%d/%d today) — queuing for human review", autoMergedToday, capLimit),
			RequiresHuman:   true,
			EligibleAutoMrg: true,
		}
	}

	return PRDisposition{
		EffectiveRisk:   RiskLow,
		Action:          "auto_merge",
		Reason:          fmt.Sprintf("Low risk (static=low, ai=low), adversarial %s approved, CI green (%d/%d daily cap)", pr.ReviewerRunner, autoMergedToday, capLimit),
		EligibleAutoMrg: true,
	}
}
