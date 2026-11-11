# Writing a custom dashboard

Every room has a dashboard at `https://<domain>/d/<slug>/`. Unless you provide your own, the one in `dashboards/default/` is used. A custom dashboard is plain HTML/CSS/JS: no build step, no CDN, no frameworks pulled from the internet.

## Directory contract

```
server/web/dashboards/<your-dir>/
├── dashboard.json   # {"devices":["wtt-a3f9"]}
├── index.html       # served at /d/<slug>/
└── ...              # any other assets, served at /d/<slug>/<file>
```

- `dashboard.json` claims devices **by device id** (not slug), so renaming a slug doesn't break anything. A device claimed by two directories stops the server from starting. Ask the owner for your device id.
- Reference your own files with **relative** paths (`app.js`, `style.css`), never `/d/<slug>/...`.
- Shared files you may use: `/api.js` (fetch helper), `/style.css` (base styles, dark/light), `/lib/uPlot.iife.min.js` and `/lib/uPlot.min.css` (charts, [uPlot docs](https://github.com/leeoniya/uPlot)).
- Every page is served with this Content-Security-Policy:

  ```
  default-src 'self'; img-src 'self' data:; style-src 'self' 'unsafe-inline'
  ```

  So: **no inline `<script>`**, no `onclick="..."` attributes, no `eval`/`new Function`, no external scripts, fonts, images or API calls. Inline `style` attributes and `<style>` blocks are fine. Put JavaScript in separate files.

## API

All URLs below are relative to your dashboard page and need a logged-in session (the browser sends the cookie automatically), unless the owner made the device public. Timestamps are unix seconds.

| Request | Response |
| --- | --- |
| `GET api/device` | `{"slug":"wolfgang","name":"Wolfgang's office","last_seen_at":1762700000,"online":true,"public":false,"logged_in":true}` |
| `GET api/latest` | `{"ts":1762700000,"temperature":22.4,"humidity":47.2,"rssi":-61}` or `404 {"error":"no_data"}` |
| `GET api/samples?from=&to=&step=` | `{"from":…,"to":…,"step":300,"points":[{"ts":…,"temperature":22.4,"humidity":47.2}, …]}` |
| `GET /api/devices` | `[{"slug","name","last_seen_at","online"}, …]` (all rooms) |

- `online` means a sample arrived within the last 180 s. On a public device with `logged_in: false`, link to `/login?next=…` instead of `/` (the overview needs a login).
- `humidity` can be `null` (sensor missing). `temperature` is always present.
- `samples`: `from < to` is required. `step` absent or ≤ 60 returns raw rows (one per minute); larger values return averages per `step`-second bucket. Points are ascending by `ts`; gaps mean no data.
- **Limit: at most 10 000 points per response**, otherwise `400`. Pick a `step` so that `(to - from) / max(step, 60) ≤ 10000` (e.g. 30 days need `step ≥ 300`).
- `401` means the session is gone; send the user to `/login`.

### `/api.js`

Include `<script src="/api.js" defer></script>` and use `window.wtt`:

```js
await wtt.device();                          // api/device
await wtt.latest();                          // api/latest, null on no_data
await wtt.samples({ from, to, step });       // api/samples, `to` defaults to now
await wtt.range(24, 300);                    // last 24 h, 5-min averages
await wtt.devices();                         // /api/devices
await wtt.of("kitchen").latest();            // same helpers for another device
```

All helpers redirect to `/login` on `401` and throw on other errors. Public dashboards viewed without a login can only read other public devices via `wtt.of`.

## Minimal example

`dashboards/alice/dashboard.json`:

```json
{"devices":["wtt-b71c"]}
```

`dashboards/alice/index.html`:

```html
<!doctype html>
<html lang="en">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width, initial-scale=1">
  <title>Alice's room</title>
  <link rel="stylesheet" href="/style.css">
  <script src="/api.js" defer></script>
  <script src="app.js" defer></script>
</head>
<body>
  <main>
    <h1 id="name">…</h1>
    <p style="font-size:3rem" id="temp">–</p>
    <p><a href="/">All rooms</a></p>
  </main>
</body>
</html>
```

`dashboards/alice/app.js`:

```js
(async () => {
  const d = await wtt.device();
  document.getElementById("name").textContent = d.name;
  const l = await wtt.latest();
  document.getElementById("temp").textContent = l ? l.temperature.toFixed(1) + " °C" : "no data";
})();
```

## Local development

```sh
cd server
export WTT_DEV=true WTT_DB_PATH=./dev.db
go run ./cmd/wtt device create --id wtt-b71c --slug alice --name "Alice's room"
go run ./cmd/wtt user create --username alice        # prints a password
go run ./cmd/wtt samples seed --device wtt-b71c --days 7
go run ./cmd/wtt serve
```

Open `http://localhost:8080`, log in, go to `/d/alice/`. Dashboards are embedded in the binary, so restart `serve` after editing files.

## Getting it live

1. Open a pull request that **only touches your own directory** `server/web/dashboards/<your-dir>/`. PRs changing anything else (including other dashboards or shared files) will not be merged.
2. The owner reviews and merges it.
3. It goes live with the next deploy.
