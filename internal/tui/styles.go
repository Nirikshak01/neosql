package tui

import (
	"github.com/Nirikshak01/neosql-ui/internal/openuitui"
	"github.com/charmbracelet/lipgloss"
)

var ThemeNames = openuitui.ThemeNames

var (
	accentColor lipgloss.TerminalColor
	textColor   lipgloss.TerminalColor
	mutedColor  lipgloss.TerminalColor
	borderColor lipgloss.TerminalColor
	errColor    lipgloss.TerminalColor
	okColor     lipgloss.TerminalColor
	warnColor   lipgloss.TerminalColor

	styleAccent       lipgloss.Style
	styleText         lipgloss.Style
	styleBold         lipgloss.Style
	styleMuted        lipgloss.Style
	styleErr          lipgloss.Style
	styleOk           lipgloss.Style
	styleWarn         lipgloss.Style
	styleTabActive    lipgloss.Style
	styleTabIdle      lipgloss.Style
	styleCellSelected lipgloss.Style
	styleRowSelected  lipgloss.Style
)

func init() {
	ApplyTheme("ember")
}

// ApplyTheme applies the named theme ("ember", "dark", "light", "high-contrast") across TUI and OpenUI styles.
func ApplyTheme(name string) {
	p := openuitui.ApplyTheme(name)
	accentColor = p.Accent
	textColor = p.Text
	mutedColor = p.Muted
	borderColor = p.Border
	errColor = p.Error
	okColor = p.Success
	warnColor = p.Warn

	styleAccent = lipgloss.NewStyle().Bold(true).Foreground(accentColor)
	styleText = lipgloss.NewStyle().Foreground(textColor)
	styleBold = lipgloss.NewStyle().Bold(true).Foreground(textColor)
	styleMuted = lipgloss.NewStyle().Foreground(mutedColor)
	styleErr = lipgloss.NewStyle().Foreground(errColor)
	styleOk = lipgloss.NewStyle().Foreground(okColor)
	styleWarn = lipgloss.NewStyle().Foreground(warnColor)
	styleTabActive = lipgloss.NewStyle().Bold(true).Foreground(accentColor).Underline(true)
	styleTabIdle = lipgloss.NewStyle().Foreground(mutedColor)

	styleCellSelected = lipgloss.NewStyle().Bold(true).Foreground(p.CellSelectedFg).Background(accentColor)
	styleRowSelected = lipgloss.NewStyle().Bold(true).Foreground(accentColor)
}

// CurrentThemeName returns the active theme name.
func CurrentThemeName() string {
	return openuitui.CurrentThemeName()
}

func paneStyle(active bool, w, h int) lipgloss.Style {
	bc := borderColor
	if active {
		bc = accentColor
	}
	return lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(bc).
		Width(maxInt(w-2, 10)).
		Height(maxInt(h-2, 5))
}
