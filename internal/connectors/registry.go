package connectors

import (
	"errors"
	"fmt"
	"sync"
	"time"
)

var ErrSourceNotFound = errors.New("data source not found")

// Registry manages all connected data sources.
type Registry struct {
	mu      sync.RWMutex
	sources map[string]Connector
	order   []string
}

func NewRegistry() *Registry {
	return &Registry{
		sources: make(map[string]Connector),
	}
}

func (r *Registry) Add(c Connector) {
	r.mu.Lock()
	defer r.mu.Unlock()
	name := c.Name()
	if _, exists := r.sources[name]; !exists {
		r.order = append(r.order, name)
	}
	r.sources[name] = c
}

func (r *Registry) Get(name string) (Connector, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	c, ok := r.sources[name]
	if !ok {
		return nil, fmt.Errorf("%w: %s", ErrSourceNotFound, name)
	}
	return c, nil
}

type SourceSummary struct {
	Name     string `json:"name"`
	Engine   string `json:"engine"`
	ReadOnly bool   `json:"read_only"`
}

func (r *Registry) List() []SourceSummary {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]SourceSummary, 0, len(r.order))
	for _, name := range r.order {
		c := r.sources[name]
		out = append(out, SourceSummary{
			Name:     c.Name(),
			Engine:   c.Engine(),
			ReadOnly: c.ReadOnly(),
		})
	}
	return out
}

func (r *Registry) CloseAll() {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, c := range r.sources {
		_ = c.Close()
	}
}

// PendingProposal holds a proposed change awaiting human Apply click.
type PendingProposal struct {
	ChangeID  string         `json:"change_id"`
	Source    string         `json:"source"`
	Preview   *PreviewResult `json:"preview"`
	CreatedAt time.Time      `json:"created_at"`
	Applied   bool           `json:"applied,omitempty"`
	AppliedAt time.Time      `json:"applied_at,omitempty"`
}

// ProposalStore stores proposed changes in memory until applied or expired.
type ProposalStore struct {
	mu    sync.Mutex
	items map[string]PendingProposal
	ttl   time.Duration
}

func NewProposalStore() *ProposalStore {
	return NewProposalStoreWithTTL(15 * time.Minute)
}

func NewProposalStoreWithTTL(ttl time.Duration) *ProposalStore {
	return &ProposalStore{
		items: make(map[string]PendingProposal),
		ttl:   ttl,
	}
}

func (p *ProposalStore) Put(source string, preview *PreviewResult) PendingProposal {
	p.mu.Lock()
	defer p.mu.Unlock()
	id := "chg_" + randomHex(8)
	prop := PendingProposal{
		ChangeID:  id,
		Source:    source,
		Preview:   preview,
		CreatedAt: time.Now().UTC(),
	}
	p.items[id] = prop
	return prop
}

func (p *ProposalStore) Get(id string) (PendingProposal, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	prop, ok := p.items[id]
	if !ok {
		return PendingProposal{}, false
	}
	if p.ttl > 0 && !prop.Applied && time.Since(prop.CreatedAt) > p.ttl {
		delete(p.items, id)
		return PendingProposal{}, false
	}
	return prop, true
}

// MarkApplied atomically marks a pending proposal as applied, refusing duplicates or expired entries.
func (p *ProposalStore) MarkApplied(id string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	prop, ok := p.items[id]
	if !ok {
		return fmt.Errorf("proposal %s not found or expired", id)
	}
	if p.ttl > 0 && !prop.Applied && time.Since(prop.CreatedAt) > p.ttl {
		delete(p.items, id)
		return fmt.Errorf("proposal %s expired", id)
	}
	if prop.Applied {
		return fmt.Errorf("proposal %s already applied", id)
	}
	prop.Applied = true
	prop.AppliedAt = time.Now().UTC()
	p.items[id] = prop
	return nil
}

func (p *ProposalStore) Delete(id string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	delete(p.items, id)
}
