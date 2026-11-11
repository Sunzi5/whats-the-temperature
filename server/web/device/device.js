(function () {
  "use strict";

  const $ = (id) => document.getElementById(id);
  const id = decodeURIComponent(location.pathname.split("/")[2] || "");
  const dev = wtt.of(id);
  const series = [
    { key: "temperature", el: "chart-temperature", label: "Temperature", unit: " °C", digits: 1, color: "#ef4444" },
    { key: "humidity", el: "chart-humidity", label: "Humidity", unit: " %", digits: 0, color: "#3b82f6" },
  ];
  let range = { hours: 24, step: 300 };
  let data = null;
  let charts = [];
  let latestTs = null;

  function fmt(v, digits, unit) {
    return v == null ? "–" : v.toFixed(digits) + unit;
  }

  function cssVar(name) {
    return getComputedStyle(document.documentElement).getPropertyValue(name).trim();
  }

  function renderUpdated() {
    if (latestTs == null) {
      $("updated").textContent = "No data yet";
      return;
    }
    const s = Math.max(0, Math.floor(Date.now() / 1000) - latestTs);
    let text = s + " s";
    if (s >= 5400) text = Math.round(s / 3600) + " h";
    else if (s >= 90) text = Math.round(s / 60) + " min";
    $("updated").textContent = "updated " + text + " ago";
  }

  async function loadDevice() {
    const d = await dev.device();
    if (!d) {
      $("name").textContent = "Unknown room";
      return;
    }
    $("name").textContent = d.name || d.id;
    document.title = (d.name || d.id) + " · What's the Temperature";
    $("badge").textContent = d.online ? "online" : "offline";
    $("badge").classList.toggle("online", !!d.online);
    if (!d.logged_in) {
      $("back").textContent = "Log in";
      $("back").href = "/login?next=" + encodeURIComponent(location.pathname);
    }
  }

  async function loadLatest() {
    const l = await dev.latest();
    $("now-temperature").textContent = fmt(l && l.temperature, 1, " °C");
    $("now-humidity").textContent = fmt(l && l.humidity, 0, " %");
    latestTs = l ? l.ts : null;
    renderUpdated();
  }

  function width(el) {
    return Math.max(200, el.clientWidth);
  }

  function draw() {
    charts.forEach((c) => c.destroy());
    charts = [];
    const pts = data ? data.points : [];
    $("empty").hidden = pts.length > 0;
    $("charts").hidden = pts.length === 0;
    if (!pts.length) return;

    const xs = pts.map((p) => p.ts);
    const axis = { stroke: cssVar("--muted"), grid: { stroke: cssVar("--border") }, ticks: { stroke: cssVar("--border") } };
    for (const s of series) {
      const host = $(s.el);
      const opts = {
        width: width(host),
        height: 180,
        cursor: { sync: { key: "wtt", setSeries: false } },
        scales: { x: { time: true, range: () => [data.from, data.to] } },
        axes: [axis, Object.assign({ size: 50 }, axis)],
        series: [
          {},
          {
            label: s.label,
            stroke: s.color,
            width: 2,
            fill: s.color + "22",
            value: (u, v) => fmt(v, s.digits, s.unit),
          },
        ],
      };
      charts.push(new uPlot(opts, [xs, pts.map((p) => p[s.key])], host));
    }
  }

  async function loadSamples() {
    data = await dev.range(range.hours, range.step);
    draw();
  }

  function safe(fn) {
    return () => fn().catch((err) => console.error(err));
  }

  $("ranges").addEventListener("click", (e) => {
    const b = e.target.closest("button");
    if (!b) return;
    for (const other of $("ranges").querySelectorAll("button")) other.setAttribute("aria-pressed", String(other === b));
    range = { hours: Number(b.dataset.hours), step: Number(b.dataset.step) };
    safe(loadSamples)();
  });

  let resizeTimer;
  window.addEventListener("resize", () => {
    clearTimeout(resizeTimer);
    resizeTimer = setTimeout(() => {
      for (const [i, c] of charts.entries()) c.setSize({ width: width($(series[i].el)), height: 180 });
    }, 150);
  });
  window.matchMedia("(prefers-color-scheme: dark)").addEventListener("change", draw);

  safe(loadDevice)();
  safe(loadLatest)();
  safe(loadSamples)();
  setInterval(safe(loadDevice), 60000);
  setInterval(safe(loadLatest), 60000);
  setInterval(safe(loadSamples), 300000);
  setInterval(renderUpdated, 1000);
})();
