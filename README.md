# Hearth

**Private family location sharing on your own server.** See where everyone is on a live map, get a message when
someone gets home, and look back at a day's route. Your locations stay with you: no cloud account, no ads, no
tracking.

<p align="center">
  <img src="docs/images/map.png" width="24%" alt="Live map with the family">
  <img src="docs/images/day.png" width="24%" alt="One person's day with the route">
  <img src="docs/images/places.png" width="24%" alt="Places with who is there">
  <img src="docs/images/map-dark.png" width="24%" alt="The map in dark mode">
</p>
<p align="center"><sub>Screenshots with made-up people and places.</sub></p>

Phones share their location with the free [OwnTracks](https://owntracks.org/) app, which works in the background
on Android and iPhone. Hearth itself is a small server (it runs fine on a Raspberry Pi) with a web app that you put
on your home screen. There is nothing to install from an app store besides OwnTracks.

**Contents:** [Features](#features) · [Install](#install) · [Settings](#settings) ·
[Updates and backups](#updates-and-backups) · [Good to know](#good-to-know) · [Development](#development) ·
[License](#license)

## Features

**See each other**
- Live map with everyone's last position, how old it is and the phone's battery level.
- One person's day: the route, stays, trips, distance, and a replay. Export it as GPX.
- Ask someone's phone where it is with a **ping**.

**Places and messages**
- Places such as Home or School, for everyone or for some people only.
- Notifications for arrivals, departures, low batteries and pings.
- Recognizes a place by its Wi-Fi, so an inaccurate position indoors does not look like a trip.

**Detailed routes, little battery**
- GPS runs during trips only: a point every few seconds on Android, every 50 m on a walk or bike ride on
  iPhone. Standing still costs next to nothing.
- Choose per phone between Battery saver, Balanced, Precise and Live.

**Privacy**
- Everything is stored in one database on your server. Only your family can see it.
- Anyone can pause sharing; the server then hides them and stores nothing.
- Everyone can download or delete their own data. Old locations are deleted automatically (30 days by default).
- Optional **private map**: your server also serves the map itself, so phones contact no map service.

## Install

You need:

- A computer that is always on, with [Docker](https://docs.docker.com/engine/install/) including Compose:
  a Raspberry Pi 4 or 5 (64-bit), a NAS or any Linux server (arm64 or amd64).
- A **host name** that points to it, such as `hearth.example.org`. Phones need HTTPS.
- Ports 80 and 443 open to the internet. Do you already have a reverse proxy, or do you want Hearth only at
  home or over a VPN? Then read [installation.md](docs/installation.md) first.

**1. Download Hearth and create the settings file**

```bash
git clone https://github.com/JungeJ/hearth.git
cd hearth
mkdir data
cp .env.example .env
chmod 600 .env
openssl rand -hex 32      # copy the result
id -u; id -g              # your user and group number
```

Open `.env` in an editor and fill in `HEARTH_HOST` (your host name), `JWT_SECRET` (the result from above) and,
if yours are not 1000, `PUID` and `PGID`.

**2. Create the keys for notifications**

```bash
docker compose pull
docker compose run --rm --no-deps --entrypoint hearthctl hearth push gen-vapid
```

Copy the two keys into `.env` and set `VAPID_SUBJECT` to `mailto:` with your e-mail address. Skip this step if you
don't want notifications.

**3. Start**

```bash
docker compose up -d
docker compose ps         # "healthy" after about half a minute
```

This downloads the ready-made image
[`ghcr.io/jungej/hearth-server`](https://github.com/JungeJ/hearth/pkgs/container/hearth-server). Would you rather
build it from the source yourself? Then use `docker compose build` in step 2 and skip `pull`; building needs about
2 GB of memory and a few minutes.

**4. Create your account**

Open `https://<your host name>/app`. **The first account becomes the administrator**, so do this right away. Create
your family, then invite the others with **Settings → Family → Invite**.

**5. Connect the phones** (everyone, on their own phone)

1. Put Hearth on the home screen: Chrome → **Install app**, or Safari → Share → **Add to Home Screen**.
2. Install OwnTracks and allow it to use your location **all the time**.
3. In Hearth: **Settings → Phones → Connect a phone**, and follow the steps.

The [user guide](docs/user-guide.md) explains everything in the app. If a phone goes quiet after a while, see
[oem-battery.md](docs/oem-battery.md): many Android phones stop background apps.

## Settings

Change these in `.env`, then run `docker compose up -d`.

| Setting | Meaning |
|---|---|
| `HEARTH_HOST` | Host name, without `https://`. Required. |
| `JWT_SECRET` | Secret that signs the sessions, at least 32 characters. Required. Changing it signs everyone out, and Wi-Fi networks have to be added to places again. |
| `COMPOSE_PROFILES` | `caddy` = Hearth arranges HTTPS itself. Empty = you use your own reverse proxy. |
| `PUID`, `PGID` | The user that owns the `data` folder (default 1000). |
| `REGISTRATION` | `invite` = new accounts need an invite code (after the first one). `open` = anyone can sign up. |
| `VAPID_PUBLIC_KEY`, `VAPID_PRIVATE_KEY`, `VAPID_SUBJECT` | Notifications. Off while empty. |
| `RETENTION_DEFAULT_DAYS` | Days of history for new families (30). 0 = keep everything. Change it later in the app. |
| `HEARTH_VERSION` | Stay on one version, such as `v1.0.0`. Empty = the newest. |
| `HEARTH_PORT` | Port on the host for your own reverse proxy (8080). |
| `TRUSTED_PROXIES` | Network of your reverse proxy, see [installation.md](docs/installation.md#your-own-reverse-proxy). |
| `LOG_LEVEL` | `debug`, `info`, `warn` or `error`. |

The server has a few more, for special cases: see [config.go](server/internal/config/config.go). Add those under
`environment:` in `docker-compose.yml`.

## Updates and backups

```bash
deploy/backup.sh                                       # backup to data/backups
git pull && docker compose pull && docker compose up -d   # update
```

Nightly backups, restoring, monitoring and solving problems: [operations.md](docs/operations.md).

## Good to know

- **Only share with people who agreed to it.** Everyone in a family sees everyone else, and anyone can pause.
- **It isn't an emergency service.** A phone can be off, out of reach or restricted by its maker.
- The start of a trip can be missing for a few hundred metres, and a tunnel leaves a gap.
- The online map comes from [OpenFreeMap](https://openfreemap.org/), which sees the phone's IP address and the
  area you look at. The private map avoids that.
- Notifications go through Google, Apple, Mozilla or Microsoft. Their content is encrypted.
- Hearth is a hobby project, without warranty or guaranteed support.

## Development

```
OwnTracks ──HTTPS──┐
                   ├── reverse proxy ── Hearth server (Go) ── SQLite
Web app ──HTTPS────┘                         └── Web Push
```

| Folder | Contents |
|---|---|
| `server/` | Go server, the `hearthctl` command and `hearth-sim`, which simulates phones |
| `web/` | web app (SvelteKit, TypeScript, MapLibre) |
| `protocol/` | [API description](protocol/openapi.yaml) (OpenAPI) and example OwnTracks messages |
| `deploy/` | HTTPS configuration and scripts for backup, restore and monitoring |
| `docs/` | guides, and [how Hearth works with OwnTracks](docs/owntracks-notes.md) |

You need Go 1.26+ and Node.js 22+. `make help` lists all commands; the main ones:

```bash
make web-install web-embed     # build the web app into the server
make server-run                # http://localhost:8080/app
make lint server-test          # check and test the server
make web-check web-test        # check and test the web app
```

Please report security problems privately, see [SECURITY.md](SECURITY.md).

## License

**Free for noncommercial use.** Hearth is available under the
[PolyForm Noncommercial License 1.0.0](LICENSE): you may use, change and share it for any noncommercial purpose, as
long as you pass on the license and its notices. **Commercial use isn't allowed.** The source is public, but because
of this limit it isn't "open source" in the strict sense.

Hearth builds on work by others, under their own licenses:
[OwnTracks](https://owntracks.org/) (the phone app, a separate program),
[MapLibre GL JS](https://maplibre.org/), [Protomaps](https://protomaps.com/), [Svelte](https://svelte.dev/),
[Inter](https://rsms.me/inter/) and the packages in `web/package.json` and `server/go.mod`. Map data ©
[OpenStreetMap contributors](https://www.openstreetmap.org/copyright).

This is an independent project. It isn't affiliated with or endorsed by OwnTracks or any of the services named here.
