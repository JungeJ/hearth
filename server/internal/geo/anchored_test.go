package geo

import "testing"

func TestEvaluateAnchored(t *testing.T) {
	home := Place{ID: "home", Lat: 52.37, Lon: 4.89, RadiusM: 100}
	school := Place{ID: "school", Lat: 52.40, Lon: 4.90, RadiusM: 100}
	places := []Place{home, school}
	farLat := 52.37 + 0.005 // ~550 m

	// Anchored: no exit even with a far, accurate raw fix.
	tr, cur := EvaluateAnchored("home", places, farLat, 4.89, 10, "home")
	if len(tr) != 0 || cur != "home" {
		t.Fatalf("exit while anchored: %v %q", tr, cur)
	}
	// Anchored: enters immediately from nowhere, even with a poor fix.
	tr, cur = EvaluateAnchored("", places, farLat, 4.89, 400, "home")
	if len(tr) != 1 || tr[0].Kind != "enter" || cur != "home" {
		t.Fatalf("enter: %v %q", tr, cur)
	}
	// Anchored to another place: leaves the current one and enters the anchor.
	tr, cur = EvaluateAnchored("school", places, 52.40, 4.90, 10, "home")
	if len(tr) != 2 || tr[0].Kind != "exit" || tr[0].PlaceID != "school" || tr[1].PlaceID != "home" || cur != "home" {
		t.Fatalf("switch: %v %q", tr, cur)
	}
	// Unknown anchor id: plain rules.
	tr, cur = EvaluateAnchored("home", places, farLat, 4.89, 10, "gone")
	if len(tr) != 1 || tr[0].Kind != "exit" || cur != "" {
		t.Fatalf("unanchored exit: %v %q", tr, cur)
	}
}

func TestEvaluateWithWifiExit(t *testing.T) {
	home := Place{ID: "home", Lat: 52.37, Lon: 4.89, RadiusM: 150}
	places := []Place{home}
	lat400 := north(52.37, 400)
	off := func(id string) bool { return id == "home" }

	// Off the place's Wi-Fi: 400 m with accuracy 150 is confidently outside the radius -> exit.
	tr, cur := EvaluateWithWifi("home", places, lat400, 4.89, 150, "", off)
	if len(tr) != 1 || tr[0].Kind != "exit" || cur != "" {
		t.Fatalf("expected exit: %v %q", tr, cur)
	}
	// Without Wi-Fi evidence the 1.5*R rule applies: 400-200 = 200 < 225 stays, 200 >= 150 exits with evidence.
	if tr, cur = EvaluateWithWifi("home", places, lat400, 4.89, 200, "", nil); len(tr) != 0 || cur != "home" {
		t.Fatalf("old rule must stay: %v %q", tr, cur)
	}
	if tr, _ = EvaluateWithWifi("home", places, lat400, 4.89, 200, "", off); len(tr) != 1 {
		t.Fatalf("expected exit with evidence: %v", tr)
	}
	// A point flagged off Wi-Fi of some other place changes nothing.
	if tr, _ = EvaluateWithWifi("home", places, lat400, 4.89, 200, "", func(string) bool { return false }); len(tr) != 0 {
		t.Fatalf("unflagged: %v", tr)
	}
	// Error circle still reaching the radius (200 m, acc 150: 50 < 150): no exit.
	if tr, cur = EvaluateWithWifi("home", places, north(52.37, 200), 4.89, 150, "", off); len(tr) != 0 || cur != "home" {
		t.Fatalf("d-acc < R must stay: %v %q", tr, cur)
	}
	// Anchored wins over off-Wi-Fi evidence.
	if tr, cur = EvaluateWithWifi("home", places, lat400, 4.89, 150, "home", off); len(tr) != 0 || cur != "home" {
		t.Fatalf("anchored: %v %q", tr, cur)
	}
	// Not inside any place: nothing to exit.
	if tr, cur = EvaluateWithWifi("", places, lat400, 4.89, 150, "", off); len(tr) != 0 || cur != "" {
		t.Fatalf("outside: %v %q", tr, cur)
	}
}
