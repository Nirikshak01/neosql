package tui

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/Nirikshak01/neosql-ui/internal/agent"
	"github.com/Nirikshak01/neosql-ui/internal/secrets"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// Settings stores non-secret TUI preferences and metadata for the host-scoped API key.
// Plaintext API keys are NEVER written to this struct or JSON file.
type Settings struct {
	Theme           string                 `json:"theme"`
	BaseURL         string                 `json:"base_url,omitempty"`
	Model           string                 `json:"model,omitempty"`
	APIKeyHost      string                 `json:"api_key_host,omitempty"`
	APIKeyStorage   secrets.StorageKind    `json:"api_key_storage,omitempty"`
	APIKeyEncrypted *secrets.EncryptedBlob `json:"api_key_encrypted,omitempty"`
	MaxToolSteps    int                    `json:"max_tool_steps"`
	IncludeSamples  bool                   `json:"include_samples"`
	ReadOnly        bool                   `json:"read_only"`
}

// RuntimeOverrides captures CLI flags so flags & env vars stay above saved settings.
type RuntimeOverrides struct {
	FlagBaseURL        string
	FlagModel          string
	FlagReadOnly       bool
	FlagIncludeSamples bool
}

// DefaultSettings returns the factory default settings.
func DefaultSettings() Settings {
	return Settings{
		Theme:          "ember",
		MaxToolSteps:   agent.DefaultMaxToolSteps,
		IncludeSamples: false,
		ReadOnly:       false,
	}
}

// DefaultSettingsPath returns ~/.neosql/settings.json.
func DefaultSettingsPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".neosql", "settings.json"), nil
}

// LoadSettings reads settings from path, returning defaults if missing.
func LoadSettings(path string) (Settings, error) {
	s := DefaultSettings()
	if path == "" {
		return s, nil
	}
	b, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return s, nil
		}
		return s, err
	}
	if err := json.Unmarshal(b, &s); err != nil {
		return DefaultSettings(), err
	}
	if s.Theme == "" {
		s.Theme = "ember"
	}
	if s.MaxToolSteps <= 0 {
		s.MaxToolSteps = agent.DefaultMaxToolSteps
	}
	if s.MaxToolSteps > agent.MaxAllowedToolSteps {
		s.MaxToolSteps = agent.MaxAllowedToolSteps
	}
	return s, nil
}

// SaveSettingsWithKey persists non-secret settings to path (0600) and stores apiKey via internal/secrets.
func SaveSettingsWithKey(path string, s *Settings, apiKey string) error {
	if s.MaxToolSteps <= 0 {
		s.MaxToolSteps = agent.DefaultMaxToolSteps
	}
	if s.MaxToolSteps > agent.MaxAllowedToolSteps {
		s.MaxToolSteps = agent.MaxAllowedToolSteps
	}
	if apiKey != "" && s.BaseURL != "" {
		st, enc, err := secrets.StoreAPIKey(s.BaseURL, apiKey, nil)
		if err != nil {
			return err
		}
		s.APIKeyHost = secrets.NormalizeBaseURLHost(s.BaseURL)
		s.APIKeyStorage = st
		s.APIKeyEncrypted = enc
	} else if s.BaseURL == "" {
		s.APIKeyHost = ""
		s.APIKeyStorage = ""
		s.APIKeyEncrypted = nil
	}

	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, b, 0o600)
}

func envFirst(keys ...string) (string, string) {
	for _, k := range keys {
		if v := os.Getenv(k); v != "" {
			return v, k
		}
	}
	return "", ""
}

func (m Model) settingSources() (baseSrc, modelSrc, keySrc, roSrc, sampSrc string) {
	if m.flagBaseURL != "" {
		baseSrc = "flag"
	} else if v, _ := envFirst("NEOSQL_BASE_URL", "EMBER_BASE_URL"); v != "" {
		baseSrc = "env"
	} else if m.settings.BaseURL != "" {
		baseSrc = "saved"
	} else {
		baseSrc = "default"
	}

	if m.flagModel != "" {
		modelSrc = "flag"
	} else if v, _ := envFirst("NEOSQL_MODEL", "EMBER_MODEL"); v != "" {
		modelSrc = "env"
	} else if m.settings.Model != "" {
		modelSrc = "saved"
	} else {
		modelSrc = "default"
	}

	if v, _ := envFirst("NEOSQL_API_KEY", "EMBER_API_KEY", "OPENAI_API_KEY", "THESYS_API_KEY"); v != "" {
		keySrc = "env"
	} else if m.settings.APIKeyHost != "" && m.settings.APIKeyHost == secrets.NormalizeBaseURLHost(m.settingsState.baseURLInput.Value()) {
		keySrc = "saved"
	} else if m.ag != nil && m.ag.Config.APIKey != "" {
		keySrc = "saved"
	} else {
		keySrc = "default"
	}

	if m.flagReadOnly {
		roSrc = "flag"
	} else if m.conn != nil && m.conn.ReadOnly() {
		roSrc = "source"
	} else if m.settings.ReadOnly {
		roSrc = "saved"
	} else {
		roSrc = "default"
	}

	if m.flagIncludeSamples {
		sampSrc = "flag"
	} else if m.settings.IncludeSamples {
		sampSrc = "saved"
	} else {
		sampSrc = "default"
	}
	return
}

const (
	settingsRowTheme = iota
	settingsRowBaseURL
	settingsRowModel
	settingsRowAPIKey
	settingsRowMaxSteps
	settingsRowSamples
	settingsRowReadOnly
	settingsRowTestConn
	settingsRowSave
	settingsRowReset
	settingsRowClose
	settingsRowCount
)

type settingsModalState struct {
	cursor        int
	editing       bool
	prevTheme     string
	prevHost      string
	draft         Settings
	baseURLInput  textinput.Model
	modelInput    textinput.Model
	apiKeyInput   textinput.Model
	maxStepsInput textinput.Model
	testStatus    string
	testErr       string
	testingConn   bool
}

type testConnResultMsg struct {
	status string
	err    error
}

func testLLMConnectionCmd(baseURL, apiKey, model string) tea.Cmd {
	return func() tea.Msg {
		u := strings.TrimRight(strings.TrimSpace(baseURL), "/")
		if u == "" {
			return testConnResultMsg{err: fmt.Errorf("Base URL is empty")}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		client := &http.Client{Timeout: 10 * time.Second}

		// Try GET /models first
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u+"/models", nil)
		if err != nil {
			return testConnResultMsg{err: fmt.Errorf("%s", secrets.RedactSecrets(err.Error()))}
		}
		if apiKey != "" {
			req.Header.Set("Authorization", "Bearer "+apiKey)
		}
		resp, err := client.Do(req)
		if err != nil {
			return testConnResultMsg{err: fmt.Errorf("%s", secrets.RedactSecrets(err.Error()))}
		}
		bodyBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		resp.Body.Close()

		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			return testConnResultMsg{status: fmt.Sprintf("Connected (%d OK) to %s", resp.StatusCode, u)}
		}

		// Fallback to minimal POST /chat/completions if /models isn't supported
		if resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusMethodNotAllowed {
			payload, _ := json.Marshal(map[string]any{
				"model":      model,
				"messages":   []map[string]string{{"role": "user", "content": "ping"}},
				"max_tokens": 1,
			})
			req2, err2 := http.NewRequestWithContext(ctx, http.MethodPost, u+"/chat/completions", bytes.NewReader(payload))
			if err2 == nil {
				req2.Header.Set("Content-Type", "application/json")
				if apiKey != "" {
					req2.Header.Set("Authorization", "Bearer "+apiKey)
				}
				resp2, err2 := client.Do(req2)
				if err2 != nil {
					return testConnResultMsg{err: fmt.Errorf("%s", secrets.RedactSecrets(err2.Error()))}
				}
				b2, _ := io.ReadAll(io.LimitReader(resp2.Body, 1024))
				resp2.Body.Close()
				if resp2.StatusCode >= 200 && resp2.StatusCode < 300 {
					return testConnResultMsg{status: fmt.Sprintf("Connected (%d OK) to %s", resp2.StatusCode, u)}
				}
				return testConnResultMsg{err: fmt.Errorf("HTTP %d: %s", resp2.StatusCode, secrets.RedactSecrets(strings.TrimSpace(string(b2))))}
			}
		}

		return testConnResultMsg{err: fmt.Errorf("HTTP %d: %s", resp.StatusCode, secrets.RedactSecrets(strings.TrimSpace(string(bodyBytes))))}
	}
}

func (m *Model) openSettingsModal() {
	m.showSettings = true
	baseIn := textinput.New()
	baseIn.CharLimit = 300
	baseIn.Prompt = ""

	modelIn := textinput.New()
	modelIn.CharLimit = 150
	modelIn.Prompt = ""

	keyIn := textinput.New()
	keyIn.CharLimit = 300
	keyIn.Prompt = ""
	keyIn.EchoMode = textinput.EchoPassword
	keyIn.EchoCharacter = '•'

	stepsIn := textinput.New()
	stepsIn.CharLimit = 4
	stepsIn.Prompt = ""

	curBase := ""
	curModel := ""
	curKey := ""
	curSteps := agent.DefaultMaxToolSteps
	if m.ag != nil {
		curBase = m.ag.Config.BaseURL
		curModel = m.ag.Config.Model
		curKey = m.ag.Config.APIKey
		curSteps = m.ag.Config.EffectiveMaxToolSteps()
	}
	baseIn.SetValue(curBase)
	modelIn.SetValue(curModel)
	keyIn.SetValue(curKey)
	stepsIn.SetValue(strconv.Itoa(curSteps))

	draft := m.settings
	if draft.Theme == "" {
		draft.Theme = CurrentThemeName()
	}
	draft.MaxToolSteps = curSteps
	draft.ReadOnly = m.readOnly
	if m.ag != nil && m.ag.Runner != nil {
		draft.IncludeSamples = !m.ag.Runner.NoSamples
	}

	m.settingsState = settingsModalState{
		cursor:        0,
		prevTheme:     CurrentThemeName(),
		prevHost:      secrets.NormalizeBaseURLHost(curBase),
		draft:         draft,
		baseURLInput:  baseIn,
		modelInput:    modelIn,
		apiKeyInput:   keyIn,
		maxStepsInput: stepsIn,
	}
}

func (m *Model) setSettingsBaseURL(newURL string) {
	oldHost := secrets.NormalizeBaseURLHost(m.settingsState.prevHost)
	if oldHost == "" {
		oldHost = secrets.NormalizeBaseURLHost(m.settingsState.baseURLInput.Value())
	}
	m.settingsState.baseURLInput.SetValue(newURL)
	newHost := secrets.NormalizeBaseURLHost(newURL)
	if newHost != "" && oldHost != "" && newHost != oldHost {
		// Host changed: never carry over the old host's API key!
		m.settingsState.apiKeyInput.SetValue("")
		m.settingsState.prevHost = newHost
		if m.ag != nil {
			m.ag.Config.APIKey = ""
		}
	}
}

func (m *Model) toggleSettingsReadOnly() {
	if m.flagReadOnly || (m.conn != nil && m.conn.ReadOnly()) {
		m.settingsState.draft.ReadOnly = true
		m.readOnly = true
		m.settingsState.testErr = "Read-only is locked by --read-only flag / source"
		return
	}
	m.settingsState.draft.ReadOnly = !m.settingsState.draft.ReadOnly
}

func (m *Model) cycleTheme(delta int) {
	cur := m.settingsState.draft.Theme
	idx := 0
	for i, name := range ThemeNames {
		if name == cur {
			idx = i
			break
		}
	}
	idx = (idx + delta + len(ThemeNames)) % len(ThemeNames)
	m.settingsState.draft.Theme = ThemeNames[idx]
	ApplyTheme(m.settingsState.draft.Theme)
	m.applyThemeToInputs()
	m.openui.Rerender()
}

func (m Model) handleSettingsKey(msg tea.KeyMsg) (Model, tea.Cmd) {
	k := msg.String()

	if m.settingsState.editing {
		switch k {
		case "esc", "enter":
			m.settingsState.editing = false
			switch m.settingsState.cursor {
			case settingsRowBaseURL:
				m.settingsState.baseURLInput.Blur()
				newHost := secrets.NormalizeBaseURLHost(m.settingsState.baseURLInput.Value())
				if m.settingsState.prevHost != "" && newHost != m.settingsState.prevHost {
					m.settingsState.apiKeyInput.SetValue("")
					m.settingsState.prevHost = newHost
				}
			case settingsRowModel:
				m.settingsState.modelInput.Blur()
			case settingsRowAPIKey:
				m.settingsState.apiKeyInput.Blur()
			case settingsRowMaxSteps:
				m.settingsState.maxStepsInput.Blur()
				v, err := strconv.Atoi(strings.TrimSpace(m.settingsState.maxStepsInput.Value()))
				if err != nil || v <= 0 {
					v = agent.DefaultMaxToolSteps
				}
				if v > agent.MaxAllowedToolSteps {
					v = agent.MaxAllowedToolSteps
				}
				m.settingsState.draft.MaxToolSteps = v
				m.settingsState.maxStepsInput.SetValue(strconv.Itoa(v))
			}
			return m, nil
		default:
			var cmd tea.Cmd
			switch m.settingsState.cursor {
			case settingsRowBaseURL:
				m.settingsState.baseURLInput, cmd = m.settingsState.baseURLInput.Update(msg)
			case settingsRowModel:
				m.settingsState.modelInput, cmd = m.settingsState.modelInput.Update(msg)
			case settingsRowAPIKey:
				m.settingsState.apiKeyInput, cmd = m.settingsState.apiKeyInput.Update(msg)
			case settingsRowMaxSteps:
				m.settingsState.maxStepsInput, cmd = m.settingsState.maxStepsInput.Update(msg)
			}
			return m, cmd
		}
	}

	switch k {
	case "esc":
		// Revert live-previewed theme if not saved
		ApplyTheme(m.settingsState.prevTheme)
		m.applyThemeToInputs()
		m.openui.Rerender()
		m.showSettings = false
		return m, nil
	case "up", "k", "shift+tab":
		m.settingsState.cursor = (m.settingsState.cursor - 1 + settingsRowCount) % settingsRowCount
		return m, nil
	case "down", "j", "tab":
		m.settingsState.cursor = (m.settingsState.cursor + 1) % settingsRowCount
		return m, nil
	case "left", "h":
		switch m.settingsState.cursor {
		case settingsRowTheme:
			m.cycleTheme(-1)
		case settingsRowMaxSteps:
			if m.settingsState.draft.MaxToolSteps > 1 {
				m.settingsState.draft.MaxToolSteps--
				m.settingsState.maxStepsInput.SetValue(strconv.Itoa(m.settingsState.draft.MaxToolSteps))
			}
		}
		return m, nil
	case "right", "l":
		switch m.settingsState.cursor {
		case settingsRowTheme:
			m.cycleTheme(1)
		case settingsRowMaxSteps:
			if m.settingsState.draft.MaxToolSteps < agent.MaxAllowedToolSteps {
				m.settingsState.draft.MaxToolSteps++
				m.settingsState.maxStepsInput.SetValue(strconv.Itoa(m.settingsState.draft.MaxToolSteps))
			}
		}
		return m, nil
	case "enter", " ":
		switch m.settingsState.cursor {
		case settingsRowTheme:
			m.cycleTheme(1)
		case settingsRowBaseURL:
			m.settingsState.editing = true
			m.settingsState.baseURLInput.Focus()
		case settingsRowModel:
			m.settingsState.editing = true
			m.settingsState.modelInput.Focus()
		case settingsRowAPIKey:
			m.settingsState.editing = true
			m.settingsState.apiKeyInput.Focus()
		case settingsRowMaxSteps:
			m.settingsState.editing = true
			m.settingsState.maxStepsInput.Focus()
		case settingsRowSamples:
			if m.flagIncludeSamples {
				m.settingsState.testErr = "Sample rows ON is locked by --include-samples flag"
			} else {
				m.settingsState.draft.IncludeSamples = !m.settingsState.draft.IncludeSamples
			}
		case settingsRowReadOnly:
			m.toggleSettingsReadOnly()
		case settingsRowTestConn:
			m.settingsState.testingConn = true
			m.settingsState.testStatus = "Testing connection…"
			m.settingsState.testErr = ""
			effKey := m.settingsState.apiKeyInput.Value()
			if effKey == "" && m.ag != nil {
				effKey = m.ag.Config.ResolveKey()
			}
			return m, testLLMConnectionCmd(m.settingsState.baseURLInput.Value(), effKey, m.settingsState.modelInput.Value())
		case settingsRowSave:
			return m.saveAndApplySettings()
		case settingsRowReset:
			def := DefaultSettings()
			m.settingsState.draft = def
			if m.flagReadOnly || (m.conn != nil && m.conn.ReadOnly()) {
				m.settingsState.draft.ReadOnly = true
			}
			m.settingsState.baseURLInput.SetValue("")
			m.settingsState.modelInput.SetValue("")
			m.settingsState.apiKeyInput.SetValue("")
			m.settingsState.maxStepsInput.SetValue(strconv.Itoa(def.MaxToolSteps))
			ApplyTheme(def.Theme)
			m.applyThemeToInputs()
			m.openui.Rerender()
			m.settingsState.testStatus = "Reset to defaults (press Save to persist)"
			m.settingsState.testErr = ""
		case settingsRowClose:
			ApplyTheme(m.settingsState.prevTheme)
			m.applyThemeToInputs()
			m.openui.Rerender()
			m.showSettings = false
		}
		return m, nil
	}
	return m, nil
}

func (m Model) saveAndApplySettings() (Model, tea.Cmd) {
	s := m.settingsState.draft
	s.BaseURL = strings.TrimSpace(m.settingsState.baseURLInput.Value())
	s.Model = strings.TrimSpace(m.settingsState.modelInput.Value())
	apiKey := strings.TrimSpace(m.settingsState.apiKeyInput.Value())
	if v, err := strconv.Atoi(strings.TrimSpace(m.settingsState.maxStepsInput.Value())); err == nil && v > 0 {
		if v > agent.MaxAllowedToolSteps {
			v = agent.MaxAllowedToolSteps
		}
		s.MaxToolSteps = v
	}

	// Enforce --read-only / connector read-only lock
	if m.flagReadOnly || (m.conn != nil && m.conn.ReadOnly()) {
		s.ReadOnly = true
	}

	cfgPath := m.settingsPath
	if cfgPath == "" {
		cfgPath, _ = DefaultSettingsPath()
	}
	if cfgPath != "" {
		if err := SaveSettingsWithKey(cfgPath, &s, apiKey); err != nil {
			m.settingsState.testErr = "Save failed: " + err.Error()
			return m, nil
		}
	}

	m.settings = s
	m.readOnly = s.ReadOnly || m.flagReadOnly || (m.conn != nil && m.conn.ReadOnly())
	ApplyTheme(s.Theme)
	m.applyThemeToInputs()
	m.openui.Rerender()

	if m.ag != nil {
		// Precedence: flag > env > saved
		if m.flagBaseURL == "" && os.Getenv("NEOSQL_BASE_URL") == "" && os.Getenv("EMBER_BASE_URL") == "" && s.BaseURL != "" {
			m.ag.Config.BaseURL = s.BaseURL
		}
		if m.flagModel == "" && os.Getenv("NEOSQL_MODEL") == "" && os.Getenv("EMBER_MODEL") == "" && s.Model != "" {
			m.ag.Config.Model = s.Model
		}
		if apiKey != "" {
			m.ag.Config.APIKey = apiKey
		} else if secrets.NormalizeBaseURLHost(m.ag.Config.BaseURL) != m.settingsState.prevHost {
			m.ag.Config.APIKey = ""
		}
		m.ag.Config.MaxToolSteps = s.MaxToolSteps
		if m.ag.Runner != nil {
			m.ag.Runner.NoSamples = !(s.IncludeSamples || m.flagIncludeSamples)
		}
	}

	m.showSettings = false
	m.statusMsg = fmt.Sprintf("Settings saved (theme: %s)", s.Theme)
	return m, nil
}

func (m Model) renderSettingsModal() string {
	innerW := maxInt(m.width-6, 30)
	innerH := maxInt(m.height-5, 8)

	baseSrc, modelSrc, keySrc, roSrc, sampSrc := m.settingSources()

	connInfo := m.sourceName
	if m.schema != nil {
		connInfo += " (" + m.schema.Engine + ")"
	}
	if m.readOnly {
		connInfo += " [RO]"
	}

	apiDisplay := "(not set)"
	if m.settingsState.editing && m.settingsState.cursor == settingsRowAPIKey {
		apiDisplay = m.settingsState.apiKeyInput.View()
	} else if v := m.settingsState.apiKeyInput.Value(); v != "" {
		apiDisplay = secrets.MaskAPIKey(v)
	} else if keySrc == "env" {
		apiDisplay = "•••• (from env)"
	}

	baseDisplay := m.settingsState.baseURLInput.Value()
	if m.settingsState.editing && m.settingsState.cursor == settingsRowBaseURL {
		baseDisplay = m.settingsState.baseURLInput.View()
	} else if baseDisplay == "" {
		baseDisplay = "(default)"
	}

	modelDisplay := m.settingsState.modelInput.Value()
	if m.settingsState.editing && m.settingsState.cursor == settingsRowModel {
		modelDisplay = m.settingsState.modelInput.View()
	} else if modelDisplay == "" {
		modelDisplay = "(default)"
	}

	stepsDisplay := fmt.Sprintf("%d (1-%d)", m.settingsState.draft.MaxToolSteps, agent.MaxAllowedToolSteps)
	if m.settingsState.editing && m.settingsState.cursor == settingsRowMaxSteps {
		stepsDisplay = m.settingsState.maxStepsInput.View()
	}

	sampVal := "OFF"
	if m.settingsState.draft.IncludeSamples || m.flagIncludeSamples {
		sampVal = "ON"
	}
	roVal := "OFF"
	if m.settingsState.draft.ReadOnly || m.flagReadOnly {
		roVal = "ON"
	}
	if m.flagReadOnly {
		roVal += " (locked by --read-only)"
	}

	rows := []struct {
		idx   int
		label string
	}{
		{settingsRowTheme, fmt.Sprintf("Theme:       < %s >", m.settingsState.draft.Theme)},
		{settingsRowBaseURL, fmt.Sprintf("Base URL:    %s  [%s]", baseDisplay, baseSrc)},
		{settingsRowModel, fmt.Sprintf("Model:       %s  [%s]", modelDisplay, modelSrc)},
		{settingsRowAPIKey, fmt.Sprintf("API Key:     %s  [%s]", apiDisplay, keySrc)},
		{settingsRowMaxSteps, fmt.Sprintf("Max Steps:   %s", stepsDisplay)},
		{settingsRowSamples, fmt.Sprintf("Sample Rows: %s  [%s]", sampVal, sampSrc)},
		{settingsRowReadOnly, fmt.Sprintf("Read-Only:   %s  [%s]", roVal, roSrc)},
		{settingsRowTestConn, "[ Test Connection ]"},
		{settingsRowSave, "[ Save & Apply ]"},
		{settingsRowReset, "[ Reset to Default ]"},
		{settingsRowClose, "[ Close ]"},
	}

	var lines []string
	lines = append(lines, styleAccent.Render("Settings  (↑/↓ Move  Enter Edit/Toggle  ←/→ Cycle  Esc Close)"))
	lines = append(lines, styleMuted.Render(truncate("Connection: "+connInfo, innerW)))
	lines = append(lines, styleMuted.Render(strings.Repeat("─", innerW)))

	availRows := maxInt(innerH-5, 3)
	start := 0
	if m.settingsState.cursor >= availRows {
		start = m.settingsState.cursor - availRows + 1
	}
	for i := start; i < len(rows) && i < start+availRows; i++ {
		r := rows[i]
		prefix := "  "
		st := styleText
		if r.idx == m.settingsState.cursor {
			prefix = "▶ "
			st = styleAccent
		}
		lines = append(lines, st.Render(truncate(prefix+r.label, innerW)))
	}

	if m.settingsState.testErr != "" {
		lines = append(lines, styleErr.Render(truncate("! "+m.settingsState.testErr, innerW)))
	} else if m.settingsState.testStatus != "" {
		lines = append(lines, styleOk.Render(truncate("✓ "+m.settingsState.testStatus, innerW)))
	} else {
		lines = append(lines, styleMuted.Render(truncate("Precedence: [flag] > [env] > [saved] > [default]", innerW)))
	}

	return withBg(lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(accentColor).
		Foreground(textColor).
		Padding(0, 1).
		Width(maxInt(m.width-2, 20)).
		Height(maxInt(m.height-2, 8))).
		Render(strings.Join(lines, "\n"))
}
