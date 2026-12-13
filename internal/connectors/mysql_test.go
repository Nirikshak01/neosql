package connectors

import (
	"context"
	"os"
	"testing"
)

func TestMySQLConnector_Contract(t *testing.T) {
	dsn := os.Getenv("NEOSQL_TEST_MYSQL_DSN")
	if dsn == "" {
		dsn = os.Getenv("EMBER_TEST_MYSQL_DSN")
	}
	if dsn == "" {
		if os.Getenv("NEOSQL_REQUIRE_REAL_DBS") == "1" {
			t.Fatal("NEOSQL_TEST_MYSQL_DSN not set while NEOSQL_REQUIRE_REAL_DBS=1")
		}
		t.Skip("NEOSQL_TEST_MYSQL_DSN not set; skipping MySQL integration test")
	}

	ctx := context.Background()
	conn, err := NewMySQLConnector(ctx, "mysqltest", dsn, false)
	if err != nil {
		t.Fatalf("NewMySQLConnector: %v", err)
	}
	defer conn.Close()

	_, _ = conn.db.ExecContext(ctx, "DROP TABLE IF EXISTS ember_contract_items")
	_, err = conn.db.ExecContext(ctx, "CREATE TABLE ember_contract_items (id INT PRIMARY KEY, name VARCHAR(64) NOT NULL)")
	if err != nil {
		t.Fatalf("create table: %v", err)
	}
	_, err = conn.db.ExecContext(ctx, "INSERT INTO ember_contract_items (id, name) VALUES (1, 'Alpha'), (2, 'Beta')")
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

	if _, err := conn.Query(ctx, "DELETE FROM ember_contract_items WHERE id = 1"); err == nil {
		t.Fatalf("expected DELETE to be rejected by guard")
	}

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
	_, _ = conn.db.ExecContext(ctx, "DROP TABLE IF EXISTS neosql_comp_items")
	_, err = conn.db.ExecContext(ctx, `
		CREATE TABLE neosql_comp_items (
			parent_id INT NOT NULL,
			sub_id INT NOT NULL,
			note VARCHAR(64) NULL,
			created_at DATE NOT NULL,
			PRIMARY KEY (parent_id, sub_id),
			FOREIGN KEY (parent_id) REFERENCES ember_contract_items(id)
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
		t.Fatalf("mysql composite insert: %v", err)
	}
	if _, err := conn.Apply(ctx, Change{
		Op:     OpInsert,
		Target: "neosql_comp_items",
		Values: map[string]any{"parent_id": 999, "sub_id": 1, "created_at": "2026-12-13"},
	}); err == nil {
		t.Fatal("expected mysql FK error")
	}
	if _, err := conn.Apply(ctx, Change{
		Op:     OpDelete,
		Target: "neosql_comp_items",
		Keys:   map[string]any{"parent_id": 1, "sub_id": 10},
	}); err != nil {
		t.Fatalf("mysql composite delete: %v", err)
	}
}
