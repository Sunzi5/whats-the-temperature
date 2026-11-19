(function () {
  "use strict";

  // ---- Settings: change freely ------------------------------------------
  const DEVICE = "teamviewer";
  const COMFORT = { tempMin: 20, tempMax: 24, humMin: 40, humMax: 60 };
  const OFFICE_HOURS = { days: [1, 2, 3, 4, 5], from: 7.5, to: 17 }; // Mon–Fri, 07:30–17:00 (hours, 7.5 = 07:30)

  // Status sentences: the first entry whose `when` matches is shown.
  // t = temperature (°C), h = humidity (%, may be null).
  const MOODS = [
    { when: (t) => t < 18, text: "Brrr. Hoodie weather — maybe close the windows?" },
    { when: (t) => t < 20, text: "A bit chilly. Hot coffee recommended. ☕" },
    { when: (t) => t > 27, text: "It's a sauna in here. Windows open, everyone! 🥵" },
    { when: (t) => t > 24, text: "Getting warm — maybe open a window." },
    { when: (t, h) => h != null && h < 30, text: "Desert mode: very dry air. Grab some water. 💧" },
    { when: (t, h) => h != null && h < COMFORT.humMin, text: "A little dry. Stay hydrated!" },
    { when: (t, h) => h != null && h > 65, text: "Pretty humid. Time for some fresh air." },
    { when: () => true, text: "Perfect office climate — good time to focus. ✨" },
  ];
  // ------------------------------------------------------------------------

  const $ = (id) => document.getElementById(id);
  const dev = wtt.of(DEVICE);
  const DAY = 86400;
  const OFFLINE_AFTER = 180;
  let latestTs = null;
  let chart = null;
  let chartData = null;

  const fmt = (v, d) => (v == null ? "–" : v.toFixed(d));
  const nowSec = () => Math.floor(Date.now() / 1000);
  const timeOf = (ts) => new Date(ts * 1000).toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" });

  function midnight(offsetDays) {
    const d = new Date();
    d.setHours(0, 0, 0, 0);
    d.setDate(d.getDate() + (offsetDays || 0));
    return Math.floor(d.getTime() / 1000);
  }

  function isOfficeHour(ts) {
    const d = new Date(ts * 1000);
    const h = d.getHours() + d.getMinutes() / 60;
    return OFFICE_HOURS.days.includes(d.getDay()) && h >= OFFICE_HOURS.from && h < OFFICE_HOURS.to;
  }

  // Value of the point closest to ts (within 15 min), or null.
  function valueAt(points, ts, key) {
    let best = null;
    for (const p of points) {
      if (p[key] == null) continue;
      if (!best || Math.abs(p.ts - ts) < Math.abs(best.ts - ts)) best = p;
    }
    return best && Math.abs(best.ts - ts) <= 900 ? best[key] : null;
  }

  function trend(el, now, before, digits, unit, flat) {
    if (now == null || before == null) {
      el.textContent = "";
      return;
    }
    const diff = now - before;
    const arrow = Math.abs(diff) < flat ? "→" : diff > 0 ? "↗" : "↘";
    const sign = diff > 0 ? "+" : diff < 0 ? "−" : "±";
    el.textContent = arrow + " " + sign + Math.abs(diff).toFixed(digits) + unit + " in the last hour";
  }

  function moodHue(t) {
    // 18 °C → blue (210), 27 °C → orange (20)
    const x = Math.min(1, Math.max(0, (t - 18) / 9));
    return Math.round(210 - x * 190);
  }

  // Fixed colour scale for the week bars: 18 °C blue → 27 °C orange.
  function tempColor(t) {
    const x = Math.min(1, Math.max(0, (t - 18) / 9));
    const mix = (a, b) => Math.round(a + (b - a) * x);
    return "rgb(" + mix(0x3b, 0xf9) + ", " + mix(0x82, 0x73) + ", " + mix(0xf6, 0x16) + ")";
  }

  // ---- Current values -----------------------------------------------------
  async function loadLatest() {
    const l = await dev.latest();
    latestTs = l ? l.ts : null;
    $("temp").textContent = fmt(l && l.temperature, 1);
    $("hum").textContent = fmt(l && l.humidity, 0);
    if (l) {
      const mood = MOODS.find((m) => m.when(l.temperature, l.humidity));
      $("mood").textContent = mood ? mood.text : "";
      document.documentElement.style.setProperty("--mood-hue", moodHue(l.temperature));
    } else {
      $("mood").textContent = "No readings from the office sensor yet.";
    }
    renderUpdated();
  }

  function renderUpdated() {
    const el = $("updated");
    if (latestTs == null) {
      el.textContent = "No data yet";
      $("hero").classList.add("offline");
      return;
    }
    const s = Math.max(0, nowSec() - latestTs);
    const offline = s > OFFLINE_AFTER;
    $("hero").classList.toggle("offline", offline);
    el.classList.toggle("stale", offline);
    if (offline) {
      const d = new Date(latestTs * 1000);
      el.textContent = "Sensor offline since " + d.toLocaleString([], { weekday: "short", hour: "2-digit", minute: "2-digit" });
    } else {
      el.textContent = "Updated " + (s < 90 ? s + " s" : Math.round(s / 60) + " min") + " ago";
    }
  }

  function renderClock() {
    $("clock").textContent = new Date().toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" });
  }

  // ---- Today, yesterday, trends, comfort, chart ---------------------------
  async function loadDay() {
    const today = midnight(0);
    const yesterday = midnight(-1);
    const res = await dev.samples({ from: yesterday, to: nowSec(), step: 300 });
    const pts = res ? res.points : [];
    const todayPts = pts.filter((p) => p.ts >= today);
    const ydayPts = pts.filter((p) => p.ts < today);

    // Trends: latest point vs. one hour earlier.
    const last = todayPts.length ? todayPts[todayPts.length - 1] : pts[pts.length - 1];
    if (last) {
      trend($("temp-trend"), last.temperature, valueAt(pts, last.ts - 3600, "temperature"), 1, " °C", 0.2);
      trend($("hum-trend"), last.humidity, valueAt(pts, last.ts - 3600, "humidity"), 0, " %", 1);
    }

    // Min / max today.
    let min = null;
    let max = null;
    for (const p of todayPts) {
      if (!min || p.temperature < min.temperature) min = p;
      if (!max || p.temperature > max.temperature) max = p;
    }
    $("min").textContent = min ? fmt(min.temperature, 1) + " °C" : "–";
    $("min-at").textContent = min ? "at " + timeOf(min.ts) : "";
    $("max").textContent = max ? fmt(max.temperature, 1) + " °C" : "–";
    $("max-at").textContent = max ? "at " + timeOf(max.ts) : "";

    // Compared to yesterday at the same time.
    const yday = last ? valueAt(ydayPts, last.ts - DAY, "temperature") : null;
    if (last && yday != null) {
      const diff = last.temperature - yday;
      $("vs").textContent =
        Math.abs(diff) < 0.2 ? "About the same" : (diff > 0 ? "+" : "−") + Math.abs(diff).toFixed(1) + " °C " + (diff > 0 ? "warmer" : "cooler");
    } else {
      $("vs").textContent = "–";
    }

    // Share of today's office hours in the comfort range.
    const office = todayPts.filter((p) => isOfficeHour(p.ts));
    if (office.length) {
      const ok = office.filter(
        (p) =>
          p.temperature >= COMFORT.tempMin &&
          p.temperature <= COMFORT.tempMax &&
          (p.humidity == null || (p.humidity >= COMFORT.humMin && p.humidity <= COMFORT.humMax)),
      ).length;
      const pct = Math.round((ok / office.length) * 100);
      $("comfort").textContent = pct + " %";
      $("comfort-fill").style.width = pct + "%";
      $("comfort-note").textContent = COMFORT.tempMin + "–" + COMFORT.tempMax + " °C, " + COMFORT.humMin + "–" + COMFORT.humMax + " % humidity";
    } else {
      $("comfort").textContent = "–";
      $("comfort-fill").style.width = "0";
      $("comfort-note").textContent = "No office hours yet today";
    }

    chartData = { today, todayPts, ydayPts };
    drawChart();
  }

  function cssVar(name) {
    return getComputedStyle(document.documentElement).getPropertyValue(name).trim();
  }

  function officeHoursPlugin(today) {
    return {
      hooks: {
        drawClear: (u) => {
          if (!OFFICE_HOURS.days.includes(new Date(today * 1000).getDay())) return;
          const x0 = u.valToPos(today + OFFICE_HOURS.from * 3600, "x", true);
          const x1 = u.valToPos(today + OFFICE_HOURS.to * 3600, "x", true);
          u.ctx.save();
          u.ctx.fillStyle = "rgba(14, 142, 233, 0.12)";
          u.ctx.fillRect(x0, u.bbox.top, x1 - x0, u.bbox.height);
          u.ctx.restore();
        },
      },
    };
  }

  function tooltipPlugin() {
    let tip;
    const row = (label, v, unit, color) =>
      v == null ? "" : `<div><i style="background:${color}"></i>${label} <b>${v.toFixed(1)} ${unit}</b></div>`;
    return {
      hooks: {
        init: (u) => {
          tip = document.createElement("div");
          tip.className = "chart-tip";
          tip.hidden = true;
          u.over.appendChild(tip);
          u.over.addEventListener("mouseleave", () => (tip.hidden = true));
        },
        setCursor: (u) => {
          const i = u.cursor.idx;
          const [, yda, temp, hum] = u.data;
          if (i == null || (temp[i] == null && hum[i] == null && yda[i] == null)) {
            tip.hidden = true;
            return;
          }
          tip.innerHTML =
            `<div class="chart-tip-time">${timeOf(u.data[0][i])}</div>` +
            row("Temperature", temp[i], "°C", "#f97316") +
            row("Humidity", hum[i], "%", "#3b82f6") +
            row("Yesterday", yda[i], "°C", "rgba(249, 115, 22, 0.45)");
          tip.hidden = false;
          const left = u.cursor.left;
          const flip = left > u.over.clientWidth / 2;
          tip.style.left = flip ? "" : left + 12 + "px";
          tip.style.right = flip ? u.over.clientWidth - left + 12 + "px" : "";
          tip.style.top = Math.max(0, Math.min(u.cursor.top - 20, u.over.clientHeight - tip.offsetHeight)) + "px";
        },
      },
    };
  }

  function chartWidth() {
    return Math.max(260, $("chart").clientWidth);
  }

  function drawChart() {
    if (chart) chart.destroy();
    chart = null;
    if (!chartData) return;
    const { today, todayPts, ydayPts } = chartData;

    // Put yesterday and today on one 5-minute grid for today's axis.
    const xs = [];
    for (let t = today; t < today + DAY; t += 300) xs.push(t);
    const byTs = (list, shift) => {
      const m = new Map(list.map((p) => [p.ts + shift, p]));
      return (key) => xs.map((t) => (m.has(t) ? m.get(t)[key] : null));
    };
    const tod = byTs(todayPts, 0);
    const yda = byTs(ydayPts, DAY);

    const axis = { stroke: cssVar("--muted"), grid: { stroke: cssVar("--border") }, ticks: { stroke: cssVar("--border") } };
    const opts = {
      width: chartWidth(),
      height: 260,
      legend: { show: false },
      cursor: { drag: { x: false, y: false } },
      plugins: [officeHoursPlugin(today), tooltipPlugin()],
      scales: { x: { time: true, range: [today, today + DAY] }, hum: { range: [0, 100] } },
      axes: [
        Object.assign({ values: (u, ticks) => ticks.map((t) => timeOf(t)) }, axis),
        Object.assign({ size: 48, values: (u, ticks) => ticks.map((t) => t + "°") }, axis),
        Object.assign({ scale: "hum", side: 1, size: 44, grid: { show: false }, values: (u, ticks) => ticks.map((t) => t + "%") }, axis),
      ],
      series: [
        {},
        { label: "Yesterday", stroke: "rgba(249, 115, 22, 0.45)", width: 1.5, dash: [5, 4], spanGaps: false },
        { label: "Temperature", stroke: "#f97316", width: 2.5, fill: "rgba(249, 115, 22, 0.08)" },
        { label: "Humidity", scale: "hum", stroke: "#3b82f6", width: 1.5 },
      ],
    };
    chart = new uPlot(opts, [xs, yda("temperature"), tod("temperature"), tod("humidity")], $("chart"));
  }

  // ---- This week ------------------------------------------------------------
  async function loadWeek() {
    const from = midnight(-6);
    const res = await dev.samples({ from, to: nowSec(), step: 300 });
    const pts = res ? res.points : [];
    const days = [];
    for (let i = 0; i < 7; i++) {
      const start = midnight(-6 + i);
      const end = midnight(-5 + i);
      const temps = pts.filter((p) => p.ts >= start && p.ts < end).map((p) => p.temperature);
      days.push({ start, lo: temps.length ? Math.min(...temps) : null, hi: temps.length ? Math.max(...temps) : null });
    }
    const all = days.filter((d) => d.lo != null);
    const lo = all.length ? Math.floor(Math.min(...all.map((d) => d.lo))) : 18;
    const hi = all.length ? Math.ceil(Math.max(...all.map((d) => d.hi))) : 26;
    const span = Math.max(1, hi - lo);

    const box = $("week");
    box.replaceChildren();
    for (const d of days) {
      const row = document.createElement("div");
      row.className = "week-row" + (d.start === midnight(0) ? " today" : "");
      const name = document.createElement("span");
      name.textContent = d.start === midnight(0) ? "Today" : new Date(d.start * 1000).toLocaleDateString([], { weekday: "short" });
      const low = document.createElement("span");
      low.className = "lo";
      low.textContent = d.lo == null ? "–" : d.lo.toFixed(1) + "°";
      const track = document.createElement("div");
      track.className = "week-track";
      if (d.lo != null) {
        const bar = document.createElement("div");
        bar.className = "week-bar";
        bar.style.left = ((d.lo - lo) / span) * 100 + "%";
        bar.style.width = Math.max(2, ((d.hi - d.lo) / span) * 100) + "%";
        bar.style.background = "linear-gradient(90deg, " + tempColor(d.lo) + ", " + tempColor(d.hi) + ")";
        track.append(bar);
      }
      const high = document.createElement("span");
      high.textContent = d.hi == null ? "–" : d.hi.toFixed(1) + "°";
      row.append(name, low, track, high);
      box.append(row);
    }
  }

  async function loadSession() {
    const s = await wtt.session().catch(() => null);
    $("login").hidden = !!(s && s.logged_in);
    $("login").href = "/login?next=" + encodeURIComponent(location.pathname);
  }

  const safe = (fn) => () => fn().catch((err) => console.error(err));

  let resizeTimer;
  window.addEventListener("resize", () => {
    clearTimeout(resizeTimer);
    resizeTimer = setTimeout(() => chart && chart.setSize({ width: chartWidth(), height: 260 }), 150);
  });
  window.matchMedia("(prefers-color-scheme: dark)").addEventListener("change", drawChart);

  renderClock();
  safe(loadSession)();
  safe(loadLatest)();
  safe(loadDay)();
  safe(loadWeek)();
  setInterval(safe(loadLatest), 60 * 1000);
  setInterval(safe(loadDay), 5 * 60 * 1000);
  setInterval(safe(loadWeek), 5 * 60 * 1000);
  setInterval(() => {
    renderUpdated();
    renderClock();
  }, 1000);
})();
