package openuitui

import "github.com/charmbracelet/lipgloss"

// EmberAccent is the signature #FF5A1F ember accent color.
var EmberAccent = lipgloss.Color("#FF5A1F")

// Adaptive palette for both dark and light terminals.
var (
	ColorText    = lipgloss.AdaptiveColor{Light: "#18181B", Dark: "#E4E4E7"}
	ColorMuted   = lipgloss.AdaptiveColor{Light: "#71717A", Dark: "#8E8E98"}
	ColorBorder  = lipgloss.AdaptiveColor{Light: "#D4D4D8", Dark: "#3F3F46"}
	ColorSurface = lipgloss.AdaptiveColor{Light: "#F4F4F5", Dark: "#1E1E24"}
	ColorSuccess = lipgloss.AdaptiveColor{Light: "#16A34A", Dark: "#4ADE80"}
	ColorWarn    = lipgloss.AdaptiveColor{Light: "#D97706", Dark: "#FBBF24"}
	ColorError   = lipgloss.AdaptiveColor{Light: "#DC2626", Dark: "#F87171"}
	ColorInfo    = lipgloss.AdaptiveColor{Light: "#2563EB", Dark: "#60A5FA"}
)

var (
	styleTitle      = lipgloss.NewStyle().Bold(true).Foreground(ColorText)
	styleSubtitle   = lipgloss.NewStyle().Foreground(ColorMuted)
	styleAccent     = lipgloss.NewStyle().Bold(true).Foreground(EmberAccent)
	styleMuted      = lipgloss.NewStyle().Foreground(ColorMuted)
	styleCard       = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(ColorBorder).Padding(0, 1)
	styleHighlight  = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(EmberAccent).Padding(0, 1)
	styleBadge      = lipgloss.NewStyle().Foreground(EmberAccent).Bold(true)
	styleHeaderCell = lipgloss.NewStyle().Bold(true).Foreground(ColorText)
)
