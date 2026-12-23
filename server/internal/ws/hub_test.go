package ws

import (
	"testing"
	"time"
)

func TestHubBroadcastAndSlowConsumer(t *testing.T) {
	h := NewHub()
	a := NewConn("u1", "fam")
	b := NewConn("u2", "fam")
	other := NewConn("u3", "otherfam")
	h.Register(a)
	h.Register(b)
	h.Register(other)
	defer h.Unregister(a)
	defer h.Unregister(b)
	defer h.Unregister(other)

	if h.Count("fam") != 2 {
		t.Fatalf("count=%d", h.Count("fam"))
	}
	if h.Total() != 3 {
		t.Fatalf("total=%d", h.Total())
	}
	h.Broadcast("fam", map[string]string{"type": "member_update"})
	for _, c := range []*Conn{a, b} {
		select {
		case msg := <-c.Send:
			if len(msg) == 0 {
				t.Fatal("empty message")
			}
		case <-time.After(time.Second):
			t.Fatal("no message delivered")
		}
	}
	select {
	case <-other.Send:
		t.Fatal("message leaked to another family")
	default:
	}

	// Fill the buffer -> slow consumer must be dropped and closed.
	for i := 0; i < 100; i++ {
		h.Broadcast("fam", map[string]int{"i": i})
	}
	if h.Count("fam") > 1 {
		t.Fatalf("slow consumer not dropped (count=%d)", h.Count("fam"))
	}
	select {
	case <-a.Done():
	default:
		if h.Count("fam") == 1 {
			// b may have been dropped instead; at least one must be closed
			select {
			case <-b.Done():
			default:
				t.Fatal("no consumer closed")
			}
		}
	}
}

func TestTicketsSingleUseAndTTL(t *testing.T) {
	now := time.Now()
	tr := NewTickets(time.Minute)
	tr.now = func() time.Time { return now }
	ticket := tr.Create("u1", "fam")
	uid, fam, ok := tr.Redeem(ticket)
	if !ok || uid != "u1" || fam != "fam" {
		t.Fatalf("redeem: %v %v %v", uid, fam, ok)
	}
	if _, _, ok := tr.Redeem(ticket); ok {
		t.Fatal("ticket reused")
	}
	t2 := tr.Create("u1", "fam")
	now = now.Add(2 * time.Minute)
	if _, _, ok := tr.Redeem(t2); ok {
		t.Fatal("expired ticket accepted")
	}
}
