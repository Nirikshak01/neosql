package tui

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Nirikshak01/neosql-ui/internal/connectors"
)

const pageSize = 50

func quoteIdent(engine, name string) string {
	switch engine {
	case "mysql":
		return "`" + strings.ReplaceAll(name, "`", "``") + "`"
	default:
		return `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
	}
}

func quoteLit(v string) string {
	return "'" + strings.ReplaceAll(v, "'", "''") + "'"
}

// fetchTablePage loads up to 50 rows with optional sort and text filter.
func fetchTablePage(ctx context.Context, conn connectors.Connector, tm connectors.TableMeta, page int, sortCol, sortDir, filter string) (*connectors.QueryResult, error) {
	if page < 0 {
		page = 0
	}
	if conn.Engine() == "mongo" {
		spec := map[string]any{
			"collection": tm.Name,
			"op":         "find",
			"limit":      pageSize,
		}
		if filter != "" && len(tm.Columns) > 0 {
			spec["filter"] = map[string]any{
				tm.Columns[0].Name: filter,
			}
		}
		b, _ := json.Marshal(spec)
		return conn.Query(ctx, string(b))
	}

	tbl := quoteIdent(conn.Engine(), tm.Name)
	var whereClause string
	if filter != "" {
		// Support either "col=val" or substring search across columns
		if eqIdx := strings.IndexByte(filter, '='); eqIdx > 0 {
			col := strings.TrimSpace(filter[:eqIdx])
			val := strings.TrimSpace(filter[eqIdx+1:])
			for _, c := range tm.Columns {
				if strings.EqualFold(c.Name, col) {
					if conn.Engine() == "postgres" {
						whereClause = fmt.Sprintf(" WHERE CAST(%s AS TEXT) = %s", quoteIdent(conn.Engine(), c.Name), quoteLit(val))
					} else {
						whereClause = fmt.Sprintf(" WHERE CAST(%s AS CHAR) = %s", quoteIdent(conn.Engine(), c.Name), quoteLit(val))
					}
					break
				}
			}
		}
		if whereClause == "" && len(tm.Columns) > 0 {
			var parts []string
			like := quoteLit("%" + filter + "%")
			for _, c := range tm.Columns {
				colQ := quoteIdent(conn.Engine(), c.Name)
				if conn.Engine() == "postgres" {
					parts = append(parts, fmt.Sprintf("CAST(%s AS TEXT) ILIKE %s", colQ, like))
				} else if conn.Engine() == "mysql" {
					parts = append(parts, fmt.Sprintf("CAST(%s AS CHAR) LIKE %s", colQ, like))
				} else {
					parts = append(parts, fmt.Sprintf("CAST(%s AS TEXT) LIKE %s", colQ, like))
				}
			}
			whereClause = " WHERE (" + strings.Join(parts, " OR ") + ")"
		}
	}

	var orderClause string
	if sortCol != "" && (sortDir == "ASC" || sortDir == "DESC") {
		orderClause = fmt.Sprintf(" ORDER BY %s %s", quoteIdent(conn.Engine(), sortCol), sortDir)
	}

	offset := page * pageSize
	stmt := fmt.Sprintf("SELECT * FROM %s%s%s LIMIT %d OFFSET %d", tbl, whereClause, orderClause, pageSize, offset)
	return conn.Query(ctx, stmt)
}

type erEdge struct {
	FromTable string
	FromCol   string
	ToTable   string
	ToCol     string
}

type erNode struct {
	Table string
	Rows  int64
}

type childRef struct {
	Table string
	Col   string
	Rows  int64
}

func referencedBy(schema *connectors.SchemaInfo, targetTable string) []childRef {
	if schema == nil {
		return nil
	}
	var out []childRef
	for _, t := range schema.Tables {
		for _, c := range t.Columns {
			if c.ForeignKey == "" {
				continue
			}
			parts := strings.SplitN(c.ForeignKey, ".", 2)
			if len(parts) == 2 && parts[0] == targetTable {
				out = append(out, childRef{
					Table: t.Name,
					Col:   c.Name,
					Rows:  t.RowCount,
				})
			}
		}
	}
	return out
}

func extractEREdges(schema *connectors.SchemaInfo) []erEdge {
	if schema == nil || schema.Engine == "mongo" {
		return nil
	}
	var edges []erEdge
	for _, t := range schema.Tables {
		for _, c := range t.Columns {
			if c.ForeignKey == "" {
				continue
			}
			parts := strings.SplitN(c.ForeignKey, ".", 2)
			if len(parts) == 2 {
				edges = append(edges, erEdge{
					FromTable: t.Name,
					FromCol:   c.Name,
					ToTable:   parts[0],
					ToCol:     parts[1],
				})
			}
		}
	}
	return edges
}

func exportQueryResult(res *connectors.QueryResult, format string) (string, error) {
	if res == nil {
		return "", fmt.Errorf("no query result to export")
	}
	ts := time.Now().Format("20060102-150405")
	name := fmt.Sprintf("neosql-export-%s.%s", ts, format)
	path := filepath.Join(".", name)

	if format == "json" {
		records := make([]map[string]any, 0, len(res.Rows))
		for _, r := range res.Rows {
			rec := make(map[string]any, len(res.Columns))
			for i, col := range res.Columns {
				if i < len(r) {
					rec[col] = r[i]
				}
			}
			records = append(records, rec)
		}
		b, err := json.MarshalIndent(records, "", "  ")
		if err != nil {
			return "", err
		}
		if err := os.WriteFile(path, b, 0o644); err != nil {
			return "", err
		}
		return path, nil
	}

	f, err := os.Create(path)
	if err != nil {
		return "", err
	}
	defer f.Close()

	w := csv.NewWriter(f)
	if err := w.Write(res.Columns); err != nil {
		return "", err
	}
	for _, r := range res.Rows {
		row := make([]string, len(res.Columns))
		for i := range res.Columns {
			if i < len(r) && r[i] != nil {
				row[i] = fmt.Sprintf("%v", r[i])
			}
		}
		if err := w.Write(row); err != nil {
			return "", err
		}
	}
	w.Flush()
	if err := w.Error(); err != nil {
		return "", err
	}
	return path, nil
}
