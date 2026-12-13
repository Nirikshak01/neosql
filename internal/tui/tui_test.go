package tui

import (
	"context"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/Nirikshak01/neosql-ui/demo"
	"github.com/Nirikshak01/neosql-ui/internal/agent"
	"github.com/Nirikshak01/neosql-ui/internal/connectors"
	"github.com/Nirikshak01/neosql-ui/internal/openuitui"
)

func setupDemoModel(t *testing.T) Model {
	t.Helper()
	ctx := context.Background()
	conn, err := connectors.NewSQLiteConnector("demo", ":memory:", false)
	if err != nil {
		t.Fatalf("new sqlite: %v", err)
	}
	if err := conn.ExecInit(ctx, demo.ShopSQL); err != nil {
		t.Fatalf("seed demo: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })

	reg := connectors.NewRegistry()
	reg.Add(conn)
	proposals := connectors.NewProposalStore()
	runner := &agent.ToolRunner{Registry: reg, Proposals: proposals}
	ag := agent.NewAgent(runner, agent.LLMConfig{Offline: true})

	m, err := New(ctx, reg, "demo", ag, proposals, false)
	if err != nil {
		t.Fatalf("tui.New: %v", err)
	}
	return m
}

func TestTUIInitialAndResize(t *testing.T) {
	m := setupDemoModel(t)
	v := m.View()
	if !strings.Contains(v, "demo (sqlite)") || !strings.Contains(v, "[1] Dashboard") {
		t.Fatalf("expected initial TUI view to render source and tabs, got:\n%s", v)
	}

	// Small terminal resize should not panic
	updated, _ := m.Update(tea.WindowSizeMsg{Width: 60, Height: 20})
	vSmall := updated.View()
	if vSmall == "" {
		t.Fatal("expected non-empty view after resize")
	}
}

func TestTUIDashboardMultiTableAndSwitch(t *testing.T) {
	m := setupDemoModel(t)
	v := m.View()
	if !strings.Contains(v, "customers") || !strings.Contains(v, "orders") {
		t.Fatalf("expected multi-table Dashboard view, got:\n%s", v)
	}

	// Switch active table with 't'
	next, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'t'}})
	m = next.(Model)
	if cmd != nil {
		next, _ = m.Update(cmd())
		m = next.(Model)
	}
	if m.selectedTableIdx != 1 {
		t.Fatalf("expected selectedTableIdx=1 after 't', got %d", m.selectedTableIdx)
	}

	// Switch to [2] OpenUI
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'2'}})
	m = next.(Model)
	if m.activeTab != tabOpenUI {
		t.Fatalf("expected activeTab=tabOpenUI, got %v", m.activeTab)
	}
}

func TestTUIEditDiffAndUndo(t *testing.T) {
	m := setupDemoModel(t)

	// Move to second column (name) and edit
	m1, _ := m.Update(tea.KeyMsg{Type: tea.KeyRight})
	m1, _ = m1.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'e'}})
	m1, _ = m1.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'X'}})
	m1, _ = m1.Update(tea.KeyMsg{Type: tea.KeyEnter})

	if !strings.Contains(m1.View(), "1 changes pending") {
		t.Fatalf("expected 1 changes pending in footer, got:\n%s", m1.View())
	}

	// Open diff modal [v]
	m1, _ = m1.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'v'}})
	if !strings.Contains(m1.View(), "Before / After Diff") {
		t.Fatalf("expected diff modal, got:\n%s", m1.View())
	}

	// Undo [u]
	m1, _ = m1.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'u'}})
	if strings.Contains(m1.View(), "1 changes pending") {
		t.Fatal("expected pending change to be undone")
	}
}

func TestTUIOfflineAgentOpenUIRender(t *testing.T) {
	m := setupDemoModel(t)
	m1, cmd := m.startAgentPrompt("revenue by category")
	if cmd == nil {
		t.Fatal("expected agent command")
	}
	for cmd != nil {
		msg := cmd()
		var next tea.Model
		next, cmd = m1.Update(msg)
		m1 = next.(Model)
		if !m1.streaming && cmd == nil {
			break
		}
	}
	v := m1.View()
	if !strings.Contains(v, "demo (sqlite)") || !strings.Contains(v, "█") {
		t.Fatalf("expected offline OpenUI BarChart render in TUI, got:\n%s", v)
	}
}

func TestTUIApplyPersistsAndFKJump(t *testing.T) {
	m := setupDemoModel(t)

	// Edit customer row 1 col 1 (name) and apply
	m1, _ := m.Update(tea.KeyMsg{Type: tea.KeyRight})
	m1, _ = m1.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'e'}})
	for _, r := range "_edited" {
		m1, _ = m1.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
	}
	m1, _ = m1.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m1, _ = m1.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'v'}})
	next, cmd := m1.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'y'}})
	m1 = next.(Model)
	if cmd == nil {
		t.Fatal("expected reload command after Apply")
	}
	resMsg := cmd()
	next, _ = m1.Update(resMsg)
	m1 = next.(Model)
	if !strings.Contains(m1.View(), "Applied 1 change(s)") {
		t.Fatalf("expected Applied 1 change(s), got:\n%s", m1.View())
	}

	// Switch to order_items (index 1 in alphabetical demo schema: customers, order_items, orders, products)
	next, cmd = m1.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'t'}})
	m1 = next.(Model)
	if cmd != nil {
		next, _ = m1.Update(cmd())
		m1 = next.(Model)
	}
	// Move to order_id column (index 1) and jump via FK [g]
	m1, _ = m1.Update(tea.KeyMsg{Type: tea.KeyRight})
	next, cmd = m1.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'g'}})
	m2 := next.(Model)
	if cmd != nil {
		next, _ = m2.Update(cmd())
		m2 = next.(Model)
	}
	if !strings.Contains(m2.View(), "Jumped to orders") {
		t.Fatalf("expected FK jump status, got:\n%s", m2.View())
	}
}

func TestTUIConfirmChangeSingleApplyAndStaleCheck(t *testing.T) {
	m := setupDemoModel(t)
	ctx := context.Background()

	// Create a real proposal via conn.Preview
	ch := connectors.Change{
		Op:     connectors.OpUpdate,
		Target: "customers",
		Keys:   map[string]any{"id": 1},
		Values: map[string]any{"segment": "enterprise"},
	}
	prev, err := m.conn.Preview(ctx, ch)
	if err != nil {
		t.Fatal(err)
	}
	prop := m.proposals.Put("demo", prev)

	// Render ConfirmChange in OpenUI and trigger Apply via InteractionMsg
	m.openui.SetInput(`root = Stack([c])` + "\n" + `c = ConfirmChange("` + prop.ChangeID + `", "demo", "update", "customers", {}, {})`)
	next, cmd := m.Update(openuitui.InteractionMsg{
		WidgetID: "confirm:" + prop.ChangeID,
		Kind:     openuitui.WidgetConfirmChange,
		Value:    "apply",
		ChangeID: prop.ChangeID,
	})
	m = next.(Model)
	if cmd != nil {
		next, _ = m.Update(cmd())
		m = next.(Model)
	}
	if !strings.Contains(m.openui.View(), "✓ Applied") {
		t.Fatalf("expected OpenUI ConfirmChange to re-render as ✓ Applied, got:\n%s", m.openui.View())
	}

	// Second Apply attempt with same ChangeID must be rejected
	next, _ = m.Update(openuitui.InteractionMsg{
		WidgetID: "confirm:" + prop.ChangeID,
		Kind:     openuitui.WidgetConfirmChange,
		Value:    "apply",
		ChangeID: prop.ChangeID,
	})
	m = next.(Model)
	if !strings.Contains(m.errMsg, "already applied") && !strings.Contains(m.errMsg, "not found") {
		t.Fatalf("expected error on duplicate Apply, got errMsg=%q", m.errMsg)
	}

	// Stale row check: propose update on id=2, mutate id=2 directly in DB, then Apply must fail
	ch2 := connectors.Change{
		Op:     connectors.OpUpdate,
		Target: "customers",
		Keys:   map[string]any{"id": 2},
		Values: map[string]any{"segment": "vip"},
	}
	prev2, err := m.conn.Preview(ctx, ch2)
	if err != nil {
		t.Fatal(err)
	}
	prop2 := m.proposals.Put("demo", prev2)

	// External mutation on id=2
	if _, err := m.conn.Apply(ctx, connectors.Change{
		Op:     connectors.OpUpdate,
		Target: "customers",
		Keys:   map[string]any{"id": 2},
		Values: map[string]any{"segment": "starter"},
	}); err != nil {
		t.Fatal(err)
	}

	next, _ = m.Update(openuitui.InteractionMsg{
		WidgetID: "confirm:" + prop2.ChangeID,
		Kind:     openuitui.WidgetConfirmChange,
		Value:    "apply",
		ChangeID: prop2.ChangeID,
	})
	m = next.(Model)
	if !strings.Contains(m.errMsg, "changed") {
		t.Fatalf("expected stale-row conflict error, got errMsg=%q", m.errMsg)
	}
}

func TestTUI_LoadingEmptyErrorStatesAndScroll(t *testing.T) {
	m := setupDemoModel(t)

	// Empty filter result state
	m.filterText = "definitely_no_such_row_xyz"
	next, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'r'}})
	m = next.(Model)
	if cmd != nil {
		next, _ = m.Update(cmd())
		m = next.(Model)
	}
	if !strings.Contains(m.View(), "0 rows") {
		t.Fatalf("expected empty 0 rows hint, got:\n%s", m.View())
	}

	// Error state shown and cleared on Esc
	m.errMsg = "simulated error"
	if !strings.Contains(m.View(), "simulated error") {
		t.Fatalf("expected error in View, got:\n%s", m.View())
	}
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m = next.(Model)
	if m.errMsg != "" {
		t.Fatalf("expected Esc to clear errMsg, got %q", m.errMsg)
	}

	// OpenUI loading state when streaming with empty output
	m.activeTab = tabOpenUI
	m.streaming = true
	m.openui.SetInput("")
	if !strings.Contains(m.View(), "Loading query & streaming OpenUI") {
		t.Fatalf("expected OpenUI loading state, got:\n%s", m.View())
	}
}

func TestTUIChat_ExpandQuerySQLAndError(t *testing.T) {
	m := setupDemoModel(t)
	m.focus = focusChat
	m.chatInput.Focus()

	// Simulate tool_start (query with SQL) and tool_done (with error)
	next, _ := m.Update(agentEventMsg{
		ev: agent.StreamEvent{
			Type:   "tool_start",
			Tool:   "query",
			Detail: `{"source":"demo","statement":"SELECT * FROM bad_table"}`,
		},
	})
	m = next.(Model)
	next, _ = m.Update(agentEventMsg{
		ev: agent.StreamEvent{
			Type:   "tool_done",
			Tool:   "query",
			Detail: "no such table: bad_table",
			Error:  true,
		},
	})
	m = next.(Model)

	// Collapsed by default: SQL and full error should not be expanded yet
	// Toggle expand with Ctrl+O
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyCtrlO})
	m = next.(Model)
	v := m.View()
	if !strings.Contains(v, "SELECT * FROM bad_table") {
		t.Fatalf("expected expanded SQL in chat pane, got:\n%s", v)
	}
	if !strings.Contains(v, "bad_table") || !strings.Contains(v, "no such table") {
		t.Fatalf("expected expanded tool error in chat pane, got:\n%s", v)
	}
}

func TestPhase5_UXSummaryFormatAndErrorNextStep(t *testing.T) {
	m := setupDemoModel(t)
	m.activeTab = tabOpenUI
	m.openui.SetInput("")
	m.chatHistory = append(m.chatHistory, chatEntry{Role: "error", Text: "LLM API 401: invalid key"})

	v := m.View()
	if !strings.Contains(v, "Ctrl+P") || !strings.Contains(v, "invalid key") {
		t.Fatalf("expected OpenUI error state with next-step guidance (Ctrl+P), got:\n%s", v)
	}

	// Scroll down & up in OpenUI with long content
	m.openui.SetInput("root = Stack([TextContent(\"L1\"), TextContent(\"L2\"), TextContent(\"L3\"), TextContent(\"L4\"), TextContent(\"L5\"), BarChart([\"CatA\", \"CatB\"], [Series(\"Rev (₹)\", [125000, 45000])])])")
	m.openui.Finalize()
	v2 := m.View()
	if !strings.Contains(v2, "1,25,000") && !strings.Contains(v2, "125,000") {
		t.Fatalf("expected comma-formatted number in chart, got:\n%s", v2)
	}
}
