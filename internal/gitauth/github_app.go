package gitauth

import (
	"bytes"
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/matthewmc1/darkfactory/internal/config"
	"github.com/matthewmc1/darkfactory/internal/store"
)

// MintedToken is a short-lived (1h) single-repo GitHub App installation token.
type MintedToken struct {
	Token     string `json:"token"`
	ExpiresAt string `json:"expires_at"`
	Repo      string `json:"repo"`
	Branch    string `json:"branch"`
}

// TokenMinter mints branch- and repo-scoped GitHub App installation tokens without SSH ForwardAgent.
type TokenMinter struct {
	cfg        config.GitHubAppConfig
	privateKey *rsa.PrivateKey
	store      *store.Store
	httpClient *http.Client
	nowFn      func() time.Time
}

// NewTokenMinter loads the RS256 private key from cfg.PrivateKeyPath (strictly 0600 on host).
func NewTokenMinter(cfg config.GitHubAppConfig, st *store.Store) (*TokenMinter, error) {
	if cfg.PrivateKeyPath == "" {
		return nil, errors.New("github_app.private_key_path is required")
	}
	raw, err := os.ReadFile(cfg.PrivateKeyPath)
	if err != nil {
		return nil, fmt.Errorf("read github app key: %w", err)
	}
	key, err := parseRSAPrivateKey(raw)
	if err != nil {
		return nil, err
	}
	if cfg.APIBaseURL == "" {
		cfg.APIBaseURL = "https://api.github.com"
	}
	if len(cfg.ProtectedBranches) == 0 {
		cfg.ProtectedBranches = []string{"main", "master", "integration/*"}
	}
	return &TokenMinter{
		cfg:        cfg,
		privateKey: key,
		store:      st,
		httpClient: &http.Client{Timeout: 10 * time.Second},
		nowFn:      func() time.Time { return time.Now().UTC() },
	}, nil
}

// MintForBranch validates repo allowlist & branch protection, then mints a 1h single-repo GitHub token.
func (m *TokenMinter) MintForBranch(ctx context.Context, actorUID int, actorLogin, repo, branch string) (MintedToken, error) {
	repo = strings.TrimSuffix(strings.TrimSpace(repo), ".git")
	branch = strings.TrimPrefix(strings.TrimSpace(branch), "refs/heads/")
	if repo == "" || !strings.Contains(repo, "/") {
		return MintedToken{}, fmt.Errorf("invalid repo %q (expected owner/name)", repo)
	}
	if branch == "" {
		return MintedToken{}, errors.New("branch is required for branch-scoped git token minting")
	}
	if m.IsProtectedBranch(branch) {
		return MintedToken{}, fmt.Errorf("refused: branch %q is protected; darkfactory agents cannot push directly to protected branches", branch)
	}
	if len(m.cfg.AllowedRepos) > 0 && !slices.Contains(m.cfg.AllowedRepos, repo) {
		return MintedToken{}, fmt.Errorf("refused: repo %q is not in github_app.allowed_repos", repo)
	}

	jwtStr, err := m.signAppJWT()
	if err != nil {
		return MintedToken{}, err
	}

	repoShort := repo[strings.Index(repo, "/")+1:]
	body, _ := json.Marshal(map[string]any{
		"repositories": []string{repoShort},
		"permissions": map[string]string{
			"contents":      "write",
			"pull_requests": "write",
			"metadata":      "read",
		},
	})

	endpoint := fmt.Sprintf("%s/app/installations/%d/access_tokens", strings.TrimRight(m.cfg.APIBaseURL, "/"), m.cfg.InstallationID)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return MintedToken{}, err
	}
	req.Header.Set("Authorization", "Bearer "+jwtStr)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")

	resp, err := m.httpClient.Do(req)
	if err != nil {
		return MintedToken{}, fmt.Errorf("github installation token request failed: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusCreated && resp.StatusCode != http.StatusOK {
		errBody, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return MintedToken{}, fmt.Errorf("github API status %d: %s", resp.StatusCode, strings.TrimSpace(string(errBody)))
	}

	var parsed struct {
		Token     string `json:"token"`
		ExpiresAt string `json:"expires_at"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		return MintedToken{}, err
	}
	if parsed.Token == "" {
		return MintedToken{}, errors.New("github returned empty installation token")
	}

	if m.store != nil {
		_ = m.store.WriteAudit(store.AuditEntry{
			ActorUID: actorUID,
			Actor:    actorLogin,
			Action:   "gitauth.token_minted",
			TargetID: repo,
			Metadata: map[string]any{
				"branch":     branch,
				"expires_at": parsed.ExpiresAt,
			},
		})
	}

	return MintedToken{
		Token:     parsed.Token,
		ExpiresAt: parsed.ExpiresAt,
		Repo:      repo,
		Branch:    branch,
	}, nil
}

// IsProtectedBranch checks exact and glob matches against protected_branches.
func (m *TokenMinter) IsProtectedBranch(branch string) bool {
	branch = strings.TrimPrefix(strings.TrimSpace(branch), "refs/heads/")
	for _, pat := range m.cfg.ProtectedBranches {
		if branch == pat {
			return true
		}
		if ok, err := path.Match(pat, branch); err == nil && ok {
			return true
		}
	}
	return false
}

func (m *TokenMinter) signAppJWT() (string, error) {
	now := m.nowFn()
	headerRaw, _ := json.Marshal(map[string]string{"alg": "RS256", "typ": "JWT"})
	claimsRaw, _ := json.Marshal(map[string]any{
		"iat": now.Add(-30 * time.Second).Unix(),
		"exp": now.Add(9 * time.Minute).Unix(),
		"iss": m.cfg.AppID,
	})
	signingInput := base64.RawURLEncoding.EncodeToString(headerRaw) + "." + base64.RawURLEncoding.EncodeToString(claimsRaw)
	digest := sha256.Sum256([]byte(signingInput))
	sig, err := rsa.SignPKCS1v15(rand.Reader, m.privateKey, crypto.SHA256, digest[:])
	if err != nil {
		return "", fmt.Errorf("sign github app jwt: %w", err)
	}
	return signingInput + "." + base64.RawURLEncoding.EncodeToString(sig), nil
}

func parseRSAPrivateKey(pemBytes []byte) (*rsa.PrivateKey, error) {
	block, _ := pem.Decode(pemBytes)
	if block == nil {
		return nil, errors.New("invalid PEM private key")
	}
	if k, err := x509.ParsePKCS1PrivateKey(block.Bytes); err == nil {
		return k, nil
	}
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("parse RSA private key: %w", err)
	}
	rsaKey, ok := parsed.(*rsa.PrivateKey)
	if !ok {
		return nil, errors.New("private key is not RSA")
	}
	return rsaKey, nil
}
