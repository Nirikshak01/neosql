package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Nirikshak01/neosql-ui/demo"
	"github.com/Nirikshak01/neosql-ui/internal/connectors"
)

func TestToolDefinitions_NoApplyTool(t *testing.T) {
	defs := ToolDefinitions()
	expected := map[string]bool{
		"list_sources":   false,
		"describe":       false,
		"query":          false,
		"propose_change": false,
	}

	for _, d := range defs {
		name := d.Function.Name
		if name == "apply" || name == "apply_change" {
			t.Fatalf("SECURITY VIOLATION: apply tool %q must NEVER be exposed to the model", name)
		}
		if _, ok := expected[name]; !ok {
			t.Fatalf("unexpected tool in model tool list: %q", name)
		}
		expected[name] = true
	}

	for name, seen := range expected {
		if !seen {
			t.Fatalf("missing expected tool %q", name)
		}
	}
}

func TestAgent_RealOpenAICompatibleStream(t *testing.T) {
	conn, err := connectors.NewSQLiteConnector("demo", ":memory:", true)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.ExecInit(context.Background(), "CREATE TABLE customers (id INT PRIMARY KEY, name TEXT); INSERT INTO customers VALUES (1, 'Aarav');")

	reg := connectors.NewRegistry()
	reg.Add(conn)
	runner := &ToolRunner{Registry: reg, Proposals: connectors.NewProposalStore()}

	step := 0
	mockLLM := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Messages []Message `json:"messages"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		w.Header().Set("Content-Type", "text/event-stream")
		flusher := w.(http.Flusher)

		if step == 0 {
			step++
			fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":0,\"id\":\"call_1\",\"type\":\"function\",\"function\":{\"name\":\"query\",\"arguments\":\"{\\\"source\\\":\\\"demo\\\",\\\"statement\\\":\\\"SELECT name FROM customers\\\"}\"}}]}}]}\n\n")
			fmt.Fprint(w, "data: [DONE]\n\n")
			flusher.Flush()
			return
		}

		// Verify tool result reached the second turn
		hasToolResult := false
		for _, m := range body.Messages {
			if m.Role == "tool" && strings.Contains(m.Content, "Aarav") {
				hasToolResult = true
			}
		}
		if !hasToolResult {
			http.Error(w, "missing tool result", http.StatusBadRequest)
			return
		}
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"root = Stack([tbl])\\ntbl = Table([Col(\\\"name\\\", [\\\"Aarav\\\"])])\"}}]}\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
		flusher.Flush()
	}))
	defer mockLLM.Close()

	ag := NewAgent(runner, LLMConfig{
		BaseURL: mockLLM.URL,
		Model:   "test-model",
		APIKey:  "sk-test",
	})

	var streamed strings.Builder
	out, err := ag.Run(context.Background(), "demo", "List customers", nil, nil, func(ev StreamEvent) {
		if ev.Type == "token" {
			streamed.WriteString(ev.Content)
		}
	})
	if err != nil {
		t.Fatalf("Agent.Run failed: %v", err)
	}
	if !strings.Contains(out, "Aarav") || !strings.Contains(streamed.String(), "Table") {
		t.Fatalf("unexpected OpenUI output: %q", out)
	}
}

type leakyConnector struct {
	connectors.Connector
}

func (l *leakyConnector) Query(ctx context.Context, stmt string) (*connectors.QueryResult, error) {
	return nil, fmt.Errorf("dial tcp: postgres://admin:Sup3rS3cr3t!@prod.db:5432/app: connection refused")
}

func TestAgent_NeverLeaksDSNOrPasswordToLLM(t *testing.T) {
	baseConn, err := connectors.NewSQLiteConnector("prod", ":memory:", true)
	if err != nil {
		t.Fatal(err)
	}
	defer baseConn.Close()
	_ = baseConn.ExecInit(context.Background(), "CREATE TABLE t (id INT PRIMARY KEY, secret TEXT); INSERT INTO t VALUES (1, 'row1');")

	reg := connectors.NewRegistry()
	reg.Add(&leakyConnector{Connector: baseConn})
	runner := &ToolRunner{Registry: reg, Proposals: connectors.NewProposalStore(), NoSamples: true}

	var sentBodies []string
	step := 0
	mockLLM := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		b, _ := json.Marshal(body)
		sentBodies = append(sentBodies, string(b))

		w.Header().Set("Content-Type", "text/event-stream")
		flusher := w.(http.Flusher)
		if step == 0 {
			step++
			fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":0,\"id\":\"call_1\",\"type\":\"function\",\"function\":{\"name\":\"query\",\"arguments\":\"{\\\"source\\\":\\\"prod\\\",\\\"statement\\\":\\\"SELECT * FROM t\\\"}\"}}]}}]}\n\n")
			fmt.Fprint(w, "data: [DONE]\n\n")
			flusher.Flush()
			return
		}
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"root = Stack([TextContent(\\\"Done\\\")])\"}}]}\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
		flusher.Flush()
	}))
	defer mockLLM.Close()

	ag := NewAgent(runner, LLMConfig{
		BaseURL: mockLLM.URL,
		Model:   "test-model",
		APIKey:  "sk-test",
	})
	_, err = ag.Run(context.Background(), "prod", "Query t", nil, nil, func(StreamEvent) {})
	if err != nil {
		t.Fatalf("Agent.Run: %v", err)
	}
	for _, body := range sentBodies {
		if strings.Contains(body, "Sup3rS3cr3t!") {
			t.Fatalf("SECURITY VIOLATION: password leaked in LLM request body: %s", body)
		}
	}
}

func TestAgent_SystemPromptHasDateTimezoneDialectAndSchema(t *testing.T) {
	conn, err := connectors.NewSQLiteConnector("demo", ":memory:", true)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.ExecInit(context.Background(), "CREATE TABLE orders (id INT PRIMARY KEY, created_at TEXT);")

	reg := connectors.NewRegistry()
	reg.Add(conn)
	runner := &ToolRunner{Registry: reg, Proposals: connectors.NewProposalStore(), NoSamples: true}

	var sysContent string
	mockLLM := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Messages []Message `json:"messages"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		for _, m := range body.Messages {
			if m.Role == "system" {
				sysContent = m.Content
			}
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"root = Stack([TextContent(\\\"ok\\\")])\"}}]}\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer mockLLM.Close()

	ag := NewAgent(runner, LLMConfig{BaseURL: mockLLM.URL, Model: "m", APIKey: "sk-test"})
	if _, err := ag.Run(context.Background(), "demo", "hi", nil, nil, func(StreamEvent) {}); err != nil {
		t.Fatalf("Run: %v", err)
	}
	today := time.Now().Format("2006-01-02")
	if !strings.Contains(sysContent, today) {
		t.Fatalf("expected system prompt to include today's date %s, got:\n%s", today, sysContent)
	}
	if !strings.Contains(strings.ToLower(sysContent), "sqlite") {
		t.Fatalf("expected system prompt to include DB dialect sqlite, got:\n%s", sysContent)
	}
	if !strings.Contains(strings.ToLower(sysContent), "timezone") {
		t.Fatalf("expected system prompt to include timezone, got:\n%s", sysContent)
	}
	if !strings.Contains(sysContent, "orders") {
		t.Fatalf("expected system prompt to include schema summary with table orders, got:\n%s", sysContent)
	}
}

type countingConnector struct {
	connectors.Connector
	queryCount int
}

func (c *countingConnector) Query(ctx context.Context, stmt string) (*connectors.QueryResult, error) {
	c.queryCount++
	return c.Connector.Query(ctx, stmt)
}

func TestAgent_DeduplicatesRepeatedQueries(t *testing.T) {
	base, err := connectors.NewSQLiteConnector("demo", ":memory:", true)
	if err != nil {
		t.Fatal(err)
	}
	defer base.Close()
	_ = base.ExecInit(context.Background(), "CREATE TABLE t (id INT PRIMARY KEY); INSERT INTO t VALUES (1);")
	cc := &countingConnector{Connector: base}

	reg := connectors.NewRegistry()
	reg.Add(cc)
	runner := &ToolRunner{Registry: reg, Proposals: connectors.NewProposalStore()}

	step := 0
	mockLLM := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		flusher := w.(http.Flusher)
		if step < 2 {
			step++
			fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":0,\"id\":\"call_\" ,\"type\":\"function\",\"function\":{\"name\":\"query\",\"arguments\":\"{\\\"source\\\":\\\"demo\\\",\\\"statement\\\":\\\"SELECT * FROM t\\\"}\"}}]}}]}\n\n")
			fmt.Fprint(w, "data: [DONE]\n\n")
			flusher.Flush()
			return
		}
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"root = Stack([TextContent(\\\"Done\\\")])\"}}]}\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
		flusher.Flush()
	}))
	defer mockLLM.Close()

	ag := NewAgent(runner, LLMConfig{BaseURL: mockLLM.URL, Model: "m", APIKey: "sk-test"})
	if _, err := ag.Run(context.Background(), "demo", "check t", nil, nil, func(StreamEvent) {}); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if cc.queryCount != 1 {
		t.Fatalf("expected repeated identical query to hit DB only once, got %d", cc.queryCount)
	}
}

func TestAgent_FinalStepDisablesToolsAndRendersScreen(t *testing.T) {
	base, err := connectors.NewSQLiteConnector("demo", ":memory:", true)
	if err != nil {
		t.Fatal(err)
	}
	defer base.Close()
	_ = base.ExecInit(context.Background(), "CREATE TABLE t (id INT PRIMARY KEY); INSERT INTO t VALUES (1);")

	reg := connectors.NewRegistry()
	reg.Add(base)
	runner := &ToolRunner{Registry: reg, Proposals: connectors.NewProposalStore()}

	turn := 0
	lastToolsCount := -1
	mockLLM := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Tools []ToolDef `json:"tools"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		turn++
		w.Header().Set("Content-Type", "text/event-stream")
		flusher := w.(http.Flusher)
		if len(body.Tools) > 0 && turn <= 20 {
			lastToolsCount = len(body.Tools)
			stmt := fmt.Sprintf("SELECT %d AS n", turn)
			fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":0,\"id\":\"c%d\",\"type\":\"function\",\"function\":{\"name\":\"query\",\"arguments\":\"{\\\"source\\\":\\\"demo\\\",\\\"statement\\\":\\\"%s\\\"}\"}}]}}]}\n\n", turn, stmt)
			fmt.Fprint(w, "data: [DONE]\n\n")
			flusher.Flush()
			return
		}
		lastToolsCount = len(body.Tools)
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"root = Stack([TextContent(\\\"Final screen\\\")])\"}}]}\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
		flusher.Flush()
	}))
	defer mockLLM.Close()

	ag := NewAgent(runner, LLMConfig{BaseURL: mockLLM.URL, Model: "m", APIKey: "sk-test"})
	out, err := ag.Run(context.Background(), "demo", "give me a this month data", nil, nil, func(StreamEvent) {})
	if err != nil {
		t.Fatalf("expected final step to disable tools and render screen instead of erroring, got err: %v", err)
	}
	if lastToolsCount != 0 {
		t.Fatalf("expected tools to be disabled (0) on final step, got %d", lastToolsCount)
	}
	if !strings.Contains(out, "Final screen") {
		t.Fatalf("expected rendered OpenUI output, got %q", out)
	}
}

func TestAgent_OfflineThisMonthShowsLatestAvailable(t *testing.T) {
	conn, err := connectors.NewSQLiteConnector("demo", ":memory:", true)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if err := conn.ExecInit(context.Background(), demo.ShopSQL); err != nil {
		t.Fatal(err)
	}
	reg := connectors.NewRegistry()
	reg.Add(conn)
	runner := &ToolRunner{Registry: reg, Proposals: connectors.NewProposalStore()}
	ag := NewAgent(runner, LLMConfig{Offline: true})

	out, err := ag.Run(context.Background(), "demo", "give me a this month data", nil, nil, func(StreamEvent) {})
	if err != nil {
		t.Fatalf("offline Run: %v", err)
	}
	thisMonth := time.Now().Format("2006-01")
	if !strings.Contains(out, thisMonth) && !strings.Contains(strings.ToLower(out), "latest") {
		t.Fatalf("expected offline this-month response to mention %s or latest available month, got:\n%s", thisMonth, out)
	}
}

func TestAgent_DeduplicatesProposeChangeErrors(t *testing.T) {
	base, err := connectors.NewSQLiteConnector("demo", ":memory:", false)
	if err != nil {
		t.Fatal(err)
	}
	defer base.Close()
	_ = base.ExecInit(context.Background(), `
		PRAGMA foreign_keys = ON;
		CREATE TABLE customers (id INT PRIMARY KEY, name TEXT);
		CREATE TABLE orders (id INT PRIMARY KEY, customer_id INT REFERENCES customers(id));
		INSERT INTO customers VALUES (1, 'Aarav');
		INSERT INTO orders VALUES (10, 1);
	`)
	reg := connectors.NewRegistry()
	reg.Add(base)
	runner := &ToolRunner{Registry: reg, Proposals: connectors.NewProposalStore()}

	var sawDedupNote bool
	step := 0
	mockLLM := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Messages []Message `json:"messages"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		for _, m := range body.Messages {
			if m.Role == "tool" && strings.Contains(m.Content, "cached_duplicate") {
				sawDedupNote = true
			}
		}
		w.Header().Set("Content-Type", "text/event-stream")
		flusher := w.(http.Flusher)
		if step < 2 {
			step++
			fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":0,\"id\":\"p1\",\"type\":\"function\",\"function\":{\"name\":\"propose_change\",\"arguments\":\"{\\\"source\\\":\\\"demo\\\",\\\"change\\\":{\\\"op\\\":\\\"delete\\\",\\\"target\\\":\\\"customers\\\",\\\"keys\\\":{\\\"id\\\":1}}}\"}}]}}]}\n\n")
			fmt.Fprint(w, "data: [DONE]\n\n")
			flusher.Flush()
			return
		}
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"root = Stack([Callout(\\\"error\\\", \\\"FK Blocked\\\", \\\"Cannot delete customer 1\\\")])\"}}]}\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
		flusher.Flush()
	}))
	defer mockLLM.Close()

	ag := NewAgent(runner, LLMConfig{BaseURL: mockLLM.URL, Model: "m", APIKey: "sk-test"})
	out, err := ag.Run(context.Background(), "demo", "Delete customer #1", nil, nil, func(StreamEvent) {})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if !sawDedupNote {
		t.Fatal("expected repeated propose_change error to be deduplicated with cached_duplicate")
	}
	if !strings.Contains(out, "FK Blocked") {
		t.Fatalf("expected error callout, got %q", out)
	}
}
