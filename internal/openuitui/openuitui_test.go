package openuitui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

func TestParseStreamingPartialChunks(t *testing.T) {
	chunks := []string{
		`root = Stack([badge, stats, ch`,
		"art])\n",
		`badge = SourceBadge("demo", "sqlite", false)` + "\n",
		`stats = StatRow([{"label": "Orders", "value": "600", "highlight": true}])` + "\n",
		`chart = BarChart(["Hardware", "Audio"], [Series("Revenue", [58200, 44100])])`,
	}

	m := NewModel(80, 40)
	// Chunk 1: incomplete root line
	m.AppendChunk(chunks[0])
	v1 := m.View()
	if !strings.Contains(v1, "badge") {
		t.Fatalf("expected partial root to show unresolved badge placeholder, got:\n%s", v1)
	}

	// Chunks 2-3: badge resolves while stats/chart still pending
	m.AppendChunk(chunks[1] + chunks[2])
	v2 := m.View()
	if !strings.Contains(v2, "demo (sqlite)") {
		t.Fatalf("expected resolved SourceBadge, got:\n%s", v2)
	}

	// Remaining chunks: full render
	m.AppendChunk(chunks[3] + chunks[4])
	v3 := m.View()
	for _, want := range []string{"Orders", "600", "Hardware", "58,200", "█"} {
		if !strings.Contains(v3, want) {
			t.Fatalf("expected %q in final render, got:\n%s", want, v3)
		}
	}
}

func TestRenderTableAndEditableTable(t *testing.T) {
	src := `
root = Stack([tbl, ed, details])
tbl = Table([Col("Name", ["Alice", "Bob"]), Col("Total", [120, 45], "number")])
ed = EditableTable("Edit customers", "demo", "customers", "id", ["id", "name"], [[1, "Alice"]])
details = QueryDetails("demo", "SELECT * FROM customers", 4, 2, false)
`
	out := Render(Parse(src), 80)
	for _, want := range []string{"┌", "Name", "Alice", "120", "Edit customers", "PK: id", "SQL [demo · not executed]"} {
		if !strings.Contains(out, want) {
			t.Fatalf("expected %q in rendered output, got:\n%s", want, out)
		}
	}
}

func TestRenderLineChartAndDiagram(t *testing.T) {
	src := `
root = Stack([hdr, line, diag])
hdr = CardHeader("Monthly Revenue", "2026")
line = LineChart(["Jan", "Feb", "Mar"], [Series("USD", [100, 250, 400])])
diag = Diagram(["┌orders┐", "┌customers┐"])
`
	out := Render(Parse(src), 80)
	for _, want := range []string{"Monthly Revenue", "USD", "min 100", "max 400", "┌orders┐", "▼", "┌customers┐"} {
		if !strings.Contains(out, want) {
			t.Fatalf("expected %q in rendered output, got:\n%s", want, out)
		}
	}
}

func TestInteractiveSelectAndConfirmChange(t *testing.T) {
	src := `
root = Stack([pick, conf])
pick = Form("db", Buttons([Button("Send", Action([]))]), [FormControl("Which one?", Select("pick_db", [SelectItem("pg", "Postgres"), SelectItem("sqlite", "SQLite")]))])
conf = ConfirmChange("chg_1", "demo", "update", "customers", {"email": "old@x.com"}, {"email": "new@x.com"})
`
	m := NewModel(80, 40)
	m.SetProposalLookup(func(id string) (ProposalInfo, bool) {
		if id == "chg_1" {
			return ProposalInfo{
				ChangeID:      "chg_1",
				Source:        "demo",
				Op:            "update",
				Target:        "customers",
				AffectedCount: 1,
				Before:        []map[string]any{{"email": "old@x.com"}},
				After:         []map[string]any{{"email": "new@x.com"}},
			}, true
		}
		return ProposalInfo{}, false
	})
	m.SetInput(src)
	if !m.HasWidgets() {
		t.Fatal("expected interactive widgets to be registered")
	}

	// Move down to SQLite in Select
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyDown})
	var cmd tea.Cmd
	m, cmd = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if cmd == nil {
		t.Fatal("expected Enter on Select to emit InteractionMsg command")
	}
	msg := cmd()
	im, ok := msg.(InteractionMsg)
	if !ok {
		t.Fatalf("expected InteractionMsg, got %T", msg)
	}
	if im.Kind != WidgetSelect || im.Value != "sqlite" {
		t.Fatalf("expected select value sqlite, got %+v", im)
	}

	// Tab to Button, Tab to ConfirmChange
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyTab})
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyTab})
	// Right arrow to Cancel, then Enter
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyRight})
	_, cmd = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if cmd == nil {
		t.Fatal("expected Enter on ConfirmChange to emit InteractionMsg")
	}
	im2, ok := cmd().(InteractionMsg)
	if !ok || im2.Kind != WidgetConfirmChange || im2.Value != "cancel" || im2.ChangeID != "chg_1" {
		t.Fatalf("expected ConfirmChange cancel for chg_1, got %+v", im2)
	}
}

func TestConfirmChangePromptTxtSignature(t *testing.T) {
	src := `
root = Stack([conf])
conf = ConfirmChange("chg_42", "demo", "update", "customers", 1, "Update email", "{\"email\":\"ignored@x.com\"}", "{\"email\":\"ignored2@x.com\"}")
`
	m := NewModel(80, 40)
	m.SetProposalLookup(func(id string) (ProposalInfo, bool) {
		if id == "chg_42" {
			return ProposalInfo{
				ChangeID:      "chg_42",
				Source:        "demo",
				Op:            "update",
				Target:        "customers",
				AffectedCount: 1,
				Before:        []map[string]any{{"email": "old@x.com"}},
				After:         []map[string]any{{"email": "new@x.com"}},
			}, true
		}
		return ProposalInfo{}, false
	})
	m.SetInput(src)
	out := m.View()
	for _, want := range []string{"Proposed UPDATE on demo.customers (1 row)", "- email: old@x.com", "+ email: new@x.com", "[ Apply ]", "[ Cancel ]"} {
		if !strings.Contains(out, want) {
			t.Fatalf("expected %q in ConfirmChange output, got:\n%s", want, out)
		}
	}
}

func TestLiveQueryEvalAndSteps(t *testing.T) {
	src := `
root = Stack([stats, flow, chart, tbl])
q = Query("query", {"source": "store", "statement": "SELECT 'Audio' AS cat, 12000 AS rev"}, {"columns": [], "rows": []})
stats = StatRow([{"label": "Top", "value": "₹" + q.rows[0][1], "highlight": true}])
flow = Steps([StepsItem("categories", "5 rows"), StepsItem("products", "18 rows")])
chart = BarChart(q.rows.cat, [Series("Rev", q.rows.rev)])
tbl = Table([Col("Category", q.rows.cat), Col("Revenue", q.rows.rev, "number")])
`
	m := NewModel(80, 40)
	m.SetQueryExecutor(func(source, stmt string) (map[string]any, error) {
		return map[string]any{
			"columns": []string{"cat", "rev"},
			"rows":    [][]any{{"Audio", float64(12000)}},
		}, nil
	})
	m.SetInput(src)
	out := m.View()
	for _, want := range []string{"₹12000", "1. ● categories", "2. ● products", "Audio", "█"} {
		if !strings.Contains(out, want) {
			t.Fatalf("expected %q in live Query + Steps render, got:\n%s", want, out)
		}
	}
}

func TestConfirmChangeStrictProposalLookup(t *testing.T) {
	// 1. Unknown change_id must show error and NO Apply widget
	m := NewModel(80, 40)
	m.SetProposalLookup(func(id string) (ProposalInfo, bool) {
		if id == "chg_real" {
			return ProposalInfo{
				ChangeID:       "chg_real",
				Source:         "demo",
				Op:             "delete",
				Target:         "parents",
				AffectedCount:  1,
				CascadeDeletes: map[string]int64{"children": 3},
				Before:         []map[string]any{{"id": 1, "email": "real@good.com"}},
				After:          []map[string]any{},
			}, true
		}
		if id == "chg_done" {
			return ProposalInfo{ChangeID: "chg_done", Source: "demo", Op: "update", Target: "customers", Applied: true}, true
		}
		return ProposalInfo{}, false
	})

	m.SetInput(`root = Stack([c])` + "\n" + `c = ConfirmChange("chg_missing", "demo", "update", "customers", {"email":"fake@evil.com"}, {"email":"x"})`)
	if m.HasWidgets() {
		t.Fatal("expected NO interactive Apply widget for missing/invalid change_id")
	}
	if !strings.Contains(m.View(), "not found") && !strings.Contains(m.View(), "expired") {
		t.Fatalf("expected error message for missing change_id, got:\n%s", m.View())
	}

	// 2. Valid change_id must ignore LLM before/after and show ProposalStore before + cascade warning
	m.SetInput(`root = Stack([c])` + "\n" + `c = ConfirmChange("chg_real", "demo", "update", "customers", {"email":"fake@evil.com"}, {"email":"fake2@evil.com"})`)
	v := m.View()
	if strings.Contains(v, "fake@evil.com") || !strings.Contains(v, "real@good.com") || !strings.Contains(v, "children (3") {
		t.Fatalf("expected real ProposalStore preview & cascade count, ignoring LLM before/after, got:\n%s", v)
	}
	if !m.HasWidgets() {
		t.Fatal("expected Apply/Cancel widget for valid pending proposal")
	}

	// 3. Applied proposal must show "✓ Applied" and NO Apply widget
	m.SetInput(`root = Stack([c])` + "\n" + `c = ConfirmChange("chg_done", "demo", "update", "customers", {}, {})`)
	if !strings.Contains(m.View(), "✓ Applied") || m.HasWidgets() {
		t.Fatalf("expected ✓ Applied and no widgets, got:\n%s", m.View())
	}
}

func TestBuiltins_MathArrayAndUnsupportedError(t *testing.T) {
	src := `
root = Stack([s, f, u])
nums = [10, 20, 30]
items = [{"name": "B", "score": 20}, {"name": "A", "score": 10}, {"name": "C", "score": 30}]
filtered = @Filter(items, "score", ">=", 20)
sorted = @Sort(filtered, "score", "desc")
s = TextContent("sum=" + @Sum(nums) + " avg=" + @Avg(nums) + " min=" + @Min(nums) + " max=" + @Max(nums) + " rnd=" + @Round(3.6) + " abs=" + @Abs(-5) + " flr=" + @Floor(3.9) + " cil=" + @Ceil(3.1))
f = TextContent("first=" + @First(sorted.name) + " last=" + @Last(sorted.name))
u = @DoesNotExist(nums)
`
	out := Render(Parse(src), 80)
	for _, want := range []string{"sum=60", "avg=20", "min=10", "max=30", "rnd=4", "abs=5", "flr=3", "cil=4", "first=C", "last=B", "Unsupported"} {
		if !strings.Contains(out, want) {
			t.Fatalf("expected %q in builtins output, got:\n%s", want, out)
		}
	}
}

func TestQueryDetails_UsesRealExecutionMetrics(t *testing.T) {
	src := `
root = Stack([q, d])
q = Query("query", {"source": "demo", "statement": "SELECT 1"}, {"columns": [], "rows": []})
d = QueryDetails("demo", "SELECT 1", 999, 888, true)
`
	m := NewModel(80, 30)
	m.SetQueryExecutor(func(source, stmt string) (map[string]any, error) {
		return map[string]any{
			"columns":    []string{"one"},
			"rows":       [][]any{{float64(1)}, {float64(2)}},
			"elapsed_ms": int64(7),
			"truncated":  false,
		}, nil
	})
	m.SetInput(src)
	out := m.View()
	if strings.Contains(out, "999ms") || strings.Contains(out, "888 rows") {
		t.Fatalf("QueryDetails must NOT trust LLM-supplied 999ms/888 rows, got:\n%s", out)
	}
	if !strings.Contains(out, "7ms") || !strings.Contains(out, "2 rows") {
		t.Fatalf("expected real execution 7ms · 2 rows in QueryDetails, got:\n%s", out)
	}
}

func TestMarkdownHeadingAndBold(t *testing.T) {
	src := `root = Stack([TextContent("### Top Summary\nTotal is **₹6,000** today.")])`
	out := Render(Parse(src), 80)
	if strings.Contains(out, "###") || strings.Contains(out, "**") {
		t.Fatalf("expected raw ### and ** to be rendered, not literal, got:\n%s", out)
	}
	if !strings.Contains(out, "Top Summary") || !strings.Contains(out, "₹6,000") {
		t.Fatalf("expected heading and bold text content, got:\n%s", out)
	}
}

func TestAllComponents_NormalEmptyErrorSmallTerminal(t *testing.T) {
	cases := []struct {
		name string
		src  string
	}{
		{"StatRow_Normal", `root = Stack([StatRow([{"label":"Orders","value":"22"}])])`},
		{"StatRow_Empty", `root = Stack([StatRow([])])`},
		{"Table_Normal", `root = Stack([Table([Col("A", ["x"]), Col("B", [1], "number")])])`},
		{"Table_Empty", `root = Stack([Table([])])`},
		{"BarChart_Normal", `root = Stack([BarChart(["A"], [Series("S", [10])])])`},
		{"BarChart_Empty", `root = Stack([BarChart([], [])])`},
		{"LineChart_Normal", `root = Stack([LineChart(["A","B"], [Series("S", [10,20])])])`},
		{"LineChart_Empty", `root = Stack([LineChart([], [])])`},
		{"PieChart_Normal", `root = Stack([PieChart(["A","B"], [30,70])])`},
		{"PieChart_Empty", `root = Stack([PieChart([], [])])`},
		{"Form_Select_Normal", `root = Stack([Form("f", Buttons([Button("Go", Action([]))]), [FormControl("Pick", Select("s", [SelectItem("1","One")]))])])`},
		{"Form_Select_Empty", `root = Stack([Form("f", Buttons([]), [FormControl("Pick", Select("s", []))])])`},
		{"Diagram_Normal", `root = Stack([Diagram(["A", "B"])])`},
		{"Diagram_Empty", `root = Stack([Diagram([])])`},
		{"Unknown_Error", `root = Stack([NonExistentWidget("x")])`},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			for _, w := range []int{80, 30} {
				out := Render(Parse(tc.src), w)
				if out == "" {
					t.Fatalf("%s at width=%d rendered empty string", tc.name, w)
				}
			}
		})
	}
}

func TestTableAndChart_NamedColumnsVsRowIndexError(t *testing.T) {
	queryFn := func(source, stmt string) (map[string]any, error) {
		return map[string]any{
			"columns": []string{"id", "customer_name", "total_amount"},
			"rows": [][]any{
				{1, "Rohan Kapoor", 27600},
				{2, "Aarav Sharma", 15400},
			},
			"elapsed_ms": 1,
			"truncated":  false,
		}, nil
	}

	// 1. Mistaken rows[0] indexing in Col must be rejected with clear error
	badSrc := `
data = Query("query", {"source": "store", "statement": "SELECT id, customer_name, total_amount FROM orders"}, {"columns": [], "rows": []})
tbl = Table([Col("Order ID", data.rows[0]), Col("Customer", data.rows[1])])
root = Stack([tbl])
`
	badCtx := &RenderContext{
		Program: Parse(badSrc),
		Width:   90,
		QueryFn: queryFn,
	}
	badOut := RenderWithContext(badCtx)
	if !strings.Contains(badOut, "rows[0]") && !strings.Contains(badOut, "named column") {
		t.Fatalf("expected explicit error rejecting data.rows[0] in Col, got:\n%s", badOut)
	}

	// 2. Named column plucking data.rows.<col> renders each column properly
	goodSrc := `
data = Query("query", {"source": "store", "statement": "SELECT id, customer_name, total_amount FROM orders"}, {"columns": [], "rows": []})
tbl = Table([Col("Order ID", data.rows.id, "number"), Col("Customer", data.rows.customer_name), Col("Amount (₹)", data.rows.total_amount, "number")])
chart = BarChart(data.rows.customer_name, [Series("Amount (₹)", data.rows.total_amount)])
root = Stack([tbl, chart])
`
	goodCtx := &RenderContext{
		Program: Parse(goodSrc),
		Width:   90,
		QueryFn: queryFn,
	}
	goodOut := RenderWithContext(goodCtx)
	if !strings.Contains(goodOut, "Rohan Kapoor") || !strings.Contains(goodOut, "Aarav Sharma") || !strings.Contains(goodOut, "27,600") {
		t.Fatalf("expected named columns table and chart to render values, got:\n%s", goodOut)
	}
}
