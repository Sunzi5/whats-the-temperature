(function () {
  "use strict";

  const boards = document.getElementById("dashboards");
  const status = document.getElementById("status");

  function el(tag, props, children) {
    const n = document.createElement(tag);
    Object.assign(n, props || {});
    for (const c of children || []) n.append(c);
    return n;
  }

  function board(b) {
    const children = [el("span", { textContent: b.name })];
    if (b.public) children.push(el("span", { className: "badge", textContent: "public" }));
    return el("a", { className: "card board", href: "/d/" + encodeURIComponent(b.name) + "/" }, children);
  }

  async function load() {
    try {
      const [me, list] = await Promise.all([window.wtt.me(), window.wtt.dashboards()]);
      document.getElementById("hello").textContent = "Hi " + me.username;
      document.getElementById("admin-link").hidden = !me.admin;
      boards.replaceChildren(...list.map(board));
      status.textContent = "No dashboards yet.";
      status.hidden = list.length > 0;
    } catch (err) {
      status.textContent = "Could not load dashboards.";
      status.hidden = false;
      console.error(err);
    }
  }

  load();
})();
