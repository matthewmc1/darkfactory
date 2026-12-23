package factory

import (
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"strings"
	"time"

	"github.com/matthewmc1/darkfactory/internal/store"
)

// ParseObservabilityWebhook normalizes GCP Cloud Monitoring v1.2 webhooks, OTel alerts,
// and PostHog anomaly payloads into a canonical store.SREIncident.
func ParseObservabilityWebhook(defaultSource string, raw []byte) (store.SREIncident, error) {
	if defaultSource == "" {
		defaultSource = "gcp_monitoring"
	}
	var payload map[string]any
	if err := json.Unmarshal(raw, &payload); err != nil {
		return store.SREIncident{}, fmt.Errorf("invalid webhook json: %w", err)
	}

	inc := store.SREIncident{
		Source:   defaultSource,
		Severity: "P2",
		Status:   "open",
	}

	// GCP Cloud Monitoring webhook format: {"incident": {...}}
	if nested, ok := payload["incident"].(map[string]any); ok {
		inc.Source = "gcp_monitoring"
		inc.ExternalID = strField(nested, "incident_id")
		policy := strField(nested, "policy_name")
		cond := strField(nested, "condition_name")
		inc.Summary = strField(nested, "summary")
		if policy != "" {
			inc.Title = policy
			if cond != "" && cond != policy {
				inc.Title = policy + ": " + cond
			}
		} else {
			inc.Title = strField(nested, "summary")
		}
		inc.Severity = normalizeSeverity(strField(nested, "severity"))
		if res, ok := nested["resource"].(map[string]any); ok {
			if labels, ok := res["labels"].(map[string]any); ok {
				inc.ServiceName = firstNonEmpty(
					strField(labels, "service_name"),
					strField(labels, "configuration_name"),
					strField(labels, "container_name"),
					strField(labels, "instance_id"),
				)
				inc.AppName = firstNonEmpty(strField(labels, "app"), strField(labels, "app_name"))
			}
		}
		if metricLabels, ok := nested["metric"].(map[string]any); ok {
			if labels, ok := metricLabels["labels"].(map[string]any); ok && inc.ServiceName == "" {
				inc.ServiceName = strField(labels, "service_name")
			}
		}
		if strField(nested, "state") == "closed" {
			inc.Status = "resolved"
			inc.ResolvedAt = store.NowUTC()
		}
		inc.LogsSnippet = strField(nested, "documentation")
		if inc.LogsSnippet == "" {
			if doc, ok := nested["documentation"].(map[string]any); ok {
				inc.LogsSnippet = strField(doc, "content")
			}
		}
	} else {
		// Generic / OTel / PostHog / manual alert payload
		inc.Source = firstNonEmpty(strField(payload, "source"), defaultSource)
		inc.ExternalID = strField(payload, "external_id")
		inc.RepoName = strField(payload, "repo_name")
		inc.AppName = firstNonEmpty(strField(payload, "app_name"), strField(payload, "app"))
		inc.ServiceName = firstNonEmpty(strField(payload, "service_name"), strField(payload, "otel_service_name"))
		inc.Severity = normalizeSeverity(strField(payload, "severity"))
		inc.Title = strField(payload, "title")
		inc.Summary = strField(payload, "summary")
		inc.LogsSnippet = strField(payload, "logs_snippet")
		inc.Stacktrace = strField(payload, "stacktrace")
	}

	if strings.TrimSpace(inc.Title) == "" {
		return store.SREIncident{}, fmt.Errorf("incident webhook missing title or policy_name")
	}
	return inc, nil
}

// TriageIncident correlates an observability alert to an app_objective, identifies the suspect commit SHA
// in git history, writes SRE triage notes, optionally opens a GitHub `incident` + `needs-human` ticket,
// and dispatches a redacted alert to the SRE channel.
func (e *Engine) TriageIncident(ctx context.Context, incidentID string, createGitHubIssue bool) (store.SREIncident, error) {
	if e.Store == nil {
		return store.SREIncident{}, fmt.Errorf("store unavailable")
	}
	inc, err := e.Store.GetSREIncident(ctx, incidentID)
	if err != nil {
		return store.SREIncident{}, err
	}

	// 1. Match service_name / app_name against registered app_objectives.
	objs, _ := e.Store.ListAppObjectives(ctx, inc.RepoName)
	var matchedObj *store.AppObjective
	svcLower := strings.ToLower(strings.TrimSpace(inc.ServiceName))
	appLower := strings.ToLower(strings.TrimSpace(inc.AppName))
	for i := range objs {
		o := objs[i]
		if (appLower != "" && strings.ToLower(o.AppName) == appLower) ||
			(svcLower != "" && (strings.ToLower(o.Observability.GCPService) == svcLower ||
				strings.ToLower(o.Observability.OTelServiceName) == svcLower ||
				strings.Contains(svcLower, strings.ToLower(o.AppName)))) {
			matchedObj = &o
			break
		}
	}
	if matchedObj != nil {
		if inc.RepoName == "" {
			inc.RepoName = matchedObj.RepoName
		}
		if inc.AppName == "" {
			inc.AppName = matchedObj.AppName
		}
	}

	// 2. Correlate suspect recent commit SHA from local repository checkout if available.
	var repoPath string
	if inc.RepoName != "" {
		if reg, err := e.Store.GetRepoByName(ctx, inc.RepoName); err == nil {
			repoPath = reg.LocalPath
		}
	}
	if repoPath != "" && inc.SuspectSHA == "" {
		sha, author, subject := findSuspectCommit(ctx, repoPath, inc.AppName)
		if sha != "" {
			inc.SuspectSHA = sha
			inc.SuspectAuthor = author
			if inc.TriageNotes == "" {
				inc.TriageNotes = fmt.Sprintf("Most recent commit touching %s: %s (%s) — %s",
					nonEmpty(inc.AppName, "repo"), sha[:minInt(len(sha), 10)], author, subject)
			}
		}
	}

	if inc.TriageNotes == "" {
		inc.TriageNotes = fmt.Sprintf("Triaged %s alert (%s) for service %s; ready for rollback or fix ticket.",
			inc.Severity, inc.Source, nonEmpty(inc.ServiceName, nonEmpty(inc.AppName, "unknown")))
	}
	inc.Status = "triaging"

	// 3. Optionally raise a structured GitHub `incident` + `needs-human` ticket.
	if createGitHubIssue && inc.GitHubIssueNumber == 0 && strings.Contains(inc.RepoName, "/") && !strings.HasPrefix(inc.RepoName, "org/") {
		riskLabel := "risk:high"
		if inc.Severity == "P2" || inc.Severity == "P3" {
			riskLabel = "risk:medium"
		}
		labels := []string{LabelIncident, LabelNeedsHuman, "workstream:sre", riskLabel}
		if inc.AppName != "" {
			labels = append(labels, "app:"+inc.AppName)
		}
		issueTitle := fmt.Sprintf("[%s][SRE] %s", inc.Severity, inc.Title)
		issueBody := formatIncidentGitHubBody(inc, matchedObj)
		if num, url, err := e.gh().CreateIssue(ctx, inc.RepoName, issueTitle, issueBody, labels); err == nil {
			inc.GitHubIssueNumber = num
			inc.GitHubIssueURL = url
			inc.Status = "ticket_raised"
		}
	}

	updated, err := e.Store.UpdateSREIncident(ctx, inc)
	if err == nil {
		e.RecordSRETriageSession(ctx, updated)
		_, _ = e.Store.RecordWatchdogEvent(ctx, store.WatchdogEvent{
			Kind:     "sre_incident_triaged",
			Severity: "critical",
			Repo:     updated.RepoName,
			Summary:  fmt.Sprintf("SRE triaged %s incident %s (%s) -> status=%s issue=#%d", updated.Severity, updated.ID, updated.Title, updated.Status, updated.GitHubIssueNumber),
		})
		e.sendRedactedAlert(ctx, fmt.Sprintf("SRE %s Incident", updated.Severity), fmt.Sprintf("%s (%s) — status %s", updated.Title, nonEmpty(updated.ServiceName, updated.AppName), updated.Status))
	}
	return updated, err
}

func findSuspectCommit(ctx context.Context, repoPath, appName string) (sha, author, subject string) {
	cmdCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	args := []string{"-C", repoPath, "log", "-n", "1", "--format=%H|%an|%s"}
	if appName != "" {
		args = append(args, "--", "apps/"+appName)
	}
	out, err := exec.CommandContext(cmdCtx, "git", args...).Output()
	if err != nil || strings.TrimSpace(string(out)) == "" {
		if appName != "" {
			out, err = exec.CommandContext(cmdCtx, "git", "-C", repoPath, "log", "-n", "1", "--format=%H|%an|%s").Output()
			if err != nil {
				return "", "", ""
			}
		} else {
			return "", "", ""
		}
	}
	parts := strings.SplitN(strings.TrimSpace(string(out)), "|", 3)
	if len(parts) < 3 {
		return "", "", ""
	}
	return parts[0], parts[1], parts[2]
}

func formatIncidentGitHubBody(inc store.SREIncident, obj *store.AppObjective) string {
	var b strings.Builder
	fmt.Fprintf(&b, "### Automated SRE Incident Report (`%s`)\n\n", inc.ID)
	fmt.Fprintf(&b, "- **Severity:** `%s`\n", inc.Severity)
	fmt.Fprintf(&b, "- **Source:** `%s`\n", inc.Source)
	fmt.Fprintf(&b, "- **Service / App:** `%s` / `%s`\n", nonEmpty(inc.ServiceName, "n/a"), nonEmpty(inc.AppName, "n/a"))
	if inc.SuspectSHA != "" {
		fmt.Fprintf(&b, "- **Suspect Commit:** `%s` by `%s`\n", inc.SuspectSHA, inc.SuspectAuthor)
	}
	if obj != nil && obj.SLO.ErrorRateMaxPct > 0 {
		fmt.Fprintf(&b, "- **SLO Guardrails:** error <= %.2f%% · p95 <= %dms · uptime >= %.2f%%\n",
			obj.SLO.ErrorRateMaxPct, obj.SLO.P95LatencyMs, obj.SLO.UptimeMinPct)
	}
	fmt.Fprintf(&b, "\n#### Summary\n%s\n", nonEmpty(inc.Summary, inc.Title))
	if inc.TriageNotes != "" {
		fmt.Fprintf(&b, "\n#### AI SRE Triage Notes\n%s\n", inc.TriageNotes)
	}
	if inc.LogsSnippet != "" {
		fmt.Fprintf(&b, "\n#### Logs / Alert Context\n```text\n%s\n```\n", truncateText(inc.LogsSnippet, 2500))
	}
	if inc.Stacktrace != "" {
		fmt.Fprintf(&b, "\n#### Stacktrace\n```text\n%s\n```\n", truncateText(inc.Stacktrace, 2500))
	}
	b.WriteString("\n> **Next Step:** Review the suspect commit and triage notes. Replace `needs-human` with `ai-ready` to let a continuous SRE agent draft a targeted fix or rollback PR.\n")
	return b.String()
}

func strField(m map[string]any, key string) string {
	v, ok := m[key]
	if !ok || v == nil {
		return ""
	}
	switch x := v.(type) {
	case string:
		return strings.TrimSpace(x)
	default:
		return ""
	}
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func normalizeSeverity(raw string) string {
	s := strings.ToUpper(strings.TrimSpace(raw))
	switch s {
	case "P0", "CRITICAL", "EMERGENCY", "SEV0", "SEV1":
		return "P0"
	case "P1", "ERROR", "HIGH", "ALERT":
		return "P1"
	case "P2", "WARNING", "WARN", "MEDIUM":
		return "P2"
	case "P3", "INFO", "LOW":
		return "P3"
	default:
		return "P2"
	}
}
