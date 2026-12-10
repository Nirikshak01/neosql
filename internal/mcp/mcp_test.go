package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/Nirikshak01/neosql-ui/internal/agent"
	"github.com/Nirikshak01/neosql-ui/internal/connectors"
)

func TestMCP_ToolsListAndCall(t *testing.T) {
	conn, err := connectors.NewSQLiteConnector("demo", ":memory:", false)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.ExecInit(context.Background(), "CREATE TABLE items (id INTEGER PRIMARY KEY, name TEXT); INSERT INTO items VALUES (1, 'Keyboard');")

	reg := connectors.NewRegistry()
	reg.Add(conn)
	srv := &Server{Runner: &agent.ToolRunner{Registry: reg, Proposals: connectors.NewProposalStore()}}

	in := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{}}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"query","arguments":{"source":"demo","statement":"SELECT * FROM items"}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"apply","arguments":{}}}`,
	}, "\n") + "\n"

	var out bytes.Buffer
	if err := srv.Serve(context.Background(), strings.NewReader(in), &out); err != nil {
		t.Fatal(err)
	}

	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 4 {
		t.Fatalf("expected 4 responses, got %d: %s", len(lines), out.String())
	}
	if strings.Contains(lines[1], `"apply"`) {
		t.Fatalf("tools/list must not expose apply: %s", lines[1])
	}
	if !strings.Contains(lines[2], "Keyboard") {
		t.Fatalf("query tool failed: %s", lines[2])
	}
	var errResp map[string]any
	_ = json.Unmarshal([]byte(lines[3]), &errResp)
	resMap, _ := errResp["result"].(map[string]any)
	if resMap["isError"] != true {
		t.Fatalf("expected error calling forbidden apply tool, got %s", lines[3])
	}
}
