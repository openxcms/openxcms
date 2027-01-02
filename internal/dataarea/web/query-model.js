"use strict";

// The query being edited. Its SQL text is the only state: every tick, node,
// criterion or sort reads the text, changes one part and writes it again, and
// typed SQL is read the same way. Part 0 is the innermost SELECT. Each panel
// around it adds a part: the second SELECT of a UNION, INTERSECT or EXCEPT, or
// the SELECT that reads a temporary table, CTE or subquery.
function queryModel(tables, source, text, changed) {
  let made = 0;
  const newDoc = (source,text,link,name = "") => ({id:++made,source,text,link,name,nodes:new Map(),active:0,pending:""});
  const root = newDoc(source,text,null);
  // The definition being edited comes first. The others are open beside it.
  const tabs = [root];
  let doc = root;
  const blank = table => ({distinct:"",items:[],into:"",from:{table,alias:table,sub:""},joins:[],where:"",group:"",having:"",window:"",order:"",limit:""});
  const refs = core => core?.from ? [core.from,...core.joins] : [];

  // The column names one table of a part offers, and those a query returns.
  function columns(d, index, alias) {
    const core = coreAt(d,index), ref = refs(core).find(r => r.alias === alias);
    if (!ref) return [];
    const panel = d.panels[index-1];
    if (panel && !statement.isSet(panel) && ref === core.from) return outputs(d,index-1);
    if (ref.sub) {
      const sub = statement.parse(ref.sub);
      return sub ? outputs(sub,sub.panels.length) : [];
    }
    return tables.get(ref.table)?.columns || [];
  }
  function coreAt(d, index) {
    return index ? d.panels[index-1]?.core : d.core;
  }
  function outputs(d, index) {
    while (index && statement.isSet(d.panels[index-1])) index--;
    const core = coreAt(d,index);
    return (core?.items || []).flatMap(i => {
      if (i.as) return [i.as];
      const f = field(i.expr);
      if (f?.name === "*") return refs(core).filter(r => !f.alias || r.alias === f.alias).flatMap(r => columns(d,index,r.alias));
      return [f ? f.name : i.expr];
    });
  }
  // name, alias.name, * or alias.*, else null.
  function field(expr) {
    const l = statement.tokens(expr), name = l?.at(-1);
    if (!l || ![1,3].includes(l.length) || (l.length === 3 && l[1].text !== ".")) return null;
    if (name.text !== "*" && !/^[\p{L}_"`[]/u.test(name.text)) return null;
    return {alias:l.length === 3 ? statement.unquote(l[0].text) : "",name:statement.unquote(name.text)};
  }

  // SQL names match in any letter case. The editor compares them as the
  // schema writes them, so typed names take that form when they are read.
  const lower = new Map([...tables.keys()].map(t => [t.toLowerCase(),t]));
  function normal(d) {
    for (const core of d ? [d.core,...d.panels.map(p => p.core)] : []) {
      const list = refs(core), alias = new Map(), own = new Map();
      for (const r of list) {
        const table = lower.get(r.table.toLowerCase());
        if (table && table !== r.table) {
          if (r.alias === r.table) r.alias = table;
          r.table = table;
        }
        alias.set(r.alias.toLowerCase(),r);
        for (const c of tables.get(r.table)?.columns || []) own.set(c.toLowerCase(),c);
      }
      const fix = text => {
        const l = text && statement.tokens(text);
        if (!l) return text;
        let out = "", at = 0;
        l.forEach((t,i) => {
          if (!/^[\p{L}_"`[]/u.test(t.text) || l[i+1]?.text === "(") return;
          const name = statement.unquote(t.text), key = name.toLowerCase(), dotted = l[i-1]?.text === "." && l[i-2];
          const exact = l[i+1]?.text === "." ? alias.get(key)?.alias :
            !dotted ? own.get(key) : tables.get(alias.get(statement.unquote(dotted.text).toLowerCase())?.table)?.columns.find(c => c.toLowerCase() === key);
          if (!exact || exact === name || l[i-1]?.word === "AS") return;
          out += text.slice(at,t.start)+statement.quote(exact);
          at = t.end;
        });
        return out+text.slice(at);
      };
      for (const i of core?.items || []) i.expr = fix(i.expr);
      for (const j of core?.joins || []) { j.on = fix(j.on); j.using = fix(j.using); }
      if (core) {
        const named = new Set(core.items.map(i => i.as)), clause = key => {
          // A result column's own name wins in these.
          if (core[key] && ![...named].some(n => n && own.has(n.toLowerCase()) && own.get(n.toLowerCase()) !== n)) core[key] = fix(core[key]);
        };
        for (const key of ["where","group","having","order"]) clause(key);
      }
    }
    return d;
  }
  const parse = () => normal(statement.parse(doc.text));
  function set(text) {
    doc.text = text;
    // A subquery's text belongs to its column in the query it came from.
    for (let d = doc; d.link; d = d.link.doc) {
      const {doc:parent,part,node} = d.link;
      node.sql = d.text.replace(/;\s*$/,"");
      node.checked = true;
      const p = statement.parse(parent.text);
      if (!p) break;
      const core = coreAt(p,part) || (part ? null : p.core = blank(parent.source));
      if (!core) break;
      const at = core.items.findIndex(i => i.as === node.as && statement.scalar(i.expr));
      const item = {expr:"("+node.sql+")",as:node.as};
      if (at < 0 && node.sql) core.items.push(item);
      else if (at >= 0) core.items.splice(at,1,...node.sql ? [item] : []);
      parent.text = statement.write(p);
    }
  }
  // Sort terms that name a result column keep working outside the SELECT.
  const outside = (order, names) => statement.commas(order).filter(term => names.includes(field(term.replace(/\s+(ASC|DESC)$/i,""))?.name));
  const movable = (order, names) => outside(order,names).length === statement.commas(order).length;
  function moveSort(from, to, names) {
    to.order = from.order && outside(from.order,names).join(", ");
    to.limit = from.limit;
    from.order = from.limit = "";
  }
  const sorted = d => d.panels.length ? statement.isSet(d.panels.at(-1)) ? d.panels.at(-1) : d.panels.at(-1).core : d.core;

  // Applies a change to the parsed query and writes it. A SELECT that reads
  // another keeps all of its columns when it had all of them before.
  function edit(change) {
    const d = parse();
    if (!d) return false;
    const before = new Map(d.panels.map((p,i) => [p,outputs(d,i)]));
    if (change(d) === false) return false;
    const last = d.panels.at(-1);
    if (last && statement.isSet(last) && !last.core.items.length) {
      d.panels.pop();
      const to = sorted(d);
      to.order ||= last.order;
      to.limit ||= last.limit;
      doc.pending = last.mode;
    }
    d.panels.forEach((p,i) => {
      if (statement.isSet(p) || !before.has(p)) return;
      const old = before.get(p), now = outputs(d,i);
      const shown = p.core.items.map(item => field(item.expr)?.name);
      if (shown.includes("*")) return;
      const all = old.every(name => shown.includes(name));
      p.core.items = p.core.items.filter((_,n) => !shown[n] || now.includes(shown[n]) || !old.includes(shown[n]));
      if (all || !p.core.items.length) {
        for (const name of now) if (!shown.includes(name)) p.core.items.push({expr:statement.quote(name),as:""});
      }
    });
    set(statement.write(d));
    changed();
    return true;
  }

  return {
    tables,field,refs,blank,
    get text() { return doc.text; },
    get main() { return root.text; },
    get source() { return doc.source; },
    set source(table) { doc.source = table; },
    get doc() { return doc; },
    get root() { return root; },
    get tabs() { return tabs; },
    // The tab a query is in: a subquery belongs to the one it came from.
    get tab() { let d = doc; while (d.link) d = d.link.doc; return d; },
    open(name, text = "") {
      const from = statement.parse(text)?.core?.from?.table || "";
      tabs.push(doc = newDoc(lower.get(from.toLowerCase()) || "",text,null,name));
      return doc;
    },
    // Closing a tab goes to the one after it, or else before it.
    close(tab) {
      const at = tabs.indexOf(tab);
      if (at < 1) return;
      const current = this.tab === tab;
      tabs.splice(at,1);
      if (current) doc = tabs[Math.min(at,tabs.length-1)];
    },
    get active() { return Math.min(doc.active,(parse()?.panels.length || 0)+(doc.pending ? 1 : 0)); },
    set active(index) { doc.active = index; },
    get pending() { return doc.pending; },
    parse,edit,
    type(text) { set(text); changed(true); },
    // One part's SELECT: undefined while the SQL is incomplete, null when empty.
    core(index) {
      const d = parse();
      return d ? coreAt(d,index) || null : undefined;
    },
    columns(index, alias) {
      const d = parse();
      return d ? columns(d,index,alias) : [];
    },
    outputs(index) {
      const d = parse();
      return d ? outputs(d,index ?? d.panels.length) : [];
    },
    // order, when given, becomes the sort of the whole query.
    write(index, core, order) {
      return edit(d => {
        if (!index) d.core = core;
        else if (d.panels[index-1]) d.panels[index-1].core = core;
        else if (d.core && core.items.length) {
          const panel = {mode:doc.pending,core,order:"",limit:""};
          moveSort(sorted(d),panel,outputs(d,d.panels.length));
          d.panels.push(panel);
          doc.pending = "";
        }
        if (order !== undefined && sorted(d)) sorted(d).order = order;
      });
    },
    order() {
      const d = parse();
      return d ? sorted(d)?.order || "" : "";
    },
    add(mode) {
      if (statement.isSet({mode})) {
        if (!parse()?.core) return;
        doc.pending = mode;
        doc.active = parse().panels.length+1;
        return changed();
      }
      edit(d => {
        if (!d.core) return false;
        const names = outputs(d,d.panels.length), taken = d.panels.map(p => p.name);
        let name = "TempTable";
        for (let i = 2; taken.includes(name); i++) name = "TempTable"+i;
        // The sort moves out with the result, unless a limit depends on it.
        const outer = blank(name), inner = sorted(d);
        if (inner.order && !inner.limit && movable(inner.order,names)) moveSort(inner,outer,names);
        d.panels.push({mode,name,core:{...outer,items:[...new Set(names)].map(n => ({expr:statement.quote(n),as:""}))}});
      });
    },
    remove(index) {
      doc.active = 0;
      for (const key of doc.nodes.keys()) if (key >= index) doc.nodes.delete(key);
      const d = parse();
      if (doc.pending && index > (d?.panels.length || 0)) {
        doc.pending = "";
        return changed();
      }
      edit(d => {
        const [gone] = d.panels.splice(index-1,1);
        if (index > d.panels.length && statement.isSet(gone)) {
          const to = sorted(d);
          to.order ||= gone.order;
          to.limit ||= gone.limit;
        }
      });
    },
    panel(index, values) {
      return edit(d => {
        const p = d.panels[index-1];
        if (values.name && d.panels.some(o => o !== p && o.name === values.name)) return false;
        const old = p.name;
        Object.assign(p,values);
        if (values.name) p.core = rename(p.core,old,values.name);
      });
    },
    // Opens a scalar subquery as a query of its own, and returns to the outer one.
    enter(part, node) {
      const from = statement.parse(node.sql || "")?.core?.from?.table || "";
      node.doc ||= newDoc(from,node.sql ? node.sql+";" : "",{doc,part,node});
      node.doc.link = {doc,part,node};
      if (node.doc.text.replace(/;\s*$/,"") !== node.sql) node.doc.text = node.sql ? node.sql+";" : "";
      doc = node.doc;
    },
    show(d) { doc = d; }
  };
  function rename(core, from, to) {
    const fix = text => {
      const l = statement.tokens(text) || [];
      let out = "", at = 0;
      l.forEach((t,i) => {
        if (l[i+1]?.text !== "." || statement.unquote(t.text) !== from) return;
        out += text.slice(at,t.start)+statement.quote(to);
        at = t.end;
      });
      return out+text.slice(at);
    };
    for (const key of ["where","group","having","order"]) core[key] = fix(core[key]);
    core.items = core.items.map(i => ({...i,expr:fix(i.expr)}));
    core.from = {table:to,alias:to,sub:""};
    return core;
  }
}
