package factory

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/matthewmc1/darkfactory/internal/harness"
	"github.com/matthewmc1/darkfactory/internal/store"
)

// JiraConnectionStatus reports live Jira connectivity via Orca's native Jira integration or Jira Cloud REST API v3.
type JiraConnectionStatus struct {
	Connected  bool   `json:"connected"`
	Mode       string `json:"mode"` // orca_jira | jira_rest | unconfigured
	SiteURL    string `json:"site_url,omitempty"`
	Detail     string `json:"detail"`
	SetupHint  string `json:"setup_hint,omitempty"`
}

// JiraBridge supports both Orca's authenticated `orca jira` CLI and standard Jira Cloud REST API v3
// (using JIRA_BASE_URL, JIRA_EMAIL, and JIRA_API_TOKEN env vars — never storing raw tokens in SQLite).
type JiraBridge struct {
	HTTPClient *http.Client
	ExecOrca   func(ctx context.Context, args ...string) ([]byte, error)

	statusMu     sync.Mutex
	cachedStatus JiraConnectionStatus
	cachedKey    string
	cachedAt     time.Time
}

var jiraKeyRe = regexp.MustCompile(`\b([A-Z][A-Z0-9]{1,9}-[0-9]+)\b`)

// ExtractJiraKey extracts the first Jira issue key (e.g. EXO-101) from a title or branch string.
func ExtractJiraKey(text string) string {
	m := jiraKeyRe.FindStringSubmatch(text)
	if len(m) >= 2 {
		return m[1]
	}
	return ""
}

// InvalidateCache clears the cached Jira connection probe (called after config edits or manual sync).
func (jb *JiraBridge) InvalidateCache() {
	jb.statusMu.Lock()
	jb.cachedAt = time.Time{}
	jb.cachedKey = ""
	jb.statusMu.Unlock()
}

func NewJiraBridge() *JiraBridge {
	return &JiraBridge{
		HTTPClient: &http.Client{Timeout: 12 * time.Second},
	}
}

func (jb *JiraBridge) runOrcaJira(ctx context.Context, args ...string) ([]byte, error) {
	if jb.ExecOrca != nil {
		return jb.ExecOrca(ctx, args...)
	}
	bin := harness.ResolveBinary("orca", "")
	if bin == "" {
		return nil, fmt.Errorf("orca CLI not installed")
	}
	tCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(tCtx, bin, append([]string{"jira"}, args...)...)
	cmd.WaitDelay = 500 * time.Millisecond
	return cmd.Output()
}

func (jb *JiraBridge) restCreds(cfg store.JiraConfig) (baseURL, email, token string, ok bool) {
	baseURL = strings.TrimRight(nonEmpty(strings.TrimSpace(cfg.BaseURL), strings.TrimSpace(os.Getenv("JIRA_BASE_URL"))), "/")
	email = nonEmpty(strings.TrimSpace(cfg.Email), strings.TrimSpace(os.Getenv("JIRA_EMAIL")))
	token = strings.TrimSpace(os.Getenv("JIRA_API_TOKEN"))
	return baseURL, email, token, baseURL != "" && email != "" && token != ""
}

// ConnectionStatus checks whether Jira is reachable via Orca Desktop or Jira Cloud REST env vars.
// Results are cached for 60s so `/api/v1/factory/status` polls stay under 10ms without spawning subprocesses.
func (jb *JiraBridge) ConnectionStatus(ctx context.Context, cfg store.JiraConfig) JiraConnectionStatus {
	cacheKey := fmt.Sprintf("%s|%s|%s|%t", cfg.Mode, cfg.BaseURL, cfg.Email, strings.TrimSpace(os.Getenv("JIRA_API_TOKEN")) != "")
	jb.statusMu.Lock()
	if jb.cachedKey == cacheKey && !jb.cachedAt.IsZero() && time.Since(jb.cachedAt) < 60*time.Second {
		st := jb.cachedStatus
		jb.statusMu.Unlock()
		return st
	}
	jb.statusMu.Unlock()

	st := jb.probeConnectionStatus(ctx, cfg)
	jb.statusMu.Lock()
	jb.cachedStatus = st
	jb.cachedKey = cacheKey
	jb.cachedAt = time.Now()
	jb.statusMu.Unlock()
	return st
}

func (jb *JiraBridge) probeConnectionStatus(ctx context.Context, cfg store.JiraConfig) JiraConnectionStatus {
	// 1. Check Orca's native Jira OAuth connection first when mode is auto or orca.
	if cfg.Mode != "rest" {
		if raw, err := jb.runOrcaJira(ctx, "connection", "--json"); err == nil {
			var parsed struct {
				OK     bool `json:"ok"`
				Result struct {
					Connected bool `json:"connected"`
					Sites     []struct {
						URL  string `json:"url"`
						Name string `json:"name"`
					} `json:"sites"`
				} `json:"result"`
			}
			if json.Unmarshal(raw, &parsed) == nil && parsed.Result.Connected {
				site := ""
				if len(parsed.Result.Sites) > 0 {
					site = parsed.Result.Sites[0].URL
				}
				return JiraConnectionStatus{
					Connected: true,
					Mode:      "orca_jira",
					SiteURL:   site,
					Detail:    "Connected via Orca Jira integration (zero extra API keys).",
				}
			}
		}
	}

	// 2. Fallback to Jira Cloud REST API v3 using JIRA_API_TOKEN env var.
	if baseURL, email, _, ok := jb.restCreds(cfg); ok {
		return JiraConnectionStatus{
			Connected: true,
			Mode:      "jira_rest",
			SiteURL:   baseURL,
			Detail:    fmt.Sprintf("Connected via Jira Cloud REST API v3 (%s as %s).", baseURL, email),
		}
	}

	return JiraConnectionStatus{
		Connected: false,
		Mode:      "unconfigured",
		SiteURL:   cfg.BaseURL,
		Detail:    "Connect Jira in Orca Settings → Integrations → Jira, or export JIRA_BASE_URL + JIRA_EMAIL + JIRA_API_TOKEN. You can also import Jira keys directly below.",
		SetupHint: "export JIRA_BASE_URL=https://your-org.atlassian.net JIRA_EMAIL=you@company.com JIRA_API_TOKEN=...",
	}
}

// FetchTickets pulls open Jira issues from Orca Jira CLI or Jira Cloud REST API v3.
func (jb *JiraBridge) FetchTickets(ctx context.Context, cfg store.JiraConfig) ([]store.JiraTicket, string, error) {
	conn := jb.ConnectionStatus(ctx, cfg)
	if !conn.Connected {
		return nil, conn.Mode, fmt.Errorf("%s", conn.Detail)
	}
	if conn.Mode == "orca_jira" {
		return jb.fetchViaOrca(ctx, cfg, conn.SiteURL)
	}
	return jb.fetchViaREST(ctx, cfg)
}

func (jb *JiraBridge) fetchViaOrca(ctx context.Context, cfg store.JiraConfig, siteURL string) ([]store.JiraTicket, string, error) {
	args := []string{"list", "--filter", "all", "--limit", "50", "--json"}
	if strings.TrimSpace(cfg.JQLFilter) != "" && len(cfg.ProjectKeys) > 0 {
		jql := fmt.Sprintf("project in (%s) AND %s", strings.Join(cfg.ProjectKeys, ","), cfg.JQLFilter)
		args = []string{"search", jql, "--limit", "50", "--json"}
	}
	raw, err := jb.runOrcaJira(ctx, args...)
	if err != nil {
		return nil, "orca_jira", err
	}
	var env struct {
		Result struct {
			Issues []struct {
				Key         string   `json:"key"`
				Summary     string   `json:"summary"`
				Title       string   `json:"title"`
				Description string   `json:"description"`
				Status      string   `json:"status"`
				Priority    string   `json:"priority"`
				Labels      []string `json:"labels"`
				URL         string   `json:"url"`
				Assignee    string   `json:"assignee"`
			} `json:"issues"`
		} `json:"result"`
	}
	if err := json.Unmarshal(raw, &env); err != nil {
		return nil, "orca_jira", err
	}
	out := make([]store.JiraTicket, 0, len(env.Result.Issues))
	for _, iss := range env.Result.Issues {
		if iss.Key == "" {
			continue
		}
		url := iss.URL
		if url == "" && siteURL != "" {
			url = strings.TrimRight(siteURL, "/") + "/browse/" + iss.Key
		}
		out = append(out, normalizeSyncedJiraTicket(store.JiraTicket{
			Key:          iss.Key,
			RepoName:     cfg.DefaultRepo,
			Title:        nonEmpty(iss.Summary, nonEmpty(iss.Title, iss.Key)),
			BodyMarkdown: iss.Description,
			Status:       nonEmpty(iss.Status, "To Do"),
			Priority:     nonEmpty(iss.Priority, "Medium"),
			Labels:       iss.Labels,
			Assignee:     iss.Assignee,
			HTMLURL:      url,
			Source:       "orca_jira",
		}, cfg.AIReadyLabel))
	}
	return out, "orca_jira", nil
}

func (jb *JiraBridge) fetchViaREST(ctx context.Context, cfg store.JiraConfig) ([]store.JiraTicket, string, error) {
	baseURL, email, token, ok := jb.restCreds(cfg)
	if !ok {
		return nil, "unconfigured", fmt.Errorf("missing JIRA_BASE_URL, JIRA_EMAIL, or JIRA_API_TOKEN")
	}
	jql := strings.TrimSpace(cfg.JQLFilter)
	if jql == "" {
		jql = "statusCategory != Done ORDER BY updated DESC"
	}
	if len(cfg.ProjectKeys) > 0 && !strings.Contains(strings.ToLower(jql), "project") {
		jql = fmt.Sprintf("project in (%s) AND %s", strings.Join(cfg.ProjectKeys, ","), jql)
	}
	payload, _ := json.Marshal(map[string]any{
		"jql":        jql,
		"maxResults": 50,
		"fields":     []string{"summary", "status", "priority", "labels", "assignee", "description"},
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/rest/api/3/search/jql", bytes.NewReader(payload))
	if err != nil {
		return nil, "jira_rest", err
	}
	req.Header.Set("Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte(email+":"+token)))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")

	client := jb.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 12 * time.Second}
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, "jira_rest", err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 2*1024*1024))
	if resp.StatusCode >= 300 {
		return nil, "jira_rest", fmt.Errorf("jira search failed (%d): %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	var parsed struct {
		Issues []struct {
			Key    string `json:"key"`
			Fields struct {
				Summary  string   `json:"summary"`
				Labels   []string `json:"labels"`
				Status   struct {
					Name string `json:"name"`
				} `json:"status"`
				Priority struct {
					Name string `json:"name"`
				} `json:"priority"`
				Assignee *struct {
					DisplayName string `json:"displayName"`
				} `json:"assignee"`
			} `json:"fields"`
		} `json:"issues"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, "jira_rest", err
	}
	out := make([]store.JiraTicket, 0, len(parsed.Issues))
	for _, iss := range parsed.Issues {
		assignee := ""
		if iss.Fields.Assignee != nil {
			assignee = iss.Fields.Assignee.DisplayName
		}
		out = append(out, normalizeSyncedJiraTicket(store.JiraTicket{
			Key:      iss.Key,
			RepoName: cfg.DefaultRepo,
			Title:    nonEmpty(iss.Fields.Summary, iss.Key),
			Status:   nonEmpty(iss.Fields.Status.Name, "To Do"),
			Priority: nonEmpty(iss.Fields.Priority.Name, "Medium"),
			Labels:   iss.Fields.Labels,
			Assignee: assignee,
			HTMLURL:  baseURL + "/browse/" + iss.Key,
			Source:   "jira_rest",
		}, cfg.AIReadyLabel))
	}
	return out, "jira_rest", nil
}

// MarkRemoteAIReady updates the remote Jira ticket labels (adds `ai-ready`, removes `needs-human`),
// optionally transitions status, and posts a tracking comment if Jira is connected.
func (jb *JiraBridge) MarkRemoteAIReady(ctx context.Context, cfg store.JiraConfig, key, comment string) error {
	conn := jb.ConnectionStatus(ctx, cfg)
	if !conn.Connected {
		return nil // local/manual mode: darkfactory still drives the GitHub PR + worker workflow cleanly
	}
	label := nonEmpty(cfg.AIReadyLabel, LabelAIReady)
	if conn.Mode == "orca_jira" {
		_, _ = jb.runOrcaJira(ctx, "label", "add", key, "--label", label, "--json")
		_, _ = jb.runOrcaJira(ctx, "label", "rm", key, "--label", LabelNeedsHuman, "--json")
		if cfg.AIReadyStatus != "" {
			_, _ = jb.runOrcaJira(ctx, "status", "set", key, "--to", cfg.AIReadyStatus, "--json")
		}
		if comment != "" {
			_, _ = jb.runOrcaJira(ctx, "comment", "add", key, "--body", comment, "--json")
		}
		return nil
	}
	baseURL, email, token, ok := jb.restCreds(cfg)
	if !ok {
		return nil
	}
	payload, _ := json.Marshal(map[string]any{
		"update": map[string]any{
			"labels": []map[string]any{
				{"add": label},
				{"remove": LabelNeedsHuman},
			},
		},
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, baseURL+"/rest/api/3/issue/"+key, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte(email+":"+token)))
	req.Header.Set("Content-Type", "application/json")
	client := jb.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 12 * time.Second}
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	_ = resp.Body.Close()
	return nil
}

func normalizeSyncedJiraTicket(tk store.JiraTicket, aiReadyLabel string) store.JiraTicket {
	if aiReadyLabel == "" {
		aiReadyLabel = LabelAIReady
	}
	tk.AppName = extractPrefixedLabel(tk.Labels, "app:")
	if ws := extractPrefixedLabel(tk.Labels, "workstream:"); ws != "" {
		tk.Workstream = ws
	} else {
		tk.Workstream = "product"
	}
	if hasLabel(tk.Labels, aiReadyLabel) {
		tk.WorkflowState = "ai_ready"
	} else if strings.EqualFold(tk.Status, "Done") || strings.EqualFold(tk.Status, "Closed") {
		tk.WorkflowState = "delivered"
	} else {
		tk.WorkflowState = "needs_human"
	}
	return tk
}

// PromoteJiraTicketAIReady moves a Jira ticket to `ai-ready` directly inside darkfactory:
// 1. Updates remote Jira labels/status (when connected via Orca Jira or Jira REST API).
// 2. Mirrors into a tracked GitHub issue (`ai-ready`, `jira`) so the full GitHub PR + adversarial review workflow runs.
// 3. Enqueues a scoped `WorkerJob` for `df worker` and opens a reviewable Automation Context Session!
func (e *Engine) PromoteJiraTicketAIReady(ctx context.Context, jb *JiraBridge, key, repoOverride, appOverride, actor string) (store.JiraTicket, store.WorkerJob, store.AutomationSession, error) {
	if e.Store == nil {
		return store.JiraTicket{}, store.WorkerJob{}, store.AutomationSession{}, fmt.Errorf("store unavailable")
	}
	if jb == nil {
		jb = NewJiraBridge()
	}
	cfg, _ := e.Store.GetJiraConfig(ctx)
	tk, err := e.Store.GetJiraTicket(ctx, key)
	if err != nil {
		return store.JiraTicket{}, store.WorkerJob{}, store.AutomationSession{}, err
	}
	if strings.TrimSpace(repoOverride) != "" {
		tk.RepoName = strings.TrimSpace(repoOverride)
	}
	if tk.RepoName == "" {
		tk.RepoName = cfg.DefaultRepo
	}
	if tk.RepoName == "" {
		if repos, err := e.Store.ListRepos(ctx); err == nil {
			for _, r := range repos {
				if !strings.HasPrefix(r.Name, "org/") && strings.Contains(r.Name, "/") {
					tk.RepoName = r.Name
					break
				}
			}
		}
	}
	if strings.TrimSpace(appOverride) != "" {
		tk.AppName = strings.TrimSpace(appOverride)
	}

	// Update local labels (`ai-ready`, remove `needs-human`).
	var nextLabels []string
	for _, l := range tk.Labels {
		if !strings.EqualFold(strings.TrimSpace(l), LabelNeedsHuman) && !strings.EqualFold(strings.TrimSpace(l), LabelAIReady) {
			nextLabels = append(nextLabels, l)
		}
	}
	nextLabels = append(nextLabels, LabelAIReady, "jira")
	if tk.AppName != "" && !hasLabel(nextLabels, "app:"+tk.AppName) {
		nextLabels = append(nextLabels, "app:"+tk.AppName)
	}
	tk.Labels = nextLabels
	tk.WorkflowState = "ai_ready"

	// Mirror to GitHub Issue so the full GitHub PR + adversarial review + auto-merge pipeline owns delivery!
	ghIssueTitle := fmt.Sprintf("[%s] %s", tk.Key, tk.Title)
	ghBody := fmt.Sprintf("## Linked Jira Ticket: `%s`\n\n- **Jira Link:** %s\n- **App Workspace:** `%s`\n- **Promoted to `ai-ready` by:** `%s`\n\n### Specification\n%s\n",
		tk.Key, nonEmpty(tk.HTMLURL, tk.Key), nonEmpty(tk.AppName, "repo-root"), nonEmpty(actor, "operator"), nonEmpty(tk.BodyMarkdown, tk.Title))

	if cfg.MirrorToGitHub && tk.GitHubIssueNumber == 0 && strings.Contains(tk.RepoName, "/") && !strings.HasPrefix(tk.RepoName, "org/") {
		if num, url, cErr := e.gh().CreateIssue(ctx, tk.RepoName, ghIssueTitle, ghBody, nextLabels); cErr == nil && num > 0 {
			tk.GitHubIssueNumber = num
			tk.GitHubIssueURL = url
			repoID := ""
			if reg, rErr := e.Store.GetRepoByName(ctx, tk.RepoName); rErr == nil {
				repoID = reg.ID
			}
			_ = e.Store.UpsertProjectIssue(ctx, &store.ProjectIssue{
				RepoID:       repoID,
				RepoName:     tk.RepoName,
				Source:       "github",
				GitHubNumber: num,
				Title:        ghIssueTitle,
				BodyMarkdown: ghBody,
				HTMLURL:      url,
				State:        "open",
				Priority:     1,
				Labels:       nextLabels,
			})
		}
	}

	// Update remote Jira ticket (best effort if connected via Orca Jira or Jira REST API).
	remoteComment := fmt.Sprintf("Promoted to `ai-ready` in darkfactory by %s for repository %s.", nonEmpty(actor, "operator"), tk.RepoName)
	if tk.GitHubIssueURL != "" {
		remoteComment += fmt.Sprintf(" Tracked in GitHub: %s", tk.GitHubIssueURL)
	}
	_ = jb.MarkRemoteAIReady(ctx, cfg, tk.Key, remoteComment)

	scopePath := fmt.Sprintf("%s:**", tk.RepoName)
	if tk.AppName != "" {
		scopePath = fmt.Sprintf("%s:apps/%s/**", tk.RepoName, tk.AppName)
	}
	objSnap := ""
	prompt := ghBody
	if tk.AppName != "" {
		if obj, oErr := e.Store.GetAppObjective(ctx, tk.RepoName, tk.AppName); oErr == nil {
			objSnap = FormatObjectiveContext(obj)
			prompt = objSnap + "\n---\n" + ghBody
		}
	}

	job, err := e.Store.EnqueueWorkerJob(ctx, store.WorkerJob{
		RepoName:          tk.RepoName,
		TaskID:            tk.Key,
		GitHubIssueNumber: tk.GitHubIssueNumber,
		AppName:           tk.AppName,
		Workstream:        nonEmpty(tk.Workstream, "product"),
		Title:             ghIssueTitle,
		Prompt:            prompt,
		ScopePaths:        []string{scopePath},
		Status:            "queued",
	})
	if err != nil {
		return tk, store.WorkerJob{}, store.AutomationSession{}, err
	}
	tk.WorkerJobID = job.ID

	now := store.NowUTC()
	var artifacts []store.DeliveryArtifact
	artifacts = store.AppendSessionArtifact(artifacts, store.DeliveryArtifact{
		Kind:  "issue",
		Label: "Jira " + tk.Key,
		URL:   tk.HTMLURL,
		Ref:   tk.Key,
	})
	if tk.GitHubIssueURL != "" {
		artifacts = store.AppendSessionArtifact(artifacts, store.DeliveryArtifact{
			Kind:  "issue",
			Label: fmt.Sprintf("%s#%d", tk.RepoName, tk.GitHubIssueNumber),
			URL:   tk.GitHubIssueURL,
		})
	}
	sess, _ := e.Store.UpsertAutomationSession(ctx, store.AutomationSession{
		Kind:              "worker_job",
		RepoName:          tk.RepoName,
		AppName:           tk.AppName,
		Title:             ghIssueTitle,
		TriggerSource:     "jira",
		JobID:             job.ID,
		IssueNumber:       tk.GitHubIssueNumber,
		IssueURL:          tk.GitHubIssueURL,
		ContextPrompt:     prompt,
		ObjectiveSnapshot: objSnap,
		Transcript: []store.AutomationSessionEntry{
			{
				TS:      now,
				Stage:   "context_seeded",
				Actor:   nonEmpty(actor, "operator"),
				Summary: fmt.Sprintf("Moved Jira %s -> ai-ready and queued worker job %s", tk.Key, job.ID),
				Detail:  fmt.Sprintf("Repo: %s · App Workspace: apps/%s · Scope: %s", tk.RepoName, nonEmpty(tk.AppName, "root"), scopePath),
			},
		},
		DeliveryStatus:    "in_progress",
		DeliverySummary:   fmt.Sprintf("Queued %s (%s) for autonomous GitHub PR delivery.", tk.Key, job.ID),
		DeliveryArtifacts: artifacts,
		ReviewState:       "pending",
		StartedAt:         now,
	})
	tk.SessionID = sess.ID

	savedTk, err := e.Store.UpsertJiraTicket(ctx, tk)
	if err != nil {
		return tk, job, sess, err
	}
	_, _ = e.Store.RecordWatchdogEvent(ctx, store.WatchdogEvent{
		Kind:     "jira_ai_ready",
		Severity: "info",
		Repo:     tk.RepoName,
		Summary:  fmt.Sprintf("Promoted Jira %s -> ai-ready (job %s, GitHub #%d)", tk.Key, job.ID, tk.GitHubIssueNumber),
	})
	return savedTk, job, sess, nil
}
