(function () {
  "use strict";

  function toLogin() {
    window.location.href = "/login?next=" + encodeURIComponent(location.pathname + location.search);
  }

  // get fetches JSON. With soft set, 401 and 404 resolve to null instead of redirecting.
  async function get(url, soft) {
    const res = await fetch(url, { credentials: "same-origin", headers: { Accept: "application/json" } });
    if (soft && (res.status === 401 || res.status === 404)) return null;
    if (res.status === 401) {
      toLogin();
      throw new Error("unauthorized");
    }
    if (!res.ok) throw new Error(url + ": HTTP " + res.status);
    return res.json();
  }

  function now() {
    return Math.floor(Date.now() / 1000);
  }

  function of(id) {
    const base = "/api/devices/" + encodeURIComponent(id);
    return {
      device: () => get(base, true),
      latest: () => get(base + "/latest", true),
      samples({ from, to, step } = {}) {
        const q = new URLSearchParams({ from: String(from), to: String(to ?? now()) });
        if (step) q.set("step", String(step));
        return get(base + "/samples?" + q, true);
      },
      range(hoursBack, step) {
        const to = now();
        return this.samples({ from: to - Math.round(hoursBack * 3600), to, step });
      },
    };
  }

  window.wtt = {
    devices: () => get("/api/devices"),
    dashboards: () => get("/api/dashboards"),
    session: () => get("/api/session"),
    of,
  };
})();
