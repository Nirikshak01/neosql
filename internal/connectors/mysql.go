package connectors

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/Nirikshak01/neosql-ui/internal/guard"
	_ "github.com/go-sql-driver/mysql"
)

type MySQLConnector struct {
	name     string
	dsn      string
	readOnly bool
	db       *sql.DB
}

func NewMySQLConnector(ctx context.Context, name, dsn string, readOnly bool) (*MySQLConnector, error) {
	// Normalize mysql://user:pass@host:port/db to go-sql-driver DSN user:pass@tcp(host:port)/db
	driverDSN := normalizeMySQLDSN(dsn)
	db, err := sql.Open("mysql", driverDSN)
	if err != nil {
		return nil, fmt.Errorf("open mysql: %w", err)
	}
	if err := db.PingContext(ctx); err != nil {
		db.Close()
		return nil, fmt.Errorf("ping mysql: %w", err)
	}
	return &MySQLConnector{
		name:     name,
		dsn:      dsn,
		readOnly: readOnly,
		db:       db,
	}, nil
}

func normalizeMySQLDSN(dsn string) string {
	if !strings.HasPrefix(dsn, "mysql://") {
		return dsn
	}
	trimmed := strings.TrimPrefix(dsn, "mysql://")
	atIdx := strings.LastIndex(trimmed, "@")
	if atIdx == -1 {
		return dsn
	}
	auth := trimmed[:atIdx]
	rest := trimmed[atIdx+1:]
	slashIdx := strings.Index(rest, "/")
	if slashIdx == -1 {
		return fmt.Sprintf("%s@tcp(%s)/", auth, rest)
	}
	host := rest[:slashIdx]
	dbPart := rest[slashIdx+1:]
	return fmt.Sprintf("%s@tcp(%s)/%s", auth, host, dbPart)
}

func (c *MySQLConnector) Name() string   { return c.name }
func (c *MySQLConnector) Engine() string { return "mysql" }
func (c *MySQLConnector) ReadOnly() bool { return c.readOnly }
func (c *MySQLConnector) Close() error   { return c.db.Close() }

func (c *MySQLConnector) Schema(ctx context.Context, includeSamples bool) (*SchemaInfo, error) {
	ctx, cancel := guard.WithTimeout(ctx)
	defer cancel()

	rows, err := c.db.QueryContext(ctx, `
		SELECT table_name
		FROM information_schema.tables
		WHERE table_schema = DATABASE() AND table_type = 'BASE TABLE'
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
		Engine: "mysql",
		Tables: make([]TableMeta, 0, len(tableNames)),
	}

	for _, tbl := range tableNames {
		colRows, err := c.db.QueryContext(ctx, `
			SELECT column_name, data_type, is_nullable, column_key
			FROM information_schema.columns
			WHERE table_schema = DATABASE() AND table_name = ?
			ORDER BY ordinal_position
		`, tbl)
		if err != nil {
			return nil, err
		}
		var cols []ColumnMeta
		var pks []string
		for colRows.Next() {
			var cname, dtype, nullable, ckey string
			if err := colRows.Scan(&cname, &dtype, &nullable, &ckey); err == nil {
				isPK := ckey == "PRI"
				if isPK {
					pks = append(pks, cname)
				}
				cols = append(cols, ColumnMeta{
					Name:       cname,
					Type:       dtype,
					Nullable:   nullable == "YES",
					PrimaryKey: isPK,
				})
			}
		}
		colRows.Close()

		var count int64
		_ = c.db.QueryRowContext(ctx, fmt.Sprintf("SELECT COUNT(*) FROM %s", quoteMySQLIdent(tbl))).Scan(&count)

		tm := TableMeta{
			Name:       tbl,
			Columns:    cols,
			PrimaryKey: pks,
			RowCount:   count,
		}
		if includeSamples {
			if sRes, err := c.Query(ctx, fmt.Sprintf("SELECT * FROM %s LIMIT 3", quoteMySQLIdent(tbl))); err == nil {
				tm.Samples = sRes.Rows
			}
		}
		info.Tables = append(info.Tables, tm)
	}
	return info, nil
}

func (c *MySQLConnector) Query(ctx context.Context, statement string) (*QueryResult, error) {
	validSQL, err := guard.ValidateSQL(statement)
	if err != nil {
		return nil, err
	}
	ctx, cancel := guard.WithTimeout(ctx)
	defer cancel()

	start := time.Now()
	tx, err := c.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	rows, err := tx.QueryContext(ctx, validSQL)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	cols, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	var resultRows [][]any
	truncated := false
	for rows.Next() {
		if len(resultRows) >= guard.MaxRows {
			truncated = true
			break
		}
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, err
		}
		for i, v := range vals {
			if b, ok := v.([]byte); ok {
				vals[i] = string(b)
			}
		}
		resultRows = append(resultRows, vals)
	}
	return &QueryResult{
		Columns:   cols,
		Rows:      resultRows,
		Truncated: truncated,
		ElapsedMs: time.Since(start).Milliseconds(),
	}, rows.Err()
}

func (c *MySQLConnector) Preview(ctx context.Context, change Change) (*PreviewResult, error) {
	if err := c.validateChange(ctx, change); err != nil {
		return nil, err
	}
	tx, err := c.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	return c.execMySQLTx(ctx, tx, change)
}

func (c *MySQLConnector) Apply(ctx context.Context, change Change) (*AuditRecord, error) {
	if c.readOnly {
		return nil, ErrReadOnly
	}
	if err := c.validateChange(ctx, change); err != nil {
		return nil, err
	}
	tx, err := c.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	prev, err := c.execMySQLTx(ctx, tx, change)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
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

func (c *MySQLConnector) validateChange(ctx context.Context, change Change) error {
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
	if change.Op == OpUpdate || change.Op == OpDelete {
		if err := ensurePKMatch(tbl.PrimaryKey, change.Keys); err != nil {
			return err
		}
	}
	return nil
}

func (c *MySQLConnector) execMySQLTx(ctx context.Context, tx *sql.Tx, change Change) (*PreviewResult, error) {
	qTbl := quoteMySQLIdent(change.Target)
	var before, after []map[string]any
	var affected int64

	if change.Op == OpUpdate || change.Op == OpDelete {
		w, args := buildMySQLWhere(change.Keys)
		var err error
		before, err = queryMapsTx(ctx, tx, fmt.Sprintf("SELECT * FROM %s WHERE %s", qTbl, w), args...)
		if err != nil {
			return nil, err
		}
	}

	switch change.Op {
	case OpInsert:
		cols := make([]string, 0, len(change.Values))
		phs := make([]string, 0, len(change.Values))
		args := make([]any, 0, len(change.Values))
		for k, v := range change.Values {
			cols = append(cols, quoteMySQLIdent(k))
			phs = append(phs, "?")
			args = append(args, v)
		}
		res, err := tx.ExecContext(ctx, fmt.Sprintf("INSERT INTO %s (%s) VALUES (%s)", qTbl, strings.Join(cols, ", "), strings.Join(phs, ", ")), args...)
		if err != nil {
			return nil, err
		}
		affected, _ = res.RowsAffected()
		after = []map[string]any{change.Values}

	case OpUpdate:
		sets := make([]string, 0, len(change.Values))
		args := make([]any, 0, len(change.Values)+len(change.Keys))
		for k, v := range change.Values {
			sets = append(sets, fmt.Sprintf("%s = ?", quoteMySQLIdent(k)))
			args = append(args, v)
		}
		w, wArgs := buildMySQLWhere(change.Keys)
		args = append(args, wArgs...)
		res, err := tx.ExecContext(ctx, fmt.Sprintf("UPDATE %s SET %s WHERE %s", qTbl, strings.Join(sets, ", "), w), args...)
		if err != nil {
			return nil, err
		}
		affected, _ = res.RowsAffected()
		after, _ = queryMapsTx(ctx, tx, fmt.Sprintf("SELECT * FROM %s WHERE %s", qTbl, w), wArgs...)

	case OpDelete:
		w, wArgs := buildMySQLWhere(change.Keys)
		res, err := tx.ExecContext(ctx, fmt.Sprintf("DELETE FROM %s WHERE %s", qTbl, w), wArgs...)
		if err != nil {
			return nil, err
		}
		affected, _ = res.RowsAffected()
		after = []map[string]any{}
	}

	return &PreviewResult{
		AffectedCount: affected,
		Before:        before,
		After:         after,
		Change:        change,
	}, nil
}

func buildMySQLWhere(keys map[string]any) (string, []any) {
	parts := make([]string, 0, len(keys))
	args := make([]any, 0, len(keys))
	for k, v := range keys {
		parts = append(parts, fmt.Sprintf("%s = ?", quoteMySQLIdent(k)))
		args = append(args, v)
	}
	return strings.Join(parts, " AND "), args
}

func quoteMySQLIdent(ident string) string {
	return "`" + strings.ReplaceAll(ident, "`", "``") + "`"
}
