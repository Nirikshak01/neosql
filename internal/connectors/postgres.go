package connectors

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/Nirikshak01/neosql-ui/internal/guard"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type PostgresConnector struct {
	name     string
	dsn      string
	readOnly bool
	pool     *pgxpool.Pool
}

func NewPostgresConnector(ctx context.Context, name, dsn string, readOnly bool) (*PostgresConnector, error) {
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, fmt.Errorf("parse postgres dsn: %w", err)
	}
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("connect postgres: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("ping postgres: %w", err)
	}
	return &PostgresConnector{
		name:     name,
		dsn:      dsn,
		readOnly: readOnly,
		pool:     pool,
	}, nil
}

func (c *PostgresConnector) Name() string   { return c.name }
func (c *PostgresConnector) Engine() string { return "postgres" }
func (c *PostgresConnector) ReadOnly() bool { return c.readOnly }
func (c *PostgresConnector) Close() error   { c.pool.Close(); return nil }

func (c *PostgresConnector) Schema(ctx context.Context, includeSamples bool) (*SchemaInfo, error) {
	ctx, cancel := guard.WithTimeout(ctx)
	defer cancel()

	rows, err := c.pool.Query(ctx, `
		SELECT table_name
		FROM information_schema.tables
		WHERE table_schema = 'public' AND table_type = 'BASE TABLE'
		ORDER BY table_name
	`)
	if err != nil {
		return nil, err
	}
	var tableNames []string
	for rows.Next() {
		var t string
		if err := rows.Scan(&t); err == nil {
			tableNames = append(tableNames, t)
		}
	}
	rows.Close()

	info := &SchemaInfo{
		Source: c.name,
		Engine: "postgres",
		Tables: make([]TableMeta, 0, len(tableNames)),
	}

	for _, tbl := range tableNames {
		pkSet := map[string]bool{}
		var pks []string
		pkRows, err := c.pool.Query(ctx, `
			SELECT a.attname
			FROM pg_index i
			JOIN pg_attribute a ON a.attrelid = i.indrelid AND a.attnum = ANY(i.indkey)
			WHERE i.indrelid = $1::regclass AND i.indisprimary
		`, tbl)
		if err == nil {
			for pkRows.Next() {
				var col string
				if err := pkRows.Scan(&col); err == nil {
					pkSet[col] = true
					pks = append(pks, col)
				}
			}
			pkRows.Close()
		}

		colRows, err := c.pool.Query(ctx, `
			SELECT column_name, data_type, is_nullable
			FROM information_schema.columns
			WHERE table_schema = 'public' AND table_name = $1
			ORDER BY ordinal_position
		`, tbl)
		if err != nil {
			return nil, err
		}
		var cols []ColumnMeta
		for colRows.Next() {
			var name, dtype, nullable string
			if err := colRows.Scan(&name, &dtype, &nullable); err == nil {
				cols = append(cols, ColumnMeta{
					Name:       name,
					Type:       dtype,
					Nullable:   nullable == "YES",
					PrimaryKey: pkSet[name],
				})
			}
		}
		colRows.Close()

		var count int64
		_ = c.pool.QueryRow(ctx, fmt.Sprintf("SELECT COUNT(*) FROM %s", quoteIdent(tbl))).Scan(&count)

		tm := TableMeta{
			Name:       tbl,
			Columns:    cols,
			PrimaryKey: pks,
			RowCount:   count,
		}
		if includeSamples {
			if sRes, err := c.Query(ctx, fmt.Sprintf("SELECT * FROM %s LIMIT 3", quoteIdent(tbl))); err == nil {
				tm.Samples = sRes.Rows
			}
		}
		info.Tables = append(info.Tables, tm)
	}
	return info, nil
}

func (c *PostgresConnector) Query(ctx context.Context, statement string) (*QueryResult, error) {
	validSQL, err := guard.ValidateSQL(statement)
	if err != nil {
		return nil, err
	}
	ctx, cancel := guard.WithTimeout(ctx)
	defer cancel()

	start := time.Now()
	tx, err := c.pool.BeginTx(ctx, pgx.TxOptions{AccessMode: pgx.ReadOnly})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)

	if _, err := tx.Exec(ctx, "SET LOCAL statement_timeout = 10000"); err != nil {
		return nil, err
	}

	rows, err := tx.Query(ctx, validSQL)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	descs := rows.FieldDescriptions()
	cols := make([]string, len(descs))
	for i, d := range descs {
		cols[i] = string(d.Name)
	}

	var resultRows [][]any
	truncated := false
	for rows.Next() {
		if len(resultRows) >= guard.MaxRows {
			truncated = true
			break
		}
		vals, err := rows.Values()
		if err != nil {
			return nil, err
		}
		resultRows = append(resultRows, vals)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	return &QueryResult{
		Columns:   cols,
		Rows:      resultRows,
		Truncated: truncated,
		ElapsedMs: time.Since(start).Milliseconds(),
	}, nil
}

func (c *PostgresConnector) Preview(ctx context.Context, change Change) (*PreviewResult, error) {
	if err := c.validateChange(ctx, change); err != nil {
		return nil, err
	}
	tx, err := c.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	return c.execChangePgTx(ctx, tx, change)
}

func (c *PostgresConnector) Apply(ctx context.Context, change Change) (*AuditRecord, error) {
	if c.readOnly {
		return nil, ErrReadOnly
	}
	if err := c.validateChange(ctx, change); err != nil {
		return nil, err
	}
	tx, err := c.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)

	prev, err := c.execChangePgTx(ctx, tx, change)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return &AuditRecord{
		ID:            "aud_" + randomHex(8),
		Source:        c.name,
		Op:            change.Op,
		Target:        change.Target,
		AffectedCount: prev.AffectedCount,
		AppliedAt:     time.Now().UTC(),
	}, nil
}

func (c *PostgresConnector) validateChange(ctx context.Context, change Change) error {
	schema, err := c.Schema(ctx, false)
	if err != nil {
		return err
	}
	var tbl *TableMeta
	for i := range schema.Tables {
		if schema.Tables[i].Name == change.Target {
			tbl = &schema.Tables[i]
			break
		}
	}
	if tbl == nil {
		return fmt.Errorf("%w: table %q", ErrInvalidTarget, change.Target)
	}
	colSet := make(map[string]bool, len(tbl.Columns))
	for _, col := range tbl.Columns {
		colSet[col.Name] = true
	}
	for k := range change.Values {
		if !colSet[k] {
			return fmt.Errorf("%w: column %q", ErrInvalidTarget, k)
		}
	}
	for k := range change.Keys {
		if !colSet[k] {
			return fmt.Errorf("%w: key column %q", ErrInvalidTarget, k)
		}
	}
	if change.Op == OpUpdate || change.Op == OpDelete {
		if err := ensurePKMatch(tbl.PrimaryKey, change.Keys); err != nil {
			return err
		}
	}
	return nil
}

func (c *PostgresConnector) execChangePgTx(ctx context.Context, tx pgx.Tx, change Change) (*PreviewResult, error) {
	qTbl := quoteIdent(change.Target)
	var before, after []map[string]any
	var affected int64

	if change.Op == OpUpdate || change.Op == OpDelete {
		where, args := buildPgWhere(change.Keys, 1)
		var err error
		before, err = queryPgMaps(ctx, tx, fmt.Sprintf("SELECT * FROM %s WHERE %s", qTbl, where), args...)
		if err != nil {
			return nil, err
		}
	}

	switch change.Op {
	case OpInsert:
		cols := make([]string, 0, len(change.Values))
		phs := make([]string, 0, len(change.Values))
		args := make([]any, 0, len(change.Values))
		i := 1
		for k, v := range change.Values {
			cols = append(cols, quoteIdent(k))
			phs = append(phs, fmt.Sprintf("$%d", i))
			args = append(args, v)
			i++
		}
		q := fmt.Sprintf("INSERT INTO %s (%s) VALUES (%s)", qTbl, strings.Join(cols, ", "), strings.Join(phs, ", "))
		tag, err := tx.Exec(ctx, q, args...)
		if err != nil {
			return nil, err
		}
		affected = tag.RowsAffected()
		after = []map[string]any{change.Values}

	case OpUpdate:
		sets := make([]string, 0, len(change.Values))
		args := make([]any, 0, len(change.Values)+len(change.Keys))
		i := 1
		for k, v := range change.Values {
			sets = append(sets, fmt.Sprintf("%s = $%d", quoteIdent(k), i))
			args = append(args, v)
			i++
		}
		where, wArgs := buildPgWhere(change.Keys, i)
		args = append(args, wArgs...)
		q := fmt.Sprintf("UPDATE %s SET %s WHERE %s", qTbl, strings.Join(sets, ", "), where)
		tag, err := tx.Exec(ctx, q, args...)
		if err != nil {
			return nil, err
		}
		affected = tag.RowsAffected()
		w2, a2 := buildPgWhere(change.Keys, 1)
		after, _ = queryPgMaps(ctx, tx, fmt.Sprintf("SELECT * FROM %s WHERE %s", qTbl, w2), a2...)

	case OpDelete:
		where, wArgs := buildPgWhere(change.Keys, 1)
		tag, err := tx.Exec(ctx, fmt.Sprintf("DELETE FROM %s WHERE %s", qTbl, where), wArgs...)
		if err != nil {
			return nil, err
		}
		affected = tag.RowsAffected()
		after = []map[string]any{}
	}

	return &PreviewResult{
		AffectedCount: affected,
		Before:        before,
		After:         after,
		Change:        change,
	}, nil
}

func buildPgWhere(keys map[string]any, startIdx int) (string, []any) {
	parts := make([]string, 0, len(keys))
	args := make([]any, 0, len(keys))
	i := startIdx
	for k, v := range keys {
		parts = append(parts, fmt.Sprintf("%s = $%d", quoteIdent(k), i))
		args = append(args, v)
		i++
	}
	return strings.Join(parts, " AND "), args
}

func queryPgMaps(ctx context.Context, tx pgx.Tx, query string, args ...any) ([]map[string]any, error) {
	rows, err := tx.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	descs := rows.FieldDescriptions()
	var out []map[string]any
	for rows.Next() {
		vals, err := rows.Values()
		if err != nil {
			return nil, err
		}
		m := make(map[string]any, len(descs))
		for i, d := range descs {
			m[string(d.Name)] = vals[i]
		}
		out = append(out, m)
	}
	return out, rows.Err()
}
