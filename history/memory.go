package history

import (
	"fmt"
	"sync"

	"less-router/core"
)

// Memory is a deterministic in-memory History for tests. Push truncates the
// forward stack like a browser; Go clamps at both ends. Only the most recent
// change is retained, which is what a frame-time poll needs.
type Memory struct {
	mu      sync.Mutex
	entries []core.Location
	index   int
	pending *Change
	limit   int
}

// NewMemory creates a history whose single entry is initial. A positive
// limit caps the number of retained entries (0 means unlimited).
func NewMemory(initial core.Location, limit ...int) *Memory {
	cap := 0
	if len(limit) > 0 {
		cap = limit[0]
	}
	return &Memory{entries: []core.Location{initial}, index: 0, limit: cap}
}

// NewMemoryFrom parses raw strings into an in-memory history.
func NewMemoryFrom(raw ...string) (*Memory, error) {
	if len(raw) == 0 {
		raw = []string{"/"}
	}
	entries := make([]core.Location, 0, len(raw))
	for _, r := range raw {
		loc, err := core.ParseLocation(r)
		if err != nil {
			return nil, fmt.Errorf("history: parse %q: %w", r, err)
		}
		entries = append(entries, loc)
	}
	return &Memory{entries: entries, index: len(entries) - 1}, nil
}

// Current returns the current entry.
func (m *Memory) Current() core.Location {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.entries[m.index]
}

// Push appends a new entry, discarding any forward entries.
func (m *Memory) Push(loc core.Location) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	prefix := m.entries[:m.index+1]
	if m.limit > 0 && len(prefix) >= m.limit {
		// Keep the most recent limit-1 entries before appending.
		start := len(prefix) - (m.limit - 1)
		if start < 0 {
			start = 0
		}
		keep := append([]core.Location{}, prefix[start:]...)
		m.entries = append(keep, loc)
	} else {
		m.entries = append(prefix, loc)
	}
	m.index = len(m.entries) - 1
	m.pending = &Change{Kind: ChangePush, Location: loc}
	return nil
}

// Replace overwrites the current entry.
func (m *Memory) Replace(loc core.Location) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.entries[m.index] = loc
	m.pending = &Change{Kind: ChangeReplace, Location: loc}
	return nil
}

// Go moves relative to the current entry, clamping at either end.
func (m *Memory) Go(delta int) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	next := m.index + delta
	if next < 0 {
		next = 0
	}
	if next >= len(m.entries) {
		next = len(m.entries) - 1
	}
	m.index = next
	kind := ChangeGo
	if delta == -1 {
		kind = ChangeBack
	} else if delta == 1 {
		kind = ChangeForward
	}
	m.pending = &Change{Kind: kind, Location: m.entries[m.index], Delta: delta}
	return nil
}

// Back moves one entry toward the start.
func (m *Memory) Back() error { return m.Go(-1) }

// Forward moves one entry toward the end.
func (m *Memory) Forward() error { return m.Go(1) }

// TakeChange returns and clears the pending frame-time change.
func (m *Memory) TakeChange() (Change, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.pending == nil {
		return Change{}, false
	}
	c := *m.pending
	m.pending = nil
	return c, true
}

// Entries returns a copy of the whole entry list.
func (m *Memory) Entries() []core.Location {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]core.Location, len(m.entries))
	copy(out, m.entries)
	return out
}

// Index returns the current entry index.
func (m *Memory) Index() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.index
}

// Len returns the number of retained entries.
func (m *Memory) Len() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.entries)
}

var _ History = (*Memory)(nil)
