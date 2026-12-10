package connectors

import (
	"context"
	"os"
	"testing"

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
