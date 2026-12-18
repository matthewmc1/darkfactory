package auth

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/matthewmc1/darkfactory/internal/config"
	"github.com/matthewmc1/darkfactory/internal/store"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestTailscaleWhoIsAndShareTokenAuth(t *testing.T) {
	dir := t.TempDir()

	// In-memory mock tailscaled LocalAPI WhoIs responder (hermetic, zero sockets required).
	mockWhoIs := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		addr := r.URL.Query().Get("addr")
		var resp WhoIsResponse
		switch addr {
		case "100.64.0.10:54321":
			resp.UserProfile.LoginName = "eng1@example.invalid"
		case "100.64.0.20:0":
			resp.UserProfile.LoginName = "guest@example.invalid"
		case "100.64.0.99:12345":
			resp.UserProfile.LoginName = "tagged-devices"
		default:
			return &http.Response{
				StatusCode: http.StatusNotFound,
				Body:       io.NopCloser(bytes.NewBufferString("unknown peer")),
				Header:     make(http.Header),
			}, nil
		}
		raw, _ := json.Marshal(resp)
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(bytes.NewReader(raw)),
			Header:     make(http.Header),
		}, nil
	})

	st, err := store.Open(filepath.Join(dir, "state.db"), "")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	cfg := config.DefaultHostConfig()
	cfg.Engineers = []config.EngineerMapping{
		{TailscaleLogin: "eng1@example.invalid", UID: 1001, Username: "eng-one", Role: "admin"},
	}
	a := NewTailscaleAuth(cfg, st)
	a.HTTPClient = &http.Client{Transport: mockWhoIs}

	// 1. Direct Tailscale peer authenticated via WhoIs -> mapped UID 1001.
	req := httptest.NewRequest(http.MethodGet, "/api/v1/runs", nil)
	req.RemoteAddr = "100.64.0.10:54321"
	p, err := a.Authenticate(context.Background(), req)
	if err != nil || p.UID != 1001 || p.Role != "admin" {
		t.Fatalf("expected mapped admin UID 1001, got %+v err=%v", p, err)
	}

	// 2. Tagged device must be rejected.
	reqTagged := httptest.NewRequest(http.MethodGet, "/api/v1/runs", nil)
	reqTagged.RemoteAddr = "100.64.0.99:12345"
	if _, err := a.Authenticate(context.Background(), reqTagged); err == nil {
		t.Fatal("expected tagged-devices peer to be rejected")
	}

	// 3. Unmapped tailnet teammate with a valid read-only share token gets share_viewer scoped to that run.
	run := &store.Run{
		ID:               "run_shared",
		OwnerUID:         1001,
		OwnerLogin:       "eng1@example.invalid",
		Repo:             "org/api",
		Branch:           "df/test",
		WorktreePath:     "/tmp/wt",
		Title:            "Shared run",
		Prompt:           "Test",
		Backend:          "tmux",
		BackendSessionID: "s1",
		ActiveRunner:     "claude-max",
		ActiveModel:      "claude-opus",
		State:            "working",
		ComposeProject:   "df-1",
	}
	if err := st.CreateRun(context.Background(), run); err != nil {
		t.Fatal(err)
	}
	rawTok, hash, err := GenerateShareToken()
	if err != nil {
		t.Fatal(err)
	}
	if err := st.CreateShareLink(context.Background(), store.ShareLink{
		TokenHash:    hash,
		RunID:        run.ID,
		CreatedByUID: 1001,
		ExpiresAt:    time.Now().UTC().Add(time.Hour).Format(time.RFC3339Nano),
	}); err != nil {
		t.Fatal(err)
	}

	reqShare := httptest.NewRequest(http.MethodGet, "/api/v1/runs/run_shared?share="+rawTok, nil)
	reqShare.RemoteAddr = "127.0.0.1:44444"
	reqShare.Header.Set("X-Forwarded-For", "100.64.0.20")
	pShare, err := a.Authenticate(context.Background(), reqShare)
	if err != nil || !pShare.IsReadOnlyShare() || pShare.ShareRunID != "run_shared" {
		t.Fatalf("expected share_viewer for run_shared, got %+v err=%v", pShare, err)
	}
}

func TestDevLoopbackAuthRejectsNonLoopback(t *testing.T) {
	d := &DevLoopbackAuth{Principal: Principal{UID: 501, Username: "dev", Role: "admin"}}
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.RemoteAddr = "192.168.1.50:12345"
	if _, err := d.Authenticate(context.Background(), req); err == nil {
		t.Fatal("expected non-loopback peer to be rejected by DevLoopbackAuth")
	}

	// With AllowLAN enabled, RFC1918 and Tailscale CGNAT peers pass while public IPs are still refused.
	dLAN := &DevLoopbackAuth{Principal: Principal{UID: 501, Username: "dev", Role: "admin"}, AllowLAN: true}
	for _, allowed := range []string{"192.168.1.50:12345", "10.10.0.5:443", "100.88.12.5:8443"} {
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r.RemoteAddr = allowed
		if _, err := dLAN.Authenticate(context.Background(), r); err != nil {
			t.Fatalf("expected private peer %s allowed with AllowLAN=true, got %v", allowed, err)
		}
	}
	pub := httptest.NewRequest(http.MethodGet, "/", nil)
	pub.RemoteAddr = "8.8.8.8:54321"
	if _, err := dLAN.Authenticate(context.Background(), pub); err == nil {
		t.Fatal("expected public internet IP 8.8.8.8 to be rejected even with AllowLAN=true")
	}
}
