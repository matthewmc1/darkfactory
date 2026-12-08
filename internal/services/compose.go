package services

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/matthewmc1/darkfactory/internal/config"
	"github.com/matthewmc1/darkfactory/internal/store"
)

// ServiceStatus is the unified status card shown on mobile & desktop for both preview and staging Compose stacks.
type ServiceStatus struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	Kind           string `json:"kind"` // preview | staging
	RunID          string `json:"run_id,omitempty"`
	OwnerLogin     string `json:"owner_login,omitempty"`
	Repo           string `json:"repo,omitempty"`
	Branch         string `json:"branch,omitempty"`
	ComposeProject string `json:"compose_project"`
	Status         string `json:"status"` // healthy | starting | degraded | stopped
	LatencyMS      int64  `json:"latency_ms,omitempty"`
	Containers     int    `json:"containers"`
	PreviewURL     string `json:"preview_url,omitempty"`
	HealthURL      string `json:"health_url,omitempty"`
	CheckedAt      string `json:"checked_at"`
}

// Collector aggregates live health of Rootless Docker Compose preview stacks and host staging services.
type Collector struct {
	Store           *store.Store
	StagingServices []config.StagingServiceConfig
	HTTPClient      *http.Client
}

// NewCollector creates a Compose service health & log collector.
func NewCollector(st *store.Store, staging []config.StagingServiceConfig) *Collector {
	return &Collector{
		Store:           st,
		StagingServices: staging,
		HTTPClient:      &http.Client{Timeout: 2 * time.Second},
	}
}

// ListServices returns live status for shared staging services + active preview stacks visible to the caller.
func (c *Collector) ListServices(ctx context.Context, callerUID int, isAdmin bool) ([]ServiceStatus, error) {
	now := store.NowUTC()
	var out []ServiceStatus

	// 1. Shared staging Compose services (visible to all authenticated engineers).
	for _, stg := range c.StagingServices {
		status := ServiceStatus{
			ID:             stg.ID,
			Name:           stg.Name,
			Kind:           "staging",
			ComposeProject: stg.ComposeProject,
			Status:         "stopped",
			PreviewURL:     stg.PreviewURL,
			HealthURL:      stg.HealthURL,
			CheckedAt:      now,
		}
		if containers := inspectComposeContainers(ctx, stg.ComposeProject, stg.DockerHost); containers > 0 {
			status.Containers = containers
			status.Status = "healthy"
		}
		if stg.HealthURL != "" {
			ok, latency := c.probeHealth(ctx, stg.HealthURL)
			status.LatencyMS = latency
			if ok {
				status.Status = "healthy"
			} else if status.Containers > 0 {
				status.Status = "degraded"
			}
		}
		out = append(out, status)
	}

	// 2. Per-worktree preview Compose stacks (owner's active runs, or all if admin).
	if c.Store != nil {
		runs, err := c.Store.ListAllActiveRuns(ctx)
		if err == nil {
			for _, run := range runs {
				if !isAdmin && run.OwnerUID != callerUID {
					continue
				}
				healthURL := fmt.Sprintf("http://127.0.0.1:%d/healthz", run.PortBase)
				st := ServiceStatus{
					ID:             "preview-" + run.ID,
					Name:           fmt.Sprintf("%s (%s)", run.Repo, run.Branch),
					Kind:           "preview",
					RunID:          run.ID,
					OwnerLogin:     run.OwnerLogin,
					Repo:           run.Repo,
					Branch:         run.Branch,
					ComposeProject: run.ComposeProject,
					Status:         "starting",
					PreviewURL:     run.PreviewURL,
					HealthURL:      healthURL,
					CheckedAt:      now,
				}
				dockerHost := fmt.Sprintf("unix:///run/user/%d/docker.sock", run.OwnerUID)
				if containers := inspectComposeContainers(ctx, run.ComposeProject, dockerHost); containers > 0 {
					st.Containers = containers
					st.Status = "healthy"
				}
				if ok, latency := c.probeHealth(ctx, healthURL); ok {
					st.Status = "healthy"
					st.LatencyMS = latency
				} else if st.Containers == 0 {
					if run.State == "working" || run.State == "starting" {
						st.Status = "starting"
					} else {
						st.Status = "stopped"
					}
				} else {
					st.Status = "degraded"
				}
				out = append(out, st)
			}
		}
	}

	return out, nil
}

// TailComposeLogs returns recent stdout/stderr lines from a Rootless Docker/Podman Compose project.
func TailComposeLogs(ctx context.Context, project, dockerHost string, tailLines int) (string, error) {
	if tailLines <= 0 {
		tailLines = 100
	}
	bin, baseArgs := detectComposeBinary()
	if bin == "" {
		return "compose runtime (docker/podman) not installed on this host", nil
	}
	args := append(baseArgs, "-p", project, "logs", "--no-color", fmt.Sprintf("--tail=%d", tailLines))
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Env = composeEnv(dockerHost)
	var out, errBuf bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errBuf
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("compose logs %s: %w (%s)", project, err, strings.TrimSpace(errBuf.String()))
	}
	return out.String(), nil
}

// RestartComposeProject restarts a Compose stack (invoked only after human approval for staging services).
func RestartComposeProject(ctx context.Context, project, dockerHost string) error {
	bin, baseArgs := detectComposeBinary()
	if bin == "" {
		return fmt.Errorf("compose runtime (docker/podman) not found")
	}
	args := append(baseArgs, "-p", project, "restart")
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Env = composeEnv(dockerHost)
	var errBuf bytes.Buffer
	cmd.Stderr = &errBuf
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("compose restart %s: %w (%s)", project, err, strings.TrimSpace(errBuf.String()))
	}
	return nil
}

func (c *Collector) probeHealth(ctx context.Context, healthURL string) (bool, int64) {
	start := time.Now()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, healthURL, nil)
	if err != nil {
		return false, 0
	}
	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return false, 0
	}
	_ = resp.Body.Close()
	return resp.StatusCode >= 200 && resp.StatusCode < 300, time.Since(start).Milliseconds()
}

func inspectComposeContainers(ctx context.Context, project, dockerHost string) int {
	if project == "" {
		return 0
	}
	bin, baseArgs := detectComposeBinary()
	if bin == "" {
		return 0
	}
	args := append(baseArgs, "-p", project, "ps", "--format", "json")
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Env = composeEnv(dockerHost)
	out, err := cmd.Output()
	if err != nil {
		return 0
	}
	trimmed := strings.TrimSpace(string(out))
	if trimmed == "" {
		return 0
	}
	if strings.HasPrefix(trimmed, "[") {
		var arr []json.RawMessage
		if json.Unmarshal([]byte(trimmed), &arr) == nil {
			return len(arr)
		}
	}
	// docker compose v2 emits NDJSON lines.
	count := 0
	for _, line := range strings.Split(trimmed, "\n") {
		if strings.TrimSpace(line) != "" {
			count++
		}
	}
	return count
}

func detectComposeBinary() (string, []string) {
	if p, err := exec.LookPath("docker"); err == nil {
		return p, []string{"compose"}
	}
	if p, err := exec.LookPath("podman"); err == nil {
		return p, []string{"compose"}
	}
	return "", nil
}

func composeEnv(dockerHost string) []string {
	env := os.Environ()
	if dockerHost != "" {
		env = append(env, "DOCKER_HOST="+dockerHost)
	}
	return env
}
