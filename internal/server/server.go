package server

import (
	"compress/gzip"
	"crypto/rand"
	"crypto/subtle"
	"embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/ember-db/ember/internal/agent"
	"github.com/ember-db/ember/internal/connectors"
)

//go:embed all:webdist
var webDistFS embed.FS

type BatchProposal struct {
	ChangeID string
	Source   string
	Items    []connectors.PreviewResult
}

type Server struct {
	Registry       *connectors.Registry
	Proposals      *connectors.ProposalStore
	BatchProposals map[string]BatchProposal
	batchMu        sync.Mutex
	Agent          *agent.Agent
	Tokens         *TokenStore
	Views          *ViewStore
	GlobalReadOnly bool
	ServerToken    string
	AllowCORS      bool
	authMu         sync.Mutex
	authFails      map[string][]time.Time
	mu             sync.RWMutex
}

func NewServer(reg *connectors.Registry, ag *agent.Agent, tokens *TokenStore, views *ViewStore, globalRO bool) *Server {
	return &Server{
		Registry:       reg,
		Proposals:      connectors.NewProposalStore(),
		BatchProposals: make(map[string]BatchProposal),
		Agent:          ag,
		Tokens:         tokens,
		Views:          views,
		GlobalReadOnly: globalRO,
		AllowCORS:      true,
		authFails:      make(map[string][]time.Time),
	}
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /api/health", s.handleHealth)
	mux.HandleFunc("GET /api/sources", s.handleListSources)
	mux.HandleFunc("GET /api/sources/{name}/schema", s.handleSourceSchema)
	mux.HandleFunc("GET /api/sources/{name}/chips", s.handleSourceChips)
	mux.HandleFunc("GET /api/sources/{name}/tables/{table}/rows", s.handleTableRows)
	mux.HandleFunc("GET /api/sources/{name}/tables/{table}/children", s.handleTableChildren)
	mux.HandleFunc("POST /api/ask", s.handleAsk)
	mux.HandleFunc("POST /api/tools/query", s.handleToolQuery)
	mux.HandleFunc("POST /api/tools/propose_change", s.handleToolPropose)
	mux.HandleFunc("POST /api/changes/batch-propose", s.handleBatchPropose)
	mux.HandleFunc("POST /api/changes/apply", s.handleApplyChange)
	mux.HandleFunc("GET /api/views", s.handleListViews)
	mux.HandleFunc("POST /api/views", s.handleSaveView)
	mux.HandleFunc("DELETE /api/views/{id}", s.handleDeleteView)
	mux.HandleFunc("GET /api/settings", s.handleGetSettings)
	mux.HandleFunc("POST /api/settings", s.handleUpdateSettings)
	mux.HandleFunc("GET /embed.js", s.handleEmbedJS)
	mux.HandleFunc("GET /embed", s.handleEmbedPage)
	mux.HandleFunc("/", s.handleStatic)

	return s.serverAuthMiddleware(s.corsMiddleware(mux))
}

func (s *Server) serverAuthMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.ServerToken == "" {
			next.ServeHTTP(w, r)
			return
		}

		ip, _, err := net.SplitHostPort(r.RemoteAddr)
		if err != nil {
			ip = r.RemoteAddr
		}
		if s.isAuthRateLimited(ip) {
			http.Error(w, "too many failed authentication attempts", http.StatusTooManyRequests)
			return
		}

		// 1. Query param ?token=... on first browser visit
		if qTok := r.URL.Query().Get("token"); qTok != "" {
			if subtle.ConstantTimeCompare([]byte(qTok), []byte(s.ServerToken)) == 1 {
				http.SetCookie(w, &http.Cookie{
					Name:     "ember_session",
					Value:    s.ServerToken,
					Path:     "/",
					HttpOnly: true,
					SameSite: http.SameSiteLaxMode,
				})
				if r.Method == http.MethodGet && !strings.HasPrefix(r.URL.Path, "/api/") {
					http.Redirect(w, r, r.URL.Path, http.StatusFound)
					return
				}
				next.ServeHTTP(w, r)
				return
			}
			s.recordAuthFail(ip)
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}

		// 2. Session cookie
		if c, err := r.Cookie("ember_session"); err == nil {
			if subtle.ConstantTimeCompare([]byte(c.Value), []byte(s.ServerToken)) == 1 {
				next.ServeHTTP(w, r)
				return
			}
		}

		// 3. Header token
		hdr := r.Header.Get("X-Ember-Server-Token")
		if hdr == "" {
			if auth := r.Header.Get("Authorization"); strings.HasPrefix(auth, "Bearer ") {
				hdr = strings.TrimPrefix(auth, "Bearer ")
			}
		}
		if hdr != "" && subtle.ConstantTimeCompare([]byte(hdr), []byte(s.ServerToken)) == 1 {
			next.ServeHTTP(w, r)
			return
		}

		if hdr != "" {
			s.recordAuthFail(ip)
		}
		http.Error(w, "unauthorized", http.StatusUnauthorized)
	})
}

func (s *Server) isAuthRateLimited(ip string) bool {
	s.authMu.Lock()
	defer s.authMu.Unlock()
	cutoff := time.Now().Add(-1 * time.Minute)
	var kept []time.Time
	for _, t := range s.authFails[ip] {
		if t.After(cutoff) {
			kept = append(kept, t)
		}
	}
	s.authFails[ip] = kept
	return len(kept) >= 10
}

func (s *Server) recordAuthFail(ip string) {
	s.authMu.Lock()
	defer s.authMu.Unlock()
	s.authFails[ip] = append(s.authFails[ip], time.Now())
}

func (s *Server) corsMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.AllowCORS {
			origin := r.Header.Get("Origin")
			if origin != "" {
				w.Header().Set("Access-Control-Allow-Origin", origin)
				w.Header().Set("Access-Control-Allow-Methods", "GET, POST, DELETE, OPTIONS")
				w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, X-Ember-Token")
			}
			if r.Method == http.MethodOptions {
				w.WriteHeader(http.StatusNoContent)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) authorizeToken(r *http.Request, source string, needsWrite bool) error {
	tok := r.Header.Get("X-Ember-Token")
	if tok == "" {
		auth := r.Header.Get("Authorization")
		if strings.HasPrefix(auth, "Bearer ") {
			tok = strings.TrimPrefix(auth, "Bearer ")
		}
	}
	if tok == "" {
		// Local direct Web UI access without an embed token
		return nil
	}
	_, err := s.Tokens.Validate(tok, r.Header.Get("Origin"), source, needsWrite)
	return err
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "time": time.Now().UTC()})
}

func (s *Server) handleListSources(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"sources": s.Registry.List()})
}

func (s *Server) handleSourceSchema(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if err := s.authorizeToken(r, name, false); err != nil {
		writeErr(w, http.StatusForbidden, err)
		return
	}
	conn, err := s.Registry.Get(name)
	if err != nil {
		writeErr(w, http.StatusNotFound, err)
		return
	}
	schema, err := conn.Schema(r.Context(), false)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, schema)
}

type SuggestionChip struct {
	Label  string `json:"label"`
	Prompt string `json:"prompt"`
	Kind   string `json:"kind"` // chart, table, stat, edit
}

func (s *Server) handleSourceChips(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if err := s.authorizeToken(r, name, false); err != nil {
		writeErr(w, http.StatusForbidden, err)
		return
	}
	conn, err := s.Registry.Get(name)
	if err != nil {
		writeErr(w, http.StatusNotFound, err)
		return
	}
	schema, err := conn.Schema(r.Context(), false)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}

	chips := buildSchemaChips(schema)
	writeJSON(w, http.StatusOK, map[string]any{"chips": chips})
}

func buildSchemaChips(schema *connectors.SchemaInfo) []SuggestionChip {
	var chips []SuggestionChip
	has := func(t string) bool {
		for _, tb := range schema.Tables {
			if tb.Name == t {
				return true
			}
		}
		return false
	}

	if has("orders") && has("products") {
		chips = append(chips,
			SuggestionChip{Label: "Revenue by category", Prompt: "Show revenue by product category as a bar chart", Kind: "chart"},
			SuggestionChip{Label: "Monthly revenue trend", Prompt: "Show monthly revenue trend over time as a line chart", Kind: "chart"},
			SuggestionChip{Label: "KPI overview", Prompt: "Show key totals and row counts as stat cards", Kind: "stat"},
			SuggestionChip{Label: "Recent orders", Prompt: "Show the latest 50 orders in a table", Kind: "table"},
			SuggestionChip{Label: "Edit customers", Prompt: "Open customers in an editable table", Kind: "edit"},
		)
		return chips
	}

	if len(schema.Tables) > 0 {
		t0 := schema.Tables[0].Name
		chips = append(chips,
			SuggestionChip{Label: "KPI summary", Prompt: "Show total row counts as stat cards", Kind: "stat"},
			SuggestionChip{Label: fmt.Sprintf("Browse %s", t0), Prompt: fmt.Sprintf("Show %s in a table", t0), Kind: "table"},
			SuggestionChip{Label: fmt.Sprintf("Chart %s", t0), Prompt: fmt.Sprintf("Show a chart breakdown of %s", t0), Kind: "chart"},
			SuggestionChip{Label: fmt.Sprintf("Edit %s", t0), Prompt: fmt.Sprintf("Open %s in an editable table", t0), Kind: "edit"},
		)
		if len(schema.Tables) > 1 {
			t1 := schema.Tables[1].Name
			chips = append(chips, SuggestionChip{Label: fmt.Sprintf("Browse %s", t1), Prompt: fmt.Sprintf("Show %s in a table", t1), Kind: "table"})
		}
	}
	return chips
}

func (s *Server) handleAsk(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Source  string          `json:"source"`
		Prompt  string          `json:"prompt"`
		History []agent.Message `json:"history"`
		Context map[string]any  `json:"context"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if req.Source == "" {
		list := s.Registry.List()
		if len(list) > 0 {
			req.Source = list[0].Name
		}
	}
	if err := s.authorizeToken(r, req.Source, false); err != nil {
		writeErr(w, http.StatusForbidden, err)
		return
	}

	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")

	emit := func(ev agent.StreamEvent) {
		b, _ := json.Marshal(ev)
		fmt.Fprintf(w, "data: %s\n\n", b)
		flusher.Flush()
	}

	_, _ = s.Agent.Run(r.Context(), req.Source, req.Prompt, req.History, req.Context, emit)
}

func (s *Server) handleToolQuery(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Source    string `json:"source"`
		Statement string `json:"statement"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if err := s.authorizeToken(r, req.Source, false); err != nil {
		writeErr(w, http.StatusForbidden, err)
		return
	}
	conn, err := s.Registry.Get(req.Source)
	if err != nil {
		writeErr(w, http.StatusNotFound, err)
		return
	}
	res, err := conn.Query(r.Context(), req.Statement)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleToolPropose(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Source string            `json:"source"`
		Op     connectors.ChangeOp `json:"op"`
		Target string            `json:"target"`
		Keys   map[string]any    `json:"keys"`
		Values map[string]any    `json:"values"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if err := s.authorizeToken(r, req.Source, true); err != nil {
		writeErr(w, http.StatusForbidden, err)
		return
	}
	s.mu.RLock()
	ro := s.GlobalReadOnly
	s.mu.RUnlock()
	if ro {
		writeErr(w, http.StatusForbidden, connectors.ErrReadOnly)
		return
	}

	conn, err := s.Registry.Get(req.Source)
	if err != nil {
		writeErr(w, http.StatusNotFound, err)
		return
	}
	if conn.ReadOnly() {
		writeErr(w, http.StatusForbidden, connectors.ErrReadOnly)
		return
	}

	prev, err := conn.Preview(r.Context(), connectors.Change{
		Op:     req.Op,
		Target: req.Target,
		Keys:   req.Keys,
		Values: req.Values,
	})
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	prop := s.Proposals.Put(req.Source, prev)
	writeJSON(w, http.StatusOK, map[string]any{
		"change_id":      prop.ChangeID,
		"affected_count": prev.AffectedCount,
		"preview":        prev,
	})
}

func (s *Server) handleBatchPropose(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Source  string              `json:"source"`
		Changes []connectors.Change `json:"changes"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if err := s.authorizeToken(r, req.Source, true); err != nil {
		writeErr(w, http.StatusForbidden, err)
		return
	}
	s.mu.RLock()
	ro := s.GlobalReadOnly
	s.mu.RUnlock()
	if ro {
		writeErr(w, http.StatusForbidden, connectors.ErrReadOnly)
		return
	}

	conn, err := s.Registry.Get(req.Source)
	if err != nil {
		writeErr(w, http.StatusNotFound, err)
		return
	}
	if conn.ReadOnly() {
		writeErr(w, http.StatusForbidden, connectors.ErrReadOnly)
		return
	}

	previews := make([]connectors.PreviewResult, 0, len(req.Changes))
	var totalAffected int64
	for _, ch := range req.Changes {
		prev, err := conn.Preview(r.Context(), ch)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
		previews = append(previews, *prev)
		totalAffected += prev.AffectedCount
	}

	idBytes := make([]byte, 8)
	_, _ = rand.Read(idBytes)
	id := "bat_" + hex.EncodeToString(idBytes)

	s.batchMu.Lock()
	s.BatchProposals[id] = BatchProposal{
		ChangeID: id,
		Source:   req.Source,
		Items:    previews,
	}
	s.batchMu.Unlock()

	writeJSON(w, http.StatusOK, map[string]any{
		"change_id":      id,
		"affected_count": totalAffected,
		"previews":       previews,
	})
}

func (s *Server) handleApplyChange(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ChangeID string `json:"change_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	s.mu.RLock()
	ro := s.GlobalReadOnly
	s.mu.RUnlock()
	if ro {
		writeErr(w, http.StatusForbidden, connectors.ErrReadOnly)
		return
	}

	// Single proposal
	if prop, ok := s.Proposals.Get(req.ChangeID); ok {
		if err := s.authorizeToken(r, prop.Source, true); err != nil {
			writeErr(w, http.StatusForbidden, err)
			return
		}
		conn, err := s.Registry.Get(prop.Source)
		if err != nil {
			writeErr(w, http.StatusNotFound, err)
			return
		}
		audit, err := conn.Apply(r.Context(), prop.Preview.Change)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
		s.Proposals.Delete(req.ChangeID)
		writeJSON(w, http.StatusOK, map[string]any{
			"applied":      true,
			"audits":       []connectors.AuditRecord{*audit},
			"undo_changes": buildInverseChanges(prop.Preview),
		})
		return
	}

	// Batch proposal
	s.batchMu.Lock()
	batch, ok := s.BatchProposals[req.ChangeID]
	if ok {
		delete(s.BatchProposals, req.ChangeID)
	}
	s.batchMu.Unlock()

	if !ok {
		writeErr(w, http.StatusNotFound, fmt.Errorf("change proposal %q not found", req.ChangeID))
		return
	}
	if err := s.authorizeToken(r, batch.Source, true); err != nil {
		writeErr(w, http.StatusForbidden, err)
		return
	}
	conn, err := s.Registry.Get(batch.Source)
	if err != nil {
		writeErr(w, http.StatusNotFound, err)
		return
	}

	var audits []connectors.AuditRecord
	var undo []connectors.Change
	for i := range batch.Items {
		item := &batch.Items[i]
		audit, err := conn.Apply(r.Context(), item.Change)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
		audits = append(audits, *audit)
		undo = append(undo, buildInverseChanges(item)...)
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"applied":      true,
		"source":       batch.Source,
		"audits":       audits,
		"undo_changes": undo,
	})
}

func buildInverseChanges(prev *connectors.PreviewResult) []connectors.Change {
	if prev == nil {
		return nil
	}
	switch prev.Change.Op {
	case connectors.OpUpdate:
		if len(prev.Before) == 1 {
			orig := map[string]any{}
			for k := range prev.Change.Values {
				orig[k] = prev.Before[0][k]
			}
			return []connectors.Change{{
				Op:     connectors.OpUpdate,
				Target: prev.Change.Target,
				Keys:   prev.Change.Keys,
				Values: orig,
			}}
		}
	case connectors.OpDelete:
		if len(prev.Before) == 1 {
			return []connectors.Change{{
				Op:     connectors.OpInsert,
				Target: prev.Change.Target,
				Values: prev.Before[0],
			}}
		}
	}
	return nil
}

func (s *Server) handleListViews(w http.ResponseWriter, r *http.Request) {
	views, err := s.Views.List()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"views": views})
}

func (s *Server) handleSaveView(w http.ResponseWriter, r *http.Request) {
	var v PinnedView
	if err := json.NewDecoder(r.Body).Decode(&v); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	saved, err := s.Views.Save(v)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handleDeleteView(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := s.Views.Delete(id); err != nil {
		writeErr(w, http.StatusNotFound, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": id})
}

func (s *Server) handleGetSettings(w http.ResponseWriter, r *http.Request) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	writeJSON(w, http.StatusOK, map[string]any{
		"base_url":     s.Agent.Config.BaseURL,
		"model":        s.Agent.Config.Model,
		"has_key":      s.Agent.Config.ResolveKey() != "",
		"ai_enabled":   s.Agent.Config.IsConfigured(),
		"offline_demo": s.Agent.Config.Offline,
		"read_only":    s.GlobalReadOnly,
	})
}

func (s *Server) handleUpdateSettings(w http.ResponseWriter, r *http.Request) {
	var req struct {
		BaseURL  *string `json:"base_url"`
		Model    *string `json:"model"`
		APIKey   *string `json:"api_key"`
		ReadOnly *bool   `json:"read_only"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if req.BaseURL != nil && *req.BaseURL != "" {
		s.Agent.Config.BaseURL = *req.BaseURL
	}
	if req.Model != nil && *req.Model != "" {
		s.Agent.Config.Model = *req.Model
	}
	if req.APIKey != nil {
		s.Agent.Config.APIKey = *req.APIKey
	}
	if req.ReadOnly != nil {
		s.GlobalReadOnly = *req.ReadOnly
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"base_url":     s.Agent.Config.BaseURL,
		"model":        s.Agent.Config.Model,
		"has_key":      s.Agent.Config.ResolveKey() != "",
		"ai_enabled":   s.Agent.Config.IsConfigured(),
		"offline_demo": s.Agent.Config.Offline,
		"read_only":    s.GlobalReadOnly,
	})
}

func (s *Server) handleEmbedJS(w http.ResponseWriter, r *http.Request) {
	sub, err := fs.Sub(webDistFS, "webdist")
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if s.serveMaybeGzipped(w, r, sub, "embed.js") {
		return
	}
	http.NotFound(w, r)
}

func (s *Server) handleEmbedPage(w http.ResponseWriter, r *http.Request) {
	tok := r.URL.Query().Get("token")
	if tok != "" {
		if _, err := s.Tokens.Validate(tok, r.Header.Get("Origin"), "", false); err != nil {
			http.Error(w, err.Error(), http.StatusForbidden)
			return
		}
	}
	s.serveIndexHTML(w, r)
}

func (s *Server) handleStatic(w http.ResponseWriter, r *http.Request) {
	sub, err := fs.Sub(webDistFS, "webdist")
	if err != nil {
		http.NotFound(w, r)
		return
	}
	path := strings.TrimPrefix(r.URL.Path, "/")
	if path == "" {
		path = "index.html"
	}
	if s.serveMaybeGzipped(w, r, sub, path) {
		return
	}
	// SPA fallback
	s.serveIndexHTML(w, r)
}

func (s *Server) serveMaybeGzipped(w http.ResponseWriter, r *http.Request, fsys fs.FS, path string) bool {
	if b, err := fs.ReadFile(fsys, path); err == nil {
		if ct := mime.TypeByExtension(filepath.Ext(path)); ct != "" {
			w.Header().Set("Content-Type", ct)
		}
		_, _ = w.Write(b)
		return true
	}
	gzBytes, err := fs.ReadFile(fsys, path+".gz")
	if err != nil {
		return false
	}
	if ct := mime.TypeByExtension(filepath.Ext(path)); ct != "" {
		w.Header().Set("Content-Type", ct)
	}
	if strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
		w.Header().Set("Content-Encoding", "gzip")
		w.Header().Set("Vary", "Accept-Encoding")
		_, _ = w.Write(gzBytes)
		return true
	}
	gr, err := gzip.NewReader(strings.NewReader(string(gzBytes)))
	if err != nil {
		return false
	}
	defer gr.Close()
	_, _ = io.Copy(w, gr)
	return true
}

func (s *Server) serveIndexHTML(w http.ResponseWriter, r *http.Request) {
	sub, err := fs.Sub(webDistFS, "webdist")
	if err != nil {
		http.NotFound(w, r)
		return
	}
	b, err := fs.ReadFile(sub, "index.html")
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write(b)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]any{"error": err.Error()})
}
