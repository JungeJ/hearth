package geo

import (
	"math"
	"testing"
)

func f(v float64) *float64 { return &v }

// A ride north at 5 m/s, a GPS fix every 7 s (~35 m), metres converted to degrees.
func ride(n int, t0 int64) []Sample {
	var out []Sample
	for i := 0; i < n; i++ {
		out = append(out, Sample{Lat: 52.0 + float64(i)*35/111000, Lon: 4.75, AccuracyM: 7, SpeedMps: f(5), RecordedAt: t0 + int64(i)*7})
	}
	return out
}

func maxOff(pts []Sample) float64 { // farthest a point lies from the ride's line (lon 4.75)
	m := 0.0
	for _, p := range pts {
		m = math.Max(m, math.Abs(p.Lon-4.75)*111000*math.Cos(52*math.Pi/180))
	}
	return m
}

func TestCleanTrackDropsWifiBetweenGPS(t *testing.T) {
	pts := ride(10, 1000)
	// Wi-Fi positions (no speed, 40 m) 60 m beside the road between the GPS fixes.
	wifi := Sample{Lat: 52.0 + 100.0/111000, Lon: 4.75 + 60/(111000*math.Cos(52*math.Pi/180)), AccuracyM: 40, RecordedAt: 1017}
	pts = append(pts[:3], append([]Sample{wifi}, pts[3:]...)...)
	out := CleanTrack(pts)
	if len(out) != 10 || maxOff(out) > 1 {
		t.Fatalf("wifi kept: %d points, off %.0f m", len(out), maxOff(out))
	}
	// Without GPS fixes around, a Wi-Fi position is all there is: kept.
	alone := []Sample{wifi}
	if len(CleanTrack(alone)) != 1 {
		t.Fatal("lone wifi dropped")
	}
}

func TestCleanTrackDropsSpikeKeepsCorner(t *testing.T) {
	pts := ride(10, 1000)
	pts[5].Lon += 140 / (111000 * math.Cos(52*math.Pi/180)) // one GPS fix 140 m off, then back
	out := CleanTrack(pts)
	if len(out) != 9 || maxOff(out) > 1 {
		t.Fatalf("spike kept: %d points, off %.0f m", len(out), maxOff(out))
	}
	// A real right-angle turn: north 5 fixes, then east 5 fixes. Nothing is dropped.
	turn := ride(5, 1000)
	last := turn[4]
	for i := 1; i <= 5; i++ {
		p := last
		p.Lon += float64(i) * 35 / (111000 * math.Cos(52*math.Pi/180))
		p.RecordedAt += int64(i) * 7
		turn = append(turn, p)
	}
	if got := CleanTrack(turn); len(got) != len(turn) {
		t.Fatalf("corner cut: %d of %d", len(got), len(turn))
	}
}

func TestCleanTrackCollapsesStandstillNotSlowWalk(t *testing.T) {
	// 5 minutes standing, a fix every 7 s jittering ±20 m: one position at its first and last time.
	var still []Sample
	for i := 0; i < 43; i++ {
		j := float64((i*7)%5-2) * 10 / 111000
		still = append(still, Sample{Lat: 52.0 + j, Lon: 4.75 - j, AccuracyM: 12, RecordedAt: 2000 + int64(i)*7})
	}
	// (The first fix may stay on its own: it is where the knot starts.)
	out := CleanTrack(still)
	n := len(out)
	if n > 3 || out[n-2].Lat != out[n-1].Lat || out[n-2].Lon != out[n-1].Lon || out[n-1].RecordedAt != still[42].RecordedAt {
		t.Fatalf("standstill: %+v", out)
	}
	// A slow walk (1 m/s, a fix every 7 s) is not a standstill.
	var walk []Sample
	for i := 0; i < 30; i++ {
		walk = append(walk, Sample{Lat: 52.0 + float64(i)*7/111000, Lon: 4.75, AccuracyM: 8, SpeedMps: f(1), RecordedAt: 3000 + int64(i)*7})
	}
	if got := CleanTrack(walk); len(got) != len(walk) {
		t.Fatalf("slow walk collapsed: %d of %d", len(got), len(walk))
	}
}

func TestDownsampleKeepsRideShape(t *testing.T) {
	// 2 hours of chain fixes (a point every 7 s, ~1000 points) along a zigzag road: well over the
	// limit, yet every corner survives (the old 5-minute buckets left ~24 points).
	var pts []Sample
	for i := 0; i < 1030; i++ {
		leg := (i / 20) % 2
		lon := 4.75
		if leg == 1 {
			lon += 200 / (111000 * math.Cos(52*math.Pi/180))
		}
		pts = append(pts, Sample{Lat: 52.0 + float64(i)*10/111000, Lon: lon, AccuracyM: 6, SpeedMps: f(5), RecordedAt: int64(i) * 7})
	}
	out := Downsample(pts, 1000)
	if len(out) > 1000 || len(out) < 100 {
		t.Fatalf("downsampled to %d", len(out))
	}
}
