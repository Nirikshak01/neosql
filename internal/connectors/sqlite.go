package connectors

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/Nirikshak01/neosql-ui/internal/guard"
	_ "modernc.org/sqlite"
)

var (
	ErrReadOnly        = errors.New("source is configured as read-only")
	ErrUnboundedChange = errors.New("update and delete must specify primary key(s); unbounded changes are refused")
	ErrInvalidTarget   = errors.New("target table or column does not exist")
)

type SQLiteConnector struct {
	name     string
	dsn      string
	readOnly bool
	roDB     *sql.DB
	rwDB     *sql.DB
	mu       sync.Mutex
}

// NewSQLiteConnector opens a SQLite database with separate read-only and read-write pools.
// If dsn is ":memory:" or a shared memory URI, it uses shared cache so roDB and rwDB see the same data.
func NewSQLiteConnector(name, dsn string, readOnly bool) (*SQLiteConnector, error) {
	rwDSN := dsn
	roDSN := dsn

	if dsn == ":memory:" {
		id := randomHex(6)
		rwDSN = fmt.Sprintf("file:neosql_mem_%s?mode=memory&cache=shared", id)
		roDSN = rwDSN
	}

	rwDB, err := sql.Open("sqlite", rwDSN)
	if err != nil {
		return nil, fmt.Errorf("open sqlite rw: %w", err)
	}
	rwDB.SetMaxOpenConns(1)
	if _, err := rwDB.Exec("PRAGMA foreign_keys = ON; PRAGMA busy_timeout = 5000;"); err != nil {
		rwDB.Close()
		return nil, fmt.Errorf("init sqlite rw pragmas: %w", err)
	}

	var roDB *sql.DB
	if strings.Contains(roDSN, "mode=memory") {
		roDB, err = sql.Open("sqlite", roDSN)
		if err != nil {
			rwDB.Close()
			return nil, fmt.Errorf("open sqlite ro: %w", err)
		}
		roDB.SetMaxOpenConns(1)
		if _, err := roDB.Exec("PRAGMA query_only = ON; PRAGMA busy_timeout = 5000;"); err != nil {
			roDB.Close()
			rwDB.Close()
			return nil, fmt.Errorf("init sqlite ro pragmas: %w", err)
		}
	} else {
		sep := "?"
		if strings.Contains(roDSN, "?") {
			sep = "&"
		}
		roURI := roDSN + sep + "mode=ro"
		if strings.HasPrefix(roDSN, "file:") {
			roURI = roDSN + sep + "mode=ro"
		} else {
			roURI = "file:" + roDSN + "?mode=ro"
		}
		roDB, err = sql.Open("sqlite", roURI)
		if err != nil {
			rwDB.Close()
			return nil, fmt.Errorf("open sqlite ro: %w", err)
		}
		if _, err := roDB.Exec("PRAGMA query_only = ON; PRAGMA busy_timeout = 5000;"); err != nil {
			roDB.Close()
			rwDB.Close()
			return nil, fmt.Errorf("init sqlite ro pragmas: %w", err)
		}
	}

	return &SQLiteConnector{
		name:     name,
		dsn:      dsn,
		readOnly: readOnly,
		roDB:     roDB,
		rwDB:     rwDB,
	}, nil
}

func (c *SQLiteConnector) Name() string   { return c.name }
func (c *SQLiteConnector) Engine() string { return "sqlite" }
func (c *SQLiteConnector) ReadOnly() bool { return c.readOnly }

// ExecInit runs DDL/seed SQL on the write connection (used for demo and CSV loading).
func (c *SQLiteConnector) ExecInit(ctx context.Context, sqlScript string) error {
	_, err := c.rwDB.ExecContext(ctx, sqlScript)
	return err
}

func (c *SQLiteConnector) Close() error {
	var errs []error
	if c.roDB != nil {
		if err := c.roDB.Close(); err != nil {
			errs = append(errs, err)
		}
	}
	if c.rwDB != nil {
		if err := c.rwDB.Close(); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func (c *SQLiteConnector) Schema(ctx context.Context, includeSamples bool) (*SchemaInfo, error) {
	ctx, cancel := guard.WithTimeout(ctx)
	defer cancel()

	rows, err := c.roDB.QueryContext(ctx, `SELECT name FROM sqlite_master WHERE type='table' AND name NOT LIKE 'sqlite_%' ORDER BY name`)
	if err != nil {
		return nil, fmt.Errorf("list tables: %w", err)
	}
	var tableNames []string
	for rows.Next() {
		var t string
		if err := rows.Scan(&t); err != nil {
			rows.Close()
			return nil, err
		}
		tableNames = append(tableNames, t)
	}
	rows.Close()

	info := &SchemaInfo{
		Source: c.name,
		Engine: "sqlite",
		Tables: make([]TableMeta, 0, len(tableNames)),
	}

	for _, tbl := range tableNames {
		qTbl := quoteIdent(tbl)

		// Foreign keys
		fkMap := map[string]string{}
		fkRows, err := c.roDB.QueryContext(ctx, fmt.Sprintf("PRAGMA foreign_key_list(%s)", qTbl))
		if err == nil {
			for fkRows.Next() {
				var id, seq int
				var refTable, fromCol, toCol, onUpd, onDel, match string
				if err := fkRows.Scan(&id, &seq, &refTable, &fromCol, &toCol, &onUpd, &onDel, &match); err == nil {
					fkMap[fromCol] = fmt.Sprintf("%s.%s", refTable, toCol)
				}
			}
			fkRows.Close()
		}

		// Columns
		colRows, err := c.roDB.QueryContext(ctx, fmt.Sprintf("PRAGMA table_info(%s)", qTbl))
		if err != nil {
			return nil, fmt.Errorf("table_info %s: %w", tbl, err)
		}
		var cols []ColumnMeta
		var pks []string
		for colRows.Next() {
			var cid, notNull, pk int
			var colName, colType string
			var dflt sql.NullString
			if err := colRows.Scan(&cid, &colName, &colType, &notNull, &dflt, &pk); err != nil {
				colRows.Close()
				return nil, err
			}
			isPK := pk > 0
			if isPK {
				pks = append(pks, colName)
			}
			cols = append(cols, ColumnMeta{
				Name:       colName,
				Type:       colType,
				Nullable:   notNull == 0 && !isPK,
				PrimaryKey: isPK,
				ForeignKey: fkMap[colName],
			})
		}
		colRows.Close()

		var count int64
		_ = c.roDB.QueryRowContext(ctx, fmt.Sprintf("SELECT COUNT(*) FROM %s", qTbl)).Scan(&count)

		tm := TableMeta{
			Name:       tbl,
			Columns:    cols,
			PrimaryKey: pks,
			RowCount:   count,
		}

		if includeSamples {
			sRes, err := c.execSelect(ctx, fmt.Sprintf("SELECT * FROM %s LIMIT 3", qTbl), 3)
			if err == nil {
				tm.Samples = sRes.Rows
			}
		}

		info.Tables = append(info.Tables, tm)
	}

	return info, nil
}

func (c *SQLiteConnector) Query(ctx context.Context, statement string) (*QueryResult, error) {
	validSQL, err := guard.ValidateSQL(statement)
	if err != nil {
		return nil, err
	}
	ctx, cancel := guard.WithTimeout(ctx)
	defer cancel()

	return c.execSelect(ctx, validSQL, guard.MaxRows)
}

func (c *SQLiteConnector) execSelect(ctx context.Context, query string, maxRows int) (*QueryResult, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	start := time.Now()
	rows, err := c.roDB.QueryContext(ctx, query)
	if err != nil && c.dsn != ":memory:" && !strings.Contains(c.dsn, "mode=memory") && ctx.Err() == nil {
		// Attempt one reconnect if the read-only pool was dropped/closed
		if rErr := c.reconnectRO(); rErr == nil {
			rows, err = c.roDB.QueryContext(ctx, query)
		}
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	cols, err := rows.Columns()
	if err != nil {
		return nil, err
	}

	resultRows := make([][]any, 0)
	truncated := false

	for rows.Next() {
		if len(resultRows) >= maxRows {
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

func (c *SQLiteConnector) Preview(ctx context.Context, change Change) (*PreviewResult, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if err := c.validateChange(ctx, change); err != nil {
		return nil, err
	}

	tx, err := c.rwDB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	return c.executeChangeInTx(ctx, tx, change)
}

func (c *SQLiteConnector) Apply(ctx context.Context, change Change) (*AuditRecord, error) {
	if c.readOnly {
		return nil, ErrReadOnly
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	if err := c.validateChange(ctx, change); err != nil {
		return nil, err
	}

	tx, err := c.rwDB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	preview, err := c.executeChangeInTx(ctx, tx, change)
	if err != nil {
		return nil, err
	}

	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit change: %w", err)
	}

	return &AuditRecord{
		ID:            "aud_" + randomHex(8),
		Source:        c.name,
		Op:            change.Op,
		Target:        change.Target,
		AffectedCount: preview.AffectedCount,
		AppliedAt:     time.Now().UTC(),
	}, nil
}

func (c *SQLiteConnector) validateChange(ctx context.Context, change Change) error {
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

	switch change.Op {
	case OpInsert:
		if len(change.Values) == 0 {
			return errors.New("insert requires at least one value")
		}
	case OpUpdate:
		if len(change.Keys) == 0 {
			return ErrUnboundedChange
		}
		if len(change.Values) == 0 {
			return errors.New("update requires at least one value")
		}
		if err := ensurePKMatch(tbl.PrimaryKey, change.Keys); err != nil {
			return err
		}
	case OpDelete:
		if len(change.Keys) == 0 {
			return ErrUnboundedChange
		}
		if err := ensurePKMatch(tbl.PrimaryKey, change.Keys); err != nil {
			return err
		}
	default:
		return fmt.Errorf("unsupported op %q", change.Op)
	}
	return nil
}

func ensurePKMatch(pks []string, keys map[string]any) error {
	if len(pks) == 0 {
		return fmt.Errorf("%w: table has no primary key", ErrUnboundedChange)
	}
	for _, pk := range pks {
		v, ok := keys[pk]
		if !ok || v == nil || v == "" {
			return fmt.Errorf("%w: missing primary key %q", ErrUnboundedChange, pk)
		}
	}
	return nil
}

func (c *SQLiteConnector) executeChangeInTx(ctx context.Context, tx *sql.Tx, change Change) (*PreviewResult, error) {
	qTbl := quoteIdent(change.Target)
	var before []map[string]any
	var after []map[string]any
	var affected int64

	if change.Op == OpUpdate || change.Op == OpDelete {
		whereClause, whereArgs := buildWhere(change.Keys)
		var err error
		before, err = queryMapsTx(ctx, tx, fmt.Sprintf("SELECT * FROM %s WHERE %s", qTbl, whereClause), whereArgs...)
		if err != nil {
			return nil, err
		}
	}

	switch change.Op {
	case OpInsert:
		cols := make([]string, 0, len(change.Values))
		placeholders := make([]string, 0, len(change.Values))
		args := make([]any, 0, len(change.Values))
		for k, v := range change.Values {
			cols = append(cols, quoteIdent(k))
			placeholders = append(placeholders, "?")
			args = append(args, v)
		}
		q := fmt.Sprintf("INSERT INTO %s (%s) VALUES (%s)", qTbl, strings.Join(cols, ", "), strings.Join(placeholders, ", "))
		res, err := tx.ExecContext(ctx, q, args...)
		if err != nil {
			return nil, err
		}
		affected, _ = res.RowsAffected()
		lastID, err := res.LastInsertId()
		if err == nil && lastID > 0 {
			after, _ = queryMapsTx(ctx, tx, fmt.Sprintf("SELECT * FROM %s WHERE rowid = ?", qTbl), lastID)
		} else {
			after = []map[string]any{change.Values}
		}

	case OpUpdate:
		setClauses := make([]string, 0, len(change.Values))
		args := make([]any, 0, len(change.Values)+len(change.Keys))
		for k, v := range change.Values {
			setClauses = append(setClauses, fmt.Sprintf("%s = ?", quoteIdent(k)))
			args = append(args, v)
		}
		whereClause, whereArgs := buildWhere(change.Keys)
		args = append(args, whereArgs...)
		q := fmt.Sprintf("UPDATE %s SET %s WHERE %s", qTbl, strings.Join(setClauses, ", "), whereClause)
		res, err := tx.ExecContext(ctx, q, args...)
		if err != nil {
			return nil, err
		}
		affected, _ = res.RowsAffected()
		after, err = queryMapsTx(ctx, tx, fmt.Sprintf("SELECT * FROM %s WHERE %s", qTbl, whereClause), whereArgs...)
		if err != nil {
			return nil, err
		}

	case OpDelete:
		cascadeCounts := c.countCascadeDeletesTx(ctx, tx, change.Target, before)
		whereClause, whereArgs := buildWhere(change.Keys)
		q := fmt.Sprintf("DELETE FROM %s WHERE %s", qTbl, whereClause)
		res, err := tx.ExecContext(ctx, q, whereArgs...)
		if err != nil {
			return nil, err
		}
		affected, _ = res.RowsAffected()
		after = []map[string]any{}
		return &PreviewResult{
			AffectedCount:  affected,
			CascadeDeletes: cascadeCounts,
			Before:         before,
			After:          after,
			Change:         change,
		}, nil
	}

	return &PreviewResult{
		AffectedCount: affected,
		Before:        before,
		After:         after,
		Change:        change,
	}, nil
}

func (c *SQLiteConnector) countCascadeDeletesTx(ctx context.Context, tx *sql.Tx, parentTable string, beforeRows []map[string]any) map[string]int64 {
	if len(beforeRows) == 0 {
		return nil
	}
	tblRows, err := tx.QueryContext(ctx, `SELECT name FROM sqlite_master WHERE type='table' AND name NOT LIKE 'sqlite_%'`)
	if err != nil {
		return nil
	}
	var tables []string
	for tblRows.Next() {
		var name string
		if tblRows.Scan(&name) == nil && name != parentTable {
			tables = append(tables, name)
		}
	}
	tblRows.Close()

	var counts map[string]int64
	for _, childTbl := range tables {
		fkRows, err := tx.QueryContext(ctx, fmt.Sprintf("PRAGMA foreign_key_list(%s)", quoteIdent(childTbl)))
		if err != nil {
			continue
		}
		type fkSpec struct {
			fromCol string
			toCol   string
		}
		var cascades []fkSpec
		for fkRows.Next() {
			var id, seq int
			var refTbl, fromCol, toCol, onUpdate, onDelete, match string
			if fkRows.Scan(&id, &seq, &refTbl, &fromCol, &toCol, &onUpdate, &onDelete, &match) == nil {
				if refTbl == parentTable && strings.EqualFold(onDelete, "CASCADE") {
					cascades = append(cascades, fkSpec{fromCol: fromCol, toCol: toCol})
				}
			}
		}
		fkRows.Close()

		for _, fk := range cascades {
			var total int64
			for _, row := range beforeRows {
				val, ok := row[fk.toCol]
				if !ok || val == nil {
					continue
				}
				var cnt int64
				q := fmt.Sprintf("SELECT COUNT(*) FROM %s WHERE %s = ?", quoteIdent(childTbl), quoteIdent(fk.fromCol))
				if tx.QueryRowContext(ctx, q, val).Scan(&cnt) == nil {
					total += cnt
				}
			}
			if total > 0 {
				if counts == nil {
					counts = make(map[string]int64)
				}
				counts[childTbl] += total
			}
		}
	}
	return counts
}

func buildWhere(keys map[string]any) (string, []any) {
	parts := make([]string, 0, len(keys))
	args := make([]any, 0, len(keys))
	for k, v := range keys {
		parts = append(parts, fmt.Sprintf("%s = ?", quoteIdent(k)))
		args = append(args, v)
	}
	return strings.Join(parts, " AND "), args
}

func queryMapsTx(ctx context.Context, tx *sql.Tx, query string, args ...any) ([]map[string]any, error) {
	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	cols, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	var out []map[string]any
	for rows.Next() {
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, err
		}
		m := make(map[string]any, len(cols))
		for i, c := range cols {
			if b, ok := vals[i].([]byte); ok {
				m[c] = string(b)
			} else {
				m[c] = vals[i]
			}
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (c *SQLiteConnector) reconnectRO() error {
	sep := "?"
	if strings.Contains(c.dsn, "?") {
		sep = "&"
	}
	roURI := c.dsn + sep + "mode=ro"
	if !strings.HasPrefix(c.dsn, "file:") {
		roURI = "file:" + c.dsn + "?mode=ro"
	}
	roDB, err := sql.Open("sqlite", roURI)
	if err != nil {
		return err
	}
	if _, err := roDB.Exec("PRAGMA query_only = ON; PRAGMA busy_timeout = 5000;"); err != nil {
		_ = roDB.Close()
		return err
	}
	if c.roDB != nil {
		_ = c.roDB.Close()
	}
	c.roDB = roDB
	return nil
}

func quoteIdent(ident string) string {
	return `"` + strings.ReplaceAll(ident, `"`, `""`) + `"`
}

func randomHex(nBytes int) string {
	b := make([]byte, nBytes)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
