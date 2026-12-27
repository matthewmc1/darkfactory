package gateway

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/matthewmc1/darkfactory/internal/auth"
	"github.com/matthewmc1/darkfactory/internal/store"
)

func (s *Server) registerUsageEvolutionRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/factory/usage/evolution", s.withAuth(s.handleGetUsageEvolution))
	mux.HandleFunc("POST /api/v1/factory/usage/signals", s.withWriteAuth(s.handleRecordUsageSignal))
}

func (s *Server) handleGetUsageEvolution(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	repo := strings.TrimSpace(r.URL.Query().Get("repo"))
	app := strings.TrimSpace(r.URL.Query().Get("app"))
	if repo == "" || app == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "repo and app query parameters are required"})
		return
	}
	ev, err := s.factoryEngine(p).GetProductUsageEvolution(r.Context(), repo, app)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":        true,
		"evolution": ev,
	})
}

func (s *Server) handleRecordUsageSignal(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	var body struct {
		RepoName    string  `json:"repo_name"`
		AppName     string  `json:"app_name"`
		MetricID    string  `json:"metric_id"`
		MetricLabel string  `json:"metric_label"`
		Value       float64 `json:"value"`
		Target      float64 `json:"target"`
		Unit        string  `json:"unit"`
		Direction   string  `json:"direction"`
		Source      string  `json:"source"`
		Note        string  `json:"note"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
		return
	}
	if strings.TrimSpace(body.RepoName) == "" || strings.TrimSpace(body.AppName) == "" || strings.TrimSpace(body.MetricID) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "repo_name, app_name, and metric_id are required"})
		return
	}
	source := strings.TrimSpace(body.Source)
	if source == "" {
		source = "operator"
	}
	saved, ev, err := s.factoryEngine(p).RecordUsageSignal(r.Context(), store.UsageMetricSnapshot{
		RepoName:    body.RepoName,
		AppName:     body.AppName,
		MetricID:    body.MetricID,
		MetricLabel: body.MetricLabel,
		Value:       body.Value,
		Target:      body.Target,
		Unit:        body.Unit,
		Direction:   body.Direction,
		Source:      source,
		Note:        body.Note,
	})
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"ok":        true,
		"snapshot":  saved,
		"evolution": ev,
		"status":    s.buildFactoryStatus(r.Context(), p),
	})
}
