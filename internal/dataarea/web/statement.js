"use strict";

// Reads a SELECT into its clauses and writes it back. The editor and its
// worker share this file. Text that a clause does not break down any further
// is kept exactly as written, so no expression is lost on the way.
const statement = (() => {
  const TOKEN = /\s+|--[^\n]*|\/\*[\s\S]*?\*\/|'(?:[^']|'')*'|"(?:[^"]|"")*"|`(?:[^`]|``)*`|\[[^\]]*\]|[\p{L}_][\p{L}\p{N}_$]*|\d+(?:\.\d*)?(?:[eE][+-]?\d+)?|<>|<=|>=|!=|==|\|\||[\s\S]/gu;
  const KEYWORDS = new Set(("SELECT DISTINCT ALL FROM WHERE GROUP HAVING WINDOW ORDER LIMIT OFFSET JOIN INNER LEFT RIGHT FULL OUTER CROSS NATURAL ON USING AS AND OR NOT " +
    "IN IS NULL LIKE GLOB BETWEEN CASE WHEN THEN ELSE END UNION INTERSECT EXCEPT INTO ASC DESC BY EXISTS COLLATE WITH ESCAPE TRUE FALSE ISNULL NOTNULL").split(" "));

  // Tokens carry their nesting: parentheses, and CASE … END.
  function tokens(text) {
    const list = [];
    let depth = 0;
    for (const m of text.matchAll(TOKEN)) {
      const t = m[0];
      if (/^(\s|--|\/\*)/.test(t)) continue;
      const word = /^[\p{L}_]/u.test(t) && list.at(-1)?.text !== "." ? t.toUpperCase() : "";
      if (t === ")" || word === "END") depth--;
      if (depth < 0 || /^['"`[]$/.test(t)) return null;
      list.push({text:t,word,depth,start:m.index,end:m.index+t.length});
      if (t === "(" || word === "CASE") depth++;
    }
    return depth ? null : list;
  }
  const stripComments = text => text.replace(TOKEN,t => /^(--|\/\*)/.test(t) ? " " : t);
  const isName = t => !!t && (/^["`[]/.test(t.text) || (/^[\p{L}_]/u.test(t.text) && !KEYWORDS.has(t.word)));
  const unquote = s => /^["`]/.test(s) ? s.slice(1,-1).replaceAll(s[0]+s[0],s[0]) : /^[['[]/.test(s) ? s.slice(1,-1) : s;
  const quote = s => /^[\p{L}_][\p{L}\p{N}_]*$/u.test(s) && !KEYWORDS.has(s.toUpperCase()) ? s : '"'+s.replaceAll('"','""')+'"';

  // Splits text at tokens outside any nesting. at() says how many tokens
  // from i form a separator.
  function split(text, at) {
    const list = tokens(text);
    if (!list) return null;
    const parts = [], marks = [];
    let start = 0;
    for (let i = 0; i < list.length; i++) {
      const n = list[i].depth ? 0 : at(list,i);
      if (!n) continue;
      parts.push(text.slice(start,list[i].start).trim());
      marks.push(list.slice(i,i+n).map(t => t.word || t.text).join(" "));
      start = list[i+n-1].end;
      i += n-1;
    }
    parts.push(text.slice(start).trim());
    return {parts,marks};
  }
  const commas = text => split(text,(l,i) => l[i].text === "," ? 1 : 0)?.parts || [];
  // AND belongs to BETWEEN when one is still open.
  function booleans(text) {
    let between = 0;
    return split(text,(l,i) => {
      if (l[i].word === "BETWEEN") between++;
      if (l[i].word === "AND" && between) { between--; return 0; }
      return ["AND","OR"].includes(l[i].word) ? 1 : 0;
    });
  }

  function item(text) {
    const l = tokens(text);
    const last = l?.at(-1), prior = l?.at(-2);
    if (l?.length > 2 && prior.word === "AS" && !prior.depth) return {expr:text.slice(0,prior.start).trim(),as:unquote(last.text)};
    if (l?.length > 1 && !last.depth && isName(last) && (isName(prior) || prior.word === "END" || /^([)'\d])/.test(prior.text))) {
      return {expr:text.slice(0,last.start).trim(),as:unquote(last.text)};
    }
    return {expr:text,as:""};
  }
  function tableRef(text) {
    const l = tokens(text);
    if (!l?.length) return null;
    let i = 0, ref;
    if (l[0].text === "(") {
      const close = l.findIndex((t,n) => n && !t.depth && t.text === ")");
      ref = {table:"",sub:text.slice(l[0].end,l[close].start).trim()};
      i = close+1;
    } else if (isName(l[0])) {
      ref = {table:unquote(l[0].text),sub:""};
      i = 1;
    } else return null;
    if (l[i]?.word === "AS") i++;
    ref.alias = l[i] ? unquote(l[i].text) : ref.table;
    return l.length > i+1 || (l[i] && !isName(l[i])) ? null : ref;
  }
  const JOINS = {"JOIN":"INNER JOIN","INNER JOIN":"INNER JOIN","LEFT JOIN":"LEFT OUTER JOIN","RIGHT JOIN":"RIGHT OUTER JOIN","FULL JOIN":"FULL OUTER JOIN",",":"CROSS JOIN"};
  function joins(text) {
    const parts = split(text,(l,i) => {
      if (l[i].text === ",") return 1;
      let n = i;
      while (["NATURAL","LEFT","RIGHT","FULL","INNER","CROSS","OUTER"].includes(l[n]?.word)) n++;
      return l[n]?.word === "JOIN" ? n-i+1 : 0;
    });
    const from = parts && tableRef(parts.parts[0]);
    if (!from) return null;
    const list = [];
    for (let i = 1; i < parts.parts.length; i++) {
      const on = split(parts.parts[i],(l,n) => ["ON","USING"].includes(l[n].word) ? 1 : 0);
      const ref = on.parts.length < 3 && tableRef(on.parts[0]);
      if (!ref) return null;
      const type = parts.marks[i-1];
      list.push({...ref,type:JOINS[type] || type,on:on.marks[0] === "ON" ? on.parts[1] : "",using:on.marks[0] === "USING" ? on.parts[1] : ""});
    }
    return {from,joins:list};
  }

  const CLAUSES = {FROM:"from",WHERE:"where","GROUP BY":"group",HAVING:"having",WINDOW:"window","ORDER BY":"order",LIMIT:"limit",INTO:"into"};
  // One SELECT without WITH, UNION or a second statement. Null when it is not complete.
  function select(text) {
    const cut = split(text,(l,i) => {
      if (l[i].word === "FROM" && l[i-1]?.word === "DISTINCT" && i > 1) return 0; // IS DISTINCT FROM
      if (["GROUP","ORDER"].includes(l[i].word)) return l[i+1]?.word === "BY" ? 2 : 0;
      return Object.hasOwn(CLAUSES,l[i].word) ? 1 : 0;
    });
    const head = cut?.parts[0].match(/^SELECT\b\s*(DISTINCT\b|ALL\b)?\s*([\s\S]*)$/i);
    if (!head) return null;
    const core = {distinct:(head[1] || "").toUpperCase(),items:commas(head[2]).map(item),into:"",from:null,joins:[],where:"",group:"",having:"",window:"",order:"",limit:""};
    for (let i = 0; i < cut.marks.length; i++) {
      const key = CLAUSES[cut.marks[i]], value = cut.parts[i+1];
      if (!value) return null;
      if (key === "from") {
        const all = joins(value);
        if (!all) return null;
        Object.assign(core,all);
      } else core[key] = value;
    }
    return core.items.every(i => i.expr) ? core : null;
  }
  function writeSelect(c) {
    if (!c.items.length) return "";
    const ref = r => r.sub ? "(\n"+r.sub+"\n)"+(r.alias ? " AS "+quote(r.alias) : "") : quote(r.table)+(r.alias && r.alias !== r.table ? " AS "+quote(r.alias) : "");
    return "SELECT "+(c.distinct ? c.distinct+" " : "")+c.items.map(i => i.expr+(i.as ? " AS "+quote(i.as) : "")).join(", ")+
      (c.into ? "\nINTO "+c.into : "")+(c.from ? "\nFROM "+ref(c.from) : "")+
      c.joins.map(j => "\n"+j.type+" "+ref(j)+(j.on ? " ON "+j.on : j.using ? " USING "+j.using : "")).join("")+
      ["where","group","having","window","order","limit"].map(key =>
        c[key] ? "\n"+Object.keys(CLAUSES).find(k => CLAUSES[k] === key)+" "+c[key] : "").join("");
  }

  const statements = text => split(stripComments(text),(l,i) => l[i].text === ";" ? 1 : 0)?.parts.filter(Boolean);
  // Takes INTO name out of a statement that fills a temporary table.
  function intoTable(text) {
    const l = tokens(text), i = l ? l.findIndex(t => !t.depth && t.word === "INTO") : -1;
    if (i < 0 || !isName(l[i+1])) return null;
    return {name:unquote(l[i+1].text),text:(text.slice(0,l[i].start).trimEnd()+"\n"+text.slice(l[i+1].end).trimStart()).trim()};
  }
  function addInto(text, name) {
    const l = tokens(text);
    const main = l.findIndex(t => !t.depth && t.word === "SELECT");
    const at = l.find((t,i) => i > main && !t.depth && ["FROM","WHERE","ORDER","LIMIT","UNION","INTERSECT","EXCEPT"].includes(t.word))?.start ?? text.length;
    return text.slice(0,at).trimEnd()+"\nINTO "+quote(name)+"\n"+text.slice(at);
  }
  function withParts(text) {
    const l = tokens(text);
    if (l?.[0]?.word !== "WITH") return {ctes:[],body:text};
    const ctes = [];
    for (let i = 1;;) {
      const start = i;
      if (!isName(l[i])) return null;
      const open = l.findIndex((t,n) => n > i && !t.depth && t.text === "(" && l[n-1].word !== l[i].word);
      const close = l.findIndex((t,n) => n > open && !t.depth && t.text === ")");
      if (open !== i+2 || l[i+1].word !== "AS" || close < 0) return null;
      ctes.push({name:unquote(l[start].text),text:text.slice(l[open].end,l[close].start).trim()});
      i = close+1;
      if (l[i]?.text !== ",") return l[i] ? {ctes,body:text.slice(l[i].start)} : null;
      i++;
    }
  }
  const SETS = ["UNION","UNION ALL","INTERSECT","EXCEPT"];
  const compound = text => split(text,(l,i) => l[i].word === "UNION" && l[i+1]?.word === "ALL" ? 2 : SETS.includes(l[i].word) ? 1 : 0);
  const title = op => op.toLowerCase().replace(/\b\w/g,c => c.toUpperCase());
  const isSet = panel => SETS.includes(panel.mode.toUpperCase());

  // A whole query is one SELECT with panels around it, innermost first. A
  // panel is a set operation with a second SELECT, or a temporary table,
  // CTE or subquery that the next SELECT reads. What does not come apart
  // this way stays whole in prefix or in a clause.
  function parse(text) {
    const pre = statements(text);
    if (!pre) return null;
    if (!pre.length) return {prefix:"",core:null,panels:[]};
    let body = pre.pop();
    const temps = pre.map(intoTable);
    if (temps.some(t => !t)) return null;
    const panels = [];
    for (;;) {
      const w = withParts(body);
      if (!w) return panels.length ? null : opaque(body,temps);
      const sets = compound(w.body);
      if (!sets) return null;
      const wrap = b => w.ctes.length ? "WITH "+w.ctes.map(c => quote(c.name)+" AS (\n"+c.text+"\n)").join(", ")+"\n"+b : b;
      if (sets.marks.length) {
        const right = select(sets.parts.at(-1));
        if (!right) return null;
        const {order,limit} = right;
        right.order = right.limit = "";
        panels.unshift({mode:title(sets.marks.at(-1)),core:right,order,limit});
        body = wrap(sets.parts.slice(0,-1).map((p,i) => (i ? "\n"+sets.marks[i-1]+"\n" : "")+p).join(""));
        continue;
      }
      const core = select(w.body);
      if (!core) return null;
      const reads = name => name && !core.joins.length && core.from?.table === name;
      if (core.from?.sub && !core.joins.length && core.from.alias) {
        panels.unshift({mode:"Subquery",name:core.from.alias,core});
        body = wrap(core.from.sub);
      } else if (reads(w.ctes.at(-1)?.name)) {
        const {name,text} = w.ctes.pop();
        panels.unshift({mode:"Temp Table (With)",name,core});
        body = wrap(text);
      } else if (!w.ctes.length && reads(temps.at(-1)?.name)) {
        const temp = temps.pop();
        panels.unshift({mode:"Temp Table",name:temp.name,core});
        body = temp.text;
      } else {
        return {prefix:temps.map(t => addInto(t.text,t.name)+";\n").join("")+wrap(""),core,panels};
      }
    }
  }
  // WITH RECURSIVE and column lists run as typed, but have no panels.
  function opaque(body, temps) {
    const l = tokens(body);
    const at = l?.find((t,i) => i && !t.depth && t.word === "SELECT")?.start;
    const core = at && !compound(body.slice(at))?.marks.length && select(body.slice(at));
    return core ? {prefix:temps.map(t => addInto(t.text,t.name)+";\n").join("")+body.slice(0,at),core,panels:[]} : null;
  }
  function write(doc) {
    let text = doc.core ? doc.prefix+writeSelect(doc.core) : "";
    if (!text) return "";
    for (const p of doc.panels) {
      const all = statements(text), last = all.pop(), before = all.map(s => s+";\n").join("");
      if (isSet(p)) {
        const right = writeSelect(p.core);
        if (right) text = before+last+"\n"+p.mode.toUpperCase()+"\n"+right+(p.order ? "\nORDER BY "+p.order : "")+(p.limit ? "\nLIMIT "+p.limit : "");
      } else {
        const outer = {...p.core,from:{table:p.name,alias:p.name,sub:""}};
        if (p.mode === "Subquery") text = before+writeSelect({...outer,from:{table:"",alias:p.name,sub:last}});
        else if (p.mode === "Temp Table") text = before+addInto(last,p.name)+";\n"+writeSelect(outer);
        else text = before+"WITH "+quote(p.name)+" AS (\n"+last+"\n)\n"+writeSelect(outer);
      }
    }
    return text+";";
  }

  // CASE WHEN … THEN … [ELSE …] END, or null. CASE x WHEN … has no rows of its own.
  function caseParts(expr) {
    const m = expr.trim().match(/^CASE\b([\s\S]*)\bEND$/i);
    const cut = m && split(m[1],(l,i) => ["WHEN","THEN","ELSE"].includes(l[i].word) ? 1 : 0);
    if (!cut || cut.parts[0] || !cut.marks.length) return null;
    const whens = [];
    let otherwise = "";
    for (let i = 0; i < cut.marks.length; i++) {
      const value = cut.parts[i+1];
      if (cut.marks[i] === "ELSE" && i === cut.marks.length-1) otherwise = value;
      else if (cut.marks[i] !== (i%2 ? "THEN" : "WHEN")) return null;
      else if (i%2) whens.at(-1).then = value;
      else whens.push({when:value,then:""});
    }
    return whens.length && whens.every(w => w.when && w.then) ? {whens,otherwise} : null;
  }
  function writeCase({whens,otherwise}) {
    const full = whens.filter(w => w.when.trim() && w.then.trim());
    return !full.length ? "" : "CASE"+full.map(w => " WHEN "+w.when.trim()+" THEN "+w.then.trim()).join("")+
      (otherwise.trim() ? " ELSE "+otherwise.trim() : "")+" END";
  }
  // (SELECT …) as a value, or "".
  function scalar(expr) {
    const l = tokens(expr);
    return l?.length > 3 && l[0].text === "(" && ["SELECT","WITH"].includes(l[1].word) && l.findIndex((t,i) => i && !t.depth) === l.length-1 ?
      expr.trim().slice(1,-1).trim() : "";
  }
  // Rewrites plain names, leaving strings, qualified names and calls alone.
  function rename(text, f) {
    const l = tokens(text);
    if (!l) return text;
    let out = "", at = 0;
    l.forEach((t,i) => {
      if (!isName(t) || l[i-1]?.text === "." || [".","("].includes(l[i+1]?.text)) return;
      out += text.slice(at,t.start)+f(unquote(t.text),t.text);
      at = t.end;
    });
    return out+text.slice(at);
  }
  // Whether text reads a column through this table name or alias.
  const uses = (text, alias) => !!tokens(text)?.some((t,i,l) => l[i+1]?.text === "." && unquote(t.text) === alias);
  // Every name in the text, to find the tables it reads.
  const names = text => new Set((tokens(stripComments(text)) || []).filter(isName).map(t => unquote(t.text)));

  return {parse,write,select,writeSelect,statements,intoTable,commas,booleans,caseParts,writeCase,scalar,rename,uses,names,quote,unquote,tokens,isSet};
})();
