package agent

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Nirikshak01/neosql-ui/internal/connectors"
	"github.com/Nirikshak01/neosql-ui/internal/secrets"
)

const MaxToolSteps = 8

type LLMConfig struct {
	BaseURL   string
	Model     string
	APIKeyEnv string
	APIKey    string // optional direct override (e.g. from settings drawer)
	Offline   bool   // only true when `neosql demo --offline` is explicitly passed
}

func (c LLMConfig) ResolveKey() string {
	if c.APIKey != "" {
		return c.APIKey
	}
	keys := []string{"NEOSQL_API_KEY", "EMBER_API_KEY"}
	if c.APIKeyEnv != "" {
		keys = append(keys, c.APIKeyEnv)
	}
	keys = append(keys, "OPENAI_API_KEY", "THESYS_API_KEY")

	for _, env := range keys {
		if v := os.Getenv(env); v != "" {
			return v
		}
	}
	for _, env := range keys {
		if v := readDotEnv(env); v != "" {
			return v
		}
	}
	return ""
}

func readDotEnv(key string) string {
	paths := []string{".env"}
	if home, err := os.UserHomeDir(); err == nil {
		paths = append(paths, filepath.Join(home, ".env"))
	}
	for _, p := range paths {
		b, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		for _, line := range strings.Split(string(b), "\n") {
			line = strings.TrimSpace(line)
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			line = strings.TrimPrefix(line, "export ")
			eq := strings.IndexByte(line, '=')
			if eq <= 0 {
				continue
			}
			if strings.TrimSpace(line[:eq]) == key {
				val := strings.TrimSpace(line[eq+1:])
				val = strings.Trim(val, `"'`)
				if val != "" {
					return val
				}
			}
		}
	}
	return ""
}

func (c LLMConfig) IsConfigured() bool {
	if c.ResolveKey() != "" {
		return true
	}
	if c.BaseURL != "" && (strings.Contains(c.BaseURL, "localhost") || strings.Contains(c.BaseURL, "127.0.0.1")) {
		return true
	}
	return false
}

type Message struct {
	Role       string     `json:"role"`
	Content    string     `json:"content,omitempty"`
	ToolCalls  []ToolCall `json:"tool_calls,omitempty"`
	ToolCallID string     `json:"tool_call_id,omitempty"`
}

type ToolCall struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

type StreamEvent struct {
	Type    string `json:"type"` // "token", "tool_start", "tool_done", "done", "error"
	Content string `json:"content,omitempty"`
	Tool    string `json:"tool,omitempty"`
	Detail  string `json:"detail,omitempty"`
}

type Agent struct {
	Runner *ToolRunner
	Config LLMConfig
	Client *http.Client
}

func NewAgent(runner *ToolRunner, cfg LLMConfig) *Agent {
	isThesys := strings.HasPrefix(cfg.ResolveKey(), "sk-th-")
	if cfg.BaseURL == "" {
		if v := os.Getenv("NEOSQL_BASE_URL"); v != "" {
			cfg.BaseURL = v
		} else if v := os.Getenv("EMBER_BASE_URL"); v != "" {
			cfg.BaseURL = v
		} else if isThesys {
			cfg.BaseURL = "https://api.thesys.dev/v1"
		} else {
			cfg.BaseURL = "https://api.openai.com/v1"
		}
	}
	if cfg.Model == "" {
		if v := os.Getenv("NEOSQL_MODEL"); v != "" {
			cfg.Model = v
		} else if v := os.Getenv("EMBER_MODEL"); v != "" {
			cfg.Model = v
		} else if isThesys {
			cfg.Model = "google/gemini-3.6-flash-free"
		} else {
			cfg.Model = "gpt-4o-mini"
		}
	}
	return &Agent{
		Runner: runner,
		Config: cfg,
		Client: &http.Client{Timeout: 120 * time.Second},
	}
}

// Run executes the agent loop (max 8 tool steps) and streams OpenUI Lang tokens via emit.
func (a *Agent) Run(ctx context.Context, source string, prompt string, history []Message, pageContext map[string]any, emit func(StreamEvent)) (string, error) {
	apiKey := a.Config.ResolveKey()
	isLocal := strings.Contains(a.Config.BaseURL, "localhost") || strings.Contains(a.Config.BaseURL, "127.0.0.1")

	if a.Config.Offline {
		return a.runOfflineFallback(ctx, source, prompt, emit)
	}
	if apiKey == "" && !isLocal {
		err := fmt.Errorf("no LLM model configured: set NEOSQL_BASE_URL, NEOSQL_MODEL, NEOSQL_API_KEY (or use flags)")
		emit(StreamEvent{Type: "error", Content: err.Error()})
		return "", err
	}

	sysPrompt := SystemPrompt + fmt.Sprintf("\n\nActive default data source: %q.", source)
	if len(pageContext) > 0 {
		b, _ := json.Marshal(pageContext)
		sysPrompt += "\nHost page context: " + string(b)
	}

	messages := make([]Message, 0, len(history)+2)
	messages = append(messages, Message{Role: "system", Content: sysPrompt})
	messages = append(messages, history...)
	messages = append(messages, Message{Role: "user", Content: prompt})

	tools := ToolDefinitions()

	for step := 0; step < MaxToolSteps; step++ {
		content, toolCalls, err := a.streamCompletion(ctx, apiKey, messages, tools, emit)
		if err != nil {
			safeErr := fmt.Errorf("%s", secrets.RedactSecrets(err.Error()))
			emit(StreamEvent{Type: "error", Content: safeErr.Error()})
			return "", safeErr
		}

		if len(toolCalls) == 0 {
			emit(StreamEvent{Type: "done", Content: content})
			return content, nil
		}

		messages = append(messages, Message{
			Role:      "assistant",
			Content:   content,
			ToolCalls: toolCalls,
		})

		for _, tc := range toolCalls {
			emit(StreamEvent{Type: "tool_start", Tool: tc.Function.Name, Detail: tc.Function.Arguments})
			res, err := a.Runner.Execute(ctx, tc.Function.Name, tc.Function.Arguments)
			if err != nil {
				res = fmt.Sprintf(`{"error": %q}`, secrets.RedactSecrets(err.Error()))
			}
			emit(StreamEvent{Type: "tool_done", Tool: tc.Function.Name})
			messages = append(messages, Message{
				Role:       "tool",
				ToolCallID: tc.ID,
				Content:    res,
			})
		}
	}

	err := fmt.Errorf("agent exceeded max %d tool steps", MaxToolSteps)
	emit(StreamEvent{Type: "error", Content: err.Error()})
	return "", err
}

func (a *Agent) streamCompletion(ctx context.Context, apiKey string, messages []Message, tools []ToolDef, emit func(StreamEvent)) (string, []ToolCall, error) {
	endpoint := strings.TrimRight(a.Config.BaseURL, "/") + "/chat/completions"
	body := map[string]any{
		"model":    a.Config.Model,
		"messages": messages,
		"tools":    tools,
		"stream":   true,
	}
	rawBody, err := json.Marshal(body)
	if err != nil {
		return "", nil, err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(rawBody))
	if err != nil {
		return "", nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+apiKey)
	}

	resp, err := a.Client.Do(req)
	if err != nil {
		return "", nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 400 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return "", nil, fmt.Errorf("LLM API %d: %s", resp.StatusCode, strings.TrimSpace(string(b)))
	}

	var contentBuf strings.Builder
	tcMap := make(map[int]*ToolCall)
	var tcOrder []int

	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 0, 64*1024), 2*1024*1024)

	for scanner.Scan() {
		line := scanner.Text()
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if data == "[DONE]" {
			break
		}
		var chunk struct {
			Choices []struct {
				Delta struct {
					Content   string `json:"content"`
					ToolCalls []struct {
						Index    int    `json:"index"`
						ID       string `json:"id"`
						Type     string `json:"type"`
						Function struct {
							Name      string `json:"name"`
							Arguments string `json:"arguments"`
						} `json:"function"`
					} `json:"tool_calls"`
				} `json:"delta"`
			} `json:"choices"`
		}
		if err := json.Unmarshal([]byte(data), &chunk); err != nil {
			continue
		}
		if len(chunk.Choices) == 0 {
			continue
		}
		delta := chunk.Choices[0].Delta
		if delta.Content != "" {
			contentBuf.WriteString(delta.Content)
			emit(StreamEvent{Type: "token", Content: delta.Content})
		}
		for _, tcDelta := range delta.ToolCalls {
			tc, ok := tcMap[tcDelta.Index]
			if !ok {
				tc = &ToolCall{ID: tcDelta.ID, Type: "function"}
				tcMap[tcDelta.Index] = tc
				tcOrder = append(tcOrder, tcDelta.Index)
			}
			if tcDelta.ID != "" {
				tc.ID = tcDelta.ID
			}
			if tcDelta.Function.Name != "" {
				tc.Function.Name += tcDelta.Function.Name
			}
			if tcDelta.Function.Arguments != "" {
				tc.Function.Arguments += tcDelta.Function.Arguments
			}
		}
	}
	if err := scanner.Err(); err != nil {
		return "", nil, err
	}

	var toolCalls []ToolCall
	for _, idx := range tcOrder {
		toolCalls = append(toolCalls, *tcMap[idx])
	}
	return contentBuf.String(), toolCalls, nil
}

// runOfflineFallback provides instant, real-DB-backed OpenUI Lang screens when no LLM key is configured.
func (a *Agent) runOfflineFallback(ctx context.Context, source string, prompt string, emit func(StreamEvent)) (string, error) {
	conn, err := a.Runner.Registry.Get(source)
	if err != nil {
		return "", err
	}
	schema, err := conn.Schema(ctx, false)
	if err != nil {
		return "", err
	}
	if len(schema.Tables) == 0 {
		out := fmt.Sprintf("root = Stack([badge, msg])\nbadge = SourceBadge(%q, %q, %v)\nmsg = TextContent(\"No tables found in this source.\")", source, conn.Engine(), conn.ReadOnly())
		emit(StreamEvent{Type: "token", Content: out})
		emit(StreamEvent{Type: "done", Content: out})
		return out, nil
	}

	lower := strings.ToLower(prompt)
	var out string

	// Route based on prompt intent against real queries
	switch {
	case strings.Contains(lower, "revenue") || strings.Contains(lower, "category") || strings.Contains(lower, "chart"):
		sql := fmt.Sprintf("SELECT * FROM %s LIMIT 12", schema.Tables[0].Name)
		labelCol := schema.Tables[0].Columns[0].Name
		// Use demo-aware aggregation if orders & products exist
		if hasTable(schema, "orders") && hasTable(schema, "order_items") && hasTable(schema, "products") {
			sql = "SELECT p.category AS category, ROUND(SUM(oi.quantity * oi.unit_price_cents) / 100.0, 2) AS revenue FROM order_items oi JOIN products p ON p.id = oi.product_id GROUP BY p.category ORDER BY revenue DESC"
			labelCol = "category"
		}
		res, qErr := conn.Query(ctx, sql)
		if qErr != nil {
			return "", qErr
		}
		var labels []string
		var values []any
		for _, r := range res.Rows {
			labels = append(labels, fmt.Sprintf("%v", r[0]))
			if len(r) > 1 {
				values = append(values, r[1])
			} else {
				values = append(values, 1)
			}
		}
		lb, _ := json.Marshal(labels)
		vb, _ := json.Marshal(values)
		out = fmt.Sprintf(
			"root = Stack([badge, hdr, chart, details])\nbadge = SourceBadge(%q, %q, %v)\nhdr = CardHeader(\"%s breakdown\", \"Live query from %s\")\nchart = BarChart(%s, [Series(%q, %s)])\ndetails = QueryDetails(%q, %q, %d, %d, %v)",
			source, conn.Engine(), conn.ReadOnly(),
			strings.Title(labelCol), source,
			string(lb), "Value", string(vb),
			source, sql, res.ElapsedMs, len(res.Rows), res.Truncated,
		)

	case strings.Contains(lower, "trend") || strings.Contains(lower, "month") || strings.Contains(lower, "over time"):
		sql := "SELECT substr(created_at, 1, 7) AS month, ROUND(SUM(total_cents)/100.0, 2) AS revenue FROM orders GROUP BY month ORDER BY month"
		if !hasTable(schema, "orders") {
			sql = fmt.Sprintf("SELECT * FROM %s LIMIT 20", schema.Tables[0].Name)
		}
		res, qErr := conn.Query(ctx, sql)
		if qErr != nil {
			return "", qErr
		}
		var labels []string
		var values []any
		for _, r := range res.Rows {
			labels = append(labels, fmt.Sprintf("%v", r[0]))
			if len(r) > 1 {
				values = append(values, r[1])
			}
		}
		lb, _ := json.Marshal(labels)
		vb, _ := json.Marshal(values)
		out = fmt.Sprintf(
			"root = Stack([badge, hdr, chart, details])\nbadge = SourceBadge(%q, %q, %v)\nhdr = CardHeader(\"Revenue trend\", \"Monthly totals\")\nchart = LineChart(%s, [Series(\"Revenue ($)\", %s)])\ndetails = QueryDetails(%q, %q, %d, %d, %v)",
			source, conn.Engine(), conn.ReadOnly(),
			string(lb), string(vb),
			source, sql, res.ElapsedMs, len(res.Rows), res.Truncated,
		)

	case strings.Contains(lower, "edit") || strings.Contains(lower, "update") || strings.Contains(lower, "manage"):
		tbl := schema.Tables[0]
		for _, t := range schema.Tables {
			if strings.Contains(lower, strings.ToLower(t.Name)) {
				tbl = t
				break
			}
		}
		pk := "id"
		if len(tbl.PrimaryKey) > 0 {
			pk = tbl.PrimaryKey[0]
		}
		sql := fmt.Sprintf("SELECT * FROM %s LIMIT 25", tbl.Name)
		res, qErr := conn.Query(ctx, sql)
		if qErr != nil {
			return "", qErr
		}
		cb, _ := json.Marshal(res.Columns)
		rb, _ := json.Marshal(res.Rows)
		out = fmt.Sprintf(
			"root = Stack([badge, grid, details])\nbadge = SourceBadge(%q, %q, %v)\ngrid = EditableTable(%q, %q, %q, %q, %s, %s)\ndetails = QueryDetails(%q, %q, %d, %d, %v)",
			source, conn.Engine(), conn.ReadOnly(),
			"Edit "+tbl.Name, source, tbl.Name, pk, string(cb), string(rb),
			source, sql, res.ElapsedMs, len(res.Rows), res.Truncated,
		)

	case strings.Contains(lower, "total") || strings.Contains(lower, "count") || strings.Contains(lower, "kpi") || strings.Contains(lower, "summary"):
		items := make([]map[string]any, 0, len(schema.Tables))
		for i, t := range schema.Tables {
			items = append(items, map[string]any{
				"label":     t.Name,
				"value":     fmt.Sprintf("%d rows", t.RowCount),
				"highlight": i == 0,
			})
		}
		ib, _ := json.Marshal(items)
		out = fmt.Sprintf(
			"root = Stack([badge, stats, details])\nbadge = SourceBadge(%q, %q, %v)\nstats = StatRow(%s)\ndetails = QueryDetails(%q, %q, 1, %d, false)",
			source, conn.Engine(), conn.ReadOnly(),
			string(ib),
			source, "Schema row counts", len(schema.Tables),
		)

	default:
		// Table view of the requested or first table
		tbl := schema.Tables[0]
		for _, t := range schema.Tables {
			if strings.Contains(lower, strings.ToLower(t.Name)) {
				tbl = t
				break
			}
		}
		sql := fmt.Sprintf("SELECT * FROM %s LIMIT 50", tbl.Name)
		res, qErr := conn.Query(ctx, sql)
		if qErr != nil {
			return "", qErr
		}
		cols := make([]string, 0, len(res.Columns))
		for i, c := range res.Columns {
			colVals := make([]any, 0, len(res.Rows))
			for _, r := range res.Rows {
				colVals = append(colVals, r[i])
			}
			vb, _ := json.Marshal(colVals)
			cols = append(cols, fmt.Sprintf("Col(%q, %s)", c, string(vb)))
		}
		out = fmt.Sprintf(
			"root = Stack([badge, hdr, tbl, details])\nbadge = SourceBadge(%q, %q, %v)\nhdr = CardHeader(%q, \"%d rows shown\")\ntbl = Table([%s])\ndetails = QueryDetails(%q, %q, %d, %d, %v)",
			source, conn.Engine(), conn.ReadOnly(),
			tbl.Name, len(res.Rows),
			strings.Join(cols, ", "),
			source, sql, res.ElapsedMs, len(res.Rows), res.Truncated,
		)
	}

	// Stream in small chunks so progressive rendering is exercised
	for i := 0; i < len(out); i += 48 {
		end := i + 48
		if end > len(out) {
			end = len(out)
		}
		emit(StreamEvent{Type: "token", Content: out[i:end]})
	}
	emit(StreamEvent{Type: "done", Content: out})
	return out, nil
}

func hasTable(s *connectors.SchemaInfo, name string) bool {
	for _, t := range s.Tables {
		if t.Name == name {
			return true
		}
	}
	return false
}
