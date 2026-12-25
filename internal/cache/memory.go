package cache

import (
	"container/list"
	"sync"
)

// Memory keeps small things which are used often, up to a number of bytes.
// What wasn't used for longest goes first.
type Memory[T any] struct {
	mu          sync.Mutex
	limit, size int64
	order       *list.List // of *item[T], the newest in front
	items       map[string]*list.Element
}

type item[T any] struct {
	key   string
	value T
	size  int64
}

// NewMemory makes an empty one which holds up to limit bytes.
func NewMemory[T any](limit int64) *Memory[T] {
	return &Memory[T]{limit: limit, order: list.New(), items: map[string]*list.Element{}}
}

// Get returns a value and marks it as just used.
func (m *Memory[T]) Get(key string) (value T, ok bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	e, ok := m.items[key]
	if !ok {
		return value, false
	}
	m.order.MoveToFront(e)
	return e.Value.(*item[T]).value, true
}

// Put keeps a value of size bytes, unless it would take more than a quarter of
// the space.
func (m *Memory[T]) Put(key string, value T, size int64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if e, ok := m.items[key]; ok {
		m.remove(e)
	}
	if size > m.limit/4 {
		return
	}
	m.items[key] = m.order.PushFront(&item[T]{key, value, size})
	m.size += size
	m.trim()
}

// Size returns the bytes in use.
func (m *Memory[T]) Size() int64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.size
}

// SetLimit changes the size. 0 turns it off.
func (m *Memory[T]) SetLimit(limit int64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.limit = limit
	m.trim()
}

// Clear forgets everything.
func (m *Memory[T]) Clear() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.order.Init()
	clear(m.items)
	m.size = 0
}

func (m *Memory[T]) trim() {
	for m.size > m.limit {
		m.remove(m.order.Back())
	}
}

func (m *Memory[T]) remove(e *list.Element) {
	it := m.order.Remove(e).(*item[T])
	delete(m.items, it.key)
	m.size -= it.size
}
