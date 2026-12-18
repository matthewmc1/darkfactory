package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/matthewmc1/darkfactory/internal/config"
	"github.com/matthewmc1/darkfactory/internal/store"
)

// Principal represents the authenticated caller of an HTTP or WebSocket request.
type Principal struct {
	UID            int    `json:"uid"`
	Username       string `json:"username"`
	TailscaleLogin string `json:"tailscale_login"`
	Role           string `json:"role"` // engineer | admin | share_viewer
	BrokerSocket   string `json:"broker_socket,omitempty"`
	ShareRunID     string `json:"share_run_id,omitempty"` // non-empty ONLY for read-only share viewers
}

// IsReadOnlyShare returns true when the request is authenticated solely via a read-only share token.
func (p Principal) IsReadOnlyShare() bool {
	return p.Role == "share_viewer" && p.ShareRunID != ""
}

// Authenticator resolves the verified identity for incoming gateway HTTP/WS requests.
type Authenticator interface {
	Authenticate(ctx context.Context, r *http.Request) (Principal, error)
}

// WhoIsResponse mirrors Tailscale tailscaled /localapi/v0/whois JSON shape.
type WhoIsResponse struct {
	Node struct {
		ID           int64  `json:"ID"`
		Name         string `json:"Name"`
		ComputedName string `json:"ComputedName"`
	} `json:"Node"`
	UserProfile struct {
		ID          int64  `json:"ID"`
		LoginName   string `json:"LoginName"`
		DisplayName string `json:"DisplayName"`
	} `json:"UserProfile"`
}

// TailscaleAuth verifies callers using tailscaled LocalAPI WhoIs + strict login->UID mapping.
type TailscaleAuth struct {
	SocketPath         string
	TrustServeHeaders  bool
	EngineersByLogin   map[string]config.EngineerMapping
	Store              *store.Store
	HTTPClient         *http.Client
}

// NewTailscaleAuth creates a Tailscale WhoIs authenticator backed by the configured engineer mapping.
func NewTailscaleAuth(cfg config.HostConfig, st *store.Store) *TailscaleAuth {
	byLogin := make(map[string]config.EngineerMapping, len(cfg.Engineers))
	for _, e := range cfg.Engineers {
		byLogin[strings.ToLower(strings.TrimSpace(e.TailscaleLogin))] = e
	}
	sock := cfg.TailscaleSocket
	if sock == "" {
		sock = "/var/run/tailscale/tailscaled.sock"
	}
	tr := &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{Timeout: 3 * time.Second}).DialContext(ctx, "unix", sock)
		},
	}
	return &TailscaleAuth{
		SocketPath:        sock,
		TrustServeHeaders: cfg.TrustTailscaleHeaders,
		EngineersByLogin:  byLogin,
		Store:             st,
		HTTPClient:        &http.Client{Transport: tr, Timeout: 5 * time.Second},
	}
}

// Authenticate resolves either a mapped Tailscale engineer OR an opt-in read-only share link on the tailnet.
func (a *TailscaleAuth) Authenticate(ctx context.Context, r *http.Request) (Principal, error) {
	login, err := a.resolveTailscaleLogin(ctx, r)
	if err != nil {
		return Principal{}, err
	}
	normLogin := strings.ToLower(strings.TrimSpace(login))
	if normLogin == "" || normLogin == "tagged-devices" {
		return Principal{}, errors.New("tagged or anonymous tailscale nodes are not permitted")
	}

	if eng, ok := a.EngineersByLogin[normLogin]; ok {
		role := eng.Role
		if role == "" {
			role = "engineer"
		}
		return Principal{
			UID:            eng.UID,
			Username:       eng.Username,
			TailscaleLogin: eng.TailscaleLogin,
			Role:           role,
			BrokerSocket:   eng.EffectiveBrokerSocket(),
		}, nil
	}

	// Unmapped tailnet teammate may still view an explicitly shared read-only run if carrying a valid share token.
	if shareToken := extractShareToken(r); shareToken != "" && a.Store != nil {
		link, err := a.Store.LookupActiveShareLink(ctx, HashShareToken(shareToken))
		if err != nil {
			return Principal{}, fmt.Errorf("invalid share link: %w", err)
		}
		return Principal{
			UID:            -1,
			Username:       normLogin,
			TailscaleLogin: normLogin,
			Role:           "share_viewer",
			ShareRunID:     link.RunID,
		}, nil
	}

	return Principal{}, fmt.Errorf("tailscale login %q is not mapped to an engineer UID on this host", login)
}

func (a *TailscaleAuth) resolveTailscaleLogin(ctx context.Context, r *http.Request) (string, error) {
	// Determine peer address. If proxied by tailscale serve over loopback or unix socket, inspect X-Forwarded-For or Tailscale-User-Login.
	peerIP := extractPeerIP(r.RemoteAddr)
	isLocalProxy := r.RemoteAddr == "@" || r.RemoteAddr == "" || peerIP == "127.0.0.1" || peerIP == "::1"

	if isLocalProxy && a.TrustServeHeaders {
		// If X-Forwarded-For carries the Tailscale peer IP, cross-verify it against tailscaled WhoIs when reachable.
		if xff := strings.TrimSpace(strings.Split(r.Header.Get("X-Forwarded-For"), ",")[0]); xff != "" {
			if whois, err := a.whoIs(ctx, net.JoinHostPort(xff, "0")); err == nil && whois.UserProfile.LoginName != "" {
				return whois.UserProfile.LoginName, nil
			}
		}
		if hdr := strings.TrimSpace(r.Header.Get("Tailscale-User-Login")); hdr != "" {
			return hdr, nil
		}
		return "", errors.New("missing Tailscale-User-Login header from tailscale serve")
	}

	whois, err := a.whoIs(ctx, r.RemoteAddr)
	if err != nil {
		return "", fmt.Errorf("tailscale whois failed: %w", err)
	}
	return whois.UserProfile.LoginName, nil
}

func (a *TailscaleAuth) whoIs(ctx context.Context, addr string) (WhoIsResponse, error) {
	u := "http://local-tailscaled.sock/localapi/v0/whois?addr=" + url.QueryEscape(addr)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return WhoIsResponse{}, err
	}
	resp, err := a.HTTPClient.Do(req)
	if err != nil {
		return WhoIsResponse{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return WhoIsResponse{}, fmt.Errorf("tailscaled whois returned status %d", resp.StatusCode)
	}
	var out WhoIsResponse
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return WhoIsResponse{}, err
	}
	return out, nil
}

func extractPeerIP(remoteAddr string) string {
	host, _, err := net.SplitHostPort(remoteAddr)
	if err != nil {
		return remoteAddr
	}
	return host
}

func extractShareToken(r *http.Request) string {
	if q := strings.TrimSpace(r.URL.Query().Get("share")); q != "" {
		return q
	}
	return strings.TrimSpace(r.Header.Get("X-Darkfactory-Share"))
}

// DevLoopbackAuth allows loopback-only authentication for `df dev`, or private LAN / Tailscale
// CGNAT peers when AllowLAN is explicitly enabled (`df dev --lan`). Public internet IPs are always refused.
type DevLoopbackAuth struct {
	Principal Principal
	Store     *store.Store
	AllowLAN  bool
}

func isAllowedPrivatePeer(ipStr string) bool {
	if ipStr == "127.0.0.1" || ipStr == "::1" || ipStr == "" || ipStr == "@" {
		return true
	}
	parsed := net.ParseIP(ipStr)
	if parsed == nil {
		return false
	}
	if parsed.IsLoopback() || parsed.IsPrivate() || parsed.IsLinkLocalUnicast() {
		return true
	}
	// Tailscale CGNAT 100.64.0.0/10
	if ip4 := parsed.To4(); ip4 != nil && ip4[0] == 100 && ip4[1] >= 64 && ip4[1] <= 127 {
		return true
	}
	return false
}

func (d *DevLoopbackAuth) Authenticate(ctx context.Context, r *http.Request) (Principal, error) {
	ip := extractPeerIP(r.RemoteAddr)
	isLoopback := ip == "127.0.0.1" || ip == "::1" || ip == "" || ip == "@"
	if !isLoopback {
		if !d.AllowLAN || !isAllowedPrivatePeer(ip) {
			return Principal{}, fmt.Errorf("dev auth refuses non-loopback peer %q", ip)
		}
	}
	if tok := extractShareToken(r); tok != "" && d.Store != nil {
		if link, err := d.Store.LookupActiveShareLink(ctx, HashShareToken(tok)); err == nil {
			return Principal{
				UID:            -1,
				Username:       "share-preview",
				TailscaleLogin: "share-viewer@local",
				Role:           "share_viewer",
				ShareRunID:     link.RunID,
			}, nil
		}
	}
	return d.Principal, nil
}

// GenerateShareToken creates a high-entropy random token and returns (rawToken, sha256Hex).
func GenerateShareToken() (string, string, error) {
	var b [24]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", "", err
	}
	raw := "dfs_" + hex.EncodeToString(b[:])
	return raw, HashShareToken(raw), nil
}

// HashShareToken returns the hex-encoded SHA-256 digest of a raw share token.
func HashShareToken(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}
