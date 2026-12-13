package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/Nirikshak01/neosql-ui/internal/connectors"
)

func (m Model) View() string {
	if m.width < 20 || m.height < 8 {
		return "Terminal too small"
	}

	if m.showSettings {
		return m.renderSettingsModal()
	}
	if m.showHelp {
		return m.renderHelpModal()
	}
	if m.showDiff {
		return m.renderDiffModal()
	}

	bodyH := maxInt(m.height-2, 6)
	var mainArea string
	if m.leftCollapsed {
		mainArea = m.renderRightPane(m.width, bodyH)
	} else {
		lw := m.leftPaneWidth()
		rw := m.rightPaneWidth()
		left := m.renderLeftPane(lw, bodyH)
		right := m.renderRightPane(rw, bodyH)
		mainArea = lipgloss.JoinHorizontal(lipgloss.Top, left, right)
	}

	footer := m.renderBottomBar()
	out := lipgloss.JoinVertical(lipgloss.Left, mainArea, footer)
	if bgColor != nil {
		return lipgloss.NewStyle().Background(bgColor).Foreground(textColor).Width(m.width).Height(m.height).Render(out)
	}
	return out
}

func (m Model) renderLeftPane(w, h int) string {
	innerW := maxInt(w-4, 14)

	roTag := ""
	if m.readOnly {
		roTag = " [RO]"
	}
	tableCount := 0
	if m.schema != nil {
		tableCount = len(m.schema.Tables)
	}
	header := styleAccent.Render(truncate(fmt.Sprintf("● %s (%s)%s · %d tables", m.sourceName, m.schema.Engine, roTag, tableCount), innerW))

	var chatLines []string
	chatLines = append(chatLines, header)
	chatLines = append(chatLines, styleMuted.Render(strings.Repeat("─", innerW)))

	if !m.aiEnabled() {
		chatLines = append(chatLines, styleBold.Render("AI Assistant"))
		chatLines = append(chatLines, styleMuted.Render(truncate("Set NEOSQL_BASE_URL,", innerW)))
		chatLines = append(chatLines, styleMuted.Render(truncate("NEOSQL_MODEL, NEOSQL_API_KEY", innerW)))
	} else {
		modeLabel := m.ag.Config.Model
		if m.ag.Config.Offline && !m.ag.Config.IsConfigured() {
			modeLabel = "offline demo"
		}
		chatLines = append(chatLines, styleBold.Render("AI · "+truncate(modeLabel, innerW-5)))
		sampleState := "samples: off"
		if m.ag.Runner != nil && !m.ag.Runner.NoSamples {
			sampleState = "samples: on"
		}
		chatLines = append(chatLines, styleMuted.Render(truncate("LLM sees schema + query results ("+sampleState+")", innerW)))
		histAvail := maxInt(h-9, 1)
		var renderedHist []string
		for _, entry := range m.chatHistory {
			switch entry.Role {
			case "user":
				prefix := "> "
				if entry.TurnIdx >= 0 && entry.TurnIdx == m.selectedTurn && len(m.chatTurns) > 1 {
					prefix = "▶ "
				}
				renderedHist = append(renderedHist, styleAccent.Render(prefix+truncate(entry.Text, innerW-2)))
			case "tool":
				label := "  " + entry.Text
				if entry.SQL != "" || entry.ErrText != "" {
					if entry.Expanded {
						label += " [-]"
					} else {
						label += " [+]"
					}
				}
				if entry.ErrText != "" {
					renderedHist = append(renderedHist, styleErr.Render(truncate(label, innerW)))
				} else {
					renderedHist = append(renderedHist, styleMuted.Render(truncate(label, innerW)))
				}
				if entry.Expanded {
					if entry.SQL != "" {
						for _, wl := range wrapText("SQL: "+entry.SQL, maxInt(innerW-4, 10)) {
							renderedHist = append(renderedHist, styleMuted.Render("    "+wl))
						}
					}
					if entry.ErrText != "" {
						for _, wl := range wrapText("Err: "+entry.ErrText, maxInt(innerW-4, 10)) {
							renderedHist = append(renderedHist, styleErr.Render("    "+wl))
						}
					}
				}
			case "error":
				renderedHist = append(renderedHist, styleErr.Render("! "+truncate(entry.Text, innerW-2)))
			default:
				renderedHist = append(renderedHist, styleOk.Render("✓ "+truncate(entry.Text, innerW-2)))
			}
		}
		start := 0
		if len(renderedHist) > histAvail {
			maxStart := len(renderedHist) - histAvail
			start = maxStart - m.chatScroll
			if start < 0 {
				start = 0
			}
			if start > maxStart {
				start = maxStart
			}
		}
		end := minInt(start+histAvail, len(renderedHist))
		chatLines = append(chatLines, renderedHist[start:end]...)
		if m.streaming {
			chatLines = append(chatLines, styleMuted.Render("▌ streaming…"))
		}
		// Pad so input stays anchored nicely at bottom when history is short
		for len(chatLines) < h-7 {
			chatLines = append(chatLines, "")
		}
		chatLines = append(chatLines, styleMuted.Render(strings.Repeat("─", innerW)))
		chatLines = append(chatLines, m.chatInput.View())
		chatLines = append(chatLines, styleMuted.Render(truncate("[Enter] Send  [Ctrl+O] SQL  [PgUp/Dn] Recall", innerW)))
	}

	return paneStyle(m.focus == focusChat, w, h).MaxHeight(h).Render(strings.Join(chatLines, "\n"))
}

func (m Model) renderRightPane(w, h int) string {
	innerW := maxInt(w-4, 20)
	innerH := maxInt(h-4, 4)

	tabs := []struct {
		kind  tabKind
		label string
	}{
		{tabTable, "[1] Dashboard"},
		{tabOpenUI, "[2] OpenUI"},
	}
	var tabParts []string
	for _, tb := range tabs {
		if tb.kind == m.activeTab {
			tabParts = append(tabParts, styleTabActive.Render(tb.label))
		} else {
			tabParts = append(tabParts, styleTabIdle.Render(tb.label))
		}
	}
	tabBar := strings.Join(tabParts, "   ")

	var body string
	switch m.activeTab {
	case tabTable:
		body = m.renderTableTab(innerW, innerH-2)
	case tabOpenUI:
		body = m.renderOpenUITab(innerW, innerH-2)
	}

	content := tabBar + "\n" + styleMuted.Render(strings.Repeat("─", innerW)) + "\n" + body
	return paneStyle(m.focus == focusRight, w, h).MaxHeight(h).Render(content)
}

func (m Model) renderTableTab(w, h int) string {
	tm, ok := m.currentTable()
	if !ok {
		return styleMuted.Render("No tables found.")
	}

	var lines []string

	// Top Dashboard KPI boxes for tables (clickable / switchable with [ / ] or t)
	if m.schema != nil && len(m.schema.Tables) > 0 && h >= 10 {
		maxCards := minInt(len(m.schema.Tables), 5)
		cardW := maxInt((w-(maxCards-1))/maxCards, 12)
		var cards []string
		for i := 0; i < maxCards; i++ {
			t := m.schema.Tables[i]
			active := i == m.selectedTableIdx
			var bc lipgloss.TerminalColor = borderColor
			valSt := styleBold
			if active {
				bc = accentColor
				valSt = styleAccent
			}
			cardBody := styleMuted.Render(truncate(t.Name, cardW-4)) + "\n" + valSt.Render(fmt.Sprintf("%d", t.RowCount))
			card := lipgloss.NewStyle().
				Border(lipgloss.RoundedBorder()).
				BorderForeground(bc).
				Padding(0, 1).
				Width(cardW - 2).
				Render(cardBody)
			cards = append(cards, card)
		}
		lines = append(lines, lipgloss.JoinHorizontal(lipgloss.Top, cards...))
	}

	// Header info + active filter/edit bar
	roNotice := ""
	if m.readOnly {
		roNotice = " · Read-Only"
	} else if len(tm.PrimaryKey) == 0 {
		roNotice = " · Read-Only (no PK)"
	}
	metaLine := styleBold.Render(tm.Name) + styleMuted.Render(fmt.Sprintf(" (%d rows · Page %d%s · [t] Next Table)", tm.RowCount, m.page+1, roNotice))
	if m.loadingTable {
		metaLine += "  " + styleAccent.Render("Loading…")
	}
	if m.filterText != "" {
		metaLine += "  " + styleAccent.Render("Filter: "+m.filterText)
	}
	lines = append(lines, truncate(metaLine, w))

	if m.mode == modeFilter {
		lines = append(lines, styleAccent.Render("Filter: ")+m.filterInput.View()+styleMuted.Render("  [Enter] Apply  [Esc] Clear/Exit"))
	} else if m.mode == modeEditCell {
		lines = append(lines, styleAccent.Render("Edit cell: ")+m.editInput.View())
	} else if m.mode == modeAddRow {
		col := tm.Columns[m.addColIdx]
		lines = append(lines, styleAccent.Render(fmt.Sprintf("Add row (%d/%d) %s: ", m.addColIdx+1, len(tm.Columns), col.Name))+m.editInput.View())
	}

	// Active table grid (takes up to ~half height when multiple tables exist)
	gridH := maxInt(h-9, 3)
	if m.schema != nil && len(m.schema.Tables) > 1 && h >= 22 {
		gridH = maxInt((h-9)/2, 6)
	}
	if m.tableResult != nil && len(m.tableResult.Columns) > 0 {
		if len(m.tableResult.Rows) == 0 {
			lines = append(lines, styleMuted.Render("(0 rows — press [Esc] to clear filter or [a] to add a row)"))
		} else {
			lines = append(lines, m.renderInteractiveGrid(m.tableResult, tm.Columns, w, gridH))
		}
	} else {
		lines = append(lines, styleMuted.Render("(no rows)"))
	}

	// Footer: pending changes + Referenced by
	var footerParts []string
	if len(m.pendingChanges) > 0 {
		footerParts = append(footerParts, styleAccent.Render(fmt.Sprintf("%d changes pending [v] Diff/Apply [u] Undo", len(m.pendingChanges))))
	}
	refs := referencedBy(m.schema, tm.Name)
	if len(refs) > 0 {
		var rStr []string
		for _, r := range refs {
			rStr = append(rStr, fmt.Sprintf("%s (%d)", r.Table, r.Rows))
		}
		footerParts = append(footerParts, styleMuted.Render("Referenced by: "+strings.Join(rStr, ", ")))
	}
	if len(footerParts) > 0 {
		lines = append(lines, strings.Join(footerParts, "  │  "))
	}

	// Render remaining database tables as live preview blocks below
	if m.schema != nil && len(m.schema.Tables) > 1 && m.allTables != nil {
		used := len(strings.Split(strings.Join(lines, "\n"), "\n"))
		remH := h - used - 1
		for i, t := range m.schema.Tables {
			if i == m.selectedTableIdx || remH < 5 {
				continue
			}
			res := m.allTables[t.Name]
			if res == nil || len(res.Columns) == 0 {
				continue
			}
			lines = append(lines, "")
			lines = append(lines, styleBold.Render(t.Name)+styleMuted.Render(fmt.Sprintf(" (%d rows)", t.RowCount)))
			previewRows := minInt(4, maxInt(remH-4, 2))
			lines = append(lines, m.renderPreviewGrid(res, t.Columns, w, previewRows))
			used = len(strings.Split(strings.Join(lines, "\n"), "\n"))
			remH = h - used - 1
		}
	}

	return strings.Join(lines, "\n")
}

func (m Model) renderPreviewGrid(res *connectors.QueryResult, colMeta []connectors.ColumnMeta, w, maxRows int) string {
	savedRow, savedCol := m.cursorRow, m.cursorCol
	m.cursorRow, m.cursorCol = -1, 0
	out := m.renderInteractiveGrid(res, colMeta, w, maxRows+2)
	m.cursorRow, m.cursorCol = savedRow, savedCol
	return out
}

func (m Model) renderInteractiveGrid(res *connectors.QueryResult, colMeta []connectors.ColumnMeta, w, maxRows int) string {
	cols := res.Columns
	if len(cols) == 0 {
		return ""
	}

	// Build badge map
	badges := make(map[string]string)
	for _, cm := range colMeta {
		var b string
		if cm.PrimaryKey {
			b += "*"
		}
		if cm.ForeignKey != "" {
			b += "→"
		}
		badges[cm.Name] = b
	}

	// Calculate visible column window based on width
	colW := make([]int, len(cols))
	for i, c := range cols {
		hdr := c + badges[c]
		if m.sortCol == c {
			if m.sortDir == "ASC" {
				hdr += "▲"
			} else {
				hdr += "▼"
			}
		}
		cw := len([]rune(hdr))
		for _, r := range res.Rows {
			if i < len(r) && r[i] != nil {
				l := len([]rune(fmt.Sprintf("%v", r[i])))
				if l > cw {
					cw = l
				}
			}
		}
		if cw > 24 {
			cw = 24
		}
		if cw < 4 {
			cw = 4
		}
		colW[i] = cw
	}

	// Determine visible column slice keeping cursorCol in view
	startCol := 0
	endCol := len(cols)
	usedW := 1
	for i := m.cursorCol; i < len(cols); i++ {
		usedW += colW[i] + 3
		if usedW > w && i > m.cursorCol {
			endCol = i
			break
		}
	}
	if usedW <= w {
		// Expand left if room
		for i := m.cursorCol - 1; i >= 0; i-- {
			if usedW+colW[i]+3 <= w {
				usedW += colW[i] + 3
				startCol = i
			} else {
				startCol = i + 1
				break
			}
		}
	} else {
		startCol = m.cursorCol
	}

	visCols := cols[startCol:endCol]
	visW := colW[startCol:endCol]

	// Header row
	var hdrCells []string
	for i, c := range visCols {
		hdr := c + badges[c]
		if m.sortCol == c {
			if m.sortDir == "ASC" {
				hdr += "▲"
			} else {
				hdr += "▼"
			}
		}
		hdrCells = append(hdrCells, styleBold.Render(fmt.Sprintf("%-*s", visW[i], truncate(hdr, visW[i]))))
	}
	var out []string
	out = append(out, " "+strings.Join(hdrCells, styleMuted.Render(" │ ")))
	out = append(out, styleMuted.Render(strings.Repeat("─", minInt(w, usedW))))

	// Visible row window
	visRowCap := maxInt(maxRows-2, 1)
	startRow := 0
	if m.cursorRow >= visRowCap {
		startRow = m.cursorRow - visRowCap + 1
	}
	for ri := startRow; ri < len(res.Rows) && ri < startRow+visRowCap; ri++ {
		r := res.Rows[ri]
		var cells []string
		for ci := startCol; ci < endCol; ci++ {
			val := ""
			if ci < len(r) && r[ci] != nil {
				val = fmt.Sprintf("%v", r[ci])
			}
			padded := fmt.Sprintf("%-*s", visW[ci-startCol], truncate(val, visW[ci-startCol]))
			if ri == m.cursorRow && ci == m.cursorCol {
				cells = append(cells, styleCellSelected.Render(padded))
			} else if ri == m.cursorRow {
				cells = append(cells, styleRowSelected.Render(padded))
			} else {
				cells = append(cells, styleText.Render(padded))
			}
		}
		out = append(out, " "+strings.Join(cells, styleMuted.Render(" │ ")))
	}
	return strings.Join(out, "\n")
}

func (m Model) renderRelationsTab(w, h int) string {
	if m.schema == nil {
		return styleMuted.Render("No schema loaded.")
	}
	if m.schema.Engine == "mongo" {
		var lines []string
		lines = append(lines, styleBold.Render("MongoDB Collections (no foreign-key relations inferred)"))
		lines = append(lines, "")
		for i, t := range m.schema.Tables {
			prefix := "  "
			st := styleText
			if i == m.erCursor {
				prefix = "▶ "
				st = styleAccent
			}
			lines = append(lines, st.Render(fmt.Sprintf("%s┌%s┐ (%d docs)", prefix, t.Name, t.RowCount)))
		}
		return strings.Join(lines, "\n")
	}

	if len(m.erEdges) == 0 {
		return styleMuted.Render("No foreign-key relationships found in schema.")
	}

	var lines []string
	lines = append(lines, styleBold.Render(truncate("Entity Relations (↑/↓ select, Enter open source, o open target)", w)))
	lines = append(lines, "")
	maxShow := maxInt(h-2, 1)
	start := 0
	if m.erCursor >= maxShow {
		start = m.erCursor - maxShow + 1
	}
	for i := start; i < len(m.erEdges) && len(lines)-2 < maxShow; i++ {
		e := m.erEdges[i]
		prefix := "  "
		st := styleText
		arrow := styleAccent.Render(fmt.Sprintf("──%s──▶", e.FromCol))
		if i == m.erCursor {
			prefix = styleAccent.Render("▶ ")
			st = styleBold
		}
		line := fmt.Sprintf("%s%s %s %s",
			prefix,
			st.Render("┌"+e.FromTable+"┐"),
			arrow,
			st.Render("┌"+e.ToTable+"┐"),
		)
		lines = append(lines, truncate(line, w))
	}
	return strings.Join(lines, "\n")
}

func (m Model) renderSQLTab(w, h int) string {
	var lines []string
	promptLabel := "SQL (read-only) [i] Edit  [x] CSV  [X] JSON"
	if m.mode == modeSQLEdit {
		promptLabel = "SQL Editor ([Enter] Run  [↑/↓] History  [Esc] Cancel)"
	}
	lines = append(lines, styleBold.Render(promptLabel))
	lines = append(lines, m.sqlInput.View())
	lines = append(lines, styleMuted.Render(strings.Repeat("─", w)))

	if m.sqlErr != "" {
		lines = append(lines, styleErr.Render("Error: "+m.sqlErr))
	} else if m.sqlResult != nil {
		lines = append(lines, m.renderInteractiveGrid(m.sqlResult, nil, w, maxInt(h-4, 3)))
	} else {
		lines = append(lines, styleMuted.Render("Press [i] to write a SELECT query."))
	}
	return strings.Join(lines, "\n")
}

func (m Model) renderOpenUITab(w, h int) string {
	if m.openui.Raw() == "" {
		if m.streaming {
			return styleAccent.Render("▌ Loading query & streaming OpenUI…")
		}
		if len(m.chatHistory) > 0 && m.chatHistory[len(m.chatHistory)-1].Role == "error" {
			errText := m.chatHistory[len(m.chatHistory)-1].Text
			return styleErr.Render("Error: "+truncate(errText, w-8)) + "\n\n" +
				styleMuted.Render(truncate("Next step: Press [c] to retry/edit prompt, [Ctrl+O] to inspect SQL/error, or [Ctrl+P] to check AI Settings.", w))
		}
		if m.ag != nil && (m.ag.Config.IsConfigured() || m.ag.Config.Offline) {
			return styleMuted.Render("Ask a question in the left AI prompt pane (press [Tab] or [c] to focus) to render live OpenUI charts, tables, and diffs here.")
		}
		return styleMuted.Render("OpenUI Canvas — Press [Ctrl+P] to configure AI Settings (or run `neosql demo --offline`).")
	}
	return m.openui.View()
}

func (m Model) renderDiffModal() string {
	var lines []string
	lines = append(lines, styleAccent.Render(fmt.Sprintf("Pending Changes (%d) — Before / After Diff", len(m.pendingChanges))))
	lines = append(lines, "")
	for i, prev := range m.diffPreviews {
		lines = append(lines, styleBold.Render(fmt.Sprintf("%d. %s %s", i+1, strings.ToUpper(string(prev.Change.Op)), prev.Change.Target)))
		if len(prev.Before) > 0 {
			for k, v := range prev.Before[0] {
				lines = append(lines, styleErr.Render(fmt.Sprintf("   - %s: %v", k, v)))
			}
		}
		if len(prev.After) > 0 {
			for k, v := range prev.After[0] {
				lines = append(lines, styleOk.Render(fmt.Sprintf("   + %s: %v", k, v)))
			}
		}
		lines = append(lines, "")
	}
	lines = append(lines, styleAccent.Render("[y/Enter] Apply   [u] Undo Last   [Esc] Close"))
	return paneStyle(true, m.width, m.height-1).Render(strings.Join(lines, "\n"))
}

func (m Model) renderHelpModal() string {
	help := []string{
		styleAccent.Render("NeoSQL Terminal Studio — Keyboard Shortcuts"),
		"",
		styleBold.Render("Global"),
		"  [1-2]        Switch tabs (Dashboard / OpenUI)",
		"  [Tab]        Switch focus (AI Chat <-> Right Pane)",
		"  [c]          Focus AI Chat prompt (Enter send, Shift+Enter newline)",
		"  [b]          Collapse/expand left AI Chat pane",
		"  [Ctrl+O]     Expand/collapse SQL & errors in AI Chat",
		"  [Ctrl+P / Alt+Space] Open Settings popup",
		"  [?]          Toggle help",
		"  [q] / Ctrl+C Quit",
		"",
		styleBold.Render("[1] Dashboard"),
		"  [t] / [ ] ]  Switch active table",
		"  [↑↓←→/hjkl]  Move cell cursor",
		"  [n] / [p]    Next / Previous 50-row page",
		"  [s]          Sort column (ASC / DESC / none)",
		"  [/]          Filter rows (substring or col=val)",
		"  [e] / [a]    Inline edit cell / Add row (requires PK)",
		"  [d]          Queue delete row (requires PK)",
		"  [v] / [u]    View diff & Apply / Undo last pending change",
		"  [g] / Enter  Jump to referenced Foreign Key row",
		"  [x] / [X]    Export current view to CSV / JSON",
		"",
		styleBold.Render("[3] SQL & [4] OpenUI"),
		"  [i] / Enter  Edit & run guarded read-only SQL",
		"  [Space/Enter] Interact with OpenUI Select / ConfirmChange",
		"",
		styleMuted.Render("Press [Esc] or [?] to close."),
	}
	return paneStyle(true, m.width, m.height-1).Render(strings.Join(help, "\n"))
}

func (m Model) renderBottomBar() string {
	keys := "[1-2] Tabs  [Tab] Pane  [c] AI  [e] Edit  [Ctrl+P/Alt+Space] Settings  [?] Help  [q] Quit"
	avail := m.width - len([]rune(keys)) - 5
	var bar string
	if avail <= 6 {
		bar = styleMuted.Render(truncate(keys, m.width))
	} else {
		msg := ""
		if m.errMsg != "" {
			msg = "  │  " + styleErr.Render(truncate(m.errMsg+" ([Esc] Dismiss)", avail))
		} else if m.statusMsg != "" {
			msg = "  │  " + styleOk.Render(truncate(m.statusMsg, avail))
		}
		bar = styleMuted.Render(keys) + msg
	}
	if bgColor != nil {
		return withBg(lipgloss.NewStyle().Width(m.width)).Render(bar)
	}
	return bar
}

func wrapText(s string, width int) []string {
	if width <= 1 {
		return []string{s}
	}
	runes := []rune(s)
	var lines []string
	for len(runes) > 0 {
		n := width
		if n > len(runes) {
			n = len(runes)
		}
		lines = append(lines, string(runes[:n]))
		runes = runes[n:]
	}
	return lines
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
