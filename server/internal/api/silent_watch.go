package api

import (
	"context"
	"time"
)

// "OwnTracks has stopped reporting" (Android). OwnTracks on Android checks in every `ping` minutes even
// when the phone lies still, so a longer silence means that trips are not being recorded: OwnTracks was
// closed, lost its connection, or is in Quiet mode, where it sends nothing at all. The last one is easy
// to get by accident (the button in its permanent notification steps through the modes: Significant →
// Move → Quiet) and the server cannot undo it, because commands only travel in answers to posts. So
// after silentPings missed check-ins the member gets one web push, which needs neither OwnTracks nor the
// VPN. iPhones are left out: a still iPhone reports nothing for hours, so its silence means nothing.
const (
	silentPings     = 4                // this many check-ins missed (an hour with the standard settings)
	silentGrace     = 30 * time.Minute // after a server start: phones first get time to check in again
	silentNightFrom = 22               // no alerts from this hour...
	silentNightTo   = 7                // ...until this one (member's time zone); they wait until then
	silentTitle     = "OwnTracks has stopped reporting"
)

// silentNight reports whether t falls in the hours without silence alerts.
func silentNight(t time.Time) bool {
	return t.Hour() >= silentNightFrom || t.Hour() < silentNightTo
}

func silentBody(last, now time.Time, monitoring int) string {
	at := last.Format("15:04")
	if last.YearDay() != now.YearDay() || last.Year() != now.Year() {
		at = last.Format("Mon 15:04")
	}
	mode := "Significant changes"
	if monitoring == 2 {
		mode = "Move"
	}
	return "Hearth last heard from your phone at " + at + ", so your trips may not be recorded. Open OwnTracks and " +
		"check that the monitoring mode on the map is " + mode + " and that the phone can reach Hearth. " +
		"If the phone was off or offline, it starts again by itself."
}

// checkSilentPhones tells the member of every Android phone that missed silentPings check-ins, once per
// silence.
func (s *Server) checkSilentPhones(ctx context.Context) {
	now := s.now()
	shortest := int64(silentPings * otLimits["ping"].Min * 60)
	phones, err := s.store.ListSilentAndroidPhones(ctx, now.Unix()-shortest)
	if err != nil {
		s.log.Warn("silence watch: list failed", "err", err)
		return
	}
	for _, p := range phones {
		row, err := s.store.GetOwnTracksSettingsByDevice(ctx, p.DeviceID)
		if err != nil {
			continue
		}
		eff := s.loadOTSettings(ctx, row, now.Unix()).effective
		silent := now.Unix() - p.LastAt
		if silent < int64(silentPings*eff["ping"]*60) {
			continue
		}
		loc, err := time.LoadLocation(p.TZ)
		if err != nil {
			loc = time.UTC
		}
		if silentNight(now.In(loc)) {
			continue
		}
		if ok, err := s.store.MarkSilentAlert(ctx, p.DeviceID, p.LastAt); err != nil || !ok {
			continue
		}
		s.log.Warn("phone stopped reporting", "device", p.DeviceID, "silent_s", silent)
		s.pushToSelf(ctx, p.FamilyID, p.UserID, "phone_silent", silentTitle,
			silentBody(time.Unix(p.LastAt, 0).In(loc), now.In(loc), eff["monitoring"]))
	}
}
