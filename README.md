# What's the Temperature

ESP8266 collectors (one per friend) measure temperature, humidity and air quality and post a signed sample every 60 s to a small Go server. Logged-in friends see every room's dashboard. Design and decisions: [PLAN.md](PLAN.md).

- `server/` – Go server and CLI (`wtt`), SQLite, embedded frontend
- `server/web/dashboards/` – dashboards; contribute your own, see [DASHBOARD_API.md](server/web/DASHBOARD_API.md)
- `collector/` – PlatformIO firmware, see [collector/README.md](collector/README.md)
- `scripts/sign.sh` – sign and post a sample without firmware

## Local development

Requires Go ≥ 1.27.

```sh
cd server
export WTT_DEV=true WTT_DB_PATH=./dev.db
go run ./cmd/wtt device create --id wtt-a3f9 --slug wolfgang --name "Wolfgang's office"
go run ./cmd/wtt user create --username alice          # prints the password
go run ./cmd/wtt samples seed --device wtt-a3f9 --days 7
go run ./cmd/wtt serve
```

Open <http://localhost:8080> and log in. Post a live sample with the secret printed by `device create`:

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
2. `./dockerize.sh` builds `linux/arm64` and pushes `woife5/whats-the-temperature:<version>` and `:latest` to Docker Hub (needs `docker login` once).
3. On the VPS: `docker compose pull && docker compose up -d`. Take a `wtt backup` first if the release changes the database.

`WTT_VERSION` in `.env` pins a tag (unset = `latest`); rolling back = set the old tag, pull, up. `docker compose exec wtt /wtt version` shows what is running. Locally, `docker compose up -d --build` builds from source instead.

## Admin

The image is distroless, so run the binary directly:

```sh
docker compose exec wtt /wtt help
ssh vps 'cd <dir> && docker compose exec -T wtt /wtt device list'
```

| Task | Command |
| --- | --- |
| New device | `wtt device create --id wtt-a3f9 --slug wolfgang --name "Wolfgang's office"` (prints `secrets.h` defines) |
| List devices | `wtt device list` |
| Rename URL | `wtt device set-slug --id wtt-a3f9 --slug wolf` |
| New secret (reflash) | `wtt device rotate-secret --id wtt-a3f9` |
| Calibrate MQ-135 | `wtt device calibrate --id wtt-a3f9 --from "2026-11-09 18:00" --to "2026-11-09 18:30"` |
| Set R0 directly | `wtt device set-r0 --id wtt-a3f9 --r0 76.6` |
| Delete device + data | `wtt device delete --id wtt-a3f9` |
| New friend | `wtt user create --username alice` (prints password) |
| Reset password | `wtt user set-password --username alice` |
| Log out everywhere | `wtt user logout-all --username alice` |
| Remove friend | `wtt user delete --username alice` / `wtt user list` |

Times accept RFC 3339, `YYYY-MM-DD HH:MM` (container local time, UTC in the image) or unix seconds. Changes take effect immediately on the running server.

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
