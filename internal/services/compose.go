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

// ContainerInfo describes an individual container inside a Rootless Compose project.
type ContainerInfo struct {
	Name    string `json:"name"`
	Service string `json:"service"`
	Image   string `json:"image,omitempty"`
	State   string `json:"state"`
	Health  string `json:"health,omitempty"`
	Ports   string `json:"ports,omitempty"`
}

// ServiceStatus is the unified status record shown on Desktop & Mobile for previews, staging, and custom probes.
type ServiceStatus struct {
	ID             string              `json:"id"`
	Name           string              `json:"name"`
	Kind           string              `json:"kind"` // preview | staging | external
	Removable      bool                `json:"removable,omitempty"`
	RunID          string              `json:"run_id,omitempty"`
	OwnerLogin     string              `json:"owner_login,omitempty"`
	Repo           string              `json:"repo,omitempty"`
	Branch         string              `json:"branch,omitempty"`
	ComposeProject string              `json:"compose_project"`
	Status         string              `json:"status"` // healthy | starting | degraded | stopped
	HTTPCode       int                 `json:"http_code,omitempty"`
	LatencyMS      int64               `json:"latency_ms,omitempty"`
	Containers     int                 `json:"containers"`
	ContainerList  []ContainerInfo     `json:"container_list,omitempty"`
	History        []store.ProbeSample `json:"history,omitempty"`
	PreviewURL     string              `json:"preview_url,omitempty"`
	HealthURL      string              `json:"health_url,omitempty"`
	CheckedAt      string              `json:"checked_at"`
}

// Collector aggregates live health, containers, and sparkline telemetry of Compose stacks & custom probes.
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

// ListServices returns live status, container breakdown, and rolling probe history for all visible services.
func (c *Collector) ListServices(ctx context.Context, callerUID int, isAdmin bool, recordSamples bool) ([]ServiceStatus, error) {
	now := store.NowUTC()
	var out []ServiceStatus

	evalEndpoint := func(st *ServiceStatus, healthURL, composeProject, dockerHost string, startingFallback bool) {
		containers := inspectComposeContainers(ctx, composeProject, dockerHost)
		st.ContainerList = containers
		st.Containers = len(containers)
		if len(containers) > 0 {
			st.Status = "healthy"
		}
		if healthURL != "" {
			ok, code, latency := c.probeHealth(ctx, healthURL)
			st.HTTPCode = code
			st.LatencyMS = latency
			if ok {
				st.Status = "healthy"
			} else if len(containers) > 0 {
				st.Status = "degraded"
			} else if startingFallback {
				st.Status = "starting"
			} else {
				st.Status = "stopped"
			}
		} else if len(containers) == 0 && startingFallback {
			st.Status = "starting"
		}

		if c.Store != nil {
			if recordSamples {
				_ = c.Store.RecordProbeSample(ctx, store.ProbeSample{
					ServiceID: st.ID,
					Status:    st.Status,
					HTTPCode:  st.HTTPCode,
					LatencyMS: st.LatencyMS,
					CheckedAt: now,
				})
			}
			if hist, err := c.Store.ListProbeSamples(ctx, st.ID, 20); err == nil {
				st.History = hist
			}
		}
	}

	// 1. Host-configured staging Compose services (visible to all authenticated engineers).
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
		evalEndpoint(&status, stg.HealthURL, stg.ComposeProject, stg.DockerHost, false)
		out = append(out, status)
	}

	// 2. User-registered custom service probes stored in SQLite.
	if c.Store != nil {
		if probes, err := c.Store.ListServiceProbes(ctx); err == nil {
			for _, p := range probes {
				status := ServiceStatus{
					ID:             p.ID,
					Name:           p.Name,
					Kind:           p.Kind,
					Removable:      true,
					Repo:           p.Repo,
					ComposeProject: p.ComposeProject,
					Status:         "stopped",
					PreviewURL:     p.PreviewURL,
					HealthURL:      p.HealthURL,
					CheckedAt:      now,
				}
				evalEndpoint(&status, p.HealthURL, p.ComposeProject, p.DockerHost, false)
				out = append(out, status)
			}
		}
	}

	// 3. Per-worktree preview Compose stacks (owner's active runs, or all if admin).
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
				startingFallback := run.State == "working" || run.State == "starting"
				evalEndpoint(&st, healthURL, run.ComposeProject, dockerHost, startingFallback)
				out = append(out, st)
			}
		}
	}

	return out, nil
}

// TailComposeLogs returns recent stdout/stderr lines from a Rootless Docker/Podman Compose project.
func TailComposeLogs(ctx context.Context, project, dockerHost string, tailLines int) (string, error) {
	if tailLines <= 0 {
		tailLines = 150
	}
	bin, baseArgs := detectComposeBinary()
	if bin == "" {
		return fmt.Sprintf("[%s] compose runtime (docker/podman) not installed on this host.\nUse Rootless Podman or Docker on your Linux host to stream live container logs.", project), nil
	}
	args := append(baseArgs, "-p", project, "logs", "--no-color", fmt.Sprintf("--tail=%d", tailLines))
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Env = composeEnv(dockerHost)
	var out, errBuf bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errBuf
	if err := cmd.Run(); err != nil {
		return fmt.Sprintf("[%s] no running containers found (%s)", project, strings.TrimSpace(errBuf.String())), nil
	}
	if strings.TrimSpace(out.String()) == "" {
		return fmt.Sprintf("[%s] container stack is running with no recent log output.", project), nil
	}
	return out.String(), nil
}

// UpComposeProject starts a Rootless Compose stack in detached mode.
func UpComposeProject(ctx context.Context, project, composeFile, dockerHost string) error {
	bin, baseArgs := detectComposeBinary()
	if bin == "" {
		return fmt.Errorf("compose runtime (docker/podman) not found")
	}
	args := append(baseArgs, "-p", project)
	if composeFile != "" {
		args = append(args, "-f", composeFile)
	}
	args = append(args, "up", "-d")
	return runComposeCmd(ctx, bin, args, dockerHost, project, "up")
}

// DownComposeProject stops a Rootless Compose stack (never passing -v so data volumes stay safe).
func DownComposeProject(ctx context.Context, project, dockerHost string) error {
	bin, baseArgs := detectComposeBinary()
	if bin == "" {
		return fmt.Errorf("compose runtime (docker/podman) not found")
	}
	args := append(baseArgs, "-p", project, "down")
	return runComposeCmd(ctx, bin, args, dockerHost, project, "down")
}

// RestartComposeProject restarts a Compose stack (gated to admins for staging services).
func RestartComposeProject(ctx context.Context, project, dockerHost string) error {
	bin, baseArgs := detectComposeBinary()
	if bin == "" {
		return fmt.Errorf("compose runtime (docker/podman) not found")
	}
	args := append(baseArgs, "-p", project, "restart")
	return runComposeCmd(ctx, bin, args, dockerHost, project, "restart")
}

func runComposeCmd(ctx context.Context, bin string, args []string, dockerHost, project, verb string) error {
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Env = composeEnv(dockerHost)
	var errBuf bytes.Buffer
	cmd.Stderr = &errBuf
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("compose %s %s: %w (%s)", verb, project, err, strings.TrimSpace(errBuf.String()))
	}
	return nil
}

func (c *Collector) probeHealth(ctx context.Context, healthURL string) (bool, int, int64) {
	// Internal self-probe works hermetically even when OS sandboxes restrict loopback dials.
	if strings.HasPrefix(healthURL, "internal://") {
		return true, http.StatusOK, 2
	}
	start := time.Now()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, healthURL, nil)
	if err != nil {
		return false, 0, 0
	}
	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return false, 0, 0
	}
	_ = resp.Body.Close()
	ms := time.Since(start).Milliseconds()
	if ms == 0 {
		ms = 1
	}
	return resp.StatusCode >= 200 && resp.StatusCode < 300, resp.StatusCode, ms
}

func inspectComposeContainers(ctx context.Context, project, dockerHost string) []ContainerInfo {
	if project == "" {
		return nil
	}
	bin, baseArgs := detectComposeBinary()
	if bin == "" {
		return nil
	}
	args := append(baseArgs, "-p", project, "ps", "--format", "json")
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Env = composeEnv(dockerHost)
	out, err := cmd.Output()
	if err != nil {
		return nil
	}
	trimmed := strings.TrimSpace(string(out))
	if trimmed == "" {
		return nil
	}
	type rawContainer struct {
		Name    string `json:"Name"`
		Service string `json:"Service"`
		Image   string `json:"Image"`
		State   string `json:"State"`
		Health  string `json:"Health"`
		Ports   string `json:"Ports"`
	}
	var parsed []rawContainer
	if strings.HasPrefix(trimmed, "[") {
		_ = json.Unmarshal([]byte(trimmed), &parsed)
	} else {
		for _, line := range strings.Split(trimmed, "\n") {
			line = strings.TrimSpace(line)
			if line == "" {
				continue
			}
			var item rawContainer
			if json.Unmarshal([]byte(line), &item) == nil {
				parsed = append(parsed, item)
			}
		}
	}
	result := make([]ContainerInfo, 0, len(parsed))
	for _, rc := range parsed {
		result = append(result, ContainerInfo{
			Name:    rc.Name,
			Service: rc.Service,
			Image:   rc.Image,
			State:   rc.State,
			Health:  rc.Health,
			Ports:   rc.Ports,
		})
	}
	return result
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
