package connectors

import (
	"context"
	"os"
	"testing"
)

func TestMongoConnector_Contract(t *testing.T) {
	dsn := os.Getenv("NEOSQL_TEST_MONGO_DSN")
	if dsn == "" {
		dsn = os.Getenv("EMBER_TEST_MONGO_DSN")
	}
	if dsn == "" {
		if os.Getenv("NEOSQL_REQUIRE_REAL_DBS") == "1" {
			t.Fatal("NEOSQL_TEST_MONGO_DSN not set while NEOSQL_REQUIRE_REAL_DBS=1")
		}
		t.Skip("NEOSQL_TEST_MONGO_DSN not set; skipping MongoDB integration test")
	}

	ctx := context.Background()
	conn, err := NewMongoConnector(ctx, "mongotest", dsn, false)
	if err != nil {
		t.Fatalf("NewMongoConnector: %v", err)
	}
	defer conn.Close()

	coll := conn.client.Database(conn.dbName).Collection("ember_contract_items")
	_ = coll.Drop(ctx)
	_, err = coll.InsertOne(ctx, map[string]any{"_id": "item_1", "name": "Alpha"})
	if err != nil {
		t.Fatalf("seed: %v", err)
	}

	schema, err := conn.Schema(ctx, true)
	if err != nil {
		t.Fatalf("Schema: %v", err)
	}
	if len(schema.Tables) == 0 {
		t.Fatalf("expected collections in schema")
	}

	if _, err := conn.Query(ctx, `{"collection":"ember_contract_items","op":"aggregate","pipeline":[{"$out":"evil"}]}`); err == nil {
		t.Fatalf("expected $out to be rejected by guard")
	}

	res, err := conn.Query(ctx, `{"collection":"ember_contract_items","op":"find","filter":{"_id":"item_1"}}`)
	if err != nil || len(res.Rows) != 1 {
		t.Fatalf("find query failed: err=%v res=%+v", err, res)
	}

	prev, err := conn.Preview(ctx, Change{
		Op:     OpUpdate,
		Target: "ember_contract_items",
		Keys:   map[string]any{"_id": "item_1"},
		Values: map[string]any{"name": "Alpha-2"},
	})
	if err != nil || prev.AffectedCount != 1 {
		t.Fatalf("Preview failed: err=%v prev=%+v", err, prev)
	}

	audit, err := conn.Apply(ctx, Change{
		Op:     OpUpdate,
		Target: "ember_contract_items",
		Keys:   map[string]any{"_id": "item_1"},
		Values: map[string]any{"name": "Alpha-2"},
	})
	if err != nil || audit.AffectedCount != 1 {
		t.Fatalf("Apply update failed: err=%v audit=%+v", err, audit)
	}

	// Add (Insert)
	if _, err := conn.Apply(ctx, Change{
		Op:     OpInsert,
		Target: "ember_contract_items",
		Values: map[string]any{"_id": "item_2", "name": "Beta"},
	}); err != nil {
		t.Fatalf("Apply insert failed: %v", err)
	}

	// Delete
	delAudit, err := conn.Apply(ctx, Change{
		Op:     OpDelete,
		Target: "ember_contract_items",
		Keys:   map[string]any{"_id": "item_2"},
	})
	if err != nil || delAudit.AffectedCount != 1 {
		t.Fatalf("Apply delete failed: err=%v audit=%+v", err, delAudit)
	}
}
