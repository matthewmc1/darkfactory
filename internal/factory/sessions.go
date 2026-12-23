package factory

import (
	"context"
	"fmt"
	"strings"

	"github.com/matthewmc1/darkfactory/internal/store"
)

// RecordPRReviewSession creates or updates the unified AutomationSession for a PR review
// so every adversarial review, finding, and auto-merge / escalation decision is reviewable on desktop & mobile.
func (e *Engine) RecordPRReviewSession(ctx context.Context, pr store.PRReview, disp PRDisposition, objectiveContext string) {
	if e.Store == nil {
		return
	}
	var sess store.AutomationSession
	if existing, err := e.Store.FindAutomationSessionByPR(ctx, pr.RepoName, pr.PRNumber); err == nil {
		sess = existing
	} else if pr.IssueNumber > 0 {
		if existing, err := e.Store.FindAutomationSessionByIssue(ctx, pr.RepoName, pr.IssueNumber); err == nil {
			sess = existing
		}
	}
	if sess.ID == "" {
		sess = store.AutomationSession{
			Kind:          "pr_review",
			RepoName:      pr.RepoName,
			AppName:       pr.AppName,
			Title:         fmt.Sprintf("PR #%d · %s", pr.PRNumber, pr.Title),
			TriggerSource: "factory_loop",
			Runner:        pr.BuilderRunner,
			ContextPrompt: fmt.Sprintf("Cross-harness risk & objective review for %s#%d (%s)\nBranch: %s\nFiles (%d): %s",
				pr.RepoName, pr.PRNumber, pr.Title, pr.Branch, pr.FilesChanged, strings.Join(pr.TouchedPaths, ", ")),
		}
	}
	sess.PRReviewID = pr.ID
	sess.PRNumber = pr.PRNumber
	if pr.PRURL != "" {
		sess.PRURL = pr.PRURL
	}
	if pr.Branch != "" {
		sess.Branch = pr.Branch
	}
	if pr.AppName != "" && sess.AppName == "" {
		sess.AppName = pr.AppName
	}
	if objectiveContext != "" && sess.ObjectiveSnapshot == "" {
		sess.ObjectiveSnapshot = objectiveContext
	}
	if pr.PRURL != "" {
		sess.DeliveryArtifacts = store.AppendSessionArtifact(sess.DeliveryArtifacts, store.DeliveryArtifact{
			Kind:  "pr",
			Label: fmt.Sprintf("%s#%d", pr.RepoName, pr.PRNumber),
			URL:   pr.PRURL,
			Ref:   pr.Branch,
		})
	}
	if pr.Branch != "" {
		sess.DeliveryArtifacts = store.AppendSessionArtifact(sess.DeliveryArtifacts, store.DeliveryArtifact{
			Kind:  "branch",
			Label: pr.Branch,
			Ref:   pr.HeadSHA,
		})
	}

	var detailLines []string
	if pr.ReviewSummary != "" {
		detailLines = append(detailLines, pr.ReviewSummary)
	}
	for _, f := range pr.Findings {
		detailLines = append(detailLines, fmt.Sprintf("[%s/%s] %s: %s", f.Severity, f.Category, f.Path, f.Message))
	}
	sess.Transcript = append(sess.Transcript, store.AutomationSessionEntry{
		TS:      store.NowUTC(),
		Stage:   "adversarial_review",
		Actor:   nonEmpty(pr.ReviewerRunner, "adversarial-reviewer"),
		Summary: fmt.Sprintf("Verdict=%s · effective_risk=%s · static=%s · CI=%s · score=%d/100", pr.AIVerdict, disp.EffectiveRisk, pr.StaticRiskFloor, pr.CIStatus, pr.ObjectiveScore),
		Detail:  strings.Join(detailLines, "\n"),
	})

	switch pr.State {
	case "auto_merged":
		sess.DeliveryStatus = "delivered"
		sess.ReviewState = "auto_delivered"
		sess.ReviewedBy = nonEmpty(pr.ReviewerRunner, "auto-merge")
		sess.ReviewedAt = store.NowUTC()
		sess.CompletedAt = store.NowUTC()
		sess.DeliverySummary = fmt.Sprintf("Auto-merged low-risk PR #%d after %s approval & passing CI.", pr.PRNumber, pr.ReviewerRunner)
		sess.Transcript = append(sess.Transcript, store.AutomationSessionEntry{
			TS:      store.NowUTC(),
			Stage:   "delivery",
			Actor:   "darkfactory",
			Summary: sess.DeliverySummary,
		})
	case "escalated_human":
		sess.DeliveryStatus = "awaiting_review"
		if sess.ReviewState == "" || sess.ReviewState == "auto_delivered" {
			sess.ReviewState = "pending"
		}
		sess.DeliverySummary = fmt.Sprintf("Escalated %s-risk PR #%d for human review: %s", disp.EffectiveRisk, pr.PRNumber, disp.Reason)
	default:
		if sess.DeliveryStatus == "" {
			sess.DeliveryStatus = "in_progress"
		}
		sess.DeliverySummary = fmt.Sprintf("PR #%d undergoing CI (%s) and adversarial review.", pr.PRNumber, pr.CIStatus)
	}
	_, _ = e.Store.UpsertAutomationSession(ctx, sess)
	e.syncJiraTicketFromPR(ctx, pr)
}

// RecordPRDeliveredSession marks the linked automation session and Jira ticket as delivered once merged on GitHub or via 1-tap approval.
func (e *Engine) RecordPRDeliveredSession(ctx context.Context, pr store.PRReview, actor, note string) {
	if e.Store == nil {
		return
	}
	// Always sync any linked Jira ticket (by [KEY] in PR title, issue number, or PR number) even if no prior PR session exists.
	e.syncJiraTicketFromPR(ctx, pr)

	sess, err := e.Store.FindAutomationSessionByPR(ctx, pr.RepoName, pr.PRNumber)
	if err != nil && pr.IssueNumber > 0 {
		sess, err = e.Store.FindAutomationSessionByIssue(ctx, pr.RepoName, pr.IssueNumber)
	}
	if err != nil {
		return
	}
	if pr.PRNumber > 0 {
		sess.PRNumber = pr.PRNumber
	}
	if pr.PRURL != "" {
		sess.PRURL = pr.PRURL
	}
	now := store.NowUTC()
	if pr.State == "approved_merged" || pr.State == "auto_merged" {
		sess.DeliveryStatus = "delivered"
		if sess.ReviewState == "pending" || sess.ReviewState == "" {
			sess.ReviewState = "approved"
		}
		sess.DeliverySummary = fmt.Sprintf("Delivered: PR #%d merged (%s).", pr.PRNumber, nonEmpty(note, "squash-merged"))
	} else {
		sess.DeliveryStatus = "changes_requested"
		sess.DeliverySummary = fmt.Sprintf("PR #%d closed without merge.", pr.PRNumber)
	}
	if actor != "" {
		sess.ReviewedBy = actor
	}
	if note != "" {
		sess.ReviewNote = note
	}
	sess.ReviewedAt = now
	sess.CompletedAt = now
	sess.Transcript = append(sess.Transcript, store.AutomationSessionEntry{
		TS:      now,
		Stage:   "delivery",
		Actor:   nonEmpty(actor, "github"),
		Summary: sess.DeliverySummary,
		Detail:  note,
	})
	_, _ = e.Store.UpsertAutomationSession(ctx, sess)
}

func (e *Engine) syncJiraTicketFromPR(ctx context.Context, pr store.PRReview) {
	if e.Store == nil {
		return
	}
	key := ExtractJiraKey(pr.Title)
	var tk store.JiraTicket
	var found bool
	if key != "" {
		if existing, err := e.Store.GetJiraTicket(ctx, key); err == nil {
			tk = existing
			found = true
		}
	}
	if !found && (pr.IssueNumber > 0 || pr.PRNumber > 0) {
		if list, err := e.Store.ListJiraTickets(ctx, pr.RepoName, "", 80); err == nil {
			for _, item := range list {
				if (pr.PRNumber > 0 && item.PRNumber == pr.PRNumber) || (pr.IssueNumber > 0 && item.GitHubIssueNumber == pr.IssueNumber) {
					tk = item
					found = true
					break
				}
			}
		}
	}
	if !found {
		return
	}
	if pr.PRNumber > 0 {
		tk.PRNumber = pr.PRNumber
	}
	if pr.PRURL != "" {
		tk.PRURL = pr.PRURL
	}
	switch pr.State {
	case "auto_merged", "approved_merged":
		tk.WorkflowState = "delivered"
		tk.Status = "Done"
	case "escalated_human", "pending_review":
		if tk.WorkflowState != "delivered" {
			tk.WorkflowState = "in_review"
		}
	}
	_, _ = e.Store.UpsertJiraTicket(ctx, tk)
}

// RecordPlannerSession captures Objective Planner KPI gap analysis and created tickets as a reviewable context session.
func (e *Engine) RecordPlannerSession(ctx context.Context, repoName, appName, objectiveSnap string, proposals []PlannedTicketProposal) {
	if e.Store == nil || len(proposals) == 0 {
		return
	}
	now := store.NowUTC()
	created := 0
	var artifacts []store.DeliveryArtifact
	var lines []string
	for _, p := range proposals {
		if p.Created {
			created++
			artifacts = store.AppendSessionArtifact(artifacts, store.DeliveryArtifact{
				Kind:  "issue",
				Label: fmt.Sprintf("%s#%d", p.RepoName, p.GitHubNumber),
				URL:   p.GitHubURL,
				Ref:   p.AppName,
			})
		}
		lines = append(lines, fmt.Sprintf("- [%s] %s (%s)", p.PredictedRisk, p.Title, p.ExpectedImpact))
	}
	summary := fmt.Sprintf("Drafted %d KPI-gap proposal(s)", len(proposals))
	if created > 0 {
		summary = fmt.Sprintf("Opened %d needs-human GitHub ticket(s) from %d KPI gap(s)", created, len(proposals))
	}
	sess := store.AutomationSession{
		Kind:              "planner",
		RepoName:          repoName,
		AppName:           appName,
		Title:             fmt.Sprintf("Objective Planner · %s", nonEmpty(appName, repoName)),
		TriggerSource:     "planner",
		Runner:            "objective-planner",
		ObjectiveSnapshot: objectiveSnap,
		ContextPrompt:     fmt.Sprintf("KPI gap planning for %s (apps/%s)", repoName, appName),
		Transcript: []store.AutomationSessionEntry{
			{
				TS:      now,
				Stage:   "delivery",
				Actor:   "objective-planner",
				Summary: summary,
				Detail:  strings.Join(lines, "\n"),
			},
		},
		DeliveryStatus:    "awaiting_review",
		DeliverySummary:   summary,
		DeliveryArtifacts: artifacts,
		ReviewState:       "pending",
		StartedAt:         now,
		CompletedAt:       now,
	}
	_, _ = e.Store.UpsertAutomationSession(ctx, sess)
}

// RecordSRETriageSession records an automated SRE alert triage and any raised GitHub incident ticket.
func (e *Engine) RecordSRETriageSession(ctx context.Context, inc store.SREIncident) {
	if e.Store == nil {
		return
	}
	now := store.NowUTC()
	var artifacts []store.DeliveryArtifact
	artifacts = store.AppendSessionArtifact(artifacts, store.DeliveryArtifact{
		Kind:  "incident",
		Label: fmt.Sprintf("%s %s (%s)", inc.Severity, inc.ServiceName, inc.ID),
		Ref:   inc.ID,
	})
	if inc.GitHubIssueNumber > 0 {
		artifacts = store.AppendSessionArtifact(artifacts, store.DeliveryArtifact{
			Kind:  "issue",
			Label: fmt.Sprintf("%s#%d", inc.RepoName, inc.GitHubIssueNumber),
			URL:   inc.GitHubIssueURL,
		})
	}
	sess := store.AutomationSession{
		Kind:          "sre_triage",
		RepoName:      inc.RepoName,
		AppName:       inc.AppName,
		Title:         fmt.Sprintf("[%s] %s", inc.Severity, inc.Title),
		TriggerSource: nonEmpty(inc.Source, "gcp_monitoring"),
		Runner:        "sre-triage",
		IssueNumber:   inc.GitHubIssueNumber,
		IssueURL:      inc.GitHubIssueURL,
		ContextPrompt: fmt.Sprintf("Alert on %s (%s): %s", inc.ServiceName, inc.Severity, inc.Summary),
		Transcript: []store.AutomationSessionEntry{
			{
				TS:      now,
				Stage:   "execution",
				Actor:   "sre-triage",
				Summary: fmt.Sprintf("Triaged %s incident %s (status=%s)", inc.Severity, inc.ID, inc.Status),
				Detail:  inc.TriageNotes,
			},
		},
		DeliveryStatus:    "awaiting_review",
		DeliverySummary:   nonEmpty(inc.TriageNotes, fmt.Sprintf("Triaged %s alert on %s", inc.Severity, inc.ServiceName)),
		DeliveryArtifacts: artifacts,
		ReviewState:       "pending",
		StartedAt:         now,
		CompletedAt:       now,
	}
	_, _ = e.Store.UpsertAutomationSession(ctx, sess)
}
