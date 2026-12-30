package logs

import (
	"sync"
	"sync/atomic"
	"time"
)

type Entry struct {
	ID         int64  `json:"id"`
	Timestamp  string `json:"timestamp"`
	Connection string `json:"connection"`
	Tool       string `json:"tool"`
	ElapsedMs  int64  `json:"elapsedMs"`
	Success    bool   `json:"success"`
	Summary    string `json:"summary"`
}

type Ring struct {
	mu       sync.RWMutex
	cap      int
	items    []Entry
	listeners []func(Entry)
	seq      atomic.Int64
}

func NewRing(capacity int) *Ring {
	if capacity <= 0 {
		capacity = 200
	}
	return &Ring{
		cap:   capacity,
		items: make([]Entry, 0, capacity),
	}
}

func (r *Ring) OnAdd(fn func(Entry)) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.listeners = append(r.listeners, fn)
}

func (r *Ring) Add(e Entry) {
	if e.ID == 0 {
		e.ID = r.seq.Add(1)
	}
	if e.Timestamp == "" {
		e.Timestamp = time.Now().Format("15:04:05")
	}

	r.mu.Lock()
	r.items = append(r.items, e)
	if len(r.items) > r.cap {
		r.items = append([]Entry(nil), r.items[len(r.items)-r.cap:]...)
	}
	ls := make([]func(Entry), len(r.listeners))
	copy(ls, r.listeners)
	r.mu.Unlock()

	for _, fn := range ls {
		fn(e)
	}
}

// List returns entries in reverse-chronological order (newest first).
func (r *Ring) List() []Entry {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]Entry, len(r.items))
	for i := range r.items {
		out[i] = r.items[len(r.items)-1-i]
	}
	return out
}

func (r *Ring) Clear() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.items = r.items[:0]
}
