package mux

import (
	"context"
	"io"
)

// CreateSessionReq configures a new persistent agent or service session.
type CreateSessionReq struct {
	Name       string
	Workdir    string
	Command    []string
	Env        map[string]string
	Cols       int
	Rows       int
}

// SessionHandle identifies a live multiplexed terminal/agent session.
type SessionHandle struct {
	Backend   string `json:"backend"` // herdr | tmux
	SessionID string `json:"session_id"`
	State     string `json:"state"` // working | blocked | idle | done | exited
}

// BackendEvent represents a real-time semantic state or lifecycle change emitted by the multiplexer.
type BackendEvent struct {
	Backend   string `json:"backend"`
	SessionID string `json:"session_id"`
	State     string `json:"state"` // working | blocked | idle | done | exited
	Summary   string `json:"summary,omitempty"`
}

// SessionBackend abstracts herdr-core (primary AI multiplexer) and tmux (secondary/fallback).
type SessionBackend interface {
	Name() string
	Ping(ctx context.Context) error
	CreateSession(ctx context.Context, req CreateSessionReq) (SessionHandle, error)
	ListSessions(ctx context.Context) ([]SessionHandle, error)
	SendInput(ctx context.Context, sessionID string, text string) error
	Interrupt(ctx context.Context, sessionID string) error
	CaptureSnapshot(ctx context.Context, sessionID string, lines int) (string, error)
	AttachPTY(ctx context.Context, sessionID string, cols, rows int) (io.ReadWriteCloser, error)
	SubscribeEvents(ctx context.Context) (<-chan BackendEvent, error)
	KillSession(ctx context.Context, sessionID string) error
}
