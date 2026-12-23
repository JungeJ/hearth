package main

import (
	"strings"
	"testing"
	"time"
)

func TestRouteWeekdayCommute(t *testing.T) {
	r := newRoute(3)
	day := time.Date(2026, 12, 14, 0, 0, 0, 0, time.Local) // a Monday
	if p, moving, _ := r.at(day.Add(3 * time.Hour)); moving || p != r.home {
		t.Fatalf("03:00 should be at home, still: %v %v", p, moving)
	}
	if _, moving, v := r.at(day.Add(r.leave + time.Minute)); !moving || v <= 0 {
		t.Fatalf("just after leaving should be moving, got %v %v", moving, v)
	}
	if p, moving, _ := r.at(day.Add(13 * time.Hour)); moving || p != r.work {
		t.Fatalf("13:00 should be at work, still")
	}
	if p, moving, _ := r.at(day.Add(23 * time.Hour)); moving || p != r.home {
		t.Fatalf("23:00 should be home again")
	}
}

func TestRouteWeekendWalkIsALoop(t *testing.T) {
	r := newRoute(5)
	sat := time.Date(2026, 12, 19, 0, 0, 0, 0, time.Local)
	start, moving, _ := r.at(sat.Add(r.walkStart + time.Second))
	if !moving || distM(start, r.home) > 10 {
		t.Fatalf("walk should start at home and move: %v %.1fm", moving, distM(start, r.home))
	}
	mid, _, _ := r.at(sat.Add(r.walkStart + 30*time.Minute))
	if d := distM(mid, r.home); d < 300 {
		t.Fatalf("mid-walk should be away from home, got %.0fm", d)
	}
	if _, moving, _ := r.at(sat.Add(r.walkStart + 3*time.Hour)); moving {
		t.Fatal("walk should be over after 3h")
	}
}

func TestSimClockRealIntervalFloor(t *testing.T) {
	c := newSimClock(time.Now(), 6000)
	if got := c.real(time.Minute); got != time.Second {
		t.Fatalf("real interval should floor at 1s (ingest limit), got %s", got)
	}
	if got := newSimClock(time.Now(), 1).real(time.Minute); got != time.Minute {
		t.Fatalf("speed 1 should keep 1m, got %s", got)
	}
}

func TestParseRSS(t *testing.T) {
	in := "# HELP x\ngo_goroutines 12\nprocess_resident_memory_bytes 2.4576e+07\n"
	if got := parseRSS(strings.NewReader(in)); got != 24576000 {
		t.Fatalf("got %v", got)
	}
	if parseRSS(strings.NewReader("nothing\n")) != 0 {
		t.Fatal("missing metric should be 0")
	}
}

func TestPercentile(t *testing.T) {
	var d []time.Duration
	for i := 1; i <= 100; i++ {
		d = append(d, time.Duration(i)*time.Millisecond)
	}
	if p := percentile(d, 0.95); p != 95*time.Millisecond {
		t.Fatalf("p95 = %s", p)
	}
	if percentile(nil, 0.5) != 0 {
		t.Fatal("empty should be 0")
	}
}
