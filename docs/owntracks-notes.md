# OwnTracks HTTP-mode notes

How Hearth talks to OwnTracks, and why. The facts about the apps were read in their sources (December 2026):

- `owntracks/booklet` docs: `docs/tech/http.md`, `tech/json.md`, `features/card.md`, `features/remoteconfig.md`, `features/location.md`, `features/android.md`, `features/ios.md`, `features/friends.md`, `features/waypoints.md`
- `owntracks/ios` @ 5413984 (27.1.3, 2026-11-29): `OwnTracks/OwnTracks/{Connection.m, OwnTracking.m, OwnTracksAppDelegate.m, Settings.m, HTTP.plist, LocationManager.m}`, `CHANGELOG.md`
- `owntracks/android` @ 6341576 (2026-11-30): `project/app/src/main/java/org/owntracks/android/{net/http/HttpMessageProcessorEndpoint.kt, services/MessageProcessor.kt, model/messages/*, model/Parser.kt, ui/preferences/load/LoadViewModel.kt, preferences/*}`, `AndroidManifest.xml`
- `owntracks/recorder` `http.c` (reference HTTP-mode server)

"CONFIRMED" = read in code or booklet. Anything about OS behaviour (iOS/Android background execution) that is not in those sources is marked NOT CONFIRMED.

## Summary

| # | Question | iOS | Android |
|---|---|---|---|
| 1 | Location JSON, `t` values, headers | CONFIRMED (UA: NOT CONFIRMED, CFNetwork default) | CONFIRMED |
| 2 | Response = JSON array; friend keyed by `topic` | FALSE: keyed by `tid`; `topic` ignored. Array CONFIRMED | FALSE: keyed by `tid`; `topic` overwritten. Array CONFIRMED |
| 3 | `card` format / `face` | CONFIRMED (no size limit in code; booklet recommends 192x192) | CONFIRMED (no size limit in code) |
| 4a | `cmd reportLocation` honoured in HTTP mode | CONFIRMED with conditions: setting `cmd` ON (default OFF), `allowRemoteLocation` ON (default ON), monitoring Significant or Move | CONFIRMED: `cmd` ON (default ON) |
| 4b | `cmd setWaypoints` honoured in HTTP mode | CONFIRMED with conditions: `cmd` ON and `remoteConfiguration` ON (both default OFF) | CONFIRMED: `cmd` ON only (code does not check `remoteConfiguration` for setWaypoints) |
| 4c | `cmd setConfiguration` | CONFIRMED: needs `cmd` + `remoteConfiguration` | CONFIRMED: needs `cmd` + `remoteConfiguration` (default OFF) |
| 5 | Remote config / URL scheme | CONFIRMED but URL/file import is DISABLED by default (user must enable it in Settings) | CONFIRMED, works out of the box (user confirms import) |
| 6 | Server can remove a friend from the map | FALSE in HTTP mode (user can only delete locally; friend reappears on next response containing them) | FALSE in HTTP mode (`clear` is MQTT empty payload only; user can "clear contact" locally) |
| 7 | Monitoring modes / background | CONFIRMED values; OS behaviour after force-quit/reboot/LPM NOT CONFIRMED in sources | CONFIRMED values and boot autostart; Doze behaviour NOT CONFIRMED in sources (booklet: "may be delayed") |

## 1. Location JSON, triggers, headers

Fields (booklet `tech/json.md` plus app code). Both platforms: `_type`, `lat`, `lon` (float), `tst` (int epoch s, required, non-zero), `tid` (string), `acc`, `alt`, `vel` (km/h), `cog`, `vac` (ints), `batt` (int %), `bs` (0 unknown / 1 unplugged / 2 charging / 3 full), `t`, `m` (monitoring mode int), `created_at` (epoch s), `conn` (`w`/`m`/`o`), `inregions` (list), `topic` (HTTP only, see below), `SSID`/`BSSID` (when available).
- iOS (`OwnTracking.m` ~540-640, `Connection.m:361`): lat/lon with 6 decimals; `acc/alt/vac/vel/cog` omitted when zero; `topic` = `owntracks/<username>/<deviceId>` is added to every HTTP post; may also have `inrids`, `p`, `poi`, `tag`, `motionactivities`.
- Android (`MessageLocation.kt`, `HttpMessageProcessorEndpoint.kt:sendMessage`): also `_id` (random); `topic` set via `setTopicVisible()`; `lat`/`lon` always written. Ints are lenient on input (accepts `0.0`). `vel` is truncated km/h.
- Hearth must tolerate absent `acc/alt/vel/cog/batt/bs` and unknown extra keys. Android location with `alt/vel = 0` means unknown ("some devices always return 0").

`t` trigger values: `p` ping (background), `c` circular region enter/leave, `C` iOS +follow region, `b` iOS beacon, `u` user manual, `t` iOS timer (move mode), `v` iOS frequent-locations, `m` Android significant motion, `e` Android beacon region (code only), `r` response to a `reportLocation` cmd (both platforms; Android `ReportType.RESPONSE`). Missing `t` = automatic update. Android omits `t` for default. So `t:"r"` = "this fix was taken because a server `cmd reportLocation` was honoured". Note iOS can in principle also send `r` only after a cmd; Hearth maps `r` to `one_shot`.

Other types posted in HTTP mode (booklet `tech/http.md`: "all payloads"): `transition`, `lwt` (MQTT only in practice; the HTTP endpoint will normally not see it), `waypoint`, `waypoints`, `status`, `card` (iOS Create Card), `configuration`/`dump`, `steps`, `beacon`. Android additionally POSTs a `clear` as an **empty body** when the user taps "clear contact" on the map. Booklet `http.md`: "the length of the payload may be zero ... best to ignore zero-length payloads". The handler must answer an empty body with `200 []`, not 400.

Headers sent:
- iOS (`Connection.m:sendHTTP`): `Content-Type: application/json`, `Content-Length`, `X-Limit-U: <username>` (literal `user` if empty), `X-Limit-D: <deviceId>` (literal `device` if empty), `Authorization: Basic base64(user:pass)` only if the `auth` setting is ON (note: `auth` defaults to OFF in `HTTP.plist`; password from config only used then). Extra headers via `httpHeaders`. **User-Agent is not set in code**; it is the NSURLSession/CFNetwork default (`OwnTracks/<build> CFNetwork/... Darwin/...`) - NOT CONFIRMED exact format.
- Android (`HttpMessageProcessorEndpoint.kt`): `User-Agent: Owntracks-Android/<flavour>/<versionCode>` (e.g. `Owntracks-Android/gms/42000`, flavour from BuildConfig), `Content-Type: application/json; charset=utf-8`, `Authorization: Basic ...` only if **both** username and password are non-empty (credentials embedded in the URL also work), `X-Limit-U` if username non-empty, `X-Limit-D` if deviceId non-empty. HTTP/1.1 only, follows redirects, no retry-on-connection-failure.
- The URL may carry `?u=&d=` (Recorder only); Hearth should rely on Basic auth, not these headers (they are client-controlled).

Failure handling (matters for rate limiting): iOS treats only 2xx as delivered; **4xx shows a modal alert in the app and drops the queued message**; 5xx/network errors keep it queued. Android: any non-2xx = delivery failed, retried (up to 100000 attempts). So do not answer 429 for the 90 req/min limit casually on iOS (it loses data and pops an alert); prefer `200 []` with nothing stored, or 503 + Retry-After only for real overload. 401 on iOS also alerts.

## 2. Response body and friend keying

Both apps accept a 2xx body that is a JSON array of objects, or a single object (iOS: `validateMessagesData` then array or dict; Android `Parser.fromJson(InputStream)` tries `Array<MessageBase>` then single). An unparseable body is ignored (Android: logged, success; iOS: ignored). A non-object `_type` or unknown type is ignored. Booklet table (`http.md`): `location`, `cmd`, `card`, `transition` are consumed.

**Friend identity is `tid`, not `topic`:**
- iOS `Connection.m:oneMessage`: for every response element the app *synthesises* the topic `owntracks/http/<tid>` (or `owntracks/http/??` if no `tid`); `cmd` elements get the app's own topic. The payload `topic` field is never read. Friend = `Friend(topic: "owntracks/http/<tid>")`.
- Android `HttpMessageProcessorEndpoint.onFinalizeMessage`: `message.topic = "owntracks/http/" + trackerId` for location and card; everything else gets `"NOKEY"`. A location without `tid` but with `topic` passes validation (`MessageLocationDeserializer`) but is keyed `owntracks/http/null`.
- Consequences: (a) `tid` is mandatory on every friend location and card; (b) it must be **unique per friend device** within a recipient's response, else two people merge into one pin; (c) Android constrains `tid` to at most 2 alphanumeric chars (`StringMaxTwoAlphaNumericChars`, longer is truncated on own config; for incoming friends it is just a string, but keep it 2 chars); iOS shows it as initials; (d) Recorder (`http.c:508-538`) does the same: `tid` required, `topic` echoed informational.
- iOS ignores a friend location whose `tst` is not newer than the stored one, and ignores 0,0 coordinates. Android `ignoreStaleLocations` (days, default 0=off) discards stale incoming ones. A response repeating the same point is harmless.
- Required keys for a friend location: `_type,lat,lon,tst,tid` (Android hard-fails without them). Recommended: `acc,batt,bs`. `vel` is km/h integer on both.
- The requester's own device is not in the list; do not send it back.

## 3. Card

`{"_type":"card","tid":"BO","name":"Bob Example","face":"<base64>"}` (booklet `tech/json.md`: `tid` required, `name` and `face` optional). iOS (`OwnTracking.m:processFace`) base64-decodes `face` with no options (standard alphabet, no newlines, padded) into image data - any format iOS can render, not only PNG. Android stores the string (`Contact.face`) and decodes in the UI. **No size limit in either app**; booklet card.md recommends 192x192 PNG or JPEG, compressed, and warns about cellular data cost. A card is keyed by `tid` exactly like the location, and **must be re-sent only when changed**; both apps keep it. A card that arrives before any location creates the friend entry (iOS `friendWithTopic` creates it). Hearth sends a base64 PNG of 192x192 and at most 40 KB.

## 4. `cmd` in the HTTP response

The apps do not poll in HTTP mode (booklet `http.md`): a response is only seen when the app posts (location, manual publish, ping). So a pending ping is delivered at the **next post of that device** (up to the significant-change/ping interval, hours on a stationary iPhone), then the device answers with a `t:"r"` location **in a later POST** (iOS: via `reportLocation` selector; Android: `requestOnDemandLocationUpdate(RESPONSE)` single high-accuracy fix). It is not an instant ping.

iOS (`OwnTracksAppDelegate.m` ~1060-1130, `HTTP.plist`):
- Whole `cmd` branch requires setting `cmd` (`cmd_preference`) = true. **Default false.**
- `reportLocation` additionally requires `allowRemoteLocation` (default true) and monitoring mode Significant or Move (ignored in Manual/Quiet).
- `setWaypoints`, `clearWaypoints`, `setConfiguration` require `remoteConfiguration` (`allowremoteconfiguration_preference`, default false). Config keys `cmd`, `allowRemoteLocation`, `remoteConfiguration` ARE importable from `.otrc` / `setConfiguration` (`Settings.m` 535-571); only `allowConfigurationByURIAndConfigFile`, `allowIntentControl`, `intentAuthKey` are not (CHANGELOG 26.2.3).
- `setWaypoints` payload: `waypoints` must be an object `{"_type":"waypoints","waypoints":[...]}` (`performSetWaypoints`). iOS keys a waypoint by `desc` (booklet `json.md` notes; v27.1.2 fixed #920 deletion); an invalid lat/lon deletes it. Regions need non-empty `desc` and `rad > 0`. Sending it merges, so removed places must be deleted explicitly (invalid lat/lon on iOS) or by `clearWaypoints` first. Android keys by `tst` (unique) - so give each place a stable `desc` and stable `tst` (e.g. creation time, never changing).
- iOS shows no alert for HTTP-delivered setWaypoints (the alert dialog is only for file/URL import).

Android (`MessageProcessor.kt:668`): requires `cmd` (default **true**). In HTTP mode the topic check is skipped (`modeId == HTTP`). `reportLocation`: fix taken regardless of monitoring mode in code (booklet `location.md` claims Manual ignores it - conflict, code wins for Hearth: do not rely on either). `setWaypoints`: `waypointsRepo.importFromMessage`, no `remoteConfiguration` check. `setConfiguration`: needs `remoteConfiguration` (default false). Also `clearWaypoints`, `waypoints`, `status`.

Booklet `http.md` also lists `dump` and `reportSteps`. Hearth uses only `reportLocation` and `setWaypoints`.

Verdict: pings and phone-side regions work on both platforms in HTTP mode **only if the setup payload turns `cmd` (and for iOS `remoteConfiguration`) on**. The one-tap config can set these (they are importable). If the user later turns them off the feature silently stops; Hearth cannot detect it except by the absence of `t:"r"` posts. The PWA should describe a ping as "requested; delivered when the phone next checks in".

## 5. Remote config

`.otrc` is a JSON file with `_type:"configuration"` (booklet `features/remoteconfig.md`), imported by opening the file or via URL. Exact keys (booklet `tech/json.md`; Android `Preferences.kt`; iOS `Settings.m`):

| Setting | Key | Notes |
|---|---|---|
| mode | `mode` | `3` = HTTP, `0` = MQTT (int). Applied first; remaining keys then apply to the new mode |
| URL | `url` | full https URL |
| auth | `auth` | iOS: bool, **must be true** (default false). Android: key does not exist; auth implied by non-empty username AND password |
| username | `username` | also sent as `X-Limit-U` |
| password | `password` | |
| device | `deviceId` | iOS/Android; sent as `X-Limit-D`, also used for topic |
| tracker id | `tid` | max 2 alnum chars (Android truncates) |
| monitoring | `monitoring` | -1 quiet, 0 manual, 1 significant, 2 move (ints) |
| remote commands | `cmd`, `remoteConfiguration`, `allowRemoteLocation` (iOS) | bools |
| Android locator | `locatorInterval` (s, default 60), `locatorDisplacement` (m, default 500), `moveModeLocatorInterval` (s, default 10), `locatorPriority` (0-3, default none), `ping` (min, default 15), `autostartOnBoot` (default true) | iOS uses `locatorInterval/Displacement` as minTime/minDist in Move mode only (`LocationManager.m`); its HTTP.plist defaults are `mindist_preference=200`, `mintime_preference=180` (move mode) |
| other | `extendedData` (bool), `ignoreStaleLocations`, `ignoreInaccurateLocations`, `adapt`, `downgrade` (iOS) | |

MQTT-only keys (`host`, `port`, `tls`, `clientId`, `sub`, ...) are not exported/needed in HTTP mode. `.otrc` also accepts a `waypoints` array. See `protocol/fixtures/owntracks/config.otrc`.

URL form: `owntracks:///config?inline=<base64 of the JSON>` (three slashes, path `/config`). Android (`LoadViewModel.kt:205-224`, manifest filter `scheme=owntracks host="" path=/config`) splits the raw query, **URL-decodes with `URLDecoder` (so a literal `+` becomes a space and Android's base64 decoder then drops it, corrupting the payload)**, then `Base64.decode`; it also supports `?url=<https url of an .otrc>`. iOS (`OwnTracksAppDelegate.m:272-340`) uses `NSURLComponents.queryItems` (`+` stays `+`) then `initWithBase64EncodedString:options:0` (standard alphabet, padding required). So: **standard base64 with padding, then percent-encode the whole value (`+`->`%2B`, `/`->`%2F`, `=`->`%3D`)**. Fixture `config-url.txt` does this. Both show a confirmation/diff before applying.

**iOS gotcha (CHANGELOG 26.2.3):** `owntracks://` URLs and `.otrc` files are rejected with "URI or file configuration not allowed" unless the user has enabled `allowConfigurationByURIAndConfigFile` in the app's settings; that key cannot be set through a config import. Default is off. So on iOS the one-tap link does not work out of the box. The setup UI must give iOS users the manual path (typed URL, username, token, device id; plus `cmd`/`remoteConfiguration` toggles) and/or instruct enabling external configuration first. Android works directly (a `https://` page can link `owntracks:///config?...`; the QR code carries the same URL).

The password in the link is the device token. Treat the link/QR as a secret, short-lived in the UI (show once).

## 6. Removing a friend from the OwnTracks map

- MQTT: an empty payload on the friend's topic deletes the friend on iOS (`OwnTracking.m:90`) and the `clear` message type on Android (`MessageClear`, produced from an empty MQTT payload).
- HTTP: neither app can be told to drop a friend. iOS builds a JSON dict per array element and never produces an empty payload; there is no `clear` handling. Android parses `{"_type":"clear"}` into `MessageClear`, but `onFinalizeMessage` assigns it topic `NOKEY` so `contactsRepo.remove("NOKEY")` is a no-op.
- Hence: a friend that has been seen stays until the user deletes it on the phone (Android: map contact "clear"; iOS: friend list/UI) or the phone's `ignoreStaleLocations` (days; iOS hides friends older than N days from the list; Android only filters incoming messages) applies. If the server stops sending a paused/left member, the pin stays frozen at the last point. The PWA is authoritative. Hearth puts `ignoreStaleLocations` (1 day) in the setup config; a member who left can be removed by hand in OwnTracks.
- Also: Android's "clear contact" POSTs an **empty body** to the server (handler must accept).

## 7. Monitoring modes and background behaviour

Values (`json.md`, both platforms): `-1` Quiet (no automatic reports, no region events), `0` Manual (manual reports; region events still published; ignores `reportLocation` on iOS per code, Android per booklet only), `1` Significant (default), `2` Move.
- iOS Significant: `startMonitoringSignificantLocationChanges` (`LocationManager.m:303,445`): about 500 m and 5 min per Apple; **no update while stationary**, plus a periodic ping (`t:"p"`) via BGAppRefresh (`TASK_IDENTIFIER updateSituation`, OS-scheduled, booklet: "about every 10 minutes" at best in background, no guarantee). Region monitoring (waypoints with `rad`) wakes the app on enter/leave independent of mode (booklet `location.md`; not in Quiet). Move: continuous GPS (`startUpdatingLocation`, `allowsBackgroundLocationUpdates`), `locatorDisplacement`/`locatorInterval`, high battery use; `adapt` (min of no movement) and `downgrade` (% battery) auto-fall back to Significant. HTTP.plist default monitoring 1.
- iOS force-quit / reboot / Low Power Mode: the booklet and code say nothing beyond `applicationWillTerminate` posting a local notification "Please keep OwnTracks running to ensure the desired functionality" (`OwnTracksAppDelegate.m:241`). Known Apple behaviour (not in these sources, so NOT CONFIRMED here): after a user force-quit, significant-change relaunch and BGAppRefresh do not run until the user opens the app; after a reboot, significant-change/region monitoring can relaunch the app but only after a trigger; Low Power Mode throttles BG refresh. Plan for: iOS stationary members can be silent for many hours; treat 24 h freshness as the minimum and surface "no update since ..." without alarm. Phone-side regions (setWaypoints) are the best lever.
- Android Significant: balanced-power fused location request at `locatorInterval` (default 60 s) with `locatorDisplacement` (default 500 m, AND-relationship: nothing is reported if the device has not moved that far; so a stationary phone is silent except the WorkManager ping every `ping` minutes, default 15, minimum WorkManager periodic is 15). Move: 10 s high-accuracy, displacement ignored. Runs as a foreground service with a permanent notification (booklet `android.md`: required). `autostartOnBoot` default true: `StartBackgroundServiceReceiver` starts it on `BOOT_COMPLETED` / `MY_PACKAGE_REPLACED` (manifest has `RECEIVE_BOOT_COMPLETED`). Doze/App standby/vendor killers: booklet says "network access and background jobs are restricted... outgoing messages may be batched, delayed... HTTP mode more reliable", battery optimisation exemption recommended, vendor kills (dontkillmyapp). Force-stop from system settings stops the service until the app is opened (Android platform behaviour; not in these sources, NOT CONFIRMED here).
- Recommended HTTP-mode config: `monitoring:1`, Android `locatorInterval:300`, `locatorDisplacement:200` (so a 200 m move reports within ~5 min instead of waiting for 500 m), `ping:15`, `autostartOnBoot:true`, `cmd:true`, `remoteConfiguration:true`, `extendedData:true` (gives `conn`, `m`, `SSID`). Home/school regions via `setWaypoints` for fast arrival events.

## 7a. iOS follow region (breadcrumbs without GPS)

OwnTracks iOS in Significant mode (monitoring 1) only reports on Apple's significant-change events
(cell-tower based, often every 500 m to several km). To get denser points without GPS, Hearth adds one
"follow region" waypoint for iOS devices only (`owntracks-ios`), as the last entry of the `setWaypoints`
set (verified in owntracks/ios `OwnTracksAppDelegate.m` and `coredata/Region+CoreDataClass.m`):

- A waypoint whose `desc` starts with `+` is the follow region. The number after it is N seconds
  (default 30). Hearth sends `{"_type":"waypoint","desc":"+30","lat":..,"lon":..,"rad":50,"tst":1700000000}`;
  lat/lon is the user's last known location, else the first place, else 0 (OwnTracks re-centres it).
- After every published location OwnTracks moves the region to the new position with radius
  `max(speed * N, 50)` m when speed is known (>= 0), else `max(horizontalAccuracy, 50)` m, and restarts
  monitoring it.
- When iOS reports an exit of the region (low-power Wi-Fi/cell region monitoring) and the phone is not
  in Move mode, OwnTracks publishes its current location with trigger `t:"C"`. No user notification is
  shown for follow regions. `C` is an ordinary location post for Hearth (shown as "moved (follow zone)").
- iOS allows 20 monitored regions per app. The follow region is always sent; with 20 or more applicable
  places only the 19 nearest to the user's last location are sent (ID order when no location is known).
- The waypoint is never stored server-side and is not a place. The places hash of iOS devices includes a
  follow-region version marker, so each iPhone gets `clearWaypoints` + `setWaypoints` once after an
  upgrade; the Android hash input is unchanged.
- The Regions list in OwnTracks on the phone shows an entry "+30"; deleting it stops the effect until the
  next sync (the phone does not re-send until the places hash changes).

## 7b. iOS GPS bursts (accurate points without Move mode's battery cost)

Significant mode on iOS never turns GPS on: its fixes come from cell towers and Wi-Fi (65 m to several
km off). The follow region (7a) gives more reports, but each one publishes that same cached fix, and so
does `reportLocation` (`OwnTracksAppDelegate.m reportLocation`: `[LocationManager sharedInstance].location`,
trigger `r`). Move mode has GPS but keeps it on continuously (`desiredAccuracy` Best, `distanceFilter`
none, `pausesLocationUpdatesAutomatically` NO), several times the Android app's battery use.

OwnTracks applies `setConfiguration` silently (`performSetConfiguration` → `Settings fromDictionary`; the
`monitoring` key sets `LocationManager.monitoring` immediately; keys are applied in the order
`locatorDisplacement`, `locatorInterval`, `monitoring`, so the Move-mode timer uses the new interval), and
every post carries `m` (the mode at publish time) and, with motion permission, `motionactivities` (Core
Motion: `stationary`, `walking`, `running`, `cycling`, `automotive`). Hearth runs a controller on the
server (`server/internal/api/ios_bursts.go`), for iPhones whose settings use significant mode only:

- **Start** (response to a significant-mode report that is not GPS-grade and not pinned by Wi-Fi):
  `setConfiguration {monitoring:2, locatorDisplacement:50, locatorInterval:10}` when
  - a ping is waiting (always; a ping burst that found no fix is retried after 2 min at the earliest), or
  - the report shows the phone is clearly elsewhere (further than both accuracies + 500 m from the
    last GPS fix, or no GPS fix known, or Core Motion says walking/running/cycling/automotive), or it
    is weaker evidence (outside the last fix's circle: both accuracies + 30 m; or a `C` follow-region
    exit, `c` region event or `v` visit, unless Core Motion says stationary) and the back-off has passed,
  - and at least the gap has passed since the last burst (half the preset's `locatorInterval`: Balanced
    150 s, Precise 60 s, Battery saver 450 s), the daily GPS budget is not spent (Balanced 20 min,
    Precise 40, Battery saver 10; UTC day) and the battery is not below `downgrade` while not charging.
- **GPS while moving** (Balanced, Precise and custom settings reporting at least every 5 min; not
  Battery saver): when the burst's fix shows movement (see below), or a significant-mode report is
  already GPS-grade and shows movement (iOS shares GPS another app has on; no burst is needed then),
  the phone stays in (or switches to) Move mode with
  `setConfiguration {monitoring:2, locatorDisplacement: by speed, locatorInterval:60}`: 50 m below
  25 km/h, the preset's distance (200 m Balanced, 100 m Precise) from 36 km/h, resent only when the
  band changes (`devices.session_disp`, migration 0013). Move mode runs GPS continuously whatever the
  distance (`LocationManager.m` only drops fixes closer than `minDist`), so 50 m costs uploads, not
  GPS; 200 m cuts every corner of a bike ride. The phone keeps the last
  distance for Move mode it re-enters by itself after `adapt` (also when its posts fail). At least the
  detail the Android app gives (on Android the fused provider reports GNSS fixes every `locatorDisplacement` metres while
  moving). The session ends
  (`monitoring:1`) when the reports show no movement for 120 s (no fix further than 50 m plus both
  accuracies from the last confirmed position; 60 s when Core Motion says stationary or the phone is
  on a place's Wi-Fi), on low battery, with a daily safety cap of 4 h, or when the phone leaves Move
  mode by itself. Session fixes worse than 60 m are hidden. So GPS runs while moving and never while
  still, like Android; Battery saver keeps short bursts only.
- **End** (Battery saver, or a burst that found no movement): the first fresh (≤ 60 s old) fix with
  accuracy ≤ 30 m, or a report pinned to a place by Wi-Fi, gets
  `setConfiguration {monitoring:1, locatorDisplacement, locatorInterval}` (the preset's).
  GPS typically runs 5-20 s. No fix after 45 s (75 s for a ping) also ends the burst. A Move-mode post
  the server did not ask for (on-phone fall-back, or set by hand) is treated as a burst and ended the
  same way: Hearth manages the mode, Live is the way to keep GPS on.
- **Back-off**: a burst whose fix is where the phone was (within both accuracies, at least 50 m, no
  speed ≥ 1 m/s, no moving Core Motion activity) or that found no fix doubles the wait for the next
  weak-evidence burst (gap × 2^n, at most 1 h). A burst that found movement resets it.
- **Lost answers**: a burst the phone never reported from in Move mode is over after 150 s
  (`ignored`); the start command is re-sent when the phone still reports significant mode 20 s after
  it. Three ignored bursts in a row (remote configuration off on the phone) pause bursts for a day;
  any Move-mode report resets the count. On the phone, `adapt`
  is at least 2 for iPhones in significant mode (`otSent`, payload version 4): Move mode falls back by
  itself after 2 min without movement inside the follow region, and `downgrade` (20 %) still applies.
  (OwnTracks then flips back to Move on its next report, `adapted` flag; Hearth ends that burst.)
- **What is shown**: the report that started a burst is stored as *pending* (`locations.coarse` 2,
  hidden). A GPS fix replaces it for good (`coarse` 1); a burst without a fix shows it (`coarse` 0); a
  phone that goes quiet has it shown by a once-a-minute sweep after 2 min. Without a burst, a report
  consistent with the last GPS fix is pinned to it (`raw_lat/raw_lon` keep the phone's own fix, like
  Wi-Fi anchoring), and an inconsistent report within the gap is hidden (the next report after the
  gap brings a GPS fix). With the budget spent or a low battery everything is shown as before (the
  server-side coarse threshold still applies). A ping is answered by the burst's fix, never by the
  cached `r` fix unless it is GPS-grade and fresh.
- Settings → Phones shows, per iPhone, the mode of the latest report, bursts and GPS time today, the
  budget, the last result and any back-off (`gps_bursts` in `GET /me/device-tokens`).

Expected cost: like Android, GPS runs while moving (plus up to 2 min after stopping) and not while
still; significant-change and region monitoring cost next to nothing. Battery saver: ~10-15 s of GPS
per burst, at most one burst per 7.5 min while moving.

### SSID / BSSID handling

- With `extendedData:true` OwnTracks adds `SSID` and `BSSID` to location messages when the OS lets the
  app read the connected network. Android needs location permission (and may report the placeholder
  `02:00:00:00:00:00` or `<unknown ssid>` when it hides it); iOS only reports it in some cases (needs the
  Wi-Fi-information entitlement and location authorisation).
- Key case: Android sends `SSID`/`BSSID`, iOS (OwnTracking.m, `NEHotspotNetwork.fetchCurrent`) sends
  lowercase `ssid`/`bssid`; both carry `conn` (`w`/`m`/`o`). Go's `encoding/json` matches case-insensitively,
  and a test pins it. iOS only returns the network with location authorisation **Always** and **Precise
  Location** on (Apple requirement).
- Apple's BSSID drops leading zeros per octet (`0:1a:2b:3:4:5`). Hearth normalises (trim, lowercase, `:` or
  `-`, exactly 6 octets of 1-2 hex digits, zero-padded) so a router hashes identically from both platforms.
- Hearth reads `SSID`/`BSSID` in `ownTracksIn`, ignores empty, malformed, all-zero and `02:00:00:00:00:00`
  values, normalises the BSSID as above and stores only `HMAC-SHA256(HMAC(JWT_SECRET, "hearth-wifi-v1"), bssid)`
  (`locations.wifi_hash`). The raw BSSID is never stored or logged; the SSID is kept only as the label of
  sightings (14 days) and of added anchors.
- A point whose hash matches an anchor of a place in the user's family is pinned to the place centre
  (accuracy = place radius); the phone's own fix is kept in `locations.raw_lat/raw_lon` (history,
  timeline, last location and GPX export all use the pinned position). Place evaluation treats the point as
  inside that place: it enters immediately and can never exit while anchored. Everything else (no Wi-Fi
  info, other networks) follows the unchanged rules.

## 7c. Android GPS chain (accurate points while moving, fail-safe)

Android 16 QPR1 stopped using GNSS for balanced-power requests (OwnTracks #2155; OwnTracks 2.6.0 only
uses GNSS in Significant mode with the opt-in `useGNSSInSignificantMonitoringMode`), so an Android 16 phone gave
Wi-Fi/cell points minutes apart on foot.
Move mode (`HighAccuracy` every `moveModeLocatorInterval`) has GNSS, but the Android app has no
on-phone fall-back like iOS `adapt`/`downgrade`: a phone that lost its connection mid-trip would keep
GPS on until it reached the server again.

Hearth leaves the phone in Significant mode and chains single fixes instead
(`server/internal/api/android_chain.go`): `cmd reportLocation` makes OwnTracks call
`getCurrentLocation(PRIORITY_HIGH_ACCURACY, maxUpdateAge 5 s)` once (`GMSLocationProviderClient`
`singleHighAccuracyLocation`) and post the fix with `t:"r"`; GPS is released after it. While the
reports show movement, every response carries the next `reportLocation`, held up to 5 s
(`chainHoldDefault`; OkHttp's default read timeout is 10 s and OwnTracks only sets the connect
timeout). The hold depends on the speed of the last GPS-grade fix (`chainHoldFor`): 20 m / speed
minus ~3 s for the fix itself, between 1 and 5 s. Walking (or unknown speed) keeps 5 s, a fix about
every 7 s (~10 m); a bike at 4-5 m/s gets 1-2 s, a fix about every 4-5 s (~20 m) instead of the
35-55 m that drew curves as zigzags; a car gets 1 s (~3-4 s, 40-50 m). GPS then stays on for most
of a fast trip, so a ride costs more battery than before; standing still is unaffected.
Getting a fresh fix takes most phones several seconds, so in practice single fixes come about every
9 s however short the hold is.

Two rules catch the edges of a trip. A chain that found a real trip (fixes 150 m from its start) and
stopped away from the member's places lingers for up to 10 min with a 7 s hold (a fix about every 15 s,
`chainLingerSecs`/`chainLingerHold`), so leaving again after a short stop is picked up within seconds;
Wi-Fi anchoring or being at a place still ends it after 1-2 min. And a report at a place with Wi-Fi
anchors that shows mobile data or another network (the `offWifiOf` rule used for place exits) starts a
chain at once; a Wi-Fi flap that goes nowhere ends after 2 min with the usual doubling back-off. A
`t:"r"` answer does not count as leaving: the server asked for it (the confirming fix after a Move phase
often arrives on mobile data just before Wi-Fi reconnects).

- **Start**: a fresh (≤ 60 s) report, not pinned by a place's Wi-Fi, battery not below `downgrade`,
  that shows movement: a GPS-grade fix with speed ≥ 1 m/s, no GPS fix known yet, or further than
  max(150 m, both accuracies) from the last GPS fix (Wi-Fi/cell jitter indoors reaches 50–100 m); not during the back-off unless it is a GPS fix with
  speed; within the 4 h daily cap (shared `session_*` columns of `devices`).
- **Stop**: 120 s without movement (60 s on a place's Wi-Fi), low battery, the daily cap, sharing
  paused, or settings without chains (Battery saver, Live). A chain that never confirmed movement backs
  the next start off 150 s, doubling to 1 h.
- **Indoor drift is not a trip.** Indoors GPS jumps tens of metres, often with speed ≥ 1 m/s. Until a chain's fixes are
  150 m (minus accuracy) from its start (the first GPS fix), only getting at least 10 m farther from
  the start counts as movement, so drift ends the chain after 120 s; and a chain that never got
  150 m away counts as a false start (back-off) even if it "moved" (migration 0014:
  `session_start_lat/lon`, `session_far_m`).
- **Fail-safe**: a post that gets no response asks for no further fix, so GPS stops within one fix
  wherever the connection breaks (no VPN, no signal, server down). A chain with no answer for 120 s
  counts as ended; a replayed (stale) `t:"r"` point never continues one. The next fresh report that
  shows movement starts a new chain.
- Chain answers are stored as source `owntracks`; only while a ping is pending is a `t:"r"` point a
  `one_shot` (ping answer). A pending ping's own `reportLocation` replaces the chain's (no hold then).

### Move phase (continuous GPS during a confirmed trip, migration 0015)

A chain gives a fix every ~9 s at best, and each single fix is a fresh GPS start, so neighbours
scatter 20–40 m. Continuous GPS (OwnTracks Move mode) gives
a fix every few seconds from a GPS that keeps tracking, which is both denser and smoother, at about
the same battery as a chain that runs GPS most of the time anyway. Facts from OwnTracks Android
(f87ea71): `setConfiguration` needs `remoteConfiguration`, changes only the keys sent, applies
silently and at once (`setupLocationRequest`), and repeating it is a no-op; commands in one response
run in order; every location post carries `m` (with `extendedData`, which Hearth pins); queued posts
keep their original `tst` and `m` and are retried FIFO (1 s doubling to 120 s; responses to them are
still applied); Move mode is `moveModeLocatorInterval` with HighAccuracy and no distance filter, and
**nothing on the phone ever leaves it** (it survives reboot). The notification's "change monitoring"
button cycles Move → Quiet.

- **Start**: a running chain whose fixes got 150 m from its start, with movement in the last 120 s,
  battery above `downgrade`, a phone that sends `m`, at least 60 s after the previous Move phase
  ended and, after a stop within the same trip, 150 m from where it ended (so a stroll or a crawling
  jam does not switch modes every few minutes); the interval comes from the fix's speed, or the
  trip's pace so far for a fix without speed: `setConfiguration {monitoring: 2, moveModeLocatorInterval: 3}` at ≥ 2.5 m/s, 5 on foot
  (switches to 3 when speeding up, never back within a trip). The chain keeps asking for fixes until
  a post confirms Move mode; then responses carry no `reportLocation` and are not held.
- **Reconciling**: `m` counts only from fresh posts recorded after the post whose answer carried the
  last mode command (`chain_move_cmd_rec`, phone clock): queued posts and fixes taken before the phone
  applied a command carry the old mode. Such a post showing the wrong mode gets the command again
  (repeating it is a no-op on the phone): a lost start is repeated with every answer; after a Move
  phase, Significant mode stays pending (`chain_move_revert_at`) and is repeated with every newer
  post that still shows `m = 2`, whatever happens meanwhile (pause, preset change, lost answers),
  until a newer post shows otherwise, for as long as that takes (a phone that ignores it costs a few
  bytes per answer; giving up could leave GPS on for good after a long silence). A settings delivery
  that switches a phone in Move mode to Significant mode (Live ended, a custom Move preset changed)
  is tracked the same way, also when it went out with a queued or non-location post (the post's `m`,
  else the last mode seen). If the phone's clock is set back, a fresh
  post a minute after the command also counts. Answers carrying a mode command are never held (the
  hold sits near OkHttp's 10 s read timeout).
- **Not confirmed in 30 s** (remote configuration off): Significant mode is sent and the trip stays a
  chain; Move mode is not tried again until the next trip. Phones that send no `m` never get Move
  mode (a lost revert could not be detected).
- **End**: 120 s without movement, 60 s still on a place's Wi-Fi (not on a single anchored post: at
  the edge of the Wi-Fi it flickers while the member still moves), battery, the 4 h daily cap,
  sharing paused, settings without chains, or the chain's lost rule (no fresh post for 120 s):
  `setConfiguration {monitoring: 1, moveModeLocatorInterval: <preset>}`, last in the response (after
  a settings delivery), always followed by a `reportLocation`: the phone posts one fix in Significant
  mode at once, which confirms the switch (a phone standing still at a place would otherwise be
  silent until its 15 min ping, indistinguishable from a lost answer) and, away from places, carries
  on the linger. A Live preset (monitoring 2) is left to its own settings. After a confirmed trip only displacement counts as movement (more than
  max(50 m, both accuracies) from the last confirmed position): with a fix every 3 s, indoor GPS
  jitter with spurious speed would otherwise keep a parked phone in Move mode for hours.
- **The member's own choice**: a newer post with `m ≠ 2` after confirmation (or Manual/Quiet at any
  time) ends the Move phase for the trip without a command; the trip continues as a chain. Move mode
  chosen by hand (no Hearth phase pending) gets no Move phase of ours and no chain fixes.
- **Lost contact**: a phone in a requested Move mode, or with Significant mode still pending, whose
  last post of any kind is 5 min old and whose token is valid gets one web push (to its own member,
  battery notifications group; push travels outside the VPN) explaining how to choose Significant
  changes by hand (the map's mode button; the notification's button cycles Move → Quiet). The first
  post that gets through switches it back anyway. A revoked phone in Move mode cannot be reached at
  all: switch it by hand.
- Settings deliveries in the same response (also for transitions) would otherwise switch a phone in
  its Move phase back: the Move command is appended after them.

### Silent phones (migration 0017)

In Quiet mode OwnTracks (Android) sends nothing except a report the member asks for by hand: also no pings,
and nothing is queued ("message suppressed by monitoring settings: quiet" in its log). The mode button of
the permanent notification steps Quiet → Manual → Significant → Move → Quiet without asking, so two taps end
the tracking. The server cannot undo it, because commands only travel in answers to posts.

`silent_watch.go` therefore looks once a minute for Android phones without a post of any kind (the
token's `last_used_at`) for 4 × `ping` (60 min by default, at least 60) and sends the member one web push per
silence (`phone_silent`, battery notifications group). Not between 22:00 and 07:00 in the member's time zone
(the alert waits), not in the first 30 min after a server start, not while sharing is paused, and not when
the lost-contact alert of the Move phase was sent for the same silence. iPhones are left out: a still one
posts nothing for hours.

### Departures (motion sensor and short interval, migration 0016)

Move mode records a trip well (a fix every 3 s), but the trip has to be noticed first. Between trips
Significant mode looks at most once per `locatorInterval` (300 s, pegged) and nothing else wakes the app,
so without the rules below a trip begins about a kilometre late by bike and several by car. Facts from the
v2.6.0 source:

- `experimentalFeatures: requestLocationOnSignificantMotion` registers Android's significant-motion
  sensor (a very low-power wake-up sensor). When it fires, the app takes one `getCurrentLocation` fix and
  posts it with `t:"m"`, at most once per `locatorInterval` (with the pegged fastest interval).
- In `setConfiguration` the value must be a **comma-separated string**: `MessageConfiguration` drops
  JSON arrays silently. It replaces the whole list of experimental features.

What Hearth does:

- The feature is on for Android with settings that record trips (not Battery saver or Live).
- A fresh `t:"m"` report away from a place's Wi-Fi starts a chain at once. The usual back-off for
  chains that went nowhere applies; a GPS fix with speed, or 150 m from the last one, breaks it.
- The rate limit alone would leave a hole: walking about just before leaving uses up the report. So
  a motion report is answered with `locatorInterval: 60` (`watchIntervalSecs`); after 10 min without
  motion reports or a trip, the next post (the 15 min ping at the latest) gets the normal interval
  back, sent twice in case an answer is lost. A phone lying still therefore costs nothing extra; one
  being carried takes at most one GPS fix a minute.
- During a chain, a report that is not its answer no longer gets a `reportLocation` of its own while
  the answer is on its way (25 s): each used to start a second loop of fixes next to the first.
- The confirming answer after a Move phase may reuse the fix of the post that got the command (same
  `tst`); it counts, as its `m` is current.

### Drawing the route (GET /members/{uid}/history)

The history endpoint cleans the route before it is drawn (`server/internal/geo/track.go`; raw points
stay stored and in GPX/JSON exports). While cycling with a GPS chain, GPS fixes with speed (4–8 m)
alternate with the phone's own Wi-Fi/cell positions (no speed, 13–45 m), single GPS fixes land 100+ m
off and come back, and a chain still running at the destination draws a knot.

- A position without speed, worse than 15 m and 1.5× a GPS-grade fix (speed, ≤ 20 m) within 30 s, is dropped.
- A fix more than max(30 m, 2× its accuracy) off the line through its neighbours (≤ 90 s apart) that
  more than doubles the way is a spike and is dropped (two passes); real corners are kept.
- Fixes staying within max(35 m, accuracy) of their centroid for ≥ 60 s, whose halves have the same
  centre (± 20 m, so a slow walk is not one), are drawn as one position at their first and last time.
- Downsampling (max_points) uses Douglas–Peucker at 5/10/25 m instead of one point per 5 minutes,
  which reduced a day with a GPS chain (a point every 7 s) to straight lines.

## 8. Settings pushed from the PWA

- `setConfiguration` **merges per key**: Android `Preferences.importConfiguration` only applies keys present in the message, and iOS `Settings fromDictionary:` likewise. The server therefore always sends the full allow-listed set (`monitoring`, `locatorDisplacement`, `locatorInterval`, `moveModeLocatorInterval`, `ping`, `ignoreInaccurateLocations`, `downgrade`, `adapt`, `reverseGeocodeProvider`) and never a connection key (`mode`, `url`, `auth`, `username`, `password`, `deviceId`, `tid`, `cmd`, `remoteConfiguration`, `allowRemoteLocation`). It also always sends the fixed switches Hearth depends on (`extendedData: true`, `autostartOnBoot: true`, `ignoreStaleLocations: 1`, and since payload version 5 Android's `pegLocatorFastestIntervalToInterval: true`, not user-editable), so a phone where one was switched off is repaired by the next delivery. The settings hash includes a payload version (`otPayloadVersion`); bumping it makes every phone receive the new payload once (for example version 5: `pegLocatorFastestIntervalToInterval`, so a still Android phone stops taking every position other apps request; version 6: the motion sensor). Keys the other platform does not know are ignored (`downgrade`/`adapt` are iOS-only, `ping` Android-only). `locatorDisplacement`/`locatorInterval` are not Android-only: iOS uses them as the minimum distance/time between fixes in Move mode (`LocationManager.m`), but they have no effect in Significant mode.
- **`reverseGeocodeProvider`** (Android, `None`/`Device`/`OpenCage`): Hearth sets `None` in the setup payload and every `setConfiguration` so coordinates never go to Google's geocoder. iOS has no such key (only the user's own reverse-geocode toggle).
- **`ignoreInaccurateLocations`, per platform (payload version 3).** The user-facing value (default 250, 0 to 1000, 0 = off; stored per device, shown by the settings API) is the **server-side** coarse threshold for both platforms (see "Server-side coarse filter" below). Android is also sent the value so the phone drops those fixes itself (saves uploads, no follow-region issue). **iOS is always sent 0** in the setup payload and every `setConfiguration`: OwnTracks iOS `publishLocation` returns early for an inaccurate fix *before* it re-centres the "+30" follow region (section 7a), so after one coarse fix the phone is outside the stale region and no further exit fires, and the breadcrumbs stop. `otSent` applies this and the settings hash is computed from what is actually sent, so changing the threshold of an iPhone is never "pending". `otPayloadVersion` 3 made every phone receive the new payload once; the legacy baseline (never configured, hash empty) is hashed with payload version 1 so an iPhone that was never configured is also repaired once.
- **Server-side coarse filter.** An OwnTracks location whose `acc` is greater than the device's threshold (and > 0) and which is not Wi-Fi anchored (anchored points are pinned to the place with the place radius as accuracy) is stored with `locations.coarse = 1` (migration 0010) and has no position effects: no place evaluation or events, no Wi-Fi sighting, no off-Wi-Fi exit, not the member's last location (`GetLastLocation`), not in history/GPX/member JSON export (`GetHistory`), not in the friend locations sent to other phones, and it does not fulfil a ping (a one_shot reply that is too inaccurate leaves the ping pending so the phone is asked again). It does count as a sign of life: device last seen, battery (and the low-battery alert), last trigger and Wi-Fi diagnostics are updated. The member's "last seen" therefore moves while the shown position keeps its old age. Coarse rows are in the account export (`/me/export`, `coarse: true`). Points posted by the web app or the engine API are never coarse; a missing `acc` is never coarse.
- **`ignoreInaccurateLocations: 250`** is in the setup payload and every preset: indoor Wi-Fi/cell-tower fixes hundreds of metres off looked like trips. Editable in Advanced (0 to 1000, 0 = off). Phones that never received a `setConfiguration` (stored hash empty) are compared with the old defaults (`ignoreInaccurateLocations` 0), so every existing phone gets one `setConfiguration` after the upgrade; phones connected afterwards carry the value in the setup payload and get nothing.
- Delivery is per device (`devices.owntracks_settings_hash`), only when the effective settings changed; the phone sees it on its next post. Live mode (`monitoring 2`) reverts to Balanced on the first post after `owntracks_live_until`.
