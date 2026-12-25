// The configuration area (ADR 0041): tiles of the deployment's databases
// and integrations, like the documentation binder, and each item's
// settings, which a deployment manager may change with a reason; and the
// court's configuration files, shown read-only. Every
// text the server sends is set as text, never as markup.
"use strict";

const $ = (id) => document.getElementById(id);
const el = (tag, props = {}, ...kids) => {
  const e = document.createElement(tag);
  for (const [k, v] of Object.entries(props)) {
    if (k === "text") e.textContent = v;
    else if (k === "class") e.className = v;
    else if (k.startsWith("aria-") || k === "role" || k === "for" || k === "type" || k === "name") e.setAttribute(k, v);
    else e[k] = v;
  }
  for (const kid of kids) if (kid != null) e.append(kid);
  return e;
};

// Tile drawings: strokes on a 24-unit grid.
const icons = {
  database: ["M4 6c0-1.7 3.6-3 8-3s8 1.3 8 3-3.6 3-8 3-8-1.3-8-3Z", "M4 6v12c0 1.7 3.6 3 8 3s8-1.3 8-3V6", "M4 12c0 1.7 3.6 3 8 3s8-1.3 8-3"],
  replica: ["M3 7c0-1.4 2.7-2.5 6-2.5S15 5.6 15 7s-2.7 2.5-6 2.5S3 8.4 3 7Z", "M3 7v9c0 1.4 2.7 2.5 6 2.5", "M15 7v3", "M13 15h8m-3-3 3 3-3 3"],
  globe: ["M12 3a9 9 0 1 0 0 18 9 9 0 0 0 0-18Z", "M3 12h18", "M12 3c2.5 2.6 3.8 5.6 3.8 9s-1.3 6.4-3.8 9c-2.5-2.6-3.8-5.6-3.8-9S9.5 5.6 12 3Z"],
  queue: ["M4 5h16v4H4Z", "M4 10h16v4H4Z", "M4 15h16v4H4Z"],
  note: ["M5 3h10l4 4v14H5Z", "M15 3v4h4", "M8 12h8M8 16h6"],
  gear: ["M12 9a3 3 0 1 0 0 6 3 3 0 0 0 0-6Z", "M12 2v3M12 19v3M2 12h3M19 12h3M4.9 4.9 7 7M17 17l2.1 2.1M4.9 19.1 7 17M17 7l2.1-2.1"],
  inbox: ["M3 13 6 4h12l3 9v7H3Z", "M3 13h5l1 3h6l1-3h5"],
  shield: ["M12 3 4 6v6c0 4.4 3.4 8.2 8 9 4.6-.8 8-4.6 8-9V6Z", "m9 12 2 2 4-4"],
  car: ["M5 16V11l2-5h10l2 5v5Z", "M5 16v2M19 16v2", "M7.5 13.5h.01M16.5 13.5h.01", "M5 11h14"],
  lock: ["M6 11h12v10H6Z", "M8 11V7a4 4 0 0 1 8 0v4"],
  mail: ["M3 6h18v12H3Z", "m3 7 9 6 9-6"],
  at: ["M16 12a4 4 0 1 1-1.2-2.8", "M16 8v5a2 2 0 0 0 4 0v-1a8 8 0 1 0-3.1 6.3"],
  card: ["M3 6h18v12H3Z", "M3 10h18", "M7 15h4"],
  key: ["M8 14a4 4 0 1 1 0-8 4 4 0 0 1 0 8Z", "M11 11l9 9M17 17l2-2M15 15l2-2"],
  archive: ["M3 4h18v4H3Z", "M5 8v12h14V8", "M10 12h4"],
  checklist: ["M9 6h11M9 12h11M9 18h11", "m3.5 6 1.5 1.5L7.5 5", "m3.5 12 1.5 1.5L7.5 11", "m3.5 18 1.5 1.5L7.5 17"],
  search: ["M10.5 4a6.5 6.5 0 1 0 0 13 6.5 6.5 0 0 0 0-13Z", "m16 16 5 5"],
  pulse: ["M3 12h4l2-6 4 12 2-6h6"],
};
function icon(name) {
  const ns = "http://www.w3.org/2000/svg";
  const svg = document.createElementNS(ns, "svg");
  svg.setAttribute("viewBox", "0 0 24 24");
  svg.setAttribute("class", "tile-icon");
  svg.setAttribute("aria-hidden", "true");
  for (const d of icons[name] || icons.gear) {
    const p = document.createElementNS(ns, "path");
    p.setAttribute("d", d);
    svg.append(p);
  }
  return svg;
}

let me = null;
let catalog = null;
let current = null; // the open item's view
let editing = false;

async function api(path, opts = {}) {
  const init = { credentials: "same-origin", ...opts };
  if (opts.body !== undefined) {
    init.method = init.method || "POST";
    init.headers = { "Content-Type": "application/json" };
    init.body = JSON.stringify(opts.body);
  }
  const res = await fetch("api/" + path, init);
  let data = null;
  if (res.status !== 204) {
    try { data = await res.json(); } catch { data = null; }
  }
  return { status: res.status, ok: res.ok, data };
}

function showStatus(text) {
  const s = $("load-status");
  s.textContent = text;
  s.hidden = !text;
}

async function start() {
  const r = await api("me");
  if (!r.ok) { showStatus("The configuration service could not be reached."); return; }
  me = r.data;
  if (!me.signedIn) { await showSignIn(); return; }
  $("who").hidden = false;
  $("who-name").textContent = me.user.name;
  $("who-role").textContent = me.canChange ? "Deployment manager" : me.user.title + " · view only";
  if (me.dev) await fillSwitcher();
  const c = await api("catalog");
  if (!c.ok) { showStatus((c.data && c.data.error) || "The configuration could not be loaded."); return; }
  catalog = c.data;
  $("brand-name").textContent = catalog.brand.name;
  $("brand-label").textContent = catalog.brand.label;
  if (catalog.notice) { $("notice").textContent = catalog.notice; $("notice").hidden = false; }
  renderGroups("");
  window.addEventListener("hashchange", route);
  route();
}

async function showSignIn() {
  $("sign-in").hidden = false;
  if (!me.dev) {
    $("sign-in-text").textContent = "Sign in through the court's sign-in to see the configuration.";
    return;
  }
  const r = await api("dev/users");
  if (!r.ok) return;
  $("dev-users").hidden = false;
  const list = $("dev-user-list");
  for (const u of r.data) {
    const b = el("button", { type: "button", class: "control", text: "Sign in as " + u.name + " (" + u.title + ")" });
    b.addEventListener("click", () => signInAs(u.userId));
    list.append(el("li", {}, b));
  }
}

async function signInAs(id) {
  const r = await api("dev/session", { body: { userId: id } });
  if (r.ok) location.reload();
}

async function fillSwitcher() {
  const r = await api("dev/users");
  if (!r.ok) return;
  const sel = $("dev-user");
  for (const u of r.data) {
    const o = el("option", { value: u.userId, text: u.name + " · " + u.title });
    if (u.userId === me.user.userId) o.selected = true;
    sel.append(o);
  }
  $("dev-switch").hidden = false;
  sel.addEventListener("change", () => signInAs(sel.value));
}

$("sign-out").addEventListener("click", async () => {
  if (me && me.dev) await api("dev/sign-out", { body: {} });
  location.hash = "";
  location.reload();
});

function matches(item, q) {
  if (!q) return true;
  const hay = [item.title, item.summary, ...(item.tags || [])].join(" ").toLowerCase();
  return q.toLowerCase().split(/\s+/).filter(Boolean).every((w) => hay.includes(w));
}

const refreshLayout = binderLayout($("groups"), $("search"), "openxcms-config-layout");

function renderGroups(q) {
  const groups = $("groups");
  groups.replaceChildren();
  let shown = 0;
  for (const area of catalog.areas) {
    const items = area.items.filter((it) => matches(it, q));
    if (!items.length) continue;
    shown += items.length;
    const tiles = el("div", { class: "tiles" });
    for (const it of items) {
      const a = el("a", { class: "tile", href: "#" + it.id, title: it.summary },
        el("span", { class: "label" }, el("strong", { text: it.title }), icon(it.icon), el("small", { text: it.summary })));
      tiles.append(a);
    }
    const frame = el("section", { class: "frame", "aria-labelledby": "area-" + area.id },
      el("div", { class: "frame-heading" }, el("h2", { id: "area-" + area.id, text: area.label })), tiles,
      area.footer ? el("footer", { text: area.footer }) : null);
    frame.dataset.group = area.id;
    frame.dataset.count = String(items.length);
    groups.append(frame);
  }
  if (!shown) groups.append(el("p", { class: "empty", text: "Nothing matches." }));
  refreshLayout();
  $("search-status").textContent = q ? shown + (shown === 1 ? " item" : " items") + " match." : "";
}

$("search").addEventListener("input", (e) => renderGroups(e.target.value.trim()));

function renderNav(activeId) {
  const nav = $("item-nav");
  nav.replaceChildren();
  for (const area of catalog.areas) {
    const ul = el("ul");
    for (const it of area.items) {
      const a = el("a", { href: "#" + it.id, text: it.title, class: "nav-row" });
      if (it.id === activeId) { a.setAttribute("aria-current", "page"); a.classList.add("is-selected"); }
      ul.append(el("li", {}, a));
    }
    nav.append(el("h2", { text: area.label }), ul);
  }
}

async function route() {
  const id = decodeURIComponent(location.hash.slice(1));
  if (!id) {
    $("detail").hidden = true;
    $("dashboard").hidden = false;
    document.title = "Configuration · " + catalog.brand.name;
    return;
  }
  const r = await api("items/" + encodeURIComponent(id));
  if (!r.ok) { showStatus((r.data && r.data.error) || "That item could not be loaded."); return; }
  showStatus("");
  $("dashboard").hidden = true;
  $("detail").hidden = false;
  editing = false;
  renderItem(r.data);
  $("item-title").focus();
}

function fmt(s, v) {
  if (v === null || v === undefined || v === "") return "Not set";
  if (s.type === "boolean") return v ? "Yes" : "No";
  if (Array.isArray(v)) return v.length ? v.join(", ") : "None";
  if (s.type === "number") return Number(v).toLocaleString("en-US") + (s.unit ? " " + s.unit : "");
  return String(v);
}

function fmtWhen(t) {
  return new Date(t).toLocaleString("en-US", { dateStyle: "medium", timeStyle: "short" });
}

function renderItem(view) {
  current = view;
  document.title = view.title + " · Configuration";
  renderNav(view.id);
  $("item-title").textContent = view.title;
  $("item-title").tabIndex = -1;
  $("item-summary").textContent = view.summary;
  const facts = $("item-facts");
  facts.replaceChildren();
  for (const [k, v] of [...view.facts, ...(view.derived || [])]) facts.append(el("dt", { text: k }), el("dd", { text: v }));
  // A configuration file: its text, read-only, and no settings or history.
  const file = view.file;
  $("file").hidden = !file;
  $("item-form").hidden = !!file;
  $("history-section").hidden = !!file;
  if (file) {
    $("file-text").textContent = file.text;
    $("file-text").setAttribute("aria-label", file.format + " text of " + file.path);
    return;
  }
  $("edit").hidden = !view.canChange || editing;
  $("readonly-note").hidden = view.canChange;
  $("save-bar").hidden = !editing;
  $("form-status").hidden = true;
  renderSections();
  renderHistory();
}

function fieldId(key) { return "f-" + key.replace(/[^a-z0-9]/gi, "-"); }

function control(s) {
  const id = fieldId(s.key);
  const v = s.value;
  const described = id + "-help " + id + "-error";
  switch (s.type) {
    case "boolean": {
      const c = el("input", { type: "checkbox", id, checked: !!v });
      c.setAttribute("aria-describedby", described);
      return c;
    }
    case "choice": {
      const sel = el("select", { id });
      for (const o of s.options) sel.append(el("option", { value: o, text: o, selected: o === v }));
      sel.setAttribute("aria-describedby", described);
      return sel;
    }
    case "choices": {
      const fs = el("fieldset", { class: "choices", id });
      fs.append(el("legend", { class: "visually-hidden", text: s.label }));
      s.options.forEach((o, i) => {
        const c = el("input", { type: "checkbox", id: id + "-" + i, value: o, checked: (v || []).includes(o) });
        fs.append(el("label", { for: id + "-" + i }, c, " " + o));
      });
      fs.setAttribute("aria-describedby", described);
      return fs;
    }
    case "number": {
      const n = el("input", { type: "number", id, value: v, step: "1", inputMode: "numeric" });
      if (s.min !== undefined) n.min = s.min;
      if (s.max !== undefined) n.max = s.max;
      n.setAttribute("aria-describedby", described);
      return n;
    }
    default: {
      const t = el("input", { type: s.type === "url" ? "url" : "text", id, value: v ?? "", autocomplete: "off", spellcheck: false });
      t.setAttribute("aria-describedby", described);
      return t;
    }
  }
}

function readControl(s) {
  const id = fieldId(s.key);
  switch (s.type) {
    case "boolean": return $(id).checked;
    case "choices": return s.options.filter((_, i) => $(id + "-" + i).checked);
    case "number": { const raw = $(id).value.trim(); return raw === "" ? "" : Number(raw); }
    default: return $(id).value;
  }
}

function renderSections() {
  const root = $("sections");
  root.replaceChildren();
  for (const sec of current.sections) {
    const rows = el("div", { class: "settings" });
    for (const s of sec.settings) {
      const id = fieldId(s.key);
      const head = editing
        ? el("label", { class: "setting-label", for: id, text: s.label + (s.unit && s.type === "number" ? " (" + s.unit + ")" : "") })
        : el("span", { class: "setting-label", text: s.label });
      if (editing && s.type === "choices") head.removeAttribute("for");
      const value = editing ? control(s) : el("span", { class: "setting-value", text: fmt(s, s.value) });
      const meta = [];
      if (s.help) meta.push(el("span", { text: s.help }));
      meta.push(el("span", { class: "takes-effect", text: "Takes effect: " + s.takesEffect }));
      meta.push(el("span", { class: "changed", text: s.revision ? "Changed " + fmtWhen(s.changedAt) + " by " + s.changedBy : "Default" }));
      rows.append(el("div", { class: "setting" + (s.revision ? " is-set" : "") }, head, value,
        el("p", { class: "setting-help", id: id + "-help" }, ...meta.flatMap((m, i) => (i ? [" · ", m] : [m]))),
        el("p", { class: "field-error", id: id + "-error" })));
    }
    root.append(el("fieldset", { class: "section" }, el("legend", { text: sec.label }), rows));
  }
}

function renderHistory() {
  const table = $("history");
  const body = table.tBodies[0];
  body.replaceChildren();
  const settings = Object.fromEntries(current.sections.flatMap((s) => s.settings).map((s) => [s.key, s]));
  for (const h of current.history) {
    const s = settings[h.key] || { type: "text" };
    body.append(el("tr", {}, el("td", { text: fmtWhen(h.at) }), el("td", { text: h.label }), el("td", { text: fmt(s, h.old) }),
      el("td", { text: fmt(s, h.new) }), el("td", { text: h.user }), el("td", { text: h.reason })));
  }
  table.hidden = !current.history.length;
  $("history-empty").hidden = !!current.history.length;
}

$("edit").addEventListener("click", () => {
  editing = true;
  renderItem(current);
  $("reason").value = "";
  const first = document.querySelector("#sections input, #sections select");
  if (first) first.focus();
});

$("cancel").addEventListener("click", () => {
  editing = false;
  renderItem(current);
  $("edit").focus();
});

$("item-form").addEventListener("submit", async (e) => {
  e.preventDefault();
  for (const p of document.querySelectorAll(".field-error")) p.textContent = "";
  for (const c of document.querySelectorAll("[aria-invalid]")) c.removeAttribute("aria-invalid");
  const changes = [];
  for (const s of current.sections.flatMap((x) => x.settings)) {
    const v = readControl(s);
    if (JSON.stringify(v) !== JSON.stringify(s.value ?? (s.type === "choices" ? [] : ""))) changes.push({ key: s.key, value: v, revision: s.revision });
  }
  const status = $("form-status");
  const reason = $("reason").value.trim();
  if (!changes.length) { status.textContent = "Nothing changed."; status.hidden = false; return; }
  if (reason.length < 3) {
    $("reason-error").textContent = "Give the reason for the change.";
    $("reason").setAttribute("aria-invalid", "true");
    $("reason").focus();
    return;
  }
  $("save").disabled = true;
  const requestId = (crypto.randomUUID && crypto.randomUUID()) || String(Date.now()) + Math.random();
  const r = await api("items/" + encodeURIComponent(current.id), { body: { requestId, reason, changes } });
  $("save").disabled = false;
  if (r.ok) {
    editing = false;
    renderItem(r.data.item);
    status.textContent = changes.length === 1 ? "Saved 1 change." : "Saved " + changes.length + " changes.";
    status.hidden = false;
    $("edit").focus();
    return;
  }
  const err = (r.data && r.data.error) || "The change could not be saved.";
  const key = r.data && r.data.key;
  if (key) {
    const target = key === "reason" ? $("reason") : $(fieldId(key));
    const msg = key === "reason" ? $("reason-error") : $(fieldId(key) + "-error");
    if (msg) msg.textContent = err;
    if (target) { target.setAttribute("aria-invalid", "true"); target.focus(); }
  }
  status.textContent = r.status === 409 ? err : "Not saved: " + err;
  status.hidden = false;
});

$("back").addEventListener("click", (e) => { e.preventDefault(); location.hash = ""; });

start();
