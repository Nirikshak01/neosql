package tui

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/charmbracelet/bubbles/textarea"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/Nirikshak01/neosql-ui/internal/agent"
	"github.com/Nirikshak01/neosql-ui/internal/connectors"
	"github.com/Nirikshak01/neosql-ui/internal/guard"
	"github.com/Nirikshak01/neosql-ui/internal/openuitui"
)

type focusPane int

const (
	focusTree focusPane = iota
	focusChat
	focusRight
)

type tabKind int

const (
	tabTable tabKind = iota
	tabOpenUI
)

type inputMode int

const (
	modeNone inputMode = iota
	modeFilter
	modeEditCell
	modeAddRow
	modeSQLEdit
)

type chatEntry struct {
	Role     string // "user", "tool", "assistant", "error"
	Text     string
	SQL      string
	ErrText  string
	Expanded bool
	TurnIdx  int // >= 0 for "user" entries linked to chatTurns
}

type chatTurn struct {
	Prompt    string
	OpenUIRaw string
}

type agentEventMsg struct {
	ev  agent.StreamEvent
	out string
	err error
	ch  chan agentEventMsg
}

type queryLoadedMsg struct {
	res *connectors.QueryResult
	err error
}

type sqlResultMsg struct {
	res *connectors.QueryResult
	err error
}

// Model is the root Bubble Tea model for the NeoSQL terminal studio.
type Model struct {
	ctx        context.Context
	reg        *connectors.Registry
	conn       connectors.Connector
	sourceName string
	schema     *connectors.SchemaInfo
	ag         *agent.Agent
	proposals  *connectors.ProposalStore
	readOnly   bool

	width         int
	height        int
	focus         focusPane
	leftCollapsed bool
	activeTab     tabKind
	mode          inputMode
	showHelp      bool
	showDiff      bool
	showSettings  bool

	settings           Settings
	settingsPath       string
	settingsState      settingsModalState
	flagReadOnly       bool
	flagBaseURL        string
	flagModel          string
	flagIncludeSamples bool

	// Left pane: table tree & AI chat
	selectedTableIdx int
	chatInput        textarea.Model
	chatHistory      []chatEntry
	chatTurns        []chatTurn
	selectedTurn     int
	chatScroll       int
	llmHistory       []agent.Message
	pendingPrompt    string
	streaming        bool

	// Right pane: [1] Dashboard
	tableResult    *connectors.QueryResult
	allTables      map[string]*connectors.QueryResult
	loadingTable   bool
	dashScroll     int
	cursorRow      int
	cursorCol      int
	page           int
	sortCol        string
	sortDir        string
	filterText     string
	filterInput    textinput.Model
	editInput      textinput.Model
	addColIdx      int
	addValues      map[string]any
	pendingChanges []connectors.Change
	diffPreviews   []*connectors.PreviewResult

	// Right pane: [2] Relations
	erEdges  []erEdge
	erCursor int

	// Right pane: [3] SQL
	sqlInput   textinput.Model
	sqlHistory []string
	sqlHistIdx int
	sqlResult  *connectors.QueryResult
	sqlErr     string

	// Right pane: [4] OpenUI
	openui openuitui.Model

	statusMsg string
	errMsg    string
}

// New creates a new NeoSQL TUI Model for the active connector and optional agent.
func New(ctx context.Context, reg *connectors.Registry, sourceName string, ag *agent.Agent, proposals *connectors.ProposalStore, readOnly bool) (Model, error) {
	conn, err := reg.Get(sourceName)
	if err != nil {
		return Model{}, err
	}
	schema, err := conn.Schema(ctx, false)
	if err != nil {
		return Model{}, err
	}

	chatIn := textarea.New()
	chatIn.Placeholder = "Ask NeoSQL (Enter to send)…"
	chatIn.ShowLineNumbers = false
	chatIn.SetPromptFunc(2, func(lineIdx int) string {
		if lineIdx == 0 {
			return "> "
		}
		return "  "
	})
	chatIn.FocusedStyle.CursorLine = lipgloss.NewStyle()
	chatIn.BlurredStyle.CursorLine = lipgloss.NewStyle()
	chatIn.CharLimit = 2000
	chatIn.SetWidth(36)
	chatIn.SetHeight(3)

	filterIn := textinput.New()
	filterIn.Placeholder = "Filter (text or col=val)…"
	filterIn.CharLimit = 200

	editIn := textinput.New()
	editIn.Placeholder = "New value…"
	editIn.CharLimit = 500

	sqlIn := textinput.New()
	sqlIn.Placeholder = "SELECT * FROM …"
	sqlIn.CharLimit = 2000

	m := Model{
		ctx:         ctx,
		reg:         reg,
		conn:        conn,
		sourceName:  sourceName,
		schema:      schema,
		ag:          ag,
		proposals:   proposals,
		readOnly:    readOnly || conn.ReadOnly(),
		width:       120,
		height:      36,
		focus:       focusRight,
		activeTab:   tabTable,
		chatInput:    chatIn,
		selectedTurn: -1,
		filterInput:  filterIn,
		editInput:   editIn,
		sqlInput:    sqlIn,
		sqlHistIdx:  -1,
		erEdges:      extractEREdges(schema),
		allTables:    make(map[string]*connectors.QueryResult),
		openui:       openuitui.NewModel(80, 26),
		flagReadOnly: readOnly,
		settings:     DefaultSettings(),
	}

	m.openui.SetQueryExecutor(func(source, statement string) (map[string]any, error) {
		targetConn := conn
		if source != "" && source != sourceName {
			if c, err := reg.Get(source); err == nil {
				targetConn = c
			}
		}
		stmt := statement
		if targetConn.Engine() != "mongo" {
			validated, err := guard.ValidateSQL(stmt)
			if err != nil {
				return nil, err
			}
			stmt = validated
		}
		res, err := targetConn.Query(ctx, stmt)
		if err != nil {
			return nil, err
		}
		return map[string]any{
			"columns":    res.Columns,
			"rows":       res.Rows,
			"truncated":  res.Truncated,
			"elapsed_ms": res.ElapsedMs,
		}, nil
	})

	if proposals != nil {
		m.openui.SetProposalLookup(func(changeID string) (openuitui.ProposalInfo, bool) {
			p, ok := proposals.Get(changeID)
			if !ok || p.Preview == nil {
				return openuitui.ProposalInfo{}, false
			}
			return openuitui.ProposalInfo{
				ChangeID:       p.ChangeID,
				Source:         p.Source,
				Op:             string(p.Preview.Change.Op),
				Target:         p.Preview.Change.Target,
				AffectedCount:  p.Preview.AffectedCount,
				CascadeDeletes: p.Preview.CascadeDeletes,
				Before:         p.Preview.Before,
				After:          p.Preview.After,
				Applied:        p.Applied,
			}, true
		})
	}

	m.applyThemeToInputs()

	if len(schema.Tables) > 0 {
		for i, t := range schema.Tables {
			res, qErr := fetchTablePage(ctx, conn, t, 0, "", "", "")
			if qErr == nil {
				m.allTables[t.Name] = res
				if i == 0 {
					m.tableResult = res
				}
			} else if i == 0 {
				m.errMsg = qErr.Error()
			}
		}
	}

	return m, nil
}

// ApplyRuntimeSettings applies CLI overrides and saved settings to the TUI model.
func (m *Model) ApplyRuntimeSettings(ov RuntimeOverrides, s Settings, settingsPath string) {
	m.flagReadOnly = ov.FlagReadOnly
	m.flagBaseURL = ov.FlagBaseURL
	m.flagModel = ov.FlagModel
	m.flagIncludeSamples = ov.FlagIncludeSamples
	m.settings = s
	m.settingsPath = settingsPath
	m.readOnly = ov.FlagReadOnly || s.ReadOnly || (m.conn != nil && m.conn.ReadOnly())
	if s.Theme != "" {
		ApplyTheme(s.Theme)
		m.applyThemeToInputs()
		m.openui.Rerender()
	}
}

func (m *Model) applyThemeToInputs() {
	base := withBg(lipgloss.NewStyle())
	m.chatInput.FocusedStyle.Base = base
	m.chatInput.BlurredStyle.Base = base
	m.chatInput.FocusedStyle.Text = styleText
	m.chatInput.BlurredStyle.Text = styleText
	m.chatInput.FocusedStyle.Placeholder = styleMuted
	m.chatInput.BlurredStyle.Placeholder = styleMuted
	m.chatInput.FocusedStyle.Prompt = styleAccent
	m.chatInput.BlurredStyle.Prompt = styleMuted
	m.chatInput.FocusedStyle.CursorLine = base
	m.chatInput.BlurredStyle.CursorLine = base
	m.chatInput.FocusedStyle.EndOfBuffer = base
	m.chatInput.BlurredStyle.EndOfBuffer = base
	m.chatInput.FocusedStyle.LineNumber = base
	m.chatInput.BlurredStyle.LineNumber = base
	m.filterInput.TextStyle = styleText
	m.filterInput.PlaceholderStyle = styleMuted
	m.editInput.TextStyle = styleText
	m.editInput.PlaceholderStyle = styleMuted
	m.sqlInput.TextStyle = styleText
	m.sqlInput.PlaceholderStyle = styleMuted
}

func (m Model) Init() tea.Cmd {
	return nil
}

func (m Model) currentTable() (connectors.TableMeta, bool) {
	if m.schema == nil || m.selectedTableIdx < 0 || m.selectedTableIdx >= len(m.schema.Tables) {
		return connectors.TableMeta{}, false
	}
	return m.schema.Tables[m.selectedTableIdx], true
}

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = maxInt(msg.Width, 40)
		m.height = maxInt(msg.Height, 12)
		rw := m.rightPaneWidth()
		m.openui.SetSize(maxInt(rw-4, 30), maxInt(m.height-7, 8))
		m.chatInput.SetWidth(maxInt(m.leftPaneWidth()-6, 16))
		m.sqlInput.Width = maxInt(rw-6, 20)
		return m, nil

	case queryLoadedMsg:
		m.loadingTable = false
		if msg.err != nil {
			m.errMsg = msg.err.Error()
		} else {
			m.tableResult = msg.res
			if tm, ok := m.currentTable(); ok {
				if m.allTables == nil {
					m.allTables = make(map[string]*connectors.QueryResult)
				}
				m.allTables[tm.Name] = msg.res
			}
			m.errMsg = ""
			m.cursorRow = 0
			m.cursorCol = 0
		}
		return m, nil

	case sqlResultMsg:
		if msg.err != nil {
			m.sqlErr = msg.err.Error()
			m.sqlResult = nil
		} else {
			m.sqlErr = ""
			m.sqlResult = msg.res
			m.statusMsg = fmt.Sprintf("Query returned %d rows (%dms)", len(msg.res.Rows), msg.res.ElapsedMs)
		}
		return m, nil

	case agentEventMsg:
		return m.handleAgentEvent(msg)

	case testConnResultMsg:
		m.settingsState.testingConn = false
		if msg.err != nil {
			m.settingsState.testErr = msg.err.Error()
			m.settingsState.testStatus = ""
		} else {
			m.settingsState.testStatus = msg.status
			m.settingsState.testErr = ""
		}
		return m, nil

	case openuitui.InteractionMsg:
		return m.handleOpenUIInteraction(msg)

	case tea.MouseMsg:
		return m.handleMouse(msg)

	case tea.KeyMsg:
		return m.handleKey(msg)
	}

	return m, nil
}

func (m Model) handleAgentEvent(msg agentEventMsg) (Model, tea.Cmd) {
	if msg.err != nil {
		m.streaming = false
		m.chatHistory = append(m.chatHistory, chatEntry{Role: "error", Text: msg.err.Error()})
		m.errMsg = msg.err.Error()
		return m, nil
	}
	switch msg.ev.Type {
	case "tool_start":
		sqlText := extractSQLFromToolDetail(msg.ev.Tool, msg.ev.Detail)
		m.chatHistory = append(m.chatHistory, chatEntry{
			Role: "tool",
			Text: "● " + msg.ev.Tool,
			SQL:  sqlText,
		})
	case "tool_done":
		if msg.ev.Error {
			for i := len(m.chatHistory) - 1; i >= 0; i-- {
				if m.chatHistory[i].Role == "tool" && m.chatHistory[i].ErrText == "" {
					m.chatHistory[i].ErrText = msg.ev.Detail
					m.chatHistory[i].Text = "✗ " + msg.ev.Tool + " (error)"
					break
				}
			}
		}
	case "token":
		m.openui.AppendChunk(msg.ev.Content)
	case "done":
		m.streaming = false
		m.chatHistory = append(m.chatHistory, chatEntry{Role: "assistant", Text: "Rendered OpenUI screen", TurnIdx: -1})
		uiOut := msg.out
		if uiOut == "" {
			uiOut = m.openui.Raw()
		}
		if uiOut != "" {
			if m.openui.Raw() == "" {
				m.openui.SetInput(uiOut)
			}
			m.openui.Finalize()
			if m.pendingPrompt != "" {
				m.chatTurns = append(m.chatTurns, chatTurn{
					Prompt:    m.pendingPrompt,
					OpenUIRaw: uiOut,
				})
				m.selectedTurn = len(m.chatTurns) - 1
				m.llmHistory = append(m.llmHistory,
					agent.Message{Role: "user", Content: m.pendingPrompt},
					agent.Message{Role: "assistant", Content: uiOut},
				)
				m.pendingPrompt = ""
			}
		}
		return m, nil
	case "error":
		m.streaming = false
		m.openui.Finalize()
		m.chatHistory = append(m.chatHistory, chatEntry{Role: "error", Text: msg.ev.Content})
		return m, nil
	}
	if msg.ch != nil {
		return m, waitAgentEventCmd(msg.ch)
	}
	return m, nil
}

func (m Model) handleOpenUIInteraction(msg openuitui.InteractionMsg) (Model, tea.Cmd) {
	if msg.Kind == openuitui.WidgetConfirmChange {
		if msg.Value == "apply" {
			if m.readOnly {
				m.errMsg = "Read-only mode: cannot apply proposed change"
				return m, nil
			}
			if m.proposals != nil && msg.ChangeID != "" {
				p, ok := m.proposals.Get(msg.ChangeID)
				if !ok || p.Preview == nil {
					m.errMsg = fmt.Sprintf("Proposal %s not found or expired", msg.ChangeID)
					return m, nil
				}
				if p.Applied {
					m.errMsg = fmt.Sprintf("Proposal %s already applied", msg.ChangeID)
					return m, nil
				}
				if p.Preview.Change.Op == connectors.OpUpdate || p.Preview.Change.Op == connectors.OpDelete {
					freshPrev, prevErr := m.conn.Preview(m.ctx, p.Preview.Change)
					if prevErr != nil {
						m.errMsg = fmt.Sprintf("Re-verify failed: %v", prevErr)
						return m, nil
					}
					if !rowsMatchBefore(p.Preview.Before, freshPrev.Before) {
						m.errMsg = "Row changed since proposal was created; please re-propose"
						return m, nil
					}
				}
				if err := m.proposals.MarkApplied(msg.ChangeID); err != nil {
					m.errMsg = err.Error()
					return m, nil
				}
				rec, err := m.conn.Apply(m.ctx, p.Preview.Change)
				if err != nil {
					m.errMsg = err.Error()
					return m, nil
				}
				_ = connectors.DefaultAuditLogger().Log(*rec, p.Preview.Change.Keys, p.Preview.Change.Values)
				m.openui.ClearQueryCache()
				m.openui.Rerender()
				if s, err := m.conn.Schema(m.ctx, false); err == nil {
					m.schema = s
					for _, t := range s.Tables {
						if res, qErr := fetchTablePage(m.ctx, m.conn, t, 0, "", "", ""); qErr == nil {
							m.allTables[t.Name] = res
						}
					}
				}
				m.statusMsg = fmt.Sprintf("Applied %s on %s (%d row)", rec.Op, rec.Target, rec.AffectedCount)
				return m, m.reloadCurrentTableCmd()
			}
		} else {
			m.statusMsg = "Cancelled proposed change"
		}
		return m, nil
	}

	// Send Select / RadioGroup / Button interaction back to agent
	followUp := fmt.Sprintf("Selected %s: %s", msg.Label, msg.Value)
	return m.startAgentPrompt(followUp)
}

func (m Model) handleKey(msg tea.KeyMsg) (Model, tea.Cmd) {
	k := msg.String()
	if k == "ctrl+c" {
		return m, tea.Quit
	}

	// Active modal inputs capture keys first
	if m.showSettings {
		return m.handleSettingsKey(msg)
	}
	if m.showHelp {
		if k == "?" || k == "esc" || k == "q" {
			m.showHelp = false
		}
		return m, nil
	}

	if k == "ctrl+p" || k == "alt+ " || (msg.Alt && (msg.Type == tea.KeySpace || string(msg.Runes) == " ")) {
		if m.showDiff {
			m.showDiff = false
		}
		m.openSettingsModal()
		return m, nil
	}

	if m.showDiff {
		switch k {
		case "esc", "q":
			m.showDiff = false
		case "u":
			m.undoLastChange()
			m.refreshDiffPreviews()
			if len(m.pendingChanges) == 0 {
				m.showDiff = false
			}
		case "y", "enter":
			return m.applyPendingChanges()
		}
		return m, nil
	}

	if m.mode != modeNone {
		return m.handleInputModeKey(msg)
	}

	if m.focus == focusChat {
		switch k {
		case "tab", "shift+tab", "esc":
			m.chatInput.Blur()
			m.focus = focusRight
			return m, nil
		case "pgup", "ctrl+up":
			if len(m.chatTurns) > 0 {
				if m.selectedTurn <= 0 {
					m.selectedTurn = 0
				} else {
					m.selectedTurn--
				}
				m.recallTurn(m.selectedTurn)
			}
			return m, nil
		case "pgdown", "ctrl+down":
			if len(m.chatTurns) > 0 {
				if m.selectedTurn+1 < len(m.chatTurns) {
					m.selectedTurn++
				} else {
					m.selectedTurn = len(m.chatTurns) - 1
				}
				m.recallTurn(m.selectedTurn)
			}
			return m, nil
		case "shift+enter", "alt+enter", "ctrl+j":
			m.chatInput.InsertString("\n")
			return m, nil
		case "ctrl+o":
			m.toggleChatToolsExpanded()
			return m, nil
		case "enter":
			q := strings.TrimSpace(m.chatInput.Value())
			if q == "" || m.streaming {
				return m, nil
			}
			m.chatInput.SetValue("")
			return m.startAgentPrompt(q)
		default:
			var cmd tea.Cmd
			m.chatInput, cmd = m.chatInput.Update(msg)
			return m, cmd
		}
	}

	// Global navigation keys (when not typing in an input)
	switch k {
	case "q":
		return m, tea.Quit
	case "?":
		m.showHelp = true
		return m, nil
	case "ctrl+o":
		m.toggleChatToolsExpanded()
		return m, nil
	case "b":
		m.leftCollapsed = !m.leftCollapsed
		if m.leftCollapsed {
			m.focus = focusRight
		}
		m.openui.SetSize(maxInt(m.rightPaneWidth()-4, 30), maxInt(m.height-7, 8))
		return m, nil
	case "tab", "shift+tab":
		if m.leftCollapsed {
			m.focus = focusRight
		} else if m.aiEnabled() {
			if m.focus == focusChat {
				m.focus = focusRight
				m.chatInput.Blur()
			} else {
				m.focus = focusChat
				m.chatInput.Focus()
			}
		} else {
			m.focus = focusRight
		}
		return m, nil
	case "c":
		if m.aiEnabled() {
			m.leftCollapsed = false
			m.focus = focusChat
			m.chatInput.Focus()
		}
		return m, nil
	case "1":
		m.activeTab = tabTable
		m.focus = focusRight
		m.chatInput.Blur()
		return m, nil
	case "2":
		m.activeTab = tabOpenUI
		m.focus = focusRight
		m.chatInput.Blur()
		return m, nil
	}

	switch m.activeTab {
	case tabTable:
		return m.handleTableKey(k)
	case tabOpenUI:
		var cmd tea.Cmd
		m.openui, cmd = m.openui.Update(msg)
		return m, cmd
	}
	return m, nil
}

func (m Model) handleInputModeKey(msg tea.KeyMsg) (Model, tea.Cmd) {
	k := msg.String()
	switch m.mode {
	case modeFilter:
		switch k {
		case "esc":
			hadFilter := m.filterText != ""
			m.filterText = ""
			m.filterInput.SetValue("")
			m.page = 0
			m.mode = modeNone
			m.filterInput.Blur()
			if hadFilter {
				return m, m.reloadCurrentTableCmd()
			}
			return m, nil
		case "enter":
			m.filterText = strings.TrimSpace(m.filterInput.Value())
			m.page = 0
			m.mode = modeNone
			m.filterInput.Blur()
			return m, m.reloadCurrentTableCmd()
		default:
			var cmd tea.Cmd
			m.filterInput, cmd = m.filterInput.Update(msg)
			return m, cmd
		}

	case modeEditCell:
		switch k {
		case "esc":
			m.mode = modeNone
			m.editInput.Blur()
			return m, nil
		case "enter":
			m.queueCellEdit(m.editInput.Value())
			m.mode = modeNone
			m.editInput.Blur()
			return m, nil
		default:
			var cmd tea.Cmd
			m.editInput, cmd = m.editInput.Update(msg)
			return m, cmd
		}

	case modeAddRow:
		tm, ok := m.currentTable()
		if !ok {
			m.mode = modeNone
			return m, nil
		}
		switch k {
		case "esc":
			m.mode = modeNone
			m.editInput.Blur()
			return m, nil
		case "enter":
			col := tm.Columns[m.addColIdx]
			val := m.editInput.Value()
			if val != "" {
				m.addValues[col.Name] = val
			}
			m.addColIdx++
			if m.addColIdx >= len(tm.Columns) {
				m.pendingChanges = append(m.pendingChanges, connectors.Change{
					Op:     connectors.OpInsert,
					Target: tm.Name,
					Values: m.addValues,
				})
				m.statusMsg = fmt.Sprintf("Queued INSERT into %s (%d pending)", tm.Name, len(m.pendingChanges))
				m.mode = modeNone
				m.editInput.Blur()
			} else {
				nextCol := tm.Columns[m.addColIdx]
				m.editInput.SetValue("")
				m.editInput.Placeholder = fmt.Sprintf("%s (%s)", nextCol.Name, nextCol.Type)
			}
			return m, nil
		default:
			var cmd tea.Cmd
			m.editInput, cmd = m.editInput.Update(msg)
			return m, cmd
		}

	case modeSQLEdit:
		switch k {
		case "esc":
			m.mode = modeNone
			m.sqlInput.Blur()
			return m, nil
		case "up":
			if len(m.sqlHistory) > 0 {
				if m.sqlHistIdx < 0 {
					m.sqlHistIdx = len(m.sqlHistory) - 1
				} else if m.sqlHistIdx > 0 {
					m.sqlHistIdx--
				}
				m.sqlInput.SetValue(m.sqlHistory[m.sqlHistIdx])
			}
			return m, nil
		case "down":
			if len(m.sqlHistory) > 0 && m.sqlHistIdx >= 0 {
				if m.sqlHistIdx+1 < len(m.sqlHistory) {
					m.sqlHistIdx++
					m.sqlInput.SetValue(m.sqlHistory[m.sqlHistIdx])
				} else {
					m.sqlHistIdx = -1
					m.sqlInput.SetValue("")
				}
			}
			return m, nil
		case "enter":
			q := strings.TrimSpace(m.sqlInput.Value())
			if q == "" {
				return m, nil
			}
			m.sqlHistory = append(m.sqlHistory, q)
			m.sqlHistIdx = -1
			m.mode = modeNone
			m.sqlInput.Blur()
			return m, m.runGuardedSQLCmd(q)
		default:
			var cmd tea.Cmd
			m.sqlInput, cmd = m.sqlInput.Update(msg)
			return m, cmd
		}
	}
	return m, nil
}

func (m Model) handleTreeKey(k string) (Model, tea.Cmd) {
	if m.schema == nil || len(m.schema.Tables) == 0 {
		return m, nil
	}
	switch k {
	case "up", "k":
		if m.selectedTableIdx > 0 {
			m.selectedTableIdx--
		}
	case "down", "j":
		if m.selectedTableIdx+1 < len(m.schema.Tables) {
			m.selectedTableIdx++
		}
	case "enter":
		m.page = 0
		m.sortCol = ""
		m.sortDir = ""
		m.filterText = ""
		m.activeTab = tabTable
		m.focus = focusRight
		return m, m.reloadCurrentTableCmd()
	}
	return m, nil
}

func (m Model) handleTableKey(k string) (Model, tea.Cmd) {
	tm, hasTable := m.currentTable()
	rowCount := 0
	colCount := 0
	if m.tableResult != nil {
		rowCount = len(m.tableResult.Rows)
		colCount = len(m.tableResult.Columns)
	}

	switch k {
	case "up", "k":
		if m.cursorRow > 0 {
			m.cursorRow--
		}
	case "down", "j":
		if m.cursorRow+1 < rowCount {
			m.cursorRow++
		}
	case "left", "h":
		if m.cursorCol > 0 {
			m.cursorCol--
		}
	case "right", "l":
		if m.cursorCol+1 < colCount {
			m.cursorCol++
		}
	case "n":
		if rowCount == pageSize {
			m.page++
			return m, m.reloadCurrentTableCmd()
		}
	case "p":
		if m.page > 0 {
			m.page--
			return m, m.reloadCurrentTableCmd()
		}
	case "]", "t":
		if m.schema != nil && len(m.schema.Tables) > 0 {
			m.selectedTableIdx = (m.selectedTableIdx + 1) % len(m.schema.Tables)
			m.page = 0
			m.cursorRow = 0
			m.cursorCol = 0
			m.filterText = ""
			m.sortCol = ""
			m.sortDir = ""
			if tm, ok := m.currentTable(); ok && m.allTables != nil {
				if cached, exists := m.allTables[tm.Name]; exists {
					m.tableResult = cached
				}
			}
			return m, m.reloadCurrentTableCmd()
		}
	case "[", "T":
		if m.schema != nil && len(m.schema.Tables) > 0 {
			m.selectedTableIdx = (m.selectedTableIdx - 1 + len(m.schema.Tables)) % len(m.schema.Tables)
			m.page = 0
			m.cursorRow = 0
			m.cursorCol = 0
			m.filterText = ""
			m.sortCol = ""
			m.sortDir = ""
			if tm, ok := m.currentTable(); ok && m.allTables != nil {
				if cached, exists := m.allTables[tm.Name]; exists {
					m.tableResult = cached
				}
			}
			return m, m.reloadCurrentTableCmd()
		}
	case "s":
		if colCount > 0 && m.cursorCol < colCount {
			col := m.tableResult.Columns[m.cursorCol]
			if m.sortCol != col {
				m.sortCol = col
				m.sortDir = "ASC"
			} else if m.sortDir == "ASC" {
				m.sortDir = "DESC"
			} else {
				m.sortCol = ""
				m.sortDir = ""
			}
			m.page = 0
			return m, m.reloadCurrentTableCmd()
		}
	case "/":
		m.mode = modeFilter
		m.filterInput.SetValue(m.filterText)
		m.filterInput.Focus()
		return m, nil
	case "r":
		m.loadingTable = true
		if s, err := m.conn.Schema(m.ctx, false); err == nil {
			m.schema = s
			for _, t := range s.Tables {
				if res, qErr := fetchTablePage(m.ctx, m.conn, t, 0, "", "", ""); qErr == nil {
					m.allTables[t.Name] = res
				}
			}
		}
		return m, m.reloadCurrentTableCmd()
	case "esc":
		m.errMsg = ""
		if m.filterText != "" {
			m.filterText = ""
			m.filterInput.SetValue("")
			m.page = 0
			return m, m.reloadCurrentTableCmd()
		}
		return m, nil
	case "e":
		if !hasTable || m.readOnly || len(tm.PrimaryKey) == 0 {
			m.errMsg = "Read-only: table has no primary key or studio is read-only"
			return m, nil
		}
		if rowCount == 0 || m.cursorCol >= colCount {
			return m, nil
		}
		rawCell := m.tableResult.Rows[m.cursorRow][m.cursorCol]
		curVal := ""
		if rawCell != nil {
			curVal = fmt.Sprintf("%v", rawCell)
		}
		m.mode = modeEditCell
		m.editInput.SetValue(curVal)
		m.editInput.Focus()
		return m, nil
	case "a":
		if !hasTable || m.readOnly || len(tm.PrimaryKey) == 0 || len(tm.Columns) == 0 {
			m.errMsg = "Read-only: cannot add row without primary key"
			return m, nil
		}
		m.mode = modeAddRow
		m.addColIdx = 0
		m.addValues = make(map[string]any)
		m.editInput.SetValue("")
		m.editInput.Placeholder = fmt.Sprintf("%s (%s)", tm.Columns[0].Name, tm.Columns[0].Type)
		m.editInput.Focus()
		return m, nil
	case "d":
		if !hasTable || m.readOnly || len(tm.PrimaryKey) == 0 {
			m.errMsg = "Read-only: cannot delete without primary key"
			return m, nil
		}
		m.queueRowDelete()
		return m, nil
	case "u":
		m.undoLastChange()
		return m, nil
	case "v":
		if len(m.pendingChanges) == 0 {
			m.statusMsg = "No pending changes"
			return m, nil
		}
		m.refreshDiffPreviews()
		m.showDiff = true
		return m, nil
	case "g", "enter":
		return m.jumpToForeignKey()
	case "x":
		if path, err := exportQueryResult(m.tableResult, "csv"); err != nil {
			m.errMsg = err.Error()
		} else {
			m.statusMsg = "Exported CSV to " + path
		}
		return m, nil
	case "X":
		if path, err := exportQueryResult(m.tableResult, "json"); err != nil {
			m.errMsg = err.Error()
		} else {
			m.statusMsg = "Exported JSON to " + path
		}
		return m, nil
	}
	return m, nil
}

func (m Model) handleRelationsKey(k string) (Model, tea.Cmd) {
	items := m.relationTargets()
	if len(items) == 0 {
		return m, nil
	}
	switch k {
	case "up", "k":
		if m.erCursor > 0 {
			m.erCursor--
		}
	case "down", "j":
		if m.erCursor+1 < len(items) {
			m.erCursor++
		}
	case "enter", "o":
		target := items[m.erCursor]
		if k == "o" && m.erCursor < len(m.erEdges) {
			target = m.erEdges[m.erCursor].ToTable
		}
		for i, t := range m.schema.Tables {
			if t.Name == target {
				m.selectedTableIdx = i
				m.page = 0
				m.filterText = ""
				m.sortCol = ""
				m.sortDir = ""
				m.activeTab = tabTable
				return m, m.reloadCurrentTableCmd()
			}
		}
	}
	return m, nil
}

func (m Model) handleSQLTabKey(k string) (Model, tea.Cmd) {
	switch k {
	case "i", "enter":
		m.mode = modeSQLEdit
		m.sqlInput.Focus()
		return m, nil
	case "x":
		if path, err := exportQueryResult(m.sqlResult, "csv"); err != nil {
			m.errMsg = err.Error()
		} else {
			m.statusMsg = "Exported SQL CSV to " + path
		}
		return m, nil
	case "X":
		if path, err := exportQueryResult(m.sqlResult, "json"); err != nil {
			m.errMsg = err.Error()
		} else {
			m.statusMsg = "Exported SQL JSON to " + path
		}
		return m, nil
	}
	return m, nil
}

func (m Model) relationTargets() []string {
	if m.schema == nil {
		return nil
	}
	if len(m.erEdges) == 0 {
		out := make([]string, 0, len(m.schema.Tables))
		for _, t := range m.schema.Tables {
			out = append(out, t.Name)
		}
		return out
	}
	out := make([]string, 0, len(m.erEdges))
	for _, e := range m.erEdges {
		out = append(out, e.FromTable)
	}
	return out
}

func (m Model) jumpToForeignKey() (Model, tea.Cmd) {
	tm, ok := m.currentTable()
	if !ok || m.tableResult == nil || m.cursorRow >= len(m.tableResult.Rows) || m.cursorCol >= len(m.tableResult.Columns) {
		return m, nil
	}
	colName := m.tableResult.Columns[m.cursorCol]
	var fk string
	for _, c := range tm.Columns {
		if c.Name == colName {
			fk = c.ForeignKey
			break
		}
	}
	if fk == "" {
		return m, nil
	}
	parts := strings.SplitN(fk, ".", 2)
	if len(parts) != 2 {
		return m, nil
	}
	targetTable, targetCol := parts[0], parts[1]
	val := fmt.Sprintf("%v", m.tableResult.Rows[m.cursorRow][m.cursorCol])

	for i, t := range m.schema.Tables {
		if t.Name == targetTable {
			m.selectedTableIdx = i
			m.page = 0
			m.sortCol = ""
			m.sortDir = ""
			m.filterText = fmt.Sprintf("%s=%s", targetCol, val)
			m.statusMsg = fmt.Sprintf("Jumped to %s where %s=%s", targetTable, targetCol, val)
			return m, m.reloadCurrentTableCmd()
		}
	}
	return m, nil
}

func (m *Model) queueCellEdit(newVal string) {
	tm, ok := m.currentTable()
	if !ok || m.tableResult == nil || m.cursorRow >= len(m.tableResult.Rows) || m.cursorCol >= len(m.tableResult.Columns) {
		return
	}
	colName := m.tableResult.Columns[m.cursorCol]
	keys := m.extractRowKeys(tm, m.tableResult.Rows[m.cursorRow])
	if len(keys) == 0 {
		m.errMsg = "Cannot edit: missing primary key value"
		return
	}
	m.pendingChanges = append(m.pendingChanges, connectors.Change{
		Op:     connectors.OpUpdate,
		Target: tm.Name,
		Keys:   keys,
		Values: map[string]any{colName: newVal},
	})
	m.statusMsg = fmt.Sprintf("Queued UPDATE %s.%s (%d pending — press [v] to diff/apply)", tm.Name, colName, len(m.pendingChanges))
}

func (m *Model) queueRowDelete() {
	tm, ok := m.currentTable()
	if !ok || m.tableResult == nil || m.cursorRow >= len(m.tableResult.Rows) {
		return
	}
	keys := m.extractRowKeys(tm, m.tableResult.Rows[m.cursorRow])
	if len(keys) == 0 {
		m.errMsg = "Cannot delete: missing primary key value"
		return
	}
	m.pendingChanges = append(m.pendingChanges, connectors.Change{
		Op:     connectors.OpDelete,
		Target: tm.Name,
		Keys:   keys,
	})
	m.statusMsg = fmt.Sprintf("Queued DELETE on %s (%d pending — press [v] to diff/apply)", tm.Name, len(m.pendingChanges))
}

func (m *Model) undoLastChange() {
	if len(m.pendingChanges) == 0 {
		m.statusMsg = "Nothing to undo"
		return
	}
	m.pendingChanges = m.pendingChanges[:len(m.pendingChanges)-1]
	m.statusMsg = fmt.Sprintf("Undid last change (%d pending)", len(m.pendingChanges))
}

func (m *Model) extractRowKeys(tm connectors.TableMeta, row []any) map[string]any {
	if m.tableResult == nil {
		return nil
	}
	keys := make(map[string]any)
	for _, pk := range tm.PrimaryKey {
		for ci, col := range m.tableResult.Columns {
			if col == pk && ci < len(row) {
				keys[pk] = row[ci]
			}
		}
	}
	return keys
}

func (m *Model) refreshDiffPreviews() {
	m.diffPreviews = nil
	for _, ch := range m.pendingChanges {
		prev, err := m.conn.Preview(m.ctx, ch)
		if err != nil {
			m.errMsg = err.Error()
			continue
		}
		m.diffPreviews = append(m.diffPreviews, prev)
	}
}

func (m Model) applyPendingChanges() (Model, tea.Cmd) {
	if m.readOnly {
		m.errMsg = "Read-only mode: cannot apply changes"
		return m, nil
	}
	applied := 0
	for _, ch := range m.pendingChanges {
		rec, err := m.conn.Apply(m.ctx, ch)
		if err != nil {
			m.errMsg = fmt.Sprintf("Apply failed after %d changes: %v", applied, err)
			return m, nil
		}
		_ = connectors.DefaultAuditLogger().Log(*rec, ch.Keys, ch.Values)
		applied++
	}
	m.pendingChanges = nil
	m.diffPreviews = nil
	m.showDiff = false
	m.statusMsg = fmt.Sprintf("Applied %d change(s)", applied)
	if s, err := m.conn.Schema(m.ctx, false); err == nil {
		m.schema = s
	}
	return m, m.reloadCurrentTableCmd()
}

func (m Model) reloadCurrentTableCmd() tea.Cmd {
	tm, ok := m.currentTable()
	if !ok {
		return nil
	}
	ctx := m.ctx
	conn := m.conn
	page := m.page
	sortCol := m.sortCol
	sortDir := m.sortDir
	filter := m.filterText
	return func() tea.Msg {
		res, err := fetchTablePage(ctx, conn, tm, page, sortCol, sortDir, filter)
		return queryLoadedMsg{res: res, err: err}
	}
}

func (m Model) runGuardedSQLCmd(q string) tea.Cmd {
	ctx := m.ctx
	conn := m.conn
	return func() tea.Msg {
		if conn.Engine() != "mongo" {
			validated, err := guard.ValidateSQL(q)
			if err != nil {
				return sqlResultMsg{err: err}
			}
			q = validated
		}
		res, err := conn.Query(ctx, q)
		return sqlResultMsg{res: res, err: err}
	}
}

func (m Model) aiEnabled() bool {
	return m.ag != nil && (m.ag.Config.IsConfigured() || m.ag.Config.Offline)
}

func (m Model) startAgentPrompt(prompt string) (Model, tea.Cmd) {
	if !m.aiEnabled() {
		m.errMsg = "AI not configured: set NEOSQL_BASE_URL, NEOSQL_MODEL, NEOSQL_API_KEY (or use --offline)"
		return m, nil
	}
	m.streaming = true
	m.activeTab = tabOpenUI
	m.pendingPrompt = prompt
	m.chatHistory = append(m.chatHistory, chatEntry{Role: "user", Text: prompt, TurnIdx: len(m.chatTurns)})
	m.openui.SetInput("")

	ch := make(chan agentEventMsg, 64)
	ag := m.ag
	ctx := m.ctx
	src := m.sourceName
	hist := append([]agent.Message(nil), m.llmHistory...)
	go func() {
		out, err := ag.Run(ctx, src, prompt, hist, nil, func(ev agent.StreamEvent) {
			if ev.Type == "done" {
				return
			}
			ch <- agentEventMsg{ev: ev, ch: ch}
		})
		if err != nil {
			ch <- agentEventMsg{err: err}
		} else {
			ch <- agentEventMsg{ev: agent.StreamEvent{Type: "done"}, out: out}
		}
		close(ch)
	}()

	return m, waitAgentEventCmd(ch)
}

func waitAgentEventCmd(ch chan agentEventMsg) tea.Cmd {
	return func() tea.Msg {
		msg, ok := <-ch
		if !ok {
			return agentEventMsg{ev: agent.StreamEvent{Type: "done"}}
		}
		return msg
	}
}

func (m *Model) recallTurn(idx int) {
	if idx < 0 || idx >= len(m.chatTurns) {
		return
	}
	m.selectedTurn = idx
	m.openui.SetInput(m.chatTurns[idx].OpenUIRaw)
	m.activeTab = tabOpenUI
	m.statusMsg = "Recalled prompt: " + truncate(m.chatTurns[idx].Prompt, 40)
}

func (m Model) handleMouse(msg tea.MouseMsg) (Model, tea.Cmd) {
	lw := m.leftPaneWidth()
	bodyH := maxInt(m.height-2, 6)

	switch msg.Button {
	case tea.MouseButtonWheelUp:
		if !m.leftCollapsed && msg.X < lw {
			if m.chatScroll > 0 {
				m.chatScroll--
			}
		} else if m.activeTab == tabOpenUI {
			m.openui.ScrollUp(3)
		} else if m.activeTab == tabTable && m.cursorRow > 0 {
			m.cursorRow--
		}
		return m, nil

	case tea.MouseButtonWheelDown:
		if !m.leftCollapsed && msg.X < lw {
			m.chatScroll++
		} else if m.activeTab == tabOpenUI {
			m.openui.ScrollDown(3)
		} else if m.activeTab == tabTable && m.tableResult != nil && m.cursorRow+1 < len(m.tableResult.Rows) {
			m.cursorRow++
		}
		return m, nil

	case tea.MouseButtonLeft:
		if msg.Action != tea.MouseActionPress {
			return m, nil
		}
		if !m.leftCollapsed && msg.X < lw {
			m.focus = focusChat
			if m.aiEnabled() {
				m.chatInput.Focus()
			}
			// Check if user clicked a previous prompt line in chatHistory
			relY := msg.Y - 3
			histLines := m.visibleChatHistoryStart(maxInt(bodyH-9, 1))
			clickedIdx := histLines + relY
			if clickedIdx >= 0 && clickedIdx < len(m.chatHistory) {
				entry := &m.chatHistory[clickedIdx]
				if entry.Role == "user" && entry.TurnIdx >= 0 && entry.TurnIdx < len(m.chatTurns) {
					m.recallTurn(entry.TurnIdx)
				} else if entry.Role == "tool" && (entry.SQL != "" || entry.ErrText != "") {
					entry.Expanded = !entry.Expanded
				}
			}
			return m, nil
		}
		// Right pane click: check tab bar (row 1-2) or KPI cards (row 3-7)
		m.chatInput.Blur()
		m.focus = focusRight
		if msg.Y <= 2 {
			rx := msg.X - lw - 2
			if rx < 18 {
				m.activeTab = tabTable
			} else {
				m.activeTab = tabOpenUI
			}
			return m, nil
		}
		if m.activeTab == tabTable && msg.Y >= 3 && msg.Y <= 7 && m.schema != nil && len(m.schema.Tables) > 0 {
			maxCards := minInt(len(m.schema.Tables), 5)
			rw := m.rightPaneWidth() - 4
			cardW := maxInt((rw-(maxCards-1))/maxCards, 12)
			rx := msg.X - lw - 2
			idx := rx / cardW
			if idx >= 0 && idx < maxCards {
				m.selectedTableIdx = idx
				m.page = 0
				m.filterText = ""
				m.sortCol = ""
				m.sortDir = ""
				return m, m.reloadCurrentTableCmd()
			}
		}
		return m, nil
	}
	return m, nil
}

func (m Model) visibleChatHistoryStart(avail int) int {
	if avail <= 0 || len(m.chatHistory) <= avail {
		return 0
	}
	maxStart := len(m.chatHistory) - avail
	start := maxStart - m.chatScroll
	if start < 0 {
		start = 0
	}
	if start > maxStart {
		start = maxStart
	}
	return start
}

func (m Model) leftPaneWidth() int {
	if m.leftCollapsed {
		return 0
	}
	w := (m.width * 36) / 100
	if w < 36 {
		w = 36
	}
	if w > 56 {
		w = 56
	}
	return w
}

func (m Model) rightPaneWidth() int {
	if m.leftCollapsed {
		return m.width
	}
	return maxInt(m.width-m.leftPaneWidth(), 30)
}

func rowsMatchBefore(a, b []map[string]any) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if len(a[i]) != len(b[i]) {
			return false
		}
		for k, va := range a[i] {
			vb, ok := b[i][k]
			if !ok || fmt.Sprintf("%v", va) != fmt.Sprintf("%v", vb) {
				return false
			}
		}
	}
	return true
}

func extractSQLFromToolDetail(tool, detail string) string {
	if tool != "query" || detail == "" {
		return ""
	}
	var args struct {
		Statement string `json:"statement"`
	}
	if err := json.Unmarshal([]byte(detail), &args); err == nil {
		return strings.TrimSpace(args.Statement)
	}
	return ""
}

func (m *Model) toggleChatToolsExpanded() {
	anyCollapsed := false
	for _, e := range m.chatHistory {
		if e.Role == "tool" && (e.SQL != "" || e.ErrText != "") && !e.Expanded {
			anyCollapsed = true
			break
		}
	}
	for i := range m.chatHistory {
		if m.chatHistory[i].Role == "tool" && (m.chatHistory[i].SQL != "" || m.chatHistory[i].ErrText != "") {
			m.chatHistory[i].Expanded = anyCollapsed
		}
	}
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
