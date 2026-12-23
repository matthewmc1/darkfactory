package gateway

import (
	"context"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/matthewmc1/darkfactory/internal/auth"
	"github.com/matthewmc1/darkfactory/internal/store"
)

type WorkerChangedFile struct {
	Status string `json:"status"`
	Path   string `json:"path"`
}

type WorkerJobLiveResp struct {
	Job          store.WorkerJob          `json:"job"`
	Session      *store.AutomationSession `json:"session,omitempty"`
	Stage        string                   `json:"stage"` // queued | worktree | coding | verifying | opening_pr | completed | failed | cancelled
	ElapsedSec   int                      `json:"elapsed_sec"`
	WorktreePath string                   `json:"worktree_path,omitempty"`
	Branch       string                   `json:"branch,omitempty"`
	Runner       string                   `json:"runner,omitempty"`
	ChangedFiles []WorkerChangedFile      `json:"changed_files"`
	DiffStat     string                   `json:"diff_stat,omitempty"`
	LiveDiff     string                   `json:"live_diff,omitempty"`
	LiveLogTail  string                   `json:"live_log_tail,omitempty"`
	CapturedAt   string                   `json:"captured_at"`
}

func (s *Server) registerWorkerLiveRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/workers/jobs/{id}/live", s.withAuth(s.handleGetWorkerJobLive))
	mux.HandleFunc("POST /api/v1/workers/jobs/{id}/cancel", s.withWriteAuth(s.handleCancelWorkerJob))
}

func (s *Server) handleGetWorkerJobLive(w http.ResponseWriter, r *http.Request, _ auth.Principal) {
	id := strings.TrimSpace(r.PathValue("id"))
	if id == "" || strings.ContainsAny(id, "/\\") || strings.Contains(id, "..") {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid job id"})
		return
	}
	job, err := s.Store.GetWorkerJob(r.Context(), id)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "worker job not found"})
		return
	}

	var sessPtr *store.AutomationSession
	if sess, sErr := s.Store.FindAutomationSessionByJob(r.Context(), job.ID); sErr == nil {
		sessPtr = &sess
	}

	resp := WorkerJobLiveResp{
		Job:          job,
		Session:      sessPtr,
		Stage:        inferWorkerStage(job),
		ElapsedSec:   computeWorkerElapsedSec(job),
		ChangedFiles: []WorkerChangedFile{},
		CapturedAt:   store.NowUTC(),
	}
	if sessPtr != nil {
		resp.Branch = sessPtr.Branch
		resp.Runner = sessPtr.Runner
	}
	if resp.Runner == "" {
		resp.Runner = job.PreferredRunner
	}

	// Discover active local worker worktree (e.g. ~/.darkfactory/worker-workspaces/worktrees/<jobID>-*)
	home, _ := os.UserHomeDir()
	wsBase := filepath.Join(home, ".darkfactory", "worker-workspaces")
	if wtPath := findLatestWorkerWorktree(wsBase, job.ID); wtPath != "" {
		resp.WorktreePath = wtPath
		gCtx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
		defer cancel()

		if resp.Branch == "" {
			if bOut, bErr := exec.CommandContext(gCtx, "git", "-C", wtPath, "rev-parse", "--abbrev-ref", "HEAD").Output(); bErr == nil {
				resp.Branch = strings.TrimSpace(string(bOut))
			}
		}
		if stOut, stErr := exec.CommandContext(gCtx, "git", "-C", wtPath, "status", "--porcelain").Output(); stErr == nil {
			for _, line := range strings.Split(string(stOut), "\n") {
				if len(line) < 4 {
					continue
				}
				code := strings.TrimSpace(line[:2])
				if code == "" {
					code = "M"
				}
				p := strings.TrimSpace(line[3:])
				if p != "" {
					resp.ChangedFiles = append(resp.ChangedFiles, WorkerChangedFile{Status: code, Path: p})
				}
			}
		}
		if statOut, statErr := exec.CommandContext(gCtx, "git", "-C", wtPath, "diff", "--stat").Output(); statErr == nil {
			resp.DiffStat = strings.TrimSpace(string(statOut))
		}
		if r.URL.Query().Get("diff") == "1" {
			if diffOut, dErr := exec.CommandContext(gCtx, "git", "-C", wtPath, "diff").Output(); dErr == nil {
				txt := string(diffOut)
				const maxLiveDiff = 28 * 1024
				if len(txt) > maxLiveDiff {
					txt = txt[:maxLiveDiff] + "\n... [live diff truncated at 28 KiB — open in Orca for full side-by-side diff]"
				}
				resp.LiveDiff = txt
			}
		}
	}

	// Read live streaming worker log tail (~/.darkfactory/worker-workspaces/logs/<jobID>.log) if present.
	logPath := filepath.Join(wsBase, "logs", job.ID+".log")
	if raw, lErr := os.ReadFile(logPath); lErr == nil && len(raw) > 0 {
		txt := string(raw)
		const maxTail = 12 * 1024
		if len(txt) > maxTail {
			txt = "...[earlier output trimmed]\n" + txt[len(txt)-maxTail:]
		}
		resp.LiveLogTail = strings.TrimSpace(txt)
	}

	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleCancelWorkerJob(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	id := strings.TrimSpace(r.PathValue("id"))
	if id == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "missing job id"})
		return
	}
	actor := nonEmptyString(p.TailscaleLogin, p.Username, "operator")
	job, err := s.Store.CancelWorkerJob(r.Context(), id, "Cancelled by "+actor)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
		return
	}
	if sess, sErr := s.Store.FindAutomationSessionByJob(r.Context(), job.ID); sErr == nil {
		sess.DeliveryStatus = "changes_requested"
		sess.DeliverySummary = "Cancelled by " + actor
		sess.CompletedAt = store.NowUTC()
		_, _ = s.Store.UpsertAutomationSession(r.Context(), sess)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":     true,
		"job":    job,
		"status": s.buildFactoryStatus(r.Context(), p),
	})
}

func findLatestWorkerWorktree(wsBase, jobID string) string {
	wtDir := filepath.Join(wsBase, "worktrees")
	matches, err := filepath.Glob(filepath.Join(wtDir, jobID+"-*"))
	if err != nil || len(matches) == 0 {
		return ""
	}
	sort.Strings(matches)
	for i := len(matches) - 1; i >= 0; i-- {
		if info, err := os.Stat(matches[i]); err == nil && info.IsDir() {
			return matches[i]
		}
	}
	return ""
}

func inferWorkerStage(job store.WorkerJob) string {
	switch job.Status {
	case "queued":
		return "queued"
	case "completed":
		return "completed"
	case "failed":
		return "failed"
	case "cancelled":
		return "cancelled"
	case "leased":
		return "worktree"
	case "running":
		low := strings.ToLower(job.ResultSummary)
		switch {
		case strings.Contains(low, "pushing") || strings.Contains(low, "opening github pr") || strings.Contains(low, "opened pr"):
			return "opening_pr"
		case strings.Contains(low, "verifying"):
			return "verifying"
		case strings.Contains(low, "running ") || strings.Contains(low, "retry "):
			return "coding"
		default:
			return "worktree"
		}
	default:
		return "queued"
	}
}

func computeWorkerElapsedSec(job store.WorkerJob) int {
	startStr := job.LeasedAt
	if startStr == "" {
		startStr = job.CreatedAt
	}
	start, err := time.Parse(time.RFC3339Nano, startStr)
	if err != nil {
		return 0
	}
	end := time.Now().UTC()
	if job.CompletedAt != "" {
		if c, cErr := time.Parse(time.RFC3339Nano, job.CompletedAt); cErr == nil {
			end = c
		}
	}
	secs := int(end.Sub(start).Seconds())
	if secs < 0 {
		return 0
	}
	return secs
}
