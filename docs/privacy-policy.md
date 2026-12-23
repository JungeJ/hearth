# Privacy Policy

The text people see is `web/static/privacy.html`; the web app shows it at `/app/privacy.html` (linked from
Settings → Server & app). This page is the summary for whoever runs or reviews a server; keep the two in
step. If you run Hearth for others, you are the one responsible for their data.

## Summary

- **No cloud, no third-party analytics, no ads, no data sale.** Everything is stored on the family's
  own server, reachable over HTTPS (and optionally only on the LAN or through a VPN).
- **Who sees what:** only members of the same family see your location, trail, battery, arrivals and
  name/photo, and only while you share. **Pause is enforced by the server**: others get no last
  location, current place, history, timeline or export for a paused member, and points sent while
  paused are discarded.

## Data the server stores

| Data | Details |
|---|---|
| Account | username, display name, colour, time zone, Argon2id password hash, hashed refresh tokens |
| Locations | lat/lon, accuracy, altitude, speed, heading, time, battery, raw (un-pinned) position |
| Phones | platform, model, app version, last seen, hashed device token, web-push subscription (endpoint) |
| Places | family places, your arrivals/departures, activity-feed entries built from them |
| Wi-Fi hints | SSID + keyed hash of the BSSID (never the BSSID itself), for place confirmation |
| Avatar | re-encoded on upload to 256×256 PNG (EXIF/GPS removed; JPEG/PNG up to 4096 px, bomb-guarded) |
| Settings | push mutes, OwnTracks tracking preset, sharing pause |
| Server log | audit events (failed sign-in, rate limit hits) with username and IP; no coordinates, passwords or tokens |

## Outside services

| Service | Purpose | Sees |
|---|---|---|
| OpenFreeMap | online map tiles/fonts/styles (default) | phone IP, viewed area; nothing from Hearth |
| Protomaps | one-time private-map download, made **by the server** (admin only) | server IP, requested areas |
| FCM / Apple / Mozilla / Windows push | notification delivery | opaque endpoint + encrypted payload; no coordinates |
| Let's Encrypt (or another CA) and the domain's DNS provider | domain name and TLS certificate | server address, certificate name |
| OwnTracks app | background location from the phone to the family server | separate app; configured to talk only to the server |

The private map (Settings → Map) removes the OpenFreeMap contact entirely.

## Retention

- Locations, place events and the feed follow the family setting (7/30/90/365 days or keep
  everything; default 30; shortest non-zero setting wins across families), pruned every 6 h.
- Wi-Fi sightings: 14 days.
- Backups (see [operations.md](operations.md)): nightly `hearth-*.db.gz` and `config-*.tgz` 14 days, `pre-migrate-*.db`
  newest 3, `hearth.db.pre-restore.*` 14 days. A deleted account is gone from the live database
  at once (`secure_delete`) and from all copies within about 14 days.

## Rights

- **Pause** sharing; **Download my data** (`GET /api/v1/me/export`, JSON, 3 per hour); GPX/JSON export
  of your trail; **Clear history** for a range; **Delete my account**.
- Account deletion removes profile, photo, locations, place events, activity-feed entries about you,
  phones, tokens and sessions in one transaction; a family left empty is deleted with its places and
  feed; if you owned a family that still has members, ownership passes to the longest-standing member.
  What remains: older backups until they expire.

## Security

TLS (Let's Encrypt), Argon2id with a concurrency cap, short-lived JWTs with rotating refresh
tokens, per-user/per-IP rate limits, avatar and request-size limits, no coordinate logging.
