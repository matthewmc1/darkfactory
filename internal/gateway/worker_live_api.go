package gateway

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/matthewmc1/darkfactory/internal/auth"
	"github.com/matthewmc1/darkfactory/internal/store"
)

type WorkerChangedFile struct {
	Status string `json:"status"`
	Path   string `json:"path"`
}

type VerifyCheckItem struct {
	Name           string `json:"name"`
	Status         string `json:"status"` // running | pass | fail
	DurationSec    int    `json:"duration_sec,omitempty"`
	LogFile        string `json:"log_file,omitempty"`
	SizeBytes      int64  `json:"size_bytes,omitempty"`
	UpdatedAt      string `json:"updated_at,omitempty"`
	FailureSummary string `json:"failure_summary,omitempty"`
	FailureExcerpt string `json:"failure_excerpt,omitempty"`
}

type VerifyAttemptSummary struct {
	Attempt        int      `json:"attempt"`
	MaxAttempts    int      `json:"max_attempts,omitempty"`
	StartedAt      string   `json:"started_at,omitempty"`
	Command        string   `json:"command,omitempty"`
	PassedCount    int      `json:"passed_count"`
	FailedCount    int      `json:"failed_count"`
	FailedChecks   []string `json:"failed_checks,omitempty"`
	FailureExcerpt string   `json:"failure_excerpt,omitempty"`
	AgentFixNote   string   `json:"agent_fix_note,omitempty"`
}

type WorkerVerificationLive struct {
	Command        string                 `json:"command,omitempty"`
	Attempt        int                    `json:"attempt,omitempty"`
	MaxAttempts    int                    `json:"max_attempts,omitempty"`
	StartedAt      string                 `json:"started_at,omitempty"`
	ElapsedSec     int                    `json:"elapsed_sec"`
	PassedCount    int                    `json:"passed_count"`
	FailedCount    int                    `json:"failed_count"`
	RunningCount   int                    `json:"running_count"`
	TotalSeen      int                    `json:"total_seen"`
	ActiveCheck    string                 `json:"active_check,omitempty"`
	ActiveSubCmd   string                 `json:"active_sub_cmd,omitempty"`
	ActiveProgress string                 `json:"active_progress,omitempty"`
	ActiveLogTail  string                 `json:"active_log_tail,omitempty"`
	PriorAttempts  []VerifyAttemptSummary `json:"prior_attempts,omitempty"`
	Checks         []VerifyCheckItem      `json:"checks"`
	LogDir         string                 `json:"log_dir,omitempty"`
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
	Verification *WorkerVerificationLive  `json:"verification,omitempty"`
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
	var fullLogRaw string
	logPath := filepath.Join(wsBase, "logs", job.ID+".log")
	if raw, lErr := os.ReadFile(logPath); lErr == nil && len(raw) > 0 {
		fullLogRaw = string(raw)
		txt := fullLogRaw
		const maxTail = 12 * 1024
		if len(txt) > maxTail {
			txt = "...[earlier output trimmed]\n" + txt[len(txt)-maxTail:]
		}
		resp.LiveLogTail = strings.TrimSpace(txt)
	}

	resp.Verification = inspectLiveVerification(r.Context(), wsBase, job.ID, resp.WorktreePath, resp.Stage, fullLogRaw, resp.Session)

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

type verifyMetaFile struct {
	Command     string `json:"command"`
	Worktree    string `json:"worktree"`
	PID         int    `json:"pid"`
	Attempt     int    `json:"attempt"`
	MaxAttempts int    `json:"max_attempts"`
	StartedAt   string `json:"started_at"`
}

var (
	verifyBannerRe   = regexp.MustCompile(`=== \[([^\]]+)\] Verifying(?: attempt (\d+)/(\d+))? \(([^)]+)\) ===`)
	codingBannerRe   = regexp.MustCompile(`=== \[[^\]]+\] Running [^\n]+ ===`)
	checkAllResultRe = regexp.MustCompile(`^(PASS|FAIL)\s+(.+?)\s+\[(\d+)s\]`)
	goTestLineRe     = regexp.MustCompile(`^---\s+(PASS|FAIL):\s+(\S+)\s+\(([0-9.]+)s\)`)
	goPkgLineRe      = regexp.MustCompile(`^(ok|FAIL)\s+(\S+)\s+([0-9.]+)s`)
	pytestPctRe      = regexp.MustCompile(`\[\s*(\d+%)\s*\]`)
	nonAlnumRe       = regexp.MustCompile(`[^a-z0-9]+`)
)

func inspectLiveVerification(ctx context.Context, wsBase, jobID, wtPath, stage, fullLogRaw string, sess *store.AutomationSession) *WorkerVerificationLive {
	v := &WorkerVerificationLive{
		Checks: []VerifyCheckItem{},
	}

	// 1. Check deterministic per-job verify directory written by df worker.
	verifyDir := filepath.Join(wsBase, "logs", jobID+".verify")
	var ownerPID int
	if rawMeta, err := os.ReadFile(filepath.Join(verifyDir, "meta.json")); err == nil {
		var meta verifyMetaFile
		if json.Unmarshal(rawMeta, &meta) == nil {
			v.Command = meta.Command
			v.Attempt = meta.Attempt
			v.MaxAttempts = meta.MaxAttempts
			v.StartedAt = meta.StartedAt
			ownerPID = meta.PID
			v.LogDir = verifyDir
		}
	}
	if v.LogDir == "" {
		if info, err := os.Stat(verifyDir); err == nil && info.IsDir() {
			v.LogDir = verifyDir
		}
	}

	// 2. Fallback: if worker didn't set LOGDIR (e.g. an already-running worker process),
	// discover an active check-all.* temp folder whose owner.pid has cwd == wtPath.
	if v.LogDir == "" && wtPath != "" && (stage == "verifying" || stage == "coding") {
		if dir, pid := discoverActiveCheckAllDir(ctx, wtPath); dir != "" {
			v.LogDir = dir
			ownerPID = pid
			if v.Command == "" {
				v.Command = "bash scripts/check-all.sh --changed"
			}
		}
	}
	if ownerPID == 0 && v.LogDir != "" {
		if rawPID, err := os.ReadFile(filepath.Join(v.LogDir, "owner.pid")); err == nil {
			if p, err := strconv.Atoi(strings.TrimSpace(string(rawPID))); err == nil && p > 0 {
				ownerPID = p
			}
		}
	}

	// 3. Parse the latest verification segment of <jobID>.log if present.
	byKey := map[string]*VerifyCheckItem{}
	var orderedKeys []string
	upsertCheck := func(item VerifyCheckItem) {
		key := normalizeCheckKey(item.Name)
		if key == "" {
			return
		}
		if existing, ok := byKey[key]; ok {
			// Prefer explicit pass/fail over inferred status; keep log metadata.
			if item.Status == "pass" || item.Status == "fail" {
				existing.Status = item.Status
			} else if existing.Status == "" {
				existing.Status = item.Status
			}
			if item.DurationSec > 0 {
				existing.DurationSec = item.DurationSec
			}
			if item.LogFile != "" {
				existing.LogFile = item.LogFile
			}
			if item.SizeBytes > 0 {
				existing.SizeBytes = item.SizeBytes
			}
			if item.UpdatedAt != "" {
				existing.UpdatedAt = item.UpdatedAt
			}
			return
		}
		cp := item
		byKey[key] = &cp
		orderedKeys = append(orderedKeys, key)
	}

	var latestVerifySegment string
	if fullLogRaw != "" {
		matches := verifyBannerRe.FindAllStringSubmatchIndex(fullLogRaw, -1)
		if len(matches) > 0 {
			// Parse all earlier verification attempts so the UI immediately explains why a build is on Attempt 2/3+.
			if len(matches) > 1 {
				for i := 0; i < len(matches)-1; i++ {
					m := matches[i]
					nextStart := matches[i+1][0]
					seg := fullLogRaw[m[1]:nextStart]
					v.PriorAttempts = append(v.PriorAttempts, summarizePriorAttempt(fullLogRaw, m, seg, i+1))
				}
			}
			last := matches[len(matches)-1]
			if last[4] >= 0 && last[5] >= 0 && v.Attempt == 0 {
				v.Attempt, _ = strconv.Atoi(fullLogRaw[last[4]:last[5]])
			}
			if last[6] >= 0 && last[7] >= 0 && v.MaxAttempts == 0 {
				v.MaxAttempts, _ = strconv.Atoi(fullLogRaw[last[6]:last[7]])
			}
			if last[8] >= 0 && last[9] >= 0 && v.Command == "" {
				v.Command = strings.TrimSpace(fullLogRaw[last[8]:last[9]])
			}
			tailSeg := fullLogRaw[last[1]:]
			// If the agent is currently coding a retry right after the last verify banner, surface that verify banner as a prior attempt!
			if stage == "coding" {
				if cIdx := codingBannerRe.FindStringIndex(tailSeg); cIdx != nil {
					v.PriorAttempts = append(v.PriorAttempts, summarizePriorAttempt(fullLogRaw, last, tailSeg, len(matches)))
					latestVerifySegment = ""
				} else {
					latestVerifySegment = tailSeg
				}
			} else {
				latestVerifySegment = tailSeg
			}
			if latestVerifySegment != "" {
				parseVerificationLines(latestVerifySegment, upsertCheck)
			}
		}
	}

	// 4. Inspect per-check .log files inside LogDir (gives live visibility into currently-running check-all checks!).
	ownerAlive := ownerPID > 0 && isProcessAlive(ownerPID)
	type logFileEntry struct {
		name    string
		path    string
		modTime time.Time
		size    int64
	}
	var logEntries []logFileEntry
	var earliestMod time.Time
	if v.LogDir != "" {
		if entries, err := os.ReadDir(v.LogDir); err == nil {
			for _, ent := range entries {
				if ent.IsDir() || !strings.HasSuffix(ent.Name(), ".log") {
					continue
				}
				info, iErr := ent.Info()
				if iErr != nil {
					continue
				}
				if earliestMod.IsZero() || info.ModTime().Before(earliestMod) {
					earliestMod = info.ModTime()
				}
				logEntries = append(logEntries, logFileEntry{
					name:    ent.Name(),
					path:    filepath.Join(v.LogDir, ent.Name()),
					modTime: info.ModTime(),
					size:    info.Size(),
				})
			}
		}
	}
	sort.Slice(logEntries, func(i, j int) bool {
		return logEntries[i].modTime.After(logEntries[j].modTime)
	})

	var activeLogPath string
	var latestFailLogPath string
	for idx, lf := range logEntries {
		prettyName := prettifyVerifyLogName(lf.name)
		key := normalizeCheckKey(prettyName)
		existing := byKey[key]

		if existing != nil {
			existing.LogFile = lf.name
			existing.SizeBytes = lf.size
			existing.UpdatedAt = lf.modTime.UTC().Format(time.RFC3339)
			if existing.Status == "fail" && latestFailLogPath == "" {
				latestFailLogPath = lf.path
			}
			continue
		}

		// File isn't reported in stdout PASS/FAIL yet:
		// If it's the newest .log file and the verifier is still running, it is the active check!
		status := "pass"
		if idx == 0 && (ownerAlive || stage == "verifying") {
			status = "running"
			activeLogPath = lf.path
		} else {
			if detectCheckLogFailure(lf.path) {
				status = "fail"
				if latestFailLogPath == "" {
					latestFailLogPath = lf.path
				}
			}
		}
		upsertCheck(VerifyCheckItem{
			Name:      prettyName,
			Status:    status,
			LogFile:   lf.name,
			SizeBytes: lf.size,
			UpdatedAt: lf.modTime.UTC().Format(time.RFC3339),
		})
	}

	// 5. Capture active sub-check streaming tail, sub-command header, and live progress percentage.
	targetLogPath := activeLogPath
	if targetLogPath == "" {
		targetLogPath = latestFailLogPath
	}
	if targetLogPath != "" {
		if tail := readFileTail(targetLogPath, 6*1024); tail != "" {
			v.ActiveLogTail = tail
			if sub := extractLatestSubCommand(tail); sub != "" {
				v.ActiveSubCmd = sub
			}
			if pct := extractLatestPercentage(tail); pct != "" {
				v.ActiveProgress = pct
			}
		}
	} else if latestVerifySegment != "" && stage == "verifying" {
		// Generic verifiers (e.g. go test -v, npm test) stream straight into <jobID>.log.
		tail := strings.TrimSpace(latestVerifySegment)
		if len(tail) > 6*1024 {
			tail = "...[earlier output trimmed]\n" + tail[len(tail)-6*1024:]
		}
		v.ActiveLogTail = tail
		if pct := extractLatestPercentage(tail); pct != "" {
			v.ActiveProgress = pct
		}
	}

	// 6. Inspect live OS child process under ownerPID for exact real-time command & elapsed duration.
	var procElapsed int
	if ownerAlive {
		if leafCmd, elapsed := inspectDescendantProcess(ctx, ownerPID); leafCmd != "" {
			v.ActiveSubCmd = compactCommandLine(leafCmd)
			procElapsed = elapsed
		}
	}

	// 7. Compute verification-phase elapsed seconds.
	if v.StartedAt != "" {
		if st, err := time.Parse(time.RFC3339Nano, v.StartedAt); err == nil {
			if secs := int(time.Since(st).Seconds()); secs > 0 {
				v.ElapsedSec = secs
			}
		}
	} else if procElapsed > 0 {
		v.ElapsedSec = procElapsed
	} else if !earliestMod.IsZero() && stage == "verifying" {
		if secs := int(time.Since(earliestMod).Seconds()); secs > 0 {
			v.ElapsedSec = secs
		}
	} else if sess != nil && stage == "verifying" {
		for i := len(sess.Transcript) - 1; i >= 0; i-- {
			if strings.Contains(strings.ToLower(sess.Transcript[i].Summary), "verifying") {
				if st, err := time.Parse(time.RFC3339Nano, sess.Transcript[i].TS); err == nil {
					if secs := int(time.Since(st).Seconds()); secs > 0 {
						v.ElapsedSec = secs
					}
				}
				break
			}
		}
	}

	// 8. Tally counts and sort checks (running -> fail -> pass, newest first).
	var running, failed, passed []VerifyCheckItem
	for _, k := range orderedKeys {
		item := *byKey[k]
		switch item.Status {
		case "running":
			running = append(running, item)
			if v.ActiveCheck == "" {
				v.ActiveCheck = item.Name
			}
		case "fail":
			if item.LogFile != "" && v.LogDir != "" {
				sum, exc := extractCheckFailureDetails(filepath.Join(v.LogDir, item.LogFile))
				item.FailureSummary = sum
				item.FailureExcerpt = exc
			}
			failed = append(failed, item)
		default:
			passed = append(passed, item)
		}
	}
	v.RunningCount = len(running)
	v.FailedCount = len(failed)
	v.PassedCount = len(passed)
	v.TotalSeen = v.RunningCount + v.FailedCount + v.PassedCount

	combined := make([]VerifyCheckItem, 0, v.TotalSeen)
	combined = append(combined, running...)
	combined = append(combined, failed...)
	// Show most recent passed checks first up to a compact cap so mobile payloads stay small.
	for i := len(passed) - 1; i >= 0 && len(combined) < 60; i-- {
		combined = append(combined, passed[i])
	}
	v.Checks = combined

	// Only omit Verification when the job hasn't entered verification and has no verification artifacts or prior attempts.
	if stage != "verifying" && v.TotalSeen == 0 && len(v.PriorAttempts) == 0 && v.Command == "" && v.ActiveLogTail == "" {
		return nil
	}
	return v
}

func summarizePriorAttempt(fullLog string, bannerIdx []int, segment string, fallbackNum int) VerifyAttemptSummary {
	att := VerifyAttemptSummary{Attempt: fallbackNum}
	if bannerIdx[2] >= 0 && bannerIdx[3] >= 0 {
		att.StartedAt = strings.TrimSpace(fullLog[bannerIdx[2]:bannerIdx[3]])
	}
	if bannerIdx[4] >= 0 && bannerIdx[5] >= 0 {
		if n, err := strconv.Atoi(fullLog[bannerIdx[4]:bannerIdx[5]]); err == nil && n > 0 {
			att.Attempt = n
		}
	}
	if bannerIdx[6] >= 0 && bannerIdx[7] >= 0 {
		att.MaxAttempts, _ = strconv.Atoi(fullLog[bannerIdx[6]:bannerIdx[7]])
	}
	if bannerIdx[8] >= 0 && bannerIdx[9] >= 0 {
		att.Command = strings.TrimSpace(fullLog[bannerIdx[8]:bannerIdx[9]])
	}

	verifyPart := segment
	codingPart := ""
	if cIdx := codingBannerRe.FindStringIndex(segment); cIdx != nil {
		verifyPart = segment[:cIdx[0]]
		codingPart = strings.TrimSpace(segment[cIdx[1]:])
	}

	seenFailed := map[string]bool{}
	var excerptLines []string
	parseVerificationLines(verifyPart, func(it VerifyCheckItem) {
		if it.Status == "fail" {
			att.FailedCount++
			if !seenFailed[it.Name] {
				seenFailed[it.Name] = true
				att.FailedChecks = append(att.FailedChecks, it.Name)
			}
		} else {
			att.PassedCount++
		}
	})
	for _, raw := range strings.Split(verifyPart, "\n") {
		trim := strings.TrimSpace(raw)
		if strings.HasPrefix(trim, "FAIL ") || strings.HasPrefix(trim, "--- FAIL:") ||
			strings.HasPrefix(trim, "SUMMARY:") || strings.HasPrefix(trim, "failed:") ||
			strings.Contains(trim, "FAILED:") || strings.Contains(trim, "Error:") {
			excerptLines = append(excerptLines, trim)
		}
	}
	if len(excerptLines) > 0 {
		exc := strings.Join(excerptLines, "\n")
		if len(exc) > 1200 {
			exc = exc[:1200] + "\n..."
		}
		att.FailureExcerpt = exc
	}
	if codingPart != "" {
		// Keep a compact 2-3 line summary of the agent's fix note before the next verification run.
		var noteLines []string
		for _, raw := range strings.Split(codingPart, "\n") {
			t := strings.TrimSpace(raw)
			if t == "" || strings.HasPrefix(t, "```") {
				continue
			}
			noteLines = append(noteLines, t)
		}
		if len(noteLines) > 4 {
			noteLines = noteLines[len(noteLines)-4:]
		}
		note := strings.Join(noteLines, " ")
		if len(note) > 320 {
			note = note[:317] + "..."
		}
		att.AgentFixNote = note
	}
	return att
}

// extractCheckFailureDetails scans a failed check's log file and returns:
// 1) a concise 1-line summary of the exact failing sub-tests/errors, and
// 2) a focused excerpt centered around the failure blocks (not just trailing passing output).
func extractCheckFailureDetails(path string) (summary, excerpt string) {
	f, err := os.Open(path)
	if err != nil {
		return "", ""
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || info.Size() == 0 {
		return "", ""
	}
	const maxRead int64 = 96 * 1024
	if info.Size() > maxRead {
		_, _ = f.Seek(info.Size()-maxRead, io.SeekStart)
	}
	raw, err := io.ReadAll(f)
	if err != nil {
		return "", ""
	}
	lines := strings.Split(string(raw), "\n")

	var reasons []string
	seenReason := map[string]bool{}
	addReason := func(s string) {
		s = strings.TrimSpace(s)
		if s == "" || len(reasons) >= 3 {
			return
		}
		if len(s) > 110 {
			s = s[:107] + "..."
		}
		key := strings.ToLower(s)
		if seenReason[key] {
			return
		}
		seenReason[key] = true
		reasons = append(reasons, s)
	}

	var failLineIdxs []int
	for i, rawLine := range lines {
		trim := strings.TrimSpace(rawLine)
		if trim == "" {
			continue
		}
		switch {
		case strings.HasPrefix(trim, "FAILED:"):
			addReason(trim)
			failLineIdxs = append(failLineIdxs, i)
		case strings.HasPrefix(trim, "FAILED ") && strings.Contains(trim, "::"):
			addReason(trim)
			failLineIdxs = append(failLineIdxs, i)
		case strings.HasPrefix(trim, "--- FAIL:"):
			addReason(trim)
			failLineIdxs = append(failLineIdxs, i)
		case strings.HasPrefix(trim, "FAIL  ") || strings.HasPrefix(trim, "FAIL\t"):
			if len(failLineIdxs) < 12 {
				failLineIdxs = append(failLineIdxs, i)
			}
		case strings.Contains(trim, "AssertionError") || strings.Contains(trim, "gh issue list failed:") ||
			strings.Contains(trim, "command not found") || strings.Contains(trim, "label check FAILED"):
			addReason(trim)
			failLineIdxs = append(failLineIdxs, i)
		}
	}
	if len(reasons) == 0 {
		for _, idx := range failLineIdxs {
			addReason(lines[idx])
		}
	}
	summary = strings.Join(reasons, " · ")

	if len(failLineIdxs) > 0 {
		var blocks []string
		used := map[int]bool{}
		totalLen := 0
		for _, idx := range failLineIdxs {
			if totalLen >= 1800 {
				break
			}
			start := idx - 2
			if start < 0 {
				start = 0
			}
			end := idx + 4
			if end >= len(lines) {
				end = len(lines) - 1
			}
			var chunk []string
			for j := start; j <= end; j++ {
				if used[j] {
					continue
				}
				used[j] = true
				chunk = append(chunk, lines[j])
			}
			if len(chunk) > 0 {
				block := strings.TrimSpace(strings.Join(chunk, "\n"))
				if block != "" {
					blocks = append(blocks, block)
					totalLen += len(block)
				}
			}
		}
		excerpt = strings.Join(blocks, "\n---\n")
		if len(excerpt) > 2000 {
			excerpt = excerpt[:1997] + "..."
		}
	} else {
		excerpt = readFileTail(path, 1800)
	}
	return summary, excerpt
}

func parseVerificationLines(segment string, upsert func(VerifyCheckItem)) {
	for _, rawLine := range strings.Split(segment, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" {
			continue
		}
		if m := checkAllResultRe.FindStringSubmatch(line); len(m) == 4 {
			st := "pass"
			if m[1] == "FAIL" {
				st = "fail"
			}
			dur, _ := strconv.Atoi(m[3])
			upsert(VerifyCheckItem{Name: strings.TrimSpace(m[2]), Status: st, DurationSec: dur})
			continue
		}
		if m := goTestLineRe.FindStringSubmatch(line); len(m) == 4 {
			st := "pass"
			if m[1] == "FAIL" {
				st = "fail"
			}
			durF, _ := strconv.ParseFloat(m[3], 64)
			upsert(VerifyCheckItem{Name: m[2], Status: st, DurationSec: int(durF)})
			continue
		}
		if m := goPkgLineRe.FindStringSubmatch(line); len(m) == 4 {
			st := "pass"
			if m[1] == "FAIL" {
				st = "fail"
			}
			durF, _ := strconv.ParseFloat(m[3], 64)
			upsert(VerifyCheckItem{Name: m[2], Status: st, DurationSec: int(durF)})
		}
	}
}

func normalizeCheckKey(s string) string {
	s = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(s)), ".log")
	return strings.Trim(nonAlnumRe.ReplaceAllString(s, "_"), "_")
}

func prettifyVerifyLogName(fileName string) string {
	base := strings.TrimSuffix(fileName, ".log")
	base = strings.Trim(base, "_")
	parts := strings.FieldsFunc(base, func(r rune) bool { return r == '_' })
	return strings.Join(parts, " ")
}

func readFileTail(path string, maxBytes int64) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || info.Size() == 0 {
		return ""
	}
	var offset int64
	trimmed := false
	if info.Size() > maxBytes {
		offset = info.Size() - maxBytes
		trimmed = true
	}
	if _, err := f.Seek(offset, 0); err != nil {
		return ""
	}
	buf, err := io.ReadAll(f)
	if err != nil {
		return ""
	}
	txt := strings.TrimSpace(string(buf))
	if trimmed && txt != "" {
		if nl := strings.IndexByte(txt, '\n'); nl >= 0 && nl < 200 {
			txt = txt[nl+1:]
		}
		txt = "...[earlier output trimmed]\n" + txt
	}
	return txt
}

func detectCheckLogFailure(path string) bool {
	tail := readFileTail(path, 3*1024)
	if tail == "" {
		return false
	}
	for _, needle := range []string{
		"SOME CHECKS FAILED",
		"command not found",
		"FAILED (",
		"=== FAIL",
		"FAIL\t",
		"Error: ",
		"AssertionError",
		"Traceback (most recent call last):",
		"exit status ",
	} {
		if strings.Contains(tail, needle) {
			return true
		}
	}
	// Check summary line like "1 failed, 12 passed" or "Tests  1 failed"
	low := strings.ToLower(tail)
	if strings.Contains(low, " failed in ") || strings.Contains(low, " failed, ") {
		return true
	}
	return false
}

func extractLatestSubCommand(tail string) string {
	var last string
	for _, line := range strings.Split(tail, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "=== ") && !strings.HasPrefix(line, "=== [") {
			cand := strings.TrimSpace(strings.TrimPrefix(line, "=== "))
			if cand != "" && !strings.HasPrefix(cand, "FAIL") && !strings.HasPrefix(cand, "PASS") {
				last = cand
			}
		}
	}
	return compactCommandLine(last)
}

func extractLatestPercentage(tail string) string {
	matches := pytestPctRe.FindAllStringSubmatch(tail, -1)
	if len(matches) == 0 {
		return ""
	}
	return matches[len(matches)-1][1]
}

func compactCommandLine(cmd string) string {
	cmd = strings.TrimSpace(cmd)
	if cmd == "" {
		return ""
	}
	// Strip verbose uv dependency flags so the human sees the actual test runner & target cleanly.
	if idx := strings.LastIndex(cmd, " pytest "); idx >= 0 {
		return strings.TrimSpace(cmd[idx+1:])
	}
	if idx := strings.LastIndex(cmd, "/bin/pytest "); idx >= 0 {
		return "pytest " + strings.TrimSpace(cmd[idx+len("/bin/pytest "):])
	}
	if idx := strings.LastIndex(cmd, " vitest "); idx >= 0 {
		return strings.TrimSpace(cmd[idx+1:])
	}
	if len(cmd) > 140 {
		return cmd[:137] + "..."
	}
	return cmd
}

func isProcessAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	return syscall.Kill(pid, 0) == nil
}

func discoverActiveCheckAllDir(ctx context.Context, wtPath string) (string, int) {
	resolvedWT, err := filepath.EvalSymlinks(wtPath)
	if err != nil {
		resolvedWT = wtPath
	}
	matches, err := filepath.Glob(filepath.Join(os.TempDir(), "check-all.*"))
	if err != nil || len(matches) == 0 {
		return "", 0
	}
	// Check newest temp dirs first.
	sort.Slice(matches, func(i, j int) bool {
		ii, errI := os.Stat(matches[i])
		ij, errJ := os.Stat(matches[j])
		if errI != nil || errJ != nil {
			return matches[i] > matches[j]
		}
		return ii.ModTime().After(ij.ModTime())
	})
	for _, dir := range matches {
		rawPID, err := os.ReadFile(filepath.Join(dir, "owner.pid"))
		if err != nil {
			continue
		}
		pid, err := strconv.Atoi(strings.TrimSpace(string(rawPID)))
		if err != nil || !isProcessAlive(pid) {
			continue
		}
		cwd := getProcessCWD(ctx, pid)
		if cwd == "" {
			continue
		}
		if resolvedCWD, err := filepath.EvalSymlinks(cwd); err == nil {
			cwd = resolvedCWD
		}
		if cwd == resolvedWT || strings.HasPrefix(cwd, resolvedWT+string(os.PathSeparator)) {
			return dir, pid
		}
	}
	return "", 0
}

func resolveSysBin(name string, fallbacks ...string) string {
	if p, err := exec.LookPath(name); err == nil && p != "" {
		return p
	}
	for _, cand := range fallbacks {
		if info, err := os.Stat(cand); err == nil && !info.IsDir() {
			return cand
		}
	}
	return name
}

func getProcessCWD(ctx context.Context, pid int) string {
	lCtx, cancel := context.WithTimeout(ctx, 1200*time.Millisecond)
	defer cancel()
	lsofBin := resolveSysBin("lsof", "/usr/sbin/lsof", "/usr/bin/lsof")
	out, err := exec.CommandContext(lCtx, lsofBin, "-a", "-p", strconv.Itoa(pid), "-d", "cwd", "-Fn").Output()
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(out), "\n") {
		if strings.HasPrefix(line, "n/") {
			return strings.TrimSpace(line[1:])
		}
	}
	return ""
}

func inspectDescendantProcess(ctx context.Context, rootPID int) (string, int) {
	pCtx, cancel := context.WithTimeout(ctx, 1200*time.Millisecond)
	defer cancel()
	psBin := resolveSysBin("ps", "/bin/ps", "/usr/bin/ps")
	out, err := exec.CommandContext(pCtx, psBin, "-eo", "pid=,ppid=,etime=,command=").Output()
	if err != nil {
		return "", 0
	}
	type procRow struct {
		pid   int
		ppid  int
		etime string
		cmd   string
	}
	byPID := map[int]procRow{}
	children := map[int][]int{}
	for _, rawLine := range strings.Split(string(out), "\n") {
		fields := strings.Fields(rawLine)
		if len(fields) < 4 {
			continue
		}
		pid, err1 := strconv.Atoi(fields[0])
		ppid, err2 := strconv.Atoi(fields[1])
		if err1 != nil || err2 != nil {
			continue
		}
		row := procRow{
			pid:   pid,
			ppid:  ppid,
			etime: fields[2],
			cmd:   strings.Join(fields[3:], " "),
		}
		byPID[pid] = row
		children[ppid] = append(children[ppid], pid)
	}
	rootRow, ok := byPID[rootPID]
	if !ok {
		return "", 0
	}
	rootElapsed := parsePsElapsed(rootRow.etime)
	// BFS to find the deepest meaningful active descendant command (ignoring Python multiprocessing helpers).
	queue := []int{rootPID}
	deepest := rootRow
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		if row, exists := byPID[cur]; exists {
			if !strings.Contains(row.cmd, "multiprocessing.resource_tracker") &&
				!strings.Contains(row.cmd, "multiprocessing.spawn") {
				deepest = row
			}
		}
		for _, ch := range children[cur] {
			queue = append(queue, ch)
		}
	}
	return deepest.cmd, rootElapsed
}

func parsePsElapsed(etime string) int {
	// Formats: MM:SS, HH:MM:SS, DD-HH:MM:SS
	etime = strings.TrimSpace(etime)
	if etime == "" {
		return 0
	}
	days := 0
	if dash := strings.IndexByte(etime, '-'); dash >= 0 {
		days, _ = strconv.Atoi(etime[:dash])
		etime = etime[dash+1:]
	}
	parts := strings.Split(etime, ":")
	switch len(parts) {
	case 2:
		m, _ := strconv.Atoi(parts[0])
		s, _ := strconv.Atoi(parts[1])
		return days*86400 + m*60 + s
	case 3:
		h, _ := strconv.Atoi(parts[0])
		m, _ := strconv.Atoi(parts[1])
		s, _ := strconv.Atoi(parts[2])
		return days*86400 + h*3600 + m*60 + s
	default:
		return 0
	}
}
