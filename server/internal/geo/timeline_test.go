package geo

import "testing"

func TestBuildTimelineBasic(t *testing.T) {
	start := int64(1000)
	end := int64(2000)
	events := []TimelineEvent{
		{PlaceID: "home", Kind: "enter", At: 1050},
		{PlaceID: "home", Kind: "exit", At: 1300},
		{PlaceID: "school", Kind: "enter", At: 1400},
	}
	blocks := BuildTimeline(start, end, events)
	if len(blocks) != 4 {
		t.Fatalf("blocks=%+v", blocks)
	}
	// away before home
	if blocks[0].PlaceID != "" || blocks[0].From != 1000 || blocks[0].To != 1050 {
		t.Fatalf("block0=%+v", blocks[0])
	}
	if blocks[1].PlaceID != "home" || blocks[1].From != 1050 || blocks[1].To != 1300 {
		t.Fatalf("block1=%+v", blocks[1])
	}
	if blocks[2].PlaceID != "" || blocks[2].From != 1300 || blocks[2].To != 1400 {
		t.Fatalf("block2=%+v", blocks[2])
	}
	// open final block
	if blocks[3].PlaceID != "school" || blocks[3].From != 1400 || blocks[3].To != 2000 {
		t.Fatalf("block3=%+v", blocks[3])
	}
}

func TestBuildTimelineEventBeforeWindow(t *testing.T) {
	blocks := BuildTimeline(1000, 2000, []TimelineEvent{
		{PlaceID: "home", Kind: "enter", At: 500},
		{PlaceID: "home", Kind: "exit", At: 1200},
	})
	if len(blocks) != 2 {
		t.Fatalf("blocks=%+v", blocks)
	}
	if blocks[0].PlaceID != "home" || blocks[0].From != 1000 || blocks[0].To != 1200 {
		t.Fatalf("blocks=%+v", blocks)
	}
	if blocks[1].PlaceID != "" || blocks[1].From != 1200 || blocks[1].To != 2000 {
		t.Fatalf("blocks=%+v", blocks)
	}
}

func TestBuildTimelineEmpty(t *testing.T) {
	blocks := BuildTimeline(1000, 2000, nil)
	if len(blocks) != 1 || blocks[0].PlaceID != "" {
		t.Fatalf("blocks=%+v", blocks)
	}
	if blocks[0].From != 1000 || blocks[0].To != 2000 {
		t.Fatalf("range=%+v", blocks[0])
	}
}

func TestBuildTimelineMergesAdjacent(t *testing.T) {
	blocks := BuildTimeline(1000, 2000, []TimelineEvent{
		{PlaceID: "home", Kind: "enter", At: 1000},
		{PlaceID: "home", Kind: "enter", At: 1200}, // duplicate enter
	})
	if len(blocks) != 1 || blocks[0].PlaceID != "home" || blocks[0].From != 1000 || blocks[0].To != 2000 {
		t.Fatalf("blocks=%+v", blocks)
	}
}

func TestBuildTimelineIgnoresBadExit(t *testing.T) {
	blocks := BuildTimeline(1000, 2000, []TimelineEvent{
		{PlaceID: "school", Kind: "exit", At: 1100}, // never entered
		{PlaceID: "home", Kind: "enter", At: 1200},
	})
	if len(blocks) != 2 || blocks[0].PlaceID != "" || blocks[1].PlaceID != "home" {
		t.Fatalf("blocks=%+v", blocks)
	}
}

func TestBuildTimelineEndIsExclusive(t *testing.T) {
	// An enter exactly at the next midnight belongs to the next day only.
	blocks := BuildTimeline(0, 100, []TimelineEvent{{PlaceID: "p", Kind: "enter", At: 100}})
	if len(blocks) != 1 || blocks[0].PlaceID != "" || blocks[0].To != 100 {
		t.Fatalf("event at dayEnd must not change today: %v", blocks)
	}
	next := BuildTimeline(100, 200, []TimelineEvent{{PlaceID: "p", Kind: "enter", At: 100}})
	if len(next) != 1 || next[0].PlaceID != "p" || next[0].From != 100 {
		t.Fatalf("event at dayStart belongs to the next day: %v", next)
	}
}
