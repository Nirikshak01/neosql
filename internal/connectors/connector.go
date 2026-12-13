package connectors

import (
	"context"
	"time"
)

// ColumnMeta describes a column or field in a table/collection.
type ColumnMeta struct {
	Name       string `json:"name"`
	Type       string `json:"type"`
	Nullable   bool   `json:"nullable"`
	PrimaryKey bool   `json:"primary_key,omitempty"`
	ForeignKey string `json:"foreign_key,omitempty"` // e.g. "customers.id"
}

// TableMeta describes a table or collection.
type TableMeta struct {
	Name       string       `json:"name"`
	Columns    []ColumnMeta `json:"columns"`
	PrimaryKey []string     `json:"primary_key,omitempty"`
	RowCount   int64        `json:"row_count"`
	Samples    [][]any      `json:"samples,omitempty"`
}

// SchemaInfo describes the full schema of a connected data source.
type SchemaInfo struct {
	Source string      `json:"source"`
	Engine string      `json:"engine"` // sqlite, postgres, mysql, mongo, csv
	Tables []TableMeta `json:"tables"`
}

// QueryResult is returned by Connector.Query.
type QueryResult struct {
	Columns   []string `json:"columns"`
	Rows      [][]any  `json:"rows"`
	Truncated bool     `json:"truncated"`
	ElapsedMs int64    `json:"elapsed_ms"`
}

// ChangeOp represents a proposed or applied data mutation.
type ChangeOp string

const (
	OpInsert ChangeOp = "insert"
	OpUpdate ChangeOp = "update"
	OpDelete ChangeOp = "delete"
)

// Change represents a structured single-row or key-targeted mutation.
type Change struct {
	Op     ChangeOp       `json:"op"`
	Target string         `json:"target"`           // table or collection
	Values map[string]any `json:"values,omitempty"` // new values for insert/update
	Keys   map[string]any `json:"keys,omitempty"`   // primary key(s) for update/delete
}

// PreviewResult shows the impact of a Change without committing it.
type PreviewResult struct {
	AffectedCount  int64            `json:"affected_count"`
	CascadeDeletes map[string]int64 `json:"cascade_deletes,omitempty"`
	Before         []map[string]any `json:"before,omitempty"`
	After          []map[string]any `json:"after,omitempty"`
	Change         Change           `json:"change"`
}

// AuditRecord records a committed Change.
type AuditRecord struct {
	ID            string    `json:"id"`
	Source        string    `json:"source"`
	Op            ChangeOp  `json:"op"`
	Target        string    `json:"target"`
	AffectedCount int64     `json:"affected_count"`
	AppliedAt     time.Time `json:"applied_at"`
}

// Connector is the unified interface for all data sources in Ember.
type Connector interface {
	Name() string
	Engine() string
	ReadOnly() bool
	Schema(ctx context.Context, includeSamples bool) (*SchemaInfo, error)
	Query(ctx context.Context, statement string) (*QueryResult, error)
	Preview(ctx context.Context, change Change) (*PreviewResult, error)
	Apply(ctx context.Context, change Change) (*AuditRecord, error)
	Close() error
}
