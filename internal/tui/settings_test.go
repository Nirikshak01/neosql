package tui

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Nirikshak01/neosql-ui/internal/openuitui"
	tea "github.com/charmbracelet/bubbletea"
)

func TestSettings_OpenCloseKeysAndHelpFooter(t *testing.T) {
	m := setupDemoModel(t)

	// Footer mentions Settings key
	if !strings.Contains(m.View(), "Settings") {
		t.Fatalf("expected footer to mention Settings, got:\n%s", m.View())
	}

	// Open with Ctrl+P
	next, _ := m.Update(tea.KeyMsg{Type: tea.KeyCtrlP})
	m1 := next.(Model)
	if !m1.showSettings {
		t.Fatal("expected Ctrl+P to open settings modal")
	}
	if !strings.Contains(m1.View(), "Settings") {
		t.Fatalf("expected settings modal in View, got:\n%s", m1.View())
	}

	// Close with Esc
	next, _ = m1.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m2 := next.(Model)
	if m2.showSettings {
		t.Fatal("expected Esc to close settings modal")
	}

	// Open with Alt+Space
	next, _ = m2.Update(tea.KeyMsg{Type: tea.KeySpace, Alt: true})
	m3 := next.(Model)
	if !m3.showSettings {
		t.Fatal("expected Alt+Space to open settings modal")
	}

	// Help modal mentions Ctrl+P and Alt+Space
	m2.showHelp = true
	hv := m2.View()
	if !strings.Contains(hv, "Ctrl+P") || !strings.Contains(hv, "Alt+Space") {
		t.Fatalf("expected help modal to mention Ctrl+P and Alt+Space, got:\n%s", hv)
	}
}

func TestSettings_ThemeLivePreviewAndRevertOnEsc(t *testing.T) {
	m := setupDemoModel(t)
	origTheme := CurrentThemeName()

	next, _ := m.Update(tea.KeyMsg{Type: tea.KeyCtrlP})
	m1 := next.(Model)

	// Cycle theme on row 0 with Right arrow
	next, _ = m1.Update(tea.KeyMsg{Type: tea.KeyRight})
	m1 = next.(Model)
	if CurrentThemeName() == origTheme {
		t.Fatalf("expected live theme preview to change theme from %q", origTheme)
	}

	// Esc without saving reverts theme
	next, _ = m1.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m1 = next.(Model)
	if CurrentThemeName() != origTheme {
		t.Fatalf("expected Esc to revert theme to %q, got %q", origTheme, CurrentThemeName())
	}
}

func TestSettings_BaseURLChangeDoesNotLeakOldAPIKey(t *testing.T) {
	m := setupDemoModel(t)
	m.ag.Config.BaseURL = "https://host-a.example/v1"
	m.ag.Config.APIKey = "sk-secret-host-a"

	m.openSettingsModal()
	m.setSettingsBaseURL("https://host-b.example/v1")

	if m.settingsState.apiKeyInput.Value() != "" {
		t.Fatalf("expected API key input to be cleared when BaseURL host changes, got %q", m.settingsState.apiKeyInput.Value())
	}
	if m.ag.Config.APIKey == "sk-secret-host-a" && m.ag.Config.BaseURL == "https://host-b.example/v1" {
		t.Fatal("old host API key must not be kept for new host")
	}
}

func TestSettings_APIKeyStoredNeverPlaintextInConfig(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "settings.json")
	t.Setenv("NEOSQL_PASSPHRASE", "test-passphrase-123")

	s := DefaultSettings()
	s.BaseURL = "https://api.example.com/v1"
	s.Model = "gpt-test"
	if err := SaveSettingsWithKey(cfgPath, &s, "sk-supersecret-9999"); err != nil {
		t.Fatalf("SaveSettingsWithKey: %v", err)
	}

	raw, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	if strings.Contains(string(raw), "sk-supersecret-9999") {
		t.Fatalf("SECURITY VIOLATION: plaintext API key found in settings.json: %s", string(raw))
	}
}

func TestSettings_ReadOnlyFlagLocksWriteToggle(t *testing.T) {
	m := setupDemoModel(t)
	m.flagReadOnly = true
	m.readOnly = true
	m.openSettingsModal()

	// Attempt to toggle read-only off
	m.toggleSettingsReadOnly()
	if !m.readOnly || !m.settingsState.draft.ReadOnly {
		t.Fatal("expected --read-only flag to lock write toggle ON")
	}
}

func TestSettings_EnvPrecedenceAndSourceLabels(t *testing.T) {
	t.Setenv("NEOSQL_MODEL", "env-override-model")
	m := setupDemoModel(t)
	m.openSettingsModal()
	v := m.View()
	if !strings.Contains(v, "[env]") {
		t.Fatalf("expected settings view to show [env] source label, got:\n%s", v)
	}
}

func TestSettings_TestConnectionButtonRealHTTP(t *testing.T) {
	hit := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hit = true
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"data":[{"id":"test-model"}]}`))
	}))
	defer srv.Close()

	msg := testLLMConnectionCmd(srv.URL, "sk-test", "test-model")()
	res, ok := msg.(testConnResultMsg)
	if !ok {
		t.Fatalf("expected testConnResultMsg, got %T", msg)
	}
	if !hit || res.err != nil {
		t.Fatalf("expected real HTTP hit and nil err, hit=%v err=%v", hit, res.err)
	}
}

func TestSettings_SmallTerminalRender(t *testing.T) {
	m := setupDemoModel(t)
	next, _ := m.Update(tea.WindowSizeMsg{Width: 50, Height: 16})
	m = next.(Model)
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyCtrlP})
	m = next.(Model)
	v := m.View()
	if v == "" || !strings.Contains(v, "Settings") {
		t.Fatalf("expected settings modal to render on small terminal, got:\n%s", v)
	}
}

func TestSettings_LightAndTokyoNightThemes(t *testing.T) {
	lightPal := openuitui.PaletteFor("light")
	if lightPal.Bg == nil {
		t.Fatal("expected light theme to set an explicit light Bg color so dark text is readable on dark terminals")
	}

	foundTokyo := false
	for _, name := range ThemeNames {
		if name == "tokyo-night" {
			foundTokyo = true
		}
	}
	if !foundTokyo {
		t.Fatalf("expected tokyo-night in ThemeNames, got %v", ThemeNames)
	}
	tokyoPal := openuitui.PaletteFor("tokyo-night")
	if tokyoPal.Name != "tokyo-night" || tokyoPal.Bg == nil {
		t.Fatalf("expected valid tokyo-night palette with Bg, got %+v", tokyoPal)
	}

	m := setupDemoModel(t)
	ApplyTheme("tokyo-night")
	m.applyThemeToInputs()
	if m.chatInput.FocusedStyle.EndOfBuffer.GetBackground() != tokyoPal.Bg {
		t.Fatalf("expected chatInput EndOfBuffer background to match tokyo-night %v, got %v", tokyoPal.Bg, m.chatInput.FocusedStyle.EndOfBuffer.GetBackground())
	}
}
