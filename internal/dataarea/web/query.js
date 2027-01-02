"use strict";
function fieldName(col) {
  return col.value.slice(1,-1).split("|")[0];
}

// Runs SQL in a disposable worker over rows this viewer already holds.
// tables lists each table with its fields, key columns and rows.
function runSQL(tables, sql, asOf, signal) {
  return new Promise((resolve,reject) => {
    signal.throwIfAborted();
    const worker = new Worker("query-worker.js");
    const stop = () => finish(null);
    const timer = setTimeout(stop,10000);
    function finish(result) {
      signal.removeEventListener("abort",stop);
      clearTimeout(timer);
      worker.terminate();
      if (result?.names) resolve(result); else reject(Object.assign(Error(messages.queryError),{detail:result?.error || ""}));
    }
    signal.addEventListener("abort",stop);
    worker.onerror = stop;
    worker.onmessage = event => finish(event.data);
    worker.postMessage({tables,sql,asOf,zone:catalog.zone});
  });
}
// The listing the workspace computes for a report, as one more table. Only a
// query that names it reads it: one saved before reports had queries over the
// database, or a report whose records are in no table. Rows about a case link
// to court_case, so columns of the database can be added there too.
function listingTable(spec) {
  const columns = spec.listing.columns.map(fieldName), edges = [];
  if (spec.listing.columns.some(c => c.open)) {
    columns.push("caseId");
    edges.push({to:"court_case",reverse:false,pairs:[{relation_name:spec.id,column_name:"caseId",target_table:"court_case",target_column:"case_id"}]});
  }
  return {columns,edges};
}
function readsListing(spec, sql) {
  return !!spec.id && !!statement.tokens(sql)?.some((t,i,l) => ["FROM","JOIN"].includes(l[i-1]?.word) && statement.unquote(t.text) === spec.id &&
    !l.some((n,j) => statement.unquote(n.text) === spec.id && l[j+1]?.word === "AS" && l[j+2]?.text === "("));
}
// Reads the tables a query names, each once per reader. The API gives only
// the rows this viewer may read, and the court's present time.
function tableReader(spec, signal) {
  const {tables} = schemaModel(catalog.schema), held = new Map();
  let asOf;
  return async sql => {
    const named = new Set([...statement.names(sql)].map(n => n.toLowerCase()));
    const wanted = [...tables.keys()].filter(name => named.has(name.toLowerCase()));
    const missing = wanted.filter(name => !held.has(name));
    if (missing.length) {
      const answer = await request("table-rows?"+new URLSearchParams(missing.map(name => ["table",name])),null,signal);
      asOf = answer.asOf;
      for (const name of missing) {
        const {columns,edges} = tables.get(name);
        const keys = new Set(edges.map(e => e.pairs[0][e.reverse ? "target_column" : "column_name"]));
        held.set(name,{name,columns,keys:[...keys],...answer.tables[name]});
      }
    }
    // Loading takes most of a run, so load only the columns the query names.
    const used = {has:column => named.has(column.toLowerCase())}, star = /(SELECT|DISTINCT|[.,])\s*\*/i.test(sql), notes = [];
    const read = wanted.map(name => {
      const {columns,keys,rows} = held.get(name), fields = columns.filter(c => star || used.has(c));
      return {name,rows,fields:fields.length ? fields : columns.slice(0,1),keys:keys.filter(k => fields.includes(k))};
    });
    if (readsListing(spec,sql)) {
      if (!held.has(spec.id)) held.set(spec.id,await request("reports/"+spec.id+"?rows=all",null,signal));
      const data = held.get(spec.id);
      asOf ??= data.asOf;
      read.push({name:spec.id,fields:listingTable(spec).columns,rows:data.rows});
      // A report sends at most 10,000 rows, so a count over them can fall short.
      if (data.total > data.rows.length) notes.push(counts(messages.partial,{shown:data.rows.length,total:data.total}));
    }
    if (wanted.length) notes.push(messages.openRows);
    for (const name of wanted) {
      const t = held.get(name);
      if (!t.allowed) notes.push(messages.tableDenied.replace("{table}",name));
      else if (t.truncated) notes.push(messages.tableTruncated.replace("{table}",name));
      // Say what is missing only to a query that asks for it.
      const asked = t.withheld.filter(column => star || used.has(column));
      if (t.allowed && asked.length) notes.push(messages.tableWithheld.replace("{table}",name).replace("{columns}",asked.join(", ")));
    }
    return {read,notes,asOf:asOf || new Date().toISOString()};
  };
}
// Runs a query and gives a result column that carries the name of one of the
// report's own columns that column's label and format.
async function runQuery(spec, sql, read, signal) {
  const source = await read(sql);
  const result = await runSQL(source.read,sql,source.asOf,signal);
  const own = result.names.map(name => spec.listing.columns.find(c => fieldName(c) === name));
  const columns = result.names.map((name,i) => ({label:own[i]?.label ?? name, align:own[i]?.align, value:"{" + i + "}"}));
  const rows = result.values.map(row => row.map((value,i) => {
    if (own[i] && value != null) {
      const kind = own[i].value.match(/\|([a-z]+)}/)?.[1];
      if (typeof value === "number" && ["number","percent"].includes(kind)) return format(value,kind);
      if (["month","date","datetime"].includes(kind) && typeof value === "string" && Number.isFinite(Date.parse(value))) return format(value,kind);
    }
    return String(value ?? "");
  }));
  return {columns,rows,names:result.names,values:result.values,total:rows.length,shown:rows.length,notes:source.notes};
}

// Whether SQLite accepts a query over the schema's tables, without their rows.
function prepareSQL(spec, sql) {
  const {tables} = schemaModel(catalog.schema), names = new Set([...statement.names(sql)].map(n => n.toLowerCase()));
  const shapes = [...tables].filter(([name]) => names.has(name.toLowerCase())).map(([name,t]) => ({name,fields:t.columns,rows:[]}));
  if (readsListing(spec,sql)) shapes.push({name:spec.id,fields:listingTable(spec).columns,rows:[]});
  return runSQL(shapes,sql,new Date().toISOString(),new AbortController().signal);
}

// Every query that can be opened beside the one being edited.
function savedQueries(spec) {
  const list = [
    ...catalog.items.map(i => ({name:i.label,about:catalog.reports[i.id].description,sql:layout(i).sql || catalog.queries[i.id]})),
    ...catalog.integrations.map(i => ({name:i.title,about:i.summary,sql:i.sql})),
    ...catalog.copies.map(c => ({name:c.name,about:status(c),sql:c.sql})),
    ...catalog.schema.designs.map(d => ({name:d.name,about:messages.designs,sql:d.sql})),
  ];
  // One that reads another report's listing has no rows here.
  return list.filter(q => q.sql && !Object.values(catalog.reports).some(other => other.id !== spec.id && readsListing(other,q.sql)));
}

// Keeps unsaved queries as this user's private draft of one definition. A
// typed edit waits for four idle seconds, any other is kept at once. SQL that
// SQLite does not accept leaves the last good draft in place.
function queryDraft(key, model, spec, snapshot, say, signal) {
  let timer, typing = false, composing = false, stopped = !key, held = "null", writing = Promise.resolve();
  let started = model.root.text;
  const all = () => snapshot(model.tabs.map(t => ({name:t.name,sql:t.kept ?? ""})));
  model.root.kept = started;
  function edited(typed) {
    if (stopped) return;
    clearTimeout(timer);
    timer = 0;
    typing ||= typed;
    if (typing) say("");
    if (!composing) timer = setTimeout(keep,typing ? 4000 : 0);
  }
  async function keep() {
    clearTimeout(timer);
    timer = 0;
    typing = false;
    const tab = model.tab, text = tab.text;
    if (text !== (tab.kept ?? "")) {
      if (!text.trim() && tab.kept) return say(messages.draftEmpty);
      try { if (text.trim()) await prepareSQL(spec,text); }
      catch (e) { return say(messages.draftInvalid+(e.detail ? " "+e.detail : "")); }
      if (stopped) return;
      tab.kept = text;
    }
    write(model.tabs.length === 1 && model.root.kept === started ? null : all());
  }
  function write(body) {
    const next = JSON.stringify(body);
    if (next === held) return;
    held = next;
    writing = writing.then(() => request("data/drafts",{key,body}))
      .then(() => { if (!signal.aborted && !timer) say(body ? messages.draftSaved : ""); })
      .catch(() => { held = ""; if (!signal.aborted) say(messages.draftFailed); });
    return writing;
  }
  signal.addEventListener("abort",() => { if (timer) keep(); },{once:true});
  return {edited,
    composing(on) { composing = on; if (on) clearTimeout(timer); else edited(true); },
    restored(body) { held = JSON.stringify(body); for (const t of model.tabs) t.kept = t.text; },
    // The saved definition needs no draft. Other open queries keep theirs.
    async saved() {
      clearTimeout(timer);
      timer = 0;
      typing = false;
      started = model.root.kept = model.root.text;
      await write(model.tabs.length === 1 ? null : all());
    },
    async clear() {
      clearTimeout(timer);
      timer = 0;
      stopped = true;
      await write(null);
    }};
}

function queryNotes(result) {
  return result.notes.map(note => el("p",note,"muted"));
}

function queryEditor(form, report, spec, signal, sourceChanged) {
  const section = el("div",null,"query");
  const names = spec.listing.columns.map(fieldName);
  const schema = catalog.schema;
  const {tables:physical,metadata} = schemaModel(schema);
  const start = report.sql || catalog.queries[report.template] || (names.length ? "SELECT "+names.join(", ")+"\nFROM "+report.template+";" : "");
  let tables = physical;
  if (readsListing(spec,start)) {
    const own = listingTable(spec);
    tables = new Map([[spec.id,own],...physical]);
    metadata[spec.id] = {Object:"Table",Name:spec.id,Description:spec.description,"Default Join Type":"LEFT OUTER JOIN"};
    own.columns.forEach((name,i) => {
      metadata[spec.id+"."+name] = {Object:"Column",Name:name,Table:spec.id,Description:spec.listing.columns[i]?.label || "",
        Links:own.edges.flatMap(e => e.pairs).filter(p => p.column_name === name).map(p => p.target_table+"."+p.target_column),Alias:""};
    });
  }
  const title = report.page?.title || report.name || messages.query;
  const model = queryModel(tables,statement.parse(start)?.core?.from?.table || report.template,start,changed);
  model.root.name = title;
  const sql = el("textarea");
  sql.id = "sqlstmt";
  sql.spellcheck = false;
  sql.maxLength = 8192;
  sql.setAttribute("aria-label",messages.sql);
  sql.value = start;
  const tree = el("div",null,"field-tree");
  tree.id = "selection-area";
  const info = el("div",null,"source-info");
  const preview = el("div");
  preview.setAttribute("aria-live","polite");
  const views = el("div",null,"query-views");
  const top = el("div",null,"query-head"), queries = el("div",null,"query-tabs query-list");
  queries.setAttribute("role","group");
  queries.setAttribute("aria-label",messages.openQueries);
  const draftStatus = el("span",null,"draft-status");
  draftStatus.id = "draft-status";
  draftStatus.setAttribute("role","status");
  top.append(queries,draftStatus,querySearch(),button(messages.tour,() => queryTour(section,signal),"tour"));
  const criteria = el("div",null,"criteria");
  const where = svg("svg",{id:"where",width:"100%",height:"100%"});
  where.append(svg("g",{id:"grid-content"}));
  const grouping = el("div",null,"grouping-panel");
  grouping.id = "grouping";
  const order = el("div",null,"ordering");
  order.tabIndex = 0;
  criteria.tabIndex = 0;
  preview.tabIndex = 0;
  const orderSVG = svg("svg",{id:"orderby",width:"100%",height:"100%"});
  order.append(el("h2",messages.sorting),orderSVG);
  let version = 0;
  function tabs(parent,choices,initial) {
    const strip = el("div",null,"query-tabs");
    parent.append(strip);
    for (const [id,panel] of choices) {
      const tab = button(messages[id],() => {
        show(id);
        if (id==="sql") sql.focus();
        if (id==="data") test();
        if (id==="filters") grid.redraw();
      },"tab-"+id);
      strip.append(tab);
      parent.append(panel);
    }
    function show(active) {
      choices.forEach(([id,panel],i) => {
        panel.hidden = active !== id;
        strip.children[i].setAttribute("aria-pressed",String(!panel.hidden));
      });
    }
    show(initial);
    return show;
  }
  const show = tabs(views,[["data",preview],["sql",sql]],report.sql && (!report.design || report.design.revision) ? "sql" : "data");
  tabs(criteria,[["filters",where],["grouping",grouping]],"filters");
  section.append(top,tree,views,info,criteria,order);
  form.append(section);
  const selection = selectionTree(tree,info,model,metadata,{
    source: setSource,
    refuse(message = messages.queryError) {
      show("data");
      version++;
      preview.textContent = message;
    },
    schema,
    id: report.revision || !report.adminCreate ? report.id || report.integration : "",
    renamed() { drawQueries(); draft.edited(true); },
    active: () => grid.sync(),
    open: () => showQuery()
  },signal);
  let fromGrid = false;
  const grid = queryGrid({
    key: () => model.doc.id+"."+model.active,
    shownAll: () => selection.shownAll(),
    field: model.field,
    type(alias, name) {
      const ref = model.refs(model.core(model.active)).find(r => r.alias === alias);
      return metadata[ref?.table+"."+name]?.DataType || "";
    },
    // The values a column holds, in the rows this viewer may read.
    async values(alias, name) {
      const ref = model.refs(model.core(model.active)).find(r => r.alias === alias);
      if (!tables.has(ref?.table)) return null;
      try {
        const source = await read("SELECT "+statement.quote(name)+" FROM "+statement.quote(ref.table));
        return source.read[0].rows.map(row => typeof row[name] === "boolean" ? Number(row[name]) : row[name] && typeof row[name] === "object" ? JSON.stringify(row[name]) : row[name]);
      } catch { return null; }
    },
    core: () => model.core(model.active),
    columns: alias => model.columns(model.active,alias),
    order: () => model.order(),
    write(core, order) {
      fromGrid = true;
      try { model.write(model.active,core,order); } finally { fromGrid = false; }
    }
  },signal,() => {});
  // Open queries, each with its own tree, criteria and sort. The definition is
  // the first. A scalar subquery opens beside the query it feeds.
  function showQuery() {
    sql.value = model.text;
    drawQueries();
    selection.follow(true);
    grid.sync();
    refresh();
  }
  function goTo(doc) {
    model.show(doc);
    showQuery();
    selection.showTab();
  }
  function drawQueries() {
    const focused = queries.contains(document.activeElement);
    queries.replaceChildren();
    for (const t of model.tabs) {
      const chain = [t];
      if (t === model.tab) for (let d = model.doc, at = chain.length; d.link; d = d.link.doc) chain.splice(at,0,d);
      for (const d of chain) {
        const tab = button(d.link ? d.link.node.as || messages.subquery : d.name,() => goTo(d));
        if (d.link) tab.prepend("⊂ ");
        tab.setAttribute("aria-pressed",String(d === model.doc));
        queries.append(tab);
        if (d !== model.doc || d === model.root) continue;
        const close = button("×",() => {
          if (d.link) model.show(d.link.doc); else model.close(t);
          showQuery();
          draft.edited(false);
          if (d.link) tree.querySelector("#create-subquery").focus(); else queries.querySelector("[aria-pressed=true]").focus();
        },"close-query");
        close.setAttribute("aria-label",(d.link ? messages.closeQuery : messages.closeTab)+": "+tab.textContent);
        queries.append(close);
      }
    }
    const add = button("+",() => {
      openTab();
      show("data");
      tree.querySelector("#treeSearch").focus();
    },"new-query");
    add.title = messages.newQuery;
    add.setAttribute("aria-label",messages.newQuery);
    queries.append(add);
    if (focused && !queries.contains(document.activeElement)) queries.querySelector("[aria-pressed=true]")?.focus();
  }
  function openTab(name, text = "") {
    const taken = new Set(model.tabs.map(t => t.name));
    if (!name) for (let i = 2; !name || taken.has(name); i++) name = messages.query+" "+i;
    model.open(name,text);
    showQuery();
    selection.showTab();
    draft.edited(false);
  }
  // Finds a saved query by name, description or SQL and opens it in a tab.
  function querySearch() {
    const box = el("div",null,"query-search"), input = el("input"), list = el("div");
    input.type = "search";
    input.id = "query-search";
    input.placeholder = messages.findQuery;
    input.setAttribute("aria-label",messages.findQuery);
    list.id = "query-search-results";
    list.hidden = true;
    function search() {
      const term = input.value.trim().toLowerCase();
      const found = savedQueries(spec).filter(q => [q.name,q.about,q.sql].join(" ").toLowerCase().includes(term));
      list.replaceChildren(...found.map(q => {
        const row = button("",() => { list.hidden = true; input.value = ""; openTab(q.name,q.sql); });
        row.append(el("strong",q.name),el("small",q.about));
        return row;
      }));
      if (!found.length) list.append(el("p",messages.noQueries));
      list.hidden = false;
    }
    input.oninput = input.onclick = search;
    box.onkeydown = e => {
      const items = [...list.querySelectorAll("button")], at = items.indexOf(document.activeElement);
      if (e.key === "Escape" && !list.hidden) { list.hidden = true; input.focus(); }
      else if (e.key === "ArrowDown") { if (list.hidden) search(); (items[at+1] || list.querySelector("button"))?.focus(); }
      else if (e.key === "ArrowUp" && at >= 0) (items[at-1] || input).focus();
      else if (e.key !== "Enter" || e.target !== input) return;
      e.preventDefault();
    };
    document.addEventListener("click",e => { if (!box.contains(e.target)) list.hidden = true; },{signal});
    box.append(input,list);
    return box;
  }
  const draftKey = report.draft || (report.page?.publish ? report.page.key : report.adminCreate ? report.integration ? "new-integration" : "new-report" : report.id);
  const draft = queryDraft(draftKey,model,spec,queries => ({base:report.revision || report.page?.revision || 0,template:report.template,active:model.tabs.indexOf(model.tab),queries}),
    text => { draftStatus.textContent = text; draftStatus.title = text; },signal);
  // Brings back queries that were not saved. When someone else saved the
  // definition meanwhile, its draft opens beside the new version.
  function restore(body) {
    const [own,...others] = body.queries, moved = body.base !== (report.revision || report.page?.revision || 0);
    for (const q of others) model.open(q.name,q.sql).name = q.name;
    if (moved && own.sql !== start) model.open(title+" · "+messages.draft,own.sql);
    model.show(moved ? model.tabs.at(-1) : model.tabs[body.active] || model.root);
    if (!moved) {
      const at = model.doc;
      model.show(model.root);
      if (own.sql && own.sql !== start) model.type(own.sql);
      model.show(at);
    }
    draft.restored(body);
    showQuery();
    draftStatus.textContent = "";
    draftStatus.append(messages.draftRestored+" ",button(messages.discard,async () => { await draft.clear(); route(true); },"discard-draft"));
  }
  drawQueries();
  const links = new Set(report.backlinks || []);
  if (spec.id) {
    const related = el("select"), field = el("select");
    related.setAttribute("aria-label",messages.related);
    field.setAttribute("aria-label",messages.field);
    for (const name of names) field.append(option(name,name));
    for (const item of catalog.items) {
      if (item.id === report.template) continue;
      for (const col of catalog.reports[item.id].listing.columns) {
        related.append(option(item.id+"."+fieldName(col),item.label+" · "+col.label));
      }
    }
    const list = el("ul");
    function drawLinks() {
      list.replaceChildren();
      for (const link of links) {
        const [source,target] = link.split("=");
        const anchor = el("a",target);
        anchor.href = "#" + target.split(".")[0];
        anchor.target = "_blank";
        anchor.rel = "noopener";
        const li = el("li",source + " ← ");
        li.append(anchor);
        li.append(button(messages.remove,() => { links.delete(link); drawLinks(); }));
        list.append(li);
      }
    }
    drawLinks();
    const backlinks = el("details");
    backlinks.append(el("summary",messages.links),el("p",messages.linkHelp),field,related,button(messages.addLink,() => {
      links.add(field.value+"="+related.value);
      drawLinks();
    },"add-link"),list);
    form.querySelector(".settings").append(backlinks);
  }
  function setSource(table) {
    model.source = table;
    if (model.doc === model.root) sourceChanged(table);
  }
  // Every edit, typed or not, ends here with the new text in the model.
  function changed(typed) {
    draft.edited(!!typed);
    if (!typed) sql.value = model.text;
    const table = model.core(0)?.from?.table;
    if (table && table !== model.source && model.tables.has(table)) {
      setSource(table);
      selection.follow();
    } else {
      selection.draw();
      if (typed) selection.reach();
    }
    if (!fromGrid) grid.sync();
    refresh();
  }
  function refresh() {
    version++;
    preview.replaceChildren();
    form.dispatchEvent(new Event("edited"));
    if (!preview.hidden) test();
  }
  sql.oninput = () => model.type(sql.value);
  sql.addEventListener("compositionstart",() => draft.composing(true));
  sql.addEventListener("compositionend",() => draft.composing(false));
  const read = tableReader(spec,signal);
  async function test() {
    const current = ++version, text = model.text;
    if (!text.trim() || !model.source) {
      preview.textContent = messages.noResults;
      return false;
    }
    // A set operation needs as many columns on each side.
    const query = model.parse();
    if (query?.panels.some((p,i) => statement.isSet(p) && p.core.items.every(item => model.field(item.expr)?.name !== "*") &&
      model.outputs(i).length !== p.core.items.length)) {
      preview.textContent = messages.columnCount;
      return false;
    }
    preview.textContent = messages.loading;
    try {
      const result = await runQuery(spec,text,read,signal);
      if (current !== version || signal.aborted) return false;
      const keys = result.names;
      grid.results((result.values.length ? result.values : [[]]).map(row =>
        Object.fromEntries(keys.map((key,i)=>[key,row[i]]))));
      preview.replaceChildren();
      const table = el("table");
      const head = table.createTHead().insertRow();
      result.columns.forEach((column,i) => {
        const th = el("th");
        th.scope = "col";
        const sorted = grid.direction(keys[i]);
        if (sorted) th.setAttribute("aria-sort",sorted === "DESC" ? "descending" : "ascending");
        th.append(button(column.label,()=>grid.sort(keys[i])));
        head.append(th);
      });
      const body = table.createTBody();
      for (const row of result.rows.slice(0,100)) {
        const tr = body.insertRow();
        for (const value of row) tr.insertCell().textContent = value;
      }
      preview.append(table,el("p",counts(messages.count,{total:result.total,shown:body.rows.length}),"muted"));
      preview.append(...queryNotes(result));
      return true;
    } catch (e) {
      if (current === version) preview.replaceChildren(el("p",messages.queryError+(e.detail ? " "+e.detail : ""),"error"));
      return false;
    }
  }
  const observer = new ResizeObserver(()=>grid.redraw());
  document.addEventListener("openxcms:theme",() => { selection.draw(); grid.redraw(); },{signal});
  return {links,restore,draftKey,clearDraft:() => report.adminCreate ? draft.clear() : draft.saved(),get text() { return model.main; },
    // Saving checks the whole query, not the subquery that is open.
    check() {
      if (model.doc !== model.root) { model.show(model.root); showQuery(); }
      return test();
    },
    start() {
      selection.start();
      grid.sync();
      observer.observe(criteria);
      signal.addEventListener("abort",()=>observer.disconnect(),{once:true});
      test();
    }};
}
