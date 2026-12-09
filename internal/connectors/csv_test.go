package connectors

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestCSVConnector(t *testing.T) {
	dir := t.TempDir()
	csvPath := filepath.Join(dir, "metrics.csv")
	err := os.WriteFile(csvPath, []byte("region,revenue,orders\nUS,1200,14\nEU,950,9\n"), 0o600)
	if err != nil {
		t.Fatal(err)
	}

	conn, err := Open(context.Background(), "metrics", csvPath, false)
	if err != nil {
		t.Fatalf("Open csv: %v", err)
	}
	defer conn.Close()

	res, err := conn.Query(context.Background(), "SELECT region, revenue FROM metrics ORDER BY region")
	if err != nil {
		t.Fatalf("Query csv: %v", err)
	}
	if len(res.Rows) != 2 {
		t.Fatalf("expected 2 rows, got %d", len(res.Rows))
	}
}
