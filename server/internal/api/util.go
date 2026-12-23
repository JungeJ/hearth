package api

import (
	"encoding/json"
	"fmt"
	"time"
	_ "time/tzdata"
)

func jsonMarshal(v any) ([]byte, error) { return json.Marshal(v) }

// dayBounds returns [start, end) unix seconds for a YYYY-MM-DD date in tz.
func dayBounds(date, tz string) (int64, int64, error) {
	loc, err := time.LoadLocation(tz)
	if err != nil {
		loc = time.UTC
	}
	day, err := time.ParseInLocation("2006-01-02", date, loc)
	if err != nil {
		return 0, 0, err
	}
	start := day
	end := time.Date(start.Year(), start.Month(), start.Day()+1, 0, 0, 0, 0, loc)
	return start.Unix(), end.Unix(), nil
}

func timeRFC3339(unix int64) string {
	return time.Unix(unix, 0).UTC().Format(time.RFC3339)
}

func parseInt(s string) (int, error) {
	var n int
	_, err := fmt.Sscan(s, &n)
	return n, err
}

func parseInt64(s string) (int64, error) {
	var n int64
	_, err := fmt.Sscan(s, &n)
	return n, err
}
