(function () {
  "use strict";

  async function get(url) {
    const res = await fetch(url, { credentials: "same-origin", headers: { Accept: "application/json" } });
    if (res.status === 401) {
      window.location.href = "/login";
      throw new Error("unauthorized");
    }
    if (res.status === 404) {
      const body = await res.json().catch(() => ({}));
      if (body.error === "no_data") return null;
    }
    if (!res.ok) throw new Error(url + ": HTTP " + res.status);
    return res.json();
  }

  function now() {
    return Math.floor(Date.now() / 1000);
  }

  function client(base) {
    return {
      device: () => get(base + "api/device"),
      latest: () => get(base + "api/latest"),
      samples({ from, to, step } = {}) {
        const q = new URLSearchParams({ from: String(from), to: String(to ?? now()) });
        if (step) q.set("step", String(step));
        return get(base + "api/samples?" + q);
      },
      range(hoursBack, step) {
        const to = now();
        return this.samples({ from: to - Math.round(hoursBack * 3600), to, step });
      },
    };
  }

  window.wtt = Object.assign(client(""), {
    devices: () => get("/api/devices"),
    of: (slug) => client("/d/" + encodeURIComponent(slug) + "/"),
  });
})();
