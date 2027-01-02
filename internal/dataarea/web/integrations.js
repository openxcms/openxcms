"use strict";

// An integration's page (ADR 0053): five tabs for one direction. Hashes are
// #outgoing/<id>/<tab> and #incoming/<id>/<tab>. Tabs keep their contents
// while the page is open, so moving between them loses no edits.
const pageTabs = {
  outgoing:["dashboard","definition","target","schedule","analytics"],
  incoming:["dashboard","definition","source","schedule","analytics"],
};
let integrationOpen;

function integrationAddress(hash) {
  const [direction,id,tab = "dashboard",extra] = hash.split("/");
  if (!Object.hasOwn(pageTabs,direction) || !id || extra !== undefined || !pageTabs[direction].includes(tab)) return null;
  return {direction,id,tab,key:direction+"/"+id};
}

async function integrationPage(at, signal) {
  const {direction,id} = at;
  const out = direction === "outgoing";
  const service = catalog.integrations.find(i => i.id === id && i.directions.includes(direction));
  const copy = out && catalog.copies.find(c => c.id === id && c.integration);
  if (!service && !copy) throw 404;
  const url = "data/integrations/" + id + "/" + direction;
  let state = await request(url,null,signal);
  if (signal.aborted) return;
  const editable = !copy || copy.canEdit;
  main.replaceChildren();
  const back = el("a","← " + messages.back);
  back.href = "#";
  main.append(back);
  heading(service ? service.title : copy.name);
  const kind = el("p",messages[direction+"One"],"muted");
  if (copy) {
    const results = el("a",messages.openResults);
    results.href = "#" + id;
    kind.append(" · ",results);
  }
  main.append(kind);

  const strip = el("div",null,"page-tabs");
  strip.setAttribute("role","tablist");
  strip.setAttribute("aria-label",messages.pageTabs);
  const root = el("div",null,"integration-page");
  const tabs = pageTabs[direction], panels = {}, buttons = {};
  for (const name of tabs) {
    const tab = button(messages["tab."+name],() => { location.hash = at.key + "/" + name; },"page-"+name);
    tab.className = "";
    tab.setAttribute("role","tab");
    tab.setAttribute("aria-controls","panel-"+name);
    tab.onkeydown = event => {
      const step = {ArrowRight:1,ArrowLeft:-1}[event.key];
      const next = event.key === "Home" ? 0 : event.key === "End" ? tabs.length-1 : step ? (tabs.indexOf(name)+step+tabs.length)%tabs.length : -1;
      if (next < 0) return;
      event.preventDefault();
      buttons[tabs[next]].focus();
      buttons[tabs[next]].click();
    };
    strip.append(tab);
    const panel = el("div");
    panel.id = "panel-"+name;
    panel.setAttribute("role","tabpanel");
    panel.setAttribute("aria-labelledby",tab.id);
    root.append(panel);
    buttons[name] = tab;
    panels[name] = panel;
  }
  main.append(strip,root);

  const party = () => state.parts.party.body;
  const plan = () => state.parts.schedule.body;
  const definition = () => copy ? {source:copy.template,sql:copy.sql} : state.parts.definition.body;
  const sourceName = name => catalog.items.find(i => i.id === name)?.label || name;
  const revised = part => part.revision ? messages.publishedOn.replace("{revision}",part.revision).replace("{date}",format(part.changedAt,"datetime")) : "";

  // publish saves one part over the revision its editor started from, and
  // shows what the server refused, at its field. It returns the new revision.
  async function publish(part, revision, body, error) {
    error.textContent = "";
    const response = await fetch(api+url+"/"+part,{method:"POST",signal,headers:{"Content-Type":"application/json"},
      body:JSON.stringify({revision,body})});
    if (response.ok) {
      const saved = await response.json();
      await reload();
      return saved;
    }
    error.textContent = response.status === 409 ? messages.conflict : response.status === 400 ? messages.checkField : messages.failed;
    if (response.status === 400) {
      const field = $("field-"+(await response.json()).field);
      if (field) {
        error.textContent = messages.checkField + " " + field.dataset.label;
        field.focus();
      }
    }
    return 0;
  }
  // Each open editor keeps the revision it started from. One without changes
  // is built again when someone else has published since.
  const editors = {};
  async function reload() {
    state = await request(url,null,signal);
    for (const [name,e] of Object.entries(editors)) {
      if (panels[name].hidden && !e.changed() && state.parts[e.part].revision !== e.revision) {
        delete editors[name];
        panels[name].replaceChildren();
      }
    }
    for (const [name,build] of [["dashboard",dashboardTab],["analytics",analyticsTab]]) {
      if (panels[name].childElementCount) build(panels[name]);
    }
  }

  function field(form, name, label, value, props = {}) {
    const box = el("label",label,"page-field");
    const node = el(props.options ? "select" : "input");
    if (props.options) for (const [key,title] of props.options) node.append(option(key,title,key === value));
    else {
      node.type = props.type || "text";
      node.value = value ?? "";
    }
    for (const key of ["min","max","maxLength","required","placeholder"]) if (props[key] != null) node[key] = props[key];
    node.id = "field-"+name;
    node.dataset.label = label;
    box.append(node);
    if (props.help) {
      const help = el("small",props.help,"muted");
      help.id = node.id+"-help";
      node.setAttribute("aria-describedby",help.id);
      box.append(help);
    }
    form.append(box);
    return node;
  }
  function group(form, legend) {
    const set = el("fieldset");
    set.append(el("legend",legend));
    form.append(set);
    return set;
  }
  // partForm adds the save bar: nothing to save until something changes.
  function partForm(panel, part, form, read, label) {
    form.className = "page-form";
    const error = el("p",null,"error"), done = el("p",null,"muted");
    error.setAttribute("role","alert");
    done.setAttribute("role","status");
    const save = el("button",messages.saveOnly,"control primary");
    save.type = "submit";
    const bar = el("div",null,"actions");
    bar.append(save,done);
    form.append(error,bar);
    let clean = JSON.stringify(read());
    const mine = {part,revision:state.parts[part].revision,changed:() => JSON.stringify(read()) !== clean};
    editors[panel.id.slice(6)] = mine;
    const update = () => {
      const changed = JSON.stringify(read()) !== clean;
      save.disabled = !changed || !editable;
      if (label) save.textContent = changed ? label : messages.saveOnly;
      if (changed) done.textContent = "";
    };
    form.addEventListener("input",update);
    form.addEventListener("change",update);
    form.onsubmit = async event => {
      event.preventDefault();
      const body = read();
      save.disabled = true;
      try {
        const saved = await publish(part,mine.revision,body,error);
        if (saved) {
          mine.revision = saved;
          clean = JSON.stringify(body);
          done.textContent = revised(state.parts[part]);
        }
      } catch { if (!signal.aborted) error.textContent = messages.failed; }
      update();
    };
    done.textContent = revised(state.parts[part]);
    update();
    panel.replaceChildren(form);
  }

  function describeDefinition() {
    const d = definition();
    if (!d) return messages[out ? "noQuery" : "noProcess"];
    return out ? messages.queryOn.replace("{source}",sourceName(d.source)) : messages.consumedBy.replace("{process}",d.process);
  }
  function describeParty() {
    const p = party();
    if (!p) return [messages[out ? "noTarget" : "noSource"]];
    const how = messages["how."+direction+"."+p.mechanism].replace("{host}",p.host).replace("{path}",p.path)
      .replace("{endpoint}",p.endpoint).replace("{email}",p.email).replace("{hours}",format(p.expiresHours,"number"));
    return [p.organization,how,[p.contact,p.email].filter(Boolean).join(" · ")].filter(Boolean);
  }
  function describeNext() {
    if (!state.nextRun) return "";
    const text = messages.runNext + ": " + format(state.nextRun,"datetime");
    return state.attempt > 1 ? text + " · " + messages.attemptOf.replace("{attempt}",state.attempt).replace("{attempts}",plan().attempts) : text;
  }

  function dashboardTab(panel) {
    const cards = el("div",null,"page-cards");
    const about = lang === "es" && service && messages["about."+id] || service?.summary || messages.savedAbout;
    function card(tab, title, lines) {
      const box = el("section",null,"card");
      const head = el("h2"), link = el("a",title);
      link.href = "#" + at.key + "/" + tab;
      head.append(link);
      box.append(head,...lines.filter(Boolean).map((line,i) => el("p",line,i ? "muted" : null)));
      cards.append(box);
      return box;
    }
    card("definition",messages.description,[about,describeDefinition(),copy ? "" : revised(state.parts.definition)]);
    card(tabs[2],messages["tab."+tabs[2]],describeParty());
    card("schedule",messages["tab.schedule"],plan() ? [scheduleText(plan()),retryText(plan()),describeNext()] : [messages.noSchedule]);
    const box = card("analytics",messages["tab.analytics"],[]);
    box.classList.add("wide");
    runFigures(box,state.runs);
    if (state.runs.length) runChart(box,messages.timeChart,groupRuns(state.runs).slice(0,24),"took");
    panel.replaceChildren(cards);
  }

  function definitionTab(panel) {
    if (copy) {
      if (!editable) {
        const text = el("pre",copy.sql,"card");
        panel.replaceChildren(el("p",messages.readOnly,"muted"),text);
        return;
      }
      editor({...copy,page:{panel,reset() { panel.replaceChildren(); definitionTab(panel); },async saved() {
        catalog.copies = (await loadCatalog(signal)).copies;
        Object.assign(copy,catalog.copies.find(c => c.id === id));
        await reload();
        definitionTab(panel);
      }}},catalog.reports[copy.template],false,copy.mode,signal);
      return;
    }
    if (out) {
      const page = {
        panel, part:"definition", key:at.key, title:service.title, changed:() => false,
        reset() {
          page.revision = state.parts.definition.revision;
          page.published = definition();
          newDefinition(true,signal,id,page.published?.source,"",{sql:page.published?.sql},page);
        },
        async publish(body, error) {
          const saved = await publish("definition",page.revision,body,error);
          if (!saved) return "";
          page.revision = saved;
          page.published = body;
          return revised(state.parts.definition);
        },
      };
      editors.definition = page;
      page.reset();
      return;
    }
    const form = el("form");
    const set = group(form,messages["tab.definition"]);
    const process = field(set,"process",messages.process,definition()?.process,{required:true,maxLength:200,help:messages.processHelp});
    partForm(panel,"definition",form,() => ({process:process.value.trim()}),messages.publish);
  }

  function partyTab(panel) {
    const p = party() || {mechanism:out ? "sftp" : "rest"};
    const form = el("form");
    const who = group(form,messages[out ? "recipient" : "sender"]);
    const organization = field(who,"organization",messages.organization,p.organization,{required:true,maxLength:200});
    const contact = field(who,"contact",messages.contact,p.contact,{maxLength:200,help:messages.contactHelp});
    const email = field(who,"email",messages.contactEmail,p.email,{type:"email",maxLength:254});
    const how = group(form,messages.mechanism);
    const mechanism = field(how,"mechanism",messages.mechanism,p.mechanism,{options:(out ? ["sftp","link"] : ["rest","sftp"]).map(m => [m,messages["mechanism."+m]])});
    const text = {}, add = (box,name,props) => { text[name] = field(box,name,messages[name],p[name],props); };
    const sftp = group(form,messages["mechanism.sftp"]);
    p.port ||= 22;
    add(sftp,"host",{required:true,maxLength:253,placeholder:"sftp.example.org"});
    add(sftp,"port",{type:"number",min:1,max:65535,required:true});
    add(sftp,"path",{required:true,maxLength:500,placeholder:"/inbound"});
    add(sftp,"username",{required:true,maxLength:100});
    const rest = out ? null : group(form,messages["mechanism.rest"]);
    if (rest) {
      add(rest,"endpoint",{type:"url",required:true,maxLength:500,placeholder:"https://"});
      add(rest,"auth",{options:["oauth","mtls","key"].map(a => [a,messages["auth."+a]])});
    }
    const secret = group(form,messages.credentialGroup);
    add(secret,"credential",{required:true,maxLength:200,placeholder:"kv/partner/client",help:messages.credentialHelp});
    const link = out ? group(form,messages["mechanism.link"]) : null;
    if (link) {
      p.expiresHours ||= 72;
      link.append(el("p",messages.linkSent,"muted"));
      add(link,"expiresHours",{type:"number",min:1,max:720,required:true});
    }
    function update() {
      for (const [set,shown] of [[sftp,mechanism.value === "sftp"],[rest,mechanism.value === "rest"],[link,mechanism.value === "link"],[secret,mechanism.value !== "link"]]) {
        if (set) set.hidden = set.disabled = !shown;
      }
      email.required = mechanism.value === "link";
    }
    mechanism.addEventListener("change",update);
    update();
    if (service) {
      const settings = el("a",messages.connectionSettings);
      settings.href = "../config/#" + id;
      form.append(settings);
    }
    partForm(panel,"party",form,() => {
      const body = {organization:organization.value.trim(),contact:contact.value.trim(),email:email.value.trim(),mechanism:mechanism.value};
      for (const [name,node] of Object.entries(text)) {
        if (!node.closest("fieldset").disabled) body[name] = node.type === "number" ? Number(node.value) : node.value.trim();
      }
      return body;
    });
  }

  function scheduleTab(panel) {
    const s = plan() || {frequency:"off",at:"09:00",weekday:1,ordinal:1,retry:false,attempts:3,wait:5,backoff:false};
    const form = el("form");
    const when = group(form,messages.when);
    const frequency = field(when,"frequency",messages.runFrequency,s.frequency,{options:["off","hourly","daily","weekly","monthly"].map(f => [f,messages[f]])});
    const minute = field(when,"minute",messages.minute,s.frequency === "hourly" ? Number(s.at.slice(3)) : 0,{type:"number",min:0,max:59,required:true});
    const ordinal = field(when,"ordinal",messages.ordinal,String(s.ordinal || 1),{options:[1,2,3,4,5,-1].map(i => [String(i),messages["week"+i]])});
    const weekday = field(when,"weekday",messages.weekday,String(["weekly","monthly"].includes(s.frequency) ? s.weekday : 1),{options:[0,1,2,3,4,5,6].map(i => [String(i),weekdayName(i)])});
    const time = field(when,"at",messages.at,["off","hourly"].includes(s.frequency) ? "09:00" : s.at,{type:"time",required:true});
    when.append(el("p",messages.zoneNote.replace("{zone}",catalog.zone),"muted"));
    const failure = group(form,messages.failure);
    const check = (name,label,value) => {
      const box = el("label",null,"page-check"), node = el("input");
      node.type = "checkbox";
      node.checked = value;
      node.id = "field-"+name;
      node.dataset.label = label;
      box.append(node,label);
      failure.append(box);
      return node;
    };
    const retry = check("retry",messages.retry,s.retry);
    const attempts = field(failure,"attempts",messages.attempts,s.retry ? s.attempts : 3,{type:"number",min:2,max:10,required:true,help:messages.attemptsHelp});
    const hours = s.wait >= 60 && s.wait % 60 === 0;
    const wait = field(failure,"wait",messages.wait,hours ? s.wait/60 : s.wait || 5,{type:"number",min:1,max:1440,required:true});
    const unit = field(failure,"unit",messages.waitUnit,hours ? "60" : "1",{options:[["1",messages.minutes],["60",messages.hours]]});
    const backoff = check("backoff",messages.backoff,s.backoff);
    const summary = el("p");
    summary.id = "schedule-summary";
    summary.setAttribute("aria-live","polite");
    form.append(summary);
    function read() {
      const f = frequency.value, r = retry.checked && f !== "off";
      return {frequency:f,at:f === "hourly" ? "00:"+String(Number(minute.value)).padStart(2,"0") : f === "off" ? "" : time.value,
        weekday:["weekly","monthly"].includes(f) ? Number(weekday.value) : 0,ordinal:f === "monthly" ? Number(ordinal.value) : 0,
        retry:r,attempts:r ? Number(attempts.value) : 1,wait:r ? Number(wait.value)*Number(unit.value) : 0,backoff:r && backoff.checked};
    }
    function update() {
      const f = frequency.value;
      const show = (node,shown) => { node.disabled = !shown; node.parentElement.hidden = !shown; };
      show(minute,f === "hourly");
      show(ordinal,f === "monthly");
      show(weekday,["weekly","monthly"].includes(f));
      show(time,["daily","weekly","monthly"].includes(f));
      failure.hidden = f === "off";
      for (const node of [attempts,wait,unit,backoff]) show(node,retry.checked && f !== "off");
      wait.max = unit.value === "60" ? 24 : 1440;
      wait.parentElement.firstChild.data = wait.dataset.label = messages[backoff.checked ? "firstWait" : "wait"];
      const now = read();
      summary.textContent = form.checkValidity() ? [scheduleText(now),f === "off" ? "" : retryText(now)].filter(Boolean).join(" ") : "";
    }
    form.addEventListener("input",update);
    form.addEventListener("change",update);
    update();
    partForm(panel,"schedule",form,read);
  }

  function analyticsTab(panel) {
    panel.replaceChildren();
    runFigures(panel,state.runs);
    if (!state.runs.length) return;
    const runs = groupRuns(state.runs);
    const charts = el("div",null,"charts");
    panel.append(charts);
    const card = () => { const box = el("section",null,"card"); charts.append(box); return box; };
    dayChart(card(),runs);
    runChart(card(),messages.timeChart,runs.slice(0,40),"took");
    runChart(card(),messages.recordsChart,runs.slice(0,40),"records");
    const reasons = card();
    reasons.append(el("h2",messages.problems));
    const failed = state.runs.filter(r => !r.succeeded);
    const list = el("dl",null,"reasons");
    for (const problem of ["unreachable","timeout","refused"]) {
      list.append(el("dt",messages["problem."+problem]),el("dd",format(failed.filter(r => r.problem === problem).length,"number")));
    }
    reasons.append(list);
    panel.append(el("h2",messages.recentRuns));
    const wrap = el("div",null,"scroll");
    wrap.tabIndex = 0;
    wrap.setAttribute("role","region");
    wrap.setAttribute("aria-label",messages.recentRuns);
    const table = el("table"), head = table.createTHead().insertRow(), body = table.createTBody();
    for (const key of ["scheduled","attempt","outcome","took","records","problem"]) {
      const th = el("th",messages["run."+key]);
      th.scope = "col";
      head.append(th);
    }
    for (const r of state.runs.slice(0,100)) {
      const tr = body.insertRow();
      for (const value of [format(r.due,"datetime"),r.attempt,(r.succeeded ? "✓ " : "× ")+messages[r.succeeded ? "succeeded" : "failedRun"],
        duration(seconds(r)),r.succeeded ? format(r.records,"number") : "—",r.problem ? messages["problem."+r.problem] : ""]) tr.insertCell().textContent = value;
    }
    wrap.append(table);
    panel.append(wrap);
  }

  const build = {dashboard:dashboardTab,definition:definitionTab,target:partyTab,source:partyTab,schedule:scheduleTab,analytics:analyticsTab};
  function show(name) {
    for (const tab of tabs) {
      const on = tab === name;
      buttons[tab].setAttribute("aria-selected",String(on));
      buttons[tab].tabIndex = on ? 0 : -1;
      panels[tab].hidden = !on;
    }
    if (!panels[name].childElementCount) build[name](panels[name]);
    else if (["dashboard","analytics"].includes(name)) reload().catch(() => {}); // newer runs, if any
  }
  integrationOpen = {key:at.key,root,show};
  show(at.tab);
}

function weekdayName(i) {
  return new Intl.DateTimeFormat(lang,{weekday:"long",timeZone:"UTC"}).format(Date.UTC(2023,0,1+i));
}
function scheduleText(s) {
  if (s.frequency === "off") return messages.offText;
  const [hour,minute] = s.at.split(":").map(Number);
  const time = new Intl.DateTimeFormat(lang,{hour:"numeric",minute:"2-digit",timeZone:"UTC"}).format(Date.UTC(2023,0,1,hour,minute));
  return messages["text."+s.frequency].replace("{minute}",minute).replace("{time}",time)
    .replace("{weekday}",weekdayName(s.weekday)).replace("{ordinal}",messages["ord"+s.ordinal]);
}
function retryText(s) {
  if (s.frequency === "off") return "";
  if (!s.retry) return messages.noRetry;
  const waits = Array.from({length:s.attempts-1},(_,i) => duration(60*s.wait*(s.backoff ? 2**i : 1)));
  if (!s.backoff) return messages.retryEvery.replace("{attempts}",s.attempts).replace("{wait}",waits[0]);
  return messages.retryBackoff.replace("{attempts}",s.attempts).replace("{waits}",new Intl.ListFormat(lang,{type:"conjunction"}).format(waits));
}
function duration(total) {
  const units = [["day",86400],["hour",3600],["minute",60],["second",1]];
  const parts = [];
  for (const [unit,size] of units) {
    const n = Math.floor(total/size);
    total -= n*size;
    if (n) parts.push(n.toLocaleString(lang,{style:"unit",unit,unitDisplay:"short"}));
  }
  return parts.join(" ") || (0).toLocaleString(lang,{style:"unit",unit:"second",unitDisplay:"short"});
}
const seconds = r => (Date.parse(r.finished)-Date.parse(r.started))/1000;

// groupRuns joins the attempts of each scheduled run, newest first. A run
// succeeded if its last attempt did.
function groupRuns(attempts) {
  const runs = new Map();
  for (const a of attempts) {
    if (!runs.has(a.due)) runs.set(a.due,{due:a.due,ok:a.succeeded,took:seconds(a),records:a.records,attempts:a.attempt});
  }
  return [...runs.values()];
}

function runFigures(box, attempts) {
  if (!attempts.length) {
    box.append(el("p",messages.noRuns));
    return;
  }
  const runs = groupRuns(attempts), ok = runs.filter(r => r.ok);
  const times = ok.map(r => r.took).sort((a,b) => a-b);
  const figures = el("div",null,"figures");
  for (const [key,value] of [["figure.last",(runs[0].ok ? "✓ " : "× ")+messages[runs[0].ok ? "succeeded" : "failedRun"]],
    ["figure.rate",format(ok.length/runs.length,"percent")],["figure.failed",format(runs.length-ok.length,"number")],
    ["figure.time",times.length ? duration(times[Math.floor(times.length/2)]) : "—"],["figure.repeats",format(attempts.filter(a => a.attempt > 1).length,"number")]]) {
    const card = el("div",messages[key],"card");
    card.append(el("strong",value));
    if (key === "figure.last") card.append(el("span",format(runs[0].due,"datetime"),"muted"));
    figures.append(card);
  }
  box.append(el("p",messages.runsShown.replace("{runs}",format(runs.length,"number")).replace("{date}",format(runs.at(-1).due,"date")),"muted"),figures);
  if (attempts.some(a => a.simulated)) box.append(el("p",messages.simulated,"simulated"));
}

function runChart(box, title, runs, key) {
  columns(box,title,[...runs].reverse().map(r => ({
    label:format(r.due,"date"), parts:[{ok:r.ok,value:key === "records" && !r.ok ? 0 : r[key]}], failed:!r.ok,
    tip:[format(r.due,"datetime"),messages[r.ok ? "succeeded" : "failedRun"],key === "took" ? duration(r.took) : messages.recordCount.replace("{count}",format(r.records,"number")),
      r.attempts > 1 ? messages.afterAttempts.replace("{attempts}",r.attempts) : ""],
  })),key === "took" ? duration : n => format(n,"number"));
}

function dayChart(box, runs) {
  const days = new Map(), key = new Intl.DateTimeFormat("en-CA",{timeZone:catalog.zone});
  for (const r of [...runs].reverse()) {
    const day = key.format(new Date(r.due));
    const d = days.get(day) || {ok:0,failed:0};
    d[r.ok ? "ok" : "failed"]++;
    days.set(day,d);
  }
  columns(box,messages.dayChart,[...days].slice(-14).map(([day,d]) => ({
    label:format(day,"date"), parts:[{ok:true,value:d.ok},{ok:false,value:d.failed}],
    tip:[format(day,"date"),messages.succeeded+" "+d.ok,messages.failedRun+" "+d.failed],
  })),n => format(n,"number"));
}

// columns draws a column chart. Color shows the outcome, and a × marks each
// failed run, so the outcome never rests on color alone.
function columns(box, title, points, unit) {
  const W = 560, H = 190, left = 62, bottom = 24, top = 16;
  const most = Math.max(1,...points.map(p => p.parts.reduce((sum,part) => sum+part.value,0)));
  const max = niceTop(most,unit === duration);
  const y = v => H-bottom-(H-bottom-top)*v/max;
  const step = (W-left)/points.length, width = Math.min(24,Math.max(2,step-2));
  const figure = el("figure",null,"run-chart");
  const caption = el("figcaption");
  const legend = el("span",null,"legend");
  for (const ok of [true,false]) legend.append(el("i",null,ok ? "ok" : "failed"),messages[ok ? "succeeded" : "failedRun"]);
  caption.append(el("h2",title),legend);
  const chart = svg("svg",{viewBox:`0 0 ${W} ${H}`,role:"img"});
  const failed = points.filter(p => p.parts.some(part => !part.ok && (part.value || p.failed))).length;
  chart.setAttribute("aria-label",title+". "+messages.chartAlt.replace("{count}",points.length).replace("{from}",points[0].label).replace("{to}",points.at(-1).label).replace("{failed}",failed));
  for (const v of [0,max/2,max]) {
    if (unit !== duration && v % 1) continue;
    chart.append(svg("line",{x1:left,x2:W,y1:y(v),y2:y(v),class:"grid"}));
    const text = svg("text",{x:left-6,y:y(v)+4,"text-anchor":"end"});
    text.textContent = v ? unit(v) : "0";
    chart.append(text);
  }
  const tip = el("div",null,"run-tip");
  tip.hidden = true;
  points.forEach((p,i) => {
    const x = left+i*step+(step-width)/2;
    const g = svg("g",{class:"column"});
    let base = 0;
    const drawn = p.parts.filter(part => part.value);
    drawn.forEach((part,k) => {
      const bottomY = y(base)-(k ? 2 : 0), topY = Math.min(y(base+part.value),bottomY-1), r = k === drawn.length-1 ? Math.min(4,width/2,bottomY-topY) : 0;
      g.append(svg("path",{class:part.ok ? "ok" : "failed",d:`M${x} ${bottomY}V${topY+r}q0 ${-r} ${r} ${-r}h${width-2*r}q${r} 0 ${r} ${r}V${bottomY}Z`}));
      base += part.value;
    });
    if (p.failed) {
      const mark = svg("text",{x:x+width/2,y:y(base)-3,"text-anchor":"middle"});
      mark.textContent = "×";
      g.append(mark);
    }
    g.append(svg("rect",{x:left+i*step,y:0,width:step,height:H-bottom,class:"hit"}));
    g.addEventListener("pointerenter",() => {
      tip.replaceChildren(...p.tip.filter(Boolean).map((line,k) => el(k ? "span" : "strong",line)));
      tip.hidden = false;
      const at = chart.getBoundingClientRect().width*(left+(i+.5)*step)/W;
      tip.style.left = Math.max(0,Math.min(at-tip.offsetWidth/2,figure.clientWidth-tip.offsetWidth))+"px";
    });
    chart.append(g);
  });
  chart.addEventListener("pointerleave",() => { tip.hidden = true; });
  for (const [i,anchor] of points.length > 1 ? [[0,"start"],[points.length-1,"end"]] : [[0,"start"]]) {
    const text = svg("text",{x:i ? W : left,y:H-6,"text-anchor":anchor});
    text.textContent = points[i].label;
    chart.append(text);
  }
  figure.append(caption,chart,tip);
  box.append(figure);
}
function niceTop(n, time) {
  const steps = time ? [10,20,30,60,120,180,300,600,1200,1800,3600] : [2,4,10,20,40,60,80,100,200,400,1000,2000,4000,10000];
  return steps.find(s => s >= n) || n;
}
