# What's the Temperature

ESP8266 collectors (one per friend) measure temperature and humidity and post a signed sample every 60 s to a small Go server. Logged-in friends see every room's dashboard. Design and decisions: [PLAN.md](PLAN.md).

- `server/` – Go server and CLI (`wtt`), SQLite, embedded frontend
- `server/web/dashboards/` – dashboards; contribute your own, see [DASHBOARD_API.md](server/web/DASHBOARD_API.md)
- `collector/` – PlatformIO firmware, see [collector/README.md](collector/README.md)
- `scripts/sign.sh` – sign and post a sample without firmware

## Local development

Requires Go ≥ 1.27.

```sh
cd server
export WTT_DEV=true WTT_DB_PATH=./dev.db
go run ./cmd/wtt device create --id wtt-a3f9 --name "Wolfgang's office"
go run ./cmd/wtt user create --username wolfgang --admin   # prints the password
go run ./cmd/wtt samples seed --device wtt-a3f9 --days 7
go run ./cmd/wtt serve
```

Open <http://localhost:8080> and log in. Device views live at `/device/<id>/`, custom dashboards (`server/web/dashboards/<name>/`, see [DASHBOARD_API.md](server/web/DASHBOARD_API.md)) at `/d/<name>/`. Post a live sample with the secret printed by `device create`:

```sh
scripts/sign.sh wtt-a3f9 <secret>                      # default body and http://localhost:8080
scripts/sign.sh wtt-a3f9 <secret> '{"temperature":21.5}' http://<host>/api/v1/ingest
```

Tests: `cd server && go vet ./... && go test ./...`

### Configuration

| Env           | Default        |                                                          |
| ------------- | -------------- | -------------------------------------------------------- |
| `WTT_LISTEN`  | `:8080`        |                                                          |
| `WTT_DB_PATH` | `/data/wtt.db` |                                                          |
| `WTT_DEV`     | `false`        | local dev over plain HTTP: no redirect, no `Secure` flag |

## Deployment

Runs behind an existing [nginx-proxy](https://github.com/nginx-proxy/nginx-proxy) + acme-companion. No host ports are published.

1. On the nginx-proxy container set `TRUST_DOWNSTREAM_PROXY=false` (once), so clients cannot spoof `X-Forwarded-Proto`.
2. Create a DNS record for the domain.
3. On the VPS, next to `docker-compose.yml`:

   ```sh
   cp .env.example .env      # set DOMAIN, PROXY_NETWORK, optionally WTT_VERSION
   docker compose pull && docker compose up -d
   ```

Devices post over plain HTTP; browsers are redirected to HTTPS.

### Releasing

1. Bump `VERSION` (patch: fixes; minor: features, dashboards, new sensor columns; major: breaks old firmware or dashboards), commit, optionally `git tag v<version>`.
2. Pushing a `VERSION` change to `main` triggers `.github/workflows/release.yml`: it runs the tests, then builds and pushes the image (needs the `DOCKERHUB_USERNAME` and `DOCKERHUB_TOKEN` repo secrets). Manually, `./dockerize.sh` builds `linux/arm64` and pushes `woife5/whats-the-temperature:<version>` and `:latest` to Docker Hub (needs `docker login` once).
3. On the VPS: `docker compose pull && docker compose up -d`. Take a `wtt backup` first if the release changes the database.

`WTT_VERSION` in `.env` pins a tag (unset = `latest`); rolling back = set the old tag, pull, up. `docker compose exec wtt /wtt version` shows what is running. A binary refuses a database migrated by a newer release, so rolling back across a schema change (e.g. 0.5.0 → 0.4.0) needs the backup taken before the upgrade. Locally, `docker compose up -d --build` builds from source instead.

## Admin

Log in as an admin and open `/admin/` to manage devices and users in the browser. Bootstrap the first admin with the CLI:

```sh
docker compose exec wtt /wtt user create --username wolfgang --admin
```

The web UI never removes the last admin; the CLI can (recovery: `wtt user set-admin --username NAME --admin true`).

The image is distroless, so run the binary directly:

```sh
docker compose exec wtt /wtt help
ssh vps 'cd <dir> && docker compose exec -T wtt /wtt device list'
```

| Task | Command |
| --- | --- |
| New device | `wtt device create --id wtt-a3f9 --name "Wolfgang's office"` (prints `secrets.h` defines) |
| List devices | `wtt device list` |
| Rename device | `wtt device set-name --id wtt-a3f9 --name "Wolf's den"` |
| Public device view + data (no login) | `wtt device set-public --id wtt-a3f9 --public true` |
| List dashboards | `wtt dashboard list` |
| Public dashboard page (data still per device) | add an empty `server/web/dashboards/<name>/PUBLIC` file and deploy |
| New secret (reflash) | `wtt device rotate-secret --id wtt-a3f9` |
| Delete device + data | `wtt device delete --id wtt-a3f9` |
| New friend | `wtt user create --username alice` (prints password, `--admin` for admin rights) |
| Grant/revoke admin | `wtt user set-admin --username alice --admin true\|false` |
| Reset password | `wtt user set-password --username alice` |
| Log out everywhere | `wtt user logout-all --username alice` |
| Remove friend | `wtt user delete --username alice` / `wtt user list` |

Changes take effect immediately on the running server.

Samples older than a year are compacted to 5-minute averages daily by the server (manually: `wtt samples compact`). Take a backup before the first compaction.

Remove unwanted samples (e.g. test readings before a device was set up) with `wtt samples delete --device ID [--from TIME] [--to TIME]`. Times are UTC (`date -u`), `"YYYY-MM-DD HH:MM"` or unix seconds; `--from` is inclusive, `--to` exclusive, without both all samples of the device are deleted. It shows the count plus first/last sample and asks for confirmation (`--yes` skips it).

### Backup and restore

```sh
docker compose exec wtt /wtt backup /data/backup.db
docker compose cp wtt:/data/backup.db ./wtt-$(date +%F).db
```

`backup` refuses to overwrite an existing file; remove the old one first (`docker compose exec wtt /wtt backup /data/backup-$(date +%F).db` avoids that).

Restore (the app runs as uid 65532):

```sh
docker compose stop
docker run --rm -v "$(basename "$PWD")_wtt-data:/data" -v "$PWD:/b" alpine sh -c \
  'cp /b/wtt-2026-11-09.db /data/wtt.db && rm -f /data/wtt.db-wal /data/wtt.db-shm && chown 65532:65532 /data/wtt.db'
docker compose start
```
