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

const (
	MaxToolSteps        = 12
	DefaultMaxToolSteps = 12
	MaxAllowedToolSteps = 25
)

type LLMConfig struct {
	BaseURL      string
	Model        string
	APIKeyEnv    string
	APIKey       string // optional direct override (e.g. from settings drawer)
	Offline      bool   // only true when `neosql demo --offline` is explicitly passed
	MaxToolSteps int    // 0 -> DefaultMaxToolSteps (12), clamped to MaxAllowedToolSteps (25)
}

func (c LLMConfig) EffectiveMaxToolSteps() int {
	if c.MaxToolSteps <= 0 {
		return DefaultMaxToolSteps
	}
	if c.MaxToolSteps > MaxAllowedToolSteps {
		return MaxAllowedToolSteps
	}
	return c.MaxToolSteps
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
	Error   bool   `json:"error,omitempty"`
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

// Run executes the agent loop and streams OpenUI Lang tokens via emit.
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

	now := time.Now()
	tzName, offsetSec := now.Zone()
	sign := "+"
	if offsetSec < 0 {
		sign = "-"
		offsetSec = -offsetSec
	}
	tzStr := fmt.Sprintf("%s (UTC%s%02d:%02d)", tzName, sign, offsetSec/3600, (offsetSec%3600)/60)

	dialect := "unknown"
	readOnly := false
	isCSV := false
	schemaCache := make(map[string]string)
	var schemaSummary string
	if a.Runner != nil && a.Runner.Registry != nil {
		if conn, err := a.Runner.Registry.Get(source); err == nil {
			dialect = conn.Engine()
			readOnly = conn.ReadOnly()
			if s, sErr := conn.Schema(ctx, !a.Runner.NoSamples); sErr == nil && s != nil {
				if rawSchema, mErr := json.Marshal(s); mErr == nil {
					schemaCache[source+"\x00"] = string(rawSchema)
				}
				schemaSummary = formatCompactSchema(s)
				if dialect == "sqlite" && len(s.Tables) == 1 && len(s.Tables[0].Columns) > 0 && s.Tables[0].Columns[0].Name == "_row_id" {
					isCSV = true
				}
			}
		}
	}

	sysPrompt := SystemPrompt + "\n\n" + LoadDialectSkills(dialect, isCSV) + fmt.Sprintf(
		"\n\nCurrent date: %s (current month: %s), timezone: %s.\nActive default data source: %q (dialect: %s, read_only: %v).\n"+
			"Reuse the schema below without calling describe again for the same table. Never repeat the exact same query.\n"+
			"If a requested period (like \"this month\" or \"today\") returns 0 rows, do NOT retry the same query: clearly state there is no data for that period and query/display the latest available month instead.",
		now.Format("2006-01-02"), now.Format("2006-01"), tzStr, source, dialect, readOnly,
	)
	if schemaSummary != "" {
		sysPrompt += "\n\nConnected Schema:\n" + schemaSummary
	}
	if len(pageContext) > 0 {
		b, _ := json.Marshal(pageContext)
		sysPrompt += "\nHost page context: " + string(b)
	}

	messages := make([]Message, 0, len(history)+3)
	messages = append(messages, Message{Role: "system", Content: sysPrompt})
	messages = append(messages, history...)
	messages = append(messages, Message{Role: "user", Content: prompt})

	tools := ToolDefinitions()
	maxSteps := a.Config.EffectiveMaxToolSteps()
	queryCache := make(map[string]string)
	proposeCache := make(map[string]string)
	var lastQueryResult string
	var lastQuerySQL string
	var lastToolErr string

	for step := 0; step < maxSteps; step++ {
		stepTools := tools
		if step == maxSteps-1 {
			// Final step: disable tools so the model MUST render a screen with the data already gathered.
			stepTools = nil
			messages = append(messages, Message{
				Role:    "user",
				Content: "Tool step limit reached. Tools are now disabled. Render the best OpenUI Lang screen immediately using only the data already retrieved (never invent data).",
			})
		}

		content, toolCalls, err := a.streamCompletion(ctx, apiKey, messages, stepTools, emit)
		if err != nil {
			safeErr := fmt.Errorf("%s", secrets.RedactSecrets(err.Error()))
			emit(StreamEvent{Type: "error", Content: safeErr.Error()})
			return "", safeErr
		}

		if len(toolCalls) == 0 || stepTools == nil {
			if strings.TrimSpace(content) == "" {
				content = buildEmergencyFallbackUI(source, dialect, readOnly, lastQuerySQL, lastQueryResult, lastToolErr)
				emit(StreamEvent{Type: "token", Content: content})
			}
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
			res, execErr := a.executeWithDedup(ctx, tc, queryCache, schemaCache, proposeCache, &lastQuerySQL, &lastQueryResult)
			if execErr != nil {
				safeMsg := secrets.RedactSecrets(execErr.Error())
				lastToolErr = safeMsg
				res = fmt.Sprintf(`{"error": %q}`, safeMsg)
				emit(StreamEvent{Type: "tool_done", Tool: tc.Function.Name, Detail: safeMsg, Error: true})
			} else {
				emit(StreamEvent{Type: "tool_done", Tool: tc.Function.Name})
			}
			messages = append(messages, Message{
				Role:       "tool",
				ToolCallID: tc.ID,
				Content:    res,
			})
		}
	}

	fallback := buildEmergencyFallbackUI(source, dialect, readOnly, lastQuerySQL, lastQueryResult, lastToolErr)
	emit(StreamEvent{Type: "token", Content: fallback})
	emit(StreamEvent{Type: "done", Content: fallback})
	return fallback, nil
}

func (a *Agent) executeWithDedup(ctx context.Context, tc ToolCall, queryCache, schemaCache, proposeCache map[string]string, lastSQL, lastRes *string) (string, error) {
	switch tc.Function.Name {
	case "query":
		var args struct {
			Source    string `json:"source"`
			Statement string `json:"statement"`
		}
		if err := json.Unmarshal([]byte(tc.Function.Arguments), &args); err == nil {
			key := args.Source + "\x00" + normalizeSQLKey(args.Statement)
			if prev, ok := queryCache[key]; ok {
				return fmt.Sprintf(`{"cached_duplicate":true,"note":"This exact query was already executed; do not repeat it. Use this result or render the screen now.","result":%s}`, prev), nil
			}
			res, err := a.Runner.Execute(ctx, tc.Function.Name, tc.Function.Arguments)
			if err != nil {
				return "", err
			}
			queryCache[key] = res
			*lastSQL = args.Statement
			*lastRes = res
			return res, nil
		}
	case "describe":
		var args struct {
			Source string `json:"source"`
			Table  string `json:"table"`
		}
		if err := json.Unmarshal([]byte(tc.Function.Arguments), &args); err == nil {
			key := args.Source + "\x00" + args.Table
			if prev, ok := schemaCache[key]; ok {
				return fmt.Sprintf(`{"cached_schema":true,"note":"Schema already retrieved; reuse it.","schema":%s}`, prev), nil
			}
			res, err := a.Runner.Execute(ctx, tc.Function.Name, tc.Function.Arguments)
			if err != nil {
				return "", err
			}
			schemaCache[key] = res
			return res, nil
		}
	case "propose_change":
		key := normalizeSQLKey(tc.Function.Arguments)
		if prev, ok := proposeCache[key]; ok {
			return fmt.Sprintf(`{"cached_duplicate":true,"note":"This exact propose_change was already run; do not repeat it. Render ConfirmChange or explain the error to the user now.","previous":%s}`, prev), nil
		}
		res, err := a.Runner.Execute(ctx, tc.Function.Name, tc.Function.Arguments)
		if err != nil {
			errJSON, _ := json.Marshal(map[string]string{"error": secrets.RedactSecrets(err.Error())})
			proposeCache[key] = string(errJSON)
			return "", err
		}
		proposeCache[key] = res
		return res, nil
	}
	return a.Runner.Execute(ctx, tc.Function.Name, tc.Function.Arguments)
}

func normalizeSQLKey(s string) string {
	return strings.Join(strings.Fields(strings.TrimSpace(s)), " ")
}

func formatCompactSchema(s *connectors.SchemaInfo) string {
	if s == nil || len(s.Tables) == 0 {
		return ""
	}
	var b strings.Builder
	for _, t := range s.Tables {
		b.WriteString(fmt.Sprintf("- %s (%d rows): ", t.Name, t.RowCount))
		cols := make([]string, 0, len(t.Columns))
		for _, c := range t.Columns {
			tag := c.Name + " " + c.Type
			if c.PrimaryKey {
				tag += " PK"
			}
			if c.ForeignKey != "" {
				tag += " FK->" + c.ForeignKey
			}
			cols = append(cols, tag)
		}
		b.WriteString(strings.Join(cols, ", "))
		b.WriteByte('\n')
	}
	return b.String()
}

func buildEmergencyFallbackUI(source, dialect string, readOnly bool, lastSQL, lastResult, lastToolErr string) string {
	msg := "Reached tool step limit. Showing available summary."
	if lastToolErr != "" {
		return fmt.Sprintf(
			"root = Stack([badge, note])\nbadge = SourceBadge(%q, %q, %v)\nnote = Callout(\"error\", \"Operation Stopped\", %q)",
			source, dialect, readOnly, lastToolErr,
		)
	}
	if lastResult != "" {
		return fmt.Sprintf(
			"root = Stack([badge, note, details])\nbadge = SourceBadge(%q, %q, %v)\nnote = Callout(\"warning\", \"Partial Result\", %q)\ndetails = QueryDetails(%q, %q, 0, 0, false)",
			source, dialect, readOnly, msg, source, lastSQL,
		)
	}
	return fmt.Sprintf(
		"root = Stack([badge, note])\nbadge = SourceBadge(%q, %q, %v)\nnote = Callout(\"warning\", \"Incomplete Response\", %q)",
		source, dialect, readOnly, msg,
	)
}

func (a *Agent) streamCompletion(ctx context.Context, apiKey string, messages []Message, tools []ToolDef, emit func(StreamEvent)) (string, []ToolCall, error) {
	endpoint := strings.TrimRight(a.Config.BaseURL, "/") + "/chat/completions"
	body := map[string]any{
		"model":    a.Config.Model,
		"messages": messages,
		"stream":   true,
	}
	if len(tools) > 0 {
		body["tools"] = tools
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

	case strings.Contains(lower, "this month") || strings.Contains(lower, "current month"):
		thisMonth := time.Now().Format("2006-01")
		if hasTable(schema, "orders") {
			sql := fmt.Sprintf("SELECT id, customer_id, status, total_cents, created_at FROM orders WHERE substr(created_at, 1, 7) = '%s' ORDER BY created_at DESC LIMIT 50", thisMonth)
			res, qErr := conn.Query(ctx, sql)
			if qErr != nil {
				return "", qErr
			}
			if len(res.Rows) == 0 {
				latestRes, lErr := conn.Query(ctx, "SELECT MAX(substr(created_at, 1, 7)) AS latest_month FROM orders")
				latestMonth := ""
				if lErr == nil && len(latestRes.Rows) > 0 && latestRes.Rows[0][0] != nil {
					latestMonth = fmt.Sprintf("%v", latestRes.Rows[0][0])
				}
				if latestMonth != "" {
					sql = fmt.Sprintf("SELECT id, customer_id, status, total_cents, created_at FROM orders WHERE substr(created_at, 1, 7) = '%s' ORDER BY created_at DESC LIMIT 50", latestMonth)
					res, qErr = conn.Query(ctx, sql)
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
					msg := fmt.Sprintf("No orders found for current month (%s). Showing latest available month: %s (%d rows).", thisMonth, latestMonth, len(res.Rows))
					out = fmt.Sprintf(
						"root = Stack([badge, notice, tbl, details])\nbadge = SourceBadge(%q, %q, %v)\nnotice = Callout(\"info\", %q, %q)\ntbl = Table([%s])\ndetails = QueryDetails(%q, %q, %d, %d, %v)",
						source, conn.Engine(), conn.ReadOnly(),
						"No data for "+thisMonth, msg,
						strings.Join(cols, ", "),
						source, sql, res.ElapsedMs, len(res.Rows), res.Truncated,
					)
					break
				}
			}
		}
		sql := fmt.Sprintf("SELECT * FROM %s LIMIT 25", schema.Tables[0].Name)
		res, qErr := conn.Query(ctx, sql)
		if qErr != nil {
			return "", qErr
		}
		out = fmt.Sprintf(
			"root = Stack([badge, notice, details])\nbadge = SourceBadge(%q, %q, %v)\nnotice = Callout(\"info\", %q, \"Showing available records.\")\ndetails = QueryDetails(%q, %q, %d, %d, %v)",
			source, conn.Engine(), conn.ReadOnly(),
			"Period: "+thisMonth,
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
			"root = Stack([badge, hdr, chart, details])\nbadge = SourceBadge(%q, %q, %v)\nhdr = CardHeader(\"Revenue trend\", \"Monthly totals\")\nchart = LineChart(%s, [Series(\"Revenue (₹)\", %s)])\ndetails = QueryDetails(%q, %q, %d, %d, %v)",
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
