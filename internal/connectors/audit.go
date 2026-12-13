package connectors

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
)

// AuditEntry is a persisted JSONL audit record for every applied mutation.
type AuditEntry struct {
	AuditRecord
	Keys   map[string]any `json:"keys,omitempty"`
	Values map[string]any `json:"values,omitempty"`
}

// AuditLogger appends applied mutations to a local JSONL file (0600).
type AuditLogger struct {
	mu   sync.Mutex
	path string
}

func NewAuditLogger(path string) *AuditLogger {
	return &AuditLogger{path: path}
}

func DefaultAuditLogger() *AuditLogger {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	dir := filepath.Join(home, ".neosql")
	_ = os.MkdirAll(dir, 0o700)
	return NewAuditLogger(filepath.Join(dir, "audit.jsonl"))
}

func (a *AuditLogger) Log(rec AuditRecord, keys, values map[string]any) error {
	if a == nil || a.path == "" {
		return nil
	}
	a.mu.Lock()
	defer a.mu.Unlock()

	if err := os.MkdirAll(filepath.Dir(a.path), 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(a.path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()

	entry := AuditEntry{
		AuditRecord: rec,
		Keys:        keys,
		Values:      values,
	}
	b, err := json.Marshal(entry)
	if err != nil {
		return err
	}
	_, err = f.Write(append(b, '\n'))
	return err
}

func (a *AuditLogger) ReadRecent(limit int) ([]AuditEntry, error) {
	if a == nil || a.path == "" {
		return nil, nil
	}
	a.mu.Lock()
	defer a.mu.Unlock()

	f, err := os.Open(a.path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	defer f.Close()

	var all []AuditEntry
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		var e AuditEntry
		if json.Unmarshal(sc.Bytes(), &e) == nil {
			all = append(all, e)
		}
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	if limit > 0 && len(all) > limit {
		all = all[len(all)-limit:]
	}
	return all, nil
}
