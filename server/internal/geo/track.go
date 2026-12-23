package geo

import "sort"

// Route cleaning for drawing a member's day (GET /members/{uid}/history). The raw points stay
// stored and exported; only the drawn route changes.
//
// What an Android phone with a GPS chain sends while cycling: precise GPS fixes (with speed, 4–8 m) alternate
// with the phone's own Wi-Fi/cell positions (no speed, 13–45 m), single GPS fixes land 100+ m off
// and come back, and a chain still running at the destination draws a knot of jitter.
const (
	trackGPSAccM      = 20.0 // a fix with speed and at least this accuracy is GPS-grade
	trackMixSecs      = 30   // a speedless fix this close in time to a GPS-grade one is dropped...
	trackMixMinAccM   = 15.0 // ...when it is worse than this and 1.5× the GPS fix
	trackSpikeMinM    = 30.0 // a fix this far (and 2× its accuracy) off the line through its neighbours...
	trackSpikeSecs    = 90   // ...whose neighbours are this close in time, and that doubles the way: a spike
	trackStillRadiusM = 35.0 // fixes staying this close to their centroid...
	trackStillSecs    = 60   // ...for this long are a standstill: drawn as one position
	trackStillDriftM  = 20.0 // ...unless the centre of its second half moved this far (a slow walk)
)

func gpsGrade(p Sample) bool { return p.SpeedMps != nil && p.AccuracyM <= trackGPSAccM }

// CleanTrack removes what makes a route zigzag: Wi-Fi/cell positions between GPS fixes, single-fix
// spikes, and the jitter of a standstill (collapsed to its median position at its first and last
// time). Points must be in time order.
func CleanTrack(points []Sample) []Sample {
	return collapseStill(dropSpikes(dropMixed(points)))
}

func dropMixed(points []Sample) []Sample {
	out := make([]Sample, 0, len(points))
	for i, p := range points {
		if p.SpeedMps == nil && p.AccuracyM > trackMixMinAccM {
			if g, ok := nearestGPS(points, i); ok && p.AccuracyM > 1.5*g.AccuracyM {
				continue
			}
		}
		out = append(out, p)
	}
	return out
}

// nearestGPS returns the best GPS-grade fix within trackMixSecs of points[i].
func nearestGPS(points []Sample, i int) (Sample, bool) {
	var best Sample
	found := false
	for _, dir := range []int{-1, 1} {
		for j := i + dir; j >= 0 && j < len(points); j += dir {
			d := points[j].RecordedAt - points[i].RecordedAt
			if d > trackMixSecs || d < -trackMixSecs {
				break
			}
			if gpsGrade(points[j]) && (!found || points[j].AccuracyM < best.AccuracyM) {
				best, found = points[j], true
			}
		}
	}
	return best, found
}

func dropSpikes(points []Sample) []Sample {
	for pass := 0; pass < 2; pass++ {
		if len(points) < 3 {
			return points
		}
		out := make([]Sample, 0, len(points))
		out = append(out, points[0])
		for i := 1; i < len(points)-1; i++ {
			a, b, c := out[len(out)-1], points[i], points[i+1]
			if c.RecordedAt-a.RecordedAt <= trackSpikeSecs {
				ab := Haversine(a.Lat, a.Lon, b.Lat, b.Lon)
				bc := Haversine(b.Lat, b.Lon, c.Lat, c.Lon)
				ac := Haversine(a.Lat, a.Lon, c.Lat, c.Lon)
				off := perpendicularMeters(b, a, c)
				if off > max(trackSpikeMinM, 2*b.AccuracyM) && ab+bc > 2*ac+20 {
					continue
				}
			}
			out = append(out, b)
		}
		out = append(out, points[len(points)-1])
		points = out
	}
	return points
}

func collapseStill(points []Sample) []Sample {
	out := make([]Sample, 0, len(points))
	for i := 0; i < len(points); {
		lat, lon := points[i].Lat, points[i].Lon
		j := i + 1
		for ; j < len(points); j++ {
			n := float64(j - i)
			if Haversine(lat, lon, points[j].Lat, points[j].Lon) > max(trackStillRadiusM, points[j].AccuracyM) {
				break
			}
			lat, lon = (lat*n+points[j].Lat)/(n+1), (lon*n+points[j].Lon)/(n+1)
		}
		run := points[i:j]
		// A slow walk also stays near its running centroid for a while; a standstill's first and
		// second half have (nearly) the same centre, a walk's do not.
		first, last := run[0], run[len(run)-1]
		if len(run) >= 3 && last.RecordedAt-first.RecordedAt >= trackStillSecs && !drifts(run) {
			mlat, mlon := medianLatLon(run)
			first.Lat, first.Lon, last.Lat, last.Lon = mlat, mlon, mlat, mlon
			out = append(out, first, last)
		} else {
			out = append(out, points[i])
			j = i + 1
		}
		i = j
	}
	return out
}

func drifts(run []Sample) bool {
	h := len(run) / 2
	alat, alon := medianLatLon(run[:h])
	blat, blon := medianLatLon(run[h:])
	return Haversine(alat, alon, blat, blon) > trackStillDriftM
}

func medianLatLon(run []Sample) (float64, float64) {
	lats := make([]float64, len(run))
	lons := make([]float64, len(run))
	for i, p := range run {
		lats[i], lons[i] = p.Lat, p.Lon
	}
	sort.Float64s(lats)
	sort.Float64s(lons)
	m := len(run) / 2
	if len(run)%2 == 1 {
		return lats[m], lons[m]
	}
	return (lats[m-1] + lats[m]) / 2, (lons[m-1] + lons[m]) / 2
}
