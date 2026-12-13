package secrets

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/zalando/go-keyring"
	"golang.org/x/crypto/argon2"
)

const keyringService = "neosql"

type StorageKind string

const (
	StorageKeyring StorageKind = "keyring"
	StorageAESGCM  StorageKind = "aes-256-gcm"
)

// EncryptedBlob stores an Argon2id + AES-256-GCM encrypted DSN.
type EncryptedBlob struct {
	Salt       string `json:"salt"`
	Nonce      string `json:"nonce"`
	Ciphertext string `json:"ciphertext"`
}

// SavedSource stores connection metadata without plaintext passwords.
type SavedSource struct {
	Name        string         `json:"name"`
	DSNRedacted string         `json:"dsn_redacted"`
	Storage     StorageKind    `json:"storage"`
	Encrypted   *EncryptedBlob `json:"encrypted,omitempty"`
	ReadOnly    bool           `json:"read_only"`
}

var (
	reDSNPass = regexp.MustCompile(`((?:postgres|postgresql|mysql|mongodb|mongodb\+srv)://[^:\s/@]+:)([^@\s]+)(@)`)
	reAPIKey  = regexp.MustCompile(`\bsk-(?:th-)?[A-Za-z0-9_-]{8,}\b`)
	reKVPass  = regexp.MustCompile(`(?i)(password|passwd|pwd)=([^\s;&]+)`)
)

// RedactSecrets masks DSN passwords, KV passwords, and API keys in logs, errors, and LLM payloads.
func RedactSecrets(s string) string {
	s = reDSNPass.ReplaceAllString(s, `${1}***${3}`)
	s = reAPIKey.ReplaceAllString(s, `***`)
	s = reKVPass.ReplaceAllString(s, `${1}=***`)
	return s
}

func deriveKey(passphrase string, salt []byte) []byte {
	return argon2.IDKey([]byte(passphrase), salt, 3, 64*1024, 2, 32)
}

// EncryptAESGCM encrypts plaintext using Argon2id key derivation and AES-256-GCM.
func EncryptAESGCM(plaintext, passphrase string) (EncryptedBlob, error) {
	if passphrase == "" {
		return EncryptedBlob{}, errors.New("passphrase is required for AES-256-GCM encryption")
	}
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return EncryptedBlob{}, err
	}
	key := deriveKey(passphrase, salt)
	block, err := aes.NewCipher(key)
	if err != nil {
		return EncryptedBlob{}, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return EncryptedBlob{}, err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return EncryptedBlob{}, err
	}
	ct := gcm.Seal(nil, nonce, []byte(plaintext), nil)
	return EncryptedBlob{
		Salt:       base64.StdEncoding.EncodeToString(salt),
		Nonce:      base64.StdEncoding.EncodeToString(nonce),
		Ciphertext: base64.StdEncoding.EncodeToString(ct),
	}, nil
}

// DecryptAESGCM decrypts an EncryptedBlob using Argon2id + AES-256-GCM.
func DecryptAESGCM(blob EncryptedBlob, passphrase string) (string, error) {
	if passphrase == "" {
		return "", errors.New("passphrase is required to decrypt connection")
	}
	salt, err := base64.StdEncoding.DecodeString(blob.Salt)
	if err != nil {
		return "", fmt.Errorf("decode salt: %w", err)
	}
	nonce, err := base64.StdEncoding.DecodeString(blob.Nonce)
	if err != nil {
		return "", fmt.Errorf("decode nonce: %w", err)
	}
	ct, err := base64.StdEncoding.DecodeString(blob.Ciphertext)
	if err != nil {
		return "", fmt.Errorf("decode ciphertext: %w", err)
	}
	key := deriveKey(passphrase, salt)
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	pt, err := gcm.Open(nil, nonce, ct, nil)
	if err != nil {
		return "", errors.New("decryption failed (wrong passphrase or corrupted data)")
	}
	return string(pt), nil
}

// StoreSourceDSN stores the raw DSN in the OS keyring, falling back to AES-256-GCM when no keyring is available.
func StoreSourceDSN(name, dsn string, readOnly bool, passphraseFn func() (string, error)) (SavedSource, error) {
	redacted := RedactSecrets(dsn)
	if !HasPassword(dsn) {
		// Local SQLite/CSV path without credentials: still store in keyring or encrypted if needed,
		// or store directly in keyring when available.
		if err := keyring.Set(keyringService, name, dsn); err == nil {
			return SavedSource{Name: name, DSNRedacted: redacted, Storage: StorageKeyring, ReadOnly: readOnly}, nil
		}
	}
	if err := keyring.Set(keyringService, name, dsn); err == nil {
		return SavedSource{Name: name, DSNRedacted: redacted, Storage: StorageKeyring, ReadOnly: readOnly}, nil
	}

	pass := os.Getenv("NEOSQL_PASSPHRASE")
	if pass == "" && passphraseFn != nil {
		var err error
		pass, err = passphraseFn()
		if err != nil {
			return SavedSource{}, err
		}
	}
	if pass == "" {
		return SavedSource{}, errors.New("OS keyring unavailable; set NEOSQL_PASSPHRASE or enter a passphrase to encrypt DSN with AES-256-GCM")
	}
	enc, err := EncryptAESGCM(dsn, pass)
	if err != nil {
		return SavedSource{}, err
	}
	return SavedSource{
		Name:        name,
		DSNRedacted: redacted,
		Storage:     StorageAESGCM,
		Encrypted:   &enc,
		ReadOnly:    readOnly,
	}, nil
}

// ResolveSourceDSN retrieves the raw DSN from OS keyring or decrypts it from AES-256-GCM.
func ResolveSourceDSN(s SavedSource, passphraseFn func() (string, error)) (string, error) {
	switch s.Storage {
	case StorageKeyring:
		val, err := keyring.Get(keyringService, s.Name)
		if err != nil {
			return "", fmt.Errorf("keyring get %q: %w", s.Name, err)
		}
		return val, nil
	case StorageAESGCM:
		if s.Encrypted == nil {
			return "", fmt.Errorf("missing encrypted payload for %q", s.Name)
		}
		pass := os.Getenv("NEOSQL_PASSPHRASE")
		if pass == "" && passphraseFn != nil {
			var err error
			pass, err = passphraseFn()
			if err != nil {
				return "", err
			}
		}
		return DecryptAESGCM(*s.Encrypted, pass)
	default:
		return "", fmt.Errorf("unsupported secret storage %q for %q", s.Storage, s.Name)
	}
}

func HasPassword(dsn string) bool {
	if u, err := url.Parse(dsn); err == nil && u.User != nil {
		if _, ok := u.User.Password(); ok {
			return true
		}
	}
	return strings.Contains(strings.ToLower(dsn), "password=")
}

func ReadSavedSources(path string) ([]SavedSource, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var out []SavedSource
	err = json.Unmarshal(b, &out)
	return out, err
}

func WriteSavedSources(path string, list []SavedSource) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, b, 0o600)
}

// NormalizeBaseURLHost returns a normalized scheme://host identifier for scoping API keys per host.
func NormalizeBaseURLHost(baseURL string) string {
	trimmed := strings.TrimSpace(strings.ToLower(baseURL))
	if trimmed == "" {
		return ""
	}
	if u, err := url.Parse(trimmed); err == nil && u.Host != "" {
		return u.Scheme + "://" + u.Host
	}
	return strings.TrimRight(trimmed, "/")
}

// StoreAPIKey stores an API key in the OS keyring scoped to the BaseURL host, falling back to AES-256-GCM.
func StoreAPIKey(baseURL, apiKey string, passphraseFn func() (string, error)) (StorageKind, *EncryptedBlob, error) {
	host := NormalizeBaseURLHost(baseURL)
	if host == "" {
		return "", nil, errors.New("base URL is required to store API key")
	}
	if apiKey == "" {
		return "", nil, nil
	}
	account := "api_key:" + host
	if err := keyring.Set(keyringService, account, apiKey); err == nil {
		return StorageKeyring, nil, nil
	}

	pass := os.Getenv("NEOSQL_PASSPHRASE")
	if pass == "" && passphraseFn != nil {
		var err error
		pass, err = passphraseFn()
		if err != nil {
			return "", nil, err
		}
	}
	if pass == "" {
		return "", nil, errors.New("OS keyring unavailable; set NEOSQL_PASSPHRASE to encrypt API key with AES-256-GCM")
	}
	enc, err := EncryptAESGCM(apiKey, pass)
	if err != nil {
		return "", nil, err
	}
	return StorageAESGCM, &enc, nil
}

// ResolveAPIKey retrieves the API key ONLY for the matching normalized BaseURL host.
func ResolveAPIKey(baseURL, savedHost string, storage StorageKind, enc *EncryptedBlob, passphraseFn func() (string, error)) (string, error) {
	host := NormalizeBaseURLHost(baseURL)
	if host == "" || savedHost == "" || host != savedHost {
		return "", nil
	}
	switch storage {
	case StorageKeyring:
		val, err := keyring.Get(keyringService, "api_key:"+host)
		if err != nil {
			return "", fmt.Errorf("keyring get api_key:%s: %w", host, err)
		}
		return val, nil
	case StorageAESGCM:
		if enc == nil {
			return "", errors.New("missing encrypted API key payload")
		}
		pass := os.Getenv("NEOSQL_PASSPHRASE")
		if pass == "" && passphraseFn != nil {
			var err error
			pass, err = passphraseFn()
			if err != nil {
				return "", err
			}
		}
		return DecryptAESGCM(*enc, pass)
	default:
		return "", nil
	}
}

// MaskAPIKey returns a masked representation of an API key for UI display.
func MaskAPIKey(key string) string {
	if key == "" {
		return ""
	}
	if len(key) <= 8 {
		return "••••••••"
	}
	return key[:4] + "••••" + key[len(key)-4:]
}
