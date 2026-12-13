package openuitui

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"
)

// InteractionMsg is emitted when the user activates an interactive OpenUI widget
// (Select/RadioGroup submission, Button press, or ConfirmChange Apply/Cancel).
type InteractionMsg struct {
	WidgetID string
	Kind     WidgetKind
	Label    string
	Value    string
	ChangeID string
}

// Model is a Bubble Tea component that parses and renders streaming OpenUI Lang
// and handles keyboard interaction for interactive widgets.
type Model struct {
	raw     string
	ctx     *RenderContext
	width   int
	height  int
	scrollY int
	rendered string
}

// NewModel creates a new interactive OpenUI Lang TUI model.
func NewModel(width, height int) Model {
	return Model{
		width:  maxInt(width, 40),
		height: maxInt(height, 10),
		ctx: &RenderContext{
			Width:        maxInt(width, 40),
			FocusedIdx:   0,
			WidgetStates: make(map[string]*WidgetState),
		},
	}
}

// SetProposalLookup sets the authoritative ProposalStore lookup callback for ConfirmChange.
func (m *Model) SetProposalLookup(fn ProposalLookup) {
	m.ctx.ProposalLookup = fn
}

// ClearQueryCache clears cached Query() results so the next render re-executes live queries.
func (m *Model) ClearQueryCache() {
	m.ctx.QueryCache = nil
}

// Rerender forces an immediate re-render of the current OpenUI Lang source.
func (m *Model) Rerender() {
	m.rerender()
}

// SetQueryExecutor sets an optional callback for live Query("query", ...) evaluation.
func (m *Model) SetQueryExecutor(fn QueryExecutor) {
	m.ctx.QueryFn = fn
}

// ScrollUp scrolls the OpenUI view up by n lines.
func (m *Model) ScrollUp(n int) {
	m.scrollY = maxInt(0, m.scrollY-maxInt(n, 1))
}

// ScrollDown scrolls the OpenUI view down by n lines.
func (m *Model) ScrollDown(n int) {
	if m.rendered == "" {
		return
	}
	lines := strings.Split(m.rendered, "\n")
	maxScroll := maxInt(0, len(lines)-m.height)
	m.scrollY = minInt(maxScroll, m.scrollY+maxInt(n, 1))
}

// SetSize updates the available render dimensions.
func (m *Model) SetSize(w, h int) {
	m.width = maxInt(w, 30)
	m.height = maxInt(h, 6)
	m.ctx.Width = m.width
	m.rerender()
}

// SetInput replaces the OpenUI Lang source and re-parses.
func (m *Model) SetInput(raw string) {
	m.raw = raw
	m.scrollY = 0
	m.ctx.Finalized = false
	m.ctx.Program = Parse(raw)
	m.rerender()
}

// Finalize marks the stream as finished so incomplete streaming indicators are cleared
// and query-cache fallbacks can render if needed.
func (m *Model) Finalize() {
	m.ctx.Finalized = true
	m.rerender()
}

// AppendChunk appends a streaming token chunk and re-renders progressively.
func (m *Model) AppendChunk(chunk string) {
	m.raw += chunk
	m.ctx.Program = Parse(m.raw)
	m.rerender()
}

// Raw returns the current OpenUI Lang source.
func (m Model) Raw() string {
	return m.raw
}

// HasWidgets reports whether any interactive widgets are present.
func (m Model) HasWidgets() bool {
	return len(m.ctx.Widgets) > 0
}

func (m *Model) rerender() {
	if m.ctx.Program == nil {
		m.rendered = ""
		return
	}
	m.rendered = RenderWithContext(m.ctx)
	if len(m.ctx.Widgets) == 0 {
		m.ctx.FocusedIdx = -1
	} else if m.ctx.FocusedIdx < 0 || m.ctx.FocusedIdx >= len(m.ctx.Widgets) {
		m.ctx.FocusedIdx = 0
	}
}

// Update handles keyboard navigation and widget activation.
func (m Model) Update(msg tea.Msg) (Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.SetSize(msg.Width, msg.Height)
		return m, nil
	case tea.KeyMsg:
		return m.handleKey(msg)
	}
	return m, nil
}

func (m Model) handleKey(msg tea.KeyMsg) (Model, tea.Cmd) {
	k := msg.String()

	if len(m.ctx.Widgets) == 0 || m.ctx.FocusedIdx < 0 || m.ctx.FocusedIdx >= len(m.ctx.Widgets) {
		switch k {
		case "up", "k":
			if m.scrollY > 0 {
				m.scrollY--
			}
		case "down", "j":
			m.scrollY++
		case "pgup":
			m.scrollY = maxInt(0, m.scrollY-maxInt(m.height/2, 1))
		case "pgdown":
			m.scrollY += maxInt(m.height/2, 1)
		}
		return m, nil
	}

	w := m.ctx.Widgets[m.ctx.FocusedIdx]
	switch k {
	case "tab":
		m.ctx.FocusedIdx = (m.ctx.FocusedIdx + 1) % len(m.ctx.Widgets)
		m.rerender()
	case "shift+tab":
		m.ctx.FocusedIdx = (m.ctx.FocusedIdx - 1 + len(m.ctx.Widgets)) % len(m.ctx.Widgets)
		m.rerender()
	case "up", "k":
		if len(w.Options) > 0 && w.Selected > 0 {
			w.Selected--
			m.rerender()
		} else if m.scrollY > 0 {
			m.scrollY--
		}
	case "down", "j":
		if len(w.Options) > 0 && w.Selected+1 < len(w.Options) {
			w.Selected++
			m.rerender()
		} else {
			m.scrollY++
		}
	case "left", "h":
		if w.Kind == WidgetConfirmChange && len(w.Options) > 0 && w.Selected > 0 {
			w.Selected--
			m.rerender()
		}
	case "right", "l":
		if w.Kind == WidgetConfirmChange && len(w.Options) > 0 && w.Selected+1 < len(w.Options) {
			w.Selected++
			m.rerender()
		}
	case " ":
		if len(w.Options) > 0 {
			w.Selected = (w.Selected + 1) % len(w.Options)
			m.rerender()
		}
	case "enter":
		val := w.Label
		if len(w.Options) > 0 && w.Selected >= 0 && w.Selected < len(w.Options) {
			val = w.Options[w.Selected].Value
		}
		outMsg := InteractionMsg{
			WidgetID: w.ID,
			Kind:     w.Kind,
			Label:    w.Label,
			Value:    val,
			ChangeID: w.ChangeID,
		}
		return m, func() tea.Msg { return outMsg }
	}
	return m, nil
}

// View returns the rendered, scroll-clipped terminal output.
func (m Model) View() string {
	if m.rendered == "" {
		return ""
	}
	lines := strings.Split(m.rendered, "\n")
	if m.height <= 0 || len(lines) <= m.height {
		return m.rendered
	}
	start := minInt(m.scrollY, maxInt(0, len(lines)-m.height))
	end := minInt(start+m.height, len(lines))
	return strings.Join(lines[start:end], "\n")
}
