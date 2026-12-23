package geo

import (
	"math"
)

const earthRadiusM = 6371000.0

// Haversine returns the great-circle distance in metres.
func Haversine(lat1, lon1, lat2, lon2 float64) float64 {
	rad := math.Pi / 180
	dLat := (lat2 - lat1) * rad
	dLon := (lon2 - lon1) * rad
	a := math.Sin(dLat/2)*math.Sin(dLat/2) +
		math.Cos(lat1*rad)*math.Cos(lat2*rad)*math.Sin(dLon/2)*math.Sin(dLon/2)
	c := 2 * math.Atan2(math.Sqrt(a), math.Sqrt(1-a))
	return earthRadiusM * c
}

// Place is the minimal geometry the evaluator needs.
type Place struct {
	ID      string
	Lat     float64
	Lon     float64
	RadiusM float64
}

type Transition struct {
	PlaceID string
	Kind    string // "enter" | "exit"
}

const exitFactor = 1.5

// Evaluate decides place enter/exit transitions for a new point, with hysteresis and
// accuracy error bars. currentPlaceID is "" when not inside any place.
// Points with poor accuracy defer transitions (no flapping).
func Evaluate(currentPlaceID string, places []Place, lat, lon, accuracyM float64) ([]Transition, string) {
	return EvaluateAnchored(currentPlaceID, places, lat, lon, accuracyM, "")
}

// EvaluateAnchored is Evaluate for a point whose Wi-Fi network is anchored to place anchoredID:
// the phone is on that place's network, so it is inside it regardless of the
// coordinates. It enters immediately when not already inside and can never exit while anchored.
// An empty or unknown anchoredID behaves exactly like Evaluate.
func EvaluateAnchored(currentPlaceID string, places []Place, lat, lon, accuracyM float64, anchoredID string) ([]Transition, string) {
	return EvaluateWithWifi(currentPlaceID, places, lat, lon, accuracyM, anchoredID, nil)
}

// EvaluateWithWifi is EvaluateAnchored plus "left the place's Wi-Fi" evidence: offWifiOf(id) reports
// that the point is known NOT to be on place id's Wi-Fi (it carries another network, or the phone is on
// mobile data) while that place has Wi-Fi anchors. For the current place that relaxes the exit rule
// from d - accuracy >= 1.5*R to d - accuracy >= R, i.e. confidently outside the radius itself. The
// accuracy is subtracted in full (callers pass 50 when unknown), so a fix whose error circle still
// reaches the place never exits. A nil offWifiOf, or a place it does not flag, keeps the 1.5*R rule.
func EvaluateWithWifi(currentPlaceID string, places []Place, lat, lon, accuracyM float64, anchoredID string, offWifiOf func(placeID string) bool) ([]Transition, string) {
	if anchoredID != "" {
		for _, p := range places {
			if p.ID != anchoredID {
				continue
			}
			if currentPlaceID == p.ID {
				return nil, p.ID
			}
			var tr []Transition
			if currentPlaceID != "" {
				tr = append(tr, Transition{PlaceID: currentPlaceID, Kind: "exit"})
			}
			return append(tr, Transition{PlaceID: p.ID, Kind: "enter"}), p.ID
		}
	}
	if accuracyM <= 0 {
		accuracyM = 50 // unknown accuracy: be conservative
	}
	var transitions []Transition

	cur := currentPlaceID
	curPlace := findPlace(places, cur)

	// Already inside a place and still confidently inside it: stay (overlapping places must not
	// flip the member between them on every point).
	if curPlace != nil && confidentlyInside(curPlace, lat, lon, accuracyM) {
		return nil, cur
	}

	// Otherwise the nearest place whose centre we are confidently inside.
	var inside *Place
	best := math.MaxFloat64
	for i := range places {
		p := &places[i]
		if !confidentlyInside(p, lat, lon, accuracyM) {
			continue
		}
		if d := Haversine(lat, lon, p.Lat, p.Lon); d < best {
			best, inside = d, p
		}
	}
	if inside != nil && inside.ID != cur {
		if cur != "" {
			transitions = append(transitions, Transition{PlaceID: cur, Kind: "exit"})
		}
		transitions = append(transitions, Transition{PlaceID: inside.ID, Kind: "enter"})
		return transitions, inside.ID
	}

	if cur == "" {
		return nil, cur
	}
	if curPlace == nil {
		return nil, "" // place no longer exists
	}
	// Currently inside cur: exit only when confidently outside the exit boundary.
	factor := exitFactor
	if offWifiOf != nil && offWifiOf(cur) {
		factor = 1
	}
	if d := Haversine(lat, lon, curPlace.Lat, curPlace.Lon); d-accuracyM >= curPlace.RadiusM*factor {
		return []Transition{{PlaceID: cur, Kind: "exit"}}, ""
	}
	return nil, cur
}

func findPlace(places []Place, id string) *Place {
	if id == "" {
		return nil
	}
	for i := range places {
		if places[i].ID == id {
			return &places[i]
		}
	}
	return nil
}

// enterTolerance caps how much of the radius the accuracy error bar may use on entering. The
// review suggested 0.5, but then R=100, acc=65 at d=60 would still not enter (60+50 > 100) although
// the owner's example says it must; 0.35 gives d <= 65 for R=100 and d <= 32.5 for R=50.
const enterTolerance = 0.35

// confidentlyInside is the enter test: the error bar counts, but never more than enterTolerance of
// the radius (otherwise a 50 m place could never be entered by a phone reporting 50 m, and R=100
// with 65 m accuracy would need the phone within 35 m of the centre).
func confidentlyInside(p *Place, lat, lon, accuracyM float64) bool {
	if accuracyM > 2*p.RadiusM {
		return false // a fix this vague says nothing about being inside
	}
	d := Haversine(lat, lon, p.Lat, p.Lon)
	return d+math.Min(accuracyM, p.RadiusM*enterTolerance) <= p.RadiusM
}

// ---- downsampling ----

type Sample struct {
	Lat        float64
	Lon        float64
	AccuracyM  float64
	RecordedAt int64
	SpeedMps   *float64 // nil = the fix had no speed (Wi-Fi/cell positions); see CleanTrack
	// Battery is carried through downsampling so history can serve the battery curve.
	BatteryPct      *int64
	BatteryCharging *bool
}

// Downsample reduces points to at most maxPoints, keeping the shape of the route: Douglas–Peucker
// with a growing epsilon (5 m, 10 m, 25 m), endpoints preserved, then a uniform stride as the last
// guard. (It used to keep one point per 5 minutes first, which turned a day with a GPS chain, a
// point every few seconds, into straight lines.)
func Downsample(points []Sample, maxPoints int) []Sample {
	if maxPoints <= 0 || len(points) <= maxPoints {
		return points
	}
	if maxPoints == 1 {
		return []Sample{points[0]}
	}
	if maxPoints == 2 {
		return []Sample{points[0], points[len(points)-1]}
	}
	for _, eps := range []float64{5, 10} {
		if r := douglasPeucker(points, eps); len(r) <= maxPoints {
			return r
		}
	}
	bucketed := points
	// Always preserve the true first and last points of the range.
	if len(bucketed) > 0 {
		if bucketed[0].RecordedAt != points[0].RecordedAt || bucketed[0].Lat != points[0].Lat || bucketed[0].Lon != points[0].Lon {
			bucketed = append([]Sample{points[0]}, bucketed...)
		}
		lastIn, lastBucket := points[len(points)-1], bucketed[len(bucketed)-1]
		if lastBucket.RecordedAt != lastIn.RecordedAt || lastBucket.Lat != lastIn.Lat || lastBucket.Lon != lastIn.Lon {
			bucketed = append(bucketed, lastIn)
		}
	}
	reduced := douglasPeucker(bucketed, 25)
	if len(reduced) > maxPoints {
		// Uniform stride as a final guard.
		out := make([]Sample, 0, maxPoints)
		step := float64(len(reduced)-1) / float64(maxPoints-1)
		for i := 0; i < maxPoints; i++ {
			idx := int(math.Round(float64(i) * step))
			if idx >= len(reduced) {
				idx = len(reduced) - 1
			}
			out = append(out, reduced[idx])
		}
		out[len(out)-1] = reduced[len(reduced)-1]
		return out
	}
	return reduced
}

func douglasPeucker(points []Sample, epsilon float64) []Sample {
	if len(points) < 3 {
		return points
	}
	keep := make([]bool, len(points))
	keep[0], keep[len(points)-1] = true, true
	dp(points, 0, len(points)-1, epsilon, keep)
	out := make([]Sample, 0, len(points))
	for i, k := range keep {
		if k {
			out = append(out, points[i])
		}
	}
	return out
}

func dp(points []Sample, first, last int, epsilon float64, keep []bool) {
	if last <= first+1 {
		return
	}
	maxDist := 0.0
	idx := first
	for i := first + 1; i < last; i++ {
		d := perpendicularMeters(points[i], points[first], points[last])
		if d > maxDist {
			maxDist = d
			idx = i
		}
	}
	if maxDist > epsilon {
		keep[idx] = true
		dp(points, first, idx, epsilon, keep)
		dp(points, idx, last, epsilon, keep)
	}
}

// perpendicularMeters approximates point-to-segment distance in metres.
func perpendicularMeters(p, a, b Sample) float64 {
	scaleX := math.Cos(a.Lat*math.Pi/180) * 111320.0
	scaleY := 110540.0
	ax, ay := a.Lon*scaleX, a.Lat*scaleY
	bx, by := b.Lon*scaleX, b.Lat*scaleY
	px, py := p.Lon*scaleX, p.Lat*scaleY
	dx, dy := bx-ax, by-ay
	if dx == 0 && dy == 0 {
		return math.Hypot(px-ax, py-ay)
	}
	t := ((px-ax)*dx + (py-ay)*dy) / (dx*dx + dy*dy)
	if t < 0 {
		t = 0
	} else if t > 1 {
		t = 1
	}
	cx, cy := ax+t*dx, ay+t*dy
	return math.Hypot(px-cx, py-cy)
}
