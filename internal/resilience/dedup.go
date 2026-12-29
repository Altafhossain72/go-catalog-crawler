package resilience

import (
	"container/list"
	"sync"
)

// BoundedSet is a thread-safe LRU-evicted deduplication set.
// Under massive crawl scale (millions of URLs), memory remains strictly O(maxSize)
// instead of growing unbounded like a plain map[string]struct{}.
type BoundedSet struct {
	mu      sync.Mutex
	maxSize int
	items   map[string]*list.Element
	order   *list.List
}

// NewBoundedSet returns a deduplication set capped at maxSize entries.
func NewBoundedSet(maxSize int) *BoundedSet {
	if maxSize <= 0 {
		maxSize = 10000
	}
	return &BoundedSet{
		maxSize: maxSize,
		items:   make(map[string]*list.Element, min(maxSize, 1024)),
		order:   list.New(),
	}
}

// Add inserts key and returns true if it was newly added, false if already seen.
func (s *BoundedSet) Add(key string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	if elem, exists := s.items[key]; exists {
		s.order.MoveToFront(elem)
		return false
	}

	elem := s.order.PushFront(key)
	s.items[key] = elem

	if s.order.Len() > s.maxSize {
		oldest := s.order.Back()
		if oldest != nil {
			s.order.Remove(oldest)
			delete(s.items, oldest.Value.(string))
		}
	}
	return true
}

// Len returns current tracked entry count.
func (s *BoundedSet) Len() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.items)
}
