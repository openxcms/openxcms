// OPEN x CMS public portal. The search page (?q= for results; ?case=, ?party=,
// ?hearing=, or ?po= for a record) and the advanced search page. Everything
// shown comes from the public API; record text is set as text, never as HTML.
(() => {
  'use strict';
  const cfg = JSON.parse(document.getElementById('portal-config').textContent);
  const API = (cfg.apiBase || '') + '/api/v1/public/';
  const root = cfg.root || '';
  const main = document.getElementById('main');

  // ---------------------------------------------------------------- text
  const msg = (key, args = {}) => (cfg.messages[key] || key).replace(/\{(\w+)\}/g, (_, k) => (k in args ? String(args[k]) : ''));
  const kindLabel = k => msg('kind.' + k);
  const county = c => (c ? msg('county', { county: c }) : '');
  const dateFmt = new Intl.DateTimeFormat(cfg.lang, { dateStyle: 'medium', timeZone: 'UTC' });
  const dateTimeFmt = new Intl.DateTimeFormat(cfg.lang, { dateStyle: 'medium', timeStyle: 'short', timeZone: cfg.timeZone });
  // A local date (YYYY-MM-DD) is a calendar day, not an instant.
  const day = s => {
    const m = /^(\d{4})-(\d{2})-(\d{2})$/.exec(s || '');
    return m ? dateFmt.format(new Date(Date.UTC(+m[1], +m[2] - 1, +m[3]))) : '';
  };
  const when = s => { const d = new Date(s); return isNaN(d) ? '' : dateTimeFmt.format(d); };
  const join = parts => parts.filter(Boolean).join(' · ');

  // ---------------------------------------------------------------- DOM
  function h(tag, attrs, ...kids) {
    const n = document.createElement(tag);
    for (const [k, v] of Object.entries(attrs || {})) {
      if (v == null || v === false) continue;
      if (k === 'class') n.className = v; else n.setAttribute(k, v === true ? '' : v);
    }
    for (const k of kids.flat()) if (k != null && k !== false) n.append(k instanceof Node ? k : String(k));
    return n;
  }
  const recordHref = (kind, id) => `${root}?${kind}=${encodeURIComponent(id)}`;
  const link = (kind, id, text) => h('a', { href: recordHref(kind, id) }, text);
  const nw = (...kids) => h('span', { class: 'nowrap' }, ...kids); // dates and counties in tables

  async function get(path) {
    const r = await fetch(API + path, { headers: { Accept: 'application/json' }, credentials: 'omit' });
    if (r.status === 404) return null;
    if (!r.ok) throw new Error('HTTP ' + r.status);
    return r.json();
  }

  // subtitle describes a search hit in one line.
  function subtitle(x) {
    switch (x.kind) {
      case 'case': return join([x.caseNumber, x.type, x.status, msg('filed', { date: day(x.date) }), county(x.county)]);
      case 'party': {
        let s = msg('roleIn', { role: x.role, case: x.caseNumber });
        if (x.more) s += ' ' + msg('andMore', { n: x.more });
        return join([s, county(x.county)]);
      }
      case 'hearing': return join([when(x.date), x.caption, x.caseNumber, x.status]);
      case 'po': return join([x.type, x.status, msg('issued', { date: day(x.date) }), county(x.county)]);
    }
    return '';
  }

  function setTitle(t) { document.title = t ? `${t} · ${cfg.title} · ${cfg.state}` : `${cfg.title} · ${cfg.state}`; }

  function show(...nodes) {
    main.replaceChildren(...nodes);
  }

  function failed() { show(h('p', { class: 'notice', role: 'alert' }, msg('loadFailed'))); }

  // ------------------------------------------------------- search box
  // Suggestions on every keypress, like the workspace's search: arrows
  // choose one, Enter opens it; Enter with none chosen searches.
  function combobox(input, list, status) {
    let seq = 0, ctrl = null, items = [], active = -1;
    input.setAttribute('role', 'combobox');
    input.setAttribute('aria-autocomplete', 'list');
    input.setAttribute('aria-controls', list.id);
    input.setAttribute('aria-expanded', 'false');
    const close = () => {
      ++seq;
      if (ctrl) ctrl.abort();
      list.hidden = true;
      list.replaceChildren();
      items = []; active = -1;
      input.setAttribute('aria-expanded', 'false');
      input.removeAttribute('aria-activedescendant');
    };
    const setActive = i => {
      active = i;
      [...list.children].forEach((li, k) => li.setAttribute('aria-selected', String(k === i)));
      if (i >= 0) input.setAttribute('aria-activedescendant', `${list.id}-${i}`);
      else input.removeAttribute('aria-activedescendant');
    };
    const open = i => { const x = items[i]; if (x) location.href = recordHref(x.kind, x.id); };
    input.addEventListener('input', async () => {
      const q = input.value.trim();
      const mine = ++seq;
      if (ctrl) ctrl.abort();
      if (!q) { close(); status.textContent = ''; return; }
      ctrl = new AbortController();
      try {
        const r = await fetch(`${API}search?limit=suggest&q=${encodeURIComponent(q)}`, { headers: { Accept: 'application/json' }, credentials: 'omit', signal: ctrl.signal });
        if (!r.ok) throw new Error('HTTP ' + r.status);
        const data = await r.json();
        if (mine !== seq) return; // a newer keypress is in flight
        const chosen = items[active];
        items = data.results || [];
        list.dataset.query = q;
        list.replaceChildren(...items.map((x, i) => {
          const li = h('li', { id: `${list.id}-${i}`, role: 'option', 'aria-selected': 'false', class: 'suggestion' },
            h('span', { class: 'kind kind-' + x.kind }, kindLabel(x.kind)),
            h('span', { class: 's-text' }, h('span', { class: 's-title' }, x.title), h('span', { class: 's-sub' }, subtitle(x))));
          li.addEventListener('pointerdown', e => { e.preventDefault(); open(i); });
          li.addEventListener('pointermove', () => setActive(i));
          return li;
        }));
        list.hidden = items.length === 0;
        input.setAttribute('aria-expanded', String(items.length > 0));
        // A record chosen with the arrows stays chosen if it is still listed.
        setActive(chosen ? items.findIndex(x => x.kind === chosen.kind && x.id === chosen.id) : -1);
        status.textContent = items.length ? msg('suggestions', { n: items.length }) : msg('noSuggestions');
      } catch (e) {
        if (e.name !== 'AbortError' && mine === seq) close();
      }
    });
    input.addEventListener('keydown', e => {
      if (e.key === 'ArrowDown' && items.length) { e.preventDefault(); list.hidden = false; setActive((active + 1) % items.length); }
      else if (e.key === 'ArrowUp' && items.length) { e.preventDefault(); setActive(active <= 0 ? items.length - 1 : active - 1); }
      else if (e.key === 'Enter' && active >= 0 && !list.hidden) { e.preventDefault(); open(active); }
      else if (e.key === 'Escape') { if (!list.hidden) { e.preventDefault(); close(); } else input.value = ''; }
    });
    input.addEventListener('blur', () => setTimeout(close, 0));
    // Submitting with a suggestion chosen opens it instead of searching.
    input.form.addEventListener('submit', e => {
      if (active >= 0 && !list.hidden && items[active]) { e.preventDefault(); open(active); }
    });
  }

  // ------------------------------------------------------------ pages
  function factList(rows) {
    return h('dl', { class: 'facts' }, rows.filter(r => r[1]).flatMap(([k, v]) => [h('dt', null, k), h('dd', null, v)]));
  }

  function table(caption, heads, rows, empty) {
    if (!rows.length) return h('p', { class: 'muted' }, empty || '');
    return h('div', { class: 'table-wrap' }, h('table', null,
      caption ? h('caption', { class: 'sr-only' }, caption) : null,
      h('thead', null, h('tr', null, heads.map(t => h('th', { scope: 'col' }, t)))),
      h('tbody', null, rows.map(r => h('tr', null, r.map(c => h('td', null, c)))))));
  }

  function recordHead(kind, title, sub) {
    return h('div', { class: 'record-head' }, h('span', { class: 'kind kind-' + kind }, kindLabel(kind)),
      h('h1', { id: 'record-title' }, title), sub ? h('p', { class: 'muted' }, sub) : null);
  }

  async function showCase(id) {
    const c = await get('cases/' + encodeURIComponent(id));
    if (!c) return notFound();
    setTitle(c.caption);
    show(h('article', { class: 'record', 'aria-labelledby': 'record-title' },
      recordHead('case', c.caption, c.number),
      factList([[msg('caseNumber'), c.number], [msg('caseType'), c.type], [msg('status'), c.status], [msg('filedOn'), day(c.filed)],
        [msg('countyLabel'), county(c.county)], [msg('judge'), c.judge]]),
      ...nextDate(c),
      h('h2', null, msg('parties')),
      table(msg('parties'), [msg('name'), msg('role')], c.parties.map(p => [link('party', p.partyId, p.name), p.role])),
      h('h2', null, msg('hearings')),
      table(msg('hearings'), [msg('dateTime'), msg('hearing'), msg('courtroom'), msg('status')],
        c.hearings.map(x => [nw(link('hearing', x.id, when(x.start))), x.type, x.courtroom, x.status]), msg('noHearings')),
      h('h2', null, msg('docket')),
      table(msg('docket'), [msg('entryNumber'), msg('date'), msg('entry')], c.docket.map(e => [String(e.number), nw(day(e.date)), e.text]))));
  }

  async function showParty(id) {
    const p = await get('parties/' + encodeURIComponent(id));
    if (!p) return notFound();
    setTitle(p.name);
    show(h('article', { class: 'record', 'aria-labelledby': 'record-title' },
      recordHead('party', p.name),
      h('h2', null, msg('cases')),
      table(msg('cases'), [msg('caseNumber'), msg('caption'), msg('role'), msg('status'), msg('filedOn'), msg('countyLabel')],
        p.cases.map(c => [nw(link('case', c.caseId, c.number)), c.caption, c.role, c.status, nw(day(c.filed)), nw(county(c.county))]))));
  }

  // calendarFile is a hearing as an iCalendar file, made in the page.
  function calendarFile(x, number, caption) {
    const esc = s => String(s || '').replace(/[\\;,]/g, c => '\\' + c).replace(/\r?\n/g, '\\n');
    const stamp = d => new Date(d).toISOString().replace(/[-:]|\.\d+/g, '');
    const lines = ['BEGIN:VCALENDAR', 'VERSION:2.0', 'PRODID:-//OPEN x CMS//Portal//EN', 'BEGIN:VEVENT', 'UID:' + esc(x.id) + '@' + location.hostname,
      'DTSTAMP:' + stamp(Date.now()), 'DTSTART:' + stamp(x.start), 'SUMMARY:' + esc(`${x.type} · ${number}`), 'LOCATION:' + esc(x.courtroom),
      'DESCRIPTION:' + esc(caption), 'END:VEVENT', 'END:VCALENDAR', ''];
    // A line is at most 75 bytes; the rest goes on, after a space.
    const fold = l => { const out = ['']; let n = 0; for (const c of l) { const b = new TextEncoder().encode(c).length; if (n + b > 73) { out.push(' '); n = 1; } out[out.length - 1] += c; n += b; } return out.join('\r\n'); };
    return h('a', { href: 'data:text/calendar;charset=utf-8,' + encodeURIComponent(lines.map(fold).join('\r\n')), download: 'court-date.ics', class: 'add-date' }, msg('addToCalendar'));
  }
  const upcoming = x => x.status === 'Scheduled' && new Date(x.start) > new Date();
  function nextDate(c) {
    const x = c.hearings.filter(upcoming).sort((a, b) => new Date(a.start) - new Date(b.start))[0];
    if (!x) return [];
    return [h('section', { class: 'notice next-date', 'aria-labelledby': 'next-date' }, h('h2', { id: 'next-date' }, msg('nextDate')),
      h('p', null, h('strong', null, when(x.start)), ` · ${x.type} · ${x.courtroom}`), h('p', null, calendarFile(x, c.number, c.caption)), h('p', null, msg('dateMayChange')))];
  }

  async function showHearing(id) {
    const x = await get('hearings/' + encodeURIComponent(id));
    if (!x) return notFound();
    setTitle(x.type);
    show(h('article', { class: 'record', 'aria-labelledby': 'record-title' },
      recordHead('hearing', x.type, when(x.start)),
      factList([[msg('dateTime'), when(x.start)], [msg('courtroom'), x.courtroom], [msg('judge'), x.judge], [msg('status'), x.status],
        [msg('countyLabel'), county(x.county)], [msg('case'), link('case', x.caseId, `${x.caseNumber} · ${x.caseCaption}`)]]),
      ...(upcoming(x) ? [h('p', null, calendarFile(x, x.caseNumber, x.caseCaption)), h('p', null, msg('dateMayChange'))] : [])));
  }

  async function showOrder(number) {
    const o = await get('protective-orders/' + encodeURIComponent(number));
    if (!o) return notFound();
    const title = msg('poTitle', { number: o.number });
    setTitle(title);
    show(h('article', { class: 'record', 'aria-labelledby': 'record-title' },
      recordHead('po', title, o.type),
      factList([[msg('orderNumber'), o.number], [msg('orderType'), o.type], [msg('status'), o.status], [msg('issuedOn'), day(o.issued)],
        [msg('expiresOn'), day(o.expires)], [msg('countyLabel'), county(o.county)]]),
      h('p', { class: 'notice' }, msg('poPrivacy'))));
  }

  function notFound() {
    setTitle(msg('notFound'));
    show(h('article', { class: 'record', 'aria-labelledby': 'record-title' },
      h('h1', { id: 'record-title' }, msg('notFound')), h('p', null, msg('notFoundText'))));
  }

  function countLine(total, shown, one, many, capped) {
    if (total > shown) return msg(capped, { shown, n: total });
    return total === 1 ? msg(one) : msg(many, { n: total });
  }

  async function showResults(q) {
    const data = await get('search?q=' + encodeURIComponent(q));
    const results = (data && data.results) || [];
    setTitle(msg('resultsFor', { q }));
    const heading = h('h1', { id: 'results-title' }, msg('resultsFor', { q }));
    if (!results.length) {
      show(h('section', { class: 'results', 'aria-labelledby': 'results-title' }, heading,
        h('p', null, msg('noResults', { q })), h('p', { class: 'muted' }, msg('noResultsHint'))));
      return;
    }
    show(h('section', { class: 'results', 'aria-labelledby': 'results-title' }, heading,
      h('p', { class: 'muted count' }, countLine(data.total, results.length, 'resultCountOne', 'resultCount', 'resultsCapped')),
      h('ol', { class: 'result-list' }, results.map(x => h('li', { class: 'result' },
        h('span', { class: 'kind kind-' + x.kind }, kindLabel(x.kind)),
        h('a', { class: 'r-title', href: recordHref(x.kind, x.id) }, x.title),
        h('p', { class: 'r-sub' }, subtitle(x)))))));
  }

  // ---------------------------------------------------- search page
  async function startSearch() {
    const input = document.getElementById('q');
    combobox(input, document.getElementById('suggest'), document.getElementById('suggest-status'));
    const params = new URLSearchParams(location.search);
    const kinds = [['case', showCase], ['party', showParty], ['hearing', showHearing], ['po', showOrder]];
    const found = kinds.find(([k]) => params.get(k));
    const q = (params.get('q') || '').trim();
    if (!found && !q) {
      document.body.classList.add('home');
      document.getElementById('portal-name').setAttribute('role', 'heading');
      document.getElementById('portal-name').setAttribute('aria-level', '1');
      setTitle('');
      input.focus();
      return;
    }
    document.body.classList.add('top');
    input.value = q;
    show(h('p', { class: 'muted' }, msg('loading')));
    try {
      if (found) await found[1](params.get(found[0]));
      else await showResults(q);
    } catch { failed(); }
  }

  // -------------------------------------------------- advanced page
  async function startAdvanced() {
    document.body.classList.add('top');
    const form = document.getElementById('advanced-form');
    const type = document.getElementById('a-type'), text = document.getElementById('a-q');
    const from = document.getElementById('a-from'), to = document.getElementById('a-to');
    const countySel = document.getElementById('a-county'), error = document.getElementById('a-error');
    const placeholder = () => {
      const t = cfg.types.find(x => x.type === type.value);
      text.placeholder = (t && t.placeholder) || '';
    };
    type.addEventListener('change', placeholder);
    const params = new URLSearchParams(location.search);
    if (params.get('type') && cfg.types.some(t => t.type === params.get('type'))) type.value = params.get('type');
    text.value = params.get('q') || '';
    from.value = params.get('filedFrom') || '';
    to.value = params.get('filedTo') || '';
    placeholder();
    try {
      const counties = await get('counties');
      countySel.append(...(counties || []).map(c => h('option', { value: c }, county(c))));
      countySel.value = params.get('county') || '';
    } catch { /* the list stays at All counties */ }
    // Keep the address's county even if the list could not load.
    const wanted = params.get('county') || '';
    if (wanted && countySel.value !== wanted) {
      countySel.append(h('option', { value: wanted }, county(wanted)));
      countySel.value = wanted;
    }

    const problem = () => {
      if (!text.value.trim() && !from.value && !to.value && !countySel.value) return msg('needCriteria');
      if (from.value && to.value && to.value < from.value) return msg('badRange');
      return '';
    };
    form.addEventListener('submit', e => {
      const p = problem();
      if (p) {
        e.preventDefault();
        error.textContent = p;
        error.hidden = false;
        text.focus();
        return;
      }
      // Leave empty criteria out of the address.
      for (const el of [text, from, to, countySel]) el.disabled = !el.value.trim();
      setTimeout(() => { for (const el of [text, from, to, countySel]) el.disabled = false; });
    });
    setTitle(msg('advancedTitle'));
    if (![...params.keys()].length) { type.focus(); return; }
    if (problem()) { error.textContent = problem(); error.hidden = false; return; }
    show(h('p', { class: 'muted' }, msg('loading')));
    const query = new URLSearchParams({ type: type.value });
    for (const [k, el] of [['q', text], ['filedFrom', from], ['filedTo', to], ['county', countySel]]) if (el.value.trim()) query.set(k, el.value.trim());
    try {
      const r = await fetch(API + 'search/advanced?' + query, { headers: { Accept: 'application/json' }, credentials: 'omit' });
      if (!r.ok) throw new Error('HTTP ' + r.status);
      const data = await r.json();
      const results = data.results || [];
      const label = (cfg.types.find(t => t.type === type.value) || {}).label || '';
      const heading = h('h2', { id: 'results-title' }, `${msg('advancedTitle')}: ${label}`);
      if (!results.length) {
        show(h('section', { class: 'results', 'aria-labelledby': 'results-title' }, heading, h('p', null, msg('noRecords'))));
        return;
      }
      const cols = {
        case: [[msg('caseNumber'), msg('caption'), msg('caseType'), msg('status'), msg('filedOn'), msg('countyLabel')],
          x => [nw(link('case', x.id, x.caseNumber)), x.title, x.type, x.status, nw(day(x.date)), nw(county(x.county))]],
        party: [[msg('name'), msg('latestCase'), msg('role'), msg('filedOn'), msg('countyLabel'), msg('otherCases')],
          x => [link('party', x.id, x.title), nw(x.caseNumber), x.role, nw(day(x.date)), nw(county(x.county)), x.more ? String(x.more) : '']],
        hearing: [[msg('dateTime'), msg('hearing'), msg('case'), msg('status'), msg('countyLabel')],
          x => [nw(link('hearing', x.id, when(x.date))), x.title, `${x.caseNumber} · ${x.caption}`, x.status, nw(county(x.county))]],
        po: [[msg('orderNumber'), msg('orderType'), msg('status'), msg('issuedOn'), msg('countyLabel')],
          x => [nw(link('po', x.id, x.id)), x.type, x.status, nw(day(x.date)), nw(county(x.county))]],
      }[type.value];
      show(h('section', { class: 'results', 'aria-labelledby': 'results-title' }, heading,
        h('p', { class: 'muted count', role: 'status' }, countLine(data.total, results.length, 'recordsOne', 'records', 'recordsCapped')),
        table(label, cols[0], results.map(cols[1]))));
    } catch { failed(); }
  }

  if (cfg.page === 'advanced') startAdvanced(); else startSearch();
})();
