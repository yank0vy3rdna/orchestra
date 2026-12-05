package agent

import (
	"sync"

	"github.com/yank0vy3rdna/orchestra/internal/store"
)

// Hub fans out session events and session-list changes to subscribers
// (websocket clients).
type Hub struct {
	mu     sync.Mutex
	subs   map[int64]map[chan *store.Event]struct{}
	global map[chan *store.Session]struct{}
}

func NewHub() *Hub {
	return &Hub{subs: map[int64]map[chan *store.Event]struct{}{}, global: map[chan *store.Session]struct{}{}}
}

func (h *Hub) Subscribe(sessionID int64) (chan *store.Event, func()) {
	ch := make(chan *store.Event, 256)
	h.mu.Lock()
	if h.subs[sessionID] == nil {
		h.subs[sessionID] = map[chan *store.Event]struct{}{}
	}
	h.subs[sessionID][ch] = struct{}{}
	h.mu.Unlock()
	return ch, func() {
		h.mu.Lock()
		delete(h.subs[sessionID], ch)
		h.mu.Unlock()
	}
}

func (h *Hub) Publish(e *store.Event) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for ch := range h.subs[e.SessionID] {
		select {
		case ch <- e:
		default: // slow consumer: drop; client re-syncs via REST on reconnect
		}
	}
}

func (h *Hub) SubscribeSessions() (chan *store.Session, func()) {
	ch := make(chan *store.Session, 64)
	h.mu.Lock()
	h.global[ch] = struct{}{}
	h.mu.Unlock()
	return ch, func() {
		h.mu.Lock()
		delete(h.global, ch)
		h.mu.Unlock()
	}
}

func (h *Hub) PublishSession(s *store.Session) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for ch := range h.global {
		select {
		case ch <- s:
		default:
		}
	}
}
