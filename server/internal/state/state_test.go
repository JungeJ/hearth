package state

import "testing"

func TestDerive(t *testing.T) {
	const now = int64(1_000_000)
	cases := []struct {
		name      string
		paused    bool
		lastSeen  int64
		lastPoint int64
		moving    bool
		want      string
	}{
		{"paused wins", true, now, now, true, "paused"},
		{"no points no seen -> stale", false, 0, 0, false, "stale"},
		{"no points seen long ago -> offline", false, now - 2000, 0, false, "offline"},
		{"no points recently seen -> stale", false, now - 60, 0, false, "stale"},
		{"moving", false, now - 30, now - 30, true, "moving"},
		{"stationary", false, now - 30, now - 30, false, "stationary"},
		{"moving but old point -> stationary", false, now - 30, now - 1000, true, "stationary"},
		{"point 2h old -> stale", false, now - 30, now - 4000, false, "stale"},
		{"device 31min -> offline", false, now - 1900, now - 60, false, "offline"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := Derive(c.paused, c.lastSeen, c.lastPoint, c.moving, now)
			if got != c.want {
				t.Fatalf("got %q want %q", got, c.want)
			}
		})
	}
}

func TestDeriveOwnTracksOfflineWindow(t *testing.T) {
	const now = int64(10_000_000)
	ot := OfflineAfter("owntracks-ios")
	if ot != 24*3600 || OfflineAfter("owntracks-android") != ot {
		t.Fatalf("owntracks window = %d", ot)
	}
	if OfflineAfter("ios") != 1800 || OfflineAfter("") != 1800 {
		t.Fatal("default window changed")
	}
	cases := []struct {
		name     string
		lastSeen int64
		want     string
	}{
		{"silent 3 h is stale, not offline", now - 3*3600, "stale"},
		{"silent 23 h is stale", now - 23*3600, "stale"},
		{"silent 25 h is offline", now - 25*3600, "offline"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := DeriveWithin(false, c.lastSeen, c.lastSeen, false, now, ot); got != c.want {
				t.Fatalf("got %q want %q", got, c.want)
			}
		})
	}
	if got := DeriveWithin(false, now-60, now-60, false, now, ot); got != "stationary" {
		t.Fatalf("fresh stationary: got %q", got)
	}
}
