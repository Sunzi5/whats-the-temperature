(function () {
  "use strict";

  const deviceList = document.getElementById("device-list");
  const userList = document.getElementById("user-list");
  const open = new Set();
  const notes = {};
  let me = "";

  const errors = {
    conflict: "That name is already taken.",
    last_admin: "There must be at least one admin left.",
    not_found: "Not found (maybe deleted meanwhile).",
  };

  function el(tag, props, children) {
    const n = document.createElement(tag);
    Object.assign(n, props || {});
    for (const c of children || []) n.append(c);
    return n;
  }

  async function api(method, url, body) {
    const opts = { method, credentials: "same-origin", headers: { Accept: "application/json" } };
    if (body !== undefined) {
      opts.headers["Content-Type"] = "application/json";
      opts.body = JSON.stringify(body);
    }
    const res = await fetch(url, opts);
    if (res.status === 401) {
      window.location.href = "/login?next=" + encodeURIComponent(location.pathname);
      throw new Error("unauthorized");
    }
    const data = res.status === 204 ? null : await res.json().catch(() => null);
    if (!res.ok) {
      const code = data && data.error;
      let msg = errors[code] || "Failed (" + (code || "HTTP " + res.status) + ").";
      if (code === "validation") msg = "Invalid " + data.field + ".";
      throw new Error(msg);
    }
    return data;
  }

  // note renders a message; pre holds a value shown once (secret, password).
  function note(n) {
    if (!n) return null;
    const box = el("div", { className: "msg" + (n.error ? " error" : ""), textContent: n.text });
    if (n.pre) box.append(el("pre", { textContent: n.pre }));
    return box;
  }

  function show(target, n) {
    target.className = "msg" + (n && n.error ? " error" : "");
    target.hidden = !n;
    target.replaceChildren();
    if (!n) return;
    target.append(n.text);
    if (n.pre) target.append(el("pre", { textContent: n.pre }));
  }

  function defines(id, secret) {
    return '#define DEVICE_ID     "' + id + '"\n#define DEVICE_SECRET "' + secret + '"';
  }

  function utcInput(d) {
    return d.toISOString().slice(0, 16);
  }

  function fromUTC(v) {
    const t = Date.parse(v + ":00Z");
    return Number.isNaN(t) ? null : Math.floor(t / 1000);
  }

  function fmtUTC(ts) {
    return new Date(ts * 1000).toISOString().replace("T", " ").slice(0, 19) + " UTC";
  }

  function fmtSample(s) {
    return fmtUTC(s.ts) + " (" + s.temperature.toFixed(1) + " °C)";
  }

  async function deviceAction(id, fn) {
    try {
      notes[id] = await fn();
    } catch (err) {
      notes[id] = { text: err.message, error: true };
    }
    await loadDevices();
  }

  function deviceItem(d) {
    const enc = encodeURIComponent(d.id);
    const base = "/api/admin/devices/" + enc;

    const summary = el("summary", {}, [
      el("span", { className: "title", textContent: d.name }),
      el("span", { className: "muted", textContent: d.id }),
      el("span", { className: "badge" + (d.online ? " online" : ""), textContent: d.online ? "online" : "offline" }),
    ]);
    if (d.public) summary.append(el("span", { className: "badge online", textContent: "public" }));

    const rename = el("form", { className: "form-row" }, [
      el("label", {}, ["Name", el("input", { name: "name", value: d.name, required: true, maxLength: 100 })]),
      el("button", { type: "submit", textContent: "Rename" }),
    ]);
    rename.addEventListener("submit", (e) => {
      e.preventDefault();
      const name = rename.elements.name.value.trim();
      deviceAction(d.id, async () => {
        await api("PATCH", base, { name });
        return { text: "Renamed to " + name + "." };
      });
    });

    const pub = el("button", { type: "button", textContent: d.public ? "Make private" : "Make public" });
    pub.addEventListener("click", () =>
      deviceAction(d.id, async () => {
        await api("PATCH", base, { public: !d.public });
        return { text: d.public ? "Device now requires login." : "Device is now public." };
      }),
    );

    const now = new Date();
    const midnight = new Date(Date.UTC(now.getUTCFullYear(), now.getUTCMonth(), now.getUTCDate()));
    const range = el("form", { className: "form-row" }, [
      el("label", {}, ["From (UTC)", el("input", { name: "from", type: "datetime-local", value: utcInput(midnight), required: true })]),
      el("label", {}, ["To (UTC, excl.)", el("input", { name: "to", type: "datetime-local", value: utcInput(now), required: true })]),
      el("button", { type: "submit", textContent: "Preview" }),
    ]);
    const rangeOut = el("div", { hidden: true });
    let previewVersion = 0;
    range.addEventListener("input", () => {
      previewVersion++;
      show(rangeOut, null);
    });
    range.addEventListener("submit", async (e) => {
      e.preventDefault();
      const version = ++previewVersion;
      const from = fromUTC(range.elements.from.value);
      const to = fromUTC(range.elements.to.value);
      const q = "?from=" + from + "&to=" + to;
      show(rangeOut, { text: "Loading preview…" });
      try {
        const p = await api("GET", base + "/samples" + q);
        if (version !== previewVersion) return;
        if (!p.count) {
          show(rangeOut, { text: "No samples in this range." });
          return;
        }
        show(rangeOut, { text: p.count + " sample(s), first " + fmtSample(p.first) + ", last " + fmtSample(p.last) + "." });
        const del = el("button", { type: "button", className: "danger", textContent: "Delete " + p.count + " sample(s)" });
        del.addEventListener("click", () =>
          deviceAction(d.id, async () => {
            const r = await api("DELETE", base + "/samples" + q);
            return { text: "Deleted " + r.deleted + " sample(s)." };
          }),
        );
        rangeOut.append(el("div", { className: "actions" }, [del]));
      } catch (err) {
        if (version !== previewVersion) return;
        show(rangeOut, { text: err.message, error: true });
      }
    });

    const confirmInput = el("input", { name: "confirm", placeholder: d.id, autocomplete: "off" });
    const delBtn = el("button", { type: "submit", className: "danger", textContent: "Delete device", disabled: true });
    confirmInput.addEventListener("input", () => (delBtn.disabled = confirmInput.value !== d.id));
    const remove = el("form", { className: "form-row" }, [el("label", {}, ["Type the id to confirm", confirmInput]), delBtn]);
    remove.addEventListener("submit", (e) => {
      e.preventDefault();
      if (confirmInput.value !== d.id) return;
      deviceAction(d.id, async () => {
        await api("DELETE", base);
        open.delete(d.id);
        showTop("device-msg", { text: "Device " + d.id + " and all its samples deleted." });
        return null;
      });
    });

    const panel = el("div", { className: "panel" }, [
      note(notes[d.id]) || "",
      el("div", {}, [el("a", { href: "/device/" + enc + "/", textContent: "Open device page" })]),
      rename,
      el("div", { className: "actions" }, [pub]),
      el("div", {}, [el("h3", { textContent: "Delete samples" }), range, rangeOut]),
      el("div", {}, [el("h3", { textContent: "Delete device" }), remove]),
    ]);
    delete notes[d.id];

    const item = el("details", { className: "card", open: open.has(d.id) }, [summary, panel]);
    item.dataset.id = d.id;
    item.addEventListener("toggle", () => (item.open ? open.add(d.id) : open.delete(d.id)));
    return item;
  }

  function showTop(id, n) {
    show(document.getElementById(id), n);
  }

  async function loadDevices() {
    try {
      const devices = await api("GET", "/api/admin/devices");
      window.wttTiles.render(devices);
      deviceList.replaceChildren(...devices.map(deviceItem));
    } catch (err) {
      window.wttTiles.failed(err);
      showTop("device-msg", { text: "Could not load devices: " + err.message, error: true });
    }
  }

  function userRow(u, msg = el("div", { className: "msg", hidden: true })) {
    const base = "/api/admin/users/" + encodeURIComponent(u.username);
    let leaving = false;

    async function act(fn, reload) {
      try {
        show(msg, await fn());
      } catch (err) {
        show(msg, { text: err.message, error: true });
        return;
      }
      if (reload && !leaving) await loadUsers(u.username, msg);
    }

    function button(text, cls, fn, reload) {
      const b = el("button", { type: "button", textContent: text, className: cls || "" });
      b.addEventListener("click", () => act(fn, reload));
      return b;
    }

    const title = el("div", {}, [el("span", { className: "title", textContent: u.username })]);
    if (u.admin) title.append(" ", el("span", { className: "badge online", textContent: "admin" }));
    if (u.username === me) title.append(" ", el("span", { className: "muted", textContent: "(you)" }));

    const actions = el("div", { className: "actions" }, [
      button("Reset password", "", async () => {
        if (!confirm("Reset the password of " + u.username + "?")) return null;
        const r = await api("POST", base + "/reset-password");
        return { text: "New password for " + r.username + ". Shown only once:", pre: r.password };
      }),
      button("Log out everywhere", "", async () => {
        const r = await api("POST", base + "/logout");
        return { text: "Ended " + r.deleted + " session(s)." };
      }),
      button(u.admin ? "Remove admin" : "Make admin", "", async () => {
        const r = await api("PATCH", base, { admin: !u.admin });
        if (u.username === me && !r.admin) {
          leaving = true;
          window.location.href = "/";
        }
        return { text: r.admin ? u.username + " is now an admin." : u.username + " is no longer an admin." };
      }, true),
      button("Delete", "danger", async () => {
        if (!confirm("Delete user " + u.username + "?")) return null;
        await api("DELETE", base);
        showTop("user-msg", { text: "User " + u.username + " deleted." });
        await loadUsers();
        return null;
      }),
    ]);

    return el("div", { className: "card" }, [el("div", { className: "user-row" }, [title, actions]), msg]);
  }

  // loadUsers re-renders the list, keeping msg under the row of keep.
  async function loadUsers(keep, msg) {
    try {
      const users = await api("GET", "/api/admin/users");
      userList.replaceChildren(...users.map((u) => userRow(u, u.username === keep ? msg : undefined)));
    } catch (err) {
      showTop("user-msg", { text: "Could not load users: " + err.message, error: true });
    }
  }

  const deviceForm = document.getElementById("device-create");
  deviceForm.addEventListener("submit", async (e) => {
    e.preventDefault();
    const f = deviceForm.elements;
    try {
      const r = await api("POST", "/api/admin/devices", { id: f.id.value.trim(), name: f.name.value.trim(), public: f.public.checked });
      deviceForm.reset();
      showTop("device-msg", { text: "Device " + r.id + " created. Shown only once, put this into collector/include/secrets.h:", pre: defines(r.id, r.secret) });
      await loadDevices();
    } catch (err) {
      showTop("device-msg", { text: err.message, error: true });
    }
  });

  const userForm = document.getElementById("user-create");
  userForm.addEventListener("submit", async (e) => {
    e.preventDefault();
    const f = userForm.elements;
    try {
      const r = await api("POST", "/api/admin/users", { username: f.username.value.trim().toLowerCase(), admin: f.admin.checked });
      userForm.reset();
      showTop("user-msg", { text: "User " + r.username + " created. Password, shown only once:", pre: r.password });
      await loadUsers();
    } catch (err) {
      showTop("user-msg", { text: err.message, error: true });
    }
  });

  window.wtt.me().then((m) => {
    me = m.username;
    loadUsers();
  });
  loadDevices();
})();
