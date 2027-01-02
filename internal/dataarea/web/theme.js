"use strict";
// The theme the user chose in the workspace, or here. Loaded before the page
// draws, so it never flashes the other one.
const themeKey = "openxcms.theme"; // brand.ThemeKey
function applyTheme(theme) {
  if (!["dark","light"].includes(theme)) return;
  const root = document.documentElement;
  // Backgrounds would fade while the text has already changed.
  root.classList.add("switching");
  root.dataset.theme = theme;
  for (const n of document.querySelectorAll(".control,.tile")) getComputedStyle(n).backgroundColor;
  root.classList.remove("switching");
  document.dispatchEvent(new Event("openxcms:theme"));
}
function setTheme(theme) {
  applyTheme(theme);
  try { localStorage.setItem(themeKey,theme); } catch { /* this page only */ }
}
try { applyTheme(localStorage.getItem(themeKey)); } catch { /* storage blocked */ }
addEventListener("storage",e => { if (e.key === themeKey) applyTheme(e.newValue); });
