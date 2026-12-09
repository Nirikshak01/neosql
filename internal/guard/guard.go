package guard

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
)

const (
	MaxRows      = 1000
	QueryTimeout = 10 * time.Second
)

var (
	ErrEmptyQuery      = errors.New("query is empty")
	ErrMultiStatement  = errors.New("multiple SQL statements are not allowed")
	ErrNotReadOnly     = errors.New("only a single SELECT (or WITH ... SELECT) statement is allowed")
	ErrForbiddenSQL    = errors.New("query contains forbidden write or DDL keyword")
	ErrForbiddenMongo  = errors.New("mongo query must be find or aggregate without $out or $merge")
)

// ValidateSQL validates that a SQL string is a single read-only SELECT (or WITH ... SELECT) statement.
// It strips comments and string literals before scanning for statement separators and forbidden keywords.
func ValidateSQL(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", ErrEmptyQuery
	}

	cleaned := stripCommentsAndStrings(trimmed)
	cleanedTrimmed := strings.TrimSpace(cleaned)
	if cleanedTrimmed == "" {
		return "", ErrEmptyQuery
	}

	// Allow a single trailing semicolon, but reject any semicolon in the middle.
	noTrailing := strings.TrimRight(cleanedTrimmed, " \t\r\n")
	if strings.HasSuffix(noTrailing, ";") {
		noTrailing = strings.TrimSpace(strings.TrimSuffix(noTrailing, ";"))
	}
	if strings.Contains(noTrailing, ";") {
		return "", ErrMultiStatement
	}

	tokens := tokenizeSQL(noTrailing)
	if len(tokens) == 0 {
		return "", ErrEmptyQuery
	}

	first := strings.ToUpper(tokens[0])
	if first != "SELECT" && first != "WITH" && first != "EXPLAIN" {
		return "", fmt.Errorf("%w: got %s", ErrNotReadOnly, first)
	}
	if first == "EXPLAIN" && len(tokens) > 1 {
		second := strings.ToUpper(tokens[1])
		if second != "SELECT" && second != "WITH" && second != "QUERY" {
			return "", fmt.Errorf("%w: EXPLAIN only allowed for SELECT", ErrNotReadOnly)
		}
	}

	// Reject any write/DDL/admin keywords anywhere outside string literals and comments.
	forbidden := map[string]bool{
		"INSERT": true, "UPDATE": true, "DELETE": true, "DROP": true,
		"ALTER": true, "CREATE": true, "TRUNCATE": true, "REPLACE": true,
		"ATTACH": true, "DETACH": true, "PRAGMA": true, "VACUUM": true,
		"REINDEX": true, "GRANT": true, "REVOKE": true, "MERGE": true,
		"UPSERT": true, "CALL": true, "EXEC": true, "EXECUTE": true,
		"COPY": true, "LOAD": true, "INTO": false, // INTO checked below for SELECT INTO
		"LOCK": true, "UNLOCK": true, "SET": true, "BEGIN": true,
		"COMMIT": true, "ROLLBACK": true, "SAVEPOINT": true,
	}

	hasSelect := first == "SELECT"
	for i, tok := range tokens {
		upper := strings.ToUpper(tok)
		if upper == "SELECT" {
			hasSelect = true
		}
		if forbidden[upper] {
			return "", fmt.Errorf("%w: %s", ErrForbiddenSQL, upper)
		}
		// Reject SELECT ... INTO (creates table in Postgres/SQL)
		if upper == "INTO" && i > 0 {
			prev := strings.ToUpper(tokens[i-1])
			// Allow "INSERT INTO" already blocked; block "SELECT ... INTO"
			if prev != "CAST" {
				return "", fmt.Errorf("%w: INTO", ErrForbiddenSQL)
			}
		}
	}

	if !hasSelect {
		return "", ErrNotReadOnly
	}

	// Return original query without trailing semicolon so wrapping/execution is clean.
	orig := strings.TrimSpace(raw)
	orig = strings.TrimRight(orig, " \t\r\n;")
	return orig, nil
}

// ValidateMongo validates a MongoDB query operation and pipeline/filter JSON.
// Only "find" and "aggregate" are allowed, and $out / $merge stages are rejected.
func ValidateMongo(op string, payload string) error {
	opLower := strings.ToLower(strings.TrimSpace(op))
	if opLower != "find" && opLower != "aggregate" {
		return fmt.Errorf("%w: unsupported operation %q", ErrForbiddenMongo, op)
	}
	lower := strings.ToLower(payload)
	if strings.Contains(lower, "$out") || strings.Contains(lower, "$merge") {
		return fmt.Errorf("%w: $out and $merge are forbidden", ErrForbiddenMongo)
	}
	return nil
}

// WithTimeout returns a context bounded by QueryTimeout (10s) if the parent doesn't already have a shorter deadline.
func WithTimeout(ctx context.Context) (context.Context, context.CancelFunc) {
	if deadline, ok := ctx.Deadline(); ok {
		if time.Until(deadline) <= QueryTimeout {
			return context.WithCancel(ctx)
		}
	}
	return context.WithTimeout(ctx, QueryTimeout)
}

// stripCommentsAndStrings replaces SQL comments (-- ..., /* ... */) and quoted string literals
// with spaces so keyword & semicolon checks cannot be bypassed or false-triggered.
func stripCommentsAndStrings(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	n := len(s)
	i := 0
	for i < n {
		// Single-line comment --
		if i+1 < n && s[i] == '-' && s[i+1] == '-' {
			b.WriteByte(' ')
			i += 2
			for i < n && s[i] != '\n' {
				i++
			}
			continue
		}
		// Block comment /* ... */
		if i+1 < n && s[i] == '/' && s[i+1] == '*' {
			b.WriteByte(' ')
			i += 2
			for i+1 < n && !(s[i] == '*' && s[i+1] == '/') {
				i++
			}
			if i+1 < n {
				i += 2
			} else {
				i = n
			}
			continue
		}
		// Single-quoted string literal
		if s[i] == '\'' {
			b.WriteByte(' ')
			i++
			for i < n {
				if s[i] == '\'' {
					if i+1 < n && s[i+1] == '\'' {
						i += 2
						continue
					}
					i++
					break
				}
				i++
			}
			continue
		}
		// Double-quoted identifier
		if s[i] == '"' {
			b.WriteByte(' ')
			i++
			for i < n {
				if s[i] == '"' {
					if i+1 < n && s[i+1] == '"' {
						i += 2
						continue
					}
					i++
					break
				}
				i++
			}
			continue
		}
		b.WriteByte(s[i])
		i++
	}
	return b.String()
}

func tokenizeSQL(s string) []string {
	var tokens []string
	var cur strings.Builder
	flush := func() {
		if cur.Len() > 0 {
			tokens = append(tokens, cur.String())
			cur.Reset()
		}
	}
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' {
			cur.WriteRune(r)
		} else {
			flush()
		}
	}
	flush()
	return tokens
}
