package api

import (
	"context"
	"encoding/json"
	"time"
)

// Lost contact in the move phase (android_chain.go). Hearth can only switch OwnTracks back to
// Significant mode in an answer to a post; a phone in Move mode that lost its connection (no
// coverage, VPN off, server unreachable) keeps GPS on until a post gets through again. The watcher
// tells the member once, by web push (which travels outside the VPN), so they can switch OwnTracks
// back by hand if the phone stays offline.
const (
	moveWatchEvery = time.Minute
	moveLostTitle  = "OwnTracks can't reach Hearth"
	moveLostBody   = "Precise GPS from your last trip is still on. If you have stopped, open OwnTracks, tap the " +
		"monitoring mode on the map and choose Significant changes. Hearth switches it back by itself once it reconnects."
)

// RunPhoneWatch checks for phones that stopped posting (in the move phase, and at all: see
// silent_watch.go) until ctx ends.
func (s *Server) RunPhoneWatch(ctx context.Context) {
	started := s.now()
	t := time.NewTicker(moveWatchEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			s.phoneWatchTick(ctx, started)
		}
	}
}

func (s *Server) phoneWatchTick(ctx context.Context, started time.Time) {
	s.checkLostMove(ctx)
	if s.now().Sub(started) >= silentGrace {
		s.checkSilentPhones(ctx)
	}
}

// checkLostMove alerts the member of every phone in a server-requested Move mode that has not posted
// for moveLostSecs (once per trip).
func (s *Server) checkLostMove(ctx context.Context) {
	now := s.now().Unix()
	lost, err := s.store.ListLostMoveDevices(ctx, now-moveLostSecs)
	if err != nil {
		s.log.Warn("move watch: list failed", "err", err)
		return
	}
	for _, d := range lost {
		ok, err := s.store.MarkMoveAlert(ctx, d.DeviceID, now)
		if err != nil || !ok {
			continue
		}
		s.log.Warn("phone in Move mode stopped posting", "device", d.DeviceID, "silent_s", now-d.LastAt)
		s.pushToSelf(ctx, d.FamilyID, d.UserID, "gps_lost", moveLostTitle, moveLostBody)
	}
}

// pushToSelf sends a web push to the member's own subscribed browsers (battery notifications group).
func (s *Server) pushToSelf(ctx context.Context, familyID, userID, kind, title, body string) {
	if s.push == nil {
		return
	}
	subs, err := s.store.ListPushSubscriptionsFiltered(ctx, familyID, "", userID, "battery")
	if err != nil || len(subs) == 0 {
		return
	}
	payload, _ := json.Marshal(map[string]any{
		"kind": kind, "title": title, "message": title, "body": body, "family_id": familyID,
	})
	for _, sub := range subs {
		s.pushWG.Add(1)
		go func() {
			defer s.pushWG.Done()
			s.pushSem <- struct{}{}
			defer func() { <-s.pushSem }()
			s.pushOne(sub, payload, true)
		}()
	}
}
