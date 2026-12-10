package tasks

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"time"
)

// MCPBackend abstracts direct local Engine calls (tests/dev) vs authenticated dfd-user Unix socket RPC.
type MCPBackend interface {
	ListReady(ctx context.Context, repo string, labels []string) ([]Task, error)
	Get(ctx context.Context, taskID string) (Task, error)
	Claim(ctx context.Context, taskID string, leaseTTL time.Duration, branch string) (Task, error)
	Heartbeat(ctx context.Context, taskID, progressNote, stage string) (Task, error)
	Transition(ctx context.Context, taskID string, req TransitionReq) (Task, error)
	CreateSubtask(ctx context.Context, req CreateTaskReq) (Task, error)
	Release(ctx context.Context, taskID, reason string, needsHuman bool) (Task, error)
}

// LocalMCPBackend binds a verified Caller directly to an Engine instance.
type LocalMCPBackend struct {
	Engine *Engine
	Caller Caller
}

func (b *LocalMCPBackend) ListReady(ctx context.Context, repo string, labels []string) ([]Task, error) {
	return b.Engine.ListReadyTasks(ctx, repo, labels)
}
func (b *LocalMCPBackend) Get(ctx context.Context, taskID string) (Task, error) {
	return b.Engine.GetTask(ctx, taskID)
}
func (b *LocalMCPBackend) Claim(ctx context.Context, taskID string, leaseTTL time.Duration, branch string) (Task, error) {
	return b.Engine.ClaimTask(ctx, b.Caller, taskID, leaseTTL, branch)
}
func (b *LocalMCPBackend) Heartbeat(ctx context.Context, taskID, progressNote, stage string) (Task, error) {
	return b.Engine.Heartbeat(ctx, b.Caller, taskID, progressNote, stage)
}
func (b *LocalMCPBackend) Transition(ctx context.Context, taskID string, req TransitionReq) (Task, error) {
	return b.Engine.Transition(ctx, b.Caller, taskID, req)
}
func (b *LocalMCPBackend) CreateSubtask(ctx context.Context, req CreateTaskReq) (Task, error) {
	return b.Engine.CreateTask(ctx, b.Caller, req)
}
func (b *LocalMCPBackend) Release(ctx context.Context, taskID, reason string, needsHuman bool) (Task, error) {
	return b.Engine.ReleaseTask(ctx, b.Caller, taskID, reason, needsHuman)
}

// ArchitectureContextProvider is optionally implemented by MCPBackend to expose project
// direction, design standards, guardrail profiles, and accepted ADRs to autonomous agents.
type ArchitectureContextProvider interface {
	GetArchitectureContext(ctx context.Context, repo string) (map[string]any, error)
}

func (b *LocalMCPBackend) GetArchitectureContext(ctx context.Context, repo string) (map[string]any, error) {
	out := map[string]any{
		"repo": repo,
	}
	if b.Engine == nil || b.Engine.store == nil {
		return out, nil
	}
	if proj, err := b.Engine.store.GetRepoByName(ctx, repo); err == nil {
		out["display_name"] = proj.DisplayName
		out["github_repo"] = proj.GitHubRepo
		out["blueprint"] = proj.Blueprint
		out["guardrail_profile"] = proj.GuardrailProfile
		out["preferred_backend"] = proj.PreferredBackend
		out["direction_markdown"] = proj.DirectionMarkdown
		out["design_standards"] = proj.DesignStandards
		out["rollout_stages"] = proj.RolloutStages
	}
	adrs, _ := b.Engine.store.ListADRs(ctx, repo)
	out["adrs"] = adrs
	return out, nil
}

type jsonRPCRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type jsonRPCResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Result  any             `json:"result,omitempty"`
	Error   *jsonRPCError   `json:"error,omitempty"`
}

type jsonRPCError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data,omitempty"`
}

// MCPServer serves the darkfactory-tasks Model Context Protocol over line-delimited stdio JSON-RPC 2.0.
type MCPServer struct {
	backend MCPBackend
}

// NewMCPServer constructs a stdio MCP server backed by an authenticated MCPBackend.
func NewMCPServer(backend MCPBackend) *MCPServer {
	return &MCPServer{backend: backend}
}

// Serve processes newline-delimited JSON-RPC 2.0 requests from in and writes responses to out.
func (s *MCPServer) Serve(ctx context.Context, in io.Reader, out io.Writer) error {
	scanner := bufio.NewScanner(in)
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	enc := json.NewEncoder(out)

	for scanner.Scan() {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		line := scanner.Bytes()
		if len(line) == 0 {
			continue
		}
		var req jsonRPCRequest
		if err := json.Unmarshal(line, &req); err != nil {
			_ = enc.Encode(jsonRPCResponse{
				JSONRPC: "2.0",
				Error:   &jsonRPCError{Code: -32700, Message: "parse error"},
			})
			continue
		}
		// Notifications have no ID and receive no response.
		if len(req.ID) == 0 || string(req.ID) == "null" {
			continue
		}
		resp := s.handleRequest(ctx, req)
		if err := enc.Encode(resp); err != nil {
			return err
		}
	}
	return scanner.Err()
}

func (s *MCPServer) handleRequest(ctx context.Context, req jsonRPCRequest) jsonRPCResponse {
	resp := jsonRPCResponse{JSONRPC: "2.0", ID: req.ID}
	switch req.Method {
	case "initialize":
		resp.Result = map[string]any{
			"protocolVersion": "2025-03-26",
			"capabilities": map[string]any{
				"tools": map[string]any{"listChanged": false},
			},
			"serverInfo": map[string]any{
				"name":    "darkfactory-tasks",
				"version": "0.6.0",
			},
		}
	case "ping":
		resp.Result = map[string]any{}
	case "tools/list":
		resp.Result = map[string]any{"tools": mcpToolDefinitions()}
	case "tools/call":
		var params struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &params); err != nil {
			resp.Error = &jsonRPCError{Code: -32602, Message: "invalid tools/call params"}
			return resp
		}
		payload, isErr := s.dispatchTool(ctx, params.Name, params.Arguments)
		rawText, _ := json.MarshalIndent(payload, "", "  ")
		resp.Result = map[string]any{
			"isError": isErr,
			"content": []map[string]any{
				{"type": "text", "text": string(rawText)},
			},
		}
	default:
		resp.Error = &jsonRPCError{Code: -32601, Message: fmt.Sprintf("method not found: %s", req.Method)}
	}
	return resp
}

func (s *MCPServer) dispatchTool(ctx context.Context, name string, rawArgs json.RawMessage) (any, bool) {
	if len(rawArgs) == 0 {
		rawArgs = []byte("{}")
	}
	switch name {
	case "tasks_list_ready":
		var args struct {
			Repo   string   `json:"repo"`
			Labels []string `json:"labels"`
		}
		if err := json.Unmarshal(rawArgs, &args); err != nil {
			return map[string]any{"error": err.Error()}, true
		}
		list, err := s.backend.ListReady(ctx, args.Repo, args.Labels)
		if err != nil {
			return map[string]any{"error": err.Error()}, true
		}
		return map[string]any{"tasks": list}, false

	case "tasks_get":
		var args struct {
			TaskID string `json:"task_id"`
		}
		if err := json.Unmarshal(rawArgs, &args); err != nil {
			return map[string]any{"error": err.Error()}, true
		}
		t, err := s.backend.Get(ctx, args.TaskID)
		if err != nil {
			return map[string]any{"error": err.Error()}, true
		}
		return t, false

	case "tasks_claim":
		var args struct {
			TaskID      string `json:"task_id"`
			LeaseTTLSec int    `json:"lease_ttl_sec"`
			Branch      string `json:"branch"`
		}
		if err := json.Unmarshal(rawArgs, &args); err != nil {
			return map[string]any{"error": err.Error()}, true
		}
		t, err := s.backend.Claim(ctx, args.TaskID, time.Duration(args.LeaseTTLSec)*time.Second, args.Branch)
		if err != nil {
			var conflict *ClaimConflict
			if errors.As(err, &conflict) {
				return conflict, true
			}
			return map[string]any{"error": err.Error()}, true
		}
		return t, false

	case "tasks_heartbeat":
		var args struct {
			TaskID       string `json:"task_id"`
			ProgressNote string `json:"progress_note"`
			Stage        string `json:"stage"`
		}
		if err := json.Unmarshal(rawArgs, &args); err != nil {
			return map[string]any{"error": err.Error()}, true
		}
		t, err := s.backend.Heartbeat(ctx, args.TaskID, args.ProgressNote, args.Stage)
		if err != nil {
			return map[string]any{"error": err.Error()}, true
		}
		return t, false

	case "tasks_transition":
		var args struct {
			TaskID       string   `json:"task_id"`
			Status       string   `json:"status"`
			LabelsAdd    []string `json:"labels_add"`
			LabelsRemove []string `json:"labels_remove"`
			Summary      string   `json:"summary"`
			Branch       string   `json:"branch"`
			PRURL        string   `json:"pr_url"`
		}
		if err := json.Unmarshal(rawArgs, &args); err != nil {
			return map[string]any{"error": err.Error()}, true
		}
		t, err := s.backend.Transition(ctx, args.TaskID, TransitionReq{
			Status:       args.Status,
			LabelsAdd:    args.LabelsAdd,
			LabelsRemove: args.LabelsRemove,
			Summary:      args.Summary,
			Branch:       args.Branch,
			PRURL:        args.PRURL,
		})
		if err != nil {
			return map[string]any{"error": err.Error()}, true
		}
		return t, false

	case "tasks_create_subtask":
		var args CreateTaskReq
		if err := json.Unmarshal(rawArgs, &args); err != nil {
			return map[string]any{"error": err.Error()}, true
		}
		t, err := s.backend.CreateSubtask(ctx, args)
		if err != nil {
			return map[string]any{"error": err.Error()}, true
		}
		return t, false

	case "tasks_release":
		var args struct {
			TaskID     string `json:"task_id"`
			Reason     string `json:"reason"`
			NeedsHuman bool   `json:"needs_human"`
		}
		if err := json.Unmarshal(rawArgs, &args); err != nil {
			return map[string]any{"error": err.Error()}, true
		}
		t, err := s.backend.Release(ctx, args.TaskID, args.Reason, args.NeedsHuman)
		if err != nil {
			return map[string]any{"error": err.Error()}, true
		}
		return t, false

	case "architecture_get_context":
		var args struct {
			Repo string `json:"repo"`
		}
		if err := json.Unmarshal(rawArgs, &args); err != nil {
			return map[string]any{"error": err.Error()}, true
		}
		if prov, ok := s.backend.(ArchitectureContextProvider); ok {
			res, err := prov.GetArchitectureContext(ctx, args.Repo)
			if err != nil {
				return map[string]any{"error": err.Error()}, true
			}
			return res, false
		}
		return map[string]any{"repo": args.Repo, "adrs": []any{}}, false

	default:
		return map[string]any{"error": fmt.Sprintf("unknown tool: %s", name)}, true
	}
}

func mcpToolDefinitions() []map[string]any {
	return []map[string]any{
		{
			"name":        "tasks_list_ready",
			"description": "List unclaimed planned tasks whose dependencies are complete and whose file/module scopes do not overlap active locks.",
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"repo":   map[string]any{"type": "string"},
					"labels": map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
				},
			},
		},
		{
			"name":        "tasks_get",
			"description": "Fetch full spec, dependencies, labels, and active scope locks for a task.",
			"inputSchema": map[string]any{
				"type":       "object",
				"required":   []string{"task_id"},
				"properties": map[string]any{"task_id": map[string]any{"type": "string"}},
			},
		},
		{
			"name":        "tasks_claim",
			"description": "Atomically claim an unclaimed task and acquire its declared file/module scope locks across all host sessions.",
			"inputSchema": map[string]any{
				"type":     "object",
				"required": []string{"task_id"},
				"properties": map[string]any{
					"task_id":       map[string]any{"type": "string"},
					"lease_ttl_sec": map[string]any{"type": "integer"},
					"branch":        map[string]any{"type": "string"},
				},
			},
		},
		{
			"name":        "tasks_heartbeat",
			"description": "Renew the active lease on a task owned by this run and log progress or workflow stage.",
			"inputSchema": map[string]any{
				"type":     "object",
				"required": []string{"task_id"},
				"properties": map[string]any{
					"task_id":       map[string]any{"type": "string"},
					"progress_note": map[string]any{"type": "string"},
					"stage":         map[string]any{"type": "string"},
				},
			},
		},
		{
			"name":        "tasks_transition",
			"description": "Advance a task owned by this run across workflow statuses (in_progress, blocked, in_review, done, cancelled) and update labels.",
			"inputSchema": map[string]any{
				"type":     "object",
				"required": []string{"task_id", "status"},
				"properties": map[string]any{
					"task_id":       map[string]any{"type": "string"},
					"status":        map[string]any{"type": "string"},
					"labels_add":    map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
					"labels_remove": map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
					"summary":       map[string]any{"type": "string"},
					"branch":        map[string]any{"type": "string"},
					"pr_url":        map[string]any{"type": "string"},
				},
			},
		},
		{
			"name":        "tasks_create_subtask",
			"description": "Decompose an epic into an atomic child task with optional scope_paths and depends_on DAG edges.",
			"inputSchema": map[string]any{
				"type":     "object",
				"required": []string{"repo", "title", "spec_markdown"},
				"properties": map[string]any{
					"parent_id":     map[string]any{"type": "string"},
					"repo":          map[string]any{"type": "string"},
					"title":         map[string]any{"type": "string"},
					"spec_markdown": map[string]any{"type": "string"},
					"priority":      map[string]any{"type": "integer"},
					"scope_paths":   map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
					"depends_on":    map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
					"labels":        map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
				},
			},
		},
		{
			"name":        "tasks_release",
			"description": "Release ownership and scope locks on a task owned by this run, returning it to planned with a handoff reason.",
			"inputSchema": map[string]any{
				"type":     "object",
				"required": []string{"task_id", "reason"},
				"properties": map[string]any{
					"task_id":     map[string]any{"type": "string"},
					"reason":      map[string]any{"type": "string"},
					"needs_human": map[string]any{"type": "boolean"},
				},
			},
		},
		{
			"name":        "architecture_get_context",
			"description": "Retrieve the project's overall direction, consistent design standards, guardrail profile, and accepted Architecture Decision Records (ADRs).",
			"inputSchema": map[string]any{
				"type":     "object",
				"required": []string{"repo"},
				"properties": map[string]any{
					"repo": map[string]any{"type": "string"},
				},
			},
		},
	}
}
