package openuitui

import "github.com/charmbracelet/lipgloss"

// ThemeNames lists the supported TUI/OpenUI themes in cycle order.
var ThemeNames = []string{"ember", "dark", "light", "high-contrast", "tokyo-night"}

// ThemePalette defines all colors for a theme.
type ThemePalette struct {
	Name           string
	Bg             lipgloss.TerminalColor // nil = inherit terminal background
	Accent         lipgloss.TerminalColor
	Text           lipgloss.TerminalColor
	Muted          lipgloss.TerminalColor
	Border         lipgloss.TerminalColor
	Surface        lipgloss.TerminalColor
	Success        lipgloss.TerminalColor
	Warn           lipgloss.TerminalColor
	Error          lipgloss.TerminalColor
	Info           lipgloss.TerminalColor
	CellSelectedFg lipgloss.TerminalColor
}

var currentThemeName = "ember"

// EmberAccent is the active theme's accent color (defaults to #FF5A1F).
var EmberAccent lipgloss.TerminalColor = lipgloss.Color("#FF5A1F")

// Active palette colors.
var (
	ColorBg      lipgloss.TerminalColor
	ColorText    lipgloss.TerminalColor = lipgloss.AdaptiveColor{Light: "#18181B", Dark: "#E4E4E7"}
	ColorMuted   lipgloss.TerminalColor = lipgloss.AdaptiveColor{Light: "#71717A", Dark: "#8E8E98"}
	ColorBorder  lipgloss.TerminalColor = lipgloss.AdaptiveColor{Light: "#D4D4D8", Dark: "#3F3F46"}
	ColorSurface lipgloss.TerminalColor = lipgloss.AdaptiveColor{Light: "#F4F4F5", Dark: "#1E1E24"}
	ColorSuccess lipgloss.TerminalColor = lipgloss.AdaptiveColor{Light: "#16A34A", Dark: "#4ADE80"}
	ColorWarn    lipgloss.TerminalColor = lipgloss.AdaptiveColor{Light: "#D97706", Dark: "#FBBF24"}
	ColorError   lipgloss.TerminalColor = lipgloss.AdaptiveColor{Light: "#DC2626", Dark: "#F87171"}
	ColorInfo    lipgloss.TerminalColor = lipgloss.AdaptiveColor{Light: "#2563EB", Dark: "#60A5FA"}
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

// PaletteFor returns the ThemePalette for the given theme name (defaults to "ember").
func PaletteFor(name string) ThemePalette {
	switch name {
	case "dark":
		return ThemePalette{
			Name:           "dark",
			Accent:         lipgloss.Color("#38BDF8"),
			Text:           lipgloss.Color("#E4E4E7"),
			Muted:          lipgloss.Color("#94A3B8"),
			Border:         lipgloss.Color("#334155"),
			Surface:        lipgloss.Color("#1E293B"),
			Success:        lipgloss.Color("#4ADE80"),
			Warn:           lipgloss.Color("#FBBF24"),
			Error:          lipgloss.Color("#F87171"),
			Info:           lipgloss.Color("#60A5FA"),
			CellSelectedFg: lipgloss.Color("#09090B"),
		}
	case "light":
		return ThemePalette{
			Name:           "light",
			Bg:             lipgloss.Color("#F8FAFC"),
			Accent:         lipgloss.Color("#EA580C"),
			Text:           lipgloss.Color("#18181B"),
			Muted:          lipgloss.Color("#52525B"),
			Border:         lipgloss.Color("#CBD5E1"),
			Surface:        lipgloss.Color("#FFFFFF"),
			Success:        lipgloss.Color("#16A34A"),
			Warn:           lipgloss.Color("#D97706"),
			Error:          lipgloss.Color("#DC2626"),
			Info:           lipgloss.Color("#2563EB"),
			CellSelectedFg: lipgloss.Color("#FFFFFF"),
		}
	case "high-contrast":
		return ThemePalette{
			Name:           "high-contrast",
			Accent:         lipgloss.Color("#FFD400"),
			Text:           lipgloss.Color("#FFFFFF"),
			Muted:          lipgloss.Color("#D4D4D8"),
			Border:         lipgloss.Color("#FFFFFF"),
			Surface:        lipgloss.Color("#000000"),
			Success:        lipgloss.Color("#00FF66"),
			Warn:           lipgloss.Color("#FFD400"),
			Error:          lipgloss.Color("#FF4D4D"),
			Info:           lipgloss.Color("#00E5FF"),
			CellSelectedFg: lipgloss.Color("#000000"),
		}
	case "tokyo-night":
		return ThemePalette{
			Name:           "tokyo-night",
			Bg:             lipgloss.Color("#1A1B26"),
			Accent:         lipgloss.Color("#7AA2F7"),
			Text:           lipgloss.Color("#C0CAF5"),
			Muted:          lipgloss.Color("#565F89"),
			Border:         lipgloss.Color("#3B4261"),
			Surface:        lipgloss.Color("#24283B"),
			Success:        lipgloss.Color("#9ECE6A"),
			Warn:           lipgloss.Color("#E0AF68"),
			Error:          lipgloss.Color("#F7768E"),
			Info:           lipgloss.Color("#7DCFFF"),
			CellSelectedFg: lipgloss.Color("#1A1B26"),
		}
	default: // "ember"
		return ThemePalette{
			Name:           "ember",
			Accent:         lipgloss.Color("#FF5A1F"),
			Text:           lipgloss.AdaptiveColor{Light: "#18181B", Dark: "#E4E4E7"},
			Muted:          lipgloss.AdaptiveColor{Light: "#71717A", Dark: "#8E8E98"},
			Border:         lipgloss.AdaptiveColor{Light: "#D4D4D8", Dark: "#3F3F46"},
			Surface:        lipgloss.AdaptiveColor{Light: "#F4F4F5", Dark: "#1E1E24"},
			Success:        lipgloss.AdaptiveColor{Light: "#16A34A", Dark: "#4ADE80"},
			Warn:           lipgloss.AdaptiveColor{Light: "#D97706", Dark: "#FBBF24"},
			Error:          lipgloss.AdaptiveColor{Light: "#DC2626", Dark: "#F87171"},
			Info:           lipgloss.AdaptiveColor{Light: "#2563EB", Dark: "#60A5FA"},
			CellSelectedFg: lipgloss.Color("#FFFFFF"),
		}
	}
}

func withOptBg(st lipgloss.Style, bg lipgloss.TerminalColor) lipgloss.Style {
	if bg != nil {
		return st.Background(bg)
	}
	return st
}

// ApplyTheme switches the active OpenUI TUI palette and rebuilds shared styles.
func ApplyTheme(name string) ThemePalette {
	p := PaletteFor(name)
	currentThemeName = p.Name
	ColorBg = p.Bg
	EmberAccent = p.Accent
	ColorText = p.Text
	ColorMuted = p.Muted
	ColorBorder = p.Border
	ColorSurface = p.Surface
	ColorSuccess = p.Success
	ColorWarn = p.Warn
	ColorError = p.Error
	ColorInfo = p.Info

	styleTitle = withOptBg(lipgloss.NewStyle().Bold(true).Foreground(ColorText), p.Bg)
	styleSubtitle = withOptBg(lipgloss.NewStyle().Foreground(ColorMuted), p.Bg)
	styleAccent = withOptBg(lipgloss.NewStyle().Bold(true).Foreground(EmberAccent), p.Bg)
	styleMuted = withOptBg(lipgloss.NewStyle().Foreground(ColorMuted), p.Bg)
	styleCard = withOptBg(lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(ColorBorder).Padding(0, 1), p.Bg)
	styleHighlight = withOptBg(lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(EmberAccent).Padding(0, 1), p.Bg)
	styleBadge = withOptBg(lipgloss.NewStyle().Foreground(EmberAccent).Bold(true), p.Bg)
	styleHeaderCell = withOptBg(lipgloss.NewStyle().Bold(true).Foreground(ColorText), p.Bg)
	return p
}

// CurrentThemeName returns the active theme name.
func CurrentThemeName() string {
	return currentThemeName
}
