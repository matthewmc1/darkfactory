package services

import (
	"fmt"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"

	"github.com/matthewmc1/darkfactory/internal/auth"
	"github.com/matthewmc1/darkfactory/internal/store"
)

// NewPreviewProxyHandler reverse-proxies /preview/<run_id>/* to 127.0.0.1:<run.PortBase>,
// enforcing Tailscale identity ownership OR a valid non-expired read-only share link.
func NewPreviewProxyHandler(st *store.Store, authenticator auth.Authenticator) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		principal, err := authenticator.Authenticate(r.Context(), r)
		if err != nil {
			http.Error(w, "unauthorized: "+err.Error(), http.StatusUnauthorized)
			return
		}

		// Path format: /preview/<run_id> or /preview/<run_id>/<rest...>
		trimmed := strings.TrimPrefix(r.URL.Path, "/preview/")
		parts := strings.SplitN(trimmed, "/", 2)
		runID := strings.TrimSpace(parts[0])
		if runID == "" {
			http.Error(w, "missing run_id", http.StatusBadRequest)
			return
		}

		run, err := st.GetRun(r.Context(), runID)
		if err != nil {
			http.Error(w, "preview run not found", http.StatusNotFound)
			return
		}

		// Strict authorization: owner, admin, or share viewer explicitly granted access to THIS run.
		allowed := principal.Role == "admin" ||
			(!principal.IsReadOnlyShare() && run.OwnerUID == principal.UID) ||
			(principal.IsReadOnlyShare() && principal.ShareRunID == run.ID)
		if !allowed {
			http.Error(w, "forbidden: you do not have access to this preview environment", http.StatusForbidden)
			return
		}
		if principal.IsReadOnlyShare() && r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodOptions {
			http.Error(w, "forbidden: read-only share link cannot issue mutating requests", http.StatusForbidden)
			return
		}

		target, err := url.Parse(fmt.Sprintf("http://127.0.0.1:%d", run.PortBase))
		if err != nil {
			http.Error(w, "invalid preview target", http.StatusInternalServerError)
			return
		}
		proxy := httputil.NewSingleHostReverseProxy(target)
		origDirector := proxy.Director
		proxy.Director = func(req *http.Request) {
			origDirector(req)
			if len(parts) == 2 {
				req.URL.Path = "/" + parts[1]
			} else {
				req.URL.Path = "/"
			}
			req.Host = target.Host
		}
		proxy.ErrorHandler = func(rw http.ResponseWriter, _ *http.Request, proxyErr error) {
			http.Error(rw, fmt.Sprintf("preview service unavailable on port %d: %v", run.PortBase, proxyErr), http.StatusBadGateway)
		}
		proxy.ServeHTTP(w, r)
	})
}
