package connectors

import (
	"context"
	"os"
	"testing"
)

func TestPostgresConnector_Contract(t *testing.T) {
	dsn := os.Getenv("NEOSQL_TEST_POSTGRES_DSN")
	if dsn == "" {
		dsn = os.Getenv("EMBER_TEST_POSTGRES_DSN")
	}
	if dsn == "" {
		if os.Getenv("NEOSQL_REQUIRE_REAL_DBS") == "1" {
			t.Fatal("NEOSQL_TEST_POSTGRES_DSN not set while NEOSQL_REQUIRE_REAL_DBS=1")
		}
		t.Skip("NEOSQL_TEST_POSTGRES_DSN not set; skipping Postgres integration test")
	}

	ctx := context.Background()
	conn, err := NewPostgresConnector(ctx, "pgtest", dsn, false)
	if err != nil {
		t.Fatalf("NewPostgresConnector: %v", err)
	}
	defer conn.Close()

	_, _ = conn.pool.Exec(ctx, "DROP TABLE IF EXISTS ember_contract_items")
	_, err = conn.pool.Exec(ctx, "CREATE TABLE ember_contract_items (id INT PRIMARY KEY, name TEXT NOT NULL)")
	if err != nil {
		t.Fatalf("create table: %v", err)
	}
	_, err = conn.pool.Exec(ctx, "INSERT INTO ember_contract_items (id, name) VALUES (1, 'Alpha'), (2, 'Beta')")
	if err != nil {
		t.Fatalf("seed: %v", err)
	}

	schema, err := conn.Schema(ctx, true)
	if err != nil {
		t.Fatalf("Schema: %v", err)
	}
	if len(schema.Tables) == 0 {
		t.Fatalf("expected tables in schema")
	}

	// Read-only guard
	if _, err := conn.Query(ctx, "DELETE FROM ember_contract_items WHERE id = 1"); err == nil {
		t.Fatalf("expected DELETE to be rejected by guard")
	}

	// Preview + Apply
	prev, err := conn.Preview(ctx, Change{
		Op:     OpUpdate,
		Target: "ember_contract_items",
		Keys:   map[string]any{"id": 1},
		Values: map[string]any{"name": "Alpha-2"},
	})
	if err != nil || prev.AffectedCount != 1 {
		t.Fatalf("Preview failed: err=%v prev=%+v", err, prev)
	}

	audit, err := conn.Apply(ctx, Change{
		Op:     OpUpdate,
		Target: "ember_contract_items",
		Keys:   map[string]any{"id": 1},
		Values: map[string]any{"name": "Alpha-2"},
	})
	if err != nil || audit.AffectedCount != 1 {
		t.Fatalf("Apply failed: err=%v audit=%+v", err, audit)
	}

	// Composite PK, NULL, date, and FK constraint checks
	_, _ = conn.pool.Exec(ctx, "DROP TABLE IF EXISTS neosql_comp_items")
	_, err = conn.pool.Exec(ctx, `
		CREATE TABLE neosql_comp_items (
			parent_id INT NOT NULL REFERENCES ember_contract_items(id),
			sub_id INT NOT NULL,
			note TEXT,
			created_at DATE NOT NULL,
			PRIMARY KEY (parent_id, sub_id)
		)
	`)
	if err != nil {
		t.Fatalf("create composite table: %v", err)
	}
	if _, err := conn.Apply(ctx, Change{
		Op:     OpInsert,
		Target: "neosql_comp_items",
		Values: map[string]any{"parent_id": 1, "sub_id": 10, "note": nil, "created_at": "2026-12-13"},
	}); err != nil {
		t.Fatalf("postgres composite insert: %v", err)
	}
	if _, err := conn.Apply(ctx, Change{
		Op:     OpInsert,
		Target: "neosql_comp_items",
		Values: map[string]any{"parent_id": 999, "sub_id": 1, "created_at": "2026-12-13"},
	}); err == nil {
		t.Fatal("expected postgres FK error")
	}
	if _, err := conn.Apply(ctx, Change{
		Op:     OpDelete,
		Target: "neosql_comp_items",
		Keys:   map[string]any{"parent_id": 1, "sub_id": 10},
	}); err != nil {
		t.Fatalf("postgres composite delete: %v", err)
	}
}
