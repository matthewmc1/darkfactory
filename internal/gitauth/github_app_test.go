package gitauth

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/matthewmc1/darkfactory/internal/config"
	"github.com/matthewmc1/darkfactory/internal/store"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestGitHubAppTokenMinterEnforcesBranchProtectionAndRepoScope(t *testing.T) {
	dir := t.TempDir()
	priv, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	keyPEM := pem.EncodeToMemory(&pem.Block{
		Type:  "RSA PRIVATE KEY",
		Bytes: x509.MarshalPKCS1PrivateKey(priv),
	})
	keyPath := filepath.Join(dir, "github-app.pem")
	if err := os.WriteFile(keyPath, keyPEM, 0o600); err != nil {
		t.Fatal(err)
	}

	var gotRepos []string
	var gotAuth string
	mockTransport := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		gotAuth = r.Header.Get("Authorization")
		var payload struct {
			Repositories []string `json:"repositories"`
		}
		_ = json.NewDecoder(r.Body).Decode(&payload)
		gotRepos = payload.Repositories
		respBody, _ := json.Marshal(map[string]string{
			"token":      "ghs_ephemeral_test_token_value",
			"expires_at": "2026-12-08T22:00:00Z",
		})
		return &http.Response{
			StatusCode: http.StatusCreated,
			Body:       io.NopCloser(bytes.NewReader(respBody)),
			Header:     make(http.Header),
		}, nil
	})

	auditPath := filepath.Join(dir, "audit.jsonl")
	st, err := store.Open(filepath.Join(dir, "state.db"), auditPath)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	minter, err := NewTokenMinter(config.GitHubAppConfig{
		AppID:             12345,
		InstallationID:    67890,
		PrivateKeyPath:    keyPath,
		APIBaseURL:        "https://api.github.invalid",
		AllowedRepos:      []string{"org/billing-api"},
		ProtectedBranches: []string{"main", "master", "integration/*"},
	}, st)
	if err != nil {
		t.Fatalf("NewTokenMinter: %v", err)
	}
	minter.httpClient = &http.Client{Transport: mockTransport}

	ctx := context.Background()

	// Protected branches must be refused immediately.
	for _, badBranch := range []string{"main", "refs/heads/main", "master", "integration/release-1"} {
		if _, err := minter.MintForBranch(ctx, 1001, "eng1@example.invalid", "org/billing-api", badBranch); err == nil {
			t.Fatalf("expected protected branch %q to be refused", badBranch)
		}
	}

	// Unlisted repo must be refused.
	if _, err := minter.MintForBranch(ctx, 1001, "eng1@example.invalid", "org/other-repo", "df/feat-1"); err == nil {
		t.Fatal("expected unlisted repo to be refused")
	}

	// Feature branch on allowed repo succeeds with RS256 JWT + single-repo scope + audit entry.
	tok, err := minter.MintForBranch(ctx, 1001, "eng1@example.invalid", "org/billing-api", "df/add-idempotency")
	if err != nil {
		t.Fatalf("MintForBranch failed: %v", err)
	}
	if tok.Token != "ghs_ephemeral_test_token_value" {
		t.Fatalf("unexpected token: %+v", tok)
	}
	if !strings.HasPrefix(gotAuth, "Bearer ") || strings.Count(gotAuth, ".") != 2 {
		t.Fatalf("expected RS256 JWT Authorization header, got %q", gotAuth)
	}
	if len(gotRepos) != 1 || gotRepos[0] != "billing-api" {
		t.Fatalf("expected single-repo scope [billing-api], got %v", gotRepos)
	}
	rawAudit, _ := os.ReadFile(auditPath)
	if !strings.Contains(string(rawAudit), "gitauth.token_minted") {
		t.Fatalf("expected audit log entry, got %q", string(rawAudit))
	}
}
