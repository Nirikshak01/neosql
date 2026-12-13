package connectors

import (
	"path/filepath"
	"testing"
	"time"
)

func TestAuditLogger_WritesAndReadsJSONL(t *testing.T) {
	path := filepath.Join(t.TempDir(), "audit.jsonl")
	logger := NewAuditLogger(path)

	rec := AuditRecord{
		ID:            "aud_1",
		Source:        "store",
		Op:            OpUpdate,
		Target:        "orders",
		AffectedCount: 1,
		AppliedAt:     time.Now().UTC(),
	}
	if err := logger.Log(rec, map[string]any{"id": 22}, map[string]any{"status": "shipped"}); err != nil {
		t.Fatalf("Log: %v", err)
	}

	entries, err := logger.ReadRecent(10)
	if err != nil {
		t.Fatalf("ReadRecent: %v", err)
	}
	if len(entries) != 1 || entries[0].ID != "aud_1" || entries[0].Target != "orders" {
		t.Fatalf("unexpected audit entries: %+v", entries)
	}
}
