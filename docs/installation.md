# Installation details

The [README](../README.md) has the short version. This page covers the choices behind it: using your own
reverse proxy, running Hearth only at home or over a VPN, and connecting the phones.

## How phones reach the server

Phones and browsers need an **HTTPS** address with a valid certificate; without it, notifications,
installing the web app and OwnTracks do not work. There are three ways to get there:

| Your situation | What to do |
|---|---|
| The server may be reachable from the internet | Use the built-in Caddy (`COMPOSE_PROFILES=caddy`). Forward ports 80 and 443 to the server. |
| You already run a reverse proxy | See [Your own reverse proxy](#your-own-reverse-proxy). |
| Only at home or over a VPN | See [Only at home or over a VPN](#only-at-home-or-over-a-vpn). |

## Your own reverse proxy

Leave `COMPOSE_PROFILES` empty in `.env`. Hearth then listens on `127.0.0.1:8080` of the host (change the
port with `HEARTH_PORT`).

- **A proxy that runs on the host itself:** forward your host name to `127.0.0.1:8080`. WebSockets must be
  allowed. For Caddy:

  ```
  hearth.example.org {
  	reverse_proxy 127.0.0.1:8080
  }
  ```

  For nginx:

  ```nginx
  location / {
      proxy_pass http://127.0.0.1:8080;
      proxy_http_version 1.1;
      proxy_set_header Host $host;
      proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
      proxy_set_header X-Forwarded-Proto $scheme;
      proxy_set_header Upgrade $http_upgrade;
      proxy_set_header Connection "upgrade";
      proxy_read_timeout 120s;
      client_max_body_size 2m;
  }
  ```

- **A proxy that runs in Docker:** it cannot reach `127.0.0.1` of the host. Put both containers on one
  network with a `docker-compose.override.yml` next to `docker-compose.yml`:

  ```yaml
  services:
    hearth:
      networks: [hearth, proxy]
  networks:
    proxy:
      external: true
      name: caddy_default   # the network of your proxy: docker network ls
  ```

  Forward to `hearth:8080`, and set `TRUSTED_PROXIES` in `.env` to the subnet of that network:

  ```bash
  docker network inspect caddy_default --format '{{(index .IPAM.Config 0).Subnet}}'
  ```

`TRUSTED_PROXIES` lets Hearth count failed sign-ins per visitor. If it is wrong, everyone seems to come from
the proxy, and one person's failed sign-ins can lock out the others for a while.

## Only at home or over a VPN

You do not have to open any port to the internet. Phones then need a VPN (for example WireGuard) to report
while they are away; points recorded without a connection are sent later.

1. Let the host name point to the server's address in your home network.
2. Get the certificate through your DNS provider instead of port 80. For [DuckDNS](https://www.duckdns.org/)
   this is included. In `.env`:

   ```sh
   HEARTH_HOST=example.duckdns.org
   COMPOSE_PROFILES=caddy
   COMPOSE_FILE=docker-compose.yml:deploy/duckdns/docker-compose.yml
   DUCKDNS_TOKEN=your-duckdns-token
   ```

   Then `docker compose up -d` as usual; the first time it also builds Caddy with the DuckDNS module. For another provider, replace the module in
   `deploy/duckdns/Dockerfile` and the `dns` line in `deploy/duckdns/Caddyfile` (see
   [caddy-dns](https://github.com/caddy-dns)).
3. Set the VPN on the phones to connect by itself away from home, and check it with
   `https://<your host name>/healthz` in the phone's browser on mobile data.

## Folder and permissions

Everything Hearth stores is in `./data`. The container runs as the user in `PUID`/`PGID`, which must own that
folder. "Permission denied" in the log or a container that keeps restarting usually means it does not:

```bash
sudo chown -R "$(id -u):$(id -g)" data
```

## Connecting the phones

1. Install **OwnTracks** (Google Play, F-Droid or App Store), open it once and allow location **All the
   time** (Android) or **Always** (iPhone), with precise location on.
2. In Hearth open **Settings → Phones → Connect a phone** and follow the steps. On an iPhone, first turn on
   **Allow remote configuration by URL** in the OwnTracks settings, or the import is refused.
3. Tap **publish** in OwnTracks once. Hearth shows **You are on the map**.
4. Android: set OwnTracks' battery use to **Unrestricted**. Some brands need more, see
   [oem-battery.md](oem-battery.md).

If the import does not work, choose **Enter it by hand** and copy the values into OwnTracks, Settings,
Connection (mode HTTP).
