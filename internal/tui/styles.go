package tui

import "github.com/charmbracelet/lipgloss"

var (
	accentColor = lipgloss.Color("#FF5A1F")
	textColor   = lipgloss.AdaptiveColor{Light: "#18181B", Dark: "#E4E4E7"}
	mutedColor  = lipgloss.AdaptiveColor{Light: "#71717A", Dark: "#8E8E98"}
	borderColor = lipgloss.AdaptiveColor{Light: "#D4D4D8", Dark: "#3F3F46"}
	errColor    = lipgloss.AdaptiveColor{Light: "#DC2626", Dark: "#F87171"}
	okColor     = lipgloss.AdaptiveColor{Light: "#16A34A", Dark: "#4ADE80"}
	warnColor   = lipgloss.AdaptiveColor{Light: "#D97706", Dark: "#FBBF24"}

	styleAccent    = lipgloss.NewStyle().Bold(true).Foreground(accentColor)
	styleText      = lipgloss.NewStyle().Foreground(textColor)
	styleBold      = lipgloss.NewStyle().Bold(true).Foreground(textColor)
	styleMuted     = lipgloss.NewStyle().Foreground(mutedColor)
	styleErr       = lipgloss.NewStyle().Foreground(errColor)
	styleOk        = lipgloss.NewStyle().Foreground(okColor)
	styleWarn      = lipgloss.NewStyle().Foreground(warnColor)
	styleTabActive = lipgloss.NewStyle().Bold(true).Foreground(accentColor).Underline(true)
	styleTabIdle   = lipgloss.NewStyle().Foreground(mutedColor)

	styleCellSelected = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#FFFFFF")).Background(accentColor)
	styleRowSelected  = lipgloss.NewStyle().Bold(true).Foreground(accentColor)
)

func paneStyle(active bool, w, h int) lipgloss.Style {
	var bc lipgloss.TerminalColor = borderColor
	if active {
		bc = accentColor
	}
	return lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(bc).
		Width(maxInt(w-2, 10)).
		Height(maxInt(h-2, 5))
}
