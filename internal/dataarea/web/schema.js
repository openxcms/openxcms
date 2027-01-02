"use strict";

// Referenced columns and referencing columns are two views of the same FK.
// Keep the full key for joins even when expanding just one column.
function schemaModel(schema) {
  const tables = new Map(), metadata = Object.create(null);
  for (const c of schema.columns) {
    const table = c.relation_name, name = c.column_name;
    if (!tables.has(table)) {
      tables.set(table,{columns:[],edges:[]});
      metadata[table] = {Object:"Table",Name:table,Description:"","Default Join Type":"LEFT OUTER JOIN",LookupTable:"False",LinkTable:"False"};
    }
    tables.get(table).columns.push(name);
    metadata[table+"."+name] = {Object:"Column",Name:name,Table:table,DataType:c.data_type,
      Nullable:String(c.nullable),Key:c.key_position || "",Links:[],Backlinks:[],Description:"",Alias:""};
  }
  const constraints = new Map();
  for (const edge of schema.links) {
    const key = edge.relation_name+"."+edge.constraint_name;
    if (!constraints.has(key)) constraints.set(key,[]);
    constraints.get(key).push(edge);
    metadata[edge.relation_name+"."+edge.column_name].Links.push(edge.target_table+"."+edge.target_column);
  }
  for (const b of schema.backlinks) metadata[b.relation_name+"."+b.column_name].Backlinks.push(b.source_table+"."+b.source_column);
  for (const pairs of constraints.values()) {
    const e = pairs[0];
    tables.get(e.relation_name).edges.push({pairs,to:e.target_table,reverse:false});
    tables.get(e.target_table).edges.push({pairs,to:e.relation_name,reverse:true});
  }
  // A link table only pairs the rows of two others: its key is two foreign
  // keys, with at most one column beside them. A person may say otherwise.
  for (const [name,{columns,edges}] of tables) {
    const own = edges.filter(e => !e.reverse), keys = columns.filter(c => metadata[name+"."+c].Key);
    const linking = own.filter(e => e.pairs.every(p => keys.includes(p.column_name)));
    const covered = new Set(linking.flatMap(e => e.pairs.map(p => p.column_name)));
    if (linking.length === 2 && linking.every(e => e.to !== name) && keys.every(k => covered.has(k)) && columns.length <= keys.length+1) metadata[name].LinkTable = "True";
  }
  // Edges identify joins, so keep one set for as long as the schema is loaded.
  schema.tables ||= tables;
  return {tables:schema.tables,metadata};
}

// The tree, its search and its property editor are adapted from FiveQL
// (index.html, ui.js). Original rights retained by FiveQL. hooks: source
// (the query reads another table), refuse (the SQL is incomplete), active
// (another part is being edited) and open (a subquery was chosen).
function selectionTree(tree, info, model, metadata, hooks, signal) {
  const {tables} = model;
  const search = el("input");
  search.type = "search";
  search.id = "treeSearch";
  search.placeholder = messages.findField;
  search.setAttribute("aria-label",messages.findField);
  const found = el("div");
  found.id = "treeSearchResults";
  found.hidden = true;
  const searchArea = el("div",null,"search-area");
  const searchRow = el("div",null,"search-row");
  searchRow.append(search);
  const icon = d => {
    const pic = svg("svg",{viewBox:"0 0 16 16","aria-hidden":true,class:"tool-icon"});
    pic.append(svg("path",{d}));
    return pic;
  };
  const caseIcon = "M8 1v14M8 3h5l2 1.5L13 6H8M8 7H3L1 8.5 3 10h5";
  const subqueryIcon = "M5.5 1.5h5v3h-5zM8 4.5v3M3 10.5v-3h10v3M1 10.5h4v3H1zM11 10.5h4v3h-4zM6 10.5h4v3H6zM8 7.5v3";
  function tool(id, label, face, run) {
    const b = button("",run,id);
    b.append(face);
    b.title = label;
    b.setAttribute("aria-label",label);
    searchRow.append(b);
    return b;
  }
  tool("create-function",messages.createFunction,"ƒ",() => create("function"));
  const caseTool = tool("create-case",messages.createCase,icon(caseIcon),() => {
    const at = nodeAt(select.value);
    if (at?.node.kind !== "case") return create("case");
    at.node.whens.push({when:"",then:""});
    at.node.expanded = true;
    draw();
    selectObject("+"+at.node.id+".when"+(at.node.whens.length-1));
    focusProperty();
  });
  tool("create-subquery",messages.createSubquery,icon(subqueryIcon),() => create("subquery"));
  // The eye. Closed, lookup and link tables fold into the tables that use them.
  let folded = true;
  const eye = tool("show-all",messages.showAll,icon("M1 8s2.5-4.5 7-4.5S15 8 15 8s-2.5 4.5-7 4.5S1 8 1 8zM8 6a2 2 0 1 0 0 4 2 2 0 0 0 0-4z"),() => fold(!folded));
  function fold(on) {
    folded = on;
    eye.setAttribute("aria-pressed",String(!on));
    views.forEach(view => view.rebuild?.());
    shape = "";
    draw();
    views[0]?.reveal(true);
    if (model.parse()) views.forEach(view => view.reach?.());
    hooks.active();
  }
  eye.setAttribute("aria-pressed","false");
  const isTrue = (table,key) => /^true$/i.test(metadata[table]?.[key] || "");
  const isLookup = table => isTrue(table,"LookupTable"), isLink = table => isTrue(table,"LinkTable");
  // What a lookup table says about a row: its columns outside its key.
  const lookupColumns = table => tables.get(table).columns.filter(c => !metadata[table+"."+c].Key);
  searchArea.append(searchRow,found);
  const roots = el("div");
  roots.id = "tvw";
  const panels = el("div");
  panels.id = "query-panels";
  const addBar = el("div",null,"add-area");
  const add = button("+",() => menu(addMenu.hidden),"add-area");
  add.title = messages.addArea;
  add.setAttribute("aria-label",messages.addArea);
  const addMenu = el("div",null,"add-menu");
  addMenu.setAttribute("aria-label",messages.addArea);
  addMenu.setAttribute("role","group");
  const modes = {"Temp Table":messages.tempTable,"Temp Table (With)":messages.tempTableWith,"Subquery":messages.subquery,
    "Union":messages.union,"Intersect":messages.intersect,"Except":messages.except};
  for (const [mode,label] of Object.entries(modes)) addMenu.append(button(label,() => {
    menu(false);
    model.add(mode);
    const last = panels.lastElementChild;
    last?.scrollIntoView({block:"nearest"});
    last?.querySelector("button")?.focus();
  }));
  function menu(on) {
    addMenu.hidden = !on;
    add.setAttribute("aria-expanded",String(on));
    if (on) addMenu.firstChild.focus();
  }
  menu(false);
  addBar.append(addMenu,add);
  addBar.addEventListener("keydown",e => {
    const items = [...addMenu.children], at = items.indexOf(document.activeElement);
    if (e.key === "Escape" && !addMenu.hidden) { menu(false); add.focus(); }
    else if (at >= 0 && ["ArrowDown","ArrowUp"].includes(e.key)) items.at((at+(e.key === "ArrowDown" ? 1 : -1))%items.length).focus();
    else return;
    e.preventDefault();
  });
  document.addEventListener("click",e => { if (!addBar.contains(e.target)) menu(false); },{signal});
  tree.append(searchArea,roots,panels,addBar);
  const select = el("select");
  select.id = "selectedObject";
  select.setAttribute("aria-label",messages.object);
  const box = svg("svg",{id:"propbox",width:"100%"});
  const scroll = el("div",null,"prop-scroll");
  scroll.append(box);
  info.append(select,scroll);
  metadata[""] = {Object:"Database",Name:"OPEN x CMS",Description:""};
  const fixed = new Set(["Object","Name","Table","DataType","Nullable","Key","Links","Backlinks"]);
  for (const [object,key,value] of hooks.schema.attributes) {
    if (metadata[object] && !fixed.has(key) && !Object.hasOwn(Object.prototype,key)) metadata[object][key]=value;
  }
  for (const id in metadata) for (const key of ["LookupTable","LinkTable"]) if (metadata[id].Object === "Table") metadata[id][key] ||= "False";
  const icons = {Database:"∎",Table:"☰",Column:"┃"};
  for (const id of ["",...Object.keys(metadata).filter(id => id)]) {
    select.append(option(id,icons[metadata[id].Object]+" "+(id || "OPEN x CMS")));
  }
  const drafts = el("optgroup");
  drafts.label = messages.query;
  let pending = Promise.resolve();
  const owner = catalog.userId;
  function persist(key) {
    const object = select.value, value = metadata[object][key];
    pending = pending.then(async () => {
      await request("data/attributes",{object,key,value});
      if (catalog.userId === owner) catalog.schema.attributes.push([object,key,value]);
    }).catch(() => { if (!signal.aborted) $("error").textContent = messages.failed; });
  }
  function selectObject(key) {
    select.value = key;
    markSelected();
    const adding = nodeAt(key)?.node.kind === "case";
    caseTool.classList.toggle("adding",adding);
    caseTool.title = adding ? messages.addWhen : messages.createCase;
    caseTool.setAttribute("aria-label",caseTool.title);
    renderPropBox();
    scroll.scrollTop = 0;
  }
  function markSelected() {
    for (const node of tree.querySelectorAll("[data-object]")) node.classList.toggle("selected",node.dataset.object === select.value);
  }
  select.onchange = () => selectObject(select.value);
  const focusProperty = () => [...box.querySelectorAll("input,select")].find(n => !n.readOnly)?.focus();
  function addNewAttribute(input) {
    const key = input.value.trim();
    const obj = metadata[select.value];
    if (!key || key.length>80 || key in obj) return;
    obj[key] = "";
    persist(key);
    renderPropBox();
    box.querySelector("foreignObject:last-of-type input")?.focus();
  }

  // What the property editor shows: a database object, or a part of the
  // query, whose properties are written straight into the SQL.
  function propertyTarget() {
    const key = select.value;
    if (metadata[key]) return {data:metadata[key],fixed,open:true,set(name,value) {
      metadata[key][name] = value;
      persist(name);
      if (name === "LookupTable" || name === "LinkTable") return fold(folded);
      propertyChanged(name);
    }};
    const at = nodeAt(key);
    if (at) {
      const {node,index,part} = at, base = {Object:"Column",Table:node.table};
      const live = write => (name,value) => { write(name,value); writeNode(index,node); };
      if (part.startsWith("when")) {
        const w = node.whens[+part.slice(4)];
        return {data:{Object:"Case",Expression:w.when,Label:w.then},live:true,set:live((name,value) => { w[name === "Label" ? "then" : "when"] = value; })};
      }
      if (part === "else") return {data:{Object:"Case",Label:node.otherwise},live:true,set:live((_,value) => { node.otherwise = value; })};
      if (node.kind === "function") return {data:{...base,Alias:node.as,Expression:node.expr},live:true,
        set:live((name,value) => { node[name === "Alias" ? "as" : "expr"] = value; })};
      return {data:{...base,Alias:node.as},live:true,set:live((_,value) => { node.as = value; })};
    }
    const index = +key.slice(1), panel = key[0] === "=" && model.parse()?.panels[index-1];
    if (key === "=0") {
      const tab = model.tab, own = tab === model.root;
      return {data:{Object:"Query",Name:tab.name,...own && hooks.id && {ID:hooks.id}},fixed:new Set(own ? ["Object","Name","ID"] : ["Object"]),live:true,
        set(_,value) { if (value.trim()) { tab.name = value.trim().slice(0,100); hooks.renamed(); } }};
    }
    if (!panel) return key[0] === "=" && model.pending ? {data:{Object:"Query",Mode:model.pending},set() {}} : null;
    const sets = statement.isSet(panel);
    return {data:sets ? {Object:"Query",Mode:panel.mode} : {Object:"Table",Name:panel.name,Mode:panel.mode},
      choices:Object.keys(modes).filter(m => statement.isSet({mode:m}) === sets),
      set(name,value) {
        if (name === "Mode" ? model.panel(index,{mode:value}) : value.trim() && model.panel(index,{name:value.trim()})) return;
        renderPropBox();
      }};
  }

  // Joins use table names, as FiveQL's do. A table joined twice gets a numbered alias.
  const {quote} = statement;
  function joinPairs(edge) {
    return edge.pairs.map(p => edge.reverse ? [p.target_column,p.column_name] : [p.column_name,p.target_column]);
  }
  // Finds the foreign key each join follows. A join on anything else keeps
  // its SQL and has no place in the tree.
  function edges(core) {
    const known = new Map([[core.from?.alias,core.from?.table]]);
    for (const j of core.joins) {
      j.edge = j.parent = null;
      const shared = j.using && statement.commas(j.using.replace(/^\(|\)$/g,"")).map(statement.unquote);
      const pairs = shared || (statement.booleans(j.on)?.parts || []).map(part => {
        const m = part.split("=").map(s => model.field(s.trim()));
        if (m.length !== 2 || !m[0]?.alias || !m[1]?.alias) return null;
        const [own,other] = m[0].alias === j.alias ? m : [m[1],m[0]];
        return own.alias === j.alias ? {own:own.name,alias:other.alias,name:other.name} : null;
      }).filter(Boolean);
      for (const [alias,table] of known) {
        const edge = tables.get(table)?.edges.find(e => e.to === j.table && joinPairs(e).every(([a,b]) =>
          shared ? a === b && shared.includes(a) : pairs.some(p => p.alias === alias && p.name === a && p.own === b)));
        if (edge) { Object.assign(j,{edge,parent:alias}); break; }
      }
      known.set(j.alias,j.table);
    }
    return core;
  }
  const columnsOf = (index, ref) => tables.get(ref?.table)?.columns || (ref ? model.columns(index,ref.alias) : []);
  // The joins that lead from the source to a table, or null when one of them
  // follows no foreign key.
  function pathTo(core, alias) {
    const path = [];
    for (let at = alias; at !== core.from.alias;) {
      const join = core.joins.find(j => j.alias === at);
      if (!join?.edge || path.includes(join.edge) && path.length > core.joins.length) return null;
      path.unshift(join.edge);
      at = join.parent;
    }
    return path;
  }
  // The tables and columns a SELECT returns as they are. The rest are nodes.
  function read(index, core) {
    edges(core);
    const refs = model.refs(core);
    return core.items.map(item => {
      const f = model.field(item.expr);
      if (!f) return null;
      if (f.name === "*") return {star:refs.filter(r => !f.alias || r.alias === f.alias).map(r => r.alias)};
      const owners = refs.filter(r => (!f.alias || r.alias === f.alias) && columnsOf(index,r).includes(f.name));
      return owners.length === 1 ? {alias:owners[0].alias,name:f.name} : null;
    });
  }
  function findAlias(core, path) {
    let alias = core.from?.alias;
    for (const edge of path) {
      alias = core.joins.find(j => j.parent === alias && j.edge === edge)?.alias;
      if (!alias) return null;
    }
    return alias;
  }
  const sourceOf = (index, core) => tables.has(core?.from?.table) ? core.from.table : index || core?.from ? "" : model.source;
  // Changes one part's SELECT, starting a new one when it read another table.
  function change(index, table, edit) {
    let core = model.core(index);
    if (core === undefined) { hooks.refuse(); return false; }
    if (core && sourceOf(index,core) !== table) {
      if (!index && !confirm(messages.changeSource)) return false;
      core = null;
    }
    core ||= model.blank(table);
    edit(core);
    return model.write(index,core);
  }
  const outputName = (alias,table,name,root) => metadata[table+"."+name].Alias || (alias === root ? "" : alias+"_"+name);
  // Bare names turn ambiguous once a second table joins.
  function qualify(index, core) {
    const own = tables.get(core.from.table)?.columns || [], as = new Set(core.items.map(i => i.as));
    const fix = (text,skip) => statement.rename(text,(name,raw) => own.includes(name) && !(skip && as.has(name)) ? quote(core.from.alias)+"."+raw : raw);
    for (const i of core.items) i.expr = i.expr === "*" ? quote(core.from.alias)+".*" : fix(i.expr);
    for (const key of ["where","group","having","window","order"]) core[key] = fix(core[key],true);
  }
  function tick(index, root, path, names, on) {
    return change(index,root,core => {
      edges(core);
      let alias = core.from.alias;
      for (const edge of path) {
        let join = core.joins.find(j => j.parent === alias && j.edge === edge);
        if (!join) {
          if (!on) return;
          if (!core.joins.length) qualify(index,core);
          const taken = new Set(model.refs(core).map(r => r.alias));
          let next = edge.to;
          for (let i = 2; taken.has(next); i++) next = edge.to+"_"+i;
          const type = metadata[edge.to]["Default Join Type"];
          join = {type:propEnums["Default Join Type"].includes(type) ? type : "LEFT OUTER JOIN",table:edge.to,alias:next,sub:"",using:"",
            on:joinPairs(edge).map(([a,b]) => quote(alias)+"."+quote(a)+" = "+quote(next)+"."+quote(b)).join(" AND "),parent:alias,edge};
          core.joins.push(join);
        }
        alias = join.alias;
      }
      choose(index,core,alias,path.at(-1)?.to || root,names,on,j => path.includes(j.edge));
    });
  }
  // Adds or removes columns of one table that the query already reads.
  function choose(index, core, alias, table, names, on, spare) {
    const joined = core.joins.length > 0, name = n => (joined ? quote(alias)+"." : "")+quote(n);
    if (!on) {
      // Turning one column of * off lists the others.
      core.items = read(index,core).flatMap((f,i) => !f?.star?.includes(alias) ? [core.items[i]] :
        f.star.flatMap(a => columnsOf(index,model.refs(core).find(r => r.alias === a)).map(n => ({expr:(joined ? quote(a)+"." : "")+quote(n),as:""}))));
    }
    const shown = read(index,core);
    const has = n => shown.some(f => f && (f.star?.includes(alias) || (f.alias === alias && f.name === n)));
    if (on) {
      for (const n of names) if (!has(n)) core.items.push({expr:name(n),as:outputName(alias,table,n,core.from.alias)});
      return;
    }
    // A column takes its sort with it, unless the sort was written another way.
    const gone = core.items.filter((_,i) => shown[i] && shown[i].alias === alias && names.includes(shown[i].name));
    const sorts = new Set(gone.flatMap(i => [i.as,i.expr,i.as && quote(i.as),model.field(i.expr).name,quote(model.field(i.expr).name)]).filter(Boolean));
    core.order = statement.commas(core.order).filter(term => !sorts.has(term.replace(/(\s+(ASC|DESC))?(\s+NULLS\s+(FIRST|LAST))?$/i,""))).join(", ");
    core.items = core.items.filter(i => !gone.includes(i));
    // An outer join nothing reads any more goes too.
    for (;;) {
      const unread = core.joins.findLast(j => j.type !== "INNER JOIN" && spare(j) &&
        ![...core.items.map(i => i.expr),...core.joins.filter(o => o !== j).map(o => o.on),core.where,core.group,core.having,core.window,core.order]
          .some(text => statement.uses(text,j.alias)) && !core.items.some(i => i.expr === "*"));
      if (!unread) break;
      core.joins.splice(core.joins.indexOf(unread),1);
    }
    if (!core.joins.length) {
      for (const i of core.items) {
        const f = model.field(i.expr);
        if (f?.alias && f.alias === core.from.alias && core.from.alias === core.from.table) i.expr = f.name === "*" ? "*" : quote(f.name);
      }
    }
  }
  // Alias and Default Join Type apply at once to the query being edited.
  function propertyChanged(key) {
    const index = model.active, core = model.core(index), object = metadata[select.value];
    if (!core || !["Alias","Default Join Type"].includes(key)) return;
    const shown = read(index,core), tableOf = alias => model.refs(core).find(r => r.alias === alias)?.table;
    if (key === "Alias") shown.forEach((f,i) => {
      if (f?.name === object.Name && tableOf(f.alias) === object.Table) core.items[i].as = outputName(f.alias,object.Table,f.name,core.from.alias);
    });
    else for (const j of core.joins) if (j.table === object.Name && propEnums[key].includes(object[key])) j.type = object[key];
    model.write(index,core);
  }

  // Functions, CASE and scalar subqueries are nodes of the table they were
  // made under. A node made here stays in the tree while it is unchecked.
  let serial = 0;
  const nodesOf = index => {
    if (!model.doc.nodes.has(index)) model.doc.nodes.set(index,[]);
    return model.doc.nodes.get(index);
  };
  function nodeAt(key) {
    const m = key.match(/^\+(\d+)(?:\.(\w+))?$/);
    for (const [index,list] of m ? model.doc.nodes : []) {
      const node = list.find(n => n.id === +m[1]);
      if (node) return {node,index,part:m[2] || ""};
    }
  }
  const expression = n => n.kind === "case" ? statement.writeCase(n) : n.kind === "subquery" ? (n.sql ? "("+n.sql+")" : "") : n.expr.trim();
  const short = (s,n) => s.length > n ? s.slice(0,n)+"…" : s;
  const label = n => n.as || (n.kind === "function" ? short(n.expr.trim(),10) : n.kind === "case" ? "CASE" : messages.subquery) || "ƒ";
  // A CASE branch without its keywords: the expression and the label it
  // gives, plain when it is quoted text. The last branch is a label alone.
  const branches = n => [...n.whens.map((w,i) => ({part:"when"+i,expr:w.when.trim(),then:w.then.trim()})),{part:"else",then:n.otherwise.trim()}].map(b => ({...b,
    then:/^'(?:[^']|'')*'$/.test(b.then) ? b.then.slice(1,-1).replaceAll("''","'") : b.then}));
  // Shortened in the middle: conditions of one CASE often differ at the end.
  const ends = (s,n) => s.length > n ? s.slice(0,Math.floor(n/3))+"…"+s.slice(-Math.ceil(2*n/3)) : s;
  const branchText = b => (b.expr === undefined ? [messages.caseOther,b.then || "…"] : [b.expr || "…",b.then || "…"]).join(": ");
  function branchRow(key, b) {
    const row = treeRow(3,key+"."+b.part,""), name = row.lastChild;
    if (b.expr !== undefined) name.append(el("span",ends(b.expr,27) || "…"));
    name.append(el("span",short(b.then,24) || "…","case-label"));
    // The name starts with the words shown, for speech input, and then
    // gives in full what is shortened.
    const shown = [...name.children].map(n => n.textContent).join(" "), full = branchText(b);
    name.setAttribute("aria-label",shown === full.replace(": "," ") ? shown : shown+" · "+full);
    name.title = branchText(b);
    return row;
  }
  function create(kind) {
    const index = views[model.active] ? model.active : 0, view = views[index];
    const chosen = metadata[select.value], table = view.current() || chosen?.Table || (chosen?.Object === "Table" ? chosen.Name : "");
    if (!table) return hooks.refuse(messages.pickTable);
    const all = nodesOf(index), base = {function:"Expression",case:"Case",subquery:"Subquery"}[kind];
    const names = new Set([...all.map(n => n.as),...(model.core(index)?.items || []).map(i => i.as)]);
    let as = kind === "subquery" ? base : base+1;
    for (let i = 2; names.has(as); i++) as = base+i;
    const node = {id:++serial,kind,table,as,expr:"",sql:"",whens:kind === "case" ? [{when:"",then:""}] : [],otherwise:"",
      checked:kind === "subquery",index:-1,manual:true,expanded:true};
    all.push(node);
    view.open(table);
    draw();
    selectObject("+"+node.id);
    tree.querySelector('[data-object="+'+node.id+'"]')?.scrollIntoView({block:"nearest"});
    if (kind === "subquery") {
      if (!index && !model.source) hooks.source(table);
      openNode(index,node);
    }
    else focusProperty();
  }
  function openNode(index, node) {
    model.enter(index,node);
    hooks.open();
  }
  function writeNode(index, node) {
    const expr = expression(node);
    if (!node.checked && node.index < 0) return draw();
    change(index,node.table,core => {
      const item = {expr,as:node.as.trim()};
      if (node.index >= 0 && core.items[node.index]) core.items.splice(node.index,1,...node.checked && expr ? [item] : []);
      else if (node.checked && expr) core.items.push(item);
    });
  }
  // Matches the query's expressions to the nodes, by name, then by text.
  function reconcile(index, core) {
    const all = nodesOf(index), shown = core ? read(index,core) : [], table = sourceOf(index,core);
    const items = (core?.items || []).map((item,i) => ({...item,i})).filter(({i}) => !shown[i]);
    const free = new Set(all), found = new Map();
    const kindOf = expr => statement.scalar(expr) ? "subquery" : statement.caseParts(expr) ? "case" : "function";
    for (const same of [(n,o) => o.as && n.as.trim() === o.as,(n,o) => expression(n) === o.expr,(n,o) => n.index === o.i]) {
      for (const o of items) {
        if (found.has(o)) continue;
        const node = [...free].find(n => n.table === table && n.kind === kindOf(o.expr) && same(n,o));
        if (node) { free.delete(node); found.set(o,node); }
      }
    }
    for (const o of items) {
      let node = found.get(o);
      if (!node) all.push(node = {id:++serial,kind:kindOf(o.expr),table,as:o.as,expr:"",sql:"",whens:[],otherwise:"",manual:false,expanded:true});
      if (node.as.trim() !== o.as) node.as = o.as;
      node.index = o.i;
      node.checked = true;
      if (expression(node) === o.expr) continue;
      if (node.kind === "case") Object.assign(node,statement.caseParts(o.expr));
      else if (node.kind === "subquery") node.sql = statement.scalar(o.expr);
      else node.expr = o.expr;
    }
    for (const node of free) {
      node.index = -1;
      if (!node.manual) all.splice(all.indexOf(node),1);
      else if (expression(node)) node.checked = false;
    }
    return shown;
  }
  function nodeRows(index, table) {
    const element = el("div");
    for (const node of nodesOf(index).filter(n => n.table === table)) {
      const key = "+"+node.id, check = checkbox(label(node));
      check.checked = node.checked;
      check.onchange = () => {
        node.checked = check.checked;
        node.manual = true;
        selectObject(key);
        writeNode(index,node);
        draw();
      };
      const row = treeRow(2,key,node.kind === "function" ? "ƒ "+label(node) : label(node),check);
      const name = row.lastChild;
      if (node.kind !== "function") name.prepend(icon(node.kind === "case" ? caseIcon : subqueryIcon));
      if (node.kind === "subquery") name.addEventListener("click",() => openNode(index,node));
      element.append(row);
      if (node.kind !== "case") continue;
      const toggle = button(node.expanded ? "−" : "+",() => { node.expanded = !node.expanded; draw(); });
      toggle.classList.add("toggle-btn");
      toggle.setAttribute("aria-label",label(node)+": "+messages.caseBranches);
      toggle.setAttribute("aria-expanded",String(node.expanded));
      toggle.tabIndex = -1;
      row.prepend(toggle);
      if (!node.expanded) continue;
      element.append(...branches(node).map(b => branchRow(key,b)));
    }
    return element;
  }

  function checkbox(name) {
    const check = el("input");
    check.type = "checkbox";
    check.setAttribute("aria-label",name);
    return check;
  }
  function treeRow(level, key, text, check, toggle) {
    const row = el("div",null,"tree-item");
    row.style.paddingLeft = 25*(level-1)+18+"px";
    if (toggle) row.append(toggle);
    if (check) row.append(check);
    const name = button(text,() => selectObject(key));
    name.dataset.object = key;
    row.append(name);
    for (const control of row.children) control.tabIndex = -1;
    return row;
  }

  // One tree of every table, for one part of the query.
  function treeView(container, index) {
    const boxes = new Map(), extras = new Map(), sections = new Map();
    let opened = "";
    const toggled = (root,path,names,check) => {
      if (tick(index,root,path,names,check.checked)) selectObject(names.length > 1 ? path.at(-1).to : (path.at(-1)?.to || root)+"."+names[0]);
      sync();
    };
    // [+] opens the related table below the row, loading it on first use.
    function relation(level, name, build) {
      const holder = el("div");
      holder.hidden = true;
      let content;
      const toggle = button("+",() => open(holder.hidden));
      toggle.classList.add("toggle-btn");
      toggle.setAttribute("aria-label",name);
      function open(on = true) {
        if (on && !content) {
          content = build(level+1);
          holder.append(content.element);
          sync();
        }
        holder.hidden = !on;
        toggle.textContent = on ? "−" : "+";
        toggle.setAttribute("aria-expanded",String(on));
        keepStop();
        return content;
      }
      open(false);
      return {toggle,holder,open};
    }
    function branch(table, root, path = [], level = 2) {
      const {columns,edges} = tables.get(table), element = el("div");
      const openers = new Map(), content = {element,openers};
      const follow = edge => lvl => branch(edge.to,root,[...path,edge],lvl);
      columns.forEach(name => {
        const key = table+"."+name;
        let links = edges.filter(e => !e.reverse && e.pairs.some(p => p.column_name === name));
        const lookup = folded && links.length === 1 && links[0].pairs.length === 1 && isLookup(links[0].to) && links[0];
        if (lookup) {
          // The lookup table's own columns stand in for the key to it.
          const named = lookupColumns(lookup.to), next = [...path,lookup];
          for (const column of named) {
            const id = lookup.to+"."+column, check = checkbox(id);
            boxes.set(check,{path:next,names:[column],root});
            check.onchange = () => toggled(root,next,[column],check);
            const row = treeRow(level,id,named.length > 1 ? lookup.to+" · "+column : lookup.to,check);
            row.title = key+" → "+id;
            element.append(row);
          }
          openers.set(lookup,() => content);
          if (named.length) return;
        }
        const check = checkbox(key);
        boxes.set(check,{path,names:[name],root});
        check.onchange = () => toggled(root,path,[name],check);
        let link;
        if (links.length === 1) {
          link = relation(level,key+" → "+links[0].to,follow(links[0]));
          openers.set(links[0],link.open);
        } else if (links.length) {
          // A column in several foreign keys lists each table it links to.
          link = relation(level,key,lvl => {
            const element = el("div");
            for (const edge of links) related(element,edge,edge.to,lvl,openers);
            return {element};
          });
          for (const edge of links) openers.set(edge,() => { link.open(); return openers.get(edge)(); });
        }
        element.append(treeRow(level,key,name,check,link?.toggle));
        if (link) element.append(link.holder);
      });
      // Checking a related table selects all of its columns.
      function related(parent, edge, name, lvl, map) {
        const node = relation(lvl,name,follow(edge)), check = checkbox(name), next = [...path,edge];
        boxes.set(check,{path:next,names:tables.get(edge.to).columns,root});
        check.onchange = () => toggled(root,next,tables.get(edge.to).columns,check);
        map.set(edge,node.open);
        parent.append(treeRow(lvl,edge.to,name,check,node.toggle),node.holder);
      }
      const back = edges.filter(e => e.reverse);
      for (const edge of back) {
        if (folded && isLink(edge.to)) {
          // Past a link table are the tables it pairs with this one.
          const beyond = tables.get(edge.to).edges.filter(e => !e.reverse && !e.pairs.every(p => edge.pairs.some(q => q.column_name === p.column_name)));
          const inner = new Map();
          for (const next of beyond) {
            const through = [...path,edge,next], node = relation(level,"♦ "+next.to+" · "+edge.to,lvl => branch(next.to,root,through,lvl));
            const check = checkbox("♦ "+next.to+" · "+edge.to);
            boxes.set(check,{path:through,names:tables.get(next.to).columns,root});
            check.onchange = () => toggled(root,through,tables.get(next.to).columns,check);
            inner.set(next,node.open);
            const row = treeRow(level,next.to,"♦ "+next.to,check,node.toggle);
            row.title = edge.to;
            element.append(row,node.holder);
          }
          openers.set(edge,() => ({element,openers:inner}));
          if (beyond.length) continue;
        }
        const several = back.filter(e => e.to === edge.to).length > 1;
        related(element,edge,"♦ "+edge.to+(several ? " · "+edge.pairs.map(p => p.column_name).join(", ") : ""),level,openers);
      }
      return content;
    }
    // Joined tables that no foreign key leads to, by the name the query gives them.
    function joinedRows(core, source) {
      const rows = [];
      for (const j of core ? core.joins : []) {
        if (pathTo(core,j.alias)) continue;
        const names = columnsOf(index,j);
        const toggle = (list,check) => {
          if (change(index,source,c => { edges(c); choose(index,c,j.alias,j.table,list,check.checked,o => o.alias === j.alias); })) selectObject(list.length === 1 && metadata[j.table+"."+list[0]] ? j.table+"."+list[0] : metadata[j.table] ? j.table : model.source);
          sync();
        };
        const all = checkbox("⋈ "+j.alias);
        extras.set(all,{alias:j.alias,names});
        all.onchange = () => toggle(names,all);
        rows.push(treeRow(2,metadata[j.table] ? j.table : "=0","⋈ "+j.alias+(j.table && j.table !== j.alias ? " · "+j.table : ""),all));
        for (const n of names) {
          const check = checkbox(j.alias+"."+n);
          extras.set(check,{alias:j.alias,names:[n]});
          check.onchange = () => toggle([n],check);
          rows.push(treeRow(3,metadata[j.table+"."+n] ? j.table+"."+n : "=0",n,check));
        }
      }
      return rows;
    }
    function build() {
    for (const table of tables.keys()) {
      const body = el("div"), extra = el("div");
      let content;
      const head = button(table,() => { open(table,body.hidden); selectObject(table); });
      head.classList.add("tree-table-header");
      head.dataset.object = table;
      head.tabIndex = -1;
      sections.set(table,{head,extra,show(on) {
        if (on && !content) {
          content = branch(table,table);
          body.append(extra,content.element);
        }
        body.hidden = !on;
        head.setAttribute("aria-expanded",String(on));
        return content;
      }});
      container.append(head,body);
    }
    }
    build();
    // As in FiveQL, opening one table closes the others.
    function open(table, on = true) {
      let content;
      for (const [name,section] of sections) {
        if (name === table) content = section.show(on);
        else if (on) section.show(false);
      }
      opened = on ? table : "";
      sync();
      keepStop();
      return content;
    }
    function sync() {
      const core = model.core(index);
      if (core === undefined) return; // typing: keep the last complete state
      const shown = reconcile(index,core), source = sourceOf(index,core);
      for (const [check,{path,names,root}] of boxes) {
        mark(check,shown,core && root === source && findAlias(core,path),names);
      }
      extras.clear();
      for (const [table,section] of sections) {
        section.head.classList.toggle("active",table === source && !!core?.items.length);
        section.head.hidden = folded && (isLink(table) || isLookup(table)) && table !== source && table !== opened;
        if (section.head.hidden) section.show(false);
        section.extra.replaceChildren(...nodeRows(index,table).childNodes,...table === source ? joinedRows(core,source) : []);
      }
      for (const [check,{alias,names}] of extras) mark(check,shown,alias,names);
    }
    function mark(check, shown, alias, names) {
      const n = !alias ? 0 : names.filter(name => shown.some(f => f && (f.star?.includes(alias) || (f.alias === alias && f.name === name)))).length;
      check.checked = n > 0 && n === names.length;
      check.indeterminate = n > 0 && n < names.length;
    }
    keys(container);
    function keepStop() {
      const current = container.querySelector('[tabindex="0"]');
      if (current?.offsetParent) return;
      if (current) current.tabIndex = -1;
      const next = container.querySelector(".tree-table-header.active") || container.querySelector(".tree-table-header");
      if (next) next.tabIndex = 0;
    }
    // Opens the tree down to every column the query returns, and brings the
    // first one into view when none is. False when a folded table hides one.
    function reach() {
      const core = model.core(index), source = sourceOf(index,core);
      if (!core || !sections.has(source) || !core.from) return true;
      const shown = read(index,core), content = opened === source ? sections.get(source).show(true) : open(source);
      let whole = true;
      for (const f of shown) for (const [alias,names] of !f ? [] : f.star ? f.star.map(a => [a,null]) : [[f.alias,[f.name]]]) {
        const path = pathTo(core,alias);
        if (!path) continue;
        let at = content;
        for (const edge of path) at = at?.openers.get(edge)?.();
        if (names && ![...boxes.values()].some(b => b.root === source && b.names.length === 1 && b.names[0] === names[0] &&
          b.path.length === path.length && b.path.every((e,i) => e === path[i]))) whole = false;
      }
      sync();
      const ticked = [...container.querySelectorAll("input")].filter(n => n.checked && n.offsetParent);
      const view = container.getBoundingClientRect(), seen = n => { const at = n.getBoundingClientRect(); return at.top >= view.top && at.bottom <= view.bottom; };
      if (ticked.length && !ticked.some(seen)) container.scrollTop += ticked[0].getBoundingClientRect().top-view.top-30;
      return whole;
    }
    return {sync,open,keepStop,reach,rebuild() {
      container.replaceChildren();
      boxes.clear();
      sections.clear();
      opened = "";
      build();
    },current:() => opened || sourceOf(index,model.core(index)),
      // Shows the table the query reads.
      reveal(always) {
        const source = sourceOf(index,model.core(index));
        if (source === opened && !always) return;
        if (source) {
          open(source);
          container.scrollTop = sections.get(source).head.offsetTop;
        } else for (const [,section] of sections) section.show(true);
        keepStop();
      }};
  }
  // One Tab stop for a whole tree. Arrow keys move, Right opens and Left closes.
  function keys(container) {
    container.addEventListener("focusin",e => {
      for (const n of container.querySelectorAll('[tabindex="0"]')) n.tabIndex = -1;
      e.target.tabIndex = 0;
    });
    container.addEventListener("keydown",e => {
      const step = {ArrowDown:1,ArrowUp:-1}[e.key], row = e.target.closest(".tree-item");
      if (step) {
        const all = [...container.querySelectorAll("button,input")].filter(n => n.offsetParent);
        let i = all.indexOf(e.target);
        do i += step; while (all[i] && ((row && all[i].closest(".tree-item") === row) || all[i].matches(".toggle-btn")));
        if (step < 0 && all[i]?.closest(".tree-item")) i = all.indexOf(all[i].closest(".tree-item").querySelector("input") || all[i]);
        all[i]?.focus();
      } else if (e.key === "ArrowRight" || e.key === "ArrowLeft") {
        const opener = row ? row.querySelector(".toggle-btn") : e.target;
        if (opener && opener.getAttribute("aria-expanded") === String(e.key === "ArrowLeft")) opener.click();
      } else if (e.key === "Enter" && e.target.type === "checkbox") row.querySelector("[data-object]").click();
      else return;
      e.preventDefault();
    });
  }

  // The panels below the tree, one per part around the innermost SELECT.
  let views = [], shape = "", shownDoc;
  function drawPanels() {
    const parsed = model.parse();
    if (!parsed) return;
    const list = parsed.panels.slice();
    if (model.pending) list.push({mode:model.pending});
    let redrawn = false;
    const next = JSON.stringify(list.map((p,i) => statement.isSet(p) ? p.mode : [p.mode,p.name,model.outputs(i)]));
    if (next !== shape || shownDoc !== model.doc) {
      shape = next;
      panels.replaceChildren();
      views.length = 1;
      list.forEach((p,i) => panels.append(panelView(p,i+1)));
      redrawn = true;
    }
    panels.hidden = !list.length;
    // The panels take room from the tree, so show each query's table again.
    if (redrawn) views.forEach(view => view.reveal?.(true));
    list.forEach((p,i) => views[i+1]?.sync());
  }
  function panelView(panel, index) {
    const view = el("section"), sets = statement.isSet(panel), key = "="+index;
    const divider = el("div",(modes[panel.mode] || panel.mode).toUpperCase(),"panel-divider");
    const head = el("div",null,"panel-head");
    const name = sets ? divider.textContent : panel.name;
    const title = button(name,() => { selectObject(key); activate(index); });
    title.dataset.object = key;
    const close = button("×",() => { model.remove(index); add.focus(); });
    close.setAttribute("aria-label",messages.remove+": "+name);
    head.append(title,close);
    view.setAttribute("aria-label",divider.textContent);
    if (!sets) view.append(divider);
    const grip = sets ? head : divider;
    view.append(head);
    const body = el("div",null,sets ? "panel-tree" : "panel-columns");
    view.append(body);
    resizable(grip,body,(modes[panel.mode] || panel.mode)+" "+index);
    view.addEventListener("focusin",() => activate(index));
    if (sets) {
      views[index] = treeView(body,index);
      return view;
    }
    keys(body);
    const boxes = model.outputs(index-1).map(column => {
      const check = checkbox(panel.name+"."+column);
      check.onchange = () => {
        const core = model.core(index), at = core.items.findIndex(i => model.field(i.expr)?.name === column);
        const star = core.items.findIndex(i => i.expr === "*");
        if (star >= 0) core.items.splice(star,1,...model.outputs(index-1).filter(c => c !== column).map(c => ({expr:quote(c),as:""})));
        else if (check.checked) core.items.push({expr:quote(column),as:""});
        else if (at >= 0 && core.items.length > 1) core.items.splice(at,1);
        model.write(index,core);
        views[index].sync();
      };
      const row = el("label",null,"tree-item");
      row.append(check,column);
      check.tabIndex = -1;
      body.append(row);
      return [column,check];
    });
    if (boxes.length) boxes[0][1].tabIndex = 0;
    views[index] = {sync() {
      const names = (model.core(index)?.items || []).map(i => model.field(i.expr)?.name);
      for (const [column,check] of boxes) check.checked = names.includes("*") || names.includes(column);
    }};
    return view;
  }
  // Dragging a panel's bar sets how tall it may grow. A click that moves a
  // few pixels is still a click. Up and Down do the same from the keyboard.
  const heights = new Map();
  function resizable(grip, body, key) {
    let bar;
    const set = height => {
      heights.set(key,Math.max(26,Math.round(height)));
      body.style.maxHeight = heights.get(key)+"px";
      body.style.overflow = "auto";
      bar?.setAttribute("aria-valuenow",heights.get(key));
    };
    bar = el("span",null,"panel-grip");
    bar.tabIndex = 0;
    bar.setAttribute("role","separator");
    bar.setAttribute("aria-orientation","horizontal");
    bar.setAttribute("aria-label",messages.resize);
    bar.setAttribute("aria-valuemin",26);
    bar.setAttribute("aria-valuenow",26);
    bar.onfocus = () => bar.setAttribute("aria-valuenow",Math.max(26,Math.round(body.offsetHeight)));
    if (heights.has(key)) set(heights.get(key));
    grip.append(bar);
    bar.onkeydown = e => {
      const step = {ArrowDown:26,ArrowUp:-26}[e.key];
      if (!step) return;
      e.preventDefault();
      set(body.offsetHeight+step);
    };
    grip.onpointerdown = e => {
      if (e.button || e.target.closest("button")) return;
      const from = e.clientY, start = body.offsetHeight, stop = new AbortController();
      let moved = false;
      e.preventDefault();
      document.addEventListener("pointermove",m => {
        moved ||= Math.abs(m.clientY-from) > 4;
        if (moved) set(start+m.clientY-from);
      },{signal:stop.signal});
      for (const type of ["pointerup","pointercancel"]) document.addEventListener(type,() => stop.abort(),{signal:stop.signal});
    };
  }
  roots.addEventListener("focusin",() => activate(0));
  function activate(index) {
    if (model.active === index) return;
    model.active = index;
    markActive();
    hooks.active();
  }
  function markActive() {
    const several = panels.childElementCount > 0;
    roots.classList.toggle("editing",several && !model.active);
    [...panels.children].forEach((view,i) => view.classList.toggle("editing",model.active === i+1));
  }
  // Draws the query as it now reads, keeping focus and the selected object.
  function draw() {
    const focus = document.activeElement, row = focus?.closest?.(".tree-item");
    const focusKey = row && tree.contains(row) && row.querySelector("[data-object]")?.dataset.object;
    const kind = focus?.type === "checkbox" ? "input" : focus?.matches?.(".toggle-btn") ? ".toggle-btn" : "[data-object]";
    const key = select.value;
    views[0].sync();
    drawPanels();
    shownDoc = model.doc;
    drafts.replaceChildren(option("=0","▷ "+(model.tab.name || messages.query)));
    for (const list of model.doc.nodes.values()) for (const n of list) {
      const id = "+"+n.id;
      drafts.append(option(id,"┃ "+label(n)));
      if (n.kind === "case") branches(n).forEach(b => drafts.append(option(id+"."+b.part,"┃ "+label(n)+" · "+short(branchText(b),48))));
    }
    (model.parse()?.panels || []).concat(model.pending ? {mode:model.pending} : []).forEach((p,i) =>
      drafts.append(option("="+(i+1),"☰ "+(p.name || modes[p.mode] || p.mode))));
    if (drafts.firstChild) select.append(drafts); else drafts.remove();
    if ([...select.options].some(o => o.value === key)) select.value = key;
    else selectObject(model.source);
    markSelected();
    markActive();
    add.disabled = !model.parse()?.core || !!model.pending;
    if (focusKey && !focus.isConnected) {
      const again = [...tree.querySelectorAll("[data-object]")].find(n => n.dataset.object === focusKey && n.offsetParent);
      again?.closest(".tree-item")?.querySelector(kind)?.focus();
    }
    views[0].keepStop();
  }

  // Search lists matching columns by name or property, with the path of
  // relationships from the selected table, up to three steps away.
  function pathsFrom(start) {
    const paths = new Map([[start,[]]]);
    for (const [table,path] of paths) {
      if (path.length < 3) for (const edge of tables.get(table)?.edges || []) {
        if (!paths.has(edge.to)) paths.set(edge.to,[...path,edge]);
      }
    }
    return paths;
  }
  function highlighted(node, text, term) {
    const at = text.toLowerCase().indexOf(term);
    if (at < 0) node.append(text);
    else node.append(text.slice(0,at),el("mark",text.slice(at,at+term.length)),text.slice(at+term.length));
  }
  function runSearch() {
    const term = search.value.trim().toLowerCase();
    found.replaceChildren();
    found.hidden = !term;
    if (!term) return;
    const chosen = metadata[select.value] || {};
    const scope = chosen.Table || (chosen.Object === "Table" ? chosen.Name : "") || (metadata[select.value] ? "" : model.source);
    const paths = scope && pathsFrom(scope);
    for (const item of Object.values(metadata)) {
      if (item.Object !== "Column") continue;
      const matches = Object.entries(item).filter(([key,value]) => key !== "Object" && String(value).toLowerCase().includes(term));
      if (!matches.length || (paths && !paths.has(item.Table))) continue;
      const path = paths ? paths.get(item.Table) : [];
      const root = scope || item.Table;
      const result = button("",() => reveal(root,path,item.Name));
      [root,...path.map(e => e.to)].forEach((table,depth) => {
        const line = el("span","☰ "+table);
        line.style.paddingLeft = depth*16+"px";
        result.append(line);
      });
      const leaf = el("span","┃ ","leaf");
      leaf.style.paddingLeft = (path.length+1)*16+"px";
      highlighted(leaf,item.Name,term);
      if (!matches.some(([key]) => key === "Name")) {
        const [key,value] = matches[0], note = el("i"," "+key+": ");
        highlighted(note,String(value),term);
        leaf.append(note);
      }
      result.append(leaf);
      found.append(result);
    }
    if (!found.firstChild) found.append(el("p",messages.noMatch));
  }
  function reveal(root, path, name) {
    found.hidden = true;
    let content = views[0].open(root), table = root;
    for (const edge of path) {
      content = content.openers.get(edge)();
      table = edge.to;
    }
    selectObject(table+"."+name);
    const target = [...content.element.children].map(r => r.querySelector(":scope > [data-object]"))
      .find(b => b?.dataset.object === table+"."+name);
    target?.focus();
  }
  search.oninput = runSearch;
  searchArea.onkeydown = e => {
    if (e.key === "Escape") { found.hidden = true; search.focus(); }
    else if (e.key === "Enter" && e.target === search) e.preventDefault();
  };
  document.addEventListener("click",e => { if (!searchArea.contains(e.target)) found.hidden = true; },{signal});

  const observer = new ResizeObserver(() => renderPropBox());
  observer.observe(scroll);
  signal.addEventListener("abort",()=>observer.disconnect(),{once:true});
// Property editor adapted from FiveQL index.html. Original rights retained.
function getSVGObject(attributes) {
	var element;
	for (const [key, value] of Object.entries(attributes)) if (key === 'type') element = document.createElementNS("http://www.w3.org/2000/svg", value);
	for (const [key, value] of Object.entries(attributes)) if (key !== 'type') element.setAttribute(key, value);
	return element;
}
// Attributes whose value is a fixed choice render as a <select> dropdown in the
// Attributes panel instead of a free-text <input>.
var propEnums = {
    Mode: ['Temp Table', 'Temp Table (With)', 'Subquery', 'Union', 'Intersect', 'Except'],
    // CROSS JOIN is deliberately excluded: this app always attaches an ON
    // clause built from the FK/backlink relationship, so a CROSS JOIN would
    // execute identically to INNER JOIN here -- it isn't a meaningfully
    // distinct default for a relationship-driven join.
    'Default Join Type': ['LEFT OUTER JOIN', 'RIGHT OUTER JOIN', 'INNER JOIN', 'FULL OUTER JOIN'],
    LookupTable: ['True', 'False'],
    LinkTable: ['True', 'False']
};

function renderPropBox() {
    const svg = box;
    const padding = 0;
    const headerHeight = 2;
    const rowHeight = 25;
    const propWidth = svg.getBoundingClientRect().width;
    const columnWidths = {
        Property: propWidth * .4,
        Value: propWidth * .6
    };

    const target = propertyTarget();
    const properties = target ? Object.entries(target.data) : [];

    // Calculate total width and height
    const totalWidth = Object.values(columnWidths).reduce((a, b) => a + b, 0);
    const totalHeight = headerHeight + (rowHeight * (properties.length + 1));

    // Set SVG size
    svg.style.height = `${totalHeight+4}px`;
    
    svg.replaceChildren(); // Clear existing content

    // Draw data rows
    properties.forEach((prop, rowIndex) => {
        let [key, value] = prop;
        if (key !== 'Parent') {
        const yPos = padding + headerHeight + (rowHeight * rowIndex);

        // Row background (alternating colors)
        svg.appendChild(getSVGObject({ type: 'rect', x: padding, y: yPos, width: totalWidth, height: rowHeight, fill: rowIndex % 2 === 0 ? '#ffffff' : '#f8f9fa', stroke: '#dee2e6' }));

        // Property name
        svg.appendChild(getSVGObject({ type: 'rect', x: padding, y: yPos, width: columnWidths.Property, height: rowHeight, fill: 'none', stroke: '#dee2e6' }));

        const propText = getSVGObject({
            type: 'text',
            x: padding + 5,
            y: yPos + rowHeight/2 + 5,
            dominantBaseline: 'bottom'
        });
        propText.textContent = key;
        svg.appendChild(propText);

        // Property value - using foreignObject to embed HTML input
        const foreignObject = document.createElementNS("http://www.w3.org/2000/svg", "foreignObject");
        foreignObject.setAttribute("x", padding + columnWidths.Property);
        foreignObject.setAttribute("y", yPos);
        foreignObject.setAttribute("width", columnWidths.Value);
        foreignObject.setAttribute("height", rowHeight);

        let input;
        if (Object.hasOwn(propEnums,key)) {
            input = document.createElement("select");
            const opts = (key === "Mode" && target.choices || propEnums[key]).slice();
            if (/^true$/i.test(value)) value = "True";
            if (value && !opts.includes(value)) opts.unshift(value);
            for (const o of opts) {
                const opt = document.createElement("option");
                opt.value = o;
                opt.textContent = o;
                if (o === value) opt.selected = true;
                input.appendChild(opt);
            }
        } else {
            input = document.createElement("input");
            input.value = value;
        }
        input.style.cssText = `
            width: 100%;
            height: 100%;
            border: none;
            padding: 0 5px;
            background: transparent;
            font-family: Arial, Helvetica, sans-serif;
            font-size: 12px;
        `;

        input.setAttribute("aria-label",key);
        const readOnly = (target.fixed || new Set(["Object","Table"])).has(key);
        input.readOnly = readOnly;
        input.maxLength = 2000;
        if (!readOnly) input.addEventListener(target.live ? "input" : "change",() => target.set(key,input.value));
        foreignObject.appendChild(input);
        svg.appendChild(foreignObject);
        }
    });

    if (!target?.open) return; // only database objects take new attributes

    // Add empty row at bottom
    const emptyRowY = padding + headerHeight + (rowHeight * properties.length);

    // Empty row background
    svg.appendChild(getSVGObject({
        type: 'rect',
        x: padding,
        y: emptyRowY,
        width: totalWidth,
        height: rowHeight,
        fill: properties.length % 2 === 0 ? '#ffffff' : '#f8f9fa',
        stroke: '#dee2e6'
    }));

    // Create a group for the empty property cell and its content
    const emptyPropGroup = document.createElementNS("http://www.w3.org/2000/svg", "g");
    emptyPropGroup.style.cursor = 'pointer';

    // Empty property cell background
    const emptyPropCell = getSVGObject({
        type: 'rect',
        x: padding,
        y: emptyRowY,
        width: columnWidths.Property,
        height: rowHeight,
        fill: 'none',
        stroke: '#dee2e6'
    });

    // Add placeholder text
    const placeholderText = getSVGObject({
        type: 'text',
        x: padding + 5,
        y: emptyRowY + rowHeight/2 + 4,
        dominantBaseline: 'middle',
        fill: '#999'
    });
    placeholderText.textContent = messages.addProperty;

    // Add elements to group
    emptyPropGroup.appendChild(emptyPropCell);
    emptyPropGroup.appendChild(placeholderText);

    // Add click handler for the group
    emptyPropGroup.setAttribute("aria-label",messages.addProperty);
    emptyPropGroup.setAttribute("role","button");
    emptyPropGroup.setAttribute("tabindex","0");
    emptyPropGroup.onkeydown = e => { if (e.key==="Enter") emptyPropGroup.dispatchEvent(new MouseEvent("click")); };
    emptyPropGroup.addEventListener('click' , () => {
        const foreignObject = document.createElementNS("http://www.w3.org/2000/svg", "foreignObject");
        foreignObject.setAttribute("x", padding);
        foreignObject.setAttribute("y", emptyRowY);
        foreignObject.setAttribute("width", columnWidths.Property);
        foreignObject.setAttribute("height", rowHeight);

        const input = document.createElement("input");
        input.style.cssText = `
            width: 100%;
            height: 100%;
            border: none;
            padding: 0 5px;
            background: transparent;
            font-family: Arial, Helvetica, sans-serif;
            font-size: 12px;
        `;

        input.setAttribute('aria-label',messages.addProperty);
        input.addEventListener('blur', (e) => { if (e.target.value.trim()) addNewAttribute(input); });
        input.addEventListener('keypress', (e) => { if (e.key === 'Enter') addNewAttribute(input); });

        foreignObject.appendChild(input);
        svg.replaceChild(foreignObject, emptyPropGroup);
        input.focus();
    });

    svg.appendChild(emptyPropGroup);

    // Empty value cell
    svg.appendChild(getSVGObject({
        type: 'rect',
        x: padding + columnWidths.Property,
        y: emptyRowY,
        width: columnWidths.Value,
        height: rowHeight,
        fill: 'none',
        stroke: '#dee2e6'
    }));
}
  selectObject(model.source || "");
  views[0] = treeView(roots,0);
  // Shows where the query's columns are. One that is folded away opens the eye.
  function reach() {
    if (model.parse() && !views.map(view => view.reach ? view.reach() : true).every(Boolean) && folded) fold(false);
  }
  return {draw,start() {
    views[0].reveal(true);
    draw();
    reach();
    if (!select.value) selectObject(model.source);
  },
  reach,shownAll:() => !folded,showTab:() => selectObject("=0"),
  // Follows a source that typed SQL changed, or another query being opened.
  follow(always) {
    draw();
    views[0].reveal(always);
    selectObject(model.source);
    reach();
  }};
}
