# Android OEM battery-killer settings ("why is my family member always offline?")

Android vendors aggressively kill background apps. OwnTracks, which reports the location
for Hearth, needs: **Allow all the time** location,
**Unrestricted** battery usage, and (per vendor) the steps below. After changes, reboot the phone,
open OwnTracks once, and confirm family members see fresh updates.

## Samsung (One UI)

1. Settings → Apps → OwnTracks → Battery → **Unrestricted**.
2. Settings → Battery → Background usage limits → remove OwnTracks from **Sleeping apps** /
   **Deep sleeping apps**; add to **Never sleeping apps**.
3. Settings → Apps → OwnTracks → **Remove from sleeping** if listed.
4. Turn off "Put unused apps to sleep" or exclude OwnTracks.

## Xiaomi / Redmi / POCO (MIUI/HyperOS)

1. Settings → Apps → Manage apps → OwnTracks → **Autostart: ON**, **Battery saver: No restrictions**.
2. Settings → Battery → **Lock screen → "Show on Lock screen"** is not needed, but enable
   **"Battery optimization → OwnTracks → Don't optimize"**.
3. Recent apps screen → drag OwnTracks card down → **lock** it (padlock icon).
4. Settings → Privacy protection → Special permissions → **Display over other apps** not needed.

## OnePlus / OPPO / Realme (ColorOS/OxygenOS)

1. Settings → Battery → **Battery optimization → OwnTracks → Don't optimize**.
2. Settings → Apps → OwnTracks → **Allow background activity**.
3. Recent apps → ⋮ → **Lock** OwnTracks.
4. Settings → Battery → **Sleep standby optimization: OFF** (or exclude OwnTracks).

## Huawei / Honor (EMUI/MagicOS)

1. Settings → Battery → **App launch → OwnTracks → Manage manually**: enable **Auto-launch**,
   **Secondary launch**, **Run in background**.
2. Settings → Apps → OwnTracks → **Power usage → Unrestricted**.

## Google Pixel / stock Android

1. Settings → Apps → OwnTracks → Battery → **Unrestricted**.
2. Settings → Location → **Use precise location: ON** for OwnTracks.

## Verification

- Hearth → Settings → Diagnostics shows when each phone last reported.
- Someone's freshness should update within about 15 minutes while they stay in one place, and soon after
  they start to move.

If updates still stop, the vendor's "app cleaner" or a battery-saver mode is still stopping the app. See
<https://dontkillmyapp.com> for the exact model.
