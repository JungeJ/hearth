package ws

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"sync"
	"time"
)

// Hub fans out family-scoped messages to connected WebSocket clients.
type Hub struct {
	mu     sync.RWMutex
	topics map[string]map[*Conn]struct{}
}

func NewHub() *Hub {
	return &Hub{topics: map[string]map[*Conn]struct{}{}}
}

type Conn struct {
	UserID    string
	FamilyID  string
	Send      chan []byte
	closeOnce sync.Once
	done      chan struct{}
}

func NewConn(userID, familyID string) *Conn {
	return &Conn{UserID: userID, FamilyID: familyID, Send: make(chan []byte, 64), done: make(chan struct{})}
}

func (c *Conn) Done() <-chan struct{} { return c.done }

func (c *Conn) Close() {
	c.closeOnce.Do(func() { close(c.done) })
}

func (h *Hub) Register(c *Conn) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.topics[c.FamilyID] == nil {
		h.topics[c.FamilyID] = map[*Conn]struct{}{}
	}
	h.topics[c.FamilyID][c] = struct{}{}
}

func (h *Hub) Unregister(c *Conn) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if m, ok := h.topics[c.FamilyID]; ok {
		delete(m, c)
		if len(m) == 0 {
			delete(h.topics, c.FamilyID)
		}
	}
}

// Broadcast marshals msg once and delivers to every connection of a family.
// Slow consumers (full buffer) are dropped.
func (h *Hub) Broadcast(familyID string, msg any) {
	raw, err := json.Marshal(msg)
	if err != nil {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	for c := range h.topics[familyID] {
		select {
		case c.Send <- raw:
		default:
			// Drop slow consumer.
			delete(h.topics[familyID], c)
			c.Close()
		}
	}
}

// DisconnectUser closes every connection of userID in familyID (all families when familyID is
// empty, e.g. account deletion) and returns how many were closed. The WebSocket writer notices the
// closed Conn and hangs up, which ends the read loop.
func (h *Hub) DisconnectUser(familyID, userID string) int {
	h.mu.Lock()
	defer h.mu.Unlock()
	n := 0
	for fam, m := range h.topics {
		if familyID != "" && fam != familyID {
			continue
		}
		for c := range m {
			if c.UserID == userID {
				delete(m, c)
				c.Close()
				n++
			}
		}
		if len(m) == 0 {
			delete(h.topics, fam)
		}
	}
	return n
}

// CloseAll hangs up every connection (graceful shutdown).
func (h *Hub) CloseAll() {
	h.mu.Lock()
	defer h.mu.Unlock()
	for fam, m := range h.topics {
		for c := range m {
			c.Close()
		}
		delete(h.topics, fam)
	}
}

func (h *Hub) Count(familyID string) int {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return len(h.topics[familyID])
}

func (h *Hub) Total() int {
	h.mu.RLock()
	defer h.mu.RUnlock()
	n := 0
	for _, m := range h.topics {
		n += len(m)
	}
	return n
}

// ---- one-time tickets ----

type Ticket struct {
	UserID   string
	FamilyID string
	Expires  time.Time
}

type Tickets struct {
	mu  sync.Mutex
	m   map[string]Ticket
	TTL time.Duration
	now func() time.Time
}

func NewTickets(ttl time.Duration) *Tickets {
	return &Tickets{m: map[string]Ticket{}, TTL: ttl, now: time.Now}
}

func (t *Tickets) Create(userID, familyID string) string {
	b := make([]byte, 24)
	_, _ = rand.Read(b)
	ticket := base64.RawURLEncoding.EncodeToString(b)
	now := t.now()
	t.mu.Lock()
	for k, v := range t.m {
		if now.After(v.Expires) {
			delete(t.m, k)
		}
	}
	t.m[ticket] = Ticket{UserID: userID, FamilyID: familyID, Expires: now.Add(t.TTL)}
	t.mu.Unlock()
	return ticket
}

func (t *Tickets) Redeem(ticket string) (string, string, bool) {
	now := t.now()
	t.mu.Lock()
	defer t.mu.Unlock()
	e, ok := t.m[ticket]
	if !ok {
		return "", "", false
	}
	delete(t.m, ticket) // single use
	if now.After(e.Expires) {
		return "", "", false
	}
	return e.UserID, e.FamilyID, true
}
