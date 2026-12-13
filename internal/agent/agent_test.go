package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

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
