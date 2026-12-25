"use strict";

function scheduleEditor(form, report, clone) {
  if (!catalog.admin || (!clone && !report.owner)) return () => undefined;
  const plan = clone ? null : report.schedule;
  const box = el("fieldset");
  box.id = "schedule";
  box.append(el("legend",messages.delivery),el("p",messages.deliveryHelp,"muted"));
  if (!catalog.methods.includes("email")) box.append(el("p",messages.mailUnavailable,"muted"));
  const fields = el("div",null,"actions");
  box.append(fields);
  form.append(box);
  function control(key,node) {
    node.id = "schedule-"+key;
    const label = el("label",messages[key],"text-field");
    label.append(node);
    fields.append(label);
    return node;
  }
  function select(key,choices,initial) {
    const node = control(key,el("select"));
    for (const [value,title] of choices) node.append(option(value,title,value===initial));
    return node;
  }
  const choices = keys => keys.map(k => [k,messages[k]]);
  const method = select("method",choices(["off",...catalog.methods]),plan?.frequency==="now" && report.lastSent ? "off" : plan?.method);
  if (!catalog.methods.includes("email")) {
    const email = option("email",messages.email,plan?.method==="email");
    email.disabled = true;
    method.append(email);
  }
  const frequency = select("frequency",choices(["daily","weekly","monthly","now"]),plan?.frequency || "monthly");
  const ordinal = select("ordinal",[1,2,3,4,5,-1].map(i => [i,messages["week"+i]]),plan?.ordinal ?? 2);
  const days = new Intl.DateTimeFormat(lang,{weekday:"long",timeZone:"UTC"});
  const weekday = select("weekday",Array.from({length:7},(_,i) => [i,days.format(Date.UTC(2023,0,1+i))]),plan?.weekday ?? 1);
  const at = control("at",el("input"));
  at.type = "time";
  at.value = plan?.at || "09:00";
  at.parentElement.append(" "+catalog.zone);
  function update() {
    const off = method.value === "off";
    frequency.parentElement.hidden = off;
    ordinal.parentElement.hidden = off || frequency.value !== "monthly";
    weekday.parentElement.hidden = off || !["weekly","monthly"].includes(frequency.value);
    at.parentElement.hidden = off || frequency.value === "now";
    at.required = !at.parentElement.hidden;
  }
  frequency.onchange = method.onchange = update;
  update();
  return () => method.value==="off" ? undefined : {
    method:method.value,frequency:frequency.value,at:at.value || "09:00",
    weekday:Number(weekday.value),ordinal:frequency.value==="monthly" ? Number(ordinal.value) : 0
  };
}
