// Package store keeps the deliveries the WaaS UI shows: one Record per
// service delivered, as waas deliver sent it, with who wrote it.
package store

import (
	"context"
	"sort"
	"sync"
	"time"

	"github.com/rollwright/waas/internal/metrics"
)

// Record is one delivery as stored.
type Record struct {
	ID int64 `json:"id"`
	metrics.Delivery
	// At is when it was delivered: the Delivery's Timestamp, or when it
	// was received when that is missing.
	At time.Time `json:"at"`
	// WrittenBy is who recorded it: key:<name> for an API key, or
	// <issuer>:<repository> for an OIDC token.
	WrittenBy string `json:"written_by"`
}

// Filter narrows a List. Empty fields match everything.
type Filter struct {
	Environment, Service, Status string
	// Since is the earliest At; zero is no bound.
	Since time.Time
	// Limit is the most records returned, newest first; 0 is no limit.
	Limit int
	// Offset is how many of the newest are skipped first: a page's start.
	Offset int
}

// Match reports whether r passes f, ignoring Limit and Offset.
func (f Filter) Match(r Record) bool {
	return (f.Environment == "" || r.Environment == f.Environment) &&
		(f.Service == "" || r.Service == f.Service) &&
		(f.Status == "" || r.Status == f.Status) &&
		(f.Since.IsZero() || !r.At.Before(f.Since))
}

// Store keeps Records.
type Store interface {
	// Add stores r and returns it with its ID.
	Add(ctx context.Context, r Record) (Record, error)
	// List is the records f matches, newest first.
	List(ctx context.Context, f Filter) ([]Record, error)
	// Current is each environment's latest successful delivery of each
	// service: what it runs now, as far as WaaS knows.
	Current(ctx context.Context) ([]Record, error)
	// Ping reports whether the store can be reached.
	Ping(ctx context.Context) error
}

var (
	_ Store = (*Memory)(nil)
	_ Store = (*Postgres)(nil)
)

// Memory is a Store in memory, for tests and trying the UI out.
type Memory struct {
	mu      sync.Mutex
	records []Record
}

func (m *Memory) Add(_ context.Context, r Record) (Record, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	r.ID = int64(len(m.records) + 1)
	m.records = append(m.records, r)
	return r, nil
}

func (m *Memory) List(_ context.Context, f Filter) ([]Record, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Record
	for _, r := range m.records {
		if f.Match(r) {
			out = append(out, r)
		}
	}
	newestFirst(out)
	out = out[min(f.Offset, len(out)):]
	if f.Limit > 0 && len(out) > f.Limit {
		out = out[:f.Limit]
	}
	return out, nil
}

func (m *Memory) Current(ctx context.Context) ([]Record, error) {
	all, _ := m.List(ctx, Filter{Status: "success"})
	seen := map[[2]string]bool{}
	var out []Record
	for _, r := range all {
		k := [2]string{r.Environment, r.Service}
		if !seen[k] {
			seen[k] = true
			out = append(out, r)
		}
	}
	byPlace(out)
	return out, nil
}

func (m *Memory) Ping(context.Context) error { return nil }

// newestFirst sorts records by At, newest first; ties by ID, highest first.
func newestFirst(rs []Record) {
	sort.SliceStable(rs, func(i, j int) bool {
		if !rs[i].At.Equal(rs[j].At) {
			return rs[i].At.After(rs[j].At)
		}
		return rs[i].ID > rs[j].ID
	})
}

// byPlace sorts records by environment, then service.
func byPlace(rs []Record) {
	sort.SliceStable(rs, func(i, j int) bool {
		if rs[i].Environment != rs[j].Environment {
			return rs[i].Environment < rs[j].Environment
		}
		return rs[i].Service < rs[j].Service
	})
}
