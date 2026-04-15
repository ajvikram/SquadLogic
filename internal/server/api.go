package server

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/squadlogic/squadlogic/internal/core"
)

// API provides a JSON REST API for headless/server mode.
type API struct {
	app    AppBackend
	mux    *http.ServeMux
	server *http.Server
}

// AppBackend is the interface the server needs from the App layer.
type AppBackend interface {
	ListAgents() []map[string]interface{}
	GetAgentStatuses() map[string]string
	GetEvents(eventType string, limit int) []*core.Event
	GetFlowGraph() *core.FlowGraph
	StartInvestigation(title, desc, env string, jobDefs []map[string]interface{}) map[string]interface{}
	ListInvestigations() []map[string]interface{}
	GetInvestigation(id string) map[string]interface{}
	Ask(sessionID, query string) interface{}
	ListChatSessions() interface{}
}

// NewAPI creates the REST API server.
func NewAPI(app AppBackend, port int) *API {
	mux := http.NewServeMux()
	a := &API{
		app: app,
		mux: mux,
		server: &http.Server{
			Addr:         fmt.Sprintf(":%d", port),
			Handler:      mux,
			ReadTimeout:  30 * time.Second,
			WriteTimeout: 120 * time.Second,
		},
	}
	a.registerRoutes()
	return a
}

func (a *API) registerRoutes() {
	a.mux.HandleFunc("/api/health", a.handleHealth)
	a.mux.HandleFunc("/api/agents", a.handleAgents)
	a.mux.HandleFunc("/api/agents/status", a.handleAgentStatuses)
	a.mux.HandleFunc("/api/events", a.handleEvents)
	a.mux.HandleFunc("/api/flow", a.handleFlowGraph)
	a.mux.HandleFunc("/api/investigations", a.handleInvestigations)
	a.mux.HandleFunc("/api/chat/ask", a.handleChatAsk)
	a.mux.HandleFunc("/api/chat/sessions", a.handleChatSessions)
}

// Start starts the HTTP server.
func (a *API) Start() error {
	log.Printf("[server] Starting API server on %s", a.server.Addr)
	return a.server.ListenAndServe()
}

// Shutdown gracefully shuts down the server.
func (a *API) Shutdown(ctx context.Context) error {
	return a.server.Shutdown(ctx)
}

func (a *API) writeJSON(w http.ResponseWriter, status int, data interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(data)
}

func (a *API) writeError(w http.ResponseWriter, status int, msg string) {
	a.writeJSON(w, status, map[string]string{"error": msg})
}

func (a *API) handleHealth(w http.ResponseWriter, r *http.Request) {
	a.writeJSON(w, http.StatusOK, map[string]string{
		"status": "ok",
		"mode":   "server",
		"time":   time.Now().Format(time.RFC3339),
	})
}

func (a *API) handleAgents(w http.ResponseWriter, r *http.Request) {
	a.writeJSON(w, http.StatusOK, a.app.ListAgents())
}

func (a *API) handleAgentStatuses(w http.ResponseWriter, r *http.Request) {
	a.writeJSON(w, http.StatusOK, a.app.GetAgentStatuses())
}

func (a *API) handleEvents(w http.ResponseWriter, r *http.Request) {
	eventType := r.URL.Query().Get("type")
	a.writeJSON(w, http.StatusOK, a.app.GetEvents(eventType, 100))
}

func (a *API) handleFlowGraph(w http.ResponseWriter, r *http.Request) {
	a.writeJSON(w, http.StatusOK, a.app.GetFlowGraph())
}

func (a *API) handleInvestigations(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		id := r.URL.Query().Get("id")
		if id != "" {
			a.writeJSON(w, http.StatusOK, a.app.GetInvestigation(id))
		} else {
			a.writeJSON(w, http.StatusOK, a.app.ListInvestigations())
		}
	case http.MethodPost:
		var req struct {
			Title       string                   `json:"title"`
			Description string                   `json:"description"`
			Environment string                   `json:"environment"`
			Jobs        []map[string]interface{} `json:"jobs"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			a.writeError(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
			return
		}
		result := a.app.StartInvestigation(req.Title, req.Description, req.Environment, req.Jobs)
		a.writeJSON(w, http.StatusCreated, result)
	default:
		a.writeError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (a *API) handleChatAsk(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		a.writeError(w, http.StatusMethodNotAllowed, "POST required")
		return
	}
	var req struct {
		SessionID string `json:"session_id"`
		Query     string `json:"query"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		a.writeError(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
		return
	}
	if strings.TrimSpace(req.Query) == "" {
		a.writeError(w, http.StatusBadRequest, "query is required")
		return
	}
	result := a.app.Ask(req.SessionID, req.Query)
	a.writeJSON(w, http.StatusOK, result)
}

func (a *API) handleChatSessions(w http.ResponseWriter, r *http.Request) {
	a.writeJSON(w, http.StatusOK, a.app.ListChatSessions())
}
