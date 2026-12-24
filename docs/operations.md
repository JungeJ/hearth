# Running a Hearth server

All commands run in the folder with `docker-compose.yml`. Scripts in `deploy/` call Docker, so run them as a
user that may use Docker, or with `sudo`.

## Everyday commands

```bash
docker compose ps                  # state; "healthy" is good
docker compose logs --tail 100     # recent log
docker compose restart hearth      # restart
docker compose exec hearth hearthctl db stats --db /data/hearth.db
```

The log never contains coordinates, passwords or tokens.

## Updating

```bash
deploy/backup.sh
git pull
docker compose pull
docker compose up -d
```

The [releases page](https://github.com/JungeJ/hearth/releases) lists what changed. If you build Hearth yourself,
use `docker compose up -d --build` instead of the last two commands.

Hearth also saves a copy of the database in `data/backups/pre-migrate-*.db` before it changes its structure.
Phones pick up a new version of the web app by themselves ("Update available", or close and reopen it).

**Going back:** set `HEARTH_VERSION` in `.env` to the previous version, such as `v1.0.0`, then `docker compose up -d`. An older version
cannot read a newer database structure; if that changed, restore the `pre-migrate` copy or a backup.

## Backups

```bash
deploy/backup.sh
```

This makes a consistent copy while Hearth keeps running: `data/backups/hearth-<time>.db.gz` (the database) and
`config-<time>.tgz` (`docker-compose.yml` and `.env`, so it contains secrets). Both are kept for 14 days
(`KEEP=30 deploy/backup.sh` for longer). Profile photos and a downloaded private map are not included: they are
in `data/` as well. **Copy backups to another machine**: a backup on the same disk does not survive that disk.

Every night at 03:30, with `sudo crontab -e`:

```
30 3 * * *  /path/to/hearth/deploy/backup.sh >> /path/to/hearth/data/backups/backup.log 2>&1
```

**Restoring:**

```bash
deploy/restore.sh data/backups/hearth-<time>.db.gz
```

This stops Hearth, keeps the current database as `data/hearth.db.pre-restore.<time>`, puts the backup in place
and starts again. Try it once before you need it.

**Deleted data in backups.** Deleting an account or history removes it from the live database at once, but
copies made earlier still contain it until they expire:

| Copy | Kept |
|---|---|
| `hearth-*.db.gz`, `config-*.tgz` | 14 days (`KEEP`) |
| `pre-migrate-*.db` | the newest 3 |
| `hearth.db.pre-restore.*` | 14 days, removed at the next restore |

A restore brings back accounts that were deleted since the backup; delete them again.

## Monitoring

- `https://<your host>/healthz` answers `{"status":"ok"}`. It turns to 503 when the database cannot be written;
  after 5 minutes of that, the server restarts itself.
- A message when the server is down and when it is back, through [ntfy](https://ntfy.sh/) (choose a topic
  name nobody can guess):

  ```
  */5 * * * *  NTFY_URL=https://ntfy.sh/<long-random-name> /path/to/hearth/deploy/watchdog.sh >/dev/null
  ```
- Prometheus metrics: set `METRICS_ADDR`, for example `0.0.0.0:9090`, and only publish that port inside your
  own network.
- Per phone: Settings → Diagnostics in the app shows the last report, battery and reports per hour.

## Testing an installation

`BASE_URL=https://hearth.example.org deploy/smoke.sh` creates two temporary accounts, checks the main functions
and removes them again. Create your own account first (the first account becomes the admin). It needs
`REGISTRATION=open`.

## Managing accounts

```bash
docker compose exec hearth hearthctl admin reset-password --username alice   # prints a new password
docker compose exec hearth hearthctl admin delete-user --username alice      # removes the account and its data
```

## Problems

| What you see | Likely cause | What to do |
|---|---|---|
| The container keeps restarting, "permission denied" or "unable to open database" | `./data` belongs to another user | `sudo chown -R "$(id -u):$(id -g)" data`, and check `PUID`/`PGID` in `.env` |
| No HTTPS certificate | the host name does not point to the server, or port 80/443 is closed | `docker compose logs caddy`; see [installation.md](installation.md) |
| Nothing loads away from home | the server is only reachable at home or over a VPN | turn the VPN on; open `https://<your host>/healthz` on the phone |
| A phone stays silent for hours | the phone stopped OwnTracks to save battery | Android: battery **Unrestricted** ([oem-battery.md](oem-battery.md)); iPhone: location **Always** and Background App Refresh on; open OwnTracks once |
| An Android phone reports nothing at all, also at home | OwnTracks is in Quiet mode (the mode button in its notification steps through the modes) | tap the mode button on OwnTracks' map and choose **Significant changes** |
| A phone never appears after connecting | the import was refused, or the phone cannot reach the server | connect again; iPhone: allow remote configuration by URL in OwnTracks |
| OwnTracks shows an error | the phone was removed in Hearth, or the address is wrong | Settings → Phones: remove it and connect again |
| No notifications | not allowed, keys missing in `.env`, or (iPhone) the app is not on the Home Screen | Settings → Notifications in the app |
| A ping takes minutes to answer | OwnTracks only hears about it at its next report | normal; tapping the notification answers at once |
| The app shows an old version | the browser kept it | close it and open it again |
