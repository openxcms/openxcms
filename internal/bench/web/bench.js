// The judge's bench (ADR 0065): the judge's own notes and work beside the
// court's record. The record is read from the court's API as the signed-in
// person; what is written here goes to the judges' own database. Signing an
// order is the one thing that goes to the court. Everything the API sends
// is set as text, never as markup.
"use strict";

const API = new URL("..", location.href).pathname.replace(/\/$/, ""); // the workspace this page is part of
const $ = (id) => document.getElementById(id);
const el = (tag, props = {}, ...kids) => {
  const e = document.createElement(tag);
  for (const [k, v] of Object.entries(props)) {
    if (v == null || v === false) continue;
    if (k === "text") e.textContent = v;
    else if (k === "class") e.className = v;
    else if (k === "style") e.style.cssText = v;
    else if (k === "data") Object.assign(e.dataset, v);
    else if (k.startsWith("on")) e.addEventListener(k.slice(2), v);
    else if (k.startsWith("aria-") || ["role", "for", "type", "name", "scope", "lang", "href", "target", "rel", "sandbox"].includes(k)) e.setAttribute(k, v);
    else e[k] = v;
  }
  e.append(...kids.flat(9).filter((x) => x != null && x !== false));
  return e;
};

// ------------------------------------------------------------- languages

let words = {};
const local = (k, v) => { try { return v === undefined ? localStorage.getItem(k) : localStorage.setItem(k, v); } catch { return null; } };
const tabbed = (k, v) => { try { return v === undefined ? sessionStorage.getItem(k) : sessionStorage.setItem(k, v); } catch { return null; } };
let lang = new URLSearchParams(location.search).get("lang") || local("bench-lang") || (navigator.language || "en").slice(0, 2);
if (lang !== "es") lang = "en";
const say = (...keys) => { for (const k of keys) if (words[k]) return words[k][lang === "es" ? 1 : 0]; return null; };
const t = (key, vals = {}) => (say(key) || key).replace(/\{(\w+)\}/g, (m, n) => vals[n] ?? m);
const kindName = (k) => t("kind." + k);
const fieldName = (kind, f) => say(`field.${kind}.${f}`, "field." + f) || f;
const optionName = (f, v) => say(`option.${f}.${v}`, "option." + v) || v;
const problemText = (e) => say("error." + e.code) || t("error.failed");
const dateText = (d, style = { dateStyle: "medium" }) => d ? new Intl.DateTimeFormat(lang, { ...style, timeZone: "UTC" }).format(new Date(d.slice(0, 10) + "T00:00:00Z")) : "";
const timeText = (v, style = { timeStyle: "short" }) => new Intl.DateTimeFormat(lang, { ...style, timeZone: bench?.zone || "UTC" }).format(new Date(v));
const addDays = (d, n) => new Date(Date.parse(d + "T00:00:00Z") + n * 864e5).toISOString().slice(0, 10);

// ------------------------------------------------------------- the service

let me = null, benches = [], bench = null, prefs = {};
const uid = () => crypto.randomUUID ? crypto.randomUUID() : Array.from(crypto.getRandomValues(new Uint8Array(16)), (b) => b.toString(16).padStart(2, "0")).join("");
const commands = commandClient(API);

class Problem extends Error {
  constructor(code, field, status) { super(code); Object.assign(this, { code, field, status }); }
}
async function call(method, path, body) {
  let res;
  try {
    res = await fetch(API + "/api/v1" + path, { method, credentials: "same-origin", cache: "no-store", headers: body ? { "Content-Type": "application/json" } : {}, body: body && JSON.stringify(body) });
  } catch { throw new Problem("offline"); }
  if (await signInIfAsked(res)) return new Promise(() => {});
  let out = {};
  try { out = await res.json(); } catch { /* no body */ }
  if (!res.ok) throw new Problem(say("error." + out.error) ? out.error : res.status === 404 ? "notFound" : res.status === 401 ? "signIn" : "failed", out.field, res.status);
  return out;
}
const at = (path) => `/bench/${bench.judge.userId}${path}`;
const get = (path) => call("GET", at(path));
const create = (kind, values, isPrivate, requestId = uid()) => call("POST", at("/records/" + kind), { requestId, values, ...(isPrivate === undefined ? {} : { private: isPrivate }) });
const patch = (kind, rec, values, isPrivate) => call("PATCH", at(`/records/${kind}/${rec.recordId}`), { revision: rec.revision, values, ...(isPrivate === undefined ? {} : { private: isPrivate }) });
const removeRecord = (kind, rec) => call("DELETE", at(`/records/${kind}/${rec.recordId}`), {});
const person = (id) => bench.people.find((p) => p.userId === id)?.displayName || t("former");
const kindOf = (name) => bench.kinds.find((k) => k.name === name);

let toastTimer;
function toast(text) {
  $("status").textContent = text;
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => { $("status").textContent = ""; }, 8000);
}
// button runs an action, and says so when it fails. What changed under
// the reader is read again.
const button = (label, act, cls = "", aria) => el("button", {
  type: "button", class: "button " + cls, text: label, "aria-label": aria,
  async onclick(e) {
    const b = e.currentTarget;
    b.disabled = true;
    try { await act(b); } catch (err) { toast(problemText(err)); if (err.code === "changedMeanwhile") again(); } finally { b.disabled = false; }
  },
});
const option = (value, text) => el("option", { value, text });
function picker(label, options, value, act) {
  const s = el("select", { onchange: () => act(s.value) }, options.map(([v, text]) => option(v, text)));
  s.value = value;
  return el("label", {}, label, s);
}

// ------------------------------------------------------------------ forms

let fieldCount = 0;
function control(kind, f, value, id) {
  const common = { id, name: f.name, required: !!f.required };
  const input = (type, extra = {}) => { const e = el("input", { ...common, type, value: value ?? f.default ?? "", autocomplete: "off", ...extra }); return { e, read: () => e.value.trim() }; };
  const select = (options, blank) => {
    const e = el("select", common, blank && option("", ""), options.map(([v, text]) => option(v, text)));
    e.value = value ?? f.default ?? (blank ? "" : options[0]?.[0] ?? "");
    return { e, read: () => e.value };
  };
  switch (f.type) {
    case "boolean": { const e = el("input", { id, name: f.name, type: "checkbox", checked: value ?? f.default ?? false }); return { e, read: () => e.checked, check: true }; }
    case "text": {
      const e = el("textarea", { ...common, rows: 5, value: value ?? "", maxLength: 8000 });
      const c = { e, read: () => e.value.trim(), wide: true };
      if (f.name === "body" && kind !== "phrase" && bench.phrases.length) {
        const put = el("select", { "aria-label": t("insertPhrase"), onchange() {
          const p = bench.phrases.find((x) => x.recordId === put.value);
          put.value = "";
          if (p) { const before = e.value.slice(0, e.selectionStart); e.setRangeText((/\S$/.test(before) ? " " : "") + merged(p.body), e.selectionStart, e.selectionEnd, "end"); e.focus(); }
        } }, option("", t("insertPhrase")), bench.phrases.map((p) => option(p.recordId, p.name)));
        c.box = el("div", {}, e, put);
      }
      return c;
    }
    case "date": return input("date");
    case "time": return input("time");
    case "url": return input("url", { placeholder: "https://" });
    case "integer": { const c = input("number", { min: "0", step: "1" }); return { ...c, read: () => c.e.value === "" ? "" : Number(c.e.value) }; }
    case "choice": return select(f.options.map((o) => [o, f.labels?.[o] || optionName(f.name, o)]), !f.required);
    case "person": {
      const list = kind === "grant" ? bench.people.filter((p) => p.userId !== bench.judge.userId) : bench.people;
      return select(list.map((p) => [p.userId, `${p.displayName}, ${p.roleTitle}`]), true);
    }
    case "record": return select(bench.folders.map((x) => [x.recordId, x.name]), false);
  }
  return input("text", { maxLength: 300 });
}

// ask opens a form and answers with what submit returned, or null.
function ask(title, kind, fields, values, submit, more = {}) {
  return new Promise((done) => {
    const box = el("div", { class: "fields" });
    const all = [];
    const status = el("p", { class: "wrong", role: "alert" });
    for (const f of fields) {
      const id = `f${++fieldCount}`;
      const c = control(kind, f, values[f.name], id);
      const wrong = el("p", { class: "wrong", id: id + "-wrong" });
      const text = say(`help.${kind}.${f.name}`, "help." + f.name);
      const help = text && el("p", { class: "help", id: id + "-help", text });
      c.e.setAttribute("aria-describedby", [help && help.id, wrong.id].filter(Boolean).join(" "));
      const name = el("label", { for: id, text: (f.label || fieldName(kind, f.name)) + (f.required && !c.check ? " *" : "") });
      box.append(el("div", { class: "field" + (c.wide ? " wide" : "") + (c.check ? " check" : "") }, c.check ? [c.e, name] : [name, c.box || c.e], help, wrong));
      all.push({ f, ...c, wrong });
    }
    let result = null, sent = "", request = uid();
    const dialog = el("dialog", { onclose() { dialog.remove(); done(result); } });
    const form = el("form", { noValidate: true, async onsubmit(e) {
      e.preventDefault();
      const vals = {};
      status.textContent = "";
      let first = null;
      for (const x of all) {
        const v = x.read(), missing = x.f.required && v === "";
        x.wrong.textContent = missing ? t("error.required") : "";
        x.e.setAttribute("aria-invalid", missing);
        if (missing) first ||= x.e;
        vals[x.f.name] = v;
      }
      if (first) { first.focus(); return; }
      // The same form sent twice is one request; a changed one is new.
      const now = JSON.stringify(vals);
      if (sent && sent !== now) request = uid();
      sent = now;
      saveButton.disabled = true;
      try { result = (await submit(vals, request)) ?? {}; dialog.close(); } catch (err) {
        const x = all.find((y) => y.f.name === err.field);
        if (x) { x.wrong.textContent = problemText(err); x.e.setAttribute("aria-invalid", "true"); x.e.focus(); } else status.textContent = problemText(err);
      } finally { saveButton.disabled = false; }
    } });
    const saveButton = el("button", { type: "submit", class: "button primary", text: more.action || t("save") });
    form.append(box, status, el("div", { class: "end" }, saveButton, el("button", { type: "button", class: "button", text: t("cancel"), onclick: () => dialog.close() }),
      more.remove && button(t("remove"), async () => { if (await sure(t("removeSure"))) { await more.remove(); result = {}; toast(t("removed")); dialog.close(); } }, "danger")));
    const heading = el("h2", { id: `d${++fieldCount}`, text: title });
    dialog.setAttribute("aria-labelledby", heading.id);
    dialog.append(heading, ...(more.intro ? [el("p", { class: "muted", text: more.intro })] : []), form);
    document.body.append(dialog);
    dialog.showModal();
    (all[0]?.e || saveButton).focus();
  });
}

function sure(text, action = t("yes"), extra) {
  return new Promise((done) => {
    let yes = false;
    const p = el("p", { id: `d${++fieldCount}`, text });
    const d = el("dialog", { "aria-labelledby": p.id, onclose() { d.remove(); done(yes); } }, p, extra, el("div", { class: "end" },
      el("button", { type: "button", class: "button primary", text: action, onclick() { yes = true; d.close(); } }),
      el("button", { type: "button", class: "button", text: t("cancel"), onclick: () => d.close() })));
    document.body.append(d);
    d.showModal();
  });
}

// Values the page gives itself, not the person.
const SILENT = ["caseId", "hearingId", "document", "documentTitle", "x", "y", "w", "h", "place", "seenEntry", "forms", "packet", "commandId"];

// edit opens a record to change, or a new one. given is what the page knows.
async function edit(name, rec, given = {}, more = {}) {
  const k = kindOf(name);
  const fields = k.fields.filter((f) => !SILENT.includes(f.name) && !(f.name in given) && !(rec && f.once) && !(name === "note" && (f.name === "kind" || f.name === "page" || (f.name === "color" && (rec || given).kind !== "highlight")))
    && !(name === "work" && f.name === "status") && !(name === "advisement" && !rec && ["decidedOn", "decision"].includes(f.name)))
    .map((f) => name === "note" && f.name === "body" ? { ...f, required: (rec || given).kind === "note" } : f);
  const chooses = k.share === "choose" && bench.own;
  if (chooses) fields.push({ name: "private", type: "boolean", default: true });
  const values = rec || { ...(more.values || {}) };
  const title = more.title || t(rec ? "change" : "add", { kind: kindName(name === "note" ? (rec || given).kind : name) });
  const out = await ask(title, name, fields, values, (vals, requestId) => {
    const priv = chooses ? vals.private : undefined;
    delete vals.private;
    if (!rec) return create(name, Object.fromEntries(Object.entries({ ...given, ...vals }).filter(([, v]) => v !== "")), priv, requestId);
    const changed = Object.fromEntries(Object.entries(vals).filter(([n, v]) => String(v) !== String(rec[n] ?? (kindOf(name).fields.find((f) => f.name === n)?.type === "boolean" ? false : ""))));
    return patch(name, rec, changed, priv);
  }, { intro: more.intro, remove: rec && (bench.own || rec.createdBy === me.userId) ? () => removeRecord(name, rec) : null });
  if (!out) return null;
  if (out.recordId) toast(t("saved"));
  if (["folder", "phrase", "link", "recusal", "block", "grant"].includes(name)) await refreshBench();
  return out;
}

// ------------------------------------------------------------------ shell

const PAGES = ["day", "desk", "advisement", "folders", "tools", "sharing"];
let here = { page: "day" };
let turn = 0; // the latest page asked for: a slower one that ends later is dropped
let openCases = []; // { id, number }

function route() {
  const m = new URLSearchParams(location.hash.slice(1));
  if (m.has("case")) return { page: "case", id: m.get("case"), document: m.get("document"), sheet: Number(m.get("page")) || 1 };
  if (m.has("search")) return { page: "search", q: m.get("search") };
  const page = [...m.keys()][0];
  return { page: PAGES.includes(page) && (page !== "sharing" || bench.own) ? page : "day", date: m.get("day") || "", month: m.get("month") || "" };
}
const go = (hash) => { if (location.hash === "#" + hash) again(); else location.hash = hash; };
const caseLink = (id, text, more = {}) => el("a", { href: "#" + new URLSearchParams({ case: id, ...more }), text });
const caseName = (c) => `${c.number} ${c.caption}`.trim();

async function refreshBench() {
  bench = await call("GET", `/bench/${bench.judge.userId}`);
  prefs = bench.preferences;
}

// drawShell draws what is above the page. A link or button there that has
// the focus keeps it, or Enter would go nowhere for someone on a keyboard.
function drawShell() {
  const was = document.activeElement, at = was?.closest("#nav, #open, .top") && { tag: was.tagName, name: nameOf(was) };
  drawTop();
  if (at && document.activeElement === document.body) [...document.querySelectorAll(`#nav ${at.tag}, #open ${at.tag}, .top ${at.tag}`)].find((e) => nameOf(e) === at.name)?.focus({ preventScroll: true });
}
function drawTop() {
  document.documentElement.lang = lang;
  document.documentElement.dataset.text = prefs.text || "normal";
  document.body.dataset.density = prefs.density || "comfortable";
  $("skip").textContent = t("skip");
  $("whose").textContent = bench ? (bench.own ? t("ownBench") : t("benchOf", { name: bench.judge.displayName })) : "";
  $("q").placeholder = t("search");
  $("q").setAttribute("aria-label", t("search"));
  $("search").hidden = $("nav").hidden = !bench;
  $("nav").setAttribute("aria-label", t("mainNav"));
  const which = benches.length > 1 && el("select", { "aria-label": t("bench"), onchange(e) { openBench(e.target.value); } }, benches.map((b) => option(b.userId, b.own ? t("ownBench") : t("benchOf", { name: b.displayName }))));
  if (which) which.value = bench.judge.userId;
  $("who").replaceChildren(...[which, el("span", { text: me?.displayName || "" }), el("a", { class: "button", href: "../", text: t("workspace") }),
    el("button", { type: "button", class: "button", lang: lang === "es" ? "en" : "es", text: t("language"), onclick() { lang = lang === "es" ? "en" : "es"; local("bench-lang", lang); drawShell(); again(); } })].filter(Boolean));
  if (!bench) return;
  $("nav").replaceChildren(...PAGES.filter((p) => p !== "sharing" || bench.own).map((p) => el("a", { href: "#" + p, text: t("nav." + p), "aria-current": here.page === p ? "page" : null })));
  $("open").hidden = !openCases.length;
  $("open").setAttribute("aria-label", t("openCases"));
  $("open").replaceChildren(...openCases.map((c) => {
    const a = caseLink(c.id, c.number);
    if (here.page === "case" && here.id === c.id) a.setAttribute("aria-current", "page");
    return el("span", {}, a, el("button", { type: "button", text: "✕", "aria-label": t("closeCase", { number: c.number }), onclick() {
      openCases = openCases.filter((x) => x.id !== c.id);
      keepOpen();
      if (here.page === "case" && here.id === c.id) go("day"); else { drawShell(); ($("open").querySelector("a") || $("nav").querySelector("a")).focus(); }
    } }));
  }));
}
// Only IDs and numbers are kept, in this tab, and only until it closes.
const keepOpen = () => tabbed("bench-open-" + me.userId, JSON.stringify(openCases));

const pages = { day: dayPage, desk: deskPage, case: casePage, advisement: advisementPage, folders: foldersPage, tools: toolsPage, sharing: sharingPage, search: searchPage };

// show draws the page the address names. Moving to another page puts the
// focus on its heading; drawing the same page again keeps the reader's place.
async function show(moved = true) {
  const mine = ++turn;
  const old = moved ? null : { place: placeOf(document.activeElement), y: scrollY };
  here = route();
  drawShell();
  if (moved) $("main").replaceChildren(el("p", { class: "empty", text: t("loading") }));
  let kids, title;
  try { ({ title, kids } = await pages[here.page](here)); } catch (err) {
    if (mine !== turn) return;
    [title, kids] = [t("title"), [el("p", { class: "empty", text: problemText(err) })]];
  }
  if (mine !== turn) return;
  document.title = `${title} · ${t("title")}`;
  const intro = !bench.own && el("p", { class: "muted noprint", text: [bench.mayChange ? "" : t("readOnlyBench"), benches.find((b) => b.userId === bench.judge.userId)?.untilOn ? t("sharedUntil", { date: dateText(benches.find((b) => b.userId === bench.judge.userId).untilOn) }) : ""].join(" ").trim() });
  const h = el("h1", { tabIndex: -1, text: title });
  $("main").replaceChildren(h, ...[intro && intro.textContent ? intro : null, ...kids].flat(9).filter(Boolean));
  if (moved) { h.focus({ preventScroll: true }); scrollTo(0, 0); } else {
    const to = find(old.place) || (document.activeElement === document.body ? h : null);
    to?.focus({ preventScroll: true });
    scrollTo(0, old.y);
  }
}
const again = () => show(false);
// What had the focus, to give it back when the page is drawn again: the
// same control, or if it is gone, the page's heading.
const nameOf = (e) => e.getAttribute("aria-label") || e.textContent;
function placeOf(e) {
  if (!e || !$("main").contains(e)) return null;
  return { id: e.id, tag: e.tagName, name: nameOf(e) };
}
function find(place) {
  if (!place) return null;
  return (place.id && $(place.id)) || [...$("main").querySelectorAll(place.tag)].find((e) => nameOf(e) === place.name && !e.disabled) || null;
}
const hiddenLine = (n) => n > 0 && el("p", { class: "muted", text: t("hiddenRows", { n }) });
const tags = (rec, kind) => kindOf(kind).share === "choose" && el("span", { class: "tag", text: rec.private ? t("privateTag") : t("sharedTag") });
const table = (heads, rows, cls = "") => el("div", { class: "table stack " + cls }, el("table", {}, el("thead", {}, el("tr", {}, heads.map((h) => el("th", { scope: "col", class: h.class, text: h.text ?? h })))),
  el("tbody", {}, rows.map((r) => el("tr", { class: r.class }, r.cells.map((c, i) => { const td = el("td", { class: heads[i].class }, c); td.dataset.label = heads[i].text ?? heads[i]; return td; }))))));
const card = (title, tools, ...kids) => { const id = `c${++fieldCount}`; return el("section", { class: "card", "aria-labelledby": id }, el("div", { class: "head" }, el("h2", { id, text: title }), tools), kids); };
const setPref = async (name, value) => { prefs = { ...prefs, [name]: value }; await call("PUT", at("/preferences"), prefs); drawShell(); };
const prefPicker = (label, name, options, otherwise) => {
  const p = picker(label, options, prefs[name] || otherwise, async (v) => { try { await setPref(name, v); again(); } catch (e) { toast(problemText(e)); } });
  p.querySelector("select").id = "pref-" + name;
  return p;
};
const orDash = (v) => v || "—";

// Names on the judge's step-aside list found in some text.
function stepAside(...texts) {
  const all = texts.join("\n").toLowerCase();
  return (bench.recusals || []).filter((r) => { // whole words, so "Lee" is not found in "Leeds"
    const i = r.name.toLowerCase().replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
    return new RegExp(`(^|[^\\p{L}\\p{N}])${i}($|[^\\p{L}\\p{N}])`, "u").test(all);
  }).map((r) => r.name);
}
const recusalLine = (names) => names.length > 0 && el("p", { class: "why", text: t("recusalAlert", { names: names.join(", ") }) });

// ------------------------------------------------------------------ the day

async function dayPage({ date }) {
  const day = await get("/day" + (date ? "?date=" + encodeURIComponent(date) : ""));
  const all = prefs.hearings === "all" || !day.mine;
  const lines = day.lines.filter((l) => all || l.mine);
  const which = prefs.show || "all";
  const shown = lines.filter((l) => which === "all" || (which === "here" ? l.checkedIn : !l.heard));
  const count = el("p", { class: "muted", role: "status", id: "day-count" });
  const tally = () => { count.textContent = t("dayCount", { heard: lines.filter((l) => l.heard).length, n: lines.length, here: lines.filter((l) => l.checkedIn).length }); };
  tally();
  const mark = async (l, change, row) => {
    const next = { ...l, ...change };
    try {
      await call("PUT", at("/marks/" + encodeURIComponent(l.id)), { caseId: l.caseId, checkedIn: next.checkedIn, heard: next.heard, shortNote: next.shortNote });
      Object.assign(l, change);
      row.classList.toggle("heard", l.heard);
      tally();
      return true;
    } catch (e) { toast(problemText(e)); return false; }
  };
  const tick = (l, name, label) => {
    const box = el("input", { type: "checkbox", id: `${name}-${l.line}`, checked: l[name], disabled: !bench.mayChange, "aria-label": label, async onchange() { if (!await mark(l, { [name]: box.checked }, box.closest("tr"))) box.checked = l[name]; } });
    return el("label", { class: "tick" }, box);
  };
  const rows = shown.map((l) => {
    const note = el("input", { type: "text", id: `note-${l.line}`, value: l.shortNote, maxLength: 200, readOnly: !bench.mayChange, "aria-label": t("noteFor", { line: l.line }), async onchange() { if (await mark(l, { shortNote: note.value.trim() }, note.closest("tr"))) toast(t("saved")); } });
    return { class: l.heard ? "heard" : "", cells: [String(l.line), timeText(l.start), [caseLink(l.caseId, `${l.caseNumber} ${l.caseCaption}`)], l.hearingType, l.courtroom, ...(all ? [orDash(l.officer)] : []), l.statusLabel,
      tick(l, "checkedIn", t("hereFor", { line: l.line })), tick(l, "heard", t("heardFor", { line: l.line })), note] };
  });
  const go2 = (d) => go("day=" + d);
  const pick = el("input", { type: "date", id: "day-date", value: day.date, onchange() { if (pick.value) go2(pick.value); } });
  return { title: dateText(day.date, { dateStyle: "full" }), kids: [
    recusalLine(stepAside(...lines.map((l) => l.caseCaption))),
    el("div", { class: "filters" },
      button(t("previousDay"), () => go2(addDays(day.date, -1))), button(t("today"), () => go2(day.today)), button(t("nextDay"), () => go2(addDays(day.date, 1))),
      el("label", {}, t("date"), pick),
      prefPicker(t("showHearings"), "hearings", [["mine", t("option.mine")], ["all", t("option.all")]], "mine"),
      prefPicker(t("showLines"), "show", [["all", t("option.showall")], ["here", t("option.here")], ["unheard", t("option.unheard")]], "all"),
      button(t("print"), () => print())),
    lines.length ? count : el("p", { class: "empty", text: t("noHearings") }),
    lines.length > 0 && !shown.length && el("p", { class: "empty", text: t("noLines") }),
    shown.length > 0 && table([{ text: t("line"), class: "line" }, t("time"), t("case"), t("hearing"), t("courtroom"), ...(all ? [t("judge")] : []), t("statusOf"), t("here"), t("heard"), t("shortNote")], rows, "day"),
    shown.length > 0 && el("p", { class: "muted noprint", text: t("marksNote") }),
    day.blocks.length > 0 && card(t("blocksToday"), null, el("ul", { class: "lines" }, day.blocks.map((b) => el("li", {}, `${b.startTime}–${b.endTime} ${b.title}, ${t(b.capacity == null ? "booked" : "bookedOf", { n: b.booked, of: b.capacity })} `, b.over && el("span", { class: "tag warn", text: t("overBooked") }))))),
    el("div", { class: "columns noprint" }, finder(), card(t("calendarFile"), null, el("p", { class: "muted", text: t("calendarFileNote") }), el("a", { class: "button", href: API + "/api/v1" + at("/calendar.ics"), text: t("calendarFile") }))),
  ] };
}

// finder opens a case that is not on the calendar.
function finder() {
  const out = el("ul", { class: "lines", id: "found" });
  const said = el("p", { class: "muted", role: "status" });
  let timer, asked = 0;
  const input = el("input", { type: "search", id: "find-case", autocomplete: "off", oninput() {
    clearTimeout(timer);
    timer = setTimeout(async () => {
      const mine = ++asked, q = input.value.trim();
      if (!q) { out.replaceChildren(); said.textContent = ""; return; }
      try {
        const found = await call("GET", "/search?kind=case&q=" + encodeURIComponent(q));
        if (mine !== asked) return;
        const list = found.filter((x) => x.kind === "case").slice(0, 10);
        out.replaceChildren(...list.map((x) => el("li", {}, caseLink(x.id, `${x.title} ${x.subtitle}`.trim()))));
        said.textContent = list.length ? "" : t("noCases");
      } catch (e) { said.textContent = problemText(e); }
    }, 200);
  } });
  return card(t("findCase"), null, el("div", { class: "field" }, el("label", { for: "find-case", text: t("findCaseHint") }), input), said, out);
}

// ------------------------------------------------------------------ the desk

const chosen = new Set(); // drafts ticked for signing

async function deskPage() {
  const desk = await get("/desk");
  const ready = desk.drafts.filter((d) => d.status === "ready");
  for (const id of chosen) if (!ready.some((d) => d.recordId === id)) chosen.delete(id);
  const signButton = button("", () => sign(ready.filter((d) => chosen.has(d.recordId))), "primary");
  const label = () => { signButton.textContent = t("signSelected", { n: chosen.size }); signButton.disabled = !chosen.size; };
  signButton.id = "sign-selected";
  const draftRow = (d) => el("li", {}, el("div", { class: "row" },
    el("span", { class: "row pick-draft" },
      d.status === "ready" && bench.own && el("label", { class: "tick" }, el("input", { type: "checkbox", id: "pick-" + d.recordId, checked: chosen.has(d.recordId), "aria-label": t("select", { title: d.title, number: d.case.number }), onchange(e) { if (e.target.checked) chosen.add(d.recordId); else chosen.delete(d.recordId); label(); } })),
      el("span", {}, el("strong", { text: d.title }), " ", caseLink(d.caseId, caseName(d.case)), " ", el("span", { class: "tag" + (d.status === "returned" ? " warn" : ""), text: optionName("status", d.status) }),
        d.stamp && [" ", el("span", { class: "tag", text: t("stamp." + d.stamp) })], el("span", { class: "muted", text: " " + t("by", { name: person(d.updatedBy), when: timeText(d.updatedAt, { dateStyle: "medium", timeStyle: "short" }) }) }),
        d.status === "returned" && el("p", { class: "note", text: t("reasonIs", { text: d.reason }) }))),
    d.status !== "signed" && el("span", { class: "row" }, button(t("preview"), () => preview(d), "", t("previewOf", { title: d.title })),
      bench.mayChange && el("a", { class: "button", target: "_blank", rel: "noopener", href: orderHref(d.packet, d.caseId, d.case.number, d.recordId), text: t("fillIn") }),
      bench.own && d.status === "ready" && button(t("returnDraft"), async () => { if (await ask(t("returnTitle"), "draft", [{ name: "reason", type: "text", required: true }], {}, (v) => patch("draft", d, { status: "returned", reason: v.reason }))) { toast(t("saved")); again(); } }),
      bench.own && d.status === "ready" && button(t("handOver"), () => handOver(d)),
      bench.mayChange && (bench.own || d.createdBy === me.userId) && button(t("remove"), async () => { if (await sure(t("removeSure"))) { await removeRecord("draft", d); toast(t("removed")); again(); } }, "danger"))));
  label();
  const waiting = desk.work.filter((w) => w.status === "open"), done = desk.work.filter((w) => w.status === "done");
  return { title: t("nav.desk"), kids: [
    card(t("toSign"), bench.own && ready.length > 0 && signButton, desk.drafts.length ? el("ul", { class: "lines" }, desk.drafts.map(draftRow)) : el("p", { class: "empty", text: t("noDrafts") })),
    card(t("workQueue"), [waiting.length > 0 && button(t("startNext"), () => startNext(waiting)), bench.mayChange && addButton("work")],
      waiting.length ? el("ul", { class: "lines" }, waiting.map(workRow)) : el("p", { class: "empty", text: t("noWork") }),
      done.length > 0 && el("details", {}, el("summary", { text: t("showDone") }), el("ul", { class: "lines" }, done.map(workRow)))),
    desk.advisement.length > 0 && card(t("nav.advisement"), null, el("ul", { class: "lines" }, desk.advisement.map(matterRow))),
    bench.own && card(t("watching"), null, desk.watch.length ? el("ul", { class: "lines" }, desk.watch.sort((a, b) => b.new - a.new).map((w) => el("li", {}, el("div", { class: "row" }, el("span", {}, caseLink(w.caseId, caseName(w.case)), " ", el("span", { class: w.new ? "tag" : "muted", text: w.new ? t("newEntries", { n: w.new, date: dateText(w.lastEntered) }) : t("nothingNew") })),
      w.new > 0 && button(t("markSeen"), async () => { await patch("watch", w, { seenEntry: w.lastEntry }); again(); }))))) : el("p", { class: "empty", text: t("noWatch") })),
    hiddenLine(desk.hidden),
  ] };
}
const addButton = (kind, given, more) => button(t("add", { kind: kindName(kind) }), async () => { if (await edit(kind, null, given, more)) again(); }, "", undefined);

function workRow(w) {
  const save = async (values) => { await patch("work", w, values); again(); };
  const open = w.document && w.caseId && caseLink(w.caseId, w.documentTitle || t("documents"), { document: w.document });
  return el("li", {}, el("div", { class: "row" }, el("span", {}, el("strong", { text: w.title }), " ", w.case && caseLink(w.caseId, caseName(w.case)), " ", open, " ",
    w.priority !== "normal" && el("span", { class: "tag" + (w.priority === "urgent" ? " warn" : ""), text: optionName("priority", w.priority) }), " ",
    w.kind !== "Other" && el("span", { class: "tag", text: w.kind }), " ", w.overdue && el("span", { class: "tag warn", text: t("overdue") }), " ", tags(w, "work"),
    el("span", { class: "muted", text: " " + [w.dueOn && t("due", { date: dateText(w.dueOn) }), w.paused && t("pausedUntil", { date: dateText(w.pausedUntil) }), w.assignedTo && t("assignedTo", { name: person(w.assignedTo) }), w.doneOn && t("doneOn", { date: dateText(w.doneOn) })].filter(Boolean).join(" · ") }),
    w.detail && el("p", { class: "note", text: w.detail })),
  bench.mayChange && el("span", { class: "row" },
    w.status === "open" ? button(t("markDone"), () => save({ status: "done" }), "", `${t("markDone")}: ${w.title}`) : button(t("reopen"), () => save({ status: "open" })),
    w.status === "open" && (w.paused ? button(t("resume"), () => save({ pausedUntil: "" })) : button(t("pause"), async () => { if (await ask(t("pause"), "work", [{ name: "pausedUntil", type: "date", required: true }], { pausedUntil: addDays(bench.today, 7) }, (v) => patch("work", w, v))) again(); })),
    button(t("edit"), async () => { if (await edit("work", w)) again(); }))));
}
// startNext opens the first work that is not paused and is not someone else's.
function startNext(list) {
  const w = list.find((x) => !x.paused && (!x.assignedTo || x.assignedTo === me.userId));
  if (!w) { toast(t("nothingNext")); return; }
  if (w.caseId) go(new URLSearchParams({ case: w.caseId, ...(w.document ? { document: w.document } : {}) }).toString());
  else edit("work", w).then((x) => x && again());
}

const orderHref = (packet, caseId, number, draft) => "../orders/#packet=" + packet + "&" + new URLSearchParams({ "case.id": caseId, "case.number": number, bench: bench.judge.userId, ...(draft ? { draft } : {}) });

async function preview(d) {
  const h = el("h2", { id: `d${++fieldCount}`, text: d.title });
  const body = await sheetOf({ href: "/api/v1" + at(`/drafts/${d.recordId}/preview`), title: d.title });
  const dialog = el("dialog", { "aria-labelledby": h.id, onclose: () => { body.free(); dialog.remove(); }, style: "width:min(60rem,calc(100vw - 1.5rem))" }, h, el("p", { class: "muted", text: `${d.case.number}. ${t("notSigned")}` }), body.box, el("div", { class: "end" }, el("button", { type: "button", class: "button", text: t("close"), onclick: () => dialog.close() })));
  document.body.append(dialog);
  dialog.showModal();
  body.fit();
}

// sign sends each order as the court's own order.sign command. The request
// ID comes from the draft and its revision, so signing the same draft again
// after a lost answer gives the first signature, never a second one.
async function sign(list) {
  const names = el("ul", {}, list.map((d) => el("li", { text: `${d.title}, ${caseName(d.case)}` + (d.stamp ? `, ${t("stamp." + d.stamp)}` : "") })));
  if (!list.length || !await sure(t("signSure"), t("sign"), names)) return;
  let done = 0;
  const failed = [];
  for (const d of list) {
    const input = { packet: d.packet, lang: d.lang || "en", forms: d.forms, ...(d.stamp ? { stamp: d.stamp } : {}) };
    try {
      const { event } = await commands.submit({ type: "order.sign", requestId: `bench-${d.recordId}-${d.revision}`, target: { caseId: d.caseId }, input }, { timeout: 30000 });
      if (event.outcome !== "committed") { failed.push([d, event.reason || t("signUnknown")]); continue; }
      done++;
      chosen.delete(d.recordId);
      await patch("draft", d, { status: "signed", commandId: event.commandId }).catch(() => {});
    } catch { failed.push([d, t("signUnknown")]); }
  }
  await again();
  toast(t("signedCount", { n: done }));
  if (failed.length) $("main").querySelector("h1").after(el("div", { class: "why", role: "alert" }, failed.map(([d, reason]) => el("p", { text: t("notSignedOne", { title: d.title, number: d.case.number, reason }) }))));
}

async function handOver(d) {
  const others = benches.filter((b) => !b.own && b.mayChange);
  if (!others.length) { toast(t("noOtherBench")); return; }
  const out = await ask(t("handOver"), "draft", [{ name: "judge", type: "choice", required: true, options: others.map((b) => b.userId), labels: Object.fromEntries(others.map((b) => [b.userId, b.displayName])) }], {}, async (v, requestId) => {
    const to = others.find((b) => b.userId === v.judge);
    await call("POST", `/bench/${to.userId}/records/draft`, { requestId, values: { caseId: d.caseId, packet: d.packet, title: d.title, forms: d.forms, ...(d.stamp ? { stamp: d.stamp } : {}), ...(d.lang ? { lang: d.lang } : {}), status: "ready" } });
    await patch("draft", d, { status: "returned", reason: t("handedOver", { name: to.displayName }) });
    return to;
  }, { intro: t("handOverIntro"), action: t("handOver") });
  if (out) { toast(t("handedOver", { name: out.displayName })); again(); }
}

// ------------------------------------------------------- under advisement

function matterRow(m) {
  return el("li", {}, el("div", { class: "row" }, el("span", {}, el("strong", { text: m.matter }), " ", m.case && caseLink(m.caseId, caseName(m.case)), " ", el("span", { class: "tag" + (m.overdue ? " warn" : ""), text: t("dayLimit", { n: m.waited, of: m.days }) }), " ", tags(m, "advisement"),
    el("span", { class: "muted", text: " " + [m.decidedOn ? `${fieldName("advisement", "decidedOn")} ${dateText(m.decidedOn)}` : t("decideBy", { date: dateText(m.dueOn) }), m.expectedOn && !m.decidedOn && t("expected", { date: dateText(m.expectedOn) }), m.waitingFor && t("waitingForIs", { text: m.waitingFor }), m.decision].filter(Boolean).join(" · ") }),
    m.reason && el("p", { class: "note", text: t("reasonIs", { text: m.reason }) })),
  bench.mayChange && el("span", { class: "row" }, !m.decidedOn && button(t("decide"), async () => { if (await ask(t("decide"), "advisement", [{ name: "decidedOn", type: "date", required: true }, { name: "decision", type: "line" }], { decidedOn: bench.today }, (v) => patch("advisement", m, v))) { toast(t("saved")); again(); } }),
    button(t("edit"), async () => { if (await edit("advisement", m)) again(); }))));
}

async function advisementPage({ month }) {
  const out = await get("/advisement" + (month ? "?month=" + encodeURIComponent(month) : ""));
  const waiting = out.matters.filter((m) => !m.decidedOn), decided = out.matters.filter((m) => m.decidedOn).reverse();
  const pick = el("input", { type: "month", id: "report-month", value: out.month, onchange() { if (/^\d{4}-\d{2}$/.test(pick.value)) go("advisement&month=" + pick.value); } });
  return { title: t("nav.advisement"), kids: [
    el("p", { class: "muted noprint", text: t("advisementIntro") }),
    el("p", { class: "noprint", text: t("stats", out.stats) + (out.stats.averageDays == null ? "" : " " + t("average", { n: out.stats.averageDays })) }),
    el("div", { class: "noprint" }, card(t("matters"), null, waiting.length ? el("ul", { class: "lines" }, waiting.map(matterRow)) : el("p", { class: "empty", text: t("noMatters") }))),
    el("section", { class: "card", "aria-labelledby": "report-title" }, el("div", { class: "head" }, el("h2", { id: "report-title", text: t("reportTitle") }), el("label", { class: "tick noprint" }, t("reportMonth"), pick), button(t("printReport"), () => print())),
      el("p", { class: "muted", text: t("reportAsOf", { date: dateText(out.asOf), name: bench.judge.displayName }) }),
      out.report.length ? table([t("case"), t("field.matter"), t("field.takenOn"), t("statusOf"), t("field.reason"), t("field.expectedOn")], out.report.map((m) => ({ cells: [caseName(m.case), m.matter, dateText(m.takenOn), t("days", { n: m.waitedThen }), m.reason || "—", orDash(dateText(m.expectedOn))] }))) : el("p", { text: t("reportNone") })),
    decided.length > 0 && el("div", { class: "noprint" }, card(t("decidedMatters"), null, el("ul", { class: "lines" }, decided.map(matterRow)))),
    hiddenLine(out.hidden),
  ] };
}

// ------------------------------------------------------- folders and tools

async function foldersPage() {
  const items = await get("/records/folderItem");
  return { title: t("nav.folders"), kids: [
    bench.mayChange && el("p", {}, addButton("folder")),
    bench.folders.length ? el("div", { class: "columns" }, bench.folders.map((f) => {
      const mine = items.records.filter((x) => x.folderId === f.recordId);
      return card(f.name, [tags(f, "folder"), bench.mayChange && button(t("edit"), async () => { if (await edit("folder", f)) again(); }, "", `${t("edit")}: ${f.name}`)],
        mine.length ? el("ul", { class: "lines" }, mine.map((x) => el("li", {}, el("div", { class: "row" }, el("span", {}, caseLink(x.caseId, caseName(x.case)), x.document && [" ", caseLink(x.caseId, x.documentTitle || t("documents"), { document: x.document })]),
          bench.mayChange && button(t("takeOut"), async () => { await removeRecord("folderItem", x); again(); }, "", t("takeOutOf", { number: x.case.number, name: f.name })))))) : el("p", { class: "empty", text: t("emptyFolder") }));
    })) : el("p", { class: "empty", text: t("noFolders") }),
    hiddenLine(items.hidden),
  ] };
}

let current = null; // the case being read, for phrases
const merged = (text) => text.replace(/\{(caseNumber|caption|judge|today)\}/g, (m, k) => ({ caseNumber: current?.caseNumber, caption: current?.caption, judge: bench.judge.displayName, today: dateText(bench.today, { dateStyle: "long" }) })[k] ?? m);
async function copyText(text) {
  try { await navigator.clipboard.writeText(text); toast(t("copied")); } catch { toast(t("notCopied")); }
}
const phraseRow = (p, change) => el("li", {}, el("div", { class: "row" }, el("span", {}, el("strong", { text: p.name }), p.category && el("span", { class: "muted", text: " " + p.category }), " ", tags(p, "phrase"), el("p", { class: "note", text: change ? p.body : merged(p.body) })),
  el("span", { class: "row" }, button(t("copy"), () => copyText(merged(p.body)), "", t("copyOf", { name: p.name })), change && button(t("edit"), async () => { if (await edit("phrase", p)) again(); }))));

function toolsPage() {
  current = null;
  const section = (kind, title, note, list, draw) => card(title, bench.mayChange && addButton(kind), el("p", { class: "muted", text: note }), list.length ? el("ul", { class: "lines" }, list.map(draw)) : el("p", { class: "empty", text: t("noneYet") }));
  const change = (kind, rec) => bench.mayChange && button(t("edit"), async () => { if (await edit(kind, rec)) again(); }, "", `${t("edit")}: ${rec.name || rec.title}`);
  const row = (text, more) => el("li", {}, el("div", { class: "row" }, el("span", {}, text), more));
  return { title: t("nav.tools"), kids: [
    card(t("display"), null, el("div", { class: "filters" },
      prefPicker(t("textSize"), "text", ["normal", "large", "larger"].map((v) => [v, t("option." + v)]), "normal"), prefPicker(t("density"), "density", ["comfortable", "compact"].map((v) => [v, t("option." + v)]), "comfortable"),
      prefPicker(t("sortBy"), "order", ["newest", "oldest", "title"].map((v) => [v, t("option." + v)]), "newest"), prefPicker(t("howMany"), "count", [["10", "10"], ["25", "25"], ["50", "50"], ["all", t("option.countall")]], "25"),
      prefPicker(t("panes"), "panes", ["1", "2", "3"].map((v) => [v, v]), "1"), prefPicker(t("preload"), "preload", [["none", t("option.none")], ["newest", t("option.newestdoc")], ["orders", t("option.orders")]], "none"))),
    el("div", { class: "columns" },
      section("phrase", t("phrases"), t("phrasesNote"), bench.phrases, (p) => phraseRow(p, true)),
      section("link", t("links"), t("linksNote"), bench.links, (l) => row(el("a", { href: l.url, target: "_blank", rel: "noopener noreferrer", text: l.name }), change("link", l))),
      section("block", t("blocks"), t("blocksNote"), bench.blocks, (b) => row([el("strong", { text: b.title }), ` ${optionName("kind", b.kind)}, ${dateText(b.startsOn)}, ${b.startTime}–${b.endTime}, ${optionName("repeats", b.repeats)}`, b.untilOn && `, ${t("until", { date: dateText(b.untilOn) })}`, b.capacity != null && `, ${fieldName("block", "capacity")}: ${b.capacity}`], change("block", b))),
      bench.own && section("recusal", t("recusals"), t("recusalsNote"), bench.recusals, (r) => row([el("strong", { text: r.name }), r.reason && " " + r.reason], change("recusal", r)))),
  ] };
}

// ---------------------------------------------------------------- sharing

function sharingPage() {
  const papers = card(t("papers"), null, el("p", { text: t("papersNote") }), el("p", { class: "row" }, el("a", { class: "button", href: API + "/api/v1" + at("/export"), text: t("export") }),
    button(t("erase"), async () => { if (await sure(t("eraseSure"), t("erase"))) { const { erased } = await call("POST", at("/erase"), { confirm: "ERASE" }); await refreshBench(); toast(t("erased", { n: erased })); drawShell(); again(); } }, "danger")));
  return { title: t("nav.sharing"), kids: [card(t("grants"), addButton("grant"), el("p", { class: "muted", text: t("grantsNote") }), bench.grants.length ? table([t("field.userId"), t("statusOf"), t("field.untilOn"), t("edit")],
    bench.grants.map((g) => ({ cells: [person(g.userId), g.mayChange ? t("mayChangeToo") : t("mayRead"), g.untilOn ? t(g.untilOn < bench.today ? "ended" : "until", { date: dateText(g.untilOn) }) : "—", button(t("edit"), async () => { if (await edit("grant", g)) again(); }, "", `${t("edit")}: ${person(g.userId)}`)] }))) : el("p", { class: "empty", text: t("noGrants") })), papers] };
}

async function searchPage({ q }) {
  const out = await get("/search?q=" + encodeURIComponent(q));
  return { title: t("searchFor", { q }), kids: [el("p", { class: "muted", text: t("searchNote") }), out.records.length ? el("ul", { class: "lines" }, out.records.map((r) => el("li", {},
    el("span", { class: "tag", text: kindName(r.recordKind === "note" ? r.kind : r.recordKind) }), " ", r.case && caseLink(r.caseId, caseName(r.case)), " ", r.document && caseLink(r.caseId, `${r.documentTitle || t("documents")}${r.page ? ", " + t("pageNo", { n: r.page }) : ""}`, { document: r.document, page: r.page || 1 }),
    el("p", { class: "note", text: r.body || r.title || r.matter || "" })))) : el("p", { class: "empty", text: t("noResults") }), hiddenLine(out.hidden)] };
}

// ------------------------------------------------------------------ a case

let viewers = []; // the open document viewers of the case on screen

async function casePage({ id, document: wanted, sheet }) {
  const path = "/cases/" + encodeURIComponent(id);
  const [kase, docs, own] = await Promise.all([call("GET", path), call("GET", path + "/documents"), get(path)]);
  current = kase;
  if (!openCases.some((c) => c.id === id)) { openCases.push({ id, number: kase.caseNumber || id }); if (openCases.length > 12) openCases.shift(); keepOpen(); }
  drawShell();
  viewers.forEach((v) => v.free());
  viewers = [];
  const facts = [[t("statusOf"), kase.stateLabel], [t("caseType"), kase.caseType], [t("judge"), kase.judge], [t("opened"), dateText(kase.opened)]].filter(([, v]) => v);
  const list = (title, rows, draw) => rows?.length > 0 && [el("h3", { text: title }), el("ul", { class: "lines" }, rows.map((r) => el("li", {}, draw(r))))];
  const parties = kase.parties || [];
  const inOrder = [...docs.documents].sort((a, b) => prefs.order === "title" ? a.title.localeCompare(b.title, lang) : (prefs.order === "oldest" ? 1 : -1) * (a.date.localeCompare(b.date) || (a.entry || 1e9) - (b.entry || 1e9)));
  const byHref = (href) => docs.documents.find((d) => d.href === href);

  // Documents side by side.
  const panes = Number(prefs.panes || 1);
  const first = wanted && byHref(wanted) || (prefs.preload === "orders" ? docs.documents.find((d) => d.kind === "order") : prefs.preload === "newest" ? docs.documents[0] : null);
  const box = el("div", { class: "viewers", style: `--panes:${panes}` });
  for (let i = 0; i < panes; i++) viewers.push(viewer(i + 1, inOrder, () => own.notes, id));
  box.append(...viewers.map((v) => v.box));
  const openDocument = async (href, page = 1) => {
    const v = viewers.find((x) => x.href === href) || viewers.find((x) => !x.href) || viewers[0];
    if (!v) return;
    await v.open(href, page);
    v.box.scrollIntoView({ block: "nearest" });
    v.select.focus({ preventScroll: true });
  };
  if (first) setTimeout(() => (wanted ? openDocument(first.href, sheet) : viewers[0]?.open(first.href)));

  // The docket, with a word search, and orders told from filings.
  const byEntry = new Map();
  for (const d of docs.documents) if (d.entry) byEntry.set(d.entry, [...(byEntry.get(d.entry) || []), d]);
  const isOrder = (e) => (byEntry.get(e.number) || []).some((d) => d.kind === "order") || /^(order|orden|judgment|sentencia)\b/i.test(e.text);
  const docket = el("ul", { class: "lines" }), said = el("p", { class: "muted", role: "status" });
  const find = el("input", { type: "search", id: "docket-find", autocomplete: "off", oninput: () => drawDocket() });
  const only = el("input", { type: "checkbox", id: "docket-orders", onchange: () => drawDocket() });
  function drawDocket() {
    const w = find.value.trim().toLowerCase().split(/\s+/).filter(Boolean);
    const all = [...(kase.docket || [])].sort((a, b) => (prefs.order === "oldest" ? 1 : -1) * (a.number - b.number));
    const hits = all.filter((e) => (!only.checked || isOrder(e)) && w.every((x) => `${e.number} ${e.text}`.toLowerCase().includes(x)));
    const shown = prefs.count === "all" ? hits : hits.slice(0, Number(prefs.count || 25));
    docket.replaceChildren(...shown.map((e) => el("li", {}, el("span", { class: "muted", text: `${e.number} · ${dateText(e.entered)} ` }), isOrder(e) && el("span", { class: "tag", text: t("order") }), " " + e.text,
      (byEntry.get(e.number) || []).map((d) => el("div", {}, el("button", { type: "button", class: "link", text: d.title, onclick: () => openDocument(d.href) }))))));
    said.textContent = t("showing", { n: shown.length, of: all.length });
  }
  drawDocket();

  const target = { caseId: id };
  const uuid = /^[0-9a-f]{8}-[0-9a-f-]{27}$/.test(id);
  const watching = own.watch?.[0];
  const actions = el("div", { class: "row noprint actions" },
    bench.mayChange && button(t("add", { kind: kindName("note") }), async () => { if (await edit("note", null, { ...target, kind: "note" })) again(); }, "primary"),
    bench.mayChange && addButton("work", target), bench.mayChange && addButton("advisement", target, { values: { takenOn: bench.today } }),
    bench.mayChange && bench.folders.length > 0 && button(t("addToFolder"), async () => { if (await edit("folderItem", null, target, { title: t("addToFolder") })) again(); }),
    bench.own && (watching ? button(t("unwatch"), async () => { await removeRecord("watch", watching); again(); }) : button(t("watch"), async () => { await create("watch", target); toast(t("saved")); again(); })),
    button(t("tellClerk"), async () => {
      const out = await ask(t("tellClerk"), "flag", [{ name: "text", type: "text", required: true, label: t("field.body") }], {}, async (v, requestId) => {
        const { event } = await commands.submit({ type: "note.flag", requestId, target: { list: id }, input: { table: "court_case", text: v.text } }, { timeout: 30000 });
        if (event.outcome !== "committed") throw new Problem("failed");
      }, { intro: t("tellClerkNote") });
      if (out) toast(t("sent"));
    }),
    el("a", { class: "button", target: "_blank", rel: "noopener", href: "#" + new URLSearchParams({ case: id }), text: t("newWindow") }));

  const orders = el("select", { id: "order-form", "aria-label": t("chooseOrder") }, bench.orders.map((o) => option(o.code, o.title)));
  return { title: `${kase.caseNumber || ""} ${kase.caption}`.trim(), kids: [
    recusalLine(stepAside(kase.caption, ...parties.map((p) => p.name))),
    kase.confidential && el("p", {}, el("span", { class: "tag lock", text: t("confidential") })),
    actions,
    el("div", { class: "columns" },
      card(t("summary"), null, el("dl", { class: "facts" }, facts.flatMap(([k, v]) => [el("dt", { text: k }), el("dd", { text: v })])),
        list(t("attention"), [...(kase.warrants || []).map((w) => [w.kind, w.who, w.detail]), ...(kase.overdueDeadlines || []).map((d) => [t("overdue"), d.ruleLabel, dateText(d.due)]), ...(kase.hearingsWithoutOutcome || []).map((h) => [t("noOutcome"), h.hearingType, timeText(h.start, { dateStyle: "medium" })])], (a) => a.filter(Boolean).join(", ")),
        list(t("parties"), parties, (p) => `${p.name}, ${p.role}` + (p.cases > 1 ? ` (${t("partyCases", { n: p.cases })})` : "")),
        list(t("charges"), kase.charges, (c) => `${t("count")} ${c.count}: ${c.statute}, ${c.level}. ${c.defendant}` + (c.plea ? `. ${t("plea")}: ${c.plea}` : "") + `. ${c.result}`),
        list(t("sentences"), kase.sentences, (s) => `${t("count")} ${s.count}, ${dateText(s.imposed)}: ${s.terms}`),
        list(t("appointments"), kase.appointments, (a) => `${a.fiduciaries}: ${a.person}. ${a.powers} (${a.standing})`),
        list(t("standingOrders"), kase.standingOrders, (o) => [o.kind, o.who, o.detail, /^\d{4}-/.test(o.until || "") && t("until", { date: dateText(o.until) }), o.status].filter(Boolean).join(", ")),
        list(t("deadlines"), kase.openDeadlines, (d) => `${dateText(d.due)}: ${d.ruleLabel}, ${d.responsible}`),
        list(t("hearings"), kase.hearings, (h) => `${timeText(h.start, { dateStyle: "medium", timeStyle: "short" })}: ${h.hearingType}, ${h.courtroom}, ${h.statusLabel}`),
        list(t("related"), kase.relatedCases, (c) => [caseLink(c.caseId, `${c.caseNumber} ${c.caption}`), ` ${c.stateLabel || ""}`])),
      el("div", {},
        card(t("notes"), null, own.notes.length ? el("ul", { class: "lines", id: "notes" }, own.notes.map((n) => noteRow(n, openDocument, byHref))) : el("p", { class: "empty", text: t("noNotes") })),
        (own.work.length > 0 || own.advisement.length > 0) && card(t("workQueue"), null, el("ul", { class: "lines" }, own.advisement.map(matterRow), own.work.map((w) => workRow({ ...w, overdue: w.status === "open" && w.dueOn && w.dueOn < bench.today, paused: w.pausedUntil > bench.today })))),
        bench.mayChange && bench.orders.length > 0 && card(t("prepareOrder"), null, uuid ? [el("p", { class: "muted", text: t("prepareNote") }), el("div", { class: "row" }, orders, button(t("open"), () => { window.open(orderHref(orders.value, id, kase.caseNumber || ""), "_blank", "noopener"); }, "", `${t("open")}: ${t("prepareOrder")}`))] : el("p", { class: "muted", text: t("demoCase") })),
        bench.phrases.length > 0 && card(t("phrases"), null, el("details", {}, el("summary", { text: t("showLines") }), el("ul", { class: "lines" }, bench.phrases.map((p) => phraseRow(p, false))))))),
    card(t("documents"), null, el("div", { class: "filters" }, prefPicker(t("panes"), "panes", ["1", "2", "3"].map((v) => [v, v]), "1"), prefPicker(t("sortBy"), "order", ["newest", "oldest", "title"].map((v) => [v, t("option." + v)]), "newest")),
      docs.documents.length ? box : el("p", { class: "empty", text: t("noDocuments") })),
    card(t("docket"), null, el("div", { class: "filters" }, el("label", {}, t("docketFind"), find), el("label", { class: "tick" }, only, t("ordersOnly")), prefPicker(t("howMany"), "count", [["10", "10"], ["25", "25"], ["50", "50"], ["all", t("option.countall")]], "25")), said, docket),
  ] };
}

function noteRow(n, openDocument, byHref) {
  const page = n.page ? ", " + t("pageNo", { n: n.page }) : "";
  return el("li", {}, el("div", { class: "row" }, el("span", {}, el("span", { class: "tag", text: kindName(n.kind) }), " ", n.kind === "highlight" && el("span", { class: "swatch " + (n.color || "yellow") }), " ", tags(n, "note"), " ",
    n.document && (byHref(n.document) ? el("button", { type: "button", class: "link", text: (byHref(n.document).title) + page, "aria-label": t("goTo", { title: byHref(n.document).title, n: n.page || 1 }), onclick: () => openDocument(n.document, n.page || 1) }) : el("span", { class: "muted", text: (n.documentTitle || "") + page })),
    el("span", { class: "muted", text: " " + t("by", { name: person(n.createdBy), when: dateText(n.createdAt) }) }), n.body && el("p", { class: "note", text: n.body })),
  bench.mayChange && button(t("edit"), async () => { if (await edit("note", n)) again(); }, "", `${t("edit")}: ${n.body?.slice(0, 40) || kindName(n.kind)}`)));
}

// -------------------------------------------------------------- documents

// sheetOf reads a document once and shows it: a court form as its drawing,
// an image, a PDF in the browser's own reader, sound, or video. Reading it
// once matters: each read of a sealed document is recorded.
async function sheetOf({ href, title }) {
  let res;
  try { res = await fetch(API + href, { credentials: "same-origin", cache: "no-store" }); } catch { throw new Problem("offline"); }
  if (await signInIfAsked(res)) return new Promise(() => {});
  if (!res.ok) throw new Problem("notFound");
  const type = (res.headers.get("Content-Type") || "").split(";")[0].trim();
  const box = el("div", { class: "sheet", tabIndex: 0, role: "region", "aria-label": title });
  const out = { box, pages: 1, page: 1, drawn: false, pdf: false, free: () => {}, fit: () => {}, goTo: () => {}, zoom: () => {}, turn: () => {}, over: null };
  let face, w = 612, h = 792, tops = [0], tall = 792;
  if (type === "image/svg+xml") {
    // The text is only measured here. It is shown in a frame that can run
    // no script and has no origin.
    const text = await res.text();
    const all = /viewBox="0 0 ([\d.]+) ([\d.]+)"/.exec(text);
    if (all) [w, h] = [Number(all[1]), Number(all[2])];
    const sheet = /class="sheet" width="[\d.]+" height="([\d.]+)"/.exec(text);
    tops = [...text.matchAll(/<g transform="translate\(0 ([\d.]+)\)" role="group"/g)].map((m) => Number(m[1]));
    if (!tops.length) tops = [0];
    tall = sheet ? Number(sheet[1]) : h;
    out.pages = tops.length;
    const url = URL.createObjectURL(new Blob([text], { type }));
    out.free = () => URL.revokeObjectURL(url);
    face = el("iframe", { sandbox: "", src: url, title, tabIndex: -1, style: `width:${w}px;height:${h}px` });
  } else {
    const url = URL.createObjectURL(await res.blob());
    out.free = () => URL.revokeObjectURL(url);
    if (type.startsWith("image/")) {
      face = el("img", { src: url, alt: title });
      await face.decode().catch(() => {});
      [w, h] = [face.naturalWidth || w, face.naturalHeight || h];
      tall = h;
    } else if (type === "application/pdf") {
      out.pdf = true;
      const frame = el("iframe", { class: "whole", src: url, title });
      out.goTo = (n) => { out.page = Math.max(1, n); frame.src = `${url}#page=${out.page}`; };
      box.removeAttribute("tabindex");
      box.append(frame);
      return out;
    } else if (/^(audio|video)\//.test(type)) {
      box.append(el(type.split("/")[0], { controls: true, src: url, "aria-label": title }));
      return out;
    } else {
      box.append(el("p", { class: "empty", text: t("cannotShow") }));
      return out;
    }
  }
  out.drawn = true;
  out.size = { w, h, tops, tall };
  out.over = el("div", { class: "over" });
  const layer = el("div", { class: "face", style: `width:${w}px;height:${h}px` }, face, out.over);
  const room = el("div", { class: "turn" }, layer);
  box.append(room);
  let scale = 1, angle = 0;
  const place = () => {
    const side = angle % 180 !== 0;
    room.style.width = (side ? h : w) * scale + "px";
    room.style.height = (side ? w : h) * scale + "px";
    const move = { 0: "", 90: `translate(${h * scale}px, 0)`, 180: `translate(${w * scale}px, ${h * scale}px)`, 270: `translate(0, ${w * scale}px)` }[angle];
    layer.style.transform = `${move} rotate(${angle}deg) scale(${scale})`;
  };
  out.fit = () => { scale = Math.max(0.2, (box.clientWidth - 4) / (angle % 180 ? h : w)); place(); };
  out.zoom = (by) => { scale = Math.min(6, Math.max(0.2, scale * by)); place(); out.goTo(out.page); };
  out.turn = () => { angle = (angle + 90) % 360; out.fit(); out.goTo(out.page); };
  out.goTo = (n) => {
    out.page = Math.min(out.pages, Math.max(1, n));
    const y = tops[out.page - 1] * scale;
    if (angle === 0) box.scrollTop = y; else if (angle === 180) box.scrollTop = (h - tops[out.page - 1] - tall) * scale; else if (angle === 90) box.scrollLeft = (h - tops[out.page - 1] - tall) * scale; else box.scrollLeft = y;
  };
  box.addEventListener("scroll", () => {
    if (angle !== 0) return;
    const mid = (box.scrollTop + box.clientHeight / 3) / scale;
    const n = Math.max(1, tops.filter((y) => y <= mid).length);
    if (n !== out.page) { out.page = n; out.onpage?.(); }
  });
  place();
  return out;
}

function viewer(n, documents, notesOf, caseId) {
  const v = { href: "", sheet: null };
  const holder = el("div", {}), pageText = el("span", { class: "muted", role: "status" });
  const tools = el("div", { class: "tools", role: "group", "aria-label": t("viewer", { n }), hidden: true });
  v.select = el("select", { "aria-label": t("viewer", { n }), onchange: () => v.open(v.select.value) }, option("", t("chooseDocument")), documents.map((d) => option(d.href, `${dateText(d.date)} ${d.title}${d.kind === "order" ? ` (${t("order")})` : ""}${d.confidential ? ` (${t("confidential")})` : ""}`)));
  v.box = el("section", { class: "viewer", "aria-label": t("viewer", { n }) }, v.select, tools, holder);
  v.free = () => { v.sheet?.free(); v.sheet = null; };
  const titleOf = () => documents.find((d) => d.href === v.href)?.title || "";
  const pageLine = () => { pageText.textContent = v.sheet.pdf ? t("pageNo", { n: v.sheet.page }) : t("page", { n: v.sheet.page, of: v.sheet.pages }); };
  const drawMarks = () => {
    const { over, size } = v.sheet;
    over.querySelectorAll(".mark").forEach((m) => m.remove());
    for (const m of notesOf().filter((x) => x.kind === "highlight" && x.document === v.href)) {
      over.append(el("button", { type: "button", class: "mark " + (m.color || ""), "aria-label": `${kindName("highlight")}: ${m.body || t("pageNo", { n: m.page })}`, title: m.body || "", disabled: !bench.mayChange, async onclick() { if (await edit("note", m)) again(); },
        style: `left:${m.x * size.w}px;top:${size.tops[(m.page || 1) - 1] + m.y * size.tall}px;width:${m.w * size.w}px;height:${m.h * size.tall}px` }));
    }
  };
  let turnNo = 0;
  v.open = async (href, page = 1) => {
    const mine = ++turnNo;
    v.select.value = href;
    if (href && href === v.href && v.sheet) { v.sheet.goTo(page); pageLine(); return; }
    v.free();
    v.href = href;
    tools.hidden = !href;
    holder.replaceChildren(...(href ? [el("p", { class: "empty", text: t("loading") })] : []));
    if (!href) return;
    let sheet;
    try { sheet = await sheetOf({ href, title: titleOf() }); } catch (e) {
      if (mine === turnNo) { v.href = ""; tools.hidden = true; holder.replaceChildren(el("p", { class: "empty", role: "alert", text: e.code === "offline" ? problemText(e) : t("documentFailed") })); }
      return;
    }
    if (mine !== turnNo) { sheet.free(); return; }
    v.sheet = sheet;
    sheet.onpage = pageLine;
    holder.replaceChildren(sheet.box);
    const mark = (kind) => button(t(kind === "bookmark" ? "bookmarkHere" : "noteHere"), async () => { if (await edit("note", null, { caseId, kind, document: v.href, documentTitle: titleOf(), page: v.sheet.page })) refreshNotes(); });
    tools.replaceChildren(...[
      (sheet.pages > 1 || sheet.pdf) && button("‹", () => { sheet.goTo(sheet.page - 1); pageLine(); }, "", t("previousPage")), (sheet.drawn || sheet.pdf) && pageText, (sheet.pages > 1 || sheet.pdf) && button("›", () => { sheet.goTo(sheet.page + 1); pageLine(); }, "", t("nextPage")),
      sheet.drawn && [button("−", () => sheet.zoom(1 / 1.25), "", t("zoomOut")), button("+", () => sheet.zoom(1.25), "", t("zoomIn")), button(t("fit"), () => { sheet.fit(); sheet.goTo(sheet.page); }), button(t("rotate"), () => sheet.turn())],
      bench.mayChange && [mark("note"), mark("bookmark"), sheet.drawn && button(t("highlight"), () => draw())],
      el("a", { class: "button", target: "_blank", rel: "noopener", href: API + href, text: t("separately") })].flat().filter(Boolean));
    sheet.fit();
    if (sheet.drawn) drawMarks();
    if (page > 1 || sheet.pdf) sheet.goTo(page);
    pageLine();
  };
  // refreshNotes reads the case's notes again without closing the documents.
  async function refreshNotes() {
    const own = await get("/cases/" + encodeURIComponent(caseId));
    const list = notesOf();
    list.splice(0, list.length, ...own.notes);
    viewers.forEach((x) => x.marks());
    const byHref = (href) => documents.find((d) => d.href === href);
    const rows = own.notes.map((x) => noteRow(x, (href, p) => { const at = viewers.find((y) => y.href === href) || viewers[0]; return at.open(href, p); }, byHref));
    const old = $("notes");
    if (old) old.replaceChildren(...rows); else again();
  }
  v.marks = () => { if (v.sheet?.drawn) drawMarks(); };
  // draw lets a highlight be drawn by finger, pen, or mouse, or placed with
  // the keyboard.
  function draw() {
    const { over, size } = v.sheet;
    over.querySelector(".draw")?.remove();
    toast(t("highlightHow"));
    const page = v.sheet.page, top = size.tops[page - 1];
    const r = { x: size.w * 0.12, y: top + size.tall * 0.2, w: size.w * 0.5, h: 18 };
    const box = el("div", { class: "draw", tabIndex: 0, role: "application", "aria-label": `${t("highlightBox")}. ${t("highlightHow")}` });
    const place = () => { r.w = Math.min(Math.max(r.w, 6), size.w); r.h = Math.min(Math.max(r.h, 6), size.tall); r.x = Math.min(Math.max(r.x, 0), size.w - r.w); r.y = Math.min(Math.max(r.y, top), top + size.tall - r.h); box.style.cssText = `left:${r.x}px;top:${r.y}px;width:${r.w}px;height:${r.h}px`; };
    const stop = () => { box.remove(); over.classList.remove("drawing"); over.removeEventListener("pointerdown", down); over.removeEventListener("pointermove", move); over.removeEventListener("pointerup", up); };
    const keep = async () => {
      const at = { x: r.x / size.w, y: (r.y - top) / size.tall, w: r.w / size.w, h: r.h / size.tall };
      const round = Object.fromEntries(Object.entries(at).map(([k, n]) => [k, Math.min(1, Math.max(0, Math.floor(n * 1e4) / 1e4))]));
      const out = await edit("note", null, { caseId, kind: "highlight", document: v.href, documentTitle: titleOf(), page, ...round }, { values: { color: "yellow" } });
      stop();
      if (out) await refreshNotes();
    };
    let from = null;
    const spot = (e) => { // where on the page, however it is turned or sized
      const q = new DOMPoint(e.clientX, e.clientY).matrixTransform(matrixOf(over).inverse());
      return { x: Math.min(size.w, Math.max(0, q.x)), y: Math.min(top + size.tall, Math.max(top, q.y)) };
    };
    const down = (e) => { if (e.target.closest(".mark")) return; e.preventDefault(); from = spot(e); over.setPointerCapture(e.pointerId); };
    const move = (e) => { if (!from) return; const p = spot(e); Object.assign(r, { x: Math.min(from.x, p.x), y: Math.min(from.y, p.y), w: Math.abs(p.x - from.x), h: Math.abs(p.y - from.y) }); place(); };
    const up = () => { if (!from) return; from = null; box.focus({ preventScroll: true }); keep().catch((e) => toast(problemText(e))); };
    box.addEventListener("keydown", (e) => {
      const step = 6, d = { ArrowLeft: [-step, 0], ArrowRight: [step, 0], ArrowUp: [0, -step], ArrowDown: [0, step] }[e.key];
      if (d) { e.preventDefault(); if (e.shiftKey) { r.w += d[0]; r.h += d[1]; } else { r.x += d[0]; r.y += d[1]; } place(); }
      else if (e.key === "Enter") { e.preventDefault(); keep().catch((x) => toast(problemText(x))); }
      else if (e.key === "Escape") { e.preventDefault(); stop(); v.select.focus(); }
    });
    over.classList.add("drawing");
    over.addEventListener("pointerdown", down);
    over.addEventListener("pointermove", move);
    over.addEventListener("pointerup", up);
    over.append(box);
    place();
    box.focus();
  }
  return v;
}

// matrixOf maps an element's own coordinates to the window, through its
// parents' turning and sizing.
function matrixOf(e) {
  const face = e.closest(".face"), room = face.parentElement.getBoundingClientRect();
  return new DOMMatrix().translate(room.left, room.top).multiply(new DOMMatrix(getComputedStyle(face).transform));
}

// ------------------------------------------------------------------ start

async function openBench(id) {
  try {
    bench = await call("GET", "/bench/" + id);
    prefs = bench.preferences;
    tabbed("bench-which", id);
    chosen.clear();
    current = null;
    await show();
  } catch (e) { toast(problemText(e)); drawShell(); }
}

async function start() {
  words = await (await fetch("messages.json")).json();
  drawShell();
  $("search").addEventListener("submit", (e) => { e.preventDefault(); const q = $("q").value.trim(); if (q) go(new URLSearchParams({ search: q }).toString()); });
  try { ({ me, benches } = await call("GET", "/bench")); } catch (e) { $("main").replaceChildren(el("h1", { text: t("title") }), el("p", { text: problemText(e) })); return; }
  try { openCases = JSON.parse(tabbed("bench-open-" + me.userId) || "[]").filter((c) => c.id && c.number); } catch { openCases = []; }
  commands.connect();
  watchSession(API, t, lang);
  if (!benches.length) { $("main").replaceChildren(el("h1", { text: t("title") }), el("p", { text: t("noBench") })); drawShell(); return; }
  const last = tabbed("bench-which");
  await openBench((benches.find((b) => b.userId === last) || benches[0]).userId);
  addEventListener("hashchange", () => show());
  $("skip").addEventListener("click", (e) => { e.preventDefault(); $("main").focus(); });
}
start();
