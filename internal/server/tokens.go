package server

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

var (
	ErrInvalidToken = errors.New("invalid or expired token")
	ErrOriginDenied = errors.New("origin not allowed for this token")
	ErrScopeDenied  = errors.New("token does not allow this operation or source")
	ErrRateLimited  = errors.New("rate limit exceeded")
)

type EmbedToken struct {
	ID        string    `json:"id"`
	Source    string    `json:"source"`
	ReadOnly  bool      `json:"read_only"`
	Origin    string    `json:"origin"`
	ExpiresAt time.Time `json:"expires_at"`
	CreatedAt time.Time `json:"created_at"`
	Revoked   bool      `json:"revoked"`
}

type TokenStore struct {
	mu      sync.Mutex
	dir     string
	secret  []byte
	tokens  map[string]EmbedToken
	windows map[string][]time.Time
}

func EmberDataDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(home, ".ember")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	return dir, nil
}

func NewTokenStore(dir string) (*TokenStore, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	ts := &TokenStore{
		dir:     dir,
		tokens:  make(map[string]EmbedToken),
		windows: make(map[string][]time.Time),
	}
	if err := ts.loadOrCreateSecret(); err != nil {
		return nil, err
	}
	_ = ts.loadTokens()
	return ts, nil
}

func (ts *TokenStore) loadOrCreateSecret() error {
	secPath := filepath.Join(ts.dir, "secret.key")
	b, err := os.ReadFile(secPath)
	if err == nil && len(b) >= 32 {
		ts.secret = b
		return nil
	}
	sec := make([]byte, 32)
	if _, err := rand.Read(sec); err != nil {
		return err
	}
	ts.secret = sec
	return os.WriteFile(secPath, sec, 0o600)
}

func (ts *TokenStore) tokensPath() string {
	return filepath.Join(ts.dir, "tokens.json")
}

func (ts *TokenStore) loadTokens() error {
	b, err := os.ReadFile(ts.tokensPath())
	if err != nil {
		return err
	}
	var list []EmbedToken
	if err := json.Unmarshal(b, &list); err != nil {
		return err
	}
	for _, t := range list {
		ts.tokens[t.ID] = t
	}
	return nil
}

func (ts *TokenStore) saveTokensLocked() error {
	list := make([]EmbedToken, 0, len(ts.tokens))
	for _, t := range ts.tokens {
		list = append(list, t)
	}
	b, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(ts.tokensPath(), b, 0o600)
}

func (ts *TokenStore) Create(source string, readOnly bool, origin string, ttl time.Duration) (string, EmbedToken, error) {
	ts.mu.Lock()
	defer ts.mu.Unlock()

	if origin == "" {
		origin = "*"
	}
	if ttl <= 0 {
		ttl = 30 * 24 * time.Hour
	}

	idBytes := make([]byte, 6)
	_, _ = rand.Read(idBytes)
	id := "tok_" + hex.EncodeToString(idBytes)

	tok := EmbedToken{
		ID:        id,
		Source:    source,
		ReadOnly:  readOnly,
		Origin:    origin,
		ExpiresAt: time.Now().UTC().Add(ttl),
		CreatedAt: time.Now().UTC(),
	}

	ts.tokens[id] = tok
	if err := ts.saveTokensLocked(); err != nil {
		return "", EmbedToken{}, err
	}

	payload, _ := json.Marshal(tok)
	p64 := base64.RawURLEncoding.EncodeToString(payload)
	sig := ts.sign(p64)
	return p64 + "." + sig, tok, nil
}

func (ts *TokenStore) List() []EmbedToken {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	out := make([]EmbedToken, 0, len(ts.tokens))
	for _, t := range ts.tokens {
		out = append(out, t)
	}
	return out
}

func (ts *TokenStore) Revoke(id string) error {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	t, ok := ts.tokens[id]
	if !ok {
		return fmt.Errorf("token %q not found", id)
	}
	t.Revoked = true
	ts.tokens[id] = t
	return ts.saveTokensLocked()
}

func (ts *TokenStore) Validate(rawToken, reqOrigin, source string, needsWrite bool) (*EmbedToken, error) {
	parts := strings.Split(rawToken, ".")
	if len(parts) != 2 {
		return nil, ErrInvalidToken
	}
	if !hmac.Equal([]byte(ts.sign(parts[0])), []byte(parts[1])) {
		return nil, ErrInvalidToken
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return nil, ErrInvalidToken
	}
	var tok EmbedToken
	if err := json.Unmarshal(payload, &tok); err != nil {
		return nil, ErrInvalidToken
	}

	ts.mu.Lock()
	defer ts.mu.Unlock()
	if stored, ok := ts.tokens[tok.ID]; ok && stored.Revoked {
		return nil, ErrInvalidToken
	}
	if time.Now().UTC().After(tok.ExpiresAt) {
		return nil, ErrInvalidToken
	}
	if tok.Origin != "*" && reqOrigin != "" && !strings.EqualFold(tok.Origin, reqOrigin) {
		return nil, ErrOriginDenied
	}
	if source != "" && tok.Source != "" && tok.Source != "*" && tok.Source != source {
		return nil, ErrScopeDenied
	}
	if needsWrite && tok.ReadOnly {
		return nil, ErrScopeDenied
	}

	// Rate limit: 60 requests / minute per token
	now := time.Now()
	cutoff := now.Add(-1 * time.Minute)
	hist := ts.windows[tok.ID]
	var kept []time.Time
	for _, t := range hist {
		if t.After(cutoff) {
			kept = append(kept, t)
		}
	}
	if len(kept) >= 60 {
		ts.windows[tok.ID] = kept
		return nil, ErrRateLimited
	}
	ts.windows[tok.ID] = append(kept, now)

	return &tok, nil
}

func (ts *TokenStore) sign(data string) string {
	mac := hmac.New(sha256.New, ts.secret)
	mac.Write([]byte(data))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}
