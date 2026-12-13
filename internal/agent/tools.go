package agent

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/Nirikshak01/neosql-ui/internal/connectors"
	"github.com/Nirikshak01/neosql-ui/internal/secrets"
)

// ToolDef matches the OpenAI Chat Completions function tool schema.
type ToolDef struct {
	Type     string       `json:"type"`
	Function ToolFunction `json:"function"`
}

type ToolFunction struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Parameters  map[string]any `json:"parameters"`
}

// ToolDefinitions returns the exact set of tools exposed to the LLM.
// NOTE: There is intentionally NO apply tool. Writes require human confirmation via HTTP.
func ToolDefinitions() []ToolDef {
	return []ToolDef{
		{
			Type: "function",
			Function: ToolFunction{
				Name:        "list_sources",
				Description: "List all connected data sources with their engine type and read-only status.",
				Parameters: map[string]any{
					"type":       "object",
					"properties": map[string]any{},
				},
			},
		},
		{
			Type: "function",
			Function: ToolFunction{
				Name:        "describe",
				Description: "Describe tables/collections, columns, types, primary/foreign keys, row counts, and sample rows for a source.",
				Parameters: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"source": map[string]any{"type": "string", "description": "Source name"},
						"table":  map[string]any{"type": "string", "description": "Optional table/collection name to filter"},
					},
					"required": []string{"source"},
				},
			},
		},
		{
			Type: "function",
			Function: ToolFunction{
				Name:        "query",
				Description: "Execute a read-only query (single SELECT for SQL, or find/aggregate for Mongo). Capped at 1000 rows and 10s.",
				Parameters: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"source":    map[string]any{"type": "string", "description": "Source name"},
						"statement": map[string]any{"type": "string", "description": "Read-only SELECT statement"},
					},
					"required": []string{"source", "statement"},
				},
			},
		},
		{
			Type: "function",
			Function: ToolFunction{
				Name:        "propose_change",
				Description: "Preview an insert, update, or delete (by primary key) without executing it. Returns change_id and before/after diff.",
				Parameters: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"source": map[string]any{"type": "string"},
						"change": map[string]any{
							"type": "object",
							"properties": map[string]any{
								"op":     map[string]any{"type": "string", "enum": []string{"insert", "update", "delete"}},
								"target": map[string]any{"type": "string", "description": "Table or collection name"},
								"keys":   map[string]any{"type": "object", "description": "Primary key(s) for update/delete"},
								"values": map[string]any{"type": "object", "description": "Column values for insert/update"},
							},
							"required": []string{"op", "target"},
						},
					},
					"required": []string{"source", "change"},
				},
			},
		},
	}
}

// ToolRunner executes the 4 allowed tools against the connector registry.
type ToolRunner struct {
	Registry  *connectors.Registry
	Proposals *connectors.ProposalStore
	NoSamples bool
}

func (tr *ToolRunner) Execute(ctx context.Context, name string, argsJSON string) (string, error) {
	switch name {
	case "list_sources":
		b, _ := json.Marshal(tr.Registry.List())
		return string(b), nil

	case "describe":
		var args struct {
			Source string `json:"source"`
			Table  string `json:"table"`
		}
		if err := json.Unmarshal([]byte(argsJSON), &args); err != nil {
			return "", fmt.Errorf("invalid describe args: %w", err)
		}
		conn, err := tr.Registry.Get(args.Source)
		if err != nil {
			return "", err
		}
		schema, err := conn.Schema(ctx, !tr.NoSamples)
		if err != nil {
			return "", err
		}
		if args.Table != "" {
			var filtered []connectors.TableMeta
			for _, t := range schema.Tables {
				if t.Name == args.Table {
					filtered = append(filtered, t)
				}
			}
			schema.Tables = filtered
		}
		b, _ := json.Marshal(schema)
		return string(b), nil

	case "query":
		var args struct {
			Source    string `json:"source"`
			Statement string `json:"statement"`
		}
		if err := json.Unmarshal([]byte(argsJSON), &args); err != nil {
			return "", fmt.Errorf("invalid query args: %w", err)
		}
		conn, err := tr.Registry.Get(args.Source)
		if err != nil {
			return "", err
		}
		res, err := conn.Query(ctx, args.Statement)
		if err != nil {
			return "", fmt.Errorf("%s", secrets.RedactSecrets(err.Error()))
		}
		b, _ := json.Marshal(res)
		return string(b), nil

	case "propose_change":
		var args struct {
			Source string            `json:"source"`
			Change connectors.Change `json:"change"`
		}
		if err := json.Unmarshal([]byte(argsJSON), &args); err != nil {
			return "", fmt.Errorf("invalid propose_change args: %w", err)
		}
		conn, err := tr.Registry.Get(args.Source)
		if err != nil {
			return "", err
		}
		if conn.ReadOnly() {
			return "", connectors.ErrReadOnly
		}
		prev, err := conn.Preview(ctx, args.Change)
		if err != nil {
			return "", fmt.Errorf("%s", secrets.RedactSecrets(err.Error()))
		}
		prop := tr.Proposals.Put(args.Source, prev)
		out := map[string]any{
			"change_id": prop.ChangeID,
			"preview":   prev,
		}
		b, _ := json.Marshal(out)
		return string(b), nil

	default:
		return "", fmt.Errorf("unknown or forbidden tool: %s", name)
	}
}
