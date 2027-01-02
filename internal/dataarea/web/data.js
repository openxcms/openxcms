"use strict";

const api = "/data/api/v1/";
const lang = new URLSearchParams(location.search).get("lang") === "es" ? "es" : "en";
const $ = id => document.getElementById(id);
const main = $("main");
let messages, catalog, navigation;

function el(tag, text, className) {
  const n = document.createElement(tag);
  if (text != null) n.textContent = text;
  if (className) n.className = className;
  return n;
}
function button(text, run, id) {
  const b = el("button", text, "control");
  b.type = "button";
  if (id) b.id = id;
  b.onclick = run;
  return b;
}
function heading(title) {
  document.title = title + " · OPEN x CMS";
  const h = el("h1", title);
  h.tabIndex = -1;
  main.append(h);
  h.focus();
}
function option(value, label, selected) {
  const o = el("option", label);
  o.value = value;
  o.selected = !!selected;
  return o;
}
async function request(path, body, signal) {
  const options = {signal, cache: "no-store"};
  if (body) Object.assign(options, {method: "POST", headers: {"Content-Type": "application/json"}, body: JSON.stringify(body)});
  const response = await fetch(api + path, options);
  if (!response.ok) throw response.status;
  return response.json();
}
const loadCatalog = signal => request("data/catalog?lang=" + lang, null, signal);
const warehouse = id => catalog.warehouse.includes(id);

// A built-in report as last published, or as it was delivered.
function layout(item, standard = false) {
  const spec = catalog.reports[item.id], changed = !standard && catalog.originals.find(o => o.id === item.id);
  if (changed) return {...changed,name:item.label};
  return {canEdit:true, id: item.id, template: item.id, name: item.label, mode: "dashboard", revision: 0,
    figures: spec.stats.map(f => f.value), charts: (spec.charts || []).map(c => c.items),
    columns: spec.listing.columns.map(c => c.value), viewRoles: [], editRoles: []};
}
const builtIn = report => report.id === report.template;
function status(copy) {
  if (builtIn(copy)) return messages.modified;
  if (!copy.owner) return copy.canEdit ? messages.editor : messages.readOnly;
  return copy.viewRoles.length + copy.editRoles.length ? messages.mine + " · " + messages.shared : messages.private;
}
function svg(tag, attributes) {
  const n = document.createElementNS("http://www.w3.org/2000/svg", tag);
  for (const [key, value] of Object.entries(attributes)) n.setAttribute(key, value);
  return n;
}
function integrationTitle(id) {
  if (id === "@custom") return messages.standalone;
  return catalog.integrations.find(item => item.id === id)?.title || id;
}

function newDefinition(extract, signal, service, template = "", draftName = "", design = {}, page) {
  const item = catalog.items.find(i => i.id === template);
  const report = item ? layout(item,true) : {template,sql:design.sql,design:design.name ? design : undefined,name:"",columns:[],figures:[],charts:[],mode:"dashboard"};
  report.adminCreate = !service;
  report.page = page;
  report.chosen = design.chosen;
  if (page?.published?.source === template) report.sql = page.published.sql;
  if (extract) Object.assign(report,{integration:service || "@custom",mode:"listing",figures:[],charts:[]});
  return editor(report,catalog.reports[template] || {listing:{columns:[]},stats:[]},true,report.mode,signal,true,draftName);
}

function tile(report) {
  const spec = catalog.reports[report.template];
  const a = el("a", null, "tile");
  a.href = "#" + (report.integration && report.revision && !report.delivered ? "outgoing/" : "") + report.id;
  const description = report.about || (report.integration ? integrationTitle(report.integration) : spec.description);
  a.title = report.name + " · " + description;
  const label = el("span", null, "label");
  const icon = svg("svg", {class:"tile-icon", viewBox:"0 0 24 24", "aria-hidden":true});
  const chart = report.integration ? "M3 4h7v6H3z M14 14h7v6h-7z M6 10v7h8 M11 14l3 3-3 3" :
    warehouse(report.template) ? "M4 20V4M9 20V4M14 20V4M19 20v-6" :
    report.mode === "listing" ? "M3 4h18v16H3z M3 9h18M3 14h18M9 4v16" :
    spec.charts?.[0].type === "columns" ? "M3 19h18M5 14l5-6 4 3 6-8" : "M3 20h18M6 16v-5M12 16V4M18 16V8";
  icon.append(svg("path",{d:chart}));
  let note = description;
  if (report.revision) note = status(report) + " · " + (report.integration ? description : messages[report.mode]);
  label.append(el("strong", report.name), icon, el("small", note));
  a.append(label);
  return a;
}

function binder() {
  heading(messages.title);
  const bar = el("div", null, "actions");
  const search = el("label", null, "search");
  const input = el("input");
  input.id = "search";
  input.type = "search";
  input.placeholder = messages.search;
  input.setAttribute("aria-label", messages.search);
  search.append(input);
  const groups = el("div", null, "groups");
  const empty = el("p");
  empty.setAttribute("role","status");
  const sections = new Map();
  const delivered = catalog.copies.filter(c => c.delivered && c.schedule?.method === "binder");
  if (delivered.length) sections.set(messages.inbox,delivered.sort((a,b) => Date.parse(b.delivered)-Date.parse(a.delivered)));
  sections.set(messages.saved, catalog.copies.filter(c => !c.integration));
  for (const direction of ["outgoing","incoming"]) {
    sections.set(messages[direction],catalog.integrations.filter(s => s.directions.includes(direction)).map(service => ({
      id:direction+"/"+service.id, integration:service.id, name:service.title,
      about:lang === "es" && messages["about."+service.id] || service.summary
    })));
    if (direction === "outgoing") sections.get(messages.outgoing).push(...catalog.copies.filter(c => c.integration));
  }
  sections.set(messages.olap, []);
  for (const item of catalog.items) {
    const group = warehouse(item.id) ? messages.olap : item.group;
    if (!sections.has(group)) sections.set(group, []);
    sections.get(group).push(layout(item));
  }
  function filter() {
    groups.replaceChildren();
    const words = input.value.trim().toLowerCase().split(/\s+/);
    for (const [name, items] of sections) {
      const tiles = el("div", null, "tiles");
      for (const r of items) {
        const source = catalog.items.find(i => i.id === r.template);
        const text = [name,r.name,source?.label,source?.group,catalog.reports[r.template]?.description,
          r.integration ? integrationTitle(r.integration) : "",
          warehouse(r.template) ? "ClickHouse OLAP" : ""].join(" ").toLowerCase();
        if (words.every(w => text.includes(w))) tiles.append(tile(r));
      }
      if (!tiles.childElementCount) continue;
      const olap = name === messages.olap;
      const section = el("section", null, olap ? "frame warehouse" : "frame");
      const head = el("div", null, "frame-heading");
      head.append(el("h2", name));
      section.append(head,tiles);
      if (olap) section.append(el("p", messages.olapInfo, "muted"));
      section.dataset.group = name;
      groups.append(section);
    }
    refreshLayout();
    empty.textContent = groups.childElementCount ? "" : messages.empty;
  }
  input.oninput = filter;
  bar.append(search);
  bar.append(button(messages.newReport,() => location.hash="new-report","new-report"),
    button(messages.newIntegration,() => location.hash="new-integration","new-integration"));
  main.append(bar,groups,empty);
  const refreshLayout = binderLayout(groups, input, "openxcms-data-layout-" + lang, lang);
  filter();
}

function format(v, kind) {
  if (v == null || v === "") return "";
  if (kind === "number") return Number(v).toLocaleString(lang);
  if (kind === "percent") return Number(v).toLocaleString(lang,{style:"percent",maximumFractionDigits:1});
  if (["date","month","datetime"].includes(kind)) {
    const opts = {year:"numeric", month:"short", timeZone:catalog.zone};
    if (kind !== "month") opts.day = "numeric";
    if (kind === "datetime") Object.assign(opts, {hour:"numeric",minute:"2-digit"});
    if (/^\d{4}-\d\d(-\d\d)?$/.test(v)) opts.timeZone = "UTC";
    return new Date(v).toLocaleString(lang,opts);
  }
  return String(v);
}
function get(data, path) {
  return path.split(".").reduce((obj, key) => obj?.[key], data);
}
function bind(template, data) {
  return template.replace(/\{([^{}|]+)(?:\|([a-z]+))?\}/g, (_, path, kind) => format(get(data, path), kind));
}
function counts(message, data) {
  return message.replace("{shown}", format(data.shown,"number")).replace("{total}",format(data.total,"number"));
}
function dashboard(panel, report, spec, data) {
  const stats = el("div",null,"figures");
  for (const st of spec.stats) {
    if (!report.figures.includes(st.value)) continue;
    const card = el("div",st.label,"card");
    card.append(el("strong",bind(st.value,data) || "—"));
    if (st.hint) card.append(el("span",bind(st.hint,data),"muted"));
    stats.append(card);
  }
  const charts = el("div",null,"charts");
  for (const chart of spec.charts || []) {
    if (!report.charts.includes(chart.items)) continue;
    const card = el("section",null,"card");
    card.append(el("h2",chart.title));
    const points = get(data,chart.items) || [];
    if (!points.length) card.append(el("p",messages.none));
    const series = chart.series || [{value:chart.value}];
    const max = Math.max(1,...points.flatMap(p => series.map(s => p[s.value] || 0)));
    const plot = el("div",null,"plot");
    for (const p of points) {
      plot.append(el("div",bind(chart.label,p),"point"));
      series.forEach((s,i) => {
        const metric = el("div",null,"metric");
        const bar = svg("svg", {viewBox:"0 0 100 1",preserveAspectRatio:"none","aria-hidden":true});
        bar.append(svg("rect",{width:100*(p[s.value] || 0)/max,height:1,class:"bar-"+i}));
        const value = format(p[s.value], chart.format || "number") || "—";
        metric.append(bar,el("span",s.label ? s.label + " " + value : value));
        plot.append(metric);
      });
    }
    card.append(plot);
    charts.append(card);
  }
  panel.append(stats,charts);
}

function listing(panel, spec, columns, data) {
  panel.append(el("h2",spec.listing.title),el("p",counts(messages.count,data),"muted"));
  if (!data.rows.length) { panel.append(el("p",spec.listing.empty || messages.none)); return; }
  const wrap = el("div",null,"scroll");
  wrap.tabIndex = 0;
  wrap.setAttribute("role","region");
  wrap.setAttribute("aria-label",spec.listing.title);
  const table = el("table");
  const head = table.createTHead().insertRow();
  for (const col of columns) {
    const th = el("th",col.label);
    th.scope = "col";
    if (col.align === "end") th.className = "numeric";
    head.append(th);
  }
  const body = table.createTBody();
  for (const row of data.rows) {
    const tr = body.insertRow();
    for (const col of columns) {
      const cell = tr.insertCell();
      cell.textContent = bind(col.value,row);
      if (col.align === "end") cell.className = "numeric";
    }
  }
  wrap.append(table);
  panel.append(wrap);
}

function csvCell(value) {
  if (/^\s*[=+@-]/.test(value)) value = "'" + value;
  return '"' + value.replaceAll('"','""') + '"';
}
async function download(report, columns, notice, signal) {
  try {
    const fresh = await loadCatalog(signal);
    if (fresh.userId !== catalog.userId || (report.revision &&
        ![...fresh.copies,...fresh.originals].some(c => c.id === report.id && c.revision === report.revision))) {
      await route();
      return;
    }
    const spec = catalog.reports[report.template];
    const data = report.sql ? await runQuery(spec,report.sql,tableReader(spec,signal),signal) :
      await request("reports/" + report.template + "?rows=all",null,signal);
    if (report.sql) columns = data.columns;
    const grid = [columns.map(c => c.label),...data.rows.map(r => columns.map(c => bind(c.value,r)))];
    const csv = grid.map(row => row.map(csvCell).join(",")).join("\r\n");
    const a = el("a");
    a.href = URL.createObjectURL(new Blob(["\ufeff",csv],{type:"text/csv;charset=utf-8"}));
    a.download = report.name + ".csv";
    a.click();
    setTimeout(() => URL.revokeObjectURL(a.href), 1000);
    notice.textContent = [counts(messages.downloaded,data),...(data.notes || [])].join(" ");
  } catch { if (!signal.aborted) notice.textContent = messages.unavailable; }
}

// Other reports or integrations whose queries read the same tables, best
// first. The search runs when the list is opened, over the query as it then
// reads. A table few queries read says more than one they all read.
function similarTo(report, sql) {
  const {tables} = schemaModel(catalog.schema), all = new Set([...tables.values()].flatMap(t => t.columns));
  const reads = text => {
    const names = statement.names(text), known = [...names].filter(n => tables.has(n));
    for (const id in catalog.reports) if (readsListing(catalog.reports[id],text)) known.push(id);
    return {tables:known,columns:[...names].filter(n => all.has(n))};
  };
  const saved = catalog.copies.filter(c => !!c.integration === !!report.integration).map(c =>
    ({id:(c.integration ? "outgoing/" : "")+c.id,name:c.name,sql:c.sql || catalog.queries[c.template] || "SELECT * FROM "+c.template,self:c.id === report.id}));
  const built = report.integration ?
    catalog.integrations.filter(i => i.sql).map(i => ({id:"outgoing/"+i.id,name:i.title,sql:i.sql,self:!!report.page && i.id === report.integration})) :
    catalog.items.map(i => ({id:i.id,name:i.label,sql:layout(i).sql || catalog.queries[i.id] || "SELECT * FROM "+i.id,self:i.id === report.id}));
  const others = [...built,...saved].filter(o => !o.self).map(o => ({...o,...reads(o.sql)}));
  const mine = reads(sql);
  function overlap(key) {
    const uses = new Map();
    for (const q of [mine,...others]) for (const n of q[key]) uses.set(n,(uses.get(n) || 0)+1);
    const weight = list => list.reduce((sum,n) => sum+1/uses.get(n),0);
    return o => {
      const both = weight(mine[key].filter(n => o[key].includes(n)));
      return both && both/(weight(mine[key])+weight(o[key])-both);
    };
  }
  const table = overlap("tables"), column = overlap("columns");
  return others.map(o => ({...o,shared:o.tables.filter(n => mine.tables.includes(n)),score:.7*table(o)+.3*column(o)}))
    .filter(o => o.shared.length).sort((a,b) => b.score-a.score || a.name.localeCompare(b.name)).slice(0,8);
}
function similarDefinitions(report, sql) {
  const title = report.integration ? messages.similarIntegrations : messages.similarReports;
  const box = el("span",null,"similar"), list = el("select"), link = el("a",messages.openSimilar);
  list.id = "similar";
  list.setAttribute("aria-label",title);
  list.append(option("",title));
  link.target = "_blank";
  link.rel = "noopener";
  link.hidden = true;
  let searched;
  function fill() {
    const text = sql();
    if (text === searched) return;
    searched = text;
    const matches = similarTo(report,text);
    list.replaceChildren(option("",title),...matches.map(m => {
      const o = option(m.id,m.name+" · "+Math.max(1,Math.round(m.score*100))+"%");
      o.title = m.shared.join(", ");
      return o;
    }));
    if (!matches.length) {
      const none = option("",messages.noSimilar);
      none.disabled = true;
      list.append(none);
    }
    link.hidden = true;
  }
  list.addEventListener("pointerdown",fill);
  list.addEventListener("focus",fill);
  list.onchange = () => {
    link.hidden = !list.value;
    link.href = "#"+list.value;
    link.setAttribute("aria-label",messages.openSimilar+": "+list.selectedOptions[0].textContent);
  };
  box.append(list,link);
  return box;
}

let activeEditor;
function editor(report, spec, clone, mode, signal, fresh = false, draftName = "") {
  activeEditor?.abort();
  activeEditor = new AbortController();
  signal = AbortSignal.any([signal,activeEditor.signal]);
  const physical = !spec.id;
  // On an integration's page the editor fills the Definition tab.
  const page = report.page, host = page?.panel || main;
  host.replaceChildren();
  const extract = report.integration;
  if (!page) heading(report.adminCreate ? (extract ? messages.newIntegration : messages.newReport) : report.name);
  const form = el("form");
  const name = el("input");
  name.type = "text";
  name.id = "name";
  name.required = false;
  name.maxLength = 100;
  name.value = clone ? draftName : report.name;
  name.placeholder = report.name;
  const nameLabel = el("label",extract ? messages.queryName : messages.name,"text-field");
  nameLabel.append(name);
  form.className = "definition";
  const toolbar = el("div",null,"query-bar");
  const source = el("select");
  source.id = report.adminCreate ? "new-source" : "extract-source";
  source.append(option("",messages.pick,!report.template));
  for (const table of new Set(catalog.schema.columns.map(c=>c.relation_name))) {
    source.append(option(table,table,table===report.template));
  }
  for (const item of catalog.items) source.append(option(item.id,item.label,item.id === report.template));
  source.disabled = !fresh;
  // Choosing a source starts a new query, or opens a saved design.
  function choose(table,design = {}) {
    if (report.template && !confirm(messages.changeSource)) {
      source.value = report.template;
      return;
    }
    const choice = $("new-service")?.value;
    newDefinition(!!extract,navigation.signal,report.adminCreate ? undefined : extract,table,design.name ?? name.value,{...design,chosen:true},page);
    if (choice) $("new-service").value = choice;
    $(source.id).focus();
  }
  source.onchange = () => choose(source.value);
  const sourceLabel = el("label",messages.source);
  sourceLabel.append(source);
  toolbar.append(sourceLabel);
  if (fresh && report.adminCreate && extract) {
    const service = el("select");
    service.id = "new-service";
    service.append(option("@custom",messages.standalone));
    for (const item of catalog.integrations) service.append(option(item.id,item.title));
    const label = el("label",messages.service);
    label.append(service);
    toolbar.append(label);
  }
  function serviceID() {
    const id = $("new-service")?.value || extract;
    return !id || id==="@custom" ? "" : id;
  }
  if (fresh && !page) {
    const designs = el("select");
    designs.setAttribute("aria-label",messages.designs);
    designs.id = "saved-design";
    function fill() {
      designs.replaceChildren(option("",messages.designs));
      catalog.schema.designs.forEach((d,i) => {
        if (d.service === serviceID()) designs.append(option(String(i),d.name));
      });
      designs.hidden = designs.length===1;
    }
    designs.onchange = () => {
      const d = catalog.schema.designs[designs.value];
      if (d) choose(d.source,d);
    };
    toolbar.append(designs);
    toolbar.querySelector("#new-service")?.addEventListener("change",fill);
    fill();
  }
  toolbar.append(similarDefinitions(report,() => query.text));
  const configure = button(messages.build,() => {
    settings.hidden = !settings.hidden;
    configure.setAttribute("aria-expanded",String(!settings.hidden));
  },"build");
  const settings = el("div",null,"settings");
  settings.hidden = true;
  configure.setAttribute("aria-expanded","false");
  configure.disabled = !report.template;
  if (!page?.publish) toolbar.append(configure);
  form.append(toolbar);
  // Publishing a built-in report changes it for everyone, under its own name.
  const original = !clone && builtIn(report);
  if (!original) settings.append(nameLabel,el("p",messages.noPersonal,"muted"));
  settings.append(el("p",extract ? messages.extractQueryHelp : messages.queryHelp,"muted"));
  const initial = el("select");
  if (!extract && !physical) {
    initial.id = "mode";
    for (const key of ["dashboard","listing"]) initial.append(option(key,messages[key],key === mode));
    const viewLabel = el("label",messages.mode,"text-field");
    viewLabel.append(initial);
    settings.append(viewLabel);
  }
  const fields = el("div",null,"fields");
  for (const [key,choices] of [["figures",spec.stats],["charts",spec.charts || []],["columns",spec.listing.columns]]) {
    if (extract && key !== "columns") continue;
    const group = el("fieldset");
    group.append(el("legend",messages[key]));
    for (const choice of choices) {
      const label = el("label");
      const input = el("input");
      input.type = "checkbox";
      input.name = key;
      input.value = choice.items || choice.value;
      input.checked = report[key].includes(input.value);
      label.append(input,choice.title || choice.label);
      group.append(label);
    }
    if (key==="columns") group.hidden = true;
    fields.append(group);
  }
  settings.append(fields);
  form.append(settings);
  // The first ticked column, or SQL that reads another table, sets the source.
  // A clone's unsaved work never turns up in the report it was cloned from.
  if (clone && !fresh) report = {...report,draft:"clone/"+report.id};
  const query = queryEditor(form,report,spec,signal,table => {
    if (!physical) return;
    report.template = source.value = table;
    submit.disabled = configure.disabled = false;
  });
  // An integration has something to publish once it differs from what is
  // saved. A new one differs as soon as it has a source.
  const settled = () => JSON.stringify([report.template,query.text,[...query.links],
    [...settings.querySelectorAll("input,select")].map(i => i.type === "checkbox" ? i.checked : i.value)]);
  let clean;
  function changed() {
    if (page?.publish) return !!report.template && (report.template !== page.published?.source || query.text !== page.published?.sql);
    return clean === undefined ? !!report.template : settled() !== clean;
  }
  if (page?.publish) page.changed = changed;
  function relabel() {
    if (!extract) return;
    submit.textContent = changed() ? messages.publish : messages.saveOnly;
    if (page) submit.disabled = !changed();
  }
  const permissions = new Map();
  if (!physical && (clone || report.owner)) {
    const access = el("fieldset");
    access.id = "access";
    access.append(el("legend",messages.access),el("p",messages.accessInfo,"muted"));
    for (const [role,title] of Object.entries(catalog.roles)) {
      const label = el("label",title);
      const select = el("select");
      select.id = "role-" + role;
      select.append(option("",messages.noAccess),option("view",messages.view,!clone && report.viewRoles.includes(role)),
        option("edit",messages.editor,!clone && report.editRoles.includes(role)));
      permissions.set(role,select);
      label.append(select);
      access.append(label);
    }
    settings.append(access);
  }
  const schedule = physical ? null : scheduleEditor(settings,report,clone);
  const error = el("p",null,"error");
  error.setAttribute("role","alert");
  const notice = el("p",null,"muted");
  notice.setAttribute("role","status");
  const actions = el("div",null,"actions");
  const submitLabel = physical ? messages.save : extract ? messages.saveExtract : report.adminCreate ? messages.saveReport : clone ? messages.create : messages.publishReport;
  const submit = el("button",submitLabel,"control primary");
  submit.type = "submit";
  submit.id = "save";
  actions.append(submit,button(messages.cancel,() => {
    if (page) page.reset();
    else if (report.adminCreate || (extract && !report.revision)) location.hash = "";
    else route();
  },"cancel"));
  submit.disabled = !report.template;
  toolbar.append(actions);
  toolbar.after(error,notice);
  host.append(form);
  if (!page) { if (fresh) source.focus(); else configure.focus(); }
  query.start();
  if (!fresh) clean = settled();
  if (!report.chosen) request("data/drafts?"+new URLSearchParams({key:query.draftKey}),null,signal).then(body => {
    if (!body || changed()) return;
    // A new definition's draft also knows which source it began from.
    if (fresh && body.template && body.template !== report.template) {
      if (![...source.options].some(o => o.value === body.template)) return;
      newDefinition(!!extract,navigation.signal,report.adminCreate ? undefined : extract,body.template,"",{chosen:true},page).restore(body);
    } else query.restore(body);
  }).catch(() => {}); // no draft to bring back
  for (const type of ["input","change","edited","click"]) form.addEventListener(type,relabel);
  relabel();
  let last, requestId;
  form.onsubmit = async event => {
    event.preventDefault();
    if (!report.template || submit.disabled) return;
    if (page?.publish) {
      const body = {source:report.template,sql:query.text};
      submit.disabled = true;
      error.textContent = "";
      try {
        if (!await query.check() || body.sql !== query.text) error.textContent = messages.queryError;
        else {
          notice.textContent = await page.publish(body,error);
          if (page.published?.sql === body.sql) await query.clearDraft();
        }
      } catch { if (!signal.aborted) error.textContent = messages.failed; }
      relabel();
      return;
    }
    if (!name.value.trim()) {
      if (settings.hidden) configure.click();
      name.focus();
      return;
    }
    if (physical) {
      const service = serviceID();
      const old = report.design;
      const design = {source:report.template,service,name:name.value.trim(),sql:query.text,
        revision:old?.name===name.value.trim() && old.service===service ? old.revision : 0};
      submit.disabled = true;
      try {
        if (!await query.check() || design.sql!==query.text) { error.textContent = messages.queryError; return; }
        await request("data/designs",design,signal);
        await query.clearDraft();
        location.hash = "";
      } catch (status) {
        error.textContent = status===409 ? messages.conflict : messages.failed;
      } finally { submit.disabled = false; }
      return;
    }
    const data = new FormData(form), text = query.text;
    const body = {schedule:schedule(),adminCreate:report.adminCreate,integration:$("new-service")?.value || extract,sql:text,backlinks:[...query.links],name:name.value.trim(),mode:extract ? "listing" : initial.value,revision:report.revision,
      figures:data.getAll("figures"),charts:data.getAll("charts"),columns:data.getAll("columns"),
      viewRoles:report.viewRoles,editRoles:report.editRoles};
    // The standard query is kept by not storing one.
    if (original && body.sql === catalog.queries[report.template]) body.sql = "";
    // A query of expressions alone keeps every listing column in its layout.
    if (body.sql.trim() && !body.columns.length) body.columns = spec.listing.columns.map(c => c.value);
    if (!body.name || (clone && body.name === report.name)) {
      error.textContent = messages.newName;
      name.focus();
      return;
    }
    if ((!extract && !(body.figures.length + body.charts.length)) || !body.columns.length) {
      error.textContent = extract ? messages.selectColumn : messages.choose;
      return;
    }
    if (permissions.size) {
      body.viewRoles = [];
      body.editRoles = [];
      for (const [role,sel] of permissions) if (sel.value) body[sel.value + "Roles"].push(role);
    }
    const content = JSON.stringify(body);
    if (content !== last) requestId = crypto.randomUUID();
    last = content;
    submit.disabled = true;
    if (!await query.check() || query.text !== text) {
      submit.disabled = false;
      error.textContent = messages.queryError;
      return;
    }
    try {
      const saved = await request("data/" + report.id + (clone ? "/clone" : ""), {...body,requestId},signal);
      await query.clearDraft();
      if (page) await page.saved();
      else if (clone) location.hash = saved.id;
      else await route();
    } catch (status) {
      error.textContent = status === 409 ? messages.conflict : status === 400 ? messages.invalid : messages.failed;
      submit.disabled = false;
    }
  };
  return query;
}

async function detail(report, signal) {
  const spec = catalog.reports[report.template];
  const back = el("a","← " + messages.back);
  back.href = "#";
  main.append(back);
  heading(report.name);
  if (report.integration) {
    const service = el(report.integration==="@custom" ? "span" : "a",integrationTitle(report.integration));
    service.href = "#" + (report.integration==="@custom" ? "" : "outgoing/" + report.integration);
    main.append(service);
  }
  main.append(el("p",spec.description));
  if (report.revision) {
    const title = catalog.items.find(i => i.id === report.template).label;
    main.append(el("p",[...(builtIn(report) ? [] : [title]),status(report),messages.rev + " " + report.revision].join(" · "),"muted"));
  }
  if (report.schedule) {
    const info = [messages[report.schedule.method],messages[report.schedule.frequency]];
    for (const key of ["lastSent","nextRun","retryAt"]) {
      if (report[key]) info.push(messages[key]+" "+format(report[key],"datetime"));
    }
    main.append(el("p",info.join(" · "),"muted"));
  }
  const data = await request("reports/" + report.template,null,signal);
  let result = data;
  if (report.sql) {
    try {
      result = await runQuery(spec,report.sql,tableReader(spec,signal),signal);
      result.rows = result.rows.slice(0,100);
      result.shown = result.rows.length;
    } catch { result = null; }
  }
  if (signal.aborted) return;
  const meta = [messages.asOf + " " + format(data.asOf,"datetime")];
  if (data.engine) meta.push(messages.engine + " · " + (data.engine === "clickhouse" ? "ClickHouse" : "PostgreSQL"));
  if (data.mappingVersion) meta.push(data.mappingVersion);
  const panel = el("div");
  const toolbar = el("div",null,"actions");
  const notice = el("p");
  notice.setAttribute("role","status");
  const columns = spec.listing.columns.filter(c => report.columns.includes(c.value));
  let mode = report.mode;
  function show(next) {
    mode = next;
    for (const b of toolbar.querySelectorAll("[data-mode]")) b.setAttribute("aria-pressed",b.dataset.mode === mode);
    panel.replaceChildren();
    if (mode === "dashboard") dashboard(panel,report,spec,data);
    else if (result) {
      listing(panel,spec,result.columns || columns,result);
      if (result.notes) panel.append(...queryNotes(result));
    }
    else panel.append(el("p",messages.queryError,"error"));
  }
  for (const value of report.integration ? ["listing"] : ["dashboard","listing"]) {
    const b = button(messages[value],() => show(value));
    b.dataset.mode = value;
    toolbar.append(b);
  }
  toolbar.append(button(messages.download,() => download(report,columns,notice,signal),"download"));
  toolbar.append(button(messages.clone,() => editor(report,spec,true,mode,signal),"clone"));
  if (report.canEdit) toolbar.append(button(messages.modify,() => {
    editor(report,spec,false,report.mode,signal);
    $("sqlstmt").focus();
  },"query"));
  if (report.canEdit && !builtIn(report)) toolbar.append(button(messages.edit,() => editor(report,spec,false,report.mode,signal),"edit"));
  main.append(el("p",meta.join(" · "),"muted"),toolbar,notice,panel);
  show(mode);
}

async function route(again) {
  const at = integrationAddress(location.hash.slice(1));
  if (again !== true && at && integrationOpen?.key === at.key && integrationOpen.root.isConnected) return integrationOpen.show(at.tab);
  integrationOpen = null;
  navigation?.abort();
  navigation = new AbortController();
  const signal = navigation.signal;
  main.replaceChildren(el("p",messages.loading));
  $("error").textContent = "";
  try {
    const [current,schema] = await Promise.all([loadCatalog(signal),request("data/schema",null,signal)]);
    current.schema = schema;
    if (signal.aborted) return;
    catalog = current;
    for (const service of catalog.integrations) {
      service.title = messages["service." + service.id] || service.title;
    }
    $("user").textContent = catalog.userName + " · " + catalog.userTitle;
    main.replaceChildren();
    const id = location.hash.slice(1);
    if (!id) return binder();
    if (["new-report","new-integration"].includes(id)) return newDefinition(id==="new-integration",signal);
    if (at) return await integrationPage(at,signal);
    const item = catalog.items.find(i => i.id === id);
    const report = item ? layout(item) : catalog.copies.find(c => c.id === id);
    if (!report) throw 404;
    await detail(report,signal);
  } catch (status) {
    if (signal.aborted) return;
    main.replaceChildren();
    heading(messages.title);
    if (status === 401 || status === 403) {
      $("user").textContent = "";
      main.append(el("p",messages.forbidden));
    } else {
      const back = el("a",messages.back);
      back.href = "#";
      main.append(back);
      $("error").textContent = messages.unavailable;
    }
  }
}

async function start() {
  document.documentElement.lang = lang;
  messages = (await (await fetch("messages.json")).json())[lang];
  $("language").textContent = messages.language;
  $("language").onclick = () => { location.search = "?lang=" + (lang === "en" ? "es" : "en"); };
  const theme = $("theme"), dark = () => document.documentElement.dataset.theme !== "light";
  const name = () => { theme.textContent = dark() ? messages.lightTheme : messages.darkTheme; };
  theme.onclick = () => setTheme(dark() ? "light" : "dark");
  document.addEventListener("openxcms:theme",name);
  name();
  $("areas").setAttribute("aria-label",messages.areas);
  $("area-data").textContent = messages.brand;
  $("area-docs").textContent = messages.docs;
  if (lang === "es") $("area-data").href += "?lang=es";
  window.addEventListener("hashchange",route);
  await route();
}
start().catch(() => { $("error").textContent = messages?.unavailable || "OPEN x CMS"; });
