package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/ember-db/ember/internal/agent"
	"github.com/ember-db/ember/internal/connectors"
)

func TestStudioTableRowsPaginationFilterAndChildren(t *testing.T) {
	dir := t.TempDir()
	ts, _ := NewTokenStore(dir)
	vs, _ := NewViewStore(dir)

	conn, err := connectors.NewSQLiteConnector("demo", ":memory:", false)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	sqlBytes, _ := os.ReadFile("../../demo/shop.sql")
	if err := conn.ExecInit(context.Background(), string(sqlBytes)); err != nil {
		t.Fatal(err)
	}

	reg := connectors.NewRegistry()
	reg.Add(conn)
	runner := &agent.ToolRunner{Registry: reg, Proposals: connectors.NewProposalStore()}
	srv := NewServer(reg, agent.NewAgent(runner, agent.LLMConfig{}), ts, vs, false)

	// Paginated orders (limit=50, page=1)
	req := httptest.NewRequest(http.MethodGet, "/api/sources/demo/tables/orders/rows?page=1&limit=50&sort=id&dir=desc", nil)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("rows status %d: %s", rec.Code, rec.Body.String())
	}
	var resp tableRowsResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if len(resp.Rows) != 50 || resp.TotalRows != 600 || !resp.HasPrimaryKey {
		t.Fatalf("unexpected rows response: len=%d total=%d pk=%v", len(resp.Rows), resp.TotalRows, resp.HasPrimaryKey)
	}

	// Children of customers -> should include orders
	req2 := httptest.NewRequest(http.MethodGet, "/api/sources/demo/tables/customers/children", nil)
	rec2 := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec2, req2)
	if rec2.Code != 200 {
		t.Fatalf("children status %d: %s", rec2.Code, rec2.Body.String())
	}
	var chResp struct {
		Children []ChildRef `json:"children"`
	}
	_ = json.Unmarshal(rec2.Body.Bytes(), &chResp)
	if len(chResp.Children) == 0 || chResp.Children[0].Table != "orders" {
		t.Fatalf("expected orders as child of customers, got %+v", chResp.Children)
	}
}

func TestServerTokenAuthAndRateLimit(t *testing.T) {
	dir := t.TempDir()
	ts, _ := NewTokenStore(dir)
	vs, _ := NewViewStore(dir)
	reg := connectors.NewRegistry()
	runner := &agent.ToolRunner{Registry: reg, Proposals: connectors.NewProposalStore()}
	srv := NewServer(reg, agent.NewAgent(runner, agent.LLMConfig{}), ts, vs, false)
	srv.ServerToken = "secret-test-token"
	srv.AllowCORS = false

	// Unauthenticated -> 401
	req := httptest.NewRequest(http.MethodGet, "/api/sources", nil)
	req.RemoteAddr = "203.0.113.9:1234"
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 without token, got %d", rec.Code)
	}

	// First visit with ?token=... -> sets cookie and redirects
	req2 := httptest.NewRequest(http.MethodGet, "/?token=secret-test-token", nil)
	req2.RemoteAddr = "203.0.113.9:1234"
	rec2 := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusFound {
		t.Fatalf("expected 302 redirect on ?token=, got %d", rec2.Code)
	}
	cookies := rec2.Result().Cookies()
	if len(cookies) == 0 || cookies[0].Name != "ember_session" {
		t.Fatalf("expected ember_session cookie, got %+v", cookies)
	}

	// Subsequent request using cookie -> 200
	req3 := httptest.NewRequest(http.MethodGet, "/api/sources", nil)
	req3.AddCookie(cookies[0])
	rec3 := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec3, req3)
	if rec3.Code != http.StatusOK {
		t.Fatalf("expected 200 with session cookie, got %d", rec3.Code)
	}

	// Rate limit after 10 bad tokens
	for i := 0; i < 10; i++ {
		bad := httptest.NewRequest(http.MethodGet, "/api/sources", nil)
		bad.RemoteAddr = "203.0.113.88:5555"
		bad.Header.Set("Authorization", "Bearer wrong")
		brec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(brec, bad)
	}
	blocked := httptest.NewRequest(http.MethodGet, "/api/sources", nil)
	blocked.RemoteAddr = "203.0.113.88:5555"
	brec2 := httptest.NewRecorder()
	srv.Handler().ServeHTTP(brec2, blocked)
	if brec2.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429 rate limit, got %d", brec2.Code)
	}
}
