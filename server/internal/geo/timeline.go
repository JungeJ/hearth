package geo

import "sort"

type TimelineEvent struct {
	PlaceID string
	Kind    string // enter | exit
	At      int64
}

type TimelineBlock struct {
	PlaceID string // "" = away/unknown
	From    int64
	To      int64
}

// BuildTimeline composes ordered blocks for [dayStart, dayEnd] from place events.
// The final block stays open (To = dayEnd) if the member is still inside.
func BuildTimeline(dayStart, dayEnd int64, events []TimelineEvent) []TimelineBlock {
	if dayEnd <= dayStart {
		return nil
	}
	ev := make([]TimelineEvent, len(events))
	copy(ev, events)
	sort.Slice(ev, func(i, j int) bool { return ev[i].At < ev[j].At })

	var blocks []TimelineBlock
	current := ""
	cursor := dayStart
	appendBlock := func(place string, from, to int64) {
		if to <= from {
			return
		}
		if from < dayStart {
			from = dayStart
		}
		if to > dayEnd {
			to = dayEnd
		}
		if to <= from {
			return
		}
		blocks = append(blocks, TimelineBlock{PlaceID: place, From: from, To: to})
	}

	for _, e := range ev {
		at := e.At
		if at < dayStart {
			// Event before the window: adopt state without emitting.
			if e.Kind == "enter" {
				current = e.PlaceID
			} else if e.Kind == "exit" && current == e.PlaceID {
				current = ""
			}
			continue
		}
		if at >= dayEnd {
			break
		}
		switch e.Kind {
		case "enter":
			if at > cursor {
				appendBlock(current, cursor, at)
			}
			cursor = at
			current = e.PlaceID
		case "exit":
			if current == e.PlaceID {
				if at > cursor {
					appendBlock(current, cursor, at)
				}
				cursor = at
				current = ""
			}
		}
	}
	appendBlock(current, cursor, dayEnd)
	return mergeAdjacent(blocks)
}

func mergeAdjacent(blocks []TimelineBlock) []TimelineBlock {
	if len(blocks) < 2 {
		return blocks
	}
	out := blocks[:1]
	for _, b := range blocks[1:] {
		last := &out[len(out)-1]
		if last.PlaceID == b.PlaceID && last.To == b.From {
			last.To = b.To
			continue
		}
		out = append(out, b)
	}
	return out
}
