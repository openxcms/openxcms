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
      resolve({columns,rows,total:rows.length,shown:rows.length});
    }
    signal.addEventListener("abort",stop);
    worker.onerror = stop;
    worker.onmessage = event => finish(event.data);
    worker.postMessage({table:spec.id,fields:spec.listing.columns.map(fieldName),rows:data.rows,sql});
  });
}

function queryEditor(form, report, spec, signal) {
  const section = el("fieldset",null,"query");
  section.append(el("legend",messages.builder),el("p",report.integration ? messages.extractQueryHelp : messages.queryHelp,"muted"));
  const checks = [...form.querySelectorAll("[name=columns]")];
  const names = spec.listing.columns.map(fieldName);
  const selected = () => names.filter((_,i) => checks[i].checked);
  const sql = el("textarea");
  sql.id = "sqlstmt";
  sql.spellcheck = false;
  sql.maxLength = 8192;
  sql.required = true;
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
      preview.textContent = messages.customProjection;
      return;
    }
    changed();
  };
  function criterion() {
    const expr = criterionSQL(field.value,op.value,value.value);
    // Filter a subquery to preserve existing grouping, limits and OR conditions.
    const inner = sql.value.trim().replace(/;$/,"");
    sql.value = "SELECT * FROM (\n" + inner + "\n) WHERE " + expr + ";";
    version++;
    preview.replaceChildren();
  }
  function order() {
    // FiveQL's ORDER BY splicer handles flat statements. Keep nested
    // clauses and quoted literals intact when ordering custom queries.
    const statement = sql.value;
    if (/['"()\x60]|--|\/\*/.test(statement)) {
      const inner = statement.trim().replace(/;$/,"");
      sql.value = "SELECT * FROM (\n" + inner + "\n) ORDER BY " + field.value + " " + sort.value + ";";
    } else {
      const items = parseOrderBy(statement).filter(item => orderByDisplay(item.expr) !== field.value);
      items.push({expr:field.value,dir:sort.value});
      sql.value = setOrderBy(statement,items);
    }
    version++;
    preview.replaceChildren();
  }
  controls.append(field,op,value,button(messages.filter,criterion,"add-filter"),sort,button(messages.sort,order,"add-sort"));
  const aggregate = select(messages.aggregate,["COUNT","SUM","AVG","MIN","MAX"]);
  const measure = select(messages.measure,names);
  const grouping = el("div",null,"actions");
  grouping.append(el("span",messages.group),aggregate,measure,button(messages.aggregate,() => {
    const inner = sql.value.trim().replace(/;$/,"");
    sql.value = "SELECT " + field.value + ", " + aggregate.value + "(" + measure.value +
      ") AS result\nFROM (\n" + inner + "\n)\nGROUP BY " + field.value + ";";
    changed();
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
      listing(preview,spec,result.columns,{...result,rows:result.rows.slice(0,10),shown:Math.min(result.total,10)});
      return true;
    } catch {
      if (current === version) preview.textContent = messages.queryError;
      return false;
    }
  }
  section.append(controls,grouping,backlinks,el("p",messages.sql),sql,
    button(messages.preview,test,"preview-query"),button(messages.resetQuery,() => {
      sql.value = base()+";";
      changed();
    }),preview);
  form.append(section);
  return {sql,links,test};
}
