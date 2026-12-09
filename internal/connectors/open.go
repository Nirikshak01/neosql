package connectors

import (
	"context"
	"fmt"
	"strings"
)

// Open inspects a DSN or file path and opens the matching Connector.
func Open(ctx context.Context, name, dsnOrFile string, readOnly bool) (Connector, error) {
	lower := strings.ToLower(strings.TrimSpace(dsnOrFile))
	switch {
	case strings.HasPrefix(lower, "postgres://") || strings.HasPrefix(lower, "postgresql://"):
		return NewPostgresConnector(ctx, name, dsnOrFile, readOnly)
	case strings.HasPrefix(lower, "mysql://") || strings.Contains(lower, "@tcp("):
		return NewMySQLConnector(ctx, name, dsnOrFile, readOnly)
	case strings.HasPrefix(lower, "mongodb://") || strings.HasPrefix(lower, "mongodb+srv://"):
		return NewMongoConnector(ctx, name, dsnOrFile, readOnly)
	case strings.HasSuffix(lower, ".csv"):
		return NewCSVConnector(ctx, name, dsnOrFile, readOnly)
	case strings.HasPrefix(lower, "sqlite:"):
		path := strings.TrimPrefix(dsnOrFile, "sqlite:")
		path = strings.TrimPrefix(path, "//")
		return NewSQLiteConnector(name, path, readOnly)
	case strings.HasSuffix(lower, ".db") || strings.HasSuffix(lower, ".sqlite") || strings.HasSuffix(lower, ".sqlite3") || dsnOrFile == ":memory:":
		return NewSQLiteConnector(name, dsnOrFile, readOnly)
	default:
		return nil, fmt.Errorf("unsupported DSN or file format: %q", dsnOrFile)
	}
}
