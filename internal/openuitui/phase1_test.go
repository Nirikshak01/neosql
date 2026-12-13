package openuitui

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestPromptTxt_OnlySupportedComponents(t *testing.T) {
	promptPath := filepath.Join("..", "agent", "prompt.txt")
	b, err := os.ReadFile(promptPath)
	if err != nil {
		t.Fatalf("read prompt.txt: %v", err)
	}

	supported := SupportedComponents()
	// Match component signatures at start of line inside ## Component Signatures, e.g. "Stack(children: ..."
	reSig := regexp.MustCompile(`^([A-Z][A-Za-z0-9_]*)\(`)
	inComponents := false
	for _, line := range strings.Split(string(b), "\n") {
		trim := strings.TrimSpace(line)
		if strings.HasPrefix(trim, "## Component Signatures") {
			inComponents = true
			continue
		}
		if inComponents && strings.HasPrefix(trim, "## ") {
			break
		}
		if !inComponents {
			continue
		}
		if m := reSig.FindStringSubmatch(trim); len(m) == 2 {
			name := m[1]
			if !supported[name] {
				t.Errorf("prompt.txt documents component %q which is NOT supported by openuitui renderer", name)
			}
		}
	}
}

func TestFallback_UnknownComponentAndIncompleteStreamWithQueryData(t *testing.T) {
	queryFn := func(source, stmt string) (map[string]any, error) {
		return map[string]any{
			"columns":    []string{"id", "name", "total"},
			"rows":       [][]any{{1, "Rohan", 500}, {2, "Aarav", 800}},
			"elapsed_ms": 2,
			"truncated":  false,
		}, nil
	}

	// 1. Unknown component (e.g. StatCardGroup) with live Query data -> must render simple Table fallback, not get stuck on Unsupported
	srcUnknown := `
q = Query("query", {"source": "demo", "statement": "SELECT id, name, total FROM orders"}, {"columns": [], "rows": []})
cards = StatCardGroup([q])
root = Stack([cards])
`
	m := NewModel(80, 24)
	m.SetQueryExecutor(queryFn)
	m.SetInput(srcUnknown)
	m.Finalize()
	out := m.View()
	if strings.Contains(out, "[Unsupported:") {
		t.Fatalf("expected query data fallback table instead of [Unsupported:] when query data exists, got:\n%s", out)
	}
	if !strings.Contains(out, "Rohan") || !strings.Contains(out, "Aarav") {
		t.Fatalf("expected fallback table to display query rows, got:\n%s", out)
	}

	// 2. Incomplete stream (truncated Tabs / QueryDetails) after Finalize -> no "streaming..." stuck, renders data
	srcPartial := `
q = Query("query", {"source": "demo", "statement": "SELECT id, name, total FROM orders"}, {"columns": [], "rows": []})
tabs = Tabs([TabItem("t1", "Orders", [Table([Col("Name", q.rows.name), Col("Total", q.rows.total, "number")])]), TabItem("t2", "Broken", [QueryDetails("demo", "SELECT`
	m2 := NewModel(80, 24)
	m2.SetQueryExecutor(queryFn)
	m2.SetInput(srcPartial)
	m2.Finalize()
	out2 := m2.View()
	if strings.Contains(out2, "streaming…") {
		t.Fatalf("expected Finalize() to clear streaming indicator, got:\n%s", out2)
	}
	if !strings.Contains(out2, "Rohan") {
		t.Fatalf("expected partial stream with query data to still render rows, got:\n%s", out2)
	}
}

func TestRegression_EmptySumAndBadChartLabels(t *testing.T) {
	// Empty @Sum([]) must evaluate cleanly to 0
	srcSum := `root = Stack([TextContent("Sum: " + @Sum([]))])`
	outSum := Render(Parse(srcSum), 60)
	if !strings.Contains(outSum, "Sum: 0") {
		t.Fatalf("expected @Sum([]) to render 'Sum: 0', got:\n%s", outSum)
	}

	// Bad chart labels (non-array / empty / mismatched) must not panic
	for _, bad := range []string{
		`root = Stack([BarChart("not-an-array", [Series("S", [1, 2])])])`,
		`root = Stack([LineChart([], [Series("S", [1, 2])])])`,
		`root = Stack([PieChart(["A", "B"], "bad-values")])`,
	} {
		out := Render(Parse(bad), 60)
		if out == "" {
			t.Fatalf("expected non-empty safe output for bad chart %s", bad)
		}
	}
}

func TestPhase1_AllComponentsMatrix(t *testing.T) {
	cases := []struct {
		name      string
		realSrc   string
		emptySrc  string
		longSrc   string
		wantInAll bool
	}{
		{
			name:     "Table",
			realSrc:  `root = Stack([Table([Col("Name", ["Aarav", "Rohan"]), Col("Amt", [100, 200], "number")])])`,
			emptySrc: `root = Stack([Table([Col("Name", []), Col("Amt", [], "number")])])`,
			longSrc:  `root = Stack([Table([Col("Name", ["VeryLongCustomerNameThatExceedsNarrowTerminalWidthEasily"]), Col("Amt", [9999999], "number")])])`,
		},
		{
			name:     "BarChart",
			realSrc:  `root = Stack([BarChart(["Jan", "Feb"], [Series("Rev", [100, 250])])])`,
			emptySrc: `root = Stack([BarChart([], [Series("Rev", [])])])`,
			longSrc:  `root = Stack([BarChart(["SuperLongCategoryLabelOne", "SuperLongCategoryLabelTwo"], [Series("RevenueSeriesLongName", [1200, 3400])])])`,
		},
		{
			name:     "LineChart",
			realSrc:  `root = Stack([LineChart(["D1", "D2", "D3"], [Series("Orders", [10, 25, 18])])])`,
			emptySrc: `root = Stack([LineChart([], [Series("Orders", [])])])`,
			longSrc:  `root = Stack([LineChart(["2026-01-Long-Label", "2026-02-Long-Label"], [Series("CumulativeLongSeries", [100, 500])])])`,
		},
		{
			name:     "PieChart",
			realSrc:  `root = Stack([PieChart(["Pro", "Free"], [70, 30])])`,
			emptySrc: `root = Stack([PieChart([], [])])`,
			longSrc:  `root = Stack([PieChart(["EnterpriseVeryLongSegmentName", "StarterVeryLongSegmentName"], [60, 40])])`,
		},
		{
			name:     "StatRow",
			realSrc:  `root = Stack([StatRow([{"label": "Total", "value": "₹1,200", "highlight": true}, {"label": "Orders", "value": "22"}])])`,
			emptySrc: `root = Stack([StatRow([])])`,
			longSrc:  `root = Stack([StatRow([{"label": "VeryLongMetricLabelNameHere", "value": "₹99,99,999.00", "delta": "+123.45%", "highlight": true}])])`,
		},
		{
			name:     "ConfirmChange",
			realSrc:  `root = Stack([ConfirmChange("chg_missing", "demo", "update", "orders", 1, "Update order")])`,
			emptySrc: `root = Stack([ConfirmChange("", "", "update", "", 0, "")])`,
			longSrc:  `root = Stack([ConfirmChange("chg_very_long_id_1234567890", "demo", "delete", "very_long_table_name_orders", 1, "Long summary text describing the proposed change")])`,
		},
		{
			name:     "Form",
			realSrc:  `root = Stack([Form("edit", Buttons([Button("Save")]), [FormControl("Status", Select("status", [SelectItem("paid", "Paid"), SelectItem("pending", "Pending")]))])])`,
			emptySrc: `root = Stack([Form("empty", Buttons([]), [])])`,
			longSrc:  `root = Stack([Form("long_form_name", Buttons([Button("SubmitVeryLongButtonLabelText")]), [FormControl("VeryLongFormFieldLabelText", Select("s", [SelectItem("v", "VeryLongOptionLabelTextHere")]))])])`,
		},
		{
			name:     "Select",
			realSrc:  `root = Stack([Select("plan", [SelectItem("pro", "Pro"), SelectItem("free", "Free")])])`,
			emptySrc: `root = Stack([Select("plan", [])])`,
			longSrc:  `root = Stack([Select("plan", [SelectItem("ent", "EnterprisePlanWithVeryLongDisplayLabelForNarrowTerminals")])])`,
		},
		{
			name:     "Tabs",
			realSrc:  `root = Stack([Tabs([TabItem("a", "Overview", [TextContent("Tab A")]), TabItem("b", "Details", [TextContent("Tab B")])])])`,
			emptySrc: `root = Stack([Tabs([])])`,
			longSrc:  `root = Stack([Tabs([TabItem("a", "VeryLongTabTitleOne", [TextContent("VeryLongBodyContentTextWithoutSpacesToTestWrappingAndTruncation")]), TabItem("b", "VeryLongTabTitleTwo", [TextContent("B")])])])`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			for variant, src := range map[string]string{
				"real":  tc.realSrc,
				"empty": tc.emptySrc,
				"long":  tc.longSrc,
			} {
				for _, w := range []int{80, 30} {
					out := Render(Parse(src), w)
					if variant == "real" && strings.TrimSpace(out) == "" {
						t.Fatalf("%s (%s, w=%d) rendered empty", tc.name, variant, w)
					}
					// Must never panic on empty/long/small
					_ = out
				}
			}
		})
	}
}
