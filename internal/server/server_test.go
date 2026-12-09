package server

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/ember-db/ember/internal/agent"
	"github.com/ember-db/ember/internal/connectors"
)

func TestTokenLifecycleAndScope(t *testing.T) {
	dir := t.TempDir()
	ts, err := NewTokenStore(dir)
	if err != nil {
		t.Fatalf("NewTokenStore: %v", err)
	}

	raw, tok, err := ts.Create("demo", true, "https://app.example.com", 24*time.Hour)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}

	// Valid read
	if _, err := ts.Validate(raw, "https://app.example.com", "demo", false); err != nil {
		t.Fatalf("expected valid read: %v", err)
	}
	// Denied write on read-only token
	if _, err := ts.Validate(raw, "https://app.example.com", "demo", true); err == nil {
		t.Fatalf("expected write to be denied on read-only token")
	}
	// Denied wrong origin
	if _, err := ts.Validate(raw, "https://evil.com", "demo", false); err == nil {
		t.Fatalf("expected wrong origin to be denied")
	}
	// Denied wrong source
	if _, err := ts.Validate(raw, "https://app.example.com", "prod", false); err == nil {
		t.Fatalf("expected wrong source to be denied")
	}
	// Revoke
	if err := ts.Revoke(tok.ID); err != nil {
		t.Fatalf("Revoke: %v", err)
	}
	if _, err := ts.Validate(raw, "https://app.example.com", "demo", false); err == nil {
		t.Fatalf("expected revoked token to be denied")
	}
}

func TestServerBatchProposeAndApply(t *testing.T) {
	dir := t.TempDir()
	ts, _ := NewTokenStore(dir)
	vs, _ := NewViewStore(dir)

	conn, err := connectors.NewSQLiteConnector("demo", ":memory:", false)
	if err != nil {
		t.Fatalf("sqlite: %v", err)
	}
	defer conn.Close()
	sqlBytes, _ := os.ReadFile("../../demo/shop.sql")
	if err := conn.ExecInit(context.Background(), string(sqlBytes)); err != nil {
		t.Fatalf("ExecInit: %v", err)
	}

	reg := connectors.NewRegistry()
	reg.Add(conn)
	runner := &agent.ToolRunner{Registry: reg, Proposals: connectors.NewProposalStore()}
	ag := agent.NewAgent(runner, agent.LLMConfig{})
	srv := NewServer(reg, ag, ts, vs, false)

	// Batch propose
	body, _ := json.Marshal(map[string]any{
		"source": "demo",
		"changes": []connectors.Change{
			{
				Op:     connectors.OpUpdate,
				Target: "customers",
				Keys:   map[string]any{"id": 1},
				Values: map[string]any{"segment": "enterprise"},
			},
		},
	})
	req := httptest.NewRequest(http.MethodPost, "/api/changes/batch-propose", bytes.NewReader(body))
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("batch-propose status %d: %s", rec.Code, rec.Body.String())
	}
	var propResp struct {
		ChangeID      string `json:"change_id"`
		AffectedCount int64  `json:"affected_count"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &propResp)
	if propResp.AffectedCount != 1 {
		t.Fatalf("expected affected_count=1, got %d", propResp.AffectedCount)
	}

	// Apply
	applyBody, _ := json.Marshal(map[string]any{"change_id": propResp.ChangeID})
	req2 := httptest.NewRequest(http.MethodPost, "/api/changes/apply", bytes.NewReader(applyBody))
	rec2 := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec2, req2)
	if rec2.Code != 200 {
		t.Fatalf("apply status %d: %s", rec2.Code, rec2.Body.String())
	}
}
