package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadHostConfig(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	yamlData := `
listen_addr: "127.0.0.1:9443"
state_db_path: "/tmp/df.db"
audit_log_path: "/tmp/audit.jsonl"
engineers:
  - tailscale_login: "eng1@example.invalid"
    uid: 1001
    username: "eng-one"
    role: "admin"
  - tailscale_login: "eng2@example.invalid"
    uid: 1002
    username: "eng-two"
    role: "engineer"
limits:
  max_parallel_per_user: 3
  max_parallel_host: 8
  disk_warn_gb: 20
`
	if err := os.WriteFile(path, []byte(yamlData), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadHostConfig(path)
	if err != nil {
		t.Fatalf("LoadHostConfig failed: %v", err)
	}
	if cfg.ListenAddr != "127.0.0.1:9443" {
		t.Fatalf("unexpected listen_addr: %s", cfg.ListenAddr)
	}
	if len(cfg.Engineers) != 2 {
		t.Fatalf("expected 2 engineers, got %d", len(cfg.Engineers))
	}
	if got := cfg.Engineers[0].EffectiveBrokerSocket(); got != "/run/user/1001/darkfactory/broker.sock" {
		t.Fatalf("unexpected broker socket: %s", got)
	}
	if cfg.Limits.MaxAutoFailoversPerHr != 2 {
		t.Fatalf("expected default max_auto_failovers_per_hour=2, got %d", cfg.Limits.MaxAutoFailoversPerHr)
	}
}

func TestLoadHostConfigRejectsDuplicateUID(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "bad.yaml")
	yamlData := `
state_db_path: "/tmp/df.db"
engineers:
  - tailscale_login: "a@example.invalid"
    uid: 1001
    username: "eng-a"
  - tailscale_login: "b@example.invalid"
    uid: 1001
    username: "eng-b"
`
	if err := os.WriteFile(path, []byte(yamlData), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadHostConfig(path); err == nil {
		t.Fatal("expected duplicate UID validation error")
	}
}

func TestLoadPipelineConfig(t *testing.T) {
	dir := t.TempDir()
	// Fallback when .darkfactory/pipeline.yaml does not exist.
	def, err := LoadPipelineConfig(dir, "org/billing-api")
	if err != nil {
		t.Fatalf("default pipeline config failed: %v", err)
	}
	if def.Service != "billing-api" || !def.Models.IsAutoFailoverEnabled() {
		t.Fatalf("unexpected default pipeline config: %+v", def)
	}

	// Explicit pipeline.yaml.
	dfDir := filepath.Join(dir, ".darkfactory")
	if err := os.MkdirAll(dfDir, 0o755); err != nil {
		t.Fatal(err)
	}
	content := `
version: 1
service: payments-api
worktree:
  default_base_branch: main
  linked_repos:
    - repo: org/shared-protos
      branch_strategy: match_or_default
compose:
  file: docker-compose.dev.yml
  preview_port_env: DF_PORT_0
  healthcheck_url: "http://127.0.0.1:${DF_PORT_0}/healthz"
  startup_timeout: 45s
models:
  default: gemini-ultra
  cross_vendor_review: true
guardrails:
  require_approval_patterns:
    - "prisma migrate"
`
	if err := os.WriteFile(filepath.Join(dfDir, "pipeline.yaml"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	loaded, err := LoadPipelineConfig(dir, "org/payments-api")
	if err != nil {
		t.Fatalf("LoadPipelineConfig failed: %v", err)
	}
	if loaded.Service != "payments-api" || loaded.Models.Default != "gemini-ultra" || len(loaded.Worktree.LinkedRepos) != 1 {
		t.Fatalf("unexpected loaded pipeline config: %+v", loaded)
	}
	if loaded.Compose.StartupDuration().Seconds() != 45 {
		t.Fatalf("unexpected startup duration: %v", loaded.Compose.StartupDuration())
	}
}

func TestScaffoldRepoIdempotentAndPreservesExistingMCP(t *testing.T) {
	dir := t.TempDir()
	// Pre-populate an unrelated MCP server to verify merge preservation.
	if err := os.WriteFile(filepath.Join(dir, ".mcp.json"), []byte(`{"mcpServers":{"existing":{"command":"foo"}}}`), 0o644); err != nil {
		t.Fatal(err)
	}

	res, err := ScaffoldRepo(ScaffoldOptions{
		Dir:           dir,
		ServiceName:   "billing-api",
		BaseBranch:    "main",
		DefaultRunner: "claude-max",
		ComposeFile:   "docker-compose.dev.yml",
	})
	if err != nil {
		t.Fatalf("ScaffoldRepo failed: %v", err)
	}
	if len(res.Created) != 3 {
		t.Fatalf("expected 3 created files, got %+v", res)
	}

	loaded, err := LoadPipelineConfig(dir, "org/billing-api")
	if err != nil {
		t.Fatalf("LoadPipelineConfig after scaffold failed: %v", err)
	}
	if loaded.Service != "billing-api" || loaded.Compose.File != "docker-compose.dev.yml" {
		t.Fatalf("unexpected scaffolded pipeline: %+v", loaded)
	}

	mcpRaw, err := os.ReadFile(filepath.Join(dir, ".mcp.json"))
	if err != nil {
		t.Fatal(err)
	}
	if string(mcpRaw) == "" || !containsAll(string(mcpRaw), `"existing"`, `"darkfactory-tasks"`, `"mcp-tasks"`) {
		t.Fatalf("expected merged .mcp.json, got %s", string(mcpRaw))
	}

	// Second run without --force skips all 3 files cleanly.
	res2, err := ScaffoldRepo(ScaffoldOptions{Dir: dir, ServiceName: "billing-api"})
	if err != nil {
		t.Fatalf("second ScaffoldRepo failed: %v", err)
	}
	if len(res2.Created) != 0 || len(res2.Skipped) != 3 {
		t.Fatalf("expected 0 created & 3 skipped on rerun, got %+v", res2)
	}
}

func containsAll(haystack string, needles ...string) bool {
	for _, n := range needles {
		found := false
		for i := 0; i+len(n) <= len(haystack); i++ {
			if haystack[i:i+len(n)] == n {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}
