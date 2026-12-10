package tui

import (
	"context"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/Nirikshak01/neosql-ui/demo"
	"github.com/Nirikshak01/neosql-ui/internal/agent"
	"github.com/Nirikshak01/neosql-ui/internal/connectors"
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

func TestTUIRelationsAndGuardedSQL(t *testing.T) {
	m := setupDemoModel(t)

	// Switch to [2] Relations
	m2, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'2'}})
	vRel := m2.View()
	if !strings.Contains(vRel, "┌orders┐") || !strings.Contains(vRel, "┌customers┐") {
		t.Fatalf("expected ER diagram in Relations tab, got:\n%s", vRel)
	}

	// Switch to [3] SQL and run a guarded SELECT
	m3, _ := m2.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'3'}})
	m3, _ = m3.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'i'}})
	for _, r := range "SELECT COUNT(*) AS cnt FROM customers" {
		m3, _ = m3.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
	}
	var cmd tea.Cmd
	m3, cmd = m3.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if cmd == nil {
		t.Fatal("expected SQL execution command")
	}
	resMsg := cmd()
	m3, _ = m3.Update(resMsg)
	vSQL := m3.View()
	if !strings.Contains(vSQL, "cnt") || !strings.Contains(vSQL, "200") {
		t.Fatalf("expected SQL result count 200, got:\n%s", vSQL)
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

	// Open Relations tab [2], press Enter on orders -> customer_id -> customers, then jump via FK
	m2, _ := m1.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'2'}})
	next, cmd = m2.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m2 = next.(Model)
	if cmd != nil {
		next, _ = m2.Update(cmd())
		m2 = next.(Model)
	}
	// Move to customer_id column (index 1) and jump to customers [g]
	m2, _ = m2.Update(tea.KeyMsg{Type: tea.KeyRight})
	next, cmd = m2.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'g'}})
	m2 = next.(Model)
	if cmd != nil {
		next, _ = m2.Update(cmd())
		m2 = next.(Model)
	}
	if !strings.Contains(m2.View(), "Jumped to orders") {
		t.Fatalf("expected FK jump status, got:\n%s", m2.View())
	}
}
