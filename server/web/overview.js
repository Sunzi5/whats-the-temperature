(function () {
  "use strict";

  const list = document.getElementById("devices");
  const status = document.getElementById("status");

  function el(tag, props, children) {
    const n = document.createElement(tag);
    Object.assign(n, props || {});
    for (const c of children || []) n.append(c);
    return n;
  }

  function fmt(v, digits, unit) {
    return v == null ? "–" : v.toFixed(digits) + unit;
  }

  function ago(ts) {
    if (!ts) return "never seen";
    const s = Math.max(0, Math.floor(Date.now() / 1000) - ts);
    if (s < 90) return "updated " + s + " s ago";
    if (s < 5400) return "updated " + Math.round(s / 60) + " min ago";
    if (s < 172800) return "updated " + Math.round(s / 3600) + " h ago";
    return "updated " + Math.round(s / 86400) + " d ago";
  }

  function value(label, text) {
    return el("div", {}, [el("dt", { textContent: label }), el("dd", { textContent: text })]);
  }

  async function latestFor(d) {
    if ("latest" in d) return d.latest;
    try {
      const res = await fetch("/d/" + encodeURIComponent(d.slug) + "/api/latest", { credentials: "same-origin" });
      if (res.status === 401) window.location.href = "/login";
      return res.ok ? res.json() : null;
    } catch {
      return null;
    }
  }

  function tile(d, latest) {
    const badge = el("span", { className: "badge" + (d.online ? " online" : ""), textContent: d.online ? "online" : "offline" });
    const values = latest
      ? el("dl", { className: "values" }, [
          value("Temperature", fmt(latest.temperature, 1, " °C")),
          value("Humidity", fmt(latest.humidity, 0, " %")),
          value("Air quality (CO₂-eq. est.)", fmt(latest.gas_ppm, 0, " ppm")),
        ])
      : el("p", { className: "muted", textContent: "No data yet" });
    return el("a", { className: "card tile", href: "/d/" + encodeURIComponent(d.slug) + "/" }, [
      el("div", { className: "tile-head" }, [el("h2", { textContent: d.name || d.slug }), badge]),
      values,
      el("div", { className: "muted", textContent: ago(latest ? latest.ts : d.last_seen_at) }),
    ]);
  }

  async function load() {
    try {
      const devices = await window.wtt.devices();
      if (!devices.length) {
        list.replaceChildren();
        status.textContent = "No devices yet.";
        status.hidden = false;
        return;
      }
      const latest = await Promise.all(devices.map(latestFor));
      list.replaceChildren(...devices.map((d, i) => tile(d, latest[i])));
      status.hidden = true;
    } catch (err) {
      status.textContent = "Could not load devices.";
      status.hidden = false;
      console.error(err);
    }
  }

  load();
  setInterval(load, 60000);
})();
