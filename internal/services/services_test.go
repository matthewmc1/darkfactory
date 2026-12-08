package services

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/matthewmc1/darkfactory/internal/auth"
	"github.com/matthewmc1/darkfactory/internal/store"
)

type staticAuth struct {
	p auth.Principal
}

func (s staticAuth) Authenticate(_ context.Context, _ *http.Request) (auth.Principal, error) {
	return s.p, nil
}

func TestPreviewProxyEnforcesOwnerAndReadOnlyShareBoundaries(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "state.db"), "")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	run := &store.Run{
		ID:               "run_p1",
		OwnerUID:         1001,
		OwnerLogin:       "eng1@example.invalid",
		Repo:             "org/web",
		Branch:           "df/ui",
		WorktreePath:     dir,
		Title:            "UI preview",
		Prompt:           "Build UI",
		Backend:          "tmux",
		BackendSessionID: "s1",
		ActiveRunner:     "claude-max",
		ActiveModel:      "claude-opus",
		State:            "working",
		PortBase:         20999,
		ComposeProject:   "df-p1",
	}
	if err := st.CreateRun(context.Background(), run); err != nil {
		t.Fatal(err)
	}

	// Non-owner engineer must receive 403 Forbidden.
	otherHandler := NewPreviewProxyHandler(st, staticAuth{p: auth.Principal{UID: 1002, Role: "engineer"}})
	rec := httptest.NewRecorder()
	otherHandler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/preview/run_p1/healthz", nil))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for non-owner, got %d", rec.Code)
	}

	// Read-only share viewer attempting POST must receive 403 Forbidden.
	shareHandler := NewPreviewProxyHandler(st, staticAuth{p: auth.Principal{UID: -1, Role: "share_viewer", ShareRunID: "run_p1"}})
	recPost := httptest.NewRecorder()
	shareHandler.ServeHTTP(recPost, httptest.NewRequest(http.MethodPost, "/preview/run_p1/api/mutate", nil))
	if recPost.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for POST on read-only share, got %d", recPost.Code)
	}
}
