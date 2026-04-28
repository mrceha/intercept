// Package store provides thread-safe in-memory storage for intercepted
// HTTP request/response pairs with search, filtering, and SSE streaming.
package store

import (
	"strings"
	"sync"
	"time"
)

// Entry represents a single intercepted request/response pair.
type Entry struct {
	ID         int               `json:"id"`
	Method     string            `json:"method"`
	URL        string            `json:"url"`
	Host       string            `json:"host"`
	Protocol   string            `json:"protocol"`
	ReqHeaders map[string]string `json:"req_headers"`
	StatusCode int               `json:"status_code"`
	ResHeaders map[string]string `json:"res_headers"`
	ResBody    string            `json:"res_body"`
	ResSize    int               `json:"res_size"`
	Timestamp  time.Time         `json:"timestamp"`
}

// Store is a bounded, thread-safe ring buffer of intercepted entries.
type Store struct {
	mu       sync.RWMutex
	entries  []Entry
	maxSize  int
	nextID   int
	subs     []chan Entry // SSE subscribers
	subsMu   sync.Mutex
}

// New creates a store that retains up to maxSize entries.
func New(maxSize int) *Store {
	return &Store{
		entries: make([]Entry, 0, maxSize),
		maxSize: maxSize,
		nextID:  1,
	}
}

// Add records a new entry and notifies all subscribers.
func (s *Store) Add(e Entry) {
	s.mu.Lock()
	e.ID = s.nextID
	s.nextID++

	if len(s.entries) >= s.maxSize {
		// Drop oldest 10% to avoid constant shifting
		drop := s.maxSize / 10
		if drop < 1 {
			drop = 1
		}
		s.entries = s.entries[drop:]
	}
	s.entries = append(s.entries, e)
	s.mu.Unlock()

	// Notify SSE subscribers (non-blocking)
	s.subsMu.Lock()
	for _, ch := range s.subs {
		select {
		case ch <- e:
		default:
			// Slow subscriber, skip
		}
	}
	s.subsMu.Unlock()
}

// All returns all stored entries.
func (s *Store) All() []Entry {
	s.mu.RLock()
	defer s.mu.RUnlock()
	result := make([]Entry, len(s.entries))
	copy(result, s.entries)
	return result
}

// Get returns a single entry by ID.
func (s *Store) Get(id int) (Entry, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, e := range s.entries {
		if e.ID == id {
			return e, true
		}
	}
	return Entry{}, false
}

// Search returns entries matching the query string against URL, method, or host.
func (s *Store) Search(query string) []Entry {
	s.mu.RLock()
	defer s.mu.RUnlock()
	query = strings.ToLower(query)
	var results []Entry
	for _, e := range s.entries {
		if strings.Contains(strings.ToLower(e.URL), query) ||
			strings.Contains(strings.ToLower(e.Host), query) ||
			strings.Contains(strings.ToLower(e.Method), query) {
			results = append(results, e)
		}
	}
	return results
}

// Filter returns entries matching the given method and/or status code.
func (s *Store) Filter(method string, statusCode int) []Entry {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var results []Entry
	for _, e := range s.entries {
		if method != "" && !strings.EqualFold(e.Method, method) {
			continue
		}
		if statusCode > 0 && e.StatusCode != statusCode {
			continue
		}
		results = append(results, e)
	}
	return results
}

// Clear removes all stored entries.
func (s *Store) Clear() {
	s.mu.Lock()
	s.entries = s.entries[:0]
	s.mu.Unlock()
}

// Count returns the number of stored entries.
func (s *Store) Count() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.entries)
}

// Subscribe returns a channel that receives new entries in real-time.
func (s *Store) Subscribe() chan Entry {
	ch := make(chan Entry, 64)
	s.subsMu.Lock()
	s.subs = append(s.subs, ch)
	s.subsMu.Unlock()
	return ch
}

// Unsubscribe removes a subscriber channel.
func (s *Store) Unsubscribe(ch chan Entry) {
	s.subsMu.Lock()
	defer s.subsMu.Unlock()
	for i, sub := range s.subs {
		if sub == ch {
			s.subs = append(s.subs[:i], s.subs[i+1:]...)
			close(ch)
			return
		}
	}
}
