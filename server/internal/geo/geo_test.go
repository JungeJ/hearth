package geo

import (
	"math"
	"testing"
)

func TestHaversineKnownDistances(t *testing.T) {
	// Amsterdam CS -> Rotterdam Centraal ~ 57.6 km
	d := Haversine(52.3791, 4.9003, 51.9244, 4.4699)
	if d < 57000 || d > 58500 {
		t.Fatalf("Amsterdam-Rotterdam distance = %.0f m, want ~57.6 km", d)
	}
	// 0.001 degrees latitude ~ 111 m
	d = Haversine(52.0, 4.0, 52.001, 4.0)
	if math.Abs(d-111.2) > 2 {
		t.Fatalf("0.001 deg = %.1f m", d)
	}
}

func TestEvaluateEnterStayExit(t *testing.T) {
	// Place at (52,4) radius 100m. Offsets: 0.0009 deg lat ~ 100m
	places := []Place{{ID: "home", Lat: 52.0, Lon: 4.0, RadiusM: 100}}

	// Outside, accurate -> no transition.
	tr, cur := Evaluate("", places, 52.01, 4.0, 10)
	if len(tr) != 0 || cur != "" {
		t.Fatalf("outside: %v %q", tr, cur)
	}

	// Inside, accurate -> enter.
	tr, cur = Evaluate("", places, 52.0002, 4.0, 10)
	if len(tr) != 1 || tr[0].Kind != "enter" || tr[0].PlaceID != "home" || cur != "home" {
		t.Fatalf("enter: %v %q", tr, cur)
	}

	// Still inside -> stay.
	tr, cur = Evaluate("home", places, 52.0003, 4.0, 10)
	if len(tr) != 0 || cur != "home" {
		t.Fatalf("stay: %v %q", tr, cur)
	}

	// Slightly outside but inside the 1.5x exit hysteresis -> stay.
	tr, cur = Evaluate("home", places, 52.0010, 4.0, 10) // ~111m > 100m but < 150m
	if len(tr) != 0 || cur != "home" {
		t.Fatalf("hysteresis stay: %v %q", tr, cur)
	}

	// Clearly outside (>150m) with accuracy error bars -> exit.
	tr, cur = Evaluate("home", places, 52.0025, 4.0, 5) // ~278m
	if len(tr) != 1 || tr[0].Kind != "exit" || cur != "" {
		t.Fatalf("exit: %v %q", tr, cur)
	}
}

func TestEvaluatePoorAccuracyDefers(t *testing.T) {
	places := []Place{{ID: "home", Lat: 52.0, Lon: 4.0, RadiusM: 100}}
	// Right on the place, but 500m accuracy: cannot confidently enter.
	tr, cur := Evaluate("", places, 52.0005, 4.0, 500)
	if len(tr) != 0 || cur != "" {
		t.Fatalf("poor accuracy should defer: %v %q", tr, cur)
	}
	// Currently inside, poor accuracy -> cannot confidently exit.
	tr, cur = Evaluate("home", places, 52.0030, 4.0, 400)
	if len(tr) != 0 || cur != "home" {
		t.Fatalf("poor accuracy exit should defer: %v %q", tr, cur)
	}
}

func TestEvaluateDriveBy(t *testing.T) {
	places := []Place{{ID: "school", Lat: 52.0, Lon: 4.0, RadiusM: 100}}
	// Passing nearby but never inside: no enter.
	tr, _ := Evaluate("", places, 52.0020, 4.0, 15)
	if len(tr) != 0 {
		t.Fatalf("drive-by created transitions: %v", tr)
	}
}

func TestEvaluateSwitchesPlace(t *testing.T) {
	places := []Place{
		{ID: "home", Lat: 52.0, Lon: 4.0, RadiusM: 100},
		{ID: "school", Lat: 52.01, Lon: 4.0, RadiusM: 100},
	}
	// Move from home to school: expect exit home + enter school.
	tr, cur := Evaluate("home", places, 52.0102, 4.0, 10)
	if cur != "school" {
		t.Fatalf("cur=%q", cur)
	}
	if len(tr) != 2 || tr[0].Kind != "exit" || tr[0].PlaceID != "home" || tr[1].Kind != "enter" || tr[1].PlaceID != "school" {
		t.Fatalf("transitions: %v", tr)
	}
}

func TestDownsampleKeepsEndpointsAndBounds(t *testing.T) {
	var pts []Sample
	base := int64(1_700_000_000)
	for i := 0; i < 3000; i++ {
		pts = append(pts, Sample{
			Lat: 52.0 + float64(i)*0.0001, Lon: 4.0, AccuracyM: float64(i%20 + 5), RecordedAt: base + int64(i*60),
		})
	}
	out := Downsample(pts, 200)
	if len(out) > 200 {
		t.Fatalf("downsample returned %d > 200", len(out))
	}
	if out[0].RecordedAt != pts[0].RecordedAt || out[len(out)-1].RecordedAt != pts[len(pts)-1].RecordedAt {
		t.Fatal("endpoints not preserved")
	}
	// Line should stay straight (small perpendicular error).
	for _, s := range out {
		if s.Lat < 52.0 || s.Lat > 52.31 {
			t.Fatalf("point out of range: %+v", s)
		}
	}
}

func TestDownsampleNoop(t *testing.T) {
	pts := []Sample{{Lat: 1, Lon: 2, RecordedAt: 1}, {Lat: 3, Lon: 4, RecordedAt: 2}}
	out := Downsample(pts, 10)
	if len(out) != 2 {
		t.Fatalf("short input changed: %d", len(out))
	}
}

func TestDownsampleStrideGuard(t *testing.T) {
	var pts []Sample
	base := int64(1_700_000_000)
	for i := 0; i < 100; i++ {
		// zigzag forces many DP keeps
		lat := 52.0
		if i%2 == 0 {
			lat += 0.01
		}
		pts = append(pts, Sample{Lat: lat, Lon: 4.0, AccuracyM: 10, RecordedAt: base + int64(i*60)})
	}
	out := Downsample(pts, 3)
	if len(out) > 3 || len(out) < 2 {
		t.Fatalf("stride guard returned %d (want 2-3)", len(out))
	}
	if out[0].RecordedAt != pts[0].RecordedAt || out[len(out)-1].RecordedAt != pts[len(pts)-1].RecordedAt {
		t.Fatal("stride guard lost endpoints")
	}
	if len(Downsample(pts, 1)) != 1 {
		t.Fatal("maxPoints=1 should return a single point")
	}
}

func TestDownsampleIdenticalPoints(t *testing.T) {
	var pts []Sample
	for i := 0; i < 50; i++ {
		pts = append(pts, Sample{Lat: 52, Lon: 4, AccuracyM: 5, RecordedAt: int64(i * 60)})
	}
	out := Downsample(pts, 10)
	if len(out) == 0 || len(out) > 10 {
		t.Fatalf("identical points: %d", len(out))
	}
}

func TestDownsampleTwoAndStraightLine(t *testing.T) {
	var pts []Sample
	base := int64(1_700_000_000)
	for i := 0; i < 100; i++ {
		pts = append(pts, Sample{Lat: 52.0 + float64(i)*0.00001, Lon: 4.0, AccuracyM: 10, RecordedAt: base + int64(i*30)})
	}
	out2 := Downsample(pts, 2)
	if len(out2) != 2 || out2[0].RecordedAt != pts[0].RecordedAt || out2[1].RecordedAt != pts[len(pts)-1].RecordedAt {
		t.Fatalf("maxPoints=2: %+v", out2)
	}
	out := Downsample(pts, 20)
	if len(out) == 0 || len(out) > 20 {
		t.Fatalf("straight line: %d", len(out))
	}
	if out[0].RecordedAt != pts[0].RecordedAt || out[len(out)-1].RecordedAt != pts[len(pts)-1].RecordedAt {
		t.Fatal("straight line lost endpoints")
	}
}

// north returns a latitude m metres north of lat.
func north(lat, m float64) float64 { return lat + m/111195.0 }

func TestEvaluateEnterToleratesAccuracyUpToHalfRadius(t *testing.T) {
	// R=100, acc=65 at d=60 used to need d <= 35 and never entered.
	home := Place{ID: "home", Lat: 52.0, Lon: 5.0, RadiusM: 100}
	tr, now := Evaluate("", []Place{home}, north(52.0, 60), 5.0, 65)
	if now != "home" || len(tr) != 1 || tr[0].Kind != "enter" {
		t.Fatalf("R=100 acc=65 d=60 should enter: %v %q", tr, now)
	}
	// R=50 with acc >= 50 is enterable near the centre (acc capped to 35 % of R).
	small := Place{ID: "s", Lat: 52.0, Lon: 5.0, RadiusM: 50}
	if _, now := Evaluate("", []Place{small}, north(52.0, 20), 5.0, 90); now != "s" {
		t.Fatalf("R=50 acc=90 d=20 should enter, got %q", now)
	}
	// Still too far: d=80 with R=100 and any accuracy does not enter (80+35 > 100).
	if _, now := Evaluate("", []Place{home}, north(52.0, 80), 5.0, 65); now != "" {
		t.Fatalf("d=80 must not enter, got %q", now)
	}
	// acc 0 means unknown (50 m, capped to 35): d=70 -> 105 > 100, no enter.
	if _, now := Evaluate("", []Place{home}, north(52.0, 70), 5.0, 0); now != "" {
		t.Fatalf("acc 0 is unknown, got %q", now)
	}
}

func TestEvaluateOverlappingPlacesStayPut(t *testing.T) {
	// Two overlapping places; the member is inside both, nearer to B, but entered A first.
	a := Place{ID: "a", Lat: 52.0, Lon: 5.0, RadiusM: 200}
	b := Place{ID: "b", Lat: north(52.0, 60), Lon: 5.0, RadiusM: 200}
	lat := north(52.0, 50) // 50 m from A, 10 m from B
	for i := 0; i < 5; i++ {
		tr, now := Evaluate("a", []Place{a, b}, lat, 5.0, 10)
		if len(tr) != 0 || now != "a" {
			t.Fatalf("must stay in a: %v %q", tr, now)
		}
	}
	// Fresh entry into overlapping places picks the nearest centre, whatever the list order.
	for _, ps := range [][]Place{{a, b}, {b, a}} {
		tr, now := Evaluate("", ps, lat, 5.0, 10)
		if now != "b" || len(tr) != 1 || tr[0].PlaceID != "b" {
			t.Fatalf("nearest centre expected: %v %q", tr, now)
		}
	}
}
