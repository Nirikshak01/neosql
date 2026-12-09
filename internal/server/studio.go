package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/ember-db/ember/internal/connectors"
)

type tableRowsResponse struct {
	Source        string                  `json:"source"`
	Table         string                  `json:"table"`
	Engine        string                  `json:"engine"`
	ReadOnly      bool                    `json:"read_only"`
	HasPrimaryKey bool                    `json:"has_primary_key"`
	PrimaryKey    []string                `json:"primary_key"`
	Columns       []connectors.ColumnMeta `json:"columns"`
	Rows          [][]any                 `json:"rows"`
	Page          int                     `json:"page"`
	Limit         int                     `json:"limit"`
	TotalRows     int64                   `json:"total_rows"`
	TotalPages    int                     `json:"total_pages"`
}

func (s *Server) handleTableRows(w http.ResponseWriter, r *http.Request) {
	sourceName := r.PathValue("name")
	tableName := r.PathValue("table")

	if err := s.authorizeToken(r, sourceName, false); err != nil {
		writeErr(w, http.StatusForbidden, err)
		return
	}
	conn, err := s.Registry.Get(sourceName)
	if err != nil {
		writeErr(w, http.StatusNotFound, err)
		return
	}

	schema, err := conn.Schema(r.Context(), false)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}

	var tbl *connectors.TableMeta
	for i := range schema.Tables {
		if schema.Tables[i].Name == tableName {
			tbl = &schema.Tables[i]
			break
		}
	}
	if tbl == nil {
		writeErr(w, http.StatusNotFound, fmt.Errorf("table %q not found", tableName))
		return
	}

	page := parsePositiveInt(r.URL.Query().Get("page"), 1, 100000)
	limit := parsePositiveInt(r.URL.Query().Get("limit"), 50, 200)
	sortCol := r.URL.Query().Get("sort")
	sortDir := strings.ToUpper(r.URL.Query().Get("dir"))
	if sortDir != "DESC" {
		sortDir = "ASC"
	}
	search := strings.TrimSpace(r.URL.Query().Get("search"))
	filterCol := r.URL.Query().Get("filter_col")
	filterVal := strings.TrimSpace(r.URL.Query().Get("filter_val"))

	colSet := make(map[string]bool, len(tbl.Columns))
	for _, c := range tbl.Columns {
		colSet[c.Name] = true
	}

	hasPK := len(tbl.PrimaryKey) > 0
	s.mu.RLock()
	globalRO := s.GlobalReadOnly
	s.mu.RUnlock()
	effectiveRO := globalRO || conn.ReadOnly() || !hasPK

	if conn.Engine() == "mongo" {
		filter := map[string]any{}
		if filterCol != "" && colSet[filterCol] && filterVal != "" {
			filter[filterCol] = filterVal
		}
		spec, _ := json.Marshal(map[string]any{
			"collection": tableName,
			"op":         "find",
			"filter":     filter,
			"limit":      limit,
		})
		res, err := conn.Query(r.Context(), string(spec))
		if err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
		totalPages := int((tbl.RowCount + int64(limit) - 1) / int64(limit))
		if totalPages < 1 {
			totalPages = 1
		}
		writeJSON(w, http.StatusOK, tableRowsResponse{
			Source:        sourceName,
			Table:         tableName,
			Engine:        conn.Engine(),
			ReadOnly:      effectiveRO,
			HasPrimaryKey: hasPK,
			PrimaryKey:    tbl.PrimaryKey,
			Columns:       tbl.Columns,
			Rows:          res.Rows,
			Page:          page,
			Limit:         limit,
			TotalRows:     tbl.RowCount,
			TotalPages:    totalPages,
		})
		return
	}

	qIdent := quoteForEngine(conn.Engine())
	var whereParts []string

	if filterCol != "" && colSet[filterCol] && filterVal != "" {
		whereParts = append(whereParts, fmt.Sprintf("CAST(%s AS TEXT) LIKE %s", qIdent(filterCol), quoteSQLLike(filterVal)))
		if conn.Engine() == "mysql" {
			whereParts[len(whereParts)-1] = fmt.Sprintf("CAST(%s AS CHAR) LIKE %s", qIdent(filterCol), quoteSQLLike(filterVal))
		}
	}

	if search != "" {
		var orParts []string
		likeLit := quoteSQLLike(search)
		for _, c := range tbl.Columns {
			if conn.Engine() == "mysql" {
				orParts = append(orParts, fmt.Sprintf("CAST(%s AS CHAR) LIKE %s", qIdent(c.Name), likeLit))
			} else {
				orParts = append(orParts, fmt.Sprintf("CAST(%s AS TEXT) LIKE %s", qIdent(c.Name), likeLit))
			}
		}
		if len(orParts) > 0 {
			whereParts = append(whereParts, "("+strings.Join(orParts, " OR ")+")")
		}
	}

	whereSQL := ""
	if len(whereParts) > 0 {
		whereSQL = " WHERE " + strings.Join(whereParts, " AND ")
	}

	// Count total matching rows
	countSQL := fmt.Sprintf("SELECT COUNT(*) FROM %s%s", qIdent(tableName), whereSQL)
	countRes, err := conn.Query(r.Context(), countSQL)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	var totalRows int64
	if len(countRes.Rows) > 0 && len(countRes.Rows[0]) > 0 {
		totalRows = toInt64(countRes.Rows[0][0])
	}

	orderSQL := ""
	if sortCol != "" && colSet[sortCol] {
		orderSQL = fmt.Sprintf(" ORDER BY %s %s", qIdent(sortCol), sortDir)
	} else if len(tbl.PrimaryKey) > 0 {
		orderSQL = fmt.Sprintf(" ORDER BY %s ASC", qIdent(tbl.PrimaryKey[0]))
	}

	offset := (page - 1) * limit
	dataSQL := fmt.Sprintf("SELECT * FROM %s%s%s LIMIT %d OFFSET %d", qIdent(tableName), whereSQL, orderSQL, limit, offset)
	dataRes, err := conn.Query(r.Context(), dataSQL)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}

	totalPages := int((totalRows + int64(limit) - 1) / int64(limit))
	if totalPages < 1 {
		totalPages = 1
	}

	writeJSON(w, http.StatusOK, tableRowsResponse{
		Source:        sourceName,
		Table:         tableName,
		Engine:        conn.Engine(),
		ReadOnly:      effectiveRO,
		HasPrimaryKey: hasPK,
		PrimaryKey:    tbl.PrimaryKey,
		Columns:       tbl.Columns,
		Rows:          dataRes.Rows,
		Page:          page,
		Limit:         limit,
		TotalRows:     totalRows,
		TotalPages:    totalPages,
	})
}

type ChildRef struct {
	Table     string `json:"table"`
	Column    string `json:"column"`
	RefColumn string `json:"ref_column"`
	RowCount  int64  `json:"row_count"`
}

func (s *Server) handleTableChildren(w http.ResponseWriter, r *http.Request) {
	sourceName := r.PathValue("name")
	tableName := r.PathValue("table")
	pkVal := strings.TrimSpace(r.URL.Query().Get("pk_val"))

	if err := s.authorizeToken(r, sourceName, false); err != nil {
		writeErr(w, http.StatusForbidden, err)
		return
	}
	conn, err := s.Registry.Get(sourceName)
	if err != nil {
		writeErr(w, http.StatusNotFound, err)
		return
	}
	schema, err := conn.Schema(r.Context(), false)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}

	qIdent := quoteForEngine(conn.Engine())
	prefix := tableName + "."
	var children []ChildRef

	for _, t := range schema.Tables {
		for _, col := range t.Columns {
			if strings.HasPrefix(col.ForeignKey, prefix) {
				refCol := strings.TrimPrefix(col.ForeignKey, prefix)
				cnt := t.RowCount
				if pkVal != "" && conn.Engine() != "mongo" {
					q := fmt.Sprintf("SELECT COUNT(*) FROM %s WHERE CAST(%s AS TEXT) = %s",
						qIdent(t.Name), qIdent(col.Name), quoteSQLLiteral(pkVal))
					if res, err := conn.Query(r.Context(), q); err == nil && len(res.Rows) > 0 && len(res.Rows[0]) > 0 {
						cnt = toInt64(res.Rows[0][0])
					}
				}
				children = append(children, ChildRef{
					Table:     t.Name,
					Column:    col.Name,
					RefColumn: refCol,
					RowCount:  cnt,
				})
			}
		}
	}

	writeJSON(w, http.StatusOK, map[string]any{"children": children})
}

func parsePositiveInt(raw string, def, max int) int {
	if raw == "" {
		return def
	}
	v, err := strconv.Atoi(raw)
	if err != nil || v < 1 {
		return def
	}
	if v > max {
		return max
	}
	return v
}

func quoteForEngine(engine string) func(string) string {
	if engine == "mysql" {
		return func(id string) string {
			return "`" + strings.ReplaceAll(id, "`", "``") + "`"
		}
	}
	return func(id string) string {
		return `"` + strings.ReplaceAll(id, `"`, `""`) + `"`
	}
}

func quoteSQLLiteral(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "''") + "'"
}

func quoteSQLLike(s string) string {
	escaped := strings.ReplaceAll(s, "'", "''")
	return "'%" + escaped + "%'"
}

func toInt64(v any) int64 {
	switch x := v.(type) {
	case int64:
		return x
	case int:
		return int64(x)
	case float64:
		return int64(x)
	case string:
		n, _ := strconv.ParseInt(x, 10, 64)
		return n
	default:
		return 0
	}
}
