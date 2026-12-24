# Hearth — Family User Guide

Hearth lets your family see each other on a private map — running on **your own server**.
No subscriptions, no ads, no data sold.

## What you need

- The family server set up by the family admin — see the [README](../README.md) and [installation.md](installation.md).
- A phone that can reach the server (over the internet, or if the admin chose a private setup, on the
  home Wi-Fi or the family VPN).
- Two free apps: the **Hearth web app** (installed from the browser, no app store) and **OwnTracks**
  (App Store / Google Play), which shares your location in the background. Android and iPhone work
  the same way.

## Install Hearth (2 minutes)

Open `https://hearth.example.org/app` on your phone, then:

- **iPhone (iOS 16.4 or newer):** in **Safari** tap **Share → Add to Home Screen**, then open Hearth
  from the Home Screen icon. (Notifications only work in the Home Screen app, not in a Safari tab.)
- **Android:** in **Chrome** tap **Install app** (or ⋮ → **Add to Home screen**), then open Hearth from
  the icon.

Hearth shows a short install guide if you open it in the browser first. Then: **Create account** (or
open the invite link you were sent), and allow **notifications** when asked — that's how arrivals,
low-battery alerts and "where are you?" pings reach you.

## Background sharing (OwnTracks)

Hearth itself only shares while it's open. To keep your family up to date when your phone is in your
pocket, connect **OwnTracks** once: **Settings → Phones → Connect a phone** walks you through it (see
[Connect your phone](#connect-your-phone-owntracks) below). Then check, on both platforms:

- Location for OwnTracks: **Always** (iPhone) / **Allow all the time** (Android), and **Precise** on.
- Android: OwnTracks battery usage **Unrestricted**. Samsung, Xiaomi, OnePlus and others have extra
  "battery killer" settings — see [oem-battery.md](oem-battery.md) (Samsung: also add OwnTracks to *Never sleeping apps*).
- iPhone: **Background App Refresh** on for OwnTracks.
- Don't swipe OwnTracks away in the app switcher; it is designed to sleep cheaply in the background.

## Create your account and your family

Open the web app and choose **New to Hearth**. Enter your name, a username (3–32 letters, numbers,
`.` `_` `-`) and a password of at least 10 characters (the eye button shows it), then tap
**Create account**. If a username is taken, Hearth says so and you pick another. If the server runs
in invite-only mode (`REGISTRATION=invite`), the form also has an **Invite code** field: enter the
code a family member gave you (Settings → Invite) and you are put straight into that family. The first
person on a brand-new server does not need one.

New accounts are not in a family yet, so Hearth shows **Welcome** instead of a map:

- **Create a family** — give it a name (tap *Home* or *Our Family* to use a suggestion), then tap
  **Create family**. You become its owner. Hearth then shows your first invite (see below).
- **Join with a code** — if someone already started a family, see "Join a family".

## Invite your family

Only the family **owner** can invite. Go to **Settings → Family → Invite a family member** (or
finish creating the family and the invite appears right away). Hearth shows:

- a **QR code** and an 8-character **code** (tap the code to copy it),
- **Share invite link** — opens your phone's share sheet (Messages, WhatsApp, …); on a computer it
  copies the link instead. **Copy link** always copies it.
- how long it lasts: invites expire after **7 days** and **work once** — the person who joins uses
  it up. Creating a new code replaces the old one, so make one invite per person.

Everyone in the family sees each other's location, so only invite people you trust. Settings →
Family also lists everyone with their role; the owner can remove someone with the bin button.

## Join a family

1. Open the invite link (or scan the QR code with the phone camera). Hearth shows **Invited to
   family** with the family's name and how long the invite is valid.
2. Not signed in yet? Tap **Create account & join** (or **I already have an account** to sign
   in). Your invite is remembered, so after creating the account you land straight back on the
   invite.
3. Tap **Join <family name>**. You arrive on the family map.

No link? Open the app, choose **Join with a code** (or go to `/app/join`) and type the 8-character
code — spaces and lower case are fine, and pasting a whole link works too. Hearth previews the
family as soon as the eighth character is in.

If it says **This invite code has expired or was already used**, ask the owner for a fresh invite
in Settings → Family. If it says you are already a member, tap **Open the map**.

## Connect your phone (OwnTracks)

Hearth reads your location from the free **OwnTracks** app. In the web app open
**Settings → Phones → Connect a phone** and follow the steps; each step is also written out here.

1. **Choose your phone** (iPhone or Android) and give it a name. If you already have a phone of
   that type connected, Hearth warns you that the new one replaces it (the old one stops sharing).
2. **Install OwnTracks**: App Store (iPhone) or Google Play / F-Droid (Android). Open it once, then
   tap **I have OwnTracks** in Hearth.
3. **Set it up.** Hearth now shows your setup. The phone password is a secret and is shown only
   once, so finish before you leave the screen (Hearth asks before you leave).
   - **Android:** tap **Open in OwnTracks** and accept the import. Setting up a different phone?
     Scan the QR code with its camera.
   - **iPhone:** first, in OwnTracks open **Settings → Advanced** and turn on **Allow remote
     configuration by URL** (external configuration). It is off by default and cannot be switched
     on by a link. Then tap **Open in OwnTracks** (or scan the QR code).
   - **By hand (either phone):** open **Enter it by hand**. In OwnTracks **Settings → Connection**
     set Mode HTTP and copy in the URL, username, password, device ID and tracker ID shown (tap the
     copy button next to each; the eye button reveals the password). Switch on the listed options
     (remote commands, remote configuration) and set monitoring as shown.
4. **Send a first location.** Open OwnTracks and tap the **publish** (upload) button. On an iPhone
   also set monitoring to **Significant** or **Move**. Hearth updates by itself and shows
   **You are on the map**; tap **Show me on the map**.

**Lost or replaced phone?** Go to **Settings → Phones**, tap the bin next to the phone and choose
**Revoke phone**. It stops being able to share immediately. You can connect a new phone any time.

### Tracking: how often your phone reports

**Settings → Phones → *your phone* → Tracking** changes how often that phone shares its location,
without opening OwnTracks. Pick a preset:

- **Battery saver**: about every 500 m or 15 minutes. Lowest battery use.
- **Balanced** (default): about every 200 m or 5 minutes.
- **Precise**: about every 100 m or 2 minutes. Uses noticeably more battery.
- **Live for 1, 2, 4 or 8 hours**: continuous tracking, for example while someone is travelling. It uses
  a lot of battery and Hearth switches back to Balanced by itself when the time is up.

The status line shows *Waiting for phone…* until the phone next checks in with Hearth, then *Sent* and
*Active since*. **Advanced** has the individual numbers (distance, interval, heartbeat, ignoring
inaccurate fixes) with their allowed ranges and **Reset to Balanced**. Hearth can only change these
tracking settings, never the connection to your account. With every change it also switches three
OwnTracks options back on if they were turned off: sending the Wi-Fi name (*extended data*), starting after
a restart, and hiding friends not seen for a day. On Android it also sets the *experimental features* list to
just the motion sensor described below.

#### What happens during a trip

With **Balanced** and **Precise**, Hearth turns GPS on when you travel and off again when you stop, so
a route follows the streets without draining the battery the rest of the day.

- **Android:** OwnTracks notices with the phone's motion sensor that you start to move and takes one
  location check. If you are really going somewhere, Hearth switches OwnTracks to *Move* mode: a point
  every 3 seconds by bike or car, every 5 seconds on foot. About 2 minutes after you stop it switches back
  to *Significant changes*. You see the mode change in OwnTracks' notification; that is normal. While you
  carry the phone around, also at home, the sensor can trigger a short check now and then, at most about once
  a minute. A phone that lies still does nothing extra.
- **iPhone:** in its normal mode OwnTracks never uses GPS there, so an invisible moving geofence follows
  the iPhone and wakes OwnTracks when you move. Hearth then turns GPS on until an accurate point is in, and
  keeps it on while you move: a point every 50 m at walking and cycling speed, less often when faster.
  OwnTracks' **Regions** list shows that geofence as "+30"; please do not delete it.
- **Limits:** GPS stays off when the battery is below the *downgrade* level (20 % by default) and not
  charging, and after 4 hours of trips in one day. **Battery saver** has no continuous GPS at all.
- **If the phone loses its connection** in the middle of a trip, it keeps recording and sends the points
  later. On Android, Hearth can only switch Move mode off once the phone is back online. If that takes
  longer than 5 minutes you get a notification that explains how to switch it off by hand.

**Live** keeps GPS on all the time, on both.

The first few hundred metres of a trip can still be missing, and a tunnel, a train or a plane can leave a gap:
Hearth draws a straight line there.

#### Inaccurate points

By default Hearth ignores points that are less accurate than 250 m (indoor Wi-Fi and cell-tower guesses can
be hundreds of metres off and look like trips); change it in Advanced. Such a point does not move anyone on
the map, trigger a place event or show in the history, but it is kept and included in your data export
(marked `coarse`). A point that is pinned to a place by its Wi-Fi is never ignored. On Android, Hearth also
turns off OwnTracks' address lookup so your coordinates are not sent to Google's geocoder; on an iPhone you
can switch that off yourself in OwnTracks' settings.

### Wi-Fi: confirm you're at Home

Indoor GPS and cell-tower guesses can land hundreds of metres away and look like a trip. If a place has
a Wi-Fi network attached, a phone connected to that network counts as *at that place*, whatever its
coordinates say: Hearth shows it at the place centre, never reports "left Home" because of one bad fix,
and notices arrival as soon as the phone joins the network. Leaving the network counts as evidence too:
once a place has its Wi-Fi added, Hearth notices you've left as soon as a point is confidently outside
the place's circle (instead of needing to be well outside it) while the phone is on mobile data or
another network. A far-off point while the phone is still on the place's Wi-Fi stays pinned at the place.

Set it up in **Places → *the place* (edit) → Use Wi-Fi to confirm you're here**. Under *Seen here in the
last 14 days* are the networks family phones were connected to while at that place; tap **Add** for
your home (or school) network, and the trash icon removes it again. Any family member can change this.
Each network name appears once ("HomeNet · 3 access points"), even though a home network often has
several access points (2.4 and 5 GHz bands, mesh nodes, repeaters): **Add** and the trash icon work on
all of them together, and a new access point or band of an added network that a phone is seen on near
the place is added automatically. Networks with a hidden name show as "Unnamed network", one per
access point. Wi-Fi only applies to the people the place is for. Nothing shows up until a phone has posted at or
near the place (within a few hundred metres, even if its GPS fix wanders just outside) while on Wi-Fi.

**Not seeing your network?** Open **Settings → Phones**: each phone shows *Wi-Fi: <network name> · 3 min
ago* when it reports its network, *On Wi-Fi, but the network name isn't reported* when it is on Wi-Fi
but Android or iOS withholds the name, or *Wi-Fi: not reported yet*. On Android, OwnTracks needs
precise location with the permission **Allow all the time**, and Location must be turned on. Android also
hides the network name **while a VPN is active**, so turn the VPN off at home (for example a family
VPN) and check again after the phone's next report. On an iPhone, open **Settings → OwnTracks →
Location**, choose **Always** and turn on **Precise Location**; iOS only tells apps the network name then.

Privacy: Hearth stores only a scrambled (keyed hash) ID of the network, never the real Wi-Fi hardware
address, plus the network name you see in the list, on your own server. Good to know: **Android** reports
the connected network reliably (if Android hides it, Hearth simply ignores it). An **iPhone** only
reports it in some cases, so there this helps less, but it never makes anything worse: without Wi-Fi
information, places work exactly as before. While a phone is on the place's Wi-Fi its saved history
points are placed at the place centre; the phone's own raw fix is kept only on the server.

## On a laptop or tablet

The same address works in any browser (`https://hearth.example.org/app`): log in to see
the family map, places, activity and history. Only phones with OwnTracks share their location in the
background.

## Using the app

- **Map** — everyone's last known place, with a freshness chip ("moving, updated 40s ago",
  "at School since 13:42", "stale 3h", "sharing paused"). Tap a face to fly to them.
- **Ping** — see *Ping* below.
- **Member detail** (tap a face, then their name) — one person's day. Pick a day with the strip
  (last 7 days; arrows step one day). The map shows the trail: solid up to the time you have scrubbed
  to, a faint dashed line for the rest. Drag the slider to move the marker along the trail and see
  the matching row in the timeline; the coloured ribbon shows the whole day (green line = now).
  **Replay** animates the day in 8 seconds (4 at **2×**; with reduced motion it jumps from stop to
  stop). Two tiles show time at places and distance travelled; the list below shows stays, trips
  ("Moving (2.4 km)") and gaps of two hours or more with no updates. The share icon at the top
  exports the day as a GPX file. If the person paused sharing, or their phone has gone quiet, a
  banner says so.
- **Diagnostics** (Settings → Diagnostics, or "Phone diagnostics" on a member's page) — what the
  server knows about each connected phone: when it last posted and whether that is fresh, the
  battery curve and updates per hour over the last 24 hours, and a checklist of phone settings to
  verify (the same four on iPhone and Android: location Always + Precise, background activity
  allowed, OwnTracks not force-quit, remote commands on). **Copy diagnostics** puts a short summary
  on the clipboard (no passwords, no coordinates) to paste into a message. For other family members
  you only see what the server received; their phone settings stay on their phone.
- **Places** (Places tab) — the list shows every family place, closest to you first, with its radius
  and distance ("150 m radius · 2.1 km away"), who is there right now ("Bram & Clara are here since
  08:12") and today's time per person. Every family member can add, edit and delete any place
  (Delete asks for confirmation). Inviting, removing people, renaming the family and the retention
  setting stay with the family owner.
  - **Add a place:** tap **Add place**, or touch and hold on the map until the ring completes — the
    editor opens with the pin at that spot. Drag the map to move the pin (or tap the coordinates to
    type them), name it, pick an icon (home, school, work, gym, shop, star) and set the radius with
    the slider (50 m to 1 km; the shaded disc on the map follows it). 100–150 m suits homes and
    schools; use 300 m or more for large campuses. Tap **Save place**.
  - **Who is this place for?** By default a place applies to **Everyone**. Choose **Only some people**
    and tick the members it is for (for example School only for the kids, Work only for one person).
    Hearth then only checks, announces and shows those people at that place; for everyone else the
    place doesn't exist: no arrival or departure, no Wi-Fi pinning, and their phones don't get it as a
    region. The list shows "For Alice & Bob" on such a place. If you choose Only some people but tick no
    one, Hearth warns you and won't save, because the place would apply to nobody. When you take someone
    out of a place they are currently at, they are simply no longer "at" it: no departure is announced.
    Past history and activity are kept. If a chosen person leaves the family, the place does not turn
    into an Everyone place.
  - Arrivals and departures at your places appear in the Activity feed.
- **Activity** (Activity tab) — a day-by-day story: arrivals and departures, low-battery alerts,
  pings, and family changes (joined, left, paused or resumed sharing), grouped under TODAY,
  YESTERDAY and dated headings. Use the chips (All, Arrivals & Departures, Battery, Pings, Family)
  to filter. Entries you have not seen yet get an orange bar and dot, which fade a moment after you
  open the screen; the red badge on the tab clears at the same time. **Mark all read** clears them
  at once, **Load earlier activity** shows older entries, and new events appear live.
- **Pause sharing** — Settings → My location sharing. Others see "sharing paused" (transparency by
  design) and **nothing else**: the server itself stops sending your last location, place and trail
  to the family and discards points your phone still sends while you are paused.
- **Privacy** — data lives only on your server. Download everything Hearth stores about you, export
  or delete your history any time, and delete your account entirely from the danger zone. The full
  policy is in Settings → Server & app → **Privacy policy** (and [privacy-policy.md](privacy-policy.md)).

## Ping

Ping asks a family member's phone where it is. It works the same on iPhone and Android.

1. Tap a face, then **Ping**. The button reads **Asking Alice…** with a 10-minute timer.
2. Alice's phone shares its location by itself at its next check-in (OwnTracks does this in the
   background). If Alice has notifications on, her phone also shows a message: **"<Your name> asks where you are — Your location will be shared automatically.
   Tap to share it right now."** Tapping it opens Hearth, which reads her location once, shows
   **Sharing your location with <Your name>…** and then **Shared ✓** and the map. There is no
   Send button.
3. The first location to arrive answers the ping, and Alice appears on your map right away. If
   nothing arrives within 10 minutes you see **No answer yet — Alice's phone hasn't checked in**.

Good to know:

- If Alice's location is less than 2 minutes old, nothing is sent: you see **Updated just now**.
- If Alice paused sharing, nothing is sent: **Alice has paused sharing**.
- If Alice has notifications off, you are told: **Alice doesn't get ping notifications — waiting
  for their phone to check in**.
- Hearth cannot read a phone's location silently in the background; the notification tap (or
  OwnTracks' own check-in) is what answers a ping. On an iPhone the check-in turns GPS on for a few
  seconds, so the answer is a fresh, accurate position rather than the phone's last rough guess. You can ping a person up to 6 times per 10 minutes.

## Notifications

Hearth can tell you when someone arrives or leaves a place, when a phone's battery is low and when
someone asks where you are. It works the same way on iPhone and Android.

- **Android:** after you sign in Hearth offers **Turn on notifications**. Tap it and allow the
  browser's question.
- **iPhone (iOS 16.4 or newer):** notifications only work for Hearth on your Home Screen. If you
  open Hearth in Safari you see **Add Hearth to your Home Screen first**: follow the steps in
  *iPhone — install*, open Hearth from its Home Screen icon, then turn notifications on.
- **Settings → Notifications** switches notifications on or off for this phone and lets you mute
  each kind: **Arrivals and departures**, **Location requests** (pings) and **Low battery**. Muted
  kinds are never sent to your phone.
- **OwnTracks has stopped reporting** (Android): when Hearth hears nothing from your own phone for an hour
  (two hours with **Battery saver**), it tells you once, so you don't find out after a trip that nothing was
  recorded. Between 22:00 and 07:00 it waits until the morning. Usually OwnTracks was closed, the phone can't
  reach Hearth, or OwnTracks is in **Quiet** mode: the second button in its permanent notification steps
  through the modes (Significant changes → Move → Quiet) and Quiet records nothing. Open OwnTracks, tap the
  mode button on the map and choose **Significant changes**. Muting **Low battery** mutes this too. There is
  no such message for an iPhone, because one that lies still normally reports nothing for hours.
- If you blocked notifications by accident, Settings explains where to allow them again (iPhone:
  Settings app → Notifications → Hearth; Android: the browser's site settings for Hearth).
- If the section is missing, the person running your Hearth server has not turned notifications on.

Notifications never contain coordinates, only the text ("Bram arrived at School").

## Settings

Open the **Settings** tab. Everything is grouped in cards:

- **My location sharing** — the **Share my location** switch. Switching it off asks first
  ("Pause location sharing? Your family will see 'sharing paused' on your card and in the activity
  feed.") and switch it back on to resume. Below it, **Phone health** summarises your connected
  phones (for example "All phones healthy" or "Your phone has gone quiet") and jumps to the
  **Phones** card further down, where you connect or revoke a phone.
- **Family** — everyone in the family, **Family name** (the owner can rename it),
  **Low-battery alert** (owner: a switch plus a slider from 10 % to 30 %; off means no alerts),
  **History kept for** (the owner picks 7 days, 30 days, 90 days, 1 year or Keep everything;
  everyone else sees the current setting as text) and **Invite a family member** (owner).
  Choosing a shorter period asks first ("Shorten history to 7 days? Location history older than
  7 days will be deleted for everyone in the family. This can't be undone.") and deletes the older
  history, place events and activity-feed entries right away. A longer period only applies from
  then on; deleted history does not come back. **Keep everything** never deletes history (storage
  grows slowly). If you belong to several families, the shortest period that is not "Keep
  everything" applies to you. New families start at the server's default (30 days).
- **My profile & data**
  - **Photo**: tap the pencil on your picture and choose an image. Hearth crops it to a square,
    shrinks it to 256 × 256 and re-saves it in your browser, which also removes any location data
    hidden in the photo, then uploads it; the server re-encodes it once more, so no photo metadata is
    ever stored. **Remove photo** goes back to your initials.
  - **Display name**: edit it and tap **Save**.
  - **Download my data**: one JSON file with everything the server holds about you (profile,
    locations, arrivals, notifications about you, phones, push settings, Wi-Fi hints; never password
    hashes or secrets). You can do this 3 times an hour.
  - **Export my location history**: choose **GPX track** (for map and hiking apps) or
    **JSON archive** and tap **Export**; the file downloads to your device.
  - **Clear my history**: choose **Last hour**, **Today**, **Last 7 days** or **Custom** (pick a
    first and last day), tap **Clear history…** and confirm. Deleted points are gone for your
    family too and cannot be restored.
- **Notifications** — see *Notifications* above.
- **Phones** — see *Connect your phone* above.
- **Map** — which map this device draws, and (for the server admin, the first person who signed up)
  downloading the private map; see *Private map* below. Everyone else only sees it once the server has
  a private map.
- **Appearance** — theme: System, Light or Dark.
- **Server & app** — the server address, whether the live connection is up (with its round-trip
  time), the server version, the app version, **Add Hearth to your Home Screen**, and the **Privacy
  policy**.
- **Danger zone** — **Sign out**, and **Delete my account**: type **DELETE** and your password.
  Your account, history, photo, the activity-feed entries about you and your phone connections are
  removed from the server at once and you are signed out with a goodbye screen. A family left with no
  members is deleted too; if you owned a family that still has people in it, ownership passes to the
  member who has been there longest. Server backups still hold your data until they expire (up to 14
  days). Remove OwnTracks from your phone afterwards.

## Private map

The map background (roads, water, buildings) has to come from somewhere. Hearth can use either of two
sources, and you choose per device in **Settings → Map**:

- **Online map** (the default) — covers the whole world. Your phone downloads the map pictures from
  **OpenFreeMap**, so that service can see your phone's IP address and roughly which area you are
  looking at. It never sees your family's locations, names or anything else from Hearth.
- **Private map** — your Hearth server serves the map pictures itself, so **nothing outside your server
  is contacted**. The catch: it only covers the areas the server admin downloaded. Outside them the map
  stays empty and a small note says "No private map here — switch to the online map in Settings → Map".

**Downloading the private map (server admin).** Open **Settings → Map**, tick the areas you want
(the Netherlands is ticked to start; the list shows roughly how big each is), and tap **Download**. Your
Hearth server fetches the map once from Protomaps (that is the only time an outside map service is
contacted) and shows a progress bar; it can take a while and you may leave the screen, then come back.
**Cancel** stops it. Later, tap **Update** to refresh or change the areas (the old map keeps working until
the new one is complete), or **Remove private map** to delete it. If a download fails, the card shows the
error and a **Retry** button; if the server's disk is too full it says so before starting (it needs
about twice the map size plus 1 GB free). Only the server admin sees these controls.

**Choosing per phone (everyone).** Once the server has a private map, **Settings → Map** lets each phone
pick **Online map** or **Private map**, and shows which areas the private map covers and when it was
updated. The choice is stored on that phone or browser only and applies right away to every map in the
app (home, member trail, place editor). Sign-in is required to load the private map, like the rest of
Hearth.

## Troubleshooting

| Problem | Fix |
|---|---|
| Family can't see me when the app is closed | OwnTracks needs "Always" location; Android: OwnTracks battery Unrestricted; check Settings → Diagnostics |
| Everything is grey/offline when away from home | the server is only reachable over a VPN and it is off — turn it on |
| Map is empty | Check the server is reachable: open the web app URL |
| Hearth shows an old version | Tap "Update available", or close Hearth and open it again |
| No notifications on iPhone | Open Hearth from the Home Screen icon (not Safari) and allow notifications |
| Battery drain feels high | Choose **Battery saver** under Settings → Phones → *your phone* → Tracking. If OwnTracks still says *Move* long after a trip, open it once so it can reach the server |
| A trip starts with a straight line | Hearth noticed the departure late. Check that OwnTracks may use the battery without limits (Android) and that the preset is Balanced or Precise |
| Times are off by some hours | Open the Hearth web app once on your own phone: it passes on your time zone |

## Battery

OwnTracks normally uses the phone's low-power location (Wi-Fi and cell towers) and GPS only during trips, so
a day at home costs very little and a day with hours of travel costs more. Check what your phone says under
its battery settings. On Android part of the GPS use can be listed under Google Play services. If it is too
much for you, choose **Battery saver** in Settings → Phones → *your phone* → Tracking: routes get rougher,
arrivals and departures keep working.
