package connectors

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/Nirikshak01/neosql-ui/internal/guard"
)

func setupDemoSQLite(t *testing.T) *SQLiteConnector {
	t.Helper()
	conn, err := NewSQLiteConnector("demo", ":memory:", false)
	if err != nil {
		t.Fatalf("NewSQLiteConnector: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })

	sqlBytes, err := os.ReadFile("../../demo/shop.sql")
	if err != nil {
		t.Fatalf("read demo/shop.sql: %v", err)
	}
	if err := conn.ExecInit(context.Background(), string(sqlBytes)); err != nil {
		t.Fatalf("ExecInit: %v", err)
	}
	return conn
}

func TestSQLiteConnector_SchemaAndQuery(t *testing.T) {
	conn := setupDemoSQLite(t)
	ctx := context.Background()

	schema, err := conn.Schema(ctx, true)
	if err != nil {
		t.Fatalf("Schema: %v", err)
	}
	if len(schema.Tables) != 4 {
		t.Fatalf("expected 4 tables, got %d", len(schema.Tables))
	}

	// Row cap check (order_items has 1200 rows > 1000)
	res, err := conn.Query(ctx, "SELECT * FROM order_items")
	if err != nil {
		t.Fatalf("Query order_items: %v", err)
	}
	if len(res.Rows) != guard.MaxRows || !res.Truncated {
		t.Fatalf("expected %d rows with truncated=true, got %d (truncated=%v)", guard.MaxRows, len(res.Rows), res.Truncated)
	}

	// Guard rejection on Query
	if _, err := conn.Query(ctx, "DROP TABLE customers"); err == nil {
		t.Fatalf("expected DROP TABLE to be rejected")
	}
	if _, err := conn.Query(ctx, "SELECT 1; DELETE FROM customers"); err == nil {
		t.Fatalf("expected multi-statement DELETE to be rejected")
	}
}

func TestSQLiteConnector_PreviewAndApply(t *testing.T) {
	conn := setupDemoSQLite(t)
	ctx := context.Background()

	// Unbounded delete must be refused
	if _, err := conn.Preview(ctx, Change{
		Op:     OpDelete,
		Target: "customers",
		Keys:   map[string]any{},
	}); err == nil {
		t.Fatalf("expected unbounded delete to be refused")
	}

	// Preview update by PK must not commit
	prev, err := conn.Preview(ctx, Change{
		Op:     OpUpdate,
		Target: "customers",
		Keys:   map[string]any{"id": 1},
		Values: map[string]any{"segment": "vip"},
	})
	if err != nil {
		t.Fatalf("Preview update: %v", err)
	}
	if prev.AffectedCount != 1 {
		t.Fatalf("expected AffectedCount=1, got %d", prev.AffectedCount)
	}

	// Verify DB was NOT modified by Preview
	check, err := conn.Query(ctx, "SELECT segment FROM customers WHERE id = 1")
	if err != nil {
		t.Fatalf("Query check: %v", err)
	}
	if check.Rows[0][0] == "vip" {
		t.Fatalf("Preview must not commit changes!")
	}

	// Apply update by PK
	audit, err := conn.Apply(ctx, Change{
		Op:     OpUpdate,
		Target: "customers",
		Keys:   map[string]any{"id": 1},
		Values: map[string]any{"segment": "vip"},
	})
	if err != nil {
		t.Fatalf("Apply update: %v", err)
	}
	if audit.AffectedCount != 1 {
		t.Fatalf("expected AffectedCount=1, got %d", audit.AffectedCount)
	}

	// Verify DB WAS updated
	check2, err := conn.Query(ctx, "SELECT segment FROM customers WHERE id = 1")
	if err != nil {
		t.Fatalf("Query check2: %v", err)
	}
	if check2.Rows[0][0] != "vip" {
		t.Fatalf("expected segment=vip after Apply, got %v", check2.Rows[0][0])
	}
}

func TestProposalStore_ExpiryAndSingleApply(t *testing.T) {
	ps := NewProposalStoreWithTTL(20 * time.Millisecond)
	prop := ps.Put("demo", &PreviewResult{AffectedCount: 1})

	if _, ok := ps.Get(prop.ChangeID); !ok {
		t.Fatal("expected proposal to be present before expiry")
	}
	if err := ps.MarkApplied(prop.ChangeID); err != nil {
		t.Fatalf("first MarkApplied failed: %v", err)
	}
	if err := ps.MarkApplied(prop.ChangeID); err == nil {
		t.Fatal("expected second MarkApplied to fail (single-use)")
	}

	ps2 := NewProposalStoreWithTTL(15 * time.Millisecond)
	prop2 := ps2.Put("demo", &PreviewResult{AffectedCount: 1})
	time.Sleep(25 * time.Millisecond)
	if _, ok := ps2.Get(prop2.ChangeID); ok {
		t.Fatal("expected proposal to expire after TTL")
	}
}

func TestSQLiteConnector_PreviewCascadeCount(t *testing.T) {
	conn, err := NewSQLiteConnector("casc", ":memory:", false)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	ctx := context.Background()
	err = conn.ExecInit(ctx, `
		CREATE TABLE parents (id INTEGER PRIMARY KEY, name TEXT);
		CREATE TABLE children (id INTEGER PRIMARY KEY, parent_id INTEGER REFERENCES parents(id) ON DELETE CASCADE);
		INSERT INTO parents VALUES (1, 'P1');
		INSERT INTO children VALUES (10, 1), (11, 1), (12, 1);
	`)
	if err != nil {
		t.Fatal(err)
	}

	prev, err := conn.Preview(ctx, Change{
		Op:     OpDelete,
		Target: "parents",
		Keys:   map[string]any{"id": 1},
	})
	if err != nil {
		t.Fatalf("Preview delete: %v", err)
	}
	if prev.CascadeDeletes["children"] != 3 {
		t.Fatalf("expected CascadeDeletes[children]=3, got %+v", prev.CascadeDeletes)
	}
}

func TestSQLiteConnector_CompositeKeysNullDatesFKErrors(t *testing.T) {
	conn, err := NewSQLiteConnector("comp", ":memory:", false)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	ctx := context.Background()
	err = conn.ExecInit(ctx, `
		CREATE TABLE tenants (id INTEGER PRIMARY KEY, name TEXT NOT NULL);
		CREATE TABLE items (
			tenant_id INTEGER NOT NULL REFERENCES tenants(id),
			item_id INTEGER NOT NULL,
			note TEXT,
			created_at TEXT NOT NULL,
			PRIMARY KEY (tenant_id, item_id)
		);
		INSERT INTO tenants VALUES (1, 'Acme');
	`)
	if err != nil {
		t.Fatal(err)
	}

	// Insert with NULL note and ISO date
	if _, err := conn.Apply(ctx, Change{
		Op:     OpInsert,
		Target: "items",
		Values: map[string]any{"tenant_id": 1, "item_id": 10, "note": nil, "created_at": "2026-12-13T10:30:00Z"},
	}); err != nil {
		t.Fatalf("insert composite+null+date: %v", err)
	}

	// Update with incomplete composite PK must be refused
	if _, err := conn.Apply(ctx, Change{
		Op:     OpUpdate,
		Target: "items",
		Keys:   map[string]any{"tenant_id": 1},
		Values: map[string]any{"note": "bad"},
	}); err == nil {
		t.Fatal("expected incomplete composite PK update to fail")
	}

	// Update with full composite PK succeeds
	if _, err := conn.Apply(ctx, Change{
		Op:     OpUpdate,
		Target: "items",
		Keys:   map[string]any{"tenant_id": 1, "item_id": 10},
		Values: map[string]any{"note": "updated"},
	}); err != nil {
		t.Fatalf("update composite PK: %v", err)
	}

	// FK violation on insert must fail
	if _, err := conn.Apply(ctx, Change{
		Op:     OpInsert,
		Target: "items",
		Values: map[string]any{"tenant_id": 999, "item_id": 1, "created_at": "2026-12-13"},
	}); err == nil {
		t.Fatal("expected FK violation on invalid tenant_id")
	}

	// Delete with composite PK succeeds
	if _, err := conn.Apply(ctx, Change{
		Op:     OpDelete,
		Target: "items",
		Keys:   map[string]any{"tenant_id": 1, "item_id": 10},
	}); err != nil {
		t.Fatalf("delete composite PK: %v", err)
	}
}

func TestSQLiteConnector_TimeoutAndReconnect(t *testing.T) {
	tmp := t.TempDir() + "/reconn.db"
	conn, err := NewSQLiteConnector("reconn", tmp, false)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if err := conn.ExecInit(context.Background(), "CREATE TABLE t (id INT PRIMARY KEY); INSERT INTO t VALUES (1);"); err != nil {
		t.Fatal(err)
	}

	// Already-expired context must return timeout/canceled error
	expiredCtx, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer cancel()
	if _, err := conn.Query(expiredCtx, "SELECT * FROM t"); err == nil {
		t.Fatal("expected error on expired context")
	}

	// Simulate dropped roDB and verify Query reconnects cleanly
	_ = conn.roDB.Close()
	res, err := conn.Query(context.Background(), "SELECT * FROM t")
	if err != nil {
		t.Fatalf("expected Query to reconnect after roDB drop, got: %v", err)
	}
	if len(res.Rows) != 1 {
		t.Fatalf("expected 1 row after reconnect, got %d", len(res.Rows))
	}
}
