package connectors

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"strings"

	"github.com/Nirikshak01/neosql-ui/internal/secrets"
)

// Open inspects a DSN or file path and opens the matching Connector with strict TLS verification on remote DBs.
func Open(ctx context.Context, name, dsnOrFile string, readOnly bool) (Connector, error) {
	return OpenWithTLS(ctx, name, dsnOrFile, readOnly, false)
}

// OpenWithTLS opens a Connector and enforces TLS certificate verification on remote hosts unless insecureTLS is true.
func OpenWithTLS(ctx context.Context, name, dsnOrFile string, readOnly, insecureTLS bool) (Connector, error) {
	lower := strings.ToLower(strings.TrimSpace(dsnOrFile))
	var conn Connector
	var err error

	switch {
	case strings.HasPrefix(lower, "postgres://") || strings.HasPrefix(lower, "postgresql://"):
		dsn, warn := EnforceRemoteTLS("postgres", dsnOrFile, insecureTLS)
		if warn != "" {
			fmt.Fprintln(os.Stderr, warn)
		}
		conn, err = NewPostgresConnector(ctx, name, dsn, readOnly)
	case strings.HasPrefix(lower, "mysql://") || strings.Contains(lower, "@tcp("):
		dsn, warn := EnforceRemoteTLS("mysql", dsnOrFile, insecureTLS)
		if warn != "" {
			fmt.Fprintln(os.Stderr, warn)
		}
		conn, err = NewMySQLConnector(ctx, name, dsn, readOnly)
	case strings.HasPrefix(lower, "mongodb://") || strings.HasPrefix(lower, "mongodb+srv://"):
		conn, err = NewMongoConnector(ctx, name, dsnOrFile, readOnly)
	case strings.HasSuffix(lower, ".csv"):
		conn, err = NewCSVConnector(ctx, name, dsnOrFile, readOnly)
	case strings.HasPrefix(lower, "sqlite:"):
		path := strings.TrimPrefix(dsnOrFile, "sqlite:")
		path = strings.TrimPrefix(path, "//")
		conn, err = NewSQLiteConnector(name, path, readOnly)
	case strings.HasSuffix(lower, ".db") || strings.HasSuffix(lower, ".sqlite") || strings.HasSuffix(lower, ".sqlite3") || dsnOrFile == ":memory:":
		conn, err = NewSQLiteConnector(name, dsnOrFile, readOnly)
	default:
		return nil, fmt.Errorf("unsupported DSN or file format: %q", secrets.RedactSecrets(dsnOrFile))
	}

	if err != nil {
		return nil, fmt.Errorf("%s", secrets.RedactSecrets(err.Error()))
	}
	return conn, nil
}

func isLocalHost(host string) bool {
	h := strings.ToLower(strings.TrimSpace(host))
	if idx := strings.LastIndex(h, ":"); idx > 0 && !strings.Contains(h, "]") {
		h = h[:idx]
	}
	h = strings.Trim(h, "[]")
	return h == "" || h == "localhost" || h == "127.0.0.1" || h == "::1"
}

// EnforceRemoteTLS ensures remote Postgres and MySQL DSNs verify TLS certificates by default.
func EnforceRemoteTLS(engine, dsn string, insecureTLS bool) (string, string) {
	u, err := url.Parse(dsn)
	if err != nil || isLocalHost(u.Host) {
		return dsn, ""
	}
	q := u.Query()
	switch engine {
	case "postgres":
		if insecureTLS {
			if q.Get("sslmode") == "" {
				q.Set("sslmode", "require")
			}
			u.RawQuery = q.Encode()
			return u.String(), "WARNING: TLS certificate verification disabled (--insecure-tls) for remote Postgres"
		}
		mode := strings.ToLower(q.Get("sslmode"))
		if mode != "verify-full" && mode != "verify-ca" {
			q.Set("sslmode", "verify-full")
		}
		u.RawQuery = q.Encode()
		return u.String(), ""

	case "mysql":
		if insecureTLS {
			q.Set("tls", "skip-verify")
			u.RawQuery = q.Encode()
			return u.String(), "WARNING: TLS certificate verification disabled (--insecure-tls) for remote MySQL"
		}
		if q.Get("tls") == "" || strings.EqualFold(q.Get("tls"), "false") || strings.EqualFold(q.Get("tls"), "skip-verify") {
			q.Set("tls", "true")
		}
		u.RawQuery = q.Encode()
		return u.String(), ""
	}
	return dsn, ""
}
