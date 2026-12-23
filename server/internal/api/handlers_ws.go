package api

import (
	"context"
	"net/http"
	"time"

	"github.com/JungeJ/hearth/server/internal/store"
	"github.com/JungeJ/hearth/server/internal/ws"
	"github.com/coder/websocket"
)

type wsSnapshot struct {
	Type       string              `json:"type"`
	Members    []*memberSummaryDTO `json:"members"`
	Places     []placeDTO          `json:"places"`
	ServerTime int64               `json:"server_time"`
}

type wsMemberUpdate struct {
	Type   string            `json:"type"`
	Member *memberSummaryDTO `json:"member"`
}

type wsPlaceEvent struct {
	Type       string `json:"type"`
	MemberID   string `json:"member_id"`
	PlaceID    string `json:"place_id"`
	Kind       string `json:"kind"`
	OccurredAt int64  `json:"occurred_at"`
}

type wsNotification struct {
	Type         string        `json:"type"`
	Notification *feedEntryDTO `json:"notification"`
}

// wsMemberRemoved tells the remaining clients of a family that a member left or was removed.
type wsMemberRemoved struct {
	Type     string `json:"type"`
	FamilyID string `json:"family_id"`
	UserID   string `json:"user_id"`
}

// dropFromFamilies cuts userID's live feeds and tells the remaining members of each family (A1).
func (s *Server) dropFromFamilies(userID string, fams []*store.Family) {
	for _, f := range fams {
		s.hub.DisconnectUser(f.ID, userID)
		s.hub.Broadcast(f.ID, wsMemberRemoved{Type: "member_removed", FamilyID: f.ID, UserID: userID})
	}
}

type wsPing struct {
	Type string `json:"type"`
	T    int64  `json:"t"`
}

func (s *Server) handleWSTicket(w http.ResponseWriter, r *http.Request) {
	uid := userIDFrom(r.Context())
	if !s.wsTicketLimiter.allow(uid, s.now()) {
		writeErr(w, http.StatusTooManyRequests, "rate_limited", "too many ticket requests")
		return
	}
	var req struct {
		FamilyID string `json:"family_id"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	if _, err := s.store.GetMembership(r.Context(), req.FamilyID, uid); err != nil {
		writeErr(w, http.StatusNotFound, "not_found", "not found")
		return
	}
	ticket := s.tickets.Create(uid, req.FamilyID)
	writeJSON(w, http.StatusCreated, wsTicketDTO{Ticket: ticket, ExpiresIn: 60})
}

func (s *Server) handleWS(w http.ResponseWriter, r *http.Request) {
	uid, familyID, ok := s.tickets.Redeem(r.URL.Query().Get("ticket"))
	if !ok {
		writeErr(w, http.StatusUnauthorized, "unauthorized", "invalid or expired ticket")
		return
	}
	if _, err := s.store.GetMembership(r.Context(), familyID, uid); err != nil {
		writeErr(w, http.StatusNotFound, "not_found", "not found")
		return
	}
	c, err := websocket.Accept(w, r, &websocket.AcceptOptions{
		InsecureSkipVerify: false,
		OriginPatterns:     []string{"*"},
	})
	if err != nil {
		s.log.Warn("ws accept", "err", err)
		return
	}
	defer c.CloseNow()

	conn := ws.NewConn(uid, familyID)
	s.hub.Register(conn)
	defer s.hub.Unregister(conn)
	defer conn.Close()
	// Membership may have ended between the check above and Register (A1): re-check.
	if _, err := s.store.GetMembership(r.Context(), familyID, uid); err != nil {
		return
	}

	ctx := r.Context()
	snap, err := s.snapshot(ctx, familyID, uid)
	if err != nil {
		return
	}
	raw, _ := jsonMarshal(snap)
	select {
	case conn.Send <- raw:
	default:
	}

	writeCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	go s.wsWriter(writeCtx, c, conn)

	for {
		if _, _, err := c.Read(ctx); err != nil {
			return
		}
	}
}

func (s *Server) wsWriter(ctx context.Context, c *websocket.Conn, conn *ws.Conn) {
	ticker := time.NewTicker(s.wsPingEvery)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			_ = c.Close(websocket.StatusNormalClosure, "bye")
			return
		case <-conn.Done():
			_ = c.Close(websocket.StatusNormalClosure, "slow consumer")
			return
		case raw := <-conn.Send:
			wctx, cancel := context.WithTimeout(ctx, 10*time.Second)
			if err := c.Write(wctx, websocket.MessageText, raw); err != nil {
				cancel()
				return
			}
			cancel()
		case <-ticker.C:
			raw, _ := jsonMarshal(wsPing{Type: "ping", T: time.Now().Unix()})
			wctx, cancel := context.WithTimeout(ctx, 10*time.Second)
			if err := c.Write(wctx, websocket.MessageText, raw); err != nil {
				cancel()
				return
			}
			cancel()
		}
	}
}

func (s *Server) snapshot(ctx context.Context, familyID, requesterID string) (*wsSnapshot, error) {
	ms, users, err := s.store.ListMembers(ctx, familyID)
	if err != nil {
		return nil, err
	}
	requesterLast, _ := s.store.GetLastLocation(ctx, requesterID)
	out := &wsSnapshot{Type: "snapshot", Members: []*memberSummaryDTO{}, Places: []placeDTO{}, ServerTime: s.now().Unix()}
	for i := range ms {
		out.Members = append(out.Members, s.buildMemberSummary(ctx, requesterID, familyID, users[i], ms[i], requesterLast))
	}
	places, err := s.store.ListPlaces(ctx, familyID)
	if err != nil {
		return nil, err
	}
	for _, p := range places {
		out.Places = append(out.Places, toPlaceDTO(p))
	}
	return out, nil
}
