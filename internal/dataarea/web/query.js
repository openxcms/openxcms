// Adapted from fiveql.com index.html. FiveQL retains its rights.
// The tree has one root, the current report's disclosed listing.
"use strict";
function orderByDisplay(expr) {
	const t = String(expr).trim();
	const m = t.match(/^"(.*)"$/) || t.match(/^`(.*)`$/) || t.match(/^\[(.*)\]$/);
	return m ? m[1].replace(/""/g, '"') : t;
}

// Parse the ORDER BY clause of a SELECT into [{expr, dir}] (dir is 'ASC'|'DESC').
// Everything from LIMIT onward (and any trailing ';') is ignored.
function parseOrderBy(sql) {
	if (!sql) return [];
	let s = sql.replace(/;\s*$/, '');
	const limitMatch = s.match(/\s+LIMIT\b/i);
	if (limitMatch) s = s.slice(0, limitMatch.index);
	const obMatch = s.match(/\s+ORDER\s+BY\s+/i);
	if (!obMatch) return [];
	const body = s.slice(obMatch.index + obMatch[0].length).trim();
	if (!body) return [];
	return splitByComma(body).map((part) => {
		const t = part.trim();
		const dm = t.match(/\s+(ASC|DESC)\s*$/i);
		if (dm) return { expr: t.slice(0, dm.index).trim(), dir: dm[1].toUpperCase() };
		return { expr: t, dir: 'ASC' };
	}).filter((it) => it.expr);
}

// Splice a new ORDER BY (from `items`) into `sql`, preserving any trailing LIMIT
// and a trailing ';'. An empty `items` removes the ORDER BY entirely.
function setOrderBy(sql, items) {
	let semi = '';
	let s = sql;
	if (/;\s*$/.test(s)) { semi = ';'; s = s.replace(/;\s*$/, ''); }
	const limitMatch = s.match(/\s+LIMIT\b/i);
	let limitTail = '';
	if (limitMatch) { limitTail = s.slice(limitMatch.index); s = s.slice(0, limitMatch.index); }
	const obMatch = s.match(/\s+ORDER\s+BY\s+/i);
	if (obMatch) s = s.slice(0, obMatch.index);
	s = s.replace(/\s+$/, '');
	if (items && items.length) {
		s += ' ORDER BY ' + items.map((it) => it.expr + ' ' + (it.dir === 'DESC' ? 'DESC' : 'ASC')).join(', ');
	}
	return s + limitTail + semi;
}
// The single-table criteria grid takes literal values. SQL expressions
// belong in the text editor.
function criterionSQL(field, operator, value) {
  if (value === "(None)" && ["=", "<>"].includes(operator)) {
    return field + (operator === "=" ? " IS NULL" : " IS NOT NULL");
  }
  const literal = /^-?(?:0|[1-9]\d*)(?:\.\d+)?$/.test(value)
    ? value : "'" + value.replaceAll("'", "''") + "'";
  return field + " " + operator + " " + literal;
}

function splitByComma(str) {
    const parts = [];
    let current = '';
    let parenCount = 0;

    for (let i = 0; i < str.length; i++) {
        const char = str[i];

        if (char === '(') parenCount++;
        else if (char === ')') parenCount--;
        else if (char === ',' && parenCount === 0) {
            parts.push(current.trim());
            current = '';
            continue;
        }

        current += char;
    }

    if (current.trim()) {
        parts.push(current.trim());
    }

    return parts;
}

function fieldName(col) {
  return col.value.slice(1,-1).split("|")[0];
}

function runListing(spec, data, sql, signal) {
  return new Promise((resolve,reject) => {
    signal.throwIfAborted();
    const worker = new Worker("query-worker.js");
    const stop = () => finish(null);
    const timer = setTimeout(stop,5000);
    function finish(result) {
      signal.removeEventListener("abort",stop);
      clearTimeout(timer);
      worker.terminate();
      if (!result) return reject(Error(messages.queryError));
      const columns = result.names.map((name,index) => {
        const source = spec.listing.columns.find(c => fieldName(c) === name);
        return {label:source?.label ?? name, align:source?.align, value:"{" + index + "}"};
      });
      const rows = result.values.map(row => row.map((value,i) => {
        const source = spec.listing.columns.find(c => fieldName(c) === result.names[i]);
        if (source && value != null) {
          const kind = source.value.match(/\|([a-z]+)}/)?.[1];
          if (typeof value === "number" && ["number","percent"].includes(kind)) return format(value,kind);
          if (["month","date","datetime"].includes(kind) && typeof value === "string" && Number.isFinite(Date.parse(value))) return format(value,kind);
        }
        return String(value ?? "");
      }));
      resolve({columns,rows,values:result.values,total:rows.length,shown:rows.length});
    }
    signal.addEventListener("abort",stop);
    worker.onerror = stop;
    worker.onmessage = event => finish(event.data);
    worker.postMessage({table:spec.id,fields:spec.listing.columns.map(fieldName),rows:data.rows,sql});
  });
}

function queryEditor(form, report, spec, signal) {
  const section = el("fieldset",null,"query");
  section.setAttribute("aria-label",messages.builder);
  const checks = [...form.querySelectorAll("[name=columns]")];
  const names = spec.listing.columns.map(fieldName);
  const selected = () => names.filter((_,i) => checks[i].checked);
  const sql = el("textarea");
  sql.id = "sqlstmt";
  sql.spellcheck = false;
  sql.maxLength = 8192;
  sql.setAttribute("aria-label",messages.sql);
  const base = () => "SELECT " + selected().join(", ") + "\nFROM " + report.template;
  sql.value = report.sql || base() + ";";
  const controls = el("div",null,"actions");
  function select(title,items) {
    const node = el("select");
    node.setAttribute("aria-label",title);
    for (const item of items) node.append(option(item,item));
    return node;
  }
  const field = select(messages.field,names);
  const op = select(messages.operator,["=","<>",">",">=","<","<=","LIKE"]);
  const value = el("input");
  value.type = "text";
  value.placeholder = messages.criteria;
  value.setAttribute("aria-label",messages.criteria);
  const sort = select(messages.sort,["ASC","DESC"]);
  const preview = el("div");
  preview.setAttribute("aria-live","polite");
  let version = 0;
  function changed() {
    version++;
    preview.replaceChildren();
    graph.replaceChildren();
    const projection = sql.value.match(/^\s*SELECT\s+([\w,\s*]+?)\s+FROM\s/i);
    if (!projection || /FROM\s+\(/i.test(sql.value)) return;
    const cols = splitByComma(projection[1]);
    if (cols.every(c => names.includes(c) || c === "*")) {
      checks.forEach((check,i) => check.checked = cols.includes("*") || cols.includes(names[i]));
    }
  }
  sql.oninput = changed;
  for (const check of checks) check.onchange = () => {
    if (!selected().length) { check.checked = true; return; }
    const simple = /^\s*SELECT\s+([\w,\s*]+?)\s+FROM\s+(?=\w)/i;
    const match = sql.value.match(simple);
    if (match && splitByComma(match[1]).every(c => names.includes(c) || c === "*")) {
      sql.value = sql.value.replace(simple,"SELECT " + selected().join(", ") + "\nFROM ");
    } else {
      check.checked = !check.checked;
      show("data");
      preview.textContent = messages.customProjection;
      return;
    }
    changed();
    if (sql.hidden) test();
  };
  function criterion() {
    const expr = criterionSQL(field.value,op.value,value.value);
    // Filter a subquery to preserve existing grouping, limits and OR conditions.
    const inner = sql.value.trim().replace(/;$/,"");
    sql.value = "SELECT * FROM (\n" + inner + "\n) WHERE " + expr + ";";
    version++;
    preview.replaceChildren();
    graph.replaceChildren();
    if (sql.hidden) test();
  }
  function order() {
    // FiveQL's ORDER BY splicer handles flat statements. Keep nested
    // clauses and quoted literals intact when ordering custom queries.
    const statement = sql.value;
    if (/['"()\x60]|--|\/\*/.test(statement)) {
      const inner = statement.trim().replace(/;$/,"");
      sql.value = "SELECT * FROM (\n" + inner + "\n) ORDER BY " + sortField.value + " " + sort.value + ";";
    } else {
      const items = parseOrderBy(statement).filter(item => orderByDisplay(item.expr) !== sortField.value);
      items.push({expr:sortField.value,dir:sort.value});
      sql.value = setOrderBy(statement,items);
    }
    version++;
    preview.replaceChildren();
    graph.replaceChildren();
    if (sql.hidden) test();
  }
  controls.append(field,op,value,button(messages.filter,criterion,"add-filter"));
  const aggregate = select(messages.aggregate,["COUNT","SUM","AVG","MIN","MAX"]);
  const measure = select(messages.measure,names);
  const grouping = el("div",null,"actions");
  const by = field.cloneNode(true);
  grouping.append(by,aggregate,measure,button(messages.aggregate,() => {
    const inner = sql.value.trim().replace(/;$/,"");
    sql.value = "SELECT " + by.value + ", " + aggregate.value + "(" + measure.value +
      ") AS result\nFROM (\n" + inner + "\n)\nGROUP BY " + by.value + ";";
    changed();
    if (sql.hidden) test();
  },"add-group"));
  const links = new Set(report.backlinks || []);
  const related = select(messages.related,[]);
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
  backlinks.append(el("summary",messages.links),el("p",messages.linkHelp),related,button(messages.addLink,() => {
    links.add(field.value+"="+related.value);
    drawLinks();
  },"add-link"),list);
  async function test() {
    const current = ++version;
    preview.textContent = messages.loading;
    try {
      const data = await request("reports/"+report.template+"?rows=all",null,signal);
      const result = await runListing(spec,data,sql.value,signal);
      if (current !== version) return false;
      preview.replaceChildren();
      drawGraph(result);
      listing(preview,spec,result.columns,{...result,rows:result.rows.slice(0,10),shown:Math.min(result.total,10)});
      return true;
    } catch {
      if (current === version) preview.textContent = graph.textContent = messages.queryError;
      return false;
    }
  }
  const tree = el("div",null,"field-tree");
  const search = el("input");
  search.type = "search";
  search.placeholder = messages.findField;
  search.setAttribute("aria-label",messages.findField);
  const columns = checks[0]?.closest("fieldset") || el("fieldset");
  if (checks.length) columns.querySelector("legend").textContent = report.template;
  checks.forEach((check,i) => {
    check.parentElement.title = names[i];
    check.onfocus = () => field.value = by.value = sortField.value = names[i];
  });
  search.oninput = () => {
    const term = search.value.trim().toLowerCase();
    checks.forEach((check,i) => {
      const label = check.parentElement;
      label.hidden = !(names[i]+" "+label.textContent).toLowerCase().includes(term);
    });
  };
  tree.append(search,columns);
  const info = el("div",null,"source-info");
  info.append(el("h2",messages.source),el("strong",report.template || messages.pick),
    el("p",spec.description,"muted"),backlinks);

  const graph = el("div",null,"query-graph");
  function drawGraph(result) {
    graph.replaceChildren();
    const values = result.values.slice(0,10);
    const index = result.columns.findIndex((_,i) => values.some(row => Number.isFinite(row[i])));
    if (index < 0) { graph.textContent = messages.noGraph; return; }
    const max = Math.max(1,...values.map(row => Number.isFinite(row[index]) ? Math.abs(row[index]) : 0));
    graph.append(el("h2",result.columns[index].label));
    for (const [i,row] of values.entries()) {
      if (!Number.isFinite(row[index])) continue;
      const line = el("div",null,"graph-row");
      const bar = svg("svg",{viewBox:"0 0 100 10",preserveAspectRatio:"none","aria-hidden":"true"});
      bar.append(svg("rect",{width:100*Math.abs(row[index])/max,height:10,fill:row[index]<0 ? "#f0a09c" : "#74afff"}));
      line.append(el("span",index ? row[0] : String(i+1)),bar,el("span",result.rows[i][index]));
      graph.append(line);
    }
  }
  function tabs(parent, choices) {
    const strip = el("div",null,"query-tabs");
    const buttons = [];
    function show(key) {
      choices.forEach(([id,panel],i) => {
        panel.hidden = key !== id;
        buttons[i].setAttribute("aria-pressed",String(key === id));
      });
    }
    parent.append(strip);
    for (const [id,panel] of choices) {
      const tab = button(messages[id],() => {
        show(id);
        if (id === "sql") sql.focus();
        if ((id === "data" || id === "graph") && !preview.childNodes.length) test();
      },"tab-"+id);
      buttons.push(tab);
      strip.append(tab);
      parent.append(panel);
    }
    show(choices[0][0]);
    return show;
  }
  const views = el("div",null,"query-views");
  const show = tabs(views,[["data",preview],["sql",sql],["graph",graph]]);
  const strip = views.firstChild;
  strip.append(button(messages.preview,() => { show("data"); test(); },"preview-query"),
    button(messages.resetQuery,() => {
      sql.value = base()+";";
      show("sql");
      changed();
    },"reset-query"));
  const criteria = el("div",null,"criteria");
  tabs(criteria,[["filters",controls],["grouping",grouping]]);
  const ordering = el("div",null,"ordering");
  const sortField = field.cloneNode(true);
  ordering.append(el("h2",messages.sorting),sortField,sort,button(messages.sort,order,"add-sort"));
  section.append(tree,views,info,criteria,ordering);
  form.insertBefore(section,form.querySelector(".settings"));
  if (!report.template) {
    section.disabled = true;
    sql.value = "";
    preview.textContent = messages.pick;
  } else if (report.sql) show("sql");
  else test();
  return {sql,links,test};
}
