package openuitui

import (
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/charmbracelet/lipgloss"
)

// WidgetKind identifies an interactive widget extracted from an OpenUI Lang program.
type WidgetKind string

const (
	WidgetSelect        WidgetKind = "select"
	WidgetRadio         WidgetKind = "radio"
	WidgetConfirmChange WidgetKind = "confirm_change"
	WidgetButton        WidgetKind = "button"
)

// Option represents a selectable item inside a Select or RadioGroup.
type Option struct {
	Value string
	Label string
}

// WidgetState describes an interactive widget in the rendered UI.
type WidgetState struct {
	ID       string
	Kind     WidgetKind
	Label    string
	Options  []Option
	Selected int
	// ConfirmChange fields
	ChangeID string
	Source   string
	Op       string
	Target   string
}

// ProposalInfo is the authoritative preview state from ProposalStore.
type ProposalInfo struct {
	ChangeID       string
	Source         string
	Op             string
	Target         string
	AffectedCount  int64
	CascadeDeletes map[string]int64
	Before         []map[string]any
	After          []map[string]any
	Applied        bool
}

// ProposalLookup resolves a change_id against the authoritative ProposalStore.
type ProposalLookup func(changeID string) (ProposalInfo, bool)

// QueryExecutor executes a live read-only query referenced by OpenUI Query() calls.
type QueryExecutor func(source, statement string) (map[string]any, error)

// SupportedComponents returns the exact set of OpenUI Lang components and item helpers
// that the pure-Go terminal renderer actually draws.
func SupportedComponents() map[string]bool {
	return map[string]bool{
		"Stack":                 true,
		"Card":                  true,
		"CardHeader":            true,
		"InlineHeader":          true,
		"TextContent":           true,
		"MarkDownRenderer":      true,
		"Callout":               true,
		"TextCallout":           true,
		"CodeBlock":             true,
		"Separator":             true,
		"SourceBadge":           true,
		"StatRow":               true,
		"Table":                 true,
		"Col":                   true,
		"EditableTable":         true,
		"ConfirmChange":         true,
		"BarChart":              true,
		"HorizontalBarChart":    true,
		"LineChart":             true,
		"AreaChart":             true,
		"Series":                true,
		"PieChart":              true,
		"SingleStackedBarChart": true,
		"RadialChart":           true,
		"QueryDetails":          true,
		"Form":                  true,
		"FormControl":           true,
		"Select":                true,
		"SelectItem":            true,
		"RadioGroup":            true,
		"RadioItem":             true,
		"Button":                true,
		"Buttons":               true,
		"Diagram":               true,
		"FlowDiagram":           true,
		"Query":                 true,
		"Steps":                 true,
		"StepsItem":             true,
		"Tabs":                  true,
		"TabItem":               true,
	}
}

// RenderContext holds state during a single render pass.
type RenderContext struct {
	Program        *Program
	Width          int
	FocusedIdx     int
	WidgetStates   map[string]*WidgetState
	Widgets        []*WidgetState
	QueryFn        QueryExecutor
	QueryCache     map[string]Node
	ProposalLookup ProposalLookup
	Locals         map[string]Node
	Finalized      bool
}

// Render renders a parsed Program to a Lip Gloss string for the given terminal width.
func Render(prog *Program, width int) string {
	ctx := &RenderContext{
		Program:      prog,
		Width:        maxInt(width, 30),
		FocusedIdx:   -1,
		WidgetStates: make(map[string]*WidgetState),
	}
	return RenderWithContext(ctx)
}

// RenderWithContext renders using an existing RenderContext (preserving interactive widget state).
func RenderWithContext(ctx *RenderContext) string {
	if ctx.Program == nil {
		return ""
	}
	if ctx.Width < 30 {
		ctx.Width = 30
	}
	ctx.Widgets = nil

	// Pre-evaluate Query() bindings so QueryCache is populated even if root is partial or uses an unknown component.
	for _, k := range ctx.Program.Order {
		if b, exists := ctx.Program.Bindings[k]; exists && b.Kind == KindCall && b.Name == "Query" {
			_ = ctx.evalQueryCall(b, make(map[string]bool))
		}
	}

	root, ok := ctx.Program.Bindings["root"]
	if !ok {
		if len(ctx.Program.Order) == 0 {
			return ""
		}
		// Evaluate any Query bindings first, then render bindings in order if root hasn't been seen yet
		var parts []string
		for _, k := range ctx.Program.Order {
			if rendered := ctx.renderNode(ctx.Program.Bindings[k], ctx.Width, make(map[string]bool)); rendered != "" {
				parts = append(parts, rendered)
			}
		}
		out := strings.Join(parts, "\n\n")
		if len(ctx.QueryCache) > 0 && (strings.TrimSpace(out) == "" || strings.Contains(out, "[Unsupported:")) {
			if fb := renderQueryCacheFallback(ctx.QueryCache, ctx.Width); fb != "" {
				return fb
			}
		}
		return out
	}

	out := ctx.renderNode(root, ctx.Width, make(map[string]bool))
	if len(ctx.QueryCache) > 0 && (strings.TrimSpace(out) == "" || strings.Contains(out, "[Unsupported:")) {
		if fb := renderQueryCacheFallback(ctx.QueryCache, ctx.Width); fb != "" {
			return fb
		}
	}
	if ctx.Program.Partial && !ctx.Finalized {
		out += "\n" + styleMuted.Render("▌ streaming…")
	}
	return out
}

func renderQueryCacheFallback(cache map[string]Node, width int) string {
	for _, node := range cache {
		colsNode, okC := node.Fields["columns"]
		rowsNode, okR := node.Fields["rows"]
		if !okC || !okR || colsNode.Kind != KindArray || len(colsNode.Items) == 0 {
			continue
		}
		headers := make([]string, len(colsNode.Items))
		for i, c := range colsNode.Items {
			headers[i] = c.Str
		}
		var rows [][]string
		for _, rNode := range rowsNode.Items {
			row := make([]string, len(headers))
			for ci := range headers {
				if ci < len(rNode.Items) {
					row[ci] = nodeScalarString(rNode.Items[ci])
				}
			}
			rows = append(rows, row)
		}
		return renderGridTable(headers, rows, make([]bool, len(headers)), width, 20)
	}
	return ""
}

func nodeScalarString(n Node) string {
	switch n.Kind {
	case KindString:
		return n.Str
	case KindNumber:
		if n.Num == float64(int64(n.Num)) {
			return fmt.Sprintf("%d", int64(n.Num))
		}
		return fmt.Sprintf("%.2f", n.Num)
	case KindBool:
		if n.Bool {
			return "true"
		}
		return "false"
	case KindNull:
		return ""
	default:
		return ""
	}
}

func (ctx *RenderContext) resolve(n Node, visited map[string]bool) Node {
	switch n.Kind {
	case KindRef:
		if ctx.Locals != nil {
			if localVal, ok := ctx.Locals[n.Name]; ok {
				return ctx.resolve(localVal, visited)
			}
		}
		if visited[n.Name] {
			return Node{Kind: KindNull}
		}
		if target, ok := ctx.Program.Bindings[n.Name]; ok {
			visited[n.Name] = true
			res := ctx.resolve(target, visited)
			delete(visited, n.Name)
			return res
		}
	case KindVarRef:
		if target, ok := ctx.Program.Vars[n.Name]; ok {
			return target
		}
	case KindMember:
		if n.Target == nil {
			return Node{Kind: KindNull}
		}
		cur := ctx.resolve(*n.Target, visited)
		if cur.Kind == KindObject || (cur.Kind == KindArray && len(cur.Fields) > 0) {
			if f, ok := cur.Fields[n.Name]; ok {
				return ctx.resolve(f, visited)
			}
			return Node{Kind: KindNull}
		}
		if cur.Kind == KindArray {
			// Check numeric field access like row.0 first
			if idx, err := strconv.Atoi(n.Name); err == nil && idx >= 0 && idx < len(cur.Items) {
				return ctx.resolve(cur.Items[idx], visited)
			}
			plucked := make([]Node, 0, len(cur.Items))
			for _, item := range cur.Items {
				item = ctx.resolve(item, visited)
				if item.Kind == KindObject || (item.Kind == KindArray && len(item.Fields) > 0) {
					if f, ok := item.Fields[n.Name]; ok {
						plucked = append(plucked, ctx.resolve(f, visited))
					}
				} else if item.Kind == KindArray {
					if idx, err := strconv.Atoi(n.Name); err == nil && idx >= 0 && idx < len(item.Items) {
						plucked = append(plucked, ctx.resolve(item.Items[idx], visited))
					}
				}
			}
			return Node{Kind: KindArray, Items: plucked}
		}
		return Node{Kind: KindNull}
	case KindIndex:
		if n.Target == nil || n.Index == nil {
			return Node{Kind: KindNull}
		}
		arr := ctx.resolve(*n.Target, visited)
		idxNode := ctx.resolve(*n.Index, visited)
		if arr.Kind == KindArray && idxNode.Kind == KindNumber {
			idx := int(idxNode.Num)
			if idx >= 0 && idx < len(arr.Items) {
				return ctx.resolve(arr.Items[idx], visited)
			}
		}
		return Node{Kind: KindNull}
	case KindBinOp:
		if n.Left != nil && n.Right != nil {
			l := ctx.resolve(*n.Left, visited)
			r := ctx.resolve(*n.Right, visited)
			return evalBinary(n.Op, l, r)
		}
	case KindCall:
		switch n.Name {
		case "Query":
			return ctx.evalQueryCall(n, visited)
		case "@Sum", "@Avg", "@Min", "@Max":
			if len(n.Args) == 0 {
				return Node{Kind: KindNumber, Num: 0}
			}
			arr := ctx.resolve(n.Args[0], visited)
			if arr.Kind != KindArray || len(arr.Items) == 0 {
				return Node{Kind: KindNumber, Num: 0}
			}
			sum := 0.0
			minV := math.Inf(1)
			maxV := math.Inf(-1)
			cnt := 0.0
			for _, it := range arr.Items {
				it = ctx.resolve(it, visited)
				if it.Kind == KindNumber {
					sum += it.Num
					if it.Num < minV {
						minV = it.Num
					}
					if it.Num > maxV {
						maxV = it.Num
					}
					cnt++
				}
			}
			if cnt == 0 {
				return Node{Kind: KindNumber, Num: 0}
			}
			switch n.Name {
			case "@Sum":
				return Node{Kind: KindNumber, Num: sum}
			case "@Avg":
				return Node{Kind: KindNumber, Num: sum / cnt}
			case "@Min":
				return Node{Kind: KindNumber, Num: minV}
			case "@Max":
				return Node{Kind: KindNumber, Num: maxV}
			}
		case "@Round", "@Abs", "@Floor", "@Ceil":
			if len(n.Args) > 0 {
				v := ctx.resolve(n.Args[0], visited)
				if v.Kind == KindNumber {
					switch n.Name {
					case "@Round":
						return Node{Kind: KindNumber, Num: math.Round(v.Num)}
					case "@Abs":
						return Node{Kind: KindNumber, Num: math.Abs(v.Num)}
					case "@Floor":
						return Node{Kind: KindNumber, Num: math.Floor(v.Num)}
					case "@Ceil":
						return Node{Kind: KindNumber, Num: math.Ceil(v.Num)}
					}
				}
			}
			return Node{Kind: KindNumber, Num: 0}
		case "@First", "@Last":
			if len(n.Args) > 0 {
				arr := ctx.resolve(n.Args[0], visited)
				if arr.Kind == KindArray && len(arr.Items) > 0 {
					if n.Name == "@First" {
						return ctx.resolve(arr.Items[0], visited)
					}
					return ctx.resolve(arr.Items[len(arr.Items)-1], visited)
				}
			}
			return Node{Kind: KindNull}
		case "@Filter":
			if len(n.Args) >= 4 {
				arr := ctx.resolve(n.Args[0], visited)
				field := ctx.asString(n.Args[1], visited)
				op := ctx.asString(n.Args[2], visited)
				target := ctx.resolve(n.Args[3], visited)
				if arr.Kind == KindArray {
					var out []Node
					for _, it := range arr.Items {
						it = ctx.resolve(it, visited)
						var fv Node
						if it.Kind == KindObject || (it.Kind == KindArray && len(it.Fields) > 0) {
							fv = ctx.resolve(it.Fields[field], visited)
						}
						if matchFilter(fv, op, target) {
							out = append(out, it)
						}
					}
					return Node{Kind: KindArray, Items: out}
				}
			}
			return Node{Kind: KindArray}
		case "@Sort":
			if len(n.Args) >= 2 {
				arr := ctx.resolve(n.Args[0], visited)
				field := ctx.asString(n.Args[1], visited)
				dir := "asc"
				if len(n.Args) >= 3 {
					if d := strings.ToLower(ctx.asString(n.Args[2], visited)); d == "desc" {
						dir = "desc"
					}
				}
				if arr.Kind == KindArray {
					items := append([]Node(nil), arr.Items...)
					sort.SliceStable(items, func(i, j int) bool {
						ai := ctx.resolve(items[i], visited)
						aj := ctx.resolve(items[j], visited)
						var va, vb Node
						if ai.Kind == KindObject || (ai.Kind == KindArray && len(ai.Fields) > 0) {
							va = ctx.resolve(ai.Fields[field], visited)
						}
						if aj.Kind == KindObject || (aj.Kind == KindArray && len(aj.Fields) > 0) {
							vb = ctx.resolve(aj.Fields[field], visited)
						}
						less := compareNodes(va, vb) < 0
						if dir == "desc" {
							return !less
						}
						return less
					})
					return Node{Kind: KindArray, Items: items}
				}
			}
			return Node{Kind: KindArray}
		case "@Count":
			if len(n.Args) > 0 {
				arr := ctx.resolve(n.Args[0], visited)
				if arr.Kind == KindArray {
					return Node{Kind: KindNumber, Num: float64(len(arr.Items))}
				}
			}
			return Node{Kind: KindNumber, Num: 0}
		case "@Each":
			if len(n.Args) >= 3 {
				arr := ctx.resolve(n.Args[0], visited)
				varName := ctx.asString(n.Args[1], visited)
				if arr.Kind == KindArray && varName != "" {
					if ctx.Locals == nil {
						ctx.Locals = make(map[string]Node)
					}
					prev, hadPrev := ctx.Locals[varName]
					out := make([]Node, 0, len(arr.Items))
					for _, item := range arr.Items {
						ctx.Locals[varName] = item
						out = append(out, ctx.resolve(n.Args[2], visited))
					}
					if hadPrev {
						ctx.Locals[varName] = prev
					} else {
						delete(ctx.Locals, varName)
					}
					return Node{Kind: KindArray, Items: out}
				}
			}
		}
	}
	return n
}

func (ctx *RenderContext) evalQueryCall(n Node, visited map[string]bool) Node {
	var def Node
	if len(n.Args) > 2 {
		def = ctx.resolve(n.Args[2], visited)
	}
	if ctx.QueryFn == nil || len(n.Args) < 2 {
		return def
	}
	toolName := ctx.asString(n.Args[0], visited)
	if toolName != "query" {
		return def
	}
	argsObj := ctx.resolve(n.Args[1], visited)
	if argsObj.Kind != KindObject {
		return def
	}
	src := ctx.asString(argsObj.Fields["source"], visited)
	stmt := ctx.asString(argsObj.Fields["statement"], visited)
	if stmt == "" {
		return def
	}
	cacheKey := src + "\x00" + stmt
	if ctx.QueryCache != nil {
		if cached, ok := ctx.QueryCache[cacheKey]; ok {
			return cached
		}
	}
	resMap, err := ctx.QueryFn(src, stmt)
	if err != nil || resMap == nil {
		return def
	}
	node := anyToNode(resMap)
	// Attach column-name Fields to each row so both r[0] and r.col_name / q.rows.col_name work!
	if colsNode, ok := node.Fields["columns"]; ok && colsNode.Kind == KindArray {
		if rowsNode, ok := node.Fields["rows"]; ok && rowsNode.Kind == KindArray {
			for ri := range rowsNode.Items {
				if rowsNode.Items[ri].Kind == KindArray {
					fields := make(map[string]Node, len(colsNode.Items))
					for ci, col := range colsNode.Items {
						if ci < len(rowsNode.Items[ri].Items) {
							fields[col.Str] = rowsNode.Items[ri].Items[ci]
						}
					}
					rowsNode.Items[ri].Fields = fields
				}
			}
			node.Fields["rows"] = rowsNode
		}
	}
	if ctx.QueryCache == nil {
		ctx.QueryCache = make(map[string]Node)
	}
	ctx.QueryCache[cacheKey] = node
	return node
}

func anyToNode(v any) Node {
	switch x := v.(type) {
	case nil:
		return Node{Kind: KindNull}
	case bool:
		return Node{Kind: KindBool, Bool: x}
	case int:
		return Node{Kind: KindNumber, Num: float64(x)}
	case int64:
		return Node{Kind: KindNumber, Num: float64(x)}
	case float64:
		return Node{Kind: KindNumber, Num: x}
	case string:
		return Node{Kind: KindString, Str: x}
	case []string:
		items := make([]Node, len(x))
		for i, s := range x {
			items[i] = Node{Kind: KindString, Str: s}
		}
		return Node{Kind: KindArray, Items: items}
	case [][]any:
		items := make([]Node, len(x))
		for i, row := range x {
			items[i] = anyToNode(row)
		}
		return Node{Kind: KindArray, Items: items}
	case []any:
		items := make([]Node, len(x))
		for i, it := range x {
			items[i] = anyToNode(it)
		}
		return Node{Kind: KindArray, Items: items}
	case map[string]any:
		fields := make(map[string]Node, len(x))
		for k, val := range x {
			fields[k] = anyToNode(val)
		}
		return Node{Kind: KindObject, Fields: fields}
	default:
		return Node{Kind: KindString, Str: fmt.Sprintf("%v", v)}
	}
}

func (ctx *RenderContext) renderNode(n Node, width int, visited map[string]bool) string {
	if n.Kind == KindRef {
		if visited[n.Name] {
			return ""
		}
		if target, ok := ctx.Program.Bindings[n.Name]; ok {
			visited[n.Name] = true
			res := ctx.renderNode(target, width, visited)
			delete(visited, n.Name)
			return res
		}
		// Streaming placeholder for unresolved ref
		return styleMuted.Render("· " + n.Name + "…")
	}

	if n.Kind == KindString {
		return lipgloss.NewStyle().Width(width).Foreground(ColorText).Render(n.Str)
	}
	if n.Kind != KindCall {
		return ""
	}

	switch n.Name {
	case "Stack":
		return ctx.renderStack(n, width, visited)
	case "Card":
		return ctx.renderCard(n, width, visited)
	case "CardHeader":
		return ctx.renderCardHeader(n, width)
	case "InlineHeader":
		return ctx.renderInlineHeader(n, width)
	case "TextContent", "MarkDownRenderer":
		return ctx.renderText(n, width)
	case "Callout", "TextCallout":
		return ctx.renderCallout(n, width)
	case "CodeBlock":
		return ctx.renderCodeBlock(n, width)
	case "Separator":
		return styleMuted.Render(strings.Repeat("─", maxInt(width-2, 10)))
	case "SourceBadge":
		return ctx.renderSourceBadge(n)
	case "StatRow":
		return ctx.renderStatRow(n, width, visited)
	case "Table":
		return ctx.renderTable(n, width, visited)
	case "EditableTable":
		return ctx.renderEditableTable(n, width, visited)
	case "ConfirmChange":
		return ctx.renderConfirmChange(n, width, visited)
	case "BarChart", "HorizontalBarChart":
		return ctx.renderBarChart(n, width, visited)
	case "LineChart", "AreaChart":
		return ctx.renderLineChart(n, width, visited)
	case "PieChart", "SingleStackedBarChart", "RadialChart":
		return ctx.renderPieChart(n, width, visited)
	case "QueryDetails":
		return ctx.renderQueryDetails(n, width)
	case "Form":
		return ctx.renderForm(n, width, visited)
	case "FormControl":
		return ctx.renderFormControl(n, width, visited)
	case "Select":
		return ctx.renderSelect(n, width, visited, WidgetSelect)
	case "RadioGroup":
		return ctx.renderSelect(n, width, visited, WidgetRadio)
	case "Button":
		return ctx.renderButton(n)
	case "Buttons":
		return ctx.renderButtons(n, visited)
	case "Diagram", "FlowDiagram":
		return ctx.renderDiagram(n, width, visited)
	case "Query":
		_ = ctx.evalQueryCall(n, visited)
		return ""
	case "Steps":
		return ctx.renderSteps(n, width, visited)
	case "Tabs":
		return ctx.renderTabs(n, width, visited)
	default:
		return lipgloss.NewStyle().Foreground(ColorError).Render("[Unsupported: " + n.Name + "]")
	}
}

func (ctx *RenderContext) renderStack(n Node, width int, visited map[string]bool) string {
	if len(n.Args) == 0 {
		return ""
	}
	childrenNode := ctx.resolve(n.Args[0], visited)
	dir := "column"
	if len(n.Args) > 1 {
		if d := ctx.asString(n.Args[1], visited); d != "" {
			dir = d
		}
	}

	var items []Node
	if childrenNode.Kind == KindArray {
		items = childrenNode.Items
	} else {
		items = []Node{childrenNode}
	}

	if dir == "row" && len(items) > 1 {
		colWidth := maxInt((width-(len(items)-1)*2)/len(items), 16)
		var rendered []string
		for _, it := range items {
			if r := ctx.renderNode(it, colWidth, visited); r != "" {
				rendered = append(rendered, r)
			}
		}
		return lipgloss.JoinHorizontal(lipgloss.Top, padBetween(rendered, "  ")...)
	}

	var rendered []string
	for _, it := range items {
		if r := ctx.renderNode(it, width, visited); r != "" {
			rendered = append(rendered, r)
		}
	}
	return strings.Join(rendered, "\n\n")
}

func (ctx *RenderContext) renderCard(n Node, width int, visited map[string]bool) string {
	if len(n.Args) == 0 {
		return ""
	}
	innerWidth := maxInt(width-4, 20)
	childrenNode := ctx.resolve(n.Args[0], visited)
	var rendered []string
	if childrenNode.Kind == KindArray {
		for _, it := range childrenNode.Items {
			if r := ctx.renderNode(it, innerWidth, visited); r != "" {
				rendered = append(rendered, r)
			}
		}
	} else if r := ctx.renderNode(childrenNode, innerWidth, visited); r != "" {
		rendered = append(rendered, r)
	}
	body := strings.Join(rendered, "\n")
	return styleCard.Width(width - 2).Render(body)
}

func (ctx *RenderContext) renderCardHeader(n Node, width int) string {
	title := ctx.argStr(n, 0)
	sub := ctx.argStr(n, 1)
	var lines []string
	if title != "" {
		lines = append(lines, styleTitle.Render(truncate(title, width)))
	}
	if sub != "" {
		lines = append(lines, styleSubtitle.Render(truncate(sub, width)))
	}
	return strings.Join(lines, "\n")
}

func (ctx *RenderContext) renderSteps(n Node, width int, visited map[string]bool) string {
	if len(n.Args) == 0 {
		return ""
	}
	arr := ctx.resolve(n.Args[0], visited)
	if arr.Kind != KindArray || len(arr.Items) == 0 {
		return styleMuted.Render("(no tabs)")
	}
	var lines []string
	for i, it := range arr.Items {
		it = ctx.resolve(it, visited)
		if it.Kind != KindCall || it.Name != "StepsItem" {
			continue
		}
		title := ctx.argStr(it, 0)
		details := ctx.argStr(it, 1)
		badge := styleAccent.Render(fmt.Sprintf("%d. ●", i+1))
		lines = append(lines, fmt.Sprintf("%s %s", badge, styleTitle.Render(truncate(title, width-6))))
		if details != "" {
			connector := "   │ "
			if i+1 == len(arr.Items) {
				connector = "     "
			}
			lines = append(lines, styleMuted.Render(connector)+lipgloss.NewStyle().Foreground(ColorText).Render(truncate(details, width-6)))
		}
		if i+1 < len(arr.Items) {
			lines = append(lines, styleMuted.Render("   ▼"))
		}
	}
	return strings.Join(lines, "\n")
}

func (ctx *RenderContext) renderInlineHeader(n Node, width int) string {
	return ctx.renderCardHeader(n, width)
}

func (ctx *RenderContext) renderText(n Node, width int) string {
	text := ctx.argStr(n, 0)
	size := ctx.argStr(n, 1)
	if strings.Contains(text, "┌") && strings.Contains(text, "┐") && (strings.Contains(text, "▶") || strings.Contains(text, "──")) {
		return renderBoxDiagramText(text, width)
	}
	rendered := renderMarkdownText(text, size, width)
	return rendered
}

func renderMarkdownText(text, size string, width int) string {
	baseSt := lipgloss.NewStyle().Width(width).Foreground(ColorText)
	switch size {
	case "large", "large-heavy":
		baseSt = baseSt.Bold(true).Foreground(EmberAccent)
	case "small-heavy":
		baseSt = baseSt.Bold(true)
	case "small":
		baseSt = baseSt.Foreground(ColorMuted)
	}
	lines := strings.Split(text, "\n")
	out := make([]string, 0, len(lines))
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(trimmed, "### "):
			h := strings.TrimPrefix(trimmed, "### ")
			out = append(out, lipgloss.NewStyle().Bold(true).Foreground(EmberAccent).Width(width).Render(renderInlineBold(h, lipgloss.NewStyle().Bold(true).Foreground(EmberAccent))))
		case strings.HasPrefix(trimmed, "## "):
			h := strings.TrimPrefix(trimmed, "## ")
			out = append(out, lipgloss.NewStyle().Bold(true).Foreground(ColorText).Width(width).Render(renderInlineBold(h, styleTitle)))
		case strings.HasPrefix(trimmed, "# "):
			h := strings.TrimPrefix(trimmed, "# ")
			out = append(out, lipgloss.NewStyle().Bold(true).Foreground(EmberAccent).Width(width).Render(renderInlineBold(h, lipgloss.NewStyle().Bold(true).Foreground(EmberAccent))))
		default:
			out = append(out, baseSt.Render(renderInlineBold(line, baseSt)))
		}
	}
	return strings.Join(out, "\n")
}

func renderInlineBold(s string, base lipgloss.Style) string {
	if !strings.Contains(s, "**") {
		return s
	}
	boldSt := lipgloss.NewStyle().Bold(true).Foreground(ColorText)
	var b strings.Builder
	for len(s) > 0 {
		start := strings.Index(s, "**")
		if start < 0 {
			b.WriteString(s)
			break
		}
		b.WriteString(s[:start])
		rest := s[start+2:]
		end := strings.Index(rest, "**")
		if end < 0 {
			b.WriteString("**")
			b.WriteString(rest)
			break
		}
		b.WriteString(boldSt.Render(rest[:end]))
		s = rest[end+2:]
	}
	return b.String()
}

func (ctx *RenderContext) renderCallout(n Node, width int) string {
	variant := ctx.argStr(n, 0)
	title := ctx.argStr(n, 1)
	desc := ctx.argStr(n, 2)
	borderColor := ColorInfo
	switch variant {
	case "success":
		borderColor = ColorSuccess
	case "warning":
		borderColor = ColorWarn
	case "error", "danger":
		borderColor = ColorError
	case "neutral":
		borderColor = ColorBorder
	}
	st := lipgloss.NewStyle().
		Border(lipgloss.NormalBorder(), false, false, false, true).
		BorderForeground(borderColor).
		PaddingLeft(1).
		Width(maxInt(width-2, 20))
	var lines []string
	if title != "" {
		lines = append(lines, lipgloss.NewStyle().Bold(true).Foreground(borderColor).Render(title))
	}
	if desc != "" {
		lines = append(lines, lipgloss.NewStyle().Foreground(ColorText).Render(desc))
	}
	return st.Render(strings.Join(lines, "\n"))
}

func (ctx *RenderContext) renderCodeBlock(n Node, width int) string {
	lang := ctx.argStr(n, 0)
	code := ctx.argStr(n, 1)
	if lang == "diagram" || (strings.Contains(code, "┌") && strings.Contains(code, "▶")) {
		return renderBoxDiagramText(code, width)
	}
	header := ""
	if lang != "" {
		header = styleMuted.Render(lang) + "\n"
	}
	return styleCard.Width(maxInt(width-2, 20)).Render(header + code)
}

func (ctx *RenderContext) renderSourceBadge(n Node) string {
	source := ctx.argStr(n, 0)
	engine := ctx.argStr(n, 1)
	ro := false
	if len(n.Args) > 2 && n.Args[2].Kind == KindBool {
		ro = n.Args[2].Bool
	}
	label := fmt.Sprintf("● %s (%s)", source, engine)
	if ro {
		label += " [RO]"
	}
	return styleBadge.Render(label)
}

func (ctx *RenderContext) renderStatRow(n Node, width int, visited map[string]bool) string {
	if len(n.Args) == 0 {
		return ""
	}
	arr := ctx.resolve(n.Args[0], visited)
	if arr.Kind != KindArray || len(arr.Items) == 0 {
		return styleMuted.Render("(no tabs)")
	}
	count := len(arr.Items)
	cardW := maxInt((width-(count-1))/count, 14)
	if count > 4 {
		cardW = maxInt((width-3)/4, 14)
	}

	var cards []string
	for _, it := range arr.Items {
		it = ctx.resolve(it, visited)
		var label, val, delta string
		highlight := false
		if it.Kind == KindObject {
			label = ctx.asString(it.Fields["label"], visited)
			val = ctx.asString(it.Fields["value"], visited)
			delta = ctx.asString(it.Fields["delta"], visited)
			if h, ok := it.Fields["highlight"]; ok && h.Kind == KindBool {
				highlight = h.Bool
			}
		} else if it.Kind == KindCall {
			label = ctx.argStr(it, 0)
			val = ctx.argStr(it, 1)
			delta = ctx.argStr(it, 2)
		}
		lines := []string{
			styleMuted.Render(truncate(label, cardW-4)),
			lipgloss.NewStyle().Bold(true).Foreground(ColorText).Render(truncate(val, cardW-4)),
		}
		if highlight {
			lines[1] = styleAccent.Render(truncate(val, cardW-4))
		}
		if delta != "" && delta != "null" {
			dc := ColorSuccess
			if strings.HasPrefix(delta, "-") {
				dc = ColorError
			}
			lines = append(lines, lipgloss.NewStyle().Foreground(dc).Render(delta))
		}
		box := styleCard
		if highlight {
			box = styleHighlight
		}
		cards = append(cards, box.Width(cardW-2).Render(strings.Join(lines, "\n")))
	}
	return lipgloss.JoinHorizontal(lipgloss.Top, padBetween(cards, " ")...)
}

func (ctx *RenderContext) checkRowIndexExpr(n Node, visited map[string]bool) string {
	cur := n
	seen := 0
	for cur.Kind == KindRef && seen < 8 {
		seen++
		if ctx.Program == nil {
			break
		}
		target, ok := ctx.Program.Bindings[cur.Name]
		if !ok {
			break
		}
		cur = target
	}
	if cur.Kind == KindIndex && cur.Target != nil {
		if cur.Target.Kind == KindMember && cur.Target.Name == "rows" {
			return "[Error: rows[i] selects a single row, not a column — use named column pluck like data.rows.<column_name>]"
		}
		if cur.Target.Kind == KindRef && cur.Target.Name == "rows" {
			return "[Error: rows[i] selects a single row, not a column — use named column pluck like data.rows.<column_name>]"
		}
	}
	return ""
}

func (ctx *RenderContext) renderTable(n Node, width int, visited map[string]bool) string {
	if len(n.Args) == 0 {
		return ""
	}
	colsNode := ctx.resolve(n.Args[0], visited)
	if colsNode.Kind != KindArray || len(colsNode.Items) == 0 {
		return styleMuted.Render("(empty table)")
	}

	type colData struct {
		label string
		typ   string
		vals  []string
	}
	var cols []colData
	maxRows := 0
	for _, cNode := range colsNode.Items {
		c := ctx.resolve(cNode, visited)
		if c.Kind != KindCall || c.Name != "Col" {
			continue
		}
		label := ctx.argStr(c, 0)
		typ := ctx.argStr(c, 2)
		dataNode := Node{Kind: KindArray}
		if len(c.Args) > 1 {
			if errMsg := ctx.checkRowIndexExpr(c.Args[1], visited); errMsg != "" {
				return withOptBg(lipgloss.NewStyle().Foreground(ColorError), ColorBg).Render(errMsg)
			}
			dataNode = ctx.resolve(c.Args[1], visited)
		}
		var vals []string
		if dataNode.Kind == KindArray {
			for _, v := range dataNode.Items {
				vals = append(vals, ctx.asString(v, visited))
			}
		}
		if len(vals) > maxRows {
			maxRows = len(vals)
		}
		cols = append(cols, colData{label: label, typ: typ, vals: vals})
	}
	if len(cols) == 0 {
		return styleMuted.Render("(no columns)")
	}

	headers := make([]string, len(cols))
	isNum := make([]bool, len(cols))
	rows := make([][]string, maxRows)
	for r := 0; r < maxRows; r++ {
		rows[r] = make([]string, len(cols))
	}
	for ci, c := range cols {
		headers[ci] = c.label
		isNum[ci] = c.typ == "number"
		for r := 0; r < maxRows; r++ {
			if r < len(c.vals) {
				rows[r][ci] = c.vals[r]
			}
		}
	}
	return renderGridTable(headers, rows, isNum, width, 20)
}

func (ctx *RenderContext) renderEditableTable(n Node, width int, visited map[string]bool) string {
	title := ctx.argStr(n, 0)
	source := ctx.argStr(n, 1)
	table := ctx.argStr(n, 2)
	pk := ctx.argStr(n, 3)

	var headers []string
	if len(n.Args) > 4 {
		colArr := ctx.resolve(n.Args[4], visited)
		if colArr.Kind == KindArray {
			for _, c := range colArr.Items {
				headers = append(headers, ctx.asString(c, visited))
			}
		}
	}
	var rows [][]string
	if len(n.Args) > 5 {
		rowArr := ctx.resolve(n.Args[5], visited)
		if rowArr.Kind == KindArray {
			for _, r := range rowArr.Items {
				r = ctx.resolve(r, visited)
				if r.Kind == KindArray {
					row := make([]string, len(r.Items))
					for i, cell := range r.Items {
						row[i] = ctx.asString(cell, visited)
					}
					rows = append(rows, row)
				}
			}
		}
	}

	badge := styleAccent.Render(fmt.Sprintf("✎ %s", title)) + styleMuted.Render(fmt.Sprintf("  [%s.%s · PK: %s · %d rows]", source, table, pk, len(rows)))
	if len(headers) == 0 {
		return badge
	}
	return badge + "\n" + renderGridTable(headers, rows, nil, width, 15)
}

func (ctx *RenderContext) renderConfirmChange(n Node, width int, visited map[string]bool) string {
	// Strictly resolve by change_id from ProposalStore; ignore any LLM-supplied before/after.
	var changeID string
	if len(n.Args) == 1 && n.Args[0].Kind == KindObject {
		changeID = ctx.asString(n.Args[0].Fields["change_id"], visited)
	} else {
		changeID = ctx.argStr(n, 0)
	}

	if ctx.ProposalLookup == nil {
		return styleCard.Width(maxInt(width-2, 24)).Render(
			lipgloss.NewStyle().Foreground(ColorError).Render("ConfirmChange error: ProposalStore not connected (Apply disabled)"),
		)
	}
	if changeID == "" {
		return styleCard.Width(maxInt(width-2, 24)).Render(
			lipgloss.NewStyle().Foreground(ColorError).Render("ConfirmChange error: missing change_id (Apply disabled)"),
		)
	}
	prop, ok := ctx.ProposalLookup(changeID)
	if !ok {
		return styleCard.Width(maxInt(width-2, 24)).Render(
			lipgloss.NewStyle().Foreground(ColorError).Render(fmt.Sprintf("Proposal %q not found or expired (Apply disabled)", changeID)),
		)
	}
	if prop.Applied {
		return styleCard.Width(maxInt(width-2, 24)).Render(
			lipgloss.NewStyle().Bold(true).Foreground(ColorSuccess).Render(fmt.Sprintf("✓ Applied (%s on %s.%s)", strings.ToUpper(prop.Op), prop.Source, prop.Target)),
		)
	}

	before := flatAnyMap(prop.Before)
	after := flatAnyMap(prop.After)

	wID := "confirm:" + changeID + ":" + prop.Target
	w := ctx.registerWidget(wID, WidgetConfirmChange, fmt.Sprintf("%s %s.%s", strings.ToUpper(prop.Op), prop.Source, prop.Target), []Option{
		{Value: "apply", Label: "Apply"},
		{Value: "cancel", Label: "Cancel"},
	})
	w.ChangeID = changeID
	w.Source = prop.Source
	w.Op = prop.Op
	w.Target = prop.Target
	focused := ctx.isFocused(w)

	var lines []string
	hdr := fmt.Sprintf("Proposed %s on %s.%s", strings.ToUpper(prop.Op), prop.Source, prop.Target)
	if prop.AffectedCount > 0 {
		hdr += fmt.Sprintf(" (%d row)", prop.AffectedCount)
	}
	lines = append(lines, styleAccent.Render(hdr))

	if len(prop.CascadeDeletes) > 0 {
		var cParts []string
		var cTables []string
		for k := range prop.CascadeDeletes {
			cTables = append(cTables, k)
		}
		sort.Strings(cTables)
		for _, tbl := range cTables {
			cParts = append(cParts, fmt.Sprintf("%s (%d rows)", tbl, prop.CascadeDeletes[tbl]))
		}
		lines = append(lines, lipgloss.NewStyle().Bold(true).Foreground(ColorWarn).Render("⚠ Cascade delete: "+strings.Join(cParts, ", ")))
	}

	keys := unionKeys(before, after)
	for _, k := range keys {
		bVal, hasB := before[k]
		aVal, hasA := after[k]
		if hasB && hasA && bVal == aVal {
			lines = append(lines, styleMuted.Render(fmt.Sprintf("  %s: %s", k, bVal)))
			continue
		}
		if hasB {
			lines = append(lines, lipgloss.NewStyle().Foreground(ColorError).Render(fmt.Sprintf("- %s: %s", k, bVal)))
		}
		if hasA {
			lines = append(lines, lipgloss.NewStyle().Foreground(ColorSuccess).Render(fmt.Sprintf("+ %s: %s", k, aVal)))
		}
	}

	applyBtn := "[ Apply ]"
	cancelBtn := "[ Cancel ]"
	if w.Selected == 0 {
		if focused {
			applyBtn = styleAccent.Render("▶ [ Apply ]")
		} else {
			applyBtn = lipgloss.NewStyle().Bold(true).Foreground(ColorSuccess).Render("[ Apply ]")
		}
	} else {
		if focused {
			cancelBtn = styleAccent.Render("▶ [ Cancel ]")
		} else {
			cancelBtn = lipgloss.NewStyle().Bold(true).Foreground(ColorError).Render("[ Cancel ]")
		}
	}
	lines = append(lines, "", applyBtn+"   "+cancelBtn)
	box := styleCard
	if focused {
		box = styleHighlight
	}
	return box.Width(maxInt(width-2, 24)).Render(strings.Join(lines, "\n"))
}

func flatAnyMap(rows []map[string]any) map[string]string {
	if len(rows) == 0 {
		return nil
	}
	out := make(map[string]string, len(rows[0]))
	for k, v := range rows[0] {
		if v == nil {
			out[k] = "NULL"
		} else {
			out[k] = fmt.Sprintf("%v", v)
		}
	}
	return out
}

func (ctx *RenderContext) renderBarChart(n Node, width int, visited map[string]bool) string {
	if len(n.Args) > 0 {
		if errMsg := ctx.checkRowIndexExpr(n.Args[0], visited); errMsg != "" {
			return withOptBg(lipgloss.NewStyle().Foreground(ColorError), ColorBg).Render(errMsg)
		}
	}
	labels := ctx.extractStringSlice(n, 0, visited)
	seriesList := ctx.extractSeries(n, 1, visited)
	if len(labels) == 0 || len(seriesList) == 0 {
		return styleMuted.Render("(chart: no data)")
	}

	// Find global max and label width
	maxVal := 0.0
	maxLabelW := 0
	for _, l := range labels {
		if len(l) > maxLabelW {
			maxLabelW = len(l)
		}
	}
	if maxLabelW > 18 {
		maxLabelW = 18
	}
	for _, s := range seriesList {
		for _, v := range s.values {
			if v > maxVal {
				maxVal = v
			}
		}
	}
	if maxVal <= 0 {
		maxVal = 1
	}

	barMaxW := maxInt(width-maxLabelW-16, 10)
	colors := []lipgloss.TerminalColor{EmberAccent, ColorInfo, ColorSuccess, ColorWarn}

	var lines []string
	// Legend
	if len(seriesList) > 0 {
		var leg []string
		for i, s := range seriesList {
			c := colors[i%len(colors)]
			leg = append(leg, lipgloss.NewStyle().Foreground(c).Render("■")+" "+styleMuted.Render(s.name))
		}
		lines = append(lines, strings.Join(leg, "   "))
	}

	for i, lbl := range labels {
		paddedLbl := fmt.Sprintf("%-*s", maxLabelW, truncate(lbl, maxLabelW))
		for si, s := range seriesList {
			var val float64
			if i < len(s.values) {
				val = s.values[i]
			}
			barLen := int(math.Round((val / maxVal) * float64(barMaxW)))
			if val > 0 && barLen == 0 {
				barLen = 1
			}
			c := colors[si%len(colors)]
			bar := lipgloss.NewStyle().Foreground(c).Render(strings.Repeat("█", barLen))
			prefix := styleMuted.Render(paddedLbl)
			if si > 0 {
				prefix = strings.Repeat(" ", maxLabelW)
			}
			lines = append(lines, fmt.Sprintf("%s │ %s %s", prefix, bar, styleTitle.Render(formatNumber(val))))
		}
	}
	return strings.Join(lines, "\n")
}

func (ctx *RenderContext) renderLineChart(n Node, width int, visited map[string]bool) string {
	if len(n.Args) > 0 {
		if errMsg := ctx.checkRowIndexExpr(n.Args[0], visited); errMsg != "" {
			return withOptBg(lipgloss.NewStyle().Foreground(ColorError), ColorBg).Render(errMsg)
		}
	}
	labels := ctx.extractStringSlice(n, 0, visited)
	seriesList := ctx.extractSeries(n, 1, visited)
	if len(labels) == 0 || len(seriesList) == 0 {
		return styleMuted.Render("(line chart: no data)")
	}

	// Render a crisp multi-row spark/block chart using 8 vertical sub-levels: ▁▂▃▄▅▆▇█
	blocks := []rune{'▁', '▂', '▃', '▄', '▅', '▆', '▇', '█'}
	vals := seriesList[0].values
	if len(vals) == 0 {
		return styleMuted.Render("(line chart: empty series)")
	}
	minV, maxV := vals[0], vals[0]
	for _, v := range vals {
		if v < minV {
			minV = v
		}
		if v > maxV {
			maxV = v
		}
	}
	span := maxV - minV
	if span == 0 {
		span = 1
	}

	chartW := minInt(len(vals), maxInt(width-14, 10))
	step := float64(len(vals)) / float64(chartW)
	var barRunes []rune
	for i := 0; i < chartW; i++ {
		idx := int(float64(i) * step)
		if idx >= len(vals) {
			idx = len(vals) - 1
		}
		norm := (vals[idx] - minV) / span
		bIdx := int(math.Round(norm * 7))
		if bIdx < 0 {
			bIdx = 0
		}
		if bIdx > 7 {
			bIdx = 7
		}
		barRunes = append(barRunes, blocks[bIdx])
	}

	legend := lipgloss.NewStyle().Foreground(EmberAccent).Render("━") + " " + styleMuted.Render(seriesList[0].name) +
		styleMuted.Render(fmt.Sprintf("  min %s · max %s", formatNumber(minV), formatNumber(maxV)))
	spark := lipgloss.NewStyle().Foreground(EmberAccent).Render(string(barRunes))
	xAxis := ""
	if len(labels) > 1 {
		first := labels[0]
		last := labels[len(labels)-1]
		gap := maxInt(chartW-len(first)-len(last), 1)
		xAxis = styleMuted.Render(first + strings.Repeat(" ", gap) + last)
	} else if len(labels) == 1 {
		xAxis = styleMuted.Render(labels[0])
	}

	return strings.Join([]string{legend, spark, xAxis}, "\n")
}

func (ctx *RenderContext) renderPieChart(n Node, width int, visited map[string]bool) string {
	if len(n.Args) > 0 {
		if errMsg := ctx.checkRowIndexExpr(n.Args[0], visited); errMsg != "" {
			return withOptBg(lipgloss.NewStyle().Foreground(ColorError), ColorBg).Render(errMsg)
		}
	}
	if len(n.Args) > 1 {
		if errMsg := ctx.checkRowIndexExpr(n.Args[1], visited); errMsg != "" {
			return withOptBg(lipgloss.NewStyle().Foreground(ColorError), ColorBg).Render(errMsg)
		}
	}
	labels := ctx.extractStringSlice(n, 0, visited)
	var vals []float64
	if len(n.Args) > 1 {
		arr := ctx.resolve(n.Args[1], visited)
		if arr.Kind == KindArray {
			for _, it := range arr.Items {
				it = ctx.resolve(it, visited)
				if it.Kind == KindNumber {
					vals = append(vals, it.Num)
				}
			}
		}
	}
	if len(labels) == 0 || len(vals) == 0 {
		return styleMuted.Render("(pie chart: no data)")
	}
	total := 0.0
	for _, v := range vals {
		if v > 0 {
			total += v
		}
	}
	if total <= 0 {
		total = 1
	}

	colors := []lipgloss.TerminalColor{EmberAccent, ColorInfo, ColorSuccess, ColorWarn}
	barW := maxInt(width-4, 16)
	var segs []string
	var legend []string
	for i := 0; i < len(labels) && i < len(vals); i++ {
		pct := (vals[i] / total) * 100
		w := int(math.Round((vals[i] / total) * float64(barW)))
		if vals[i] > 0 && w == 0 {
			w = 1
		}
		c := colors[i%len(colors)]
		segs = append(segs, lipgloss.NewStyle().Foreground(c).Render(strings.Repeat("█", w)))
		legend = append(legend, lipgloss.NewStyle().Foreground(c).Render("■")+" "+fmt.Sprintf("%s (%.0f%%)", labels[i], pct))
	}
	return strings.Join(segs, "") + "\n" + strings.Join(legend, "  ")
}

func (ctx *RenderContext) renderQueryDetails(n Node, width int) string {
	source := ctx.argStr(n, 0)
	sql := ctx.argStr(n, 1)
	normSQL := strings.Join(strings.Fields(sql), " ")

	// Derive elapsed_ms, row_count, and truncated ONLY from actual QueryCache execution, never LLM numbers.
	var meta string
	var matched *Node
	if ctx.QueryCache != nil {
		if node, ok := ctx.QueryCache[source+"\x00"+sql]; ok {
			matched = &node
		} else {
			for k, node := range ctx.QueryCache {
				parts := strings.SplitN(k, "\x00", 2)
				if len(parts) == 2 && (parts[0] == source || source == "") && strings.Join(strings.Fields(parts[1]), " ") == normSQL {
					nCopy := node
					matched = &nCopy
					break
				}
			}
		}
	}
	if matched != nil && matched.Kind == KindObject {
		ms := 0.0
		if f, ok := matched.Fields["elapsed_ms"]; ok && f.Kind == KindNumber {
			ms = f.Num
		}
		rowCount := 0
		if r, ok := matched.Fields["rows"]; ok && r.Kind == KindArray {
			rowCount = len(r.Items)
		}
		trunc := false
		if tr, ok := matched.Fields["truncated"]; ok && tr.Kind == KindBool {
			trunc = tr.Bool
		}
		meta = fmt.Sprintf("SQL [%s · %.0fms · %d rows", source, ms, rowCount)
		if trunc {
			meta += " · truncated"
		}
		meta += "]"
	} else {
		meta = fmt.Sprintf("SQL [%s · not executed]", source)
	}
	return styleMuted.Render(meta) + "\n" + styleMuted.Render(truncate(normSQL, width-2))
}

func (ctx *RenderContext) renderForm(n Node, width int, visited map[string]bool) string {
	var parts []string
	if len(n.Args) > 2 {
		fields := ctx.resolve(n.Args[2], visited)
		if fields.Kind == KindArray {
			for _, f := range fields.Items {
				if r := ctx.renderNode(f, width-2, visited); r != "" {
					parts = append(parts, r)
				}
			}
		}
	}
	if len(n.Args) > 1 {
		if r := ctx.renderNode(n.Args[1], width-2, visited); r != "" {
			parts = append(parts, r)
		}
	}
	return styleCard.Width(maxInt(width-2, 20)).Render(strings.Join(parts, "\n\n"))
}

func (ctx *RenderContext) renderFormControl(n Node, width int, visited map[string]bool) string {
	label := ctx.argStr(n, 0)
	var body string
	if len(n.Args) > 1 {
		body = ctx.renderNode(n.Args[1], width, visited)
	}
	hint := ctx.argStr(n, 2)
	var lines []string
	if label != "" {
		lines = append(lines, styleTitle.Render(label))
	}
	if body != "" {
		lines = append(lines, body)
	}
	if hint != "" {
		lines = append(lines, styleMuted.Render(hint))
	}
	return strings.Join(lines, "\n")
}

func (ctx *RenderContext) renderSelect(n Node, width int, visited map[string]bool, kind WidgetKind) string {
	name := ctx.argStr(n, 0)
	var opts []Option
	if len(n.Args) > 1 {
		arr := ctx.resolve(n.Args[1], visited)
		if arr.Kind == KindArray {
			for _, it := range arr.Items {
				it = ctx.resolve(it, visited)
				if it.Kind == KindCall {
					if it.Name == "SelectItem" {
						opts = append(opts, Option{Value: ctx.argStr(it, 0), Label: ctx.argStr(it, 1)})
					} else if it.Name == "RadioItem" {
						opts = append(opts, Option{Value: ctx.argStr(it, 2), Label: ctx.argStr(it, 0)})
					}
				}
			}
		}
	}
	w := ctx.registerWidget(string(kind)+":"+name, kind, name, opts)
	focused := ctx.isFocused(w)

	var lines []string
	for i, o := range opts {
		cursor := "  "
		bullet := "( )"
		st := lipgloss.NewStyle().Foreground(ColorText)
		if i == w.Selected {
			bullet = "(•)"
			st = styleAccent
		}
		if focused && i == w.Selected {
			cursor = styleAccent.Render("> ")
		}
		lines = append(lines, fmt.Sprintf("%s%s %s", cursor, st.Render(bullet), st.Render(o.Label)))
	}
	if len(lines) == 0 {
		return styleMuted.Render("(no options)")
	}
	return strings.Join(lines, "\n")
}

func (ctx *RenderContext) renderButton(n Node) string {
	label := ctx.argStr(n, 0)
	w := ctx.registerWidget("btn:"+label, WidgetButton, label, nil)
	if ctx.isFocused(w) {
		return styleAccent.Render("▶ [ " + label + " ]")
	}
	return lipgloss.NewStyle().Bold(true).Foreground(ColorText).Render("[ " + label + " ]")
}

func (ctx *RenderContext) renderButtons(n Node, visited map[string]bool) string {
	if len(n.Args) == 0 {
		return ""
	}
	arr := ctx.resolve(n.Args[0], visited)
	if arr.Kind != KindArray {
		return ""
	}
	var btns []string
	for _, b := range arr.Items {
		btns = append(btns, ctx.renderNode(b, 20, visited))
	}
	return strings.Join(btns, "  ")
}

func (ctx *RenderContext) renderDiagram(n Node, width int, visited map[string]bool) string {
	// Diagram(nodes, edges) or Diagram(rawText)
	if len(n.Args) == 1 {
		s := ctx.asString(n.Args[0], visited)
		if s != "" {
			return renderBoxDiagramText(s, width)
		}
	}
	nodes := ctx.extractStringSlice(n, 0, visited)
	if len(nodes) == 0 {
		return styleMuted.Render("(empty diagram)")
	}
	var lines []string
	for i, nd := range nodes {
		box := styleCard.Render(nd)
		lines = append(lines, box)
		if i+1 < len(nodes) {
			lines = append(lines, styleAccent.Render("   │\n   ▼"))
		}
	}
	return strings.Join(lines, "\n")
}

func (ctx *RenderContext) renderTabs(n Node, width int, visited map[string]bool) string {
	if len(n.Args) == 0 {
		return ""
	}
	arr := ctx.resolve(n.Args[0], visited)
	if arr.Kind != KindArray || len(arr.Items) == 0 {
		return styleMuted.Render("(no tabs)")
	}
	var headers []string
	var firstBody string
	for i, it := range arr.Items {
		it = ctx.resolve(it, visited)
		if it.Kind != KindCall || it.Name != "TabItem" {
			continue
		}
		trig := ctx.argStr(it, 1)
		if i == 0 {
			headers = append(headers, styleAccent.Render("["+trig+"]"))
			if len(it.Args) > 2 {
				cArr := ctx.resolve(it.Args[2], visited)
				if cArr.Kind == KindArray {
					var parts []string
					for _, c := range cArr.Items {
						if r := ctx.renderNode(c, width, visited); r != "" {
							parts = append(parts, r)
						}
					}
					firstBody = strings.Join(parts, "\n")
				}
			}
		} else {
			headers = append(headers, styleMuted.Render(" "+trig+" "))
		}
	}
	return strings.Join(headers, " ") + "\n" + firstBody
}

func renderBoxDiagramText(raw string, width int) string {
	lines := strings.Split(strings.TrimSpace(raw), "\n")
	out := make([]string, 0, len(lines))
	for _, l := range lines {
		l = truncate(l, width)
		if strings.Contains(l, "▶") || strings.Contains(l, "◀") || strings.Contains(l, "──") {
			out = append(out, lipgloss.NewStyle().Foreground(EmberAccent).Render(l))
		} else {
			out = append(out, lipgloss.NewStyle().Foreground(ColorText).Render(l))
		}
	}
	return strings.Join(out, "\n")
}

func renderGridTable(headers []string, rows [][]string, isNum []bool, maxWidth int, maxRows int) string {
	if len(headers) == 0 {
		return ""
	}
	if maxRows > 0 && len(rows) > maxRows {
		rows = rows[:maxRows]
	}

	colW := make([]int, len(headers))
	for i, h := range headers {
		colW[i] = len([]rune(h))
	}
	for _, r := range rows {
		for i, c := range r {
			if i < len(colW) {
				if l := len([]rune(c)); l > colW[i] {
					colW[i] = l
				}
			}
		}
	}
	// Cap total width proportionally
	totalW := len(headers)*3 + 1
	for _, w := range colW {
		totalW += w
	}
	if totalW > maxWidth && len(colW) > 0 {
		avail := maxInt(maxWidth-(len(headers)*3+1), len(headers)*4)
		per := maxInt(avail/len(headers), 4)
		for i := range colW {
			if colW[i] > per {
				colW[i] = per
			}
		}
	}

	borderSt := styleMuted
	top := "┌"
	mid := "├"
	bot := "└"
	for i, w := range colW {
		seg := strings.Repeat("─", w+2)
		top += seg
		mid += seg
		bot += seg
		if i+1 < len(colW) {
			top += "┬"
			mid += "┼"
			bot += "┴"
		}
	}
	top += "┐"
	mid += "┤"
	bot += "┘"

	var out []string
	out = append(out, borderSt.Render(top))

	var hdrCells []string
	for i, h := range headers {
		hdrCells = append(hdrCells, styleHeaderCell.Render(" "+fmt.Sprintf("%-*s", colW[i], truncate(h, colW[i]))+" "))
	}
	out = append(out, borderSt.Render("│")+strings.Join(hdrCells, borderSt.Render("│"))+borderSt.Render("│"))
	out = append(out, borderSt.Render(mid))

	cellSt := withOptBg(lipgloss.NewStyle().Foreground(ColorText), ColorBg)
	for _, r := range rows {
		var cells []string
		for i := range headers {
			val := ""
			if i < len(r) {
				val = r[i]
			}
			t := truncate(val, colW[i])
			if i < len(isNum) && isNum[i] {
				t = fmt.Sprintf("%*s", colW[i], t)
			} else {
				t = fmt.Sprintf("%-*s", colW[i], t)
			}
			cells = append(cells, cellSt.Render(" "+t+" "))
		}
		out = append(out, borderSt.Render("│")+strings.Join(cells, borderSt.Render("│"))+borderSt.Render("│"))
	}
	out = append(out, borderSt.Render(bot))
	return strings.Join(out, "\n")
}

// Helper methods on RenderContext

func (ctx *RenderContext) registerWidget(id string, kind WidgetKind, label string, opts []Option) *WidgetState {
	if existing, ok := ctx.WidgetStates[id]; ok {
		existing.Options = opts
		if existing.Selected >= len(opts) && len(opts) > 0 {
			existing.Selected = 0
		}
		ctx.Widgets = append(ctx.Widgets, existing)
		return existing
	}
	w := &WidgetState{
		ID:      id,
		Kind:    kind,
		Label:   label,
		Options: opts,
	}
	ctx.WidgetStates[id] = w
	ctx.Widgets = append(ctx.Widgets, w)
	return w
}

func (ctx *RenderContext) isFocused(w *WidgetState) bool {
	if ctx.FocusedIdx < 0 || ctx.FocusedIdx >= len(ctx.Widgets) {
		return false
	}
	return ctx.Widgets[ctx.FocusedIdx] == w
}

type chartSeries struct {
	name   string
	values []float64
}

func (ctx *RenderContext) extractSeries(n Node, argIdx int, visited map[string]bool) []chartSeries {
	if argIdx >= len(n.Args) {
		return nil
	}
	arr := ctx.resolve(n.Args[argIdx], visited)
	if arr.Kind != KindArray {
		return nil
	}
	var out []chartSeries
	for _, it := range arr.Items {
		it = ctx.resolve(it, visited)
		if it.Kind != KindCall || it.Name != "Series" {
			continue
		}
		name := ctx.argStr(it, 0)
		var vals []float64
		if len(it.Args) > 1 {
			vArr := ctx.resolve(it.Args[1], visited)
			if vArr.Kind == KindArray {
				for _, v := range vArr.Items {
					v = ctx.resolve(v, visited)
					if v.Kind == KindNumber {
						vals = append(vals, v.Num)
					} else {
						vals = append(vals, 0)
					}
				}
			}
		}
		out = append(out, chartSeries{name: name, values: vals})
	}
	return out
}

func (ctx *RenderContext) extractStringSlice(n Node, argIdx int, visited map[string]bool) []string {
	if argIdx >= len(n.Args) {
		return nil
	}
	arr := ctx.resolve(n.Args[argIdx], visited)
	if arr.Kind != KindArray {
		return nil
	}
	out := make([]string, 0, len(arr.Items))
	for _, it := range arr.Items {
		out = append(out, ctx.asString(it, visited))
	}
	return out
}

func (ctx *RenderContext) argStr(n Node, idx int) string {
	if idx >= len(n.Args) {
		return ""
	}
	return ctx.asString(n.Args[idx], make(map[string]bool))
}

func (ctx *RenderContext) argNum(n Node, idx int) float64 {
	if idx >= len(n.Args) {
		return 0
	}
	r := ctx.resolve(n.Args[idx], make(map[string]bool))
	if r.Kind == KindNumber {
		return r.Num
	}
	return 0
}

func (ctx *RenderContext) asString(n Node, visited map[string]bool) string {
	n = ctx.resolve(n, visited)
	switch n.Kind {
	case KindString:
		return n.Str
	case KindNumber:
		return formatNumber(n.Num)
	case KindBool:
		if n.Bool {
			return "true"
		}
		return "false"
	case KindNull:
		return "null"
	default:
		return ""
	}
}

func (ctx *RenderContext) nodeToFlatMap(n Node, visited map[string]bool) map[string]string {
	n = ctx.resolve(n, visited)
	if n.Kind == KindString && strings.TrimSpace(n.Str) != "" {
		raw := strings.TrimSpace(n.Str)
		var obj map[string]any
		if err := json.Unmarshal([]byte(raw), &obj); err == nil {
			out := make(map[string]string, len(obj))
			for k, v := range obj {
				out[k] = fmt.Sprintf("%v", v)
			}
			return out
		}
		var arr []map[string]any
		if err := json.Unmarshal([]byte(raw), &arr); err == nil && len(arr) > 0 {
			out := make(map[string]string, len(arr[0]))
			for k, v := range arr[0] {
				out[k] = fmt.Sprintf("%v", v)
			}
			return out
		}
		return nil
	}
	if n.Kind != KindObject {
		return nil
	}
	out := make(map[string]string, len(n.Fields))
	for k, v := range n.Fields {
		out[k] = ctx.asString(v, visited)
	}
	return out
}

func unionKeys(a, b map[string]string) []string {
	seen := make(map[string]bool)
	var keys []string
	for k := range a {
		if !seen[k] {
			seen[k] = true
			keys = append(keys, k)
		}
	}
	for k := range b {
		if !seen[k] {
			seen[k] = true
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	return keys
}

func formatNumber(v float64) string {
	neg := v < 0
	if neg {
		v = -v
	}
	var intPart int64
	frac := ""
	if v == float64(int64(v)) {
		intPart = int64(v)
	} else {
		s := fmt.Sprintf("%.2f", v)
		parts := strings.SplitN(s, ".", 2)
		intPart, _ = strconv.ParseInt(parts[0], 10, 64)
		frac = "." + parts[1]
	}
	formatted := formatIndianInt(intPart) + frac
	if neg {
		return "-" + formatted
	}
	return formatted
}

func formatIndianInt(n int64) string {
	s := strconv.FormatInt(n, 10)
	if len(s) <= 3 {
		return s
	}
	last3 := s[len(s)-3:]
	rest := s[:len(s)-3]
	var groups []string
	for len(rest) > 2 {
		groups = append([]string{rest[len(rest)-2:]}, groups...)
		rest = rest[:len(rest)-2]
	}
	if rest != "" {
		groups = append([]string{rest}, groups...)
	}
	return strings.Join(groups, ",") + "," + last3
}

func truncate(s string, max int) string {
	if max <= 0 {
		return ""
	}
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	if max <= 1 {
		return string(r[:max])
	}
	return string(r[:max-1]) + "…"
}

func padBetween(parts []string, sep string) []string {
	if len(parts) <= 1 {
		return parts
	}
	out := make([]string, 0, len(parts)*2-1)
	for i, p := range parts {
		if i > 0 {
			out = append(out, sep)
		}
		out = append(out, p)
	}
	return out
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func matchFilter(fv Node, op string, target Node) bool {
	if fv.Kind == KindNumber && target.Kind == KindNumber {
		switch op {
		case "==":
			return fv.Num == target.Num
		case "!=":
			return fv.Num != target.Num
		case ">":
			return fv.Num > target.Num
		case ">=":
			return fv.Num >= target.Num
		case "<":
			return fv.Num < target.Num
		case "<=":
			return fv.Num <= target.Num
		}
	}
	fs := nodeToString(fv)
	ts := nodeToString(target)
	switch op {
	case "==":
		return fs == ts
	case "!=":
		return fs != ts
	case "contains":
		return strings.Contains(strings.ToLower(fs), strings.ToLower(ts))
	case ">":
		return fs > ts
	case ">=":
		return fs >= ts
	case "<":
		return fs < ts
	case "<=":
		return fs <= ts
	}
	return false
}

func compareNodes(a, b Node) int {
	if a.Kind == KindNumber && b.Kind == KindNumber {
		if a.Num < b.Num {
			return -1
		}
		if a.Num > b.Num {
			return 1
		}
		return 0
	}
	sa := nodeToString(a)
	sb := nodeToString(b)
	if sa < sb {
		return -1
	}
	if sa > sb {
		return 1
	}
	return 0
}
