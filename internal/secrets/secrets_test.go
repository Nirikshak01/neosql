package secrets

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRedactDSN(t *testing.T) {
	cases := []struct {
		in   string
		want string
		leak string
	}{
		{"postgres://admin:s3cr3tPass@db.prod.com:5432/app", "postgres://admin:***@db.prod.com:5432/app", "s3cr3tPass"},
		{"mysql://root:myPass123@10.0.0.5:3306/shop", "mysql://root:***@10.0.0.5:3306/shop", "myPass123"},
		{"mongodb+srv://user:p4ssw0rd@cluster0.xyz.mongodb.net/db", "mongodb+srv://user:***@cluster0.xyz.mongodb.net/db", "p4ssw0rd"},
		{"failed connecting to postgres://u:topsecret@host:5432/db", "failed connecting to postgres://u:***@host:5432/db", "topsecret"},
		{"Bearer sk-th-abcdef1234567890", "Bearer ***", "abcdef1234567890"},
	}
	for _, tc := range cases {
		got := RedactSecrets(tc.in)
		if strings.Contains(got, tc.leak) {
			t.Fatalf("RedactSecrets(%q) leaked %q -> %q", tc.in, tc.leak, got)
		}
		if got != tc.want {
			t.Fatalf("RedactSecrets(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestAESGCM_RoundTripAndWrongPassphrase(t *testing.T) {
	dsn := "postgres://admin:supersecret@db.example.com:5432/prod"
	enc, err := EncryptAESGCM(dsn, "correct-horse-battery")
	if err != nil {
		t.Fatalf("EncryptAESGCM: %v", err)
	}
	if strings.Contains(enc.Ciphertext, "supersecret") {
		t.Fatal("ciphertext must not contain plaintext password")
	}

	got, err := DecryptAESGCM(enc, "correct-horse-battery")
	if err != nil {
		t.Fatalf("DecryptAESGCM: %v", err)
	}
	if got != dsn {
		t.Fatalf("DecryptAESGCM = %q, want %q", got, dsn)
	}

	if _, err := DecryptAESGCM(enc, "wrong-passphrase"); err == nil {
		t.Fatal("expected DecryptAESGCM with wrong passphrase to fail")
	}

	// Verify SavedSource on disk never contains plaintext password
	path := filepath.Join(t.TempDir(), "sources.json")
	rec := SavedSource{
		Name:        "prod",
		DSNRedacted: RedactSecrets(dsn),
		Storage:     StorageAESGCM,
		Encrypted:   &enc,
	}
	if err := WriteSavedSources(path, []SavedSource{rec}); err != nil {
		t.Fatalf("WriteSavedSources: %v", err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "supersecret") {
		t.Fatalf("sources.json leaked plaintext password:\n%s", string(raw))
	}
}
