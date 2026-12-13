package connectors

import (
	"strings"
	"testing"
)

func TestEnsureTLS_RemoteEnforcedAndInsecureFlag(t *testing.T) {
	// Remote Postgres without sslmode -> enforces verify-full
	pgRemote, warn := EnforceRemoteTLS("postgres", "postgres://user:pass@db.prod.com:5432/app", false)
	if warn != "" {
		t.Fatalf("unexpected warning for secure remote: %s", warn)
	}
	if !strings.Contains(pgRemote, "sslmode=verify-full") {
		t.Fatalf("expected sslmode=verify-full for remote postgres, got %q", pgRemote)
	}

	// Local Postgres -> untouched
	pgLocal, _ := EnforceRemoteTLS("postgres", "postgres://user:pass@127.0.0.1:5432/app", false)
	if strings.Contains(pgLocal, "verify-full") {
		t.Fatalf("did not expect verify-full forced on loopback postgres, got %q", pgLocal)
	}

	// Remote Postgres with insecureTLS=true -> explicit warning
	pgInsec, warn := EnforceRemoteTLS("postgres", "postgres://user:pass@db.prod.com:5432/app", true)
	if warn == "" || !strings.Contains(pgInsec, "sslmode=") {
		t.Fatalf("expected warning when insecureTLS=true, got dsn=%q warn=%q", pgInsec, warn)
	}

	// Remote MySQL without tls -> enforces tls=true
	myRemote, _ := EnforceRemoteTLS("mysql", "mysql://user:pass@db.prod.com:3306/app", false)
	if !strings.Contains(myRemote, "tls=true") {
		t.Fatalf("expected tls=true for remote mysql, got %q", myRemote)
	}

	// Remote MySQL with insecureTLS=true -> tls=skip-verify + warning
	myInsec, warn := EnforceRemoteTLS("mysql", "mysql://user:pass@db.prod.com:3306/app", true)
	if warn == "" || !strings.Contains(myInsec, "tls=skip-verify") {
		t.Fatalf("expected tls=skip-verify and warning, got dsn=%q warn=%q", myInsec, warn)
	}
}
