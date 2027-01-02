"use strict";

// A short walk through the query workspace. It points at each area and
// changes nothing in the query.
function queryTour(section, signal) {
  const stops = [["tree",".field-tree"],["views",".query-views"],["criteria",".criteria"],["sorting",".ordering"],["properties",".source-info"],["tabs",".query-head"]];
  const from = document.activeElement, dialog = el("dialog",null,"query-tour");
  const ring = el("div",null,"tour-ring"), arrow = el("div",null,"tour-arrow"), card = el("div",null,"tour-card");
  const title = el("h2"), text = el("p"), count = el("p",null,"muted"), actions = el("div",null,"actions");
  title.id = "tour-title";
  dialog.setAttribute("aria-labelledby",title.id);
  const back = button(messages.previous,() => go(at-1)), next = button(messages.next,() => at === stops.length-1 ? dialog.close() : go(at+1));
  actions.append(button(messages.close,() => dialog.close()),back,next);
  card.append(title,text,count,actions);
  dialog.append(ring,arrow,card);
  let at = 0;
  function go(step) {
    at = step;
    const [name,selector] = stops[at], area = section.querySelector(selector);
    title.textContent = messages["tour."+name];
    text.textContent = messages["tour."+name+".text"];
    count.textContent = messages.tourStep.replace("{step}",at+1).replace("{steps}",stops.length);
    back.disabled = !at;
    next.textContent = at === stops.length-1 ? messages.close : messages.next;
    area.scrollIntoView({block:"nearest"});
    place(area);
    next.focus();
  }
  // The card goes on the side of the area with the most room.
  function place(area) {
    const a = area.getBoundingClientRect(), w = card.offsetWidth, h = card.offsetHeight, gap = 18;
    Object.assign(ring.style,{left:a.left+"px",top:a.top+"px",width:a.width+"px",height:a.height+"px"});
    const room = {right:innerWidth-a.right-w,left:a.left-w,bottom:innerHeight-a.bottom-h,top:a.top-h};
    const side = Object.keys(room).sort((x,y) => room[y]-room[x])[0], across = side === "left" || side === "right";
    const fit = (value,size,limit) => Math.max(8,Math.min(value,limit-size-8));
    const x = fit(side === "right" ? a.right+gap : side === "left" ? a.left-w-gap : a.left+a.width/2-w/2,w,innerWidth);
    const y = fit(side === "bottom" ? a.bottom+gap : side === "top" ? a.top-h-gap : a.top+a.height/2-h/2,h,innerHeight);
    Object.assign(card.style,{left:x+"px",top:y+"px"});
    arrow.dataset.side = side;
    Object.assign(arrow.style,across ? {left:(side === "right" ? x-gap : x+w)+"px",top:y+h/2-gap/2+"px"} : {left:x+w/2-gap/2+"px",top:(side === "bottom" ? y-gap : y+h)+"px"});
  }
  const moved = () => place(section.querySelector(stops[at][1]));
  addEventListener("resize",moved);
  dialog.onclick = e => { if (!card.contains(e.target)) dialog.close(); };
  dialog.onclose = () => {
    removeEventListener("resize",moved);
    dialog.remove();
    if (from?.isConnected) from.focus();
  };
  signal.addEventListener("abort",() => dialog.close(),{once:true});
  document.body.append(dialog);
  dialog.showModal();
  go(0);
}
