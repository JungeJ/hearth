package state

import "strings"

// Offline thresholds: OwnTracks can be silent for hours while
// stationary, so its devices only count as offline after 24 h without a post.
const (
	OfflineAfterDefault   int64 = 1800
	OfflineAfterOwnTracks int64 = 24 * 3600
)

// OfflineAfter returns the no-contact window after which a device on platform is offline.
func OfflineAfter(platform string) int64 {
	if strings.HasPrefix(platform, "owntracks-") {
		return OfflineAfterOwnTracks
	}
	return OfflineAfterDefault
}

// Derive computes the member freshness state with the default offline window.
func Derive(paused bool, lastSeenAt, lastPointAt int64, moving bool, now int64) string {
	return DeriveWithin(paused, lastSeenAt, lastPointAt, moving, now, OfflineAfterDefault)
}

// DeriveWithin computes the member freshness state.
// paused is authoritative; stale/offline describe staleness; otherwise moving/stationary.
func DeriveWithin(paused bool, lastSeenAt, lastPointAt int64, moving bool, now, offlineAfter int64) string {
	if paused {
		return "paused"
	}
	if lastPointAt == 0 {
		if lastSeenAt > 0 && now-lastSeenAt > offlineAfter {
			return "offline"
		}
		return "stale"
	}
	if now-lastSeenAt > offlineAfter {
		return "offline"
	}
	if now-lastPointAt > 3600 {
		return "stale"
	}
	if moving && now-lastPointAt <= 600 {
		return "moving"
	}
	return "stationary"
}
