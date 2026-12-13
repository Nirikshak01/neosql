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

func TestSkillLoading_CorePlusConnectedDialectOnly(t *testing.T) {
	cases := []struct {
		engine   string
		isCSV    bool
		wantTag  string
		forbid   []string
	}{
		{"sqlite", false, "DIALECT: SQLITE", []string{"DIALECT: POSTGRES", "DIALECT: MYSQL", "DIALECT: MONGODB", "DIALECT: CSV"}},
		{"postgres", false, "DIALECT: POSTGRES", []string{"DIALECT: SQLITE", "DIALECT: MYSQL", "DIALECT: MONGODB", "DIALECT: CSV"}},
		{"mysql", false, "DIALECT: MYSQL", []string{"DIALECT: SQLITE", "DIALECT: POSTGRES", "DIALECT: MONGODB", "DIALECT: CSV"}},
		{"mongo", false, "DIALECT: MONGODB", []string{"DIALECT: SQLITE", "DIALECT: POSTGRES", "DIALECT: MYSQL", "DIALECT: CSV"}},
		{"sqlite", true, "DIALECT: CSV", []string{"DIALECT: POSTGRES", "DIALECT: MYSQL", "DIALECT: MONGODB"}},
	}

	for _, tc := range cases {
		out := LoadDialectSkills(tc.engine, tc.isCSV)
		if !strings.Contains(out, "CORE DATABASE RULES") {
			t.Fatalf("%s (csv=%v): missing core rules", tc.engine, tc.isCSV)
		}
		if !strings.Contains(out, tc.wantTag) {
			t.Fatalf("%s (csv=%v): missing %s", tc.engine, tc.isCSV, tc.wantTag)
		}
		for _, bad := range tc.forbid {
			if strings.Contains(out, bad) {
				t.Fatalf("%s (csv=%v): should NOT include %s", tc.engine, tc.isCSV, bad)
			}
		}
	}
}

func TestAgent_SystemPromptInjectsOnlyConnectedSkill(t *testing.T) {
	conn, err := connectors.NewSQLiteConnector("demo", ":memory:", true)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.ExecInit(context.Background(), "CREATE TABLE items (id INT PRIMARY KEY, name TEXT);")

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
	if _, err := ag.Run(context.Background(), "demo", "check", nil, nil, func(StreamEvent) {}); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if !strings.Contains(sysContent, "CORE DATABASE RULES") || !strings.Contains(sysContent, "DIALECT: SQLITE") {
		t.Fatalf("expected core + sqlite skill in system prompt")
	}
	if strings.Contains(sysContent, "DIALECT: POSTGRES") || strings.Contains(sysContent, "DIALECT: MONGODB") {
		t.Fatalf("unexpected non-sqlite dialect skill in system prompt")
	}
}
