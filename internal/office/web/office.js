// The offices' page: law offices (ADR 0059) and supervision agencies
// (ADR 0060). The service says which kinds of
// record there are, their fields, and what this person may change; the
// forms and lists here are drawn from that. Everything it sends is set as
// text, never as markup.
"use strict";

const $ = (id) => document.getElementById(id);
const el = (tag, props = {}, ...kids) => {
  const e = document.createElement(tag);
  for (const [k, v] of Object.entries(props)) {
    if (v == null || v === false) continue;
    if (k === "text") e.textContent = v;
    else if (k === "class") e.className = v;
    else if (k.startsWith("on")) e.addEventListener(k.slice(2), v);
    else if (k.startsWith("aria-") || ["role", "for", "type", "name", "scope", "lang"].includes(k)) e.setAttribute(k, v);
    else e[k] = v;
  }
  e.append(...kids.flat(9).filter((x) => x != null && x !== false));
  return e;
};

// ------------------------------------------------------------- languages

let words = {};
let officeType = "law";
const store = (k, v) => { try { return v === undefined ? localStorage.getItem(k) : localStorage.setItem(k, v); } catch { return null; } };
const params = new URLSearchParams(location.search);
let lang = params.get("lang") || store("office-lang") || (navigator.language || "en").slice(0, 2);
if (lang !== "es") lang = "en";

// The first of these keys that has words. A type of office may have its own
// word for something: "supervision:matters" is what an agency calls matters.
const say = (...keys) => { for (const k of keys) { const w = words[`${officeType}:${k}`] || words[k]; if (w) return w[lang === "es" ? 1 : 0]; } return null; };
const t = (key, vals = {}) => (say(key) || key).replace(/\{(\w+)\}/g, (_, n) => vals[n] ?? "");
const kindName = (k) => t("kind." + k);
const kindsName = (k) => t("kinds." + k);
const fieldName = (kind, f) => say(`field.${kind}.${f}`, "field." + f) || f;
const optionName = (f, v) => say(`option.${f}.${v}`, "option." + v) || v;
const problemText = (e) => say("error." + e.code) || t("error.failed");

const dateText = (d) => new Intl.DateTimeFormat(lang, { dateStyle: "medium", timeZone: "UTC" }).format(new Date(d + "T00:00:00Z"));
const timeText = (v, style = {}) => new Intl.DateTimeFormat(lang, { dateStyle: "medium", timeStyle: "short", timeZone: office?.zone || "UTC", ...style }).format(new Date(v));
// Money is whole minor units; it is never a fraction here either.
const plain = (n) => { const s = String(n).padStart(3, "0"); return s.slice(0, -2) + "." + s.slice(-2); };
const moneyText = (n) => { const [a, b] = plain(n).split("."); return `$${BigInt(a).toLocaleString(lang)}${lang === "es" ? "," : "."}${b}`; };
const minor = (s) => { const m = /^(\d{1,12})(?:\.(\d{1,2}))?$/.exec(s.replace(/[$,\s]/g, "")); return m ? Number(m[1] + (m[2] || "").padEnd(2, "0")) : s; };

// The court's clock, whatever the reader's own: an instant as the wall
// time an input shows, and back.
const wall = (v) => {
  const p = Object.fromEntries(new Intl.DateTimeFormat("en-CA", { timeZone: office.zone, hourCycle: "h23", year: "numeric", month: "2-digit", day: "2-digit", hour: "2-digit", minute: "2-digit" }).formatToParts(new Date(v)).map((x) => [x.type, x.value]));
  return `${p.year}-${p.month}-${p.day}T${p.hour}:${p.minute}`;
};
const instant = (local) => {
  const want = Date.parse(local + "Z");
  let at = want;
  for (let i = 0; i < 2; i++) at += want - Date.parse(wall(at) + "Z");
  return new Date(at).toISOString();
};

// ------------------------------------------------------------- the service

let office = null; // what the office is: people, setup, kinds
let officeID = "";
const uid = () => crypto.randomUUID ? crypto.randomUUID() : Array.from(crypto.getRandomValues(new Uint8Array(16)), (b) => b.toString(16).padStart(2, "0")).join("");

class Problem extends Error {
  constructor(code, field, status) { super(code); Object.assign(this, { code, field, status }); }
}
async function call(method, path, body, raw) {
  let res;
  try {
    res = await fetch(path, { method, credentials: "same-origin", headers: raw ? { "Content-Type": body.type || "application/octet-stream" } : body ? { "Content-Type": "application/json" } : {}, body: raw ? body : body && JSON.stringify(body) });
  } catch { throw new Problem("offline"); }
  let out = {};
  try { out = await res.json(); } catch { /* no body */ }
  if (res.status === 401 && out.signIn) { location.href = out.signIn + "?return=" + encodeURIComponent(location.pathname); throw new Problem("signIn"); }
  if (!res.ok) throw new Problem(res.status === 404 ? "notFound" : say("error." + out.error) ? out.error : "failed", out.field, res.status);
  return out;
}
const at = (path) => `api/v1/offices/${officeID}${path}`;
const get = (path) => call("GET", at(path));
const post = (path, body) => call("POST", at(path), { requestId: uid(), ...body });
const kindOf = (name) => office.kinds.find((k) => k.name === name);
const canWrite = (name) => kindOf(name)?.write;
const memberName = (id) => office.members.find((m) => m.userId === id)?.displayName || t("formerMember");

let toastTimer;
function toast(text) {
  $("status").textContent = text;
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => { $("status").textContent = ""; }, 7000);
}
const button = (label, act, cls = "") => el("button", {
  type: "button", class: "button " + cls, text: label,
  async onclick(e) {
    e.currentTarget.disabled = true;
    const b = e.currentTarget;
    try { await act(b); } catch (err) { toast(problemText(err)); } finally { b.disabled = false; }
  },
});
const notices = (out) => (out.notices || []).map((n) => t("notice." + n)).join(" ");

// ------------------------------------------------------------------ forms

let view = null; // the open matter, for fields that name its records
let fieldCount = 0;

const label = (rec, kind) => ({
  contact: () => rec.name || t("protectedPerson"), matter: () => `${rec.number} ${rec.title}`, evidence: () => `${rec.tag} ${rec.description}`,
  statisticField: () => rec.name, instrument: () => rec.name, phaseRule: () => rec.name, term: () => `${optionName("program", rec.program)} ${dateText(rec.startsOn)}`, requirement: () => rec.requirement,
  violation: () => `${dateText(rec.occurredOn)} ${rec.description}`, obligation: () => rec.description, monitor: () => [optionName("kind", rec.kind), rec.deviceNumber].filter(Boolean).join(" "),
}[kind] || (() => rec.title))();

function choices(select, list, value, blank) {
  select.replaceChildren(...(blank ? [el("option", { value: "", text: "" })] : []), ...list.map(([v, text]) => el("option", { value: v, text })));
  if (value != null && value !== "") {
    if (!list.some(([v]) => v === value)) select.append(el("option", { value, text: t("notShown") }));
    select.value = value;
  }
}

// control is one field's input: its element, and how to read it.
function control(kind, f, value, id) {
  const common = { id, name: f.name, required: !!f.required };
  const input = (type, extra = {}) => el("input", { ...common, type, value: value ?? "", autocomplete: "off", ...extra });
  const plainRead = (e) => () => e.value.trim();
  switch (f.type) {
    case "boolean": { const e = el("input", { id, name: f.name, type: "checkbox", checked: value ?? f.default ?? false }); return { e, read: () => e.checked }; }
    case "text": { const e = el("textarea", { ...common, rows: f.name === "body" ? 14 : 3, value: value ?? "" }); return { e, read: plainRead(e), wide: true }; }
    case "date": { const e = input("date"); return { e, read: plainRead(e) }; }
    case "instant": { const e = input("datetime-local", { value: value ? wall(value) : "" }); return { e, read: () => e.value ? instant(e.value) : "" }; }
    case "integer": { const e = input("number", { step: "1", min: "0", value: value ?? f.default ?? "" }); return { e, read: () => e.value === "" ? "" : Number(e.value) }; }
    case "number": { const e = input("number", { step: "any", min: "0", value: value ?? f.default ?? "" }); return { e, read: () => e.value === "" ? "" : Number(e.value) }; }
    case "money": { const e = input("text", { inputMode: "decimal", value: value == null ? (f.default == null ? "" : plain(f.default)) : plain(value) }); return { e, read: () => e.value.trim() === "" ? "" : minor(e.value) }; }
    case "choice": {
      const e = el("select", common);
      choices(e, f.options.map((o) => [o, f.labels?.[o] || optionName(f.name, o)]), value ?? f.default, !f.required || (value == null && f.default == null));
      return { e, read: plainRead(e) };
    }
    case "member": {
      const e = el("select", common);
      choices(e, office.members.filter((m) => m.active || m.userId === value).map((m) => [m.userId, m.displayName]), value ?? (["time", "visit"].includes(kind) ? office.me.userId : null), true);
      return { e, read: plainRead(e) };
    }
    case "statisticField": case "instrument": case "phaseRule": {
      const e = el("select", common);
      choices(e, office[f.type + "s"].filter((s) => s.active !== false || s.recordId === value).map((s) => [s.recordId, s.name]), value, true);
      return { e, read: plainRead(e) };
    }
    case "contact": case "matter": {
      const e = el("select", common);
      const known = f.type === "contact" ? view?.contacts || [] : view?.related || [];
      const old = known.find((x) => x.recordId === value);
      choices(e, known.map((x) => [x.recordId, label(x, f.type)]), old || !value ? value : null, true);
      if (value && !old) { e.append(el("option", { value, text: t("notShown") })); e.value = value; }
      let timer, turn = 0;
      const find = el("input", { type: "search", placeholder: t("find"), "aria-label": t("findFor", { field: fieldName(kind, f.name) }), autocomplete: "off", oninput() {
        clearTimeout(timer);
        timer = setTimeout(async () => {
          const mine = ++turn;
          try {
            const list = f.type === "contact" ? (await get("/contacts?q=" + encodeURIComponent(find.value))).contacts : (await get("/matters?q=" + encodeURIComponent(find.value))).matters;
            if (mine === turn) { choices(e, list.map((x) => [x.recordId, label(x, f.type)]), list.length ? list[0].recordId : "", true); toast(t("foundCount", { n: list.length })); }
          } catch (err) { toast(problemText(err)); }
        }, 250);
      } });
      const add = f.type === "contact" && canWrite("contact") ? button(t("new"), async () => {
        const rec = await edit("contact", null, null, find.value.trim() ? { name: find.value.trim() } : {});
        if (rec) { e.append(el("option", { value: rec.recordId, text: rec.name })); e.value = rec.recordId; e.focus(); }
      }) : null;
      add?.setAttribute("aria-label", t("newFor", { field: fieldName(kind, f.name) }));
      return { e, read: plainRead(e), box: el("div", { class: "pick" }, find, e, add), wide: true };
    }
    case "document": case "evidence": case "event": case "production": case "term": case "requirement": case "violation": case "obligation": case "monitor": {
      const e = el("select", common);
      choices(e, (view?.records[f.type] || []).map((x) => [x.recordId, label(x, f.type)]), value, true);
      return { e, read: plainRead(e) };
    }
    case "courtCase": {
      const e = el("select", common);
      choices(e, [], value, true);
      call("GET", "api/v1/cases").then(({ cases }) => choices(e, cases.map((c) => [c.caseId, `${c.caseNumber} ${c.sealed ? t("sealedCase") : c.caption}`]), value, true), () => {});
      return { e, read: plainRead(e) };
    }
  }
  const e = input("text");
  return { e, read: plainRead(e) };
}

// ask opens a form in a dialog and answers with what submit returned, or
// null if the person closed it.
function ask(title, kind, fields, values, submit, more = {}) {
  return new Promise((done) => {
    const box = el("div", { class: "fields" });
    const all = [];
    const status = el("p", { class: "wrong", role: "alert" });
    for (const f of fields) {
      const id = `f${++fieldCount}`;
      const c = control(kind, f, values[f.name], id);
      const wrong = el("p", { class: "wrong", id: id + "-wrong" });
      const helpText = say(`help.${kind}.${f.name}`, "help." + f.name);
      const help = helpText && el("p", { class: "help", id: id + "-help", text: helpText });
      c.e.setAttribute("aria-describedby", [help && help.id, wrong.id].filter(Boolean).join(" "));
      const name = el("label", { for: id, text: fieldName(kind, f.name) + (f.required && f.type !== "boolean" ? " *" : "") });
      const check = f.type === "boolean";
      box.append(el("div", { class: "field" + (c.wide ? " wide" : "") + (check ? " check" : "") }, check ? [c.e, name] : [name, c.box || c.e], help, wrong));
      all.push({ f, ...c, wrong });
    }
    let result = null;
    const requestId = uid();
    let sent = "";
    let request = requestId;
    const form = el("form", { noValidate: true, async onsubmit(e) {
      e.preventDefault();
      const vals = {};
      status.textContent = "";
      let first = null;
      for (const x of all) {
        const v = x.read();
        const missing = x.f.required && v === "";
        x.wrong.textContent = missing ? t("error.required") : "";
        x.e.setAttribute("aria-invalid", missing);
        if (missing) first ||= x.e;
        vals[x.f.name] = v === "" ? null : v;
      }
      if (first) { first.focus(); return; }
      // A repeat of the same form is the same request; a changed one is new.
      const now = JSON.stringify(vals);
      if (sent && sent !== now) request = uid();
      sent = now;
      save.disabled = true;
      try { result = await submit(vals, request); dialog.close(); } catch (err) {
        const x = all.find((y) => y.f.name === err.field);
        if (x) { x.wrong.textContent = problemText(err); x.e.setAttribute("aria-invalid", "true"); x.e.focus(); } else status.textContent = (err.field ? err.field + ": " : "") + problemText(err);
      } finally { save.disabled = false; }
    } });
    const save = el("button", { type: "submit", class: "button primary", text: more.action || t("save") });
    form.append(box, status, el("div", { class: "end" }, save, el("button", { type: "button", class: "button", text: t("cancel"), onclick: () => dialog.close() }),
      more.remove && button(t("remove"), async () => { if (await confirmed(t("removeSure"))) { await more.remove(); result = {}; dialog.close(); } }, "danger")));
    const heading = el("h2", { id: `d${++fieldCount}`, text: title });
    const dialog = el("dialog", { "aria-labelledby": heading.id, onclose() { dialog.remove(); done(result); } }, heading, more.intro && el("p", { class: "muted", text: more.intro }), form);
    if (kind === "statistic") answersFor(all);
    document.body.append(dialog);
    dialog.showModal();
    (all[0]?.box?.querySelector("input") || all[0]?.e || save).focus();
  });
}

// assess asks which instrument, then its questions.
async function assess(matter) {
  if (!office.instruments.some((i) => i.active)) { toast(t("noInstruments")); return null; }
  const first = await ask(t("add", { kind: kindName("assessment") }), "assessment", kindOf("assessment").fields.filter((f) => ["instrument", "purpose", "assessedOn", "nextOn"].includes(f.name)), { assessedOn: office.today }, (v) => v, { action: t("next") });
  if (!first) return null;
  const tool = office.instruments.find((i) => i.recordId === first.instrument);
  for (const n in first) if (first[n] === null) delete first[n];
  const out = await ask(tool.name, "answers", tool.items.map((q) => ({ name: q.text, type: "choice", required: true, options: q.answers.map((_, i) => String(i)), labels: Object.fromEntries(q.answers.map((a, i) => [i, a.text])) })), {},
    (v, requestId) => call("POST", at("/records/assessment"), { requestId, matterId: matter, values: { ...first, answers: tool.items.map((q) => Number(v[q.text])) } }));
  if (!out) return null;
  toast([t("scored", { score: out.record.score, level: optionName("level", out.record.level) }), notices(out)].join(" "));
  return out.record;
}

function confirmed(text) {
  return new Promise((done) => {
    let yes = false;
    const p = el("p", { id: `d${++fieldCount}`, text });
    const d = el("dialog", { "aria-labelledby": p.id, onclose() { d.remove(); done(yes); } }, p, el("div", { class: "end" },
      el("button", { type: "button", class: "button primary", text: t("yes"), onclick() { yes = true; d.close(); } }),
      el("button", { type: "button", class: "button", text: t("cancel"), onclick: () => d.close() })));
    document.body.append(d);
    d.showModal();
  });
}

// A statistic's answers are the ones its question offers.
function answersFor(all) {
  const q = all.find((x) => x.f.name === "field"), a = all.find((x) => x.f.name === "value");
  const list = el("datalist", { id: a.e.id + "-list" });
  a.e.after(list);
  a.e.setAttribute("list", list.id);
  const id = q?.e;
  const fill = () => {
    const f = office.statisticFields.find((s) => s.recordId === (id ? id.value : a.e.dataset.field));
    list.replaceChildren(...(f ? f.answers.split(",").map((x) => el("option", { value: x.trim() })) : []));
  };
  id?.addEventListener("change", fill);
  fill();
}

// edit opens a record to change, or a new one. It answers with the stored
// record, {} if it was removed, or null.
async function edit(name, matter, rec, given = {}) {
  const k = kindOf(name);
  let fields = k.fields.filter((f) => !f.fixed && !(rec && f.once) && !["json", "names", "answers"].includes(f.type));
  if (name === "assessment") {
    if (!rec) return assess(matter);
    fields = fields.filter((f) => f.name !== "approval" || office.approves);
  }
  if (name === "payment") fields = fields.filter((f) => !!rec === (f.name === "voidReason"));
  const out = await ask(rec ? t("change", { kind: kindName(name) }) : t("add", { kind: kindName(name) }), name, fields, rec || given, async (vals, requestId) => {
    if (!rec) {
      for (const n in vals) if (vals[n] === null) delete vals[n];
      return call("POST", at("/records/" + name), { requestId, matterId: matter || undefined, values: { ...given, ...vals } });
    }
    // Only what changed is sent, so two people's changes meet less often.
    const same = (f) => String(vals[f.name] ?? "") === String((f.type === "instant" && rec[f.name] ? instant(wall(rec[f.name])) : rec[f.name]) ?? "") || (f.type === "boolean" && vals[f.name] === !!rec[f.name]);
    const changed = Object.fromEntries(fields.filter((f) => !same(f)).map((f) => [f.name, vals[f.name]]));
    if (!Object.keys(changed).length) return { record: rec };
    return call("PATCH", at(`/records/${name}/${rec.recordId}`), { requestId, revision: rec.revision, values: changed });
  }, { remove: rec && !["matter", "conflict", "member", "payment"].includes(name) ? () => call("DELETE", at(`/records/${name}/${rec.recordId}`)) : null, intro: say("intro." + name) });
  if (!out) return null;
  toast(notices(out) || (out.record ? t("saved") : t("removed")));
  return out.record || {};
}

// ------------------------------------------------------------------ lists

function shown(kind, f, rec) {
  const v = rec[f.name];
  if (v == null || v === "") return "";
  switch (f.type) {
    case "boolean": return v ? t("yes") : t("no");
    case "date": return dateText(v);
    case "instant": return timeText(v);
    case "money": return moneyText(v);
    case "choice": return optionName(f.name, v);
    case "member": return memberName(v);
    case "contact": { const c = view?.contacts?.find((x) => x.recordId === v); return c ? label(c, "contact") : t("notShown"); }
    case "matter": { const m = view?.related?.find((x) => x.recordId === v); return m ? label(m, "matter") : t("notShown"); }
    case "document": case "evidence": case "event": case "production": case "term": case "requirement": case "violation": case "obligation": case "monitor": { const r = view?.records[f.type]?.find((x) => x.recordId === v); return r ? label(r, f.type) : t("notShown"); }
    case "statisticField": case "instrument": case "phaseRule": return office[f.type + "s"].find((s) => s.recordId === v)?.name || t("notShown");
    case "answers": return "";
    case "names": return v.join("; ");
    case "courtCase": return "";
  }
  if (f.name === "needs") return v.split(" ").map((n) => optionName("need", n)).join(", ");
  if (kind === "standard" && f.name === "period") return t("everyDays", { n: v });
  return String(v);
}

const fieldOf = (k, n) => k.fields.find((f) => f.name === n) || { name: n, type: "instant" };

// table is a kind's records. The first column opens one; extra adds a
// last column of what can be done with it.
function table(name, list, open, extra) {
  const k = kindOf(name);
  if (!list.length) return el("p", { class: "empty", text: t("none") });
  const cols = k.list.map((n) => fieldOf(k, n));
  const numeric = (f) => ["money", "integer", "number"].includes(f.type) ? "number" : "";
  return el("div", { class: "table" }, el("table", {}, el("thead", {}, el("tr", {}, cols.map((f) => el("th", { scope: "col", class: numeric(f), text: fieldName(name, f.name) })), extra && el("th", { scope: "col", text: t("actions") }))),
    el("tbody", {}, list.map((r) => el("tr", {}, cols.map((f, i) => {
      const text = shown(name, f, r);
      return el("td", { class: numeric(f) }, i === 0 && open ? el("button", { type: "button", class: "link", text: text || t("open"), onclick: () => open(r) }) : text);
    }), extra && el("td", {}, extra(r)))))));
}

function facts(name, rec, skip = []) {
  return el("dl", { class: "facts" }, kindOf(name).fields.filter((f) => !skip.includes(f.name) && f.type !== "json" && rec[f.name] != null && rec[f.name] !== "" && rec[f.name] !== false && f.type !== "courtCase")
    .flatMap((f) => [el("dt", { text: fieldName(name, f.name) }), el("dd", { text: shown(name, f, rec) })]));
}

const card = (title, tools, ...kids) => el("section", { class: "card" }, el("div", { class: "head" }, el("h2", { text: title }), tools), kids);
const go = (hash) => { if (location.hash === "#" + hash) route(); else location.hash = hash; };
const matterLink = (id, number, title) => el("a", { href: "#matter/" + id, text: [number, title].filter(Boolean).join(" ") });
const lines = (list, draw) => list.length ? el("ul", { class: "lines" }, list.map((x) => el("li", {}, draw(x)))) : el("p", { class: "empty", text: t("none") });

// ------------------------------------------------------------------ views

const pages = { day, matters, calendar, contacts, conflicts, testing, reports, setup };
const hidden = { law: ["testing"], supervision: ["conflicts"] };
const routes = { ...pages, matter, contact, search };

async function day() {
  const d = await get("/day");
  const about = (x) => [" ", matterLink(x.matterId, x.matterNumber, x.matterTitle)];
  const needs = (d.attention || []).map((x) => ({ ...x, late: x.on < office.today }));
  const decide = (x, answer) => button(t(answer), async () => {
    await call("PATCH", at(`/records/${x.kind}/${x.recordId}`), { requestId: uid(), revision: x.revision, values: { approval: answer === "approve" ? "approved" : "denied" } });
    toast(t("saved"));
    route();
  });
  return [el("h1", { text: t("day") }), el("div", { class: "columns" },
    card(t("nextDays"), null, agenda(d.calendar)),
    d.attention ? card(t("attention"), null, lines(needs, (x) => [el("span", { class: x.late ? "tag warn" : "tag", text: dateText(x.on) }), " ", t("attention." + x.what), x.choice ? `: ${optionName("kind", x.choice)}` : "", x.title ? `: ${x.title}` : "", about(x)])) : null,
    d.overdue.length ? card(t("overdue"), null, lines(d.overdue, (x) => [el("span", { class: "tag warn", text: dateText(x.dueOn) }), " ", x.title, about(x)])) : null,
    card(t("myTasks"), null, lines(d.tasks, (x) => [x.dueOn ? el("span", { class: x.dueOn < office.today ? "tag warn" : "tag", text: dateText(x.dueOn) }) : null, " ", x.title, about(x), " ",
      button(t("done"), async () => { await call("PATCH", at("/records/task/" + x.recordId), { requestId: uid(), revision: x.revision, values: { status: "done" } }); toast(t("saved")); route(); })])),
    d.flags.length ? card(t("flags"), null, lines(d.flags, (n) => [el("p", { class: "note", text: n.body }), el("span", { class: "muted", text: memberName(n.createdBy) + " " }),
      n.about === "matter" ? el("a", { href: "#matter/" + n.rowId, text: t("open") }) : n.about === "contact" ? el("a", { href: "#contact/" + n.rowId, text: t("open") }) : null, " ",
      button(t("markRead"), async () => { await call("POST", at(`/notes/${n.noteId}/seen`), {}); route(); })])) : null,
    d.approvals.length ? card(t("approvals"), null, lines(d.approvals, (x) => [`${kindName(x.kind)}: ${x.title} (${memberName(x.createdBy)})`, about(x), " ", x.createdBy === office.me.userId ? null : [decide(x, "approve"), " ", decide(x, "deny")]])) : null,
    d.conflicts?.length ? card(t("undecidedConflicts"), null, lines(d.conflicts, (c) => [c.names.join("; ") + " ", button(t("decide"), async () => { if (await decideConflict(c)) route(); })])) : null,
    d.assigned.length ? card(t("newlyMine"), null, lines(d.assigned, (x) => [el("span", { class: "tag", text: optionName("role", x.role) }), about(x)])) : null,
    d.finished.length ? card(t("finishedForMe"), null, lines(d.finished, (x) => [x.title, about(x)])) : null)];
}

function agenda(list) {
  if (!list.length) return el("p", { class: "empty", text: t("none") });
  const days = Map.groupBy ? Map.groupBy(list, (e) => e.on) : list.reduce((m, e) => m.set(e.on, [...(m.get(e.on) || []), e]), new Map());
  return [...days].map(([on, items]) => el("div", {}, el("h3", { text: new Intl.DateTimeFormat(lang, { weekday: "long", dateStyle: undefined, month: "long", day: "numeric", timeZone: "UTC" }).format(new Date(on + "T00:00:00Z")) }), lines(items, (e) => [
    e.startsAt ? timeText(e.startsAt, { dateStyle: undefined }) + (e.endsAt ? "–" + timeText(e.endsAt, { dateStyle: undefined }) : "") + " " : null,
    el("span", { class: "tag", text: t("entry." + e.kind) }), " ", e.title, e.location ? ` · ${e.location}` : "", e.member ? ` · ${memberName(e.member)}` : "", " ",
    e.matterId ? matterLink(e.matterId, e.matterNumber) : null, e.clash ? [" ", el("span", { class: "tag warn", text: t("clash") })] : null])));
}

// filters are a view's choices, kept in the address so a list can be
// bookmarked and Back works.
function filters(base, args, list) {
  const form = el("form", { class: "filters", onsubmit(e) { e.preventDefault(); apply(); } });
  const apply = () => { const q = new URLSearchParams(); for (const [k, v] of new FormData(form)) if (v) q.set(k, v); go(base + (String(q) ? "?" + q : "")); };
  for (const [name, text, options] of list) {
    if (options === true) { form.append(el("label", { class: "check" }, el("input", { type: "checkbox", name, value: "1", checked: !!args.get(name), onchange: apply }), text)); continue; }
    const input = options ? el("select", { name, onchange: apply }) : el("input", { type: name === "q" ? "search" : "date", name, value: args.get(name) || "" });
    if (options) choices(input, options, args.get(name), true);
    form.append(el("label", {}, text, input));
  }
  form.append(el("button", { type: "submit", class: "button", text: t("show") }));
  return form;
}
const memberChoices = () => office.members.filter((m) => m.active).map((m) => [m.userId, m.displayName]);
const optionsOf = (kind, name) => fieldOf(kindOf(kind), name).options.map((o) => [o, optionName(name, o)]);

async function matters(_, args) {
  if (![...args].length) args.set("status", "open");
  const { matters: list, more } = await get("/matters?" + args);
  const chosen = new Set();
  const tools = el("div", { class: "head", hidden: true }, el("span", { id: "chosen" }));
  const picked = () => { tools.hidden = !chosen.size; tools.firstChild.textContent = t("chosen", { n: chosen.size }); };
  if (canWrite("matter")) tools.append(button(t("batchChange"), () => batch([...chosen], "change")), button(t("batchMove"), () => batch([...chosen], "move")), button(t("batchTask"), () => batch([...chosen], "task")));
  tools.append(button(t("draft"), () => draft([...chosen])));
  const agency = officeType === "supervision";
  const cols = ["number", "title", "practice", agency ? "level" : "stage", "status"].map((n) => fieldOf(kindOf("matter"), n));
  const box = (m) => el("input", { type: "checkbox", "aria-label": t("choose", { title: m.title }), onchange(e) { e.target.checked ? chosen.add(m.recordId) : chosen.delete(m.recordId); picked(); } });
  return [el("div", { class: "head" }, el("h1", { text: t("matters") }), canWrite("matter") ? button(t("add", { kind: kindName("matter") }), async () => {
    const m = await edit("matter", null, null, { openedOn: office.today });
    if (m) go("matter/" + m.recordId);
  }, "primary") : null),
  filters("matters", args, [["q", t("words")], ["status", fieldName("matter", "status"), optionsOf("matter", "status")], ["stage", fieldName("matter", "stage"), optionsOf("matter", "stage")],
    ["practice", fieldName("matter", "practice"), optionsOf("matter", "practice")], ...(agency ? [["level", fieldName("matter", "level"), optionsOf("matter", "level")]] : []), ["member", t("member"), memberChoices()], ["marked", t("bookmarked"), true]]),
  tools, more ? el("p", { text: t("moreMatters") }) : null,
  list.length ? el("div", { class: "table" }, el("table", {}, el("thead", {}, el("tr", {}, el("th", { scope: "col", text: t("select") }), cols.map((f) => el("th", { scope: "col", text: fieldName("matter", f.name) })), el("th", { scope: "col", text: t("lead") }), el("th", { scope: "col", text: t(agency ? "contactDue" : "nextDue") }), el("th", { scope: "col", text: t("courtNumber") }))),
    el("tbody", {}, list.map((m) => el("tr", {}, el("td", {}, box(m)), cols.map((f) => el("td", {}, f.name === "title" ? [matterLink(m.recordId, "", m.title), m.restricted ? [" ", el("span", { class: "tag", text: t("restricted") })] : null, m.safety ? [" ", el("span", { class: "tag warn", text: t("safetyTag") })] : null] : shown("matter", f, m))),
      el("td", { text: m.lead ? memberName(m.lead) : "" }), el("td", {}, (agency ? m.contactDue : m.nextDue) ? el("span", { class: (agency ? m.contactDue : m.nextDue) < office.today ? "tag warn" : "", text: dateText(agency ? m.contactDue : m.nextDue) }) : ""), el("td", { text: m.courtNumber || "" })))))) : el("p", { class: "empty", text: t("none") })];
}

async function batch(ids, what) {
  const matterKind = kindOf("matter");
  const forms = {
    change: [["status", "stage", "priority", "unit", "testGroup", "outcome"].filter((n) => matterKind.fields.some((f) => f.name === n)).map((n) => ({ ...fieldOf(matterKind, n), required: false, default: null })), (v) => ({ values: Object.fromEntries(Object.entries(v).filter(([, x]) => x != null)) })],
    move: [[{ name: "from", type: "member", required: true }, { name: "to", type: "member", required: true }], (v) => v],
    task: [kindOf("task").fields.filter((f) => ["title", "kind", "assignee", "dueOn", "priority"].includes(f.name)), (v) => ({ task: Object.fromEntries(Object.entries(v).filter(([, x]) => x != null)) })],
  };
  const [fields, body] = forms[what];
  const out = await ask(`${t({ change: "batchChange", move: "batchMove", task: "batchTask" }[what])} (${ids.length})`, what === "task" ? "task" : "matter", fields, {}, (v, requestId) => call("POST", at("/batch"), { requestId, matterIds: ids, ...body(v) }), { intro: t("batchIntro") });
  if (out) { toast(t("changedCount", { n: out.changed })); route(); }
}

// draft makes documents from a template, for one matter or many.
async function draft(ids, people) {
  if (!office.templates.length) { toast(t("noTemplates")); return; }
  const roles = fieldOf(kindOf("participant"), "role").options;
  const one = await ask(t("draft"), "draft", [{ name: "template", type: "choice", required: true, options: office.templates.map((x) => x.recordId), labels: Object.fromEntries(office.templates.map((x) => [x.recordId, x.name])) }, { name: "draftTo", type: "choice", options: people ? [...people.map((p) => p.recordId), ...roles] : roles,
      labels: Object.fromEntries([...roles.map((x) => [x, t("everyRole", { role: optionName("role", x) })]), ...(people || []).map((p) => [p.recordId, p.name])]) },
    { name: "track", type: "choice", options: fieldOf(kindOf("paper"), "kind").options }], {}, (v) => v, { action: t("next"), intro: t("draftIntro") });
  if (!one) return;
  const tpl = office.templates.find((x) => x.recordId === one.template);
  const asks = [...new Set([...tpl.body.matchAll(/\{\{\s*ask\.([^}]+?)\s*\}\}/g)].map((m) => m[1]))];
  const role = roles.includes(one.draftTo);
  const make = (answers, requestId) => call("POST", at("/generate"), { requestId, templateId: one.template, matterIds: ids, contactIds: one.draftTo && !role ? [one.draftTo] : [], role: role ? one.draftTo : "", answers, paper: one.track || "" });
  let out;
  if (asks.length) {
    out = await ask(tpl.name, "draft", asks.map((a) => ({ name: a, type: "line", required: true })), {}, make, { action: t("draft") });
  } else {
    try { out = await make({}, uid()); } catch (err) { toast(problemText(err)); return; }
  }
  if (out) { toast(t("draftedCount", { n: out.made })); route(); }
}

// A matter's tabs, and the kinds of record on each.
const tabs = [["summary", []], ["team", ["assignment", "screen"]], ["people", ["participant"]], ["charges", ["charge"]], ["dates", ["event", "deadline", "task"]], ["motions", ["motion"]],
  ["documents", ["document", "paper"]], ["evidence", ["evidence"]], ["discovery", ["production"]], ["victims", ["victimService", "restitution"]], ["conditions", ["condition"]],
  ["work", ["time", "expense"]], ["activity", []]];
const agencyTabs = [["summary", []], ["terms", ["term", "adjustment", "requirement", "serviceHours"]], ["visits", ["visit"]], ["plan", ["assessment", "goal", "referral", "consent"]], ["testing", ["drugTest", "monitor", "alert"]],
  ["responses", ["violation", "response", "warrant"]], ["phases", ["phase", "staffing"]], ["investigations", ["investigation", "transfer", "motion"]], ["dates", ["event", "deadline", "task"]], ["people", ["participant", "place", "clientAccess"]],
  ["team", ["assignment", "screen"]], ["documents", ["document", "paper"]], ["money", ["obligation", "payment", "expense"]], ["victims", ["victimService"]], ["work", ["time"]], ["activity", []]];

async function matter([id, tab = "summary"]) {
  view = await get("/matters/" + id);
  const m = view.matter;
  // Charges are for matters that have them.
  const all = officeType === "supervision" ? agencyTabs : tabs;
  const wanted = all.filter(([n, kinds]) => (!kinds.length || kinds.some((k) => kindOf(k))) && (n !== "charges" || ["criminal", "juvenile", "traffic", "forfeiture"].includes(m.practice) || view.records.charge.length));
  if (!wanted.some(([n]) => n === tab)) tab = "summary";
  const again = (x) => x && route();
  const body = { summary: matterSummary, activity: matterActivity }[tab];
  const kinds = all.find(([n]) => n === tab)[1].filter((k) => kindOf(k));
  return [el("div", { class: "head" }, el("h1", { text: `${m.number} ${m.title}` }),
    button(m.marked ? t("unmark") : t("mark"), async () => {
      if (m.marked) await call("DELETE", at("/notes/" + id)); else await post("/notes", { about: "matter", rowId: id, kind: "bookmark" });
      route();
    }),
    button(t("draft"), () => draft([id], view.contacts.filter((c) => !c.masked))),
    el("a", { class: "button", href: at(`/matters/${id}/export`), text: t("export") }),
    canWrite("term") ? button(t("assignOfficer"), async () => {
      const out = await ask(t("assignOfficer"), "assign", [{ name: "role", type: "choice", required: true, options: ["officer", "caseManager"], default: "officer" }], {}, (v, requestId) => call("POST", at(`/matters/${id}/assign`), { requestId, ...v }), { intro: t("assignIntro") });
      if (out) { toast(t("assignedTo", { name: memberName(out.member) })); route(); }
    }) : null,
    canWrite("matter") ? button(t("changeMatter"), async () => again(await edit("matter", null, m)), "primary") : null),
  m.safety ? el("p", { class: "safety" }, el("strong", { text: fieldName("matter", "safety") + ": " }), m.safety) : null,
  el("nav", { class: "tabs", "aria-label": t("matterParts") }, wanted.map(([n]) => el("a", { href: `#matter/${id}/${n}`, "aria-current": n === tab ? "page" : null, text: t("tab." + n) }))),
  body ? await body(id, again) : kinds.map((k) => card(kindsName(k), canWrite(k) ? button(t("add", { kind: kindName(k) }), async () => again(await edit(k, id, null, given(k)))) : null,
    k === "production" ? view.records.production.map((p) => production(p, again)) : null,
    k === "production" && view.records.production.length ? null : table(k, view.records[k], canWrite(k) ? async (r) => again(await edit(k, id, r)) : null, extras[k] && ((r) => extras[k](r, again))))) ];
}

// What a new record starts with.
const given = (k) => ({ time: { member: office.me.userId, workedOn: office.today }, expense: { incurredOn: office.today }, assignment: { fromOn: office.today }, victimService: { providedOn: office.today },
  term: { startsOn: office.today }, adjustment: { fromOn: office.today }, visit: { happenedAt: new Date().toISOString() }, drugTest: { collectedOn: office.today }, referral: { referredOn: office.today }, consent: { signedOn: office.today },
  serviceHours: { workedOn: office.today }, violation: { occurredOn: office.today }, response: { givenOn: office.today }, phase: { startedOn: office.today }, staffing: { heldOn: office.today }, payment: { paidOn: office.today },
  investigation: { requestedOn: office.today }, transfer: { requestedOn: office.today }, warrant: { requestedOn: office.today }, place: { fromOn: office.today } }[k] || {});

const extras = {
  assessment: (a) => el("details", {}, el("summary", { text: t("answersGiven") }), el("ol", { class: "lines" }, a.answers.map((x) => el("li", { text: `${x.question}: ${x.answer} (${x.points})` })))),
  visit: (v) => v.checkIn ? ["moved", "workChanged", "policeContact", "needsHelp"].filter((n) => v.checkIn[n]).map((n) => [el("span", { class: "tag warn", text: t("checkIn." + n) }), " "]) : null,
  participant: (r) => { const c = view.contacts.find((x) => x.recordId === r.contact); return el("a", { href: "#contact/" + r.contact, text: t("openPerson"), "aria-label": t("openPersonNamed", { name: c ? label(c, "contact") : "" }) }); },
  document: (d, again) => {
    const files = view.files.filter((f) => f.document === d.recordId);
    const input = el("input", { type: "file", hidden: true, "aria-label": t("addFile"), async onchange() {
      const f = input.files[0];
      if (!f) return;
      if (f.size > office.maxFile) { toast(t("error.tooLarge")); return; }
      toast(t("sending"));
      try { await call("PUT", at(`/documents/${d.recordId}/file?name=${encodeURIComponent(f.name)}&requestId=${uid()}`), f, true); toast(t("saved")); again(true); } catch (err) { toast(problemText(err)); }
    } });
    return [files.map((f, i) => [el("a", { href: at(`/documents/${d.recordId}/file?version=${f.version}`), text: i ? t("version", { n: f.version }) : f.fileName }), " "]),
      canWrite("document") && office.uploads && d.status !== "final" ? [button(files.length ? t("newVersion") : t("addFile"), async () => input.click()), input] : null];
  },
  evidence: (e, again) => {
    const chain = view.custody.filter((c) => c.evidence === e.recordId);
    return [el("details", {}, el("summary", { text: t("custodyCount", { n: chain.length }) }), el("ol", { class: "lines" }, chain.map((c) => el("li", { text: `${timeText(c.happenedAt)} · ${optionName("action", c.action)}: ${c.fromWhom} → ${c.toWhom}${c.location ? " · " + c.location : ""}${c.note ? " · " + c.note : ""}` })))),
      canWrite("evidence") ? button(t("addCustody"), async () => again(await ask(t("addCustody"), "custody", office.custody, {}, (values, requestId) => call("POST", at(`/evidence/${e.recordId}/custody`), { requestId, values })))) : null];
  },
};

function production(p, again) {
  const items = view.records.productionItem.filter((i) => i.production === p.recordId);
  const open = p.status === "preparing";
  const write = canWrite("production");
  return el("div", { class: "card" }, el("div", { class: "head" }, el("h3", { text: p.title }), el("span", { class: "tag", text: optionName("status", p.status) }),
    write ? button(t("changeIt"), async () => again(await edit("production", view.matter.recordId, p))) : null,
    write && open ? button(t("add", { kind: kindName("productionItem") }), async () => again(await edit("productionItem", view.matter.recordId, null, { production: p.recordId }))) : null,
    office.approves && open ? button(t(p.direction === "sent" ? "sendIt" : "receiveIt"), async () => {
      if (!await confirmed(t(p.direction === "sent" ? "sendSure" : "receiveSure"))) return;
      await post(`/productions/${p.recordId}/send`, { revision: p.revision });
      toast(t("saved"));
      again(true);
    }, "primary") : null,
    !open ? el("a", { class: "button", href: at(`/productions/${p.recordId}/package`), text: t("package") }) : null),
  facts("production", p, ["title", "status"]),
  lines(items, (i) => [i.controlNumber ? el("strong", { text: i.controlNumber + " " }) : null, shown("productionItem", fieldOf(kindOf("productionItem"), i.document ? "document" : "evidence"), i), " ",
    write && open ? button(t("remove"), async () => { await call("DELETE", at("/records/productionItem/" + i.recordId)); again(true); }) : null]));
}

async function matterSummary(id, again) {
  const m = view.matter;
  const list = (k) => card(kindsName(k), canWrite(k) ? button(t("add", { kind: kindName(k) }), async () => again(await edit(k, id, null))) : null, table(k, view.records[k], canWrite(k) ? async (r) => again(await edit(k, id, r)) : null));
  const soon = [...view.records.deadline.filter((d) => d.status === "open").map((d) => [d.dueOn, d.title]), ...view.records.event.filter((e) => wall(e.startsAt).slice(0, 10) >= office.today).map((e) => [wall(e.startsAt).slice(0, 10), e.title]),
    ...view.records.task.filter((x) => x.dueOn && ["open", "started"].includes(x.status)).map((x) => [x.dueOn, x.title])].sort((a, b) => a[0] < b[0] ? -1 : 1).slice(0, 8);
  return el("div", { class: "columns" },
    card(t("tab.summary"), null, facts("matter", m, ["title", "number"])),
    card(t("comingUp"), null, lines(soon, ([on, title]) => [el("span", { class: on < office.today ? "tag warn" : "tag", text: dateText(on) }), " ", title])),
    view.standing ? standing(view.standing) : null,
    view.court ? courtCard(m.courtCaseId) : null,
    notes("matter", id, view.notes, again), list("related"),
    office.statisticFields.length ? list("statistic") : null,
    view.related.length ? card(t("relatedOpen"), null, lines(view.related, (r) => matterLink(r.recordId, r.number, r.title))) : null);
}

// standing is how the person is doing, worked out by the service.
function standing(s) {
  const p = s.phase;
  const fact = (name, value) => value == null || value === "" ? null : [el("dt", { text: t("standing." + name) }), el("dd", {}, value)];
  const dueTag = (d) => el("span", { class: d < office.today ? "tag warn" : "tag", text: dateText(d) });
  return card(t("standing"), null, el("dl", { class: "facts" }, fact("endsOn", s.endsOn && dateText(s.endsOn)),
    s.due.map((d) => [el("dt", { text: t("standing.contact", { kind: optionName("kind", d.kind), n: d.count, days: d.period }) }), el("dd", {}, dueTag(d.dueOn), d.lastOn ? " " + t("lastOn", { date: dateText(d.lastOn) }) : "")]),
    fact("soberDays", String(p.soberDays)), fact("phase", p.phase && t("phaseDays", { phase: p.phase, n: p.days })), fact("criteria", p.criteria),
    p.phase && p.next ? fact("next", p.needDays || p.needSoberDays ? t("nextPhaseNeeds", { phase: p.next, days: p.needDays, sober: p.needSoberDays }) : t("nextPhaseReady", { phase: p.next })) : null,
    s.hours.map((h) => [el("dt", { text: view.records.requirement.find((r) => r.recordId === h.requirement)?.requirement || t("notShown") }), el("dd", { text: t("hoursDone", { done: h.done, ordered: h.ordered }) })]),
    fact("balance", moneyText(s.owed)), fact("responses", t("responseCounts", { incentives: s.incentives, sanctions: s.sanctions }))),
  s.suggestions.length ? [el("h3", { text: t("suggestions") }), el("p", { class: "muted", text: t("suggestionsHelp") }), lines(s.suggestions, (v) => [el("strong", { text: v.description }), ": " + v.actions.join("; ")])] : null);
}

// testing draws people of a test group by chance.
async function testing() {
  const out = el("div", { role: "region", "aria-live": "polite", "aria-label": t("result") });
  return [el("div", { class: "head" }, el("h1", { text: t("testing") }), canWrite("drugTest") ? button(t("drawNow"), async () => {
    const r = await ask(t("drawNow"), "draw", [{ name: "group", type: "line", required: true }, { name: "count", type: "integer", required: true }], {}, (v, requestId) => call("POST", at("/draws"), { requestId, ...v }), { action: t("drawNow") });
    if (r) out.replaceChildren(card(t("drawn", { n: r.drawn.length, all: r.inGroup }), null, lines(r.drawn, (m) => matterLink(m.recordId, m.number, m.title))));
  }, "primary") : null), el("p", { text: t("drawIntro") }), out];
}

// The court's record of the case: read from the court when the person
// asks, because reading a sealed or confidential one is recorded there.
function courtCard(caseID) {
  if (!view.court.visible) return card(t("courtCase"), null, el("p", { text: t("courtNotVisible") }));
  const c = view.court.case;
  const out = el("div", {});
  return card(t("courtCase"), button(t("courtOpen"), async () => {
    const r = await call("GET", "api/v1/cases/" + caseID);
    const { notes: ours } = await get(`/cases/${caseID}/notes`);
    out.replaceChildren(
      el("h3", { text: t("courtParties") }), lines(r.parties, (p) => `${p.name} (${say("court." + p.role) || p.role})`),
      el("h3", { text: t("courtHearings") }), lines(r.hearings, (h) => `${timeText(h.starts)} · ${say("court." + h.purpose) || h.purpose} · ${h.location}`),
      el("h3", { text: t("courtDocket") }), lines(r.docket, (d) => [`${d.number}. ${dateText(d.entered.slice(0, 10))} · ${d.text} `, (d.documents || []).map((x) => [el("a", { href: `api/v1/cases/${caseID}/documents/${x.documentId || x.id}`, text: x.title || x.fileName || t("open") }), " "])]),
      notes("courtCase", caseID, ours, () => route()));
  }), el("p", { text: `${c.caseNumber} · ${c.caption} · ${say("court." + c.state) || c.state}` }), c.disclosure !== "open" ? el("p", { class: "muted", text: t("courtAudited") }) : null, out);
}

function notes(about, id, list, again) {
  const add = async () => {
    const v = await ask(t("addNote"), "note", [{ name: "kind", type: "choice", options: ["note", "private", "flag", "call"], default: "note", required: true }, { name: "body", type: "text", required: true }, { name: "flaggedTo", type: "member" }], {},
      (x, requestId) => call("POST", at("/notes"), { requestId, about, rowId: id, kind: x.kind, body: x.body, flaggedTo: x.flaggedTo ? [x.flaggedTo] : [] }));
    if (v) { toast(t("saved")); again(true); }
  };
  return card(t("notes"), button(t("addNote"), add), lines(list, (n) => [el("span", { class: n.kind === "flag" ? "tag warn" : "tag", text: t("note." + n.kind) }), ` ${memberName(n.createdBy)} · ${timeText(n.createdAt)}`,
    el("p", { class: "note", text: n.body }), n.createdBy === office.me.userId ? button(t("remove"), async () => { await call("DELETE", at("/notes/" + n.noteId)); again(true); }) : null]));
}

async function matterActivity(id) {
  const { activity } = await get(`/matters/${id}/activity`);
  return card(t("tab.activity"), null, el("p", { class: "muted", text: t("activityIntro") }), logLines(activity));
}
const logLines = (list) => lines(list, (a) => {
  const k = kindOf(a.kind);
  const before = a.before && k ? Object.entries(a.before).filter(([n, v]) => v != null && v !== "" && k.fields.some((f) => f.name === n && f.type !== "json")).map(([n]) => `${fieldName(a.kind, n)}: ${shown(a.kind, fieldOf(k, n), a.before)}`).join("; ") : "";
  return [`${timeText(a.at)} · ${memberName(a.userId)} · ${t("act." + a.action)} · ${say("kind." + a.kind) || ""}`, before ? el("p", { class: "note muted", text: t("before", { values: before }) }) : null];
});

async function calendar(_, args) {
  const c = await get("/calendar?" + args);
  return [el("div", { class: "head" }, el("h1", { text: t("calendar") }), el("a", { class: "button", href: at("/calendar.ics?" + args), text: t("calendarFile") })),
    filters("calendar", new URLSearchParams({ from: c.from, to: c.to, member: args.get("member") || "" }), [["from", t("from")], ["to", t("to")], ["member", t("member"), memberChoices()]]),
    el("p", { class: "muted", text: t("calendarIntro") }), agenda(c.entries)];
}

async function contacts(_, args) {
  const { contacts: list } = await get("/contacts?" + args);
  return [el("div", { class: "head" }, el("h1", { text: t("contacts") }), canWrite("contact") ? button(t("add", { kind: kindName("contact") }), async () => { const c = await edit("contact"); if (c) go("contact/" + c.recordId); }, "primary") : null),
    filters("contacts", args, [["q", t("words")]]), table("contact", list, (c) => go("contact/" + c.recordId))];
}

async function contact([id]) {
  const d = await get("/contacts/" + id);
  const c = d.contact;
  const again = (x) => x && (x.recordId || x === true ? route() : go("contacts"));
  return [el("div", { class: "head" }, el("h1", { text: label(c, "contact") }), !c.masked && canWrite("contact") ? button(t("changeIt"), async () => again(await edit("contact", null, c)), "primary") : null),
    c.masked ? el("p", { text: t("masked") }) : null,
    el("div", { class: "columns" }, c.masked ? null : card(t("details"), null, facts("contact", c, ["name"])),
      card(t("matters"), null, lines(d.matters, (m) => [matterLink(m.recordId, m.number, m.title), " ", el("span", { class: "tag", text: optionName("role", m.role) })])),
      d.charges?.length ? card(kindsName("charge"), null, table("charge", d.charges)) : null,
      d.notes ? notes("contact", id, d.notes, again) : null, d.history ? card(t("history"), null, logLines(d.history)) : null)];
}

const foundList = (c) => lines(c.found || [], (f) => [el("strong", { text: f.matched }), ` · ${t("how." + f.how, { name: f.name })}`, f.doNotRepresent ? [" ", el("span", { class: "tag warn", text: t("barred") })] : null,
  f.matters.map((m) => el("div", {}, matterLink(m.id, m.number, m.title), ` · ${optionName("role", m.role)} · ${optionName("status", m.status)}`)), f.restricted ? el("div", { class: "muted", text: t("restrictedMatches", { n: f.restricted }) }) : null]);

function decideConflict(c) {
  return edit("conflict", null, c);
}

async function conflicts() {
  const { records } = await get("/records/conflict");
  const result = el("div", { role: "region", "aria-live": "polite", "aria-label": t("result") });
  const names = el("textarea", { id: "names", rows: 4 });
  const one = (c) => card(c.names.join("; "), [el("span", { class: c.decision === "undecided" ? "tag warn" : "tag", text: optionName("decision", c.decision) }), canWrite("conflict") ? button(t("decide"), async () => { if (await decideConflict(c)) route(); }) : null],
    el("p", { class: "muted", text: `${memberName(c.createdBy)} · ${timeText(c.createdAt)}${c.decidedBy ? ` · ${t("decidedBy", { name: memberName(c.decidedBy) })}` : ""}` }), c.decisionReason ? el("p", { class: "note", text: c.decisionReason }) : null, foundList(c));
  return [el("h1", { text: t("conflicts") }), el("form", { class: "card", async onsubmit(e) {
    e.preventDefault();
    try {
      const { record } = await post("/conflicts", { names: names.value.split("\n") });
      result.replaceChildren(el("p", { text: record.found.length ? t("conflictFound") : t("conflictNone") }), one(record));
    } catch (err) { toast(problemText(err)); }
  } }, el("div", { class: "field" }, el("label", { for: "names", text: t("conflictNames") }), names), el("p", { class: "help", text: t("conflictIntro") }), el("button", { type: "submit", class: "button primary", text: t("searchNames") })),
  result, el("h2", { text: t("conflictPast") }), records.length ? records.map(one) : el("p", { class: "empty", text: t("none") })];
}

async function reports([name], args) {
  const { reports: list } = await get("/reports");
  const out = [el("h1", { text: t("reports") }), el("nav", { class: "tabs", "aria-label": t("reports") }, list.map((r) => el("a", { href: "#reports/" + r.name, "aria-current": r.name === name ? "page" : null, text: t("report." + r.name) })))];
  if (!name) return [...out, el("p", { text: t("chooseReport") })];
  const r = await get(`/reports/${name}?${args}`);
  const csv = new URLSearchParams({ from: r.from, to: r.to, format: "csv" });
  const cell = (c, v) => c.choice ? (v ? optionName(c.choice.split(".")[1], v) : "") : c.type === "money" ? moneyText(v) : ["dueOn", "endsOn"].includes(c.name) ? dateText(v) : v;
  const figures = new Set(r.report.columns.filter((c, i) => c.type === "money" || (r.rows.length && r.rows.every((row) => /^-?\d+(\.\d+)?$/.test(row[i])))));
  const numeric = (c) => figures.has(c) ? "number" : "";
  return [...out, el("div", { class: "head" }, el("h2", { text: t("report." + name) }), el("a", { class: "button", href: at(`/reports/${name}?${csv}`), text: t("csv") })), el("p", { class: "muted", text: t("reportHelp." + name) }),
    r.report.dated ? filters("reports/" + name, new URLSearchParams({ from: r.from, to: r.to }), [["from", t("from")], ["to", t("to")]]) : null,
    r.rows.length ? el("div", { class: "table" }, el("table", {}, el("thead", {}, el("tr", {}, r.report.columns.map((c) => el("th", { scope: "col", class: numeric(c), text: t("column." + c.name) })))), el("tbody", {}, r.rows.map((row) => el("tr", {}, row.map((v, i) => el("td", { class: numeric(r.report.columns[i]), text: cell(r.report.columns[i], v) }))))))) : el("p", { class: "empty", text: t("none") })];
}

async function setup([name = "member"]) {
  const kinds = ["member", "template", "offense", "instrument", "standard", "guide", "phaseRule", "step", "statisticField"].filter(kindOf);
  if (!kinds.includes(name)) name = "member";
  const { records } = await get("/records/" + name);
  const again = async (x) => { if (x) { office = await get(""); route(); } };
  const given = name === "template" ? { body: "" } : {};
  return [el("h1", { text: t("setup") }), el("nav", { class: "tabs", "aria-label": t("setup") }, kinds.map((k) => el("a", { href: "#setup/" + k, "aria-current": k === name ? "page" : null, text: kindsName(k) }))),
    card(kindsName(name), canWrite(name) ? button(t("add", { kind: kindName(name) }), async () => again(await edit(name, null, null, given)), "primary") : null, el("p", { class: "muted", text: t("setup." + name) }),
      name === "template" ? el("details", {}, el("summary", { text: t("templateFields") }), el("p", { class: "note", text: ["{{office.name}}", "{{me.name}}", "{{today}}", ...kindOf("matter").fields.filter((f) => !["member", "contact", "courtCase", "boolean"].includes(f.type)).map((f) => `{{matter.${f.name}}}`), "{{court.number}}", "{{court.caption}}",
        "{{contact.name}}", "{{contact.address}}", "{{contact.email}}", "{{contact.phone}}", "{{contact.organization}}", ...fieldOf(kindOf("participant"), "role").options.map((r) => `{{people.${r}}}`), ...(officeType === "law" ? ["{{charges}}"] : ["terms", "endsOn", "requirements", "contactsMade", "tests", "soberDays", "programs", "phase", "violations", "responses", "owed"].map((x) => `{{${x}}}`)), "{{ask.…}}"].join("  ") })) : null,
      table(name, records, canWrite(name) ? async (r) => again(await edit(name, null, r)) : null))];
}

async function search([words]) {
  const q = decodeURIComponent(words || "");
  const r = await get("/search?q=" + encodeURIComponent(q));
  return [el("h1", { text: t("searchFor", { q }) }), el("div", { class: "columns" }, card(t("matters"), null, lines(r.matters, (m) => matterLink(m.recordId, m.number, m.title))),
    card(t("contacts"), null, lines(r.contacts, (c) => el("a", { href: "#contact/" + c.recordId, text: c.name }))),
    card(kindsName("document"), null, lines(r.documents, (d) => [el("a", { href: `#matter/${d.matterId}/documents`, text: d.title }), ` ${d.matterNumber}`])),
    card(t("notes"), null, lines(r.notes, (n) => [el("a", { href: "#matter/" + n.matterId, text: n.title }), ` ${n.matterNumber}`])))];
}

// ------------------------------------------------- a supervised person's page

async function ownPage(list, chosen = list[0]) {
  const path = `api/v1/supervision/${chosen.agencyId}/${chosen.caseId}`;
  let c;
  try { c = await call("GET", path); } catch (err) { $("main").replaceChildren(el("p", { role: "alert", text: problemText(err) })); return; }
  office = { zone: c.zone, today: c.today, members: [] };
  $("office").textContent = c.case.agency;
  const checkIn = async () => {
    const yes = (name) => ({ name, type: "boolean" });
    const out = await ask(t("checkInNow"), "checkIn", [yes("moved"), yes("workChanged"), yes("policeContact"), yes("needsHelp"), { name: "message", type: "text" }], {}, (v, requestId) => call("POST", path + "/check-in", { requestId, ...v, message: v.message || "" }), { action: t("send"), intro: t("checkInIntro") });
    if (out) { toast(t("checkedIn")); ownPage(list, chosen); }
  };
  $("main").replaceChildren(...[el("div", { class: "head" }, el("h1", { text: t("ownTitle", { name: c.case.name }) }), c.case.status !== "closed" ? button(t("checkInNow"), checkIn, "primary") : null),
    list.length > 1 ? el("nav", { class: "tabs", "aria-label": t("ownCases") }, list.map((x, i) => el("button", { type: "button", class: "button", "aria-pressed": String(x === chosen), text: `${x.agency} ${i + 1}`, onclick: () => ownPage(list, x) }))) : null,
    el("p", { text: t("ownIntro") }),
    el("div", { class: "columns" },
      card(t("ownEvents"), null, lines(c.events, (e) => `${timeText(e.startsAt)} · ${e.title}${e.location ? " · " + e.location : ""}`)),
      card(t("ownRequirements"), null, lines(c.requirements, (r) => {
        const h = c.hours.find((x) => x.requirement === r.recordId);
        return [r.requirement, h ? " · " + t("hoursDone", { done: h.done, ordered: h.ordered }) : "", r.dueOn ? " · " + t("by", { date: dateText(r.dueOn) }) : "", " ", el("span", { class: "tag", text: optionName("status", r.status) })];
      })),
      card(t("ownFacts"), null, el("dl", { class: "facts" }, [["endsOn", c.endsOn && dateText(c.endsOn)], ["phase", c.phase], ["balance", moneyText(c.owed)], ["officer", c.officers.map((o) => o.name).join(", ")], ["lastCheckIn", c.checkIns[0] && timeText(c.checkIns[0].happenedAt)]]
        .filter(([, v]) => v).flatMap(([n, v]) => [el("dt", { text: t("standing." + n) }), el("dd", { text: v })]))))].filter(Boolean));
  document.title = `${c.case.name} · ${c.case.agency}`;
}

// ------------------------------------------------------------------- start

let turn = 0;
async function route() {
  if (!office) return;
  const mine = ++turn;
  const [path, query] = location.hash.slice(1).split("?");
  if (path === "main") return; // the skip link
  const [name, ...rest] = path.split("/");
  const page = routes[name] && !hidden[officeType].includes(name) ? name : "day";
  if (page !== "matter") view = null;
  const parent = { matter: "matters", contact: "contacts" }[page] || page;
  for (const a of $("nav").querySelectorAll("a")) a.toggleAttribute("aria-current", false), a.dataset.page === parent && a.setAttribute("aria-current", "page");
  let out;
  try { out = await routes[page](rest, new URLSearchParams(query)); } catch (err) {
    if (!(err instanceof Problem)) console.error(err);
    out = [el("h1", { text: t("problem") }), el("p", { role: "alert", text: err instanceof Problem ? problemText(err) : t("error.failed") })];
  }
  if (mine !== turn) return; // the person has gone on
  const before = $("main").dataset.path;
  const same = before === path;
  $("main").replaceChildren(...out.flat(9).filter(Boolean));
  $("main").dataset.path = path;
  const h = $("main").querySelector("h1");
  document.title = `${h?.textContent || ""} · ${office.me.officeName}`;
  // Another tab of the same matter: the focus stays on the tab.
  const tab = page === "matter" && !same && before?.startsWith("matter/" + rest[0]) && $("main").querySelector(".tabs [aria-current]");
  if (tab) tab.focus({ preventScroll: true });
  else if (!same && h && document.activeElement !== $("q")) { h.tabIndex = -1; h.focus({ preventScroll: true }); scrollTo(0, 0); }
}

async function openOffice(id) {
  officeID = id;
  store("office", id);
  office = await get("");
  officeType = office.me.officeType;
  $("q").placeholder = t("searchAll");
  $("q").setAttribute("aria-label", t("searchAll"));
  $("office").textContent = office.me.officeName;
  $("search").hidden = $("nav").hidden = false;
  $("nav").replaceChildren(...Object.keys(pages).filter((p) => !hidden[officeType].includes(p)).map((p) => el("a", { href: "#" + p, text: t(p) })));
  [...$("nav").children].forEach((a) => { a.dataset.page = a.hash.slice(1); });
  await route();
}

async function start() {
  document.documentElement.lang = lang;
  words = await (await fetch("messages.json")).json();
  $("skip").textContent = t("skip");
  $("nav").setAttribute("aria-label", t("mainMenu"));
  $("q").setAttribute("aria-label", t("searchAll"));
  $("q").placeholder = t("searchAll");
  $("search").addEventListener("submit", (e) => { e.preventDefault(); if ($("q").value.trim().length > 1) go("search/" + encodeURIComponent($("q").value.trim())); });
  addEventListener("hashchange", route);
  const other = lang === "es" ? "en" : "es";
  const who = $("who");
  who.append(el("button", { type: "button", class: "button", lang: other, text: other === "es" ? "Español" : "English", onclick() { store("office-lang", other); params.delete("lang"); location.search = String(params); } }));
  let people = null;
  try { people = (await call("GET", "api/v1/auth/people")).people; } catch { /* only in development */ }
  let mine;
  try { mine = await call("GET", "api/v1/offices"); } catch (err) { if (err.code !== "signIn") $("main").replaceChildren(el("p", { role: "alert", text: problemText(err) })); return; }
  if (people) { // development: the visitor chooses a fictional person
    const s = el("select", { "aria-label": t("actAs"), onchange() { location.href = "api/v1/auth/signin?as=" + s.value; } });
    choices(s, people.map((p) => [p.userId, `${p.displayName} · ${optionName("role", p.role)} · ${p.office}`]), mine.userId, false);
    who.prepend(s);
  } else {
    who.append(button(t("signOut"), async () => { await call("POST", "api/v1/auth/signout"); location.reload(); }));
  }
  if (!people) watchSession(".", t, lang); // sample sessions do not end
  const last = store("office");
  if (!mine.offices.length) {
    // A supervised person has no office, only their own case.
    const { supervision } = await call("GET", "api/v1/supervision");
    if (supervision.length) { ownPage(supervision); return; }
    $("main").replaceChildren(el("h1", { text: t("noOffice") }), el("p", { text: t("noOfficeHelp") }), el("p", {}, t("yourAccount") + " ", el("code", { text: mine.userId })));
    return;
  }
  // One office: it is simply theirs. More: they may change between them.
  if (mine.offices.length > 1) {
    const s = el("select", { "aria-label": t("changeOffice"), onchange: () => { location.hash = "day"; openOffice(s.value).catch((err) => toast(problemText(err))); } });
    choices(s, mine.offices.map((o) => [o.officeId, o.officeName]), mine.offices.some((o) => o.officeId === last) ? last : mine.offices[0].officeId, false);
    who.prepend(s);
  }
  try { await openOffice(mine.offices.some((o) => o.officeId === last) ? last : mine.offices[0].officeId); } catch (err) { $("main").replaceChildren(el("p", { role: "alert", text: problemText(err) })); }
}
start();
