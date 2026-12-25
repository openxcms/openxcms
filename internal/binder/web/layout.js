"use strict";

// Keep personal layout preferences separate from the server's catalog.
// Only group identifiers and widths are stored, never reports or settings.
function binderLayout(groups, search, key, language = "en") {
  const labels = {
    en: ["Edit layout", "Done", "Reset layout", "Move earlier", "Move later", "Columns", "This browser could not save the layout."],
    es: ["Editar diseño", "Listo", "Restablecer diseño", "Mover antes", "Mover después", "Columnas", "Este navegador no pudo guardar el diseño."]
  }[language];
  const panel = document.createElement("div");
  panel.className = "layout-tools";
  function control(parent, label, action) {
    const b = document.createElement("button");
    b.type = "button";
    b.className = "control";
    b.textContent = label;
    b.onclick = action;
    parent.append(b);
    return b;
  }
  const toggle = control(panel, labels[0], () => {
    editing = !editing;
    toggle.textContent = labels[editing ? 1 : 0];
    reset.hidden = !editing;
    search.disabled = editing;
    render();
  });
  toggle.id = "edit-layout";
  const reset = control(panel, labels[2], () => {
    prefs = [];
    save();
    render();
  });
  reset.hidden = true;
  const status = document.createElement("span");
  status.setAttribute("role", "status");
  panel.append(status);
  groups.before(panel);

  let editing = false, originals = [], prefs = [];
  try {
    const saved = JSON.parse(localStorage.getItem(key));
    if (Array.isArray(saved)) prefs = saved.filter(p => typeof p?.id === "string");
  } catch { /* Storage may be disabled. */ }

  function save() {
    try {
      localStorage.setItem(key, JSON.stringify(prefs));
      status.textContent = "";
    } catch {
      status.textContent = labels[6];
    }
  }
  function record() {
    const current = Array.from(groups.children, frame => ({
      id: frame.dataset.group, columns: Number(frame.dataset.columns)
    }));
    prefs = current.concat(prefs.filter(p => !current.some(c => c.id === p.id)));
    save();
  }
  function render() {
    const rank = f => prefs.findIndex(p => p.id === f.dataset.group) + 1 || Infinity;
    const sorted = originals.slice().sort((a,b) => rank(a) - rank(b));
    groups.replaceChildren(...sorted);
    for (const frame of sorted) {
      frame.querySelector(".layout-tools")?.remove();
      const pref = prefs.find(p => p.id === frame.dataset.group);
      const max = Math.min(4, frame.querySelectorAll(".tile").length);
      frame.dataset.columns = Math.min(max, [1,2,3,4].includes(pref?.columns) ? pref.columns : 2);
      if (!editing) continue;
      const tools = document.createElement("div");
      tools.className = "layout-tools";
      const name = frame.querySelector("h2").textContent;
      for (const earlier of [true, false]) {
        const move = control(tools, earlier ? "←" : "→", () => {
          const other = earlier ? frame.previousElementSibling : frame.nextElementSibling;
          if (!other) return;
          if (earlier) other.before(frame);
          else other.after(frame);
          record();
          move.focus();
        });
        move.title = labels[earlier ? 3 : 4] + " · " + name;
        move.setAttribute("aria-label", move.title);
      }
      const label = document.createElement("label");
      label.textContent = labels[5] + " ";
      const width = document.createElement("select");
      width.setAttribute("aria-label", labels[5] + " · " + name);
      for (let i = 1; i <= max; i++) width.add(new Option(i, i));
      width.value = frame.dataset.columns;
      width.onchange = () => {
        frame.dataset.columns = width.value;
        record();
      };
      label.append(width);
      tools.append(label);
      frame.querySelector(".tiles").before(tools);
    }
  }
  return function refresh() {
    originals = Array.from(groups.querySelectorAll(".frame"));
    panel.hidden = !!search.value.trim() || !originals.length;
    if (!panel.hidden) render();
  };
}
