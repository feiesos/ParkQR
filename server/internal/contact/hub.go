package contact

import "sync"

// Event is a named SSE payload. Data is JSON encoded by the HTTP handler.
type Event struct {
	Name string
	Data any
}

// Hub fans out request state changes to connected visitor pages.
type Hub struct {
	mu   sync.Mutex
	subs map[string]map[chan Event]struct{}
}

func NewHub() *Hub {
	return &Hub{subs: map[string]map[chan Event]struct{}{}}
}

func (h *Hub) Subscribe(requestID string) (<-chan Event, func()) {
	ch := make(chan Event, 8)
	h.mu.Lock()
	set, ok := h.subs[requestID]
	if !ok {
		set = map[chan Event]struct{}{}
		h.subs[requestID] = set
	}
	set[ch] = struct{}{}
	h.mu.Unlock()

	cancel := func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		if set, ok := h.subs[requestID]; ok {
			if _, exists := set[ch]; exists {
				delete(set, ch)
				close(ch)
			}
			if len(set) == 0 {
				delete(h.subs, requestID)
			}
		}
	}
	return ch, cancel
}

func (h *Hub) Publish(requestID string, e Event) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for ch := range h.subs[requestID] {
		select {
		case ch <- e:
		default:
			// Slow visitor: drop this update. The page reconnects and fetches
			// the current status, so losing an intermediate event is safe.
		}
	}
}
