package server

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"
)

type PinnedView struct {
	ID        string    `json:"id"`
	Title     string    `json:"title"`
	Source    string    `json:"source"`
	Prompt    string    `json:"prompt"`
	Code      string    `json:"code"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

type ViewStore struct {
	mu  sync.Mutex
	dir string
}

func NewViewStore(baseDir string) (*ViewStore, error) {
	vDir := filepath.Join(baseDir, "views")
	if err := os.MkdirAll(vDir, 0o700); err != nil {
		return nil, err
	}
	return &ViewStore{dir: vDir}, nil
}

func (vs *ViewStore) List() ([]PinnedView, error) {
	vs.mu.Lock()
	defer vs.mu.Unlock()

	entries, err := os.ReadDir(vs.dir)
	if err != nil {
		return nil, err
	}
	views := make([]PinnedView, 0)
	for _, e := range entries {
		if e.IsDir() || filepath.Ext(e.Name()) != ".json" {
			continue
		}
		b, err := os.ReadFile(filepath.Join(vs.dir, e.Name()))
		if err != nil {
			continue
		}
		var v PinnedView
		if err := json.Unmarshal(b, &v); err == nil {
			views = append(views, v)
		}
	}
	sort.Slice(views, func(i, j int) bool {
		return views[i].UpdatedAt.After(views[j].UpdatedAt)
	})
	return views, nil
}

func (vs *ViewStore) Save(v PinnedView) (PinnedView, error) {
	vs.mu.Lock()
	defer vs.mu.Unlock()

	now := time.Now().UTC()
	if v.ID == "" {
		b := make([]byte, 6)
		_, _ = rand.Read(b)
		v.ID = "view_" + hex.EncodeToString(b)
		v.CreatedAt = now
	}
	if v.CreatedAt.IsZero() {
		v.CreatedAt = now
	}
	v.UpdatedAt = now

	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return PinnedView{}, err
	}
	if err := os.WriteFile(filepath.Join(vs.dir, v.ID+".json"), b, 0o600); err != nil {
		return PinnedView{}, err
	}
	return v, nil
}

func (vs *ViewStore) Delete(id string) error {
	vs.mu.Lock()
	defer vs.mu.Unlock()
	clean := filepath.Base(id)
	return os.Remove(filepath.Join(vs.dir, clean+".json"))
}
