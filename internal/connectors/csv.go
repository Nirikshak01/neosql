package connectors

import (
	"context"
	"encoding/csv"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// NewCSVConnector loads a CSV file into an in-memory SQLite database.
func NewCSVConnector(ctx context.Context, name, csvPath string, readOnly bool) (*SQLiteConnector, error) {
	f, err := os.Open(csvPath)
	if err != nil {
		return nil, fmt.Errorf("open csv: %w", err)
	}
	defer f.Close()

	r := csv.NewReader(f)
	headers, err := r.Read()
	if err != nil {
		return nil, fmt.Errorf("read csv header: %w", err)
	}

	tableName := strings.TrimSuffix(filepath.Base(csvPath), filepath.Ext(csvPath))
	tableName = strings.ReplaceAll(tableName, "-", "_")
	if tableName == "" {
		tableName = "data"
	}

	conn, err := NewSQLiteConnector(name, ":memory:", readOnly)
	if err != nil {
		return nil, err
	}

	colDefs := make([]string, 0, len(headers)+1)
	colDefs = append(colDefs, "_row_id INTEGER PRIMARY KEY AUTOINCREMENT")
	cleanHeaders := make([]string, len(headers))
	for i, h := range headers {
		h = strings.TrimSpace(h)
		if h == "" {
			h = fmt.Sprintf("col_%d", i+1)
		}
		cleanHeaders[i] = h
		colDefs = append(colDefs, fmt.Sprintf("%s TEXT", quoteIdent(h)))
	}

	ddl := fmt.Sprintf("CREATE TABLE %s (%s);", quoteIdent(tableName), strings.Join(colDefs, ", "))
	if err := conn.ExecInit(ctx, ddl); err != nil {
		conn.Close()
		return nil, err
	}

	tx, err := conn.rwDB.BeginTx(ctx, nil)
	if err != nil {
		conn.Close()
		return nil, err
	}
	phs := make([]string, len(cleanHeaders))
	qCols := make([]string, len(cleanHeaders))
	for i, h := range cleanHeaders {
		phs[i] = "?"
		qCols[i] = quoteIdent(h)
	}
	stmt, err := tx.PrepareContext(ctx, fmt.Sprintf("INSERT INTO %s (%s) VALUES (%s)", quoteIdent(tableName), strings.Join(qCols, ", "), strings.Join(phs, ", ")))
	if err != nil {
		tx.Rollback()
		conn.Close()
		return nil, err
	}
	defer stmt.Close()

	for {
		rec, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			continue
		}
		args := make([]any, len(cleanHeaders))
		for i := range cleanHeaders {
			if i < len(rec) {
				args[i] = rec[i]
			} else {
				args[i] = ""
			}
		}
		if _, err := stmt.ExecContext(ctx, args...); err != nil {
			tx.Rollback()
			conn.Close()
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		conn.Close()
		return nil, err
	}

	return conn, nil
}
