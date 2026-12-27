package factory

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/matthewmc1/darkfactory/internal/harness"
	"github.com/matthewmc1/darkfactory/internal/notify"
	"github.com/matthewmc1/darkfactory/internal/store"
	"github.com/matthewmc1/darkfactory/internal/tasks"
)

const (
	LabelNeedsHuman   = "needs-human"
	LabelAIReady      = "ai-ready"
	LabelAIInProgress = "ai-in-progress"
	LabelAIReview     = "ai-review"
	LabelIncident     = "incident"
)

// StandardLabelSpec defines the factory label contract synced onto managed repositories.
type StandardLabelSpec struct {
	Name        string
	Color       string
	Description string
}

var StandardFactoryLabels = []StandardLabelSpec{
	{Name: LabelNeedsHuman, Color: "D93F0B", Description: "Awaiting human decision, approval, or high-risk PR review"},
	{Name: LabelAIReady, Color: "0E8A16", Description: "Human-approved ticket cleared for autonomous darkfactory agent pickup"},
	{Name: LabelAIInProgress, Color: "1D76DB", Description: "Actively claimed by a darkfactory worker with atomic scope locks"},
	{Name: LabelAIReview, Color: "5319E7", Description: "PR open and undergoing CI + cross-harness adversarial review"},
	{Name: "risk:low", Color: "0E8A16", Description: "Low risk (eligible for auto-merge when CI + adversarial review pass)"},
	{Name: "risk:medium", Color: "FBCA04", Description: "Medium risk — requires direct human review before merge"},
	{Name: "risk:high", Color: "B60205", Description: "High risk — hard-gated by static floor or adversarial review"},
	{Name: LabelIncident, Color: "B60205", Description: "Observability / SRE production or staging incident"},
	{Name: "workstream:product", Color: "0052CC", Description: "Product feature & UX workstream"},
	{Name: "workstream:platform", Color: "006B75", Description: "Shared platform, CI/CD, and architecture workstream"},
	{Name: "workstream:sre", Color: "D93F0B", Description: "Reliability, observability, SLO & incident triage workstream"},
	{Name: "workstream:growth", Color: "C2E0C6", Description: "Onboarding funnel, SEO, content & marketing workstream"},
}

// GitHubIssue represents an open issue returned by GitHub.
type GitHubIssue struct {
	Number int      `json:"number"`
	Title  string   `json:"title"`
	Body   string   `json:"body"`
	URL    string   `json:"url"`
	State  string   `json:"state"`
	Labels []string `json:"labels"`
}

// GitHubPR represents an open pull request returned by GitHub.
type GitHubPR struct {
	Number       int      `json:"number"`
	Title        string   `json:"title"`
	Body         string   `json:"body"`
	URL          string   `json:"url"`
	Branch       string   `json:"branch"`
	HeadSHA      string   `json:"head_sha"`
	Labels       []string `json:"labels"`
	FilesChanged int                 `json:"files_changed"`
	LinesChanged int                 `json:"lines_changed"`
	TouchedPaths []string            `json:"touched_paths"`
	CIStatus     string              `json:"ci_status"` // passing | failing | pending
	CIChecks     []store.PRCheckItem `json:"ci_checks,omitempty"`
	Draft        bool                `json:"draft"`
}

// GitHubClient abstracts gh CLI (Stage 1) and GitHub App REST/GraphQL webhooks (Stage 2).
type GitHubClient interface {
	EnsureStandardLabels(ctx context.Context, repo string) error
	ListOpenIssues(ctx context.Context, repo string) ([]GitHubIssue, error)
	CreateIssue(ctx context.Context, repo, title, body string, labels []string) (int, string, error)
	EditIssueLabels(ctx context.Context, repo string, number int, add, remove []string) error
	ListOpenPRs(ctx context.Context, repo string) ([]GitHubPR, error)
	GetPRDiff(ctx context.Context, repo string, number int) (string, error)
	CommentPR(ctx context.Context, repo string, number int, body string) error
	EditPRLabels(ctx context.Context, repo string, number int, add, remove []string) error
	SquashMergePR(ctx context.Context, repo string, number int, subject string) error
	CheckProjectV2Scope(ctx context.Context) (bool, string)
	MirrorToProjectV2(ctx context.Context, owner string, projectNumber int, contentURL string) error
}

// GHCLIClient implements GitHubClient via the authenticated `gh` CLI binary.
type GHCLIClient struct {
	// execRunner is an optional test hook overriding subprocess execution of `gh`.
	execRunner func(ctx context.Context, args ...string) ([]byte, error)

	scopeMu      sync.Mutex
	scopeChecked time.Time
	scopeReady   bool
	scopeDetail  string

	labelsMu    sync.Mutex
	knownLabels map[string]map[string]string // repo -> lower(label) -> canonical label name
}

func (c *GHCLIClient) ghBin() (string, error) {
	bin := harness.ResolveBinary("gh", "")
	if bin == "" {
		return "", fmt.Errorf("gh CLI not found in PATH")
	}
	return bin, nil
}

func (c *GHCLIClient) runGH(ctx context.Context, args ...string) ([]byte, error) {
	if c.execRunner != nil {
		return c.execRunner(ctx, args...)
	}
	bin, err := c.ghBin()
	if err != nil {
		return nil, err
	}
	cmdCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	cmd := exec.CommandContext(cmdCtx, bin, args...)
	cmd.WaitDelay = 500 * time.Millisecond
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("gh %s failed: %w: %s", strings.Join(args[:minInt(len(args), 3)], " "), err, strings.TrimSpace(stderr.String()))
	}
	return stdout.Bytes(), nil
}

func labelSpecForName(name string) (color, description string) {
	clean := strings.TrimSpace(name)
	low := strings.ToLower(clean)
	for _, spec := range StandardFactoryLabels {
		if strings.ToLower(spec.Name) == low {
			return spec.Color, spec.Description
		}
	}
	switch {
	case strings.HasPrefix(low, "workstream:"):
		return "0052CC", "Darkfactory workstream: " + strings.TrimPrefix(clean, "workstream:")
	case strings.HasPrefix(low, "pillar:"):
		return "5319E7", "Product health audit pillar: " + strings.TrimPrefix(clean, "pillar:")
	case strings.HasPrefix(low, "app:"):
		return "006B75", "Product workspace: " + strings.TrimPrefix(clean, "app:")
	case strings.HasPrefix(low, "pattern:"):
		return "D4C5F9", "Detected usage/product pattern: " + strings.TrimPrefix(clean, "pattern:")
	case strings.HasPrefix(low, "track:"):
		return "1D76DB", "Product evolution track: " + strings.TrimPrefix(clean, "track:")
	case strings.HasPrefix(low, "action:remove"), strings.HasPrefix(low, "action:simplify"):
		return "D93F0B", "Product pruning / simplification action: " + strings.TrimPrefix(clean, "action:")
	case strings.HasPrefix(low, "action:"):
		return "0E8A16", "Product evolution action: " + strings.TrimPrefix(clean, "action:")
	case low == "jira":
		return "0052CC", "Mirrored from Jira ticket"
	default:
		return "6E7781", "Managed by darkfactory"
	}
}

func (c *GHCLIClient) invalidateRepoLabels(repo string) {
	c.labelsMu.Lock()
	if c.knownLabels != nil {
		delete(c.knownLabels, repo)
	}
	c.labelsMu.Unlock()
}

func (c *GHCLIClient) loadRepoLabels(ctx context.Context, repo string) map[string]string {
	c.labelsMu.Lock()
	if c.knownLabels != nil {
		if existing, ok := c.knownLabels[repo]; ok {
			cp := make(map[string]string, len(existing))
			for k, v := range existing {
				cp[k] = v
			}
			c.labelsMu.Unlock()
			return cp
		}
	}
	c.labelsMu.Unlock()

	loaded := map[string]string{}
	if out, err := c.runGH(ctx, "label", "list", "--repo", repo, "--limit", "200", "--json", "name"); err == nil {
		var rows []struct {
			Name string `json:"name"`
		}
		if json.Unmarshal(out, &rows) == nil {
			for _, r := range rows {
				n := strings.TrimSpace(r.Name)
				if n != "" {
					loaded[strings.ToLower(n)] = n
				}
			}
		}
	}

	c.labelsMu.Lock()
	if c.knownLabels == nil {
		c.knownLabels = map[string]map[string]string{}
	}
	c.knownLabels[repo] = loaded
	cp := make(map[string]string, len(loaded))
	for k, v := range loaded {
		cp[k] = v
	}
	c.labelsMu.Unlock()
	return cp
}

// ensureLabels guarantees every requested label exists on `repo` before attaching it to an issue or PR.
// Missing labels are created idempotently with `--force` and cached per repo. If a label cannot be created
// (e.g. restricted repo permissions), it is skipped rather than failing ticket creation.
func (c *GHCLIClient) ensureLabels(ctx context.Context, repo string, wanted []string) []string {
	cleaned := make([]string, 0, len(wanted))
	seen := map[string]bool{}
	for _, raw := range wanted {
		l := strings.TrimSpace(raw)
		if l == "" {
			continue
		}
		low := strings.ToLower(l)
		if seen[low] {
			continue
		}
		seen[low] = true
		cleaned = append(cleaned, l)
	}
	if len(cleaned) == 0 {
		return nil
	}

	existing := c.loadRepoLabels(ctx, repo)
	resolved := make([]string, 0, len(cleaned))
	createdAny := map[string]string{}
	for _, l := range cleaned {
		low := strings.ToLower(l)
		if canon, ok := existing[low]; ok {
			resolved = append(resolved, canon)
			continue
		}
		color, desc := labelSpecForName(l)
		if _, err := c.runGH(ctx, "label", "create", l,
			"--repo", repo,
			"--color", color,
			"--description", desc,
			"--force"); err == nil {
			createdAny[low] = l
			resolved = append(resolved, l)
		}
	}
	if len(createdAny) > 0 {
		c.labelsMu.Lock()
		if c.knownLabels == nil {
			c.knownLabels = map[string]map[string]string{}
		}
		if c.knownLabels[repo] == nil {
			c.knownLabels[repo] = map[string]string{}
		}
		for k, v := range createdAny {
			c.knownLabels[repo][k] = v
		}
		c.labelsMu.Unlock()
	}
	return resolved
}

// filterExistingLabels returns only labels that currently exist on `repo`, preventing `gh issue/pr edit --remove-label`
// from failing when a repo does not define the removed label.
func (c *GHCLIClient) filterExistingLabels(ctx context.Context, repo string, names []string) []string {
	if len(names) == 0 {
		return nil
	}
	existing := c.loadRepoLabels(ctx, repo)
	out := make([]string, 0, len(names))
	seen := map[string]bool{}
	for _, raw := range names {
		low := strings.ToLower(strings.TrimSpace(raw))
		if low == "" || seen[low] {
			continue
		}
		if canon, ok := existing[low]; ok {
			seen[low] = true
			out = append(out, canon)
		}
	}
	return out
}

func isLabelNotFoundError(err error) bool {
	if err == nil {
		return false
	}
	low := strings.ToLower(err.Error())
	return strings.Contains(low, "label") && strings.Contains(low, "not found")
}

func (c *GHCLIClient) EnsureStandardLabels(ctx context.Context, repo string) error {
	for _, spec := range StandardFactoryLabels {
		if _, err := c.runGH(ctx, "label", "create", spec.Name,
			"--repo", repo,
			"--color", spec.Color,
			"--description", spec.Description,
			"--force"); err != nil {
			return err
		}
	}
	c.invalidateRepoLabels(repo)
	return nil
}

func (c *GHCLIClient) ListOpenIssues(ctx context.Context, repo string) ([]GitHubIssue, error) {
	out, err := c.runGH(ctx, "issue", "list",
		"--repo", repo,
		"--state", "open",
		"--limit", "100",
		"--json", "number,title,body,url,state,labels")
	if err != nil {
		return nil, err
	}
	var raw []struct {
		Number int    `json:"number"`
		Title  string `json:"title"`
		Body   string `json:"body"`
		URL    string `json:"url"`
		State  string `json:"state"`
		Labels []struct {
			Name string `json:"name"`
		} `json:"labels"`
	}
	if err := json.Unmarshal(out, &raw); err != nil {
		return nil, err
	}
	res := make([]GitHubIssue, 0, len(raw))
	for _, r := range raw {
		labels := make([]string, 0, len(r.Labels))
		for _, l := range r.Labels {
			labels = append(labels, l.Name)
		}
		res = append(res, GitHubIssue{
			Number: r.Number,
			Title:  r.Title,
			Body:   r.Body,
			URL:    r.URL,
			State:  strings.ToLower(r.State),
			Labels: labels,
		})
	}
	return res, nil
}

var issueNumberTailRe = regexp.MustCompile(`/issues/(\d+)$`)

func (c *GHCLIClient) CreateIssue(ctx context.Context, repo, title, body string, labels []string) (int, string, error) {
	buildArgs := func(lbls []string) []string {
		args := []string{"issue", "create", "--repo", repo, "--title", title, "--body", body}
		for _, l := range lbls {
			if strings.TrimSpace(l) != "" {
				args = append(args, "--label", strings.TrimSpace(l))
			}
		}
		return args
	}

	resolved := c.ensureLabels(ctx, repo, labels)
	out, err := c.runGH(ctx, buildArgs(resolved)...)
	if err != nil && isLabelNotFoundError(err) {
		// Cache may be stale (label deleted remotely); invalidate, recreate, and retry once.
		c.invalidateRepoLabels(repo)
		resolved = c.ensureLabels(ctx, repo, labels)
		out, err = c.runGH(ctx, buildArgs(resolved)...)
		if err != nil && isLabelNotFoundError(err) {
			// Final safety fallback: create issue without decorative labels so ticket creation never blocks.
			out, err = c.runGH(ctx, buildArgs(nil)...)
		}
	}
	if err != nil {
		return 0, "", err
	}
	url := strings.TrimSpace(string(out))
	num := 0
	if m := issueNumberTailRe.FindStringSubmatch(url); len(m) == 2 {
		num, _ = strconv.Atoi(m[1])
	}
	return num, url, nil
}

func (c *GHCLIClient) EditIssueLabels(ctx context.Context, repo string, number int, add, remove []string) error {
	buildArgs := func(addLbls, rmLbls []string) []string {
		args := []string{"issue", "edit", strconv.Itoa(number), "--repo", repo}
		for _, l := range addLbls {
			if strings.TrimSpace(l) != "" {
				args = append(args, "--add-label", strings.TrimSpace(l))
			}
		}
		for _, l := range rmLbls {
			if strings.TrimSpace(l) != "" {
				args = append(args, "--remove-label", strings.TrimSpace(l))
			}
		}
		return args
	}
	resolvedAdd := c.ensureLabels(ctx, repo, add)
	resolvedRemove := c.filterExistingLabels(ctx, repo, remove)
	args := buildArgs(resolvedAdd, resolvedRemove)
	if len(args) == 5 {
		return nil
	}
	_, err := c.runGH(ctx, args...)
	if err != nil && isLabelNotFoundError(err) {
		c.invalidateRepoLabels(repo)
		resolvedAdd = c.ensureLabels(ctx, repo, add)
		resolvedRemove = c.filterExistingLabels(ctx, repo, remove)
		args = buildArgs(resolvedAdd, resolvedRemove)
		if len(args) == 5 {
			return nil
		}
		_, err = c.runGH(ctx, args...)
	}
	return err
}

type rawRollupCheck struct {
	Name         string `json:"name"`
	Context      string `json:"context"`
	WorkflowName string `json:"workflowName"`
	Conclusion   string `json:"conclusion"`
	Status       string `json:"status"`
	State        string `json:"state"`
	DetailsURL   string `json:"detailsUrl"`
	TargetURL    string `json:"targetUrl"`
}

type rawGHPR struct {
	Number      int    `json:"number"`
	Title       string `json:"title"`
	Body        string `json:"body"`
	URL         string `json:"url"`
	State       string `json:"state"`
	MergedAt    string `json:"mergedAt"`
	HeadRefName string `json:"headRefName"`
	HeadRefOid  string `json:"headRefOid"`
	Additions   int    `json:"additions"`
	Deletions   int    `json:"deletions"`
	IsDraft     bool   `json:"isDraft"`
	Labels      []struct {
		Name string `json:"name"`
	} `json:"labels"`
	Files []struct {
		Path string `json:"path"`
	} `json:"files"`
	StatusCheckRollup []rawRollupCheck `json:"statusCheckRollup"`
}

func (r rawGHPR) toGitHubPR() GitHubPR {
	labels := make([]string, 0, len(r.Labels))
	for _, l := range r.Labels {
		labels = append(labels, l.Name)
	}
	paths := make([]string, 0, len(r.Files))
	for _, f := range r.Files {
		paths = append(paths, f.Path)
	}
	ci, checks := parseRollupChecks(r.StatusCheckRollup)
	return GitHubPR{
		Number:       r.Number,
		Title:        r.Title,
		Body:         r.Body,
		URL:          r.URL,
		Branch:       r.HeadRefName,
		HeadSHA:      r.HeadRefOid,
		Labels:       labels,
		FilesChanged: len(paths),
		LinesChanged: r.Additions + r.Deletions,
		TouchedPaths: paths,
		CIStatus:     ci,
		CIChecks:     checks,
		Draft:        r.IsDraft,
	}
}

func (c *GHCLIClient) ListOpenPRs(ctx context.Context, repo string) ([]GitHubPR, error) {
	out, err := c.runGH(ctx, "pr", "list",
		"--repo", repo,
		"--state", "open",
		"--limit", "50",
		"--json", "number,title,body,url,headRefName,headRefOid,labels,files,additions,deletions,statusCheckRollup,isDraft")
	if err != nil {
		return nil, err
	}
	var raw []rawGHPR
	if err := json.Unmarshal(out, &raw); err != nil {
		return nil, err
	}
	res := make([]GitHubPR, 0, len(raw))
	for _, r := range raw {
		res = append(res, r.toGitHubPR())
	}
	return res, nil
}

func parseRollupChecks(checks []rawRollupCheck) (string, []store.PRCheckItem) {
	if len(checks) == 0 {
		return "passing", []store.PRCheckItem{} // repos without configured status checks report empty rollup
	}
	items := make([]store.PRCheckItem, 0, len(checks))
	hasFailing := false
	hasPending := false
	for _, chk := range checks {
		conc := strings.ToUpper(strings.TrimSpace(chk.Conclusion))
		st := strings.ToUpper(strings.TrimSpace(chk.Status))
		legacy := strings.ToUpper(strings.TrimSpace(chk.State))

		name := strings.TrimSpace(chk.Name)
		if name == "" {
			name = strings.TrimSpace(chk.Context)
		}
		if name == "" {
			name = "check"
		}
		url := strings.TrimSpace(chk.DetailsURL)
		if url == "" {
			url = strings.TrimSpace(chk.TargetURL)
		}

		normStatus := strings.ToLower(st)
		normConc := strings.ToLower(conc)
		if normStatus == "" {
			switch legacy {
			case "SUCCESS", "FAILURE", "ERROR":
				normStatus = "completed"
			case "PENDING":
				normStatus = "in_progress"
			default:
				normStatus = "completed"
			}
		}
		if normConc == "" {
			switch legacy {
			case "SUCCESS":
				normConc = "success"
			case "FAILURE", "ERROR":
				normConc = "failure"
			case "PENDING":
				normConc = "pending"
			default:
				if normStatus != "completed" {
					normConc = "pending"
				}
			}
		}

		items = append(items, store.PRCheckItem{
			Name:       name,
			Workflow:   strings.TrimSpace(chk.WorkflowName),
			Status:     normStatus,
			Conclusion: normConc,
			DetailsURL: url,
		})

		if conc == "FAILURE" || conc == "TIMED_OUT" || conc == "CANCELLED" || conc == "ACTION_REQUIRED" || legacy == "FAILURE" || legacy == "ERROR" {
			hasFailing = true
		} else if (st != "" && st != "COMPLETED") || legacy == "PENDING" || (conc == "" && legacy == "") {
			hasPending = true
		}
	}
	if hasFailing {
		return "failing", items
	}
	if hasPending {
		return "pending", items
	}
	return "passing", items
}

func (c *GHCLIClient) GetPRDiff(ctx context.Context, repo string, number int) (string, error) {
	out, err := c.runGH(ctx, "pr", "diff", strconv.Itoa(number), "--repo", repo)
	if err != nil {
		return "", err
	}
	return string(out), nil
}

func (c *GHCLIClient) CommentPR(ctx context.Context, repo string, number int, body string) error {
	_, err := c.runGH(ctx, "pr", "comment", strconv.Itoa(number), "--repo", repo, "--body", body)
	return err
}

func (c *GHCLIClient) EditPRLabels(ctx context.Context, repo string, number int, add, remove []string) error {
	buildArgs := func(addLbls, rmLbls []string) []string {
		args := []string{"pr", "edit", strconv.Itoa(number), "--repo", repo}
		for _, l := range addLbls {
			if strings.TrimSpace(l) != "" {
				args = append(args, "--add-label", strings.TrimSpace(l))
			}
		}
		for _, l := range rmLbls {
			if strings.TrimSpace(l) != "" {
				args = append(args, "--remove-label", strings.TrimSpace(l))
			}
		}
		return args
	}
	resolvedAdd := c.ensureLabels(ctx, repo, add)
	resolvedRemove := c.filterExistingLabels(ctx, repo, remove)
	args := buildArgs(resolvedAdd, resolvedRemove)
	if len(args) == 5 {
		return nil
	}
	_, err := c.runGH(ctx, args...)
	if err != nil && isLabelNotFoundError(err) {
		c.invalidateRepoLabels(repo)
		resolvedAdd = c.ensureLabels(ctx, repo, add)
		resolvedRemove = c.filterExistingLabels(ctx, repo, remove)
		args = buildArgs(resolvedAdd, resolvedRemove)
		if len(args) == 5 {
			return nil
		}
		_, err = c.runGH(ctx, args...)
	}
	return err
}

func (c *GHCLIClient) SquashMergePR(ctx context.Context, repo string, number int, subject string) error {
	args := []string{"pr", "merge", strconv.Itoa(number), "--repo", repo, "--squash", "--delete-branch"}
	if strings.TrimSpace(subject) != "" {
		args = append(args, "--subject", strings.TrimSpace(subject))
	}
	_, err := c.runGH(ctx, args...)
	return err
}

func (c *GHCLIClient) CheckProjectV2Scope(ctx context.Context) (bool, string) {
	c.scopeMu.Lock()
	if !c.scopeChecked.IsZero() && time.Since(c.scopeChecked) < 60*time.Second {
		ready, detail := c.scopeReady, c.scopeDetail
		c.scopeMu.Unlock()
		return ready, detail
	}
	c.scopeMu.Unlock()

	tCtx, cancel := context.WithTimeout(ctx, 2500*time.Millisecond)
	defer cancel()
	out, err := c.runGH(tCtx, "auth", "status")
	ready := false
	detail := "gh CLI not authenticated (`gh auth login`)"
	if err == nil {
		s := string(out)
		if strings.Contains(s, "project") {
			ready = true
			detail = "GitHub Project v2 scope active"
		} else {
			detail = "Project v2 mirror ready once granted: run `gh auth refresh -s project`"
		}
	}
	c.scopeMu.Lock()
	c.scopeChecked = time.Now()
	c.scopeReady = ready
	c.scopeDetail = detail
	c.scopeMu.Unlock()
	return ready, detail
}

// PRStateChecker is optionally implemented by GitHubClient backends to distinguish merged vs closed PRs
// when reconciling stored PR reviews that are no longer open on GitHub.
type PRStateChecker interface {
	GetPRState(ctx context.Context, repo string, number int) (state string, merged bool, err error)
}

// PRStatusRefresher is optionally implemented by GitHubClient backends to fetch one PR's live metadata,
// state, and statusCheckRollup without listing every PR or running an LLM review.
type PRStatusRefresher interface {
	GetPRSummary(ctx context.Context, repo string, number int) (pr GitHubPR, state string, merged bool, err error)
}

// ThreadCommentFetcher is optionally implemented by GitHubClient backends to fetch recent PR/issue comments
// so Orca handoffs continue the live GitHub conversation thread.
type ThreadCommentFetcher interface {
	GetThreadComments(ctx context.Context, repo, kind string, number int, limit int) ([]string, error)
}

// IssueCloser is optionally implemented by GitHubClient backends to close GitHub issues
// when a human marks an automation delivery session delivered (including already-resolved / no-PR runs).
type IssueCloser interface {
	CloseIssue(ctx context.Context, repo string, number int, comment string) error
}

func (c *GHCLIClient) CloseIssue(ctx context.Context, repo string, number int, comment string) error {
	args := []string{"issue", "close", strconv.Itoa(number), "--repo", repo, "--reason", "completed"}
	if strings.TrimSpace(comment) != "" {
		args = append(args, "--comment", strings.TrimSpace(comment))
	}
	_, err := c.runGH(ctx, args...)
	return err
}

func (c *GHCLIClient) GetPRState(ctx context.Context, repo string, number int) (string, bool, error) {
	out, err := c.runGH(ctx, "pr", "view", strconv.Itoa(number), "--repo", repo, "--json", "state,mergedAt")
	if err != nil {
		return "", false, err
	}
	var parsed struct {
		State    string `json:"state"`
		MergedAt string `json:"mergedAt"`
	}
	if err := json.Unmarshal(out, &parsed); err != nil {
		return "", false, err
	}
	st := strings.ToUpper(strings.TrimSpace(parsed.State))
	merged := st == "MERGED" || strings.TrimSpace(parsed.MergedAt) != ""
	return st, merged, nil
}

func (c *GHCLIClient) GetPRSummary(ctx context.Context, repo string, number int) (GitHubPR, string, bool, error) {
	out, err := c.runGH(ctx, "pr", "view", strconv.Itoa(number), "--repo", repo,
		"--json", "state,mergedAt,number,title,body,url,headRefName,headRefOid,labels,files,additions,deletions,statusCheckRollup,isDraft")
	if err != nil {
		return GitHubPR{}, "", false, err
	}
	var raw rawGHPR
	if err := json.Unmarshal(out, &raw); err != nil {
		return GitHubPR{}, "", false, err
	}
	st := strings.ToUpper(strings.TrimSpace(raw.State))
	merged := st == "MERGED" || strings.TrimSpace(raw.MergedAt) != ""
	return raw.toGitHubPR(), st, merged, nil
}

func (c *GHCLIClient) GetThreadComments(ctx context.Context, repo, kind string, number int, limit int) ([]string, error) {
	if limit <= 0 {
		limit = 8
	}
	sub := "issue"
	fields := "comments"
	if kind == "pr" {
		sub = "pr"
		fields = "comments,reviews"
	}
	out, err := c.runGH(ctx, sub, "view", strconv.Itoa(number), "--repo", repo, "--json", fields)
	if err != nil {
		return nil, err
	}
	var parsed struct {
		Comments []struct {
			Author struct {
				Login string `json:"login"`
			} `json:"author"`
			Body      string `json:"body"`
			CreatedAt string `json:"createdAt"`
		} `json:"comments"`
		Reviews []struct {
			Author struct {
				Login string `json:"login"`
			} `json:"author"`
			State string `json:"state"`
			Body  string `json:"body"`
		} `json:"reviews"`
	}
	if err := json.Unmarshal(out, &parsed); err != nil {
		return nil, err
	}
	var lines []string
	for _, cm := range parsed.Comments {
		body := strings.TrimSpace(cm.Body)
		if body == "" {
			continue
		}
		if len(body) > 500 {
			body = body[:500] + "..."
		}
		author := cm.Author.Login
		if author == "" {
			author = "user"
		}
		lines = append(lines, fmt.Sprintf("@%s: %s", author, body))
	}
	for _, rv := range parsed.Reviews {
		body := strings.TrimSpace(rv.Body)
		if body == "" {
			continue
		}
		if len(body) > 500 {
			body = body[:500] + "..."
		}
		author := rv.Author.Login
		if author == "" {
			author = "reviewer"
		}
		lines = append(lines, fmt.Sprintf("@%s [%s]: %s", author, rv.State, body))
	}
	if len(lines) > limit {
		lines = lines[len(lines)-limit:]
	}
	return lines, nil
}

func (c *GHCLIClient) MirrorToProjectV2(ctx context.Context, owner string, projectNumber int, contentURL string) error {
	if strings.TrimSpace(owner) == "" || projectNumber <= 0 || strings.TrimSpace(contentURL) == "" {
		return nil
	}
	ok, _ := c.CheckProjectV2Scope(ctx)
	if !ok {
		return nil
	}
	_, err := c.runGH(ctx, "project", "item-add", strconv.Itoa(projectNumber), "--owner", owner, "--url", contentURL)
	return err
}

// Engine orchestrates the continuous GitHub ai-ready -> PR -> adversarial risk review -> merge/escalate loop,
// per-app Objective Function scanning/planning, SRE incident triage, and Worker job queuing.
type Engine struct {
	Store    *store.Store
	Tasks    *tasks.Engine
	GitHub   GitHubClient
	Reviewer AdversarialReviewer
	Notify   *notify.Dispatcher
	OwnerUID int
}

// LoopTickReport summarizes a single deterministic factory loop pass.
type LoopTickReport struct {
	TickAt            string   `json:"tick_at"`
	ObjectivesScanned int      `json:"objectives_scanned"`
	AIReadyQueued     []string `json:"ai_ready_queued"`
	PRsReviewed       []string `json:"prs_reviewed"`
	PRsAutoMerged     []string `json:"prs_auto_merged"`
	PRsEscalated      []string `json:"prs_escalated"`
	PRsReconciled     []string `json:"prs_reconciled"`
	IssuesReconciled  int      `json:"issues_reconciled"`
	Errors            []string `json:"errors"`
}

func NewEngine(st *store.Store, taskEng *tasks.Engine, notif *notify.Dispatcher, ownerUID int) *Engine {
	return &Engine{
		Store:    st,
		Tasks:    taskEng,
		GitHub:   &GHCLIClient{},
		Reviewer: &CLIAdversarialReviewer{Store: st},
		Notify:   notif,
		OwnerUID: ownerUID,
	}
}

func (e *Engine) gh() GitHubClient {
	if e.GitHub == nil {
		e.GitHub = &GHCLIClient{}
	}
	return e.GitHub
}

func (e *Engine) reviewer() AdversarialReviewer {
	if e.Reviewer == nil {
		e.Reviewer = &CLIAdversarialReviewer{Store: e.Store}
	}
	return e.Reviewer
}

// ScanAllObjectives refreshes `apps/*/objective.yaml` for all registered repositories (or one filter repo).
func (e *Engine) ScanAllObjectives(ctx context.Context, repoFilter string) ([]store.AppObjective, error) {
	if e.Store == nil {
		return nil, nil
	}
	repos, err := e.Store.ListRepos(ctx)
	if err != nil {
		return nil, err
	}
	for _, r := range repos {
		if repoFilter != "" && r.Name != repoFilter {
			continue
		}
		if r.LocalPath == "" {
			continue
		}
		objs, err := ScanRepoObjectives(r.Name, r.LocalPath)
		if err != nil {
			continue
		}
		for _, o := range objs {
			// Preserve live telemetry/operator-recorded metric readings that are fresher than static YAML defaults.
			if snaps, sErr := e.Store.ListUsageSnapshots(ctx, o.RepoName, o.AppName, 200); sErr == nil && len(snaps) > 0 {
				latestLive := map[string]store.UsageMetricSnapshot{}
				for _, sn := range snaps {
					if sn.Source != "" && sn.Source != "objective_scan" {
						latestLive[sn.MetricID] = sn
					}
				}
				if len(latestLive) > 0 {
					if sn, ok := latestLive[o.NorthStarMetric]; ok {
						o.NorthStarCurrent = sn.Value
					}
					for i := range o.KPIs {
						if sn, ok := latestLive[o.KPIs[i].ID]; ok {
							o.KPIs[i].Current = sn.Value
						}
					}
					o.GapScore = ComputeObjectiveGapScore(o)
				}
			}
			_, _ = e.Store.UpsertAppObjective(ctx, o)
			e.Store.RecordObjectiveBaselineSnapshots(ctx, o)
		}
	}
	return e.Store.ListAppObjectives(ctx, repoFilter)
}

// Tick executes one end-to-end pass of the continuous GitHub -> Workstream -> Adversarial Review -> Merge loop.
func (e *Engine) Tick(ctx context.Context, repoFilter string) LoopTickReport {
	rep := LoopTickReport{
		TickAt:        store.NowUTC(),
		AIReadyQueued: []string{},
		PRsReviewed:   []string{},
		PRsAutoMerged: []string{},
		PRsEscalated:  []string{},
		PRsReconciled: []string{},
		Errors:        []string{},
	}
	if e.Store == nil {
		return rep
	}

	cfg, err := e.Store.GetFactoryLoopConfig(ctx)
	if err != nil {
		rep.Errors = append(rep.Errors, "load config: "+err.Error())
		return rep
	}

	objs, _ := e.ScanAllObjectives(ctx, repoFilter)
	rep.ObjectivesScanned = len(objs)

	repos, err := e.Store.ListRepos(ctx)
	if err != nil {
		rep.Errors = append(rep.Errors, "list repos: "+err.Error())
		return rep
	}

	for _, repo := range repos {
		if repoFilter != "" && repo.Name != repoFilter {
			continue
		}
		if !strings.Contains(repo.Name, "/") {
			continue
		}
		if strings.HasPrefix(repo.Name, "org/") {
			continue // skip seeded demo placeholder repos
		}

		// 1. Poll GitHub issues & queue `ai-ready` items into tasks + WorkerJobs.
		issues, err := e.gh().ListOpenIssues(ctx, repo.Name)
		if err != nil {
			rep.Errors = append(rep.Errors, fmt.Sprintf("%s issues: %v", repo.Name, err))
		} else {
			e.syncRepoIssues(ctx, cfg, repo, issues, &rep)
		}

		// 2. Poll open GitHub PRs, reconcile merged/closed PRs so Decisions always matches GitHub,
		// then run static floor + cross-harness adversarial review, auto-merge low risk or escalate medium/high.
		prs, err := e.gh().ListOpenPRs(ctx, repo.Name)
		if err != nil {
			rep.Errors = append(rep.Errors, fmt.Sprintf("%s prs: %v", repo.Name, err))
		} else {
			e.reconcileClosedPRs(ctx, repo, prs, &rep)
			// Pass 1 (fast, no LLM): immediately sync CI status, per-check breakdown, and diff stats for
			// every existing open PR BEFORE running slow LLM reviews, so timeouts or per-tick review caps
			// never leave any PR showing stale `Checks: failing` or outdated file counts.
			needFreshByPR := make(map[int]bool, len(prs))
			for _, pr := range prs {
				if pr.Draft {
					continue
				}
				existing, existingErr := e.Store.GetPRReviewByNumber(ctx, repo.Name, pr.Number)
				needFresh := prNeedsFreshReview(existing, existingErr == nil, pr.HeadSHA)
				needFreshByPR[pr.Number] = needFresh
				if existingErr == nil && existing.State != "auto_merged" && existing.State != "approved_merged" && existing.State != "closed" {
					existing.PRURL = pr.URL
					existing.Title = pr.Title
					existing.Branch = pr.Branch
					existing.FilesChanged = pr.FilesChanged
					existing.LinesChanged = pr.LinesChanged
					existing.TouchedPaths = pr.TouchedPaths
					existing.CIStatus = pr.CIStatus
					existing.CIChecks = pr.CIChecks
					// Preserve existing.HeadSHA if a fresh LLM review is still pending for the new SHA,
					// so Pass 2 (or the next tick if capped) still triggers a fresh review on the new commit.
					if !needFresh {
						existing.HeadSHA = pr.HeadSHA
					}
					_, _ = e.Store.UpsertPRReview(ctx, existing)
				}
			}

			// Pass 2: run static floor + cross-harness adversarial review (capped at 2 fresh LLM reviews/repo/tick).
			const maxFreshReviewsPerRepo = 2
			repoFreshReviews := 0
			for _, pr := range prs {
				if pr.Draft {
					continue
				}
				if needFreshByPR[pr.Number] && repoFreshReviews >= maxFreshReviewsPerRepo {
					continue
				}
				beforeReviewed := len(rep.PRsReviewed)
				e.processOpenPR(ctx, cfg, repo, pr, &rep)
				if len(rep.PRsReviewed) > beforeReviewed {
					repoFreshReviews++
				}
			}
		}
	}

	return rep
}

func prNeedsFreshReview(existing store.PRReview, hasExisting bool, headSHA string) bool {
	return !hasExisting || existing.HeadSHA != headSHA || existing.AIVerdict == "" || existing.AIVerdict == "pending"
}

// reconcileClosedPRs updates stored open PR reviews that are no longer open on GitHub
// (merged or closed externally) so the Decisions inbox strictly mirrors GitHub state.
func (e *Engine) reconcileClosedPRs(ctx context.Context, repo store.RegisteredRepo, openPRs []GitHubPR, rep *LoopTickReport) {
	openSet := make(map[int]bool, len(openPRs))
	for _, pr := range openPRs {
		openSet[pr.Number] = true
	}
	stored, err := e.Store.ListPRReviews(ctx, repo.Name, "", 200)
	if err != nil {
		return
	}
	checker, hasChecker := e.gh().(PRStateChecker)
	for _, pr := range stored {
		if pr.State != "pending_review" && pr.State != "escalated_human" {
			continue
		}
		if openSet[pr.PRNumber] {
			continue
		}
		nextState := "closed"
		approvalDecision := "denied"
		if hasChecker {
			if ghState, merged, err := checker.GetPRState(ctx, repo.Name, pr.PRNumber); err == nil {
				if ghState == "OPEN" {
					// Still open on GitHub (e.g. beyond ListOpenPRs page limit); leave untouched.
					continue
				}
				if merged {
					nextState = "approved_merged"
					approvalDecision = "approved"
					if pr.MergedAt == "" {
						pr.MergedAt = store.NowUTC()
					}
				}
			}
		}
		pr.State = nextState
		if _, err := e.Store.UpsertPRReview(ctx, pr); err == nil {
			if pr.ApprovalID != "" {
				_, _ = e.Store.ResolveApproval(ctx, pr.ApprovalID, e.OwnerUID, approvalDecision, "Reconciled from GitHub PR state ("+nextState+")")
			}
			e.RecordPRDeliveredSession(ctx, pr, "github", "Reconciled from GitHub ("+nextState+")")
			rep.PRsReconciled = append(rep.PRsReconciled, fmt.Sprintf("%s#%d->%s", repo.Name, pr.PRNumber, nextState))
		}
	}
}

func (e *Engine) syncRepoIssues(ctx context.Context, cfg store.FactoryLoopConfig, repo store.RegisteredRepo, issues []GitHubIssue, rep *LoopTickReport) {
	openSet := make(map[int]bool, len(issues))
	for _, iss := range issues {
		openSet[iss.Number] = true
	}
	// Mark previously open GitHub issues that were closed on GitHub as closed locally.
	if storedIssues, err := e.Store.ListProjectIssues(ctx, repo.Name); err == nil {
		for i := range storedIssues {
			stIss := storedIssues[i]
			if stIss.Source == "github" && stIss.GitHubNumber > 0 && stIss.State == "open" && !openSet[stIss.GitHubNumber] {
				stIss.State = "closed"
				if e.Store.UpsertProjectIssue(ctx, &stIss) == nil {
					rep.IssuesReconciled++
				}
			}
		}
	}

	existingJobs, _ := e.Store.ListWorkerJobs(ctx, "", 200)
	activeJobByIssue := map[string]bool{}
	for _, j := range existingJobs {
		if j.GitHubIssueNumber > 0 && j.Status != "failed" && j.Status != "cancelled" {
			activeJobByIssue[fmt.Sprintf("%s#%d", j.RepoName, j.GitHubIssueNumber)] = true
		}
	}

	for _, iss := range issues {
		key := fmt.Sprintf("%s#%d", repo.Name, iss.Number)
		appName := extractPrefixedLabel(iss.Labels, "app:")
		ws := extractPrefixedLabel(iss.Labels, "workstream:")
		if ws == "" {
			ws = "product"
		}
		priority := 1
		if hasLabel(iss.Labels, LabelIncident) || hasLabel(iss.Labels, "priority:p0") {
			priority = 0
		}

		_ = e.Store.UpsertProjectIssue(ctx, &store.ProjectIssue{
			RepoID:       repo.ID,
			RepoName:     repo.Name,
			Source:       "github",
			GitHubNumber: iss.Number,
			Title:        iss.Title,
			BodyMarkdown: iss.Body,
			HTMLURL:      iss.URL,
			State:        iss.State,
			Priority:     priority,
			Labels:       iss.Labels,
		})

		// Only enqueue issues explicitly labeled `ai-ready` and NOT gated by `needs-human` or already `ai-in-progress`.
		if !hasLabel(iss.Labels, LabelAIReady) || hasLabel(iss.Labels, LabelNeedsHuman) || hasLabel(iss.Labels, LabelAIInProgress) {
			continue
		}
		if activeJobByIssue[key] {
			continue
		}

		taskID := fmt.Sprintf("GH-%d", iss.Number)
		scopePath := fmt.Sprintf("%s:**", repo.Name)
		if appName != "" {
			scopePath = fmt.Sprintf("%s:apps/%s/**", repo.Name, appName)
		}
		prompt := iss.Body
		if appName != "" {
			if obj, err := e.Store.GetAppObjective(ctx, repo.Name, appName); err == nil {
				prompt = FormatObjectiveContext(obj) + "\n---\n" + iss.Body
			}
		}

		if e.Tasks != nil {
			if _, err := e.Tasks.GetTask(ctx, taskID); err != nil {
				_, _ = e.Tasks.CreateTask(ctx, tasks.Caller{UID: e.OwnerUID, Login: "github-loop"}, tasks.CreateTaskReq{
					ID:                taskID,
					Repo:              repo.Name,
					Title:             iss.Title,
					SpecMarkdown:      prompt,
					Priority:          priority,
					Labels:            append([]string{LabelAIReady, "workstream:" + ws}, iss.Labels...),
					ScopePaths:        []string{scopePath},
					GitHubIssueNumber: iss.Number,
					GitHubIssueURL:    iss.URL,
				})
			}
		}

		job, err := e.Store.EnqueueWorkerJob(ctx, store.WorkerJob{
			RepoName:          repo.Name,
			TaskID:            taskID,
			GitHubIssueNumber: iss.Number,
			AppName:           appName,
			Workstream:        ws,
			Title:             iss.Title,
			Prompt:            prompt,
			ScopePaths:        []string{scopePath},
			Status:            "queued",
		})
		if err == nil {
			activeJobByIssue[key] = true
			rep.AIReadyQueued = append(rep.AIReadyQueued, fmt.Sprintf("%s#%d (%s)", repo.Name, iss.Number, job.ID))
			_, _ = e.Store.RecordWatchdogEvent(ctx, store.WatchdogEvent{
				Kind:     "factory_ai_ready",
				Severity: "info",
				Repo:     repo.Name,
				Summary:  fmt.Sprintf("Queued ai-ready issue #%d (%s) as worker job %s", iss.Number, iss.Title, job.ID),
			})
			_ = e.gh().MirrorToProjectV2(ctx, cfg.GitHubProjectOwner, cfg.GitHubProjectNumber, iss.URL)
		}
	}
}

func (e *Engine) processOpenPR(ctx context.Context, cfg store.FactoryLoopConfig, repo store.RegisteredRepo, pr GitHubPR, rep *LoopTickReport) {
	existing, hasExisting := e.Store.GetPRReviewByNumber(ctx, repo.Name, pr.Number)
	if hasExisting == nil && (existing.State == "auto_merged" || existing.State == "approved_merged" || existing.State == "closed") {
		return
	}

	appName := extractPrefixedLabel(pr.Labels, "app:")
	ws := extractPrefixedLabel(pr.Labels, "workstream:")
	if ws == "" {
		ws = "product"
	}

	extraSensitive := append([]string{}, cfg.ExtraSensitivePaths...)
	appDailyCap := 0
	objectiveContext := ""
	if appName != "" {
		if obj, err := e.Store.GetAppObjective(ctx, repo.Name, appName); err == nil {
			extraSensitive = append(extraSensitive, obj.RiskOverrides.ExtraSensitivePaths...)
			appDailyCap = obj.RiskOverrides.AutoMergeDailyCap
			objectiveContext = FormatObjectiveContext(obj)
		}
	}
	if pm, ok := LoadPortfolioManifest(repo.LocalPath); ok && len(pm.SensitiveGlobs) > 0 {
		extraSensitive = append(extraSensitive, pm.SensitiveGlobs...)
	}

	staticRes := EvaluateStaticRiskFloor(pr.TouchedPaths, pr.FilesChanged, pr.LinesChanged, extraSensitive)
	if appName == "" && len(staticRes.TouchedApps) == 1 {
		appName = staticRes.TouchedApps[0]
		if obj, err := e.Store.GetAppObjective(ctx, repo.Name, appName); err == nil {
			extraSensitive = append(extraSensitive, obj.RiskOverrides.ExtraSensitivePaths...)
			appDailyCap = obj.RiskOverrides.AutoMergeDailyCap
			objectiveContext = FormatObjectiveContext(obj)
			staticRes = EvaluateStaticRiskFloor(pr.TouchedPaths, pr.FilesChanged, pr.LinesChanged, extraSensitive)
		}
	}

	builderRunner := inferBuilderRunner(pr)
	record := store.PRReview{
		RepoName:        repo.Name,
		PRNumber:        pr.Number,
		PRURL:           pr.URL,
		Title:           pr.Title,
		Branch:          pr.Branch,
		HeadSHA:         pr.HeadSHA,
		AppName:         appName,
		Workstream:      ws,
		BuilderRunner:   builderRunner,
		FilesChanged:    pr.FilesChanged,
		LinesChanged:    pr.LinesChanged,
		TouchedPaths:    pr.TouchedPaths,
		StaticRiskFloor: staticRes.Floor,
		StaticReasons:   staticRes.Reasons,
		CIStatus:        pr.CIStatus,
		CIChecks:        pr.CIChecks,
		State:           "pending_review",
	}
	if hasExisting == nil {
		record.ID = existing.ID
		record.IssueNumber = existing.IssueNumber
		record.TaskID = existing.TaskID
		record.ReviewerRunner = existing.ReviewerRunner
		record.AIRiskLevel = existing.AIRiskLevel
		record.AIVerdict = existing.AIVerdict
		record.ObjectiveScore = existing.ObjectiveScore
		record.Findings = existing.Findings
		record.ReviewSummary = existing.ReviewSummary
		record.CIRetryCount = existing.CIRetryCount
		record.ApprovalID = existing.ApprovalID
		record.State = existing.State
	}

	// Run fresh cross-harness adversarial review when new PR or HeadSHA updated or still pending.
	needReview := prNeedsFreshReview(existing, hasExisting == nil, pr.HeadSHA)
	if needReview {
		diffText, _ := e.gh().GetPRDiff(ctx, repo.Name, pr.Number)
		res, err := e.reviewer().ReviewPR(ctx, AdversarialReviewRequest{
			RepoName:         repo.Name,
			PRNumber:         pr.Number,
			Title:            pr.Title,
			Branch:           pr.Branch,
			HeadSHA:          pr.HeadSHA,
			BuilderRunner:    builderRunner,
			TouchedPaths:     pr.TouchedPaths,
			DiffExcerpt:      diffText,
			StaticFloor:      staticRes,
			ObjectiveContext: objectiveContext,
		})
		if err != nil {
			record.ReviewerRunner = PickAdversarialRunner(builderRunner)
			record.AIRiskLevel = RiskMedium
			record.AIVerdict = "needs_human"
			record.ReviewSummary = fmt.Sprintf("Adversarial review error (%v) — escalated to human.", err)
		} else {
			record.ReviewerRunner = res.ReviewerRunner
			record.AIRiskLevel = res.RiskLevel
			record.AIVerdict = res.Verdict
			record.ObjectiveScore = res.ObjectiveScore
			record.Findings = res.Findings
			record.ReviewSummary = res.Summary
		}
		rep.PRsReviewed = append(rep.PRsReviewed, fmt.Sprintf("%s#%d", repo.Name, pr.Number))
	}

	if pr.CIStatus == "failing" && hasExisting == nil && existing.HeadSHA != pr.HeadSHA {
		record.CIRetryCount++
	}

	autoMergedToday, _ := e.Store.CountAutoMergedToday(ctx, repo.Name)
	disp := DecidePRDisposition(record, cfg, autoMergedToday, appDailyCap)
	record.EffectiveRisk = disp.EffectiveRisk

	// Post structured comment on GitHub when a new review ran.
	if needReview {
		comment := FormatPRReviewComment(record, disp)
		_ = e.gh().CommentPR(ctx, repo.Name, pr.Number, comment)
		riskAdd := []string{LabelAIReview, "risk:" + disp.EffectiveRisk}
		riskRemove := otherRiskLabels(disp.EffectiveRisk)
		_ = e.gh().EditPRLabels(ctx, repo.Name, pr.Number, riskAdd, riskRemove)
	}

	switch disp.Action {
	case "auto_merge":
		if err := e.gh().SquashMergePR(ctx, repo.Name, pr.Number, fmt.Sprintf("%s (#%d)", pr.Title, pr.Number)); err != nil {
			record.State = "escalated_human"
			record.ReviewSummary += fmt.Sprintf(" (Auto-merge failed: %v)", err)
			rep.Errors = append(rep.Errors, fmt.Sprintf("auto-merge %s#%d: %v", repo.Name, pr.Number, err))
		} else {
			record.State = "auto_merged"
			record.MergedAt = store.NowUTC()
			rep.PRsAutoMerged = append(rep.PRsAutoMerged, fmt.Sprintf("%s#%d", repo.Name, pr.Number))
			_, _ = e.Store.RecordWatchdogEvent(ctx, store.WatchdogEvent{
				Kind:     "factory_auto_merge",
				Severity: "info",
				Repo:     repo.Name,
				Summary:  fmt.Sprintf("Auto-merged low-risk PR #%d (%s) after adversarial %s approval & green CI", pr.Number, pr.Title, record.ReviewerRunner),
			})
			e.sendRedactedAlert(ctx, "Auto-merged low-risk PR", fmt.Sprintf("%s PR #%d auto-merged (%s)", repo.Name, pr.Number, pr.Title))
		}

	case "escalate_human":
		wasEscalated := record.State == "escalated_human" && record.ApprovalID != ""
		record.State = "escalated_human"
		if !wasEscalated {
			_ = e.gh().EditPRLabels(ctx, repo.Name, pr.Number, []string{LabelNeedsHuman, "risk:" + disp.EffectiveRisk}, nil)
			anchorRunID := e.ensurePRApprovalRun(ctx, repo.Name, pr, record.BuilderRunner)
			app := &store.Approval{
				RunID:          anchorRunID,
				OwnerUID:       e.OwnerUID,
				Kind:           "pr_merge",
				Summary:        fmt.Sprintf("[%s RISK] PR #%d %s — %s", strings.ToUpper(disp.EffectiveRisk), pr.Number, pr.Title, disp.Reason),
				CommandPreview: fmt.Sprintf("gh pr merge %d --repo %s --squash", pr.Number, repo.Name),
				DiffStat:       fmt.Sprintf("%d files · %d lines · static=%s · ai=%s", pr.FilesChanged, pr.LinesChanged, record.StaticRiskFloor, record.AIRiskLevel),
			}
			if err := e.Store.CreateApproval(ctx, app); err == nil {
				record.ApprovalID = app.ID
			}
			rep.PRsEscalated = append(rep.PRsEscalated, fmt.Sprintf("%s#%d (%s)", repo.Name, pr.Number, disp.EffectiveRisk))
			_, _ = e.Store.RecordWatchdogEvent(ctx, store.WatchdogEvent{
				Kind:     "factory_pr_escalated",
				Severity: "warn",
				Repo:     repo.Name,
				Summary:  fmt.Sprintf("Escalated %s-risk PR #%d (%s) to human review: %s", disp.EffectiveRisk, pr.Number, pr.Title, disp.Reason),
			})
			e.sendRedactedAlert(ctx, "Human PR Review Required", fmt.Sprintf("%s PR #%d (%s risk) needs approval", repo.Name, pr.Number, disp.EffectiveRisk))
		}
	default:
		record.State = "pending_review"
	}

	savedPR, _ := e.Store.UpsertPRReview(ctx, record)
	if needReview || savedPR.State == "auto_merged" {
		e.RecordPRReviewSession(ctx, savedPR, disp, objectiveContext)
	}
}

// ReviewSinglePR runs an immediate static floor + cross-harness adversarial review for one PR.
func (e *Engine) ReviewSinglePR(ctx context.Context, repoName string, prNumber int) (store.PRReview, PRDisposition, error) {
	cfg, err := e.Store.GetFactoryLoopConfig(ctx)
	if err != nil {
		return store.PRReview{}, PRDisposition{}, err
	}
	repo, err := e.Store.GetRepoByName(ctx, repoName)
	if err != nil {
		repo = store.RegisteredRepo{Name: repoName}
	}
	prs, err := e.gh().ListOpenPRs(ctx, repoName)
	if err != nil {
		return store.PRReview{}, PRDisposition{}, err
	}
	var target *GitHubPR
	for i := range prs {
		if prs[i].Number == prNumber {
			target = &prs[i]
			break
		}
	}
	if target == nil {
		return store.PRReview{}, PRDisposition{}, fmt.Errorf("open PR #%d not found in %s", prNumber, repoName)
	}
	// Reset existing verdict so a fresh review always runs on explicit trigger.
	if ex, err := e.Store.GetPRReviewByNumber(ctx, repoName, prNumber); err == nil {
		ex.AIVerdict = "pending"
		ex.AIRiskLevel = "pending"
		_, _ = e.Store.UpsertPRReview(ctx, ex)
	}
	rep := LoopTickReport{TickAt: store.NowUTC()}
	e.processOpenPR(ctx, cfg, repo, *target, &rep)
	updated, err := e.Store.GetPRReviewByNumber(ctx, repoName, prNumber)
	if err != nil {
		return store.PRReview{}, PRDisposition{}, err
	}
	autoToday, _ := e.Store.CountAutoMergedToday(ctx, repoName)
	disp := DecidePRDisposition(updated, cfg, autoToday, 0)
	return updated, disp, nil
}

// RefreshPRChecks fetches live GitHub CI check status, commit SHA, diff counts, and open/merged state
// for a single PR review in <1s without invoking an LLM adversarial review.
func (e *Engine) RefreshPRChecks(ctx context.Context, prReviewID string) (store.PRReview, error) {
	existing, err := e.Store.GetPRReview(ctx, prReviewID)
	if err != nil {
		return store.PRReview{}, err
	}
	var ghPR GitHubPR
	var ghState string
	var merged bool
	if refresher, ok := e.gh().(PRStatusRefresher); ok {
		ghPR, ghState, merged, err = refresher.GetPRSummary(ctx, existing.RepoName, existing.PRNumber)
		if err != nil {
			return existing, err
		}
	} else {
		prs, listErr := e.gh().ListOpenPRs(ctx, existing.RepoName)
		if listErr != nil {
			return existing, listErr
		}
		found := false
		for _, p := range prs {
			if p.Number == existing.PRNumber {
				ghPR = p
				ghState = "OPEN"
				found = true
				break
			}
		}
		if !found {
			ghState = "CLOSED"
			if checker, ok := e.gh().(PRStateChecker); ok {
				if st, m, cErr := checker.GetPRState(ctx, existing.RepoName, existing.PRNumber); cErr == nil {
					ghState = st
					merged = m
				}
			}
		}
	}

	if ghState != "" && ghState != "OPEN" {
		nextState := "closed"
		approvalDecision := "denied"
		if merged {
			nextState = "approved_merged"
			approvalDecision = "approved"
			if existing.MergedAt == "" {
				existing.MergedAt = store.NowUTC()
			}
		}
		existing.State = nextState
		if ghPR.CIStatus != "" {
			existing.CIStatus = ghPR.CIStatus
		}
		if len(ghPR.CIChecks) > 0 {
			existing.CIChecks = ghPR.CIChecks
		}
		updated, uErr := e.Store.UpsertPRReview(ctx, existing)
		if uErr == nil {
			if existing.ApprovalID != "" {
				_, _ = e.Store.ResolveApproval(ctx, existing.ApprovalID, e.OwnerUID, approvalDecision, "Reconciled from GitHub PR refresh ("+nextState+")")
			}
			e.RecordPRDeliveredSession(ctx, updated, "github", "Reconciled from GitHub ("+nextState+")")
		}
		return updated, uErr
	}

	if ghPR.URL != "" {
		existing.PRURL = ghPR.URL
	}
	if ghPR.Title != "" {
		existing.Title = ghPR.Title
	}
	if ghPR.Branch != "" {
		existing.Branch = ghPR.Branch
	}
	if ghPR.HeadSHA != "" {
		existing.HeadSHA = ghPR.HeadSHA
	}
	if ghPR.FilesChanged > 0 || len(ghPR.TouchedPaths) > 0 {
		existing.FilesChanged = ghPR.FilesChanged
		existing.TouchedPaths = ghPR.TouchedPaths
	}
	if ghPR.LinesChanged > 0 {
		existing.LinesChanged = ghPR.LinesChanged
	}
	if ghPR.CIStatus != "" {
		existing.CIStatus = ghPR.CIStatus
	}
	existing.CIChecks = ghPR.CIChecks
	return e.Store.UpsertPRReview(ctx, existing)
}

// ApproveIssueAIReady flips a `needs-human` GitHub issue to `ai-ready` and queues it for the next agent loop.
func (e *Engine) ApproveIssueAIReady(ctx context.Context, repoName string, issueNumber int) (store.WorkerJob, error) {
	if err := e.gh().EditIssueLabels(ctx, repoName, issueNumber, []string{LabelAIReady}, []string{LabelNeedsHuman}); err != nil {
		return store.WorkerJob{}, err
	}
	// Find issue details in local cache or GitHub.
	title := fmt.Sprintf("GitHub Issue #%d", issueNumber)
	body := ""
	issueURL := ""
	labels := []string{LabelAIReady}
	if issues, err := e.gh().ListOpenIssues(ctx, repoName); err == nil {
		for _, iss := range issues {
			if iss.Number == issueNumber {
				title = iss.Title
				body = iss.Body
				issueURL = iss.URL
				labels = iss.Labels
				break
			}
		}
	}
	repoID := ""
	if reg, err := e.Store.GetRepoByName(ctx, repoName); err == nil {
		repoID = reg.ID
	}
	_ = e.Store.UpsertProjectIssue(ctx, &store.ProjectIssue{
		RepoID:       repoID,
		RepoName:     repoName,
		Source:       "github",
		GitHubNumber: issueNumber,
		Title:        title,
		BodyMarkdown: body,
		HTMLURL:      issueURL,
		State:        "open",
		Priority:     1,
		Labels:       labels,
	})
	appName := extractPrefixedLabel(labels, "app:")
	ws := extractPrefixedLabel(labels, "workstream:")
	if ws == "" {
		ws = "product"
	}
	scopePath := fmt.Sprintf("%s:**", repoName)
	prompt := body
	if appName != "" {
		if obj, oErr := e.Store.GetAppObjective(ctx, repoName, appName); oErr == nil {
			if strings.HasPrefix(obj.ManifestPath, "apps/") {
				scopePath = fmt.Sprintf("%s:apps/%s/**", repoName, appName)
			}
			prompt = FormatObjectiveContext(obj) + "\n---\n" + body
		} else {
			scopePath = fmt.Sprintf("%s:apps/%s/**", repoName, appName)
		}
	}
	taskID := fmt.Sprintf("GH-%d", issueNumber)
	if e.Tasks != nil {
		if _, err := e.Tasks.GetTask(ctx, taskID); err != nil {
			_, _ = e.Tasks.CreateTask(ctx, tasks.Caller{UID: e.OwnerUID, Login: "human-approved"}, tasks.CreateTaskReq{
				ID:                taskID,
				Repo:              repoName,
				Title:             title,
				SpecMarkdown:      prompt,
				Priority:          1,
				Labels:            labels,
				ScopePaths:        []string{scopePath},
				GitHubIssueNumber: issueNumber,
				GitHubIssueURL:    issueURL,
			})
		}
	}
	// Idempotent pickup: reuse any already queued/leased/running worker job for this issue.
	if existingJobs, jErr := e.Store.ListWorkerJobs(ctx, "", 120); jErr == nil {
		for _, ej := range existingJobs {
			if ej.RepoName == repoName && ej.GitHubIssueNumber == issueNumber &&
				(ej.Status == "queued" || ej.Status == "leased" || ej.Status == "running") {
				return ej, nil
			}
		}
	}
	job, err := e.Store.EnqueueWorkerJob(ctx, store.WorkerJob{
		RepoName:          repoName,
		TaskID:            taskID,
		GitHubIssueNumber: issueNumber,
		AppName:           appName,
		Workstream:        ws,
		Title:             title,
		Prompt:            prompt,
		ScopePaths:        []string{scopePath},
		Status:            "queued",
	})
	if err == nil {
		_, _ = e.Store.RecordWatchdogEvent(ctx, store.WatchdogEvent{
			Kind:     "factory_issue_approved",
			Severity: "info",
			Repo:     repoName,
			Summary:  fmt.Sprintf("Human approved %s#%d -> ai-ready (queued worker job %s)", repoName, issueNumber, job.ID),
		})
	}
	return job, err
}

// CloseIssueWithDelivery closes a linked GitHub issue as completed, removes active workflow labels,
// updates the local ProjectIssue cache and linked task/audit state, and logs a watchdog event.
func (e *Engine) CloseIssueWithDelivery(ctx context.Context, repoName string, issueNumber int, actor, comment string) error {
	repoName = strings.TrimSpace(repoName)
	if repoName == "" || issueNumber <= 0 {
		return nil
	}
	if strings.Contains(repoName, "/") && !strings.HasPrefix(repoName, "org/") {
		if closer, ok := e.gh().(IssueCloser); ok {
			if err := closer.CloseIssue(ctx, repoName, issueNumber, comment); err != nil {
				return err
			}
		}
		_ = e.gh().EditIssueLabels(ctx, repoName, issueNumber, nil, []string{LabelAIInProgress, LabelAIReady, LabelNeedsHuman})
	}
	if e.Store != nil {
		if issues, err := e.Store.ListProjectIssues(ctx, repoName); err == nil {
			for i := range issues {
				if issues[i].GitHubNumber == issueNumber {
					issues[i].State = "closed"
					filtered := make([]string, 0, len(issues[i].Labels))
					for _, l := range issues[i].Labels {
						low := strings.ToLower(strings.TrimSpace(l))
						if low == LabelAIInProgress || low == LabelAIReady || low == LabelNeedsHuman {
							continue
						}
						filtered = append(filtered, l)
					}
					issues[i].Labels = filtered
					_ = e.Store.UpsertProjectIssue(ctx, &issues[i])
					break
				}
			}
		}
		if audits, err := e.Store.ListWorkstreamAudits(ctx, repoName); err == nil {
			for i := range audits {
				changed := false
				for j := range audits[i].Findings {
					if audits[i].Findings[j].GitHubIssueNumber == issueNumber {
						audits[i].Findings[j].WorkflowState = "delivered"
						changed = true
					}
				}
				if changed {
					_, _ = e.Store.UpsertWorkstreamAudit(ctx, audits[i])
				}
			}
		}
		_, _ = e.Store.RecordWatchdogEvent(ctx, store.WatchdogEvent{
			Kind:     "factory_issue_closed",
			Severity: "info",
			Repo:     repoName,
			Summary:  fmt.Sprintf("Closed %s#%d as completed via delivery review by %s", repoName, issueNumber, nonEmpty(actor, "operator")),
		})
	}
	if e.Tasks != nil {
		taskID := fmt.Sprintf("GH-%d", issueNumber)
		if tk, err := e.Tasks.GetTask(ctx, taskID); err == nil && tk.Status != tasks.StatusDone {
			_, _ = e.Tasks.Transition(ctx, tasks.Caller{
				UID:     e.OwnerUID,
				Login:   nonEmpty(actor, "operator"),
				IsHuman: true,
				IsAdmin: true,
			}, taskID, tasks.TransitionReq{
				Status:       tasks.StatusDone,
				LabelsRemove: []string{LabelAIInProgress, LabelAIReady, LabelNeedsHuman},
				Summary:      nonEmpty(comment, "Closed via delivery review"),
			})
		}
	}
	return nil
}

// ApproveAndMergePR executes human 1-tap approval & squash-merge for an escalated medium/high-risk PR.
func (e *Engine) ApproveAndMergePR(ctx context.Context, prReviewID, actorLogin string) (store.PRReview, error) {
	pr, err := e.Store.GetPRReview(ctx, prReviewID)
	if err != nil {
		return store.PRReview{}, err
	}
	if err := e.gh().SquashMergePR(ctx, pr.RepoName, pr.PRNumber, fmt.Sprintf("%s (#%d)", pr.Title, pr.PRNumber)); err != nil {
		return pr, err
	}
	_ = e.gh().EditPRLabels(ctx, pr.RepoName, pr.PRNumber, nil, []string{LabelNeedsHuman})
	pr.State = "approved_merged"
	pr.MergedAt = store.NowUTC()
	pr.ReviewSummary = strings.TrimSpace(pr.ReviewSummary + fmt.Sprintf(" [Human approved & merged by %s]", actorLogin))
	if pr.ApprovalID != "" {
		_, _ = e.Store.ResolveApproval(ctx, pr.ApprovalID, e.OwnerUID, "approved", "Approved & merged via darkfactory by "+actorLogin)
	}
	updated, err := e.Store.UpsertPRReview(ctx, pr)
	if err == nil {
		e.RecordPRDeliveredSession(ctx, updated, actorLogin, "Approved & squash-merged via darkfactory")
		_, _ = e.Store.RecordWatchdogEvent(ctx, store.WatchdogEvent{
			Kind:     "factory_human_merge",
			Severity: "info",
			Repo:     pr.RepoName,
			Summary:  fmt.Sprintf("%s approved & merged %s-risk PR #%d (%s)", actorLogin, pr.EffectiveRisk, pr.PRNumber, pr.Title),
		})
	}
	return updated, err
}

// RunPlanner scans per-app objective functions and pitches structured `needs-human` tickets for KPI gaps.
func (e *Engine) RunPlanner(ctx context.Context, repoFilter string, createOnGitHub bool) ([]PlannedTicketProposal, error) {
	return e.RunPlannerForApp(ctx, repoFilter, "", createOnGitHub)
}

// RunPlannerForApp scans per-app objective functions (optionally scoped to one app) and emits
// well-defined architectural task breakdowns aligned to `.darkfactory/portfolio.yaml`'s mission.
func (e *Engine) RunPlannerForApp(ctx context.Context, repoFilter, appFilter string, createOnGitHub bool) ([]PlannedTicketProposal, error) {
	objs, err := e.ScanAllObjectives(ctx, repoFilter)
	if err != nil {
		return nil, err
	}
	cfg, _ := e.Store.GetFactoryLoopConfig(ctx)
	portfolioGoals := map[string]string{}
	repoPaths := map[string]string{}
	if repos, rErr := e.Store.ListRepos(ctx); rErr == nil {
		for _, r := range repos {
			repoPaths[r.Name] = r.LocalPath
			if pm, ok := LoadPortfolioManifest(r.LocalPath); ok && pm.PortfolioGoal != "" {
				portfolioGoals[r.Name] = pm.PortfolioGoal
			}
		}
	}
	var all []PlannedTicketProposal

	for _, obj := range objs {
		if appFilter != "" && !strings.EqualFold(obj.AppName, appFilter) {
			continue
		}
		existingIssues, _ := e.Store.ListProjectIssues(ctx, obj.RepoName)
		titles := make([]string, 0, len(existingIssues))
		for _, iss := range existingIssues {
			titles = append(titles, iss.Title)
		}
		snaps, _ := e.Store.ListUsageSnapshots(ctx, obj.RepoName, obj.AppName, 200)
		prs, _ := e.Store.ListPRReviews(ctx, obj.RepoName, "", 80)
		ev := AnalyzeProductUsageEvolution(obj, repoPaths[obj.RepoName], snaps, prs)
		proposals := GenerateObjectiveProposalsWithEvolution(obj, ev, titles, portfolioGoals[obj.RepoName])
		for i := range proposals {
			p := &proposals[i]
			if createOnGitHub && strings.Contains(obj.RepoName, "/") && !strings.HasPrefix(obj.RepoName, "org/") {
				num, url, err := e.gh().CreateIssue(ctx, obj.RepoName, p.Title, p.BodyMarkdown, p.Labels)
				if err == nil {
					p.GitHubNumber = num
					p.GitHubURL = url
					p.Created = true
					repoID := ""
					if reg, err := e.Store.GetRepoByName(ctx, obj.RepoName); err == nil {
						repoID = reg.ID
					}
					_ = e.Store.UpsertProjectIssue(ctx, &store.ProjectIssue{
						RepoID:       repoID,
						RepoName:     obj.RepoName,
						Source:       "github",
						GitHubNumber: num,
						Title:        p.Title,
						BodyMarkdown: p.BodyMarkdown,
						HTMLURL:      url,
						State:        "open",
						Priority:     1,
						Labels:       p.Labels,
					})
					_ = e.gh().MirrorToProjectV2(ctx, cfg.GitHubProjectOwner, cfg.GitHubProjectNumber, url)
					_, _ = e.Store.RecordWatchdogEvent(ctx, store.WatchdogEvent{
						Kind:     "factory_planner_proposal",
						Severity: "info",
						Repo:     obj.RepoName,
						Summary:  fmt.Sprintf("Objective Planner proposed needs-human ticket #%d: %s", num, p.Title),
					})
				}
			}
			all = append(all, *p)
		}
		if createOnGitHub && len(proposals) > 0 {
			e.RecordPlannerSession(ctx, obj.RepoName, obj.AppName, FormatObjectiveContext(obj), proposals)
		}
	}
	return all, nil
}

// DispatchProposal creates a GitHub issue for one architectural goal-breakdown proposal and,
// when `aiReady` is true, immediately queues a scoped WorkerJob + reviewable Automation Context Session.
func (e *Engine) DispatchProposal(ctx context.Context, p PlannedTicketProposal, aiReady bool, actor string) (PlannedTicketProposal, *store.WorkerJob, *store.AutomationSession, error) {
	if e.Store == nil {
		return p, nil, nil, fmt.Errorf("store unavailable")
	}
	p.RepoName = strings.TrimSpace(p.RepoName)
	p.AppName = strings.TrimSpace(p.AppName)
	p.Title = strings.TrimSpace(p.Title)
	if p.RepoName == "" || p.Title == "" {
		return p, nil, nil, fmt.Errorf("repo_name and title are required")
	}

	var matchedObj *store.AppObjective
	if p.AppName != "" {
		if obj, oErr := e.Store.GetAppObjective(ctx, p.RepoName, p.AppName); oErr == nil {
			matchedObj = &obj
		}
	}
	isMonorepoApp := p.AppName != "" && (matchedObj == nil || strings.HasPrefix(matchedObj.ManifestPath, "apps/"))

	labels := make([]string, 0, len(p.Labels)+3)
	for _, l := range p.Labels {
		low := strings.ToLower(strings.TrimSpace(l))
		if low == LabelNeedsHuman || low == LabelAIReady {
			continue
		}
		labels = append(labels, l)
	}
	if aiReady {
		labels = append(labels, LabelAIReady)
	} else {
		labels = append(labels, LabelNeedsHuman)
	}
	if isMonorepoApp && !hasLabel(labels, "app:"+p.AppName) {
		labels = append(labels, "app:"+p.AppName)
	}
	if p.Workstream != "" && !hasLabel(labels, "workstream:"+p.Workstream) {
		labels = append(labels, "workstream:"+p.Workstream)
	}

	// Avoid duplicating an existing open GitHub issue with the exact same title.
	if p.GitHubNumber == 0 {
		if existingIssues, iErr := e.Store.ListProjectIssues(ctx, p.RepoName); iErr == nil {
			for _, iss := range existingIssues {
				if iss.State == "open" && iss.GitHubNumber > 0 && strings.EqualFold(strings.TrimSpace(iss.Title), p.Title) {
					p.GitHubNumber = iss.GitHubNumber
					p.GitHubURL = iss.HTMLURL
					p.Created = true
					break
				}
			}
		}
	}

	if strings.Contains(p.RepoName, "/") && !strings.HasPrefix(p.RepoName, "org/") {
		if p.GitHubNumber == 0 {
			num, url, err := e.gh().CreateIssue(ctx, p.RepoName, p.Title, p.BodyMarkdown, labels)
			if err != nil {
				return p, nil, nil, err
			}
			p.GitHubNumber = num
			p.GitHubURL = url
			p.Created = true
		} else if aiReady {
			if err := e.gh().EditIssueLabels(ctx, p.RepoName, p.GitHubNumber, []string{LabelAIReady}, []string{LabelNeedsHuman}); err != nil {
				return p, nil, nil, err
			}
		}
		p.Labels = labels
		repoID := ""
		if reg, rErr := e.Store.GetRepoByName(ctx, p.RepoName); rErr == nil {
			repoID = reg.ID
		}
		if p.GitHubNumber > 0 {
			_ = e.Store.UpsertProjectIssue(ctx, &store.ProjectIssue{
				RepoID:       repoID,
				RepoName:     p.RepoName,
				Source:       "github",
				GitHubNumber: p.GitHubNumber,
				Title:        p.Title,
				BodyMarkdown: p.BodyMarkdown,
				HTMLURL:      p.GitHubURL,
				State:        "open",
				Priority:     1,
				Labels:       labels,
			})
			if cfg, cErr := e.Store.GetFactoryLoopConfig(ctx); cErr == nil && p.GitHubURL != "" {
				_ = e.gh().MirrorToProjectV2(ctx, cfg.GitHubProjectOwner, cfg.GitHubProjectNumber, p.GitHubURL)
			}
		}
	}
	if !aiReady {
		return p, nil, nil, nil
	}

	scopePaths := p.ScopePaths
	if len(scopePaths) == 0 {
		if isMonorepoApp {
			scopePaths = []string{fmt.Sprintf("%s:apps/%s/**", p.RepoName, p.AppName)}
		} else {
			scopePaths = []string{p.RepoName + ":**"}
		}
	}
	objSnap := ""
	prompt := p.BodyMarkdown
	if matchedObj != nil {
		objSnap = FormatObjectiveContext(*matchedObj)
		prompt = objSnap + "\n---\n" + p.BodyMarkdown
	}
	taskID := ""
	if p.GitHubNumber > 0 {
		taskID = fmt.Sprintf("GH-%d", p.GitHubNumber)
		if e.Tasks != nil {
			if _, tErr := e.Tasks.GetTask(ctx, taskID); tErr != nil {
				_, _ = e.Tasks.CreateTask(ctx, tasks.Caller{UID: e.OwnerUID, Login: nonEmpty(actor, "operator")}, tasks.CreateTaskReq{
					ID:                taskID,
					Repo:              p.RepoName,
					Title:             p.Title,
					SpecMarkdown:      prompt,
					Priority:          1,
					Labels:            labels,
					ScopePaths:        scopePaths,
					GitHubIssueNumber: p.GitHubNumber,
					GitHubIssueURL:    p.GitHubURL,
				})
			}
		}
	}

	// Idempotent pickup: reuse an already queued/leased/running worker job for this issue/title.
	var job store.WorkerJob
	if existingJobs, jErr := e.Store.ListWorkerJobs(ctx, "", 120); jErr == nil {
		for _, ej := range existingJobs {
			if ej.RepoName != p.RepoName {
				continue
			}
			if ej.Status != "queued" && ej.Status != "leased" && ej.Status != "running" {
				continue
			}
			if (p.GitHubNumber > 0 && ej.GitHubIssueNumber == p.GitHubNumber) ||
				strings.EqualFold(strings.TrimSpace(ej.Title), p.Title) {
				job = ej
				break
			}
		}
	}
	if job.ID == "" {
		var enqErr error
		job, enqErr = e.Store.EnqueueWorkerJob(ctx, store.WorkerJob{
			RepoName:          p.RepoName,
			TaskID:            taskID,
			GitHubIssueNumber: p.GitHubNumber,
			AppName:           p.AppName,
			Workstream:        nonEmpty(p.Workstream, "product"),
			Title:             p.Title,
			Prompt:            prompt,
			ScopePaths:        scopePaths,
			Status:            "queued",
		})
		if enqErr != nil {
			return p, nil, nil, enqErr
		}
		_, _ = e.Store.RecordWatchdogEvent(ctx, store.WatchdogEvent{
			Kind:     "factory_proposal_dispatched",
			Severity: "info",
			Repo:     p.RepoName,
			Summary:  fmt.Sprintf("Dispatched %s proposal -> ai-ready (GH #%d, job %s): %s", nonEmpty(p.AppName, p.RepoName), p.GitHubNumber, job.ID, p.Title),
		})
	}
	now := store.NowUTC()
	var artifacts []store.DeliveryArtifact
	if p.GitHubURL != "" {
		artifacts = store.AppendSessionArtifact(artifacts, store.DeliveryArtifact{
			Kind:  "issue",
			Label: fmt.Sprintf("%s#%d", p.RepoName, p.GitHubNumber),
			URL:   p.GitHubURL,
			Ref:   p.AppName,
		})
	}
	sess, _ := e.Store.UpsertAutomationSession(ctx, store.AutomationSession{
		Kind:              "worker_job",
		RepoName:          p.RepoName,
		AppName:           p.AppName,
		Title:             p.Title,
		TriggerSource:     "planner",
		JobID:             job.ID,
		IssueNumber:       p.GitHubNumber,
		IssueURL:          p.GitHubURL,
		ContextPrompt:     prompt,
		ObjectiveSnapshot: objSnap,
		Transcript: []store.AutomationSessionEntry{
			{
				TS:      now,
				Stage:   "context_seeded",
				Actor:   nonEmpty(actor, "operator"),
				Summary: fmt.Sprintf("Approved goal breakdown -> ai-ready (job %s)", job.ID),
				Detail:  p.ExpectedImpact,
			},
		},
		DeliveryStatus:    "in_progress",
		DeliverySummary:   fmt.Sprintf("Queued goal-breakdown build (%s) for %s.", job.ID, nonEmpty(p.AppName, p.RepoName)),
		DeliveryArtifacts: artifacts,
		ReviewState:       "pending",
		StartedAt:         now,
	})
	return p, &job, &sess, nil
}

func (e *Engine) ensurePRApprovalRun(ctx context.Context, repoName string, pr GitHubPR, builderRunner string) string {
	runID := fmt.Sprintf("run_pr_%s_%d", strings.ReplaceAll(repoName, "/", "_"), pr.Number)
	if _, err := e.Store.GetRun(ctx, runID); err == nil {
		return runID
	}
	run := &store.Run{
		ID:           runID,
		OwnerUID:     e.OwnerUID,
		OwnerLogin:   "github-loop",
		Repo:         repoName,
		Branch:       pr.Branch,
		Title:        fmt.Sprintf("PR #%d: %s", pr.Number, pr.Title),
		Prompt:       pr.Body,
		Backend:      "github",
		ActiveRunner: builderRunner,
		State:        "waiting_approval",
	}
	_ = e.Store.CreateRun(ctx, run)
	return runID
}

func (e *Engine) sendRedactedAlert(ctx context.Context, title, body string) {
	if e.Notify == nil || e.Store == nil {
		return
	}
	opsCfg, err := e.Store.GetFactoryOpsConfig(ctx)
	if err != nil {
		return
	}
	e.Notify.NotifyChannels(ctx, e.OwnerUID, "factory_alert", title, body, "", notify.ChannelOptions{
		NtfyTopic:       opsCfg.NtfyTopic,
		SlackWebhookURL: opsCfg.SlackWebhookURL,
		MacOSNotify:     opsCfg.MacOSNotifyEnabled,
	})
}

func hasLabel(labels []string, target string) bool {
	t := strings.ToLower(strings.TrimSpace(target))
	for _, l := range labels {
		if strings.ToLower(strings.TrimSpace(l)) == t {
			return true
		}
	}
	return false
}

func extractPrefixedLabel(labels []string, prefix string) string {
	p := strings.ToLower(prefix)
	for _, l := range labels {
		ll := strings.ToLower(strings.TrimSpace(l))
		if strings.HasPrefix(ll, p) {
			return strings.TrimSpace(l[len(prefix):])
		}
	}
	return ""
}

func otherRiskLabels(keep string) []string {
	var out []string
	for _, lvl := range []string{RiskLow, RiskMedium, RiskHigh} {
		if lvl != keep {
			out = append(out, "risk:"+lvl)
		}
	}
	return out
}

func inferBuilderRunner(pr GitHubPR) string {
	for _, l := range pr.Labels {
		if strings.HasPrefix(strings.ToLower(l), "runner:") {
			return strings.TrimSpace(l[len("runner:"):])
		}
	}
	lower := strings.ToLower(pr.Branch + " " + pr.Body)
	if strings.Contains(lower, "gemini") || strings.Contains(lower, "agy") {
		return harness.RunnerGeminiUltra
	}
	return harness.RunnerClaudeMax
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
