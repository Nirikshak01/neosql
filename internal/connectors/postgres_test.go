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
}
