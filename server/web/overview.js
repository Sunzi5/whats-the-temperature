(function () {
  "use strict";

  const list = document.getElementById("devices");
  const status = document.getElementById("status");
  const boards = document.getElementById("dashboards");
  const boardsSection = document.getElementById("dashboards-section");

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

  function tile(d) {
    const latest = d.latest;
    const badge = el("span", { className: "badge" + (d.online ? " online" : ""), textContent: d.online ? "online" : "offline" });
    const values = latest
      ? el("dl", { className: "values" }, [
          value("Temperature", fmt(latest.temperature, 1, " °C")),
          value("Humidity", fmt(latest.humidity, 0, " %")),
        ])
      : el("p", { className: "muted", textContent: "No data yet" });
    return el("a", { className: "card tile", href: "/device/" + encodeURIComponent(d.id) + "/" }, [
      el("div", { className: "tile-head" }, [el("h2", { textContent: d.name || d.id }), badge]),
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
      list.replaceChildren(...devices.map(tile));
      status.hidden = true;
    } catch (err) {
      status.textContent = "Could not load devices.";
      status.hidden = false;
      console.error(err);
    }
  }

  function board(b) {
    const children = [el("span", { textContent: b.name })];
    if (b.public) children.push(el("span", { className: "badge", textContent: "public" }));
    return el("a", { className: "card tile board", href: "/d/" + encodeURIComponent(b.name) + "/" }, children);
  }

  async function loadDashboards() {
    try {
      const list = await window.wtt.dashboards();
      boards.replaceChildren(...list.map(board));
      boardsSection.hidden = list.length === 0;
    } catch (err) {
      console.error(err);
    }
  }

  load();
  loadDashboards();
  setInterval(load, 60000);
})();
