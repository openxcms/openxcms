// watchSession warns a user before their session ends (WCAG 2.2.1,
// ADR 0062). It asks the server when the session would end, which does not
// itself keep the session alive, and two minutes before then offers to stay
// signed in. Once the session has ended it covers the page, which may be on
// a shared workstation, and offers to sign in again. say(key, vars) gives
// the page's own words. A server whose sessions do not end answers 204.
function watchSession(api, say, lang) {
  const WARN = 120; // seconds; a user needs at least 20
  const address = api + '/api/v1/auth/session';
  let timer = 0, box = null, shown = '', dismissed = false, alive = false, before = null;

  const later = seconds => { clearTimeout(timer); timer = setTimeout(check, Math.min(Math.max(seconds, 1), 86400) * 1000); };

  function close() {
    if (!box) return;
    box.close();
    box.remove();
    box = null; shown = '';
    if (before && before.isConnected && before.focus) before.focus();
  }

  // open shows one dialog; opening the same one again leaves it alone, so
  // focus and a screen reader's place in it are kept.
  function open(kind, title, body, buttons, onCancel) {
    if (shown === kind) return;
    if (!box) before = document.activeElement;
    else { box.close(); box.remove(); }
    shown = kind;
    box = document.createElement('dialog');
    box.className = 'session-dialog' + (kind === 'ended' ? ' ended' : '');
    box.setAttribute('role', 'alertdialog');
    box.setAttribute('aria-labelledby', 'session-title');
    box.setAttribute('aria-describedby', 'session-text');
    const h = document.createElement('h2'), p = document.createElement('p'), row = document.createElement('div');
    h.id = 'session-title'; h.textContent = title;
    p.id = 'session-text'; p.textContent = body;
    row.className = 'session-buttons';
    for (const [label, act, primary] of buttons) {
      const b = document.createElement('button');
      b.type = 'button';
      b.textContent = label;
      if (primary) { b.className = 'primary'; b.autofocus = true; }
      b.addEventListener('click', act);
      row.append(b);
    }
    box.append(h, p, row);
    box.addEventListener('cancel', e => { e.preventDefault(); onCancel(); });
    // The page's own shortcuts must not act behind the dialog.
    box.addEventListener('keydown', e => e.stopPropagation());
    document.body.append(box);
    box.showModal();
  }

  const signIn = () => location.assign(api + '/api/v1/auth/signin?return=' + encodeURIComponent(location.pathname + location.search + location.hash));

  function ended() {
    clearTimeout(timer);
    open('ended', say('sessionEnded'), say('sessionEndedText'), [[say('signInAgain'), signIn, true]], () => {});
  }

  async function extend() {
    try {
      const r = await fetch(address, { method: 'POST', credentials: 'same-origin', cache: 'no-store' });
      if (r.status === 401) return ended();
      if (!r.ok) throw new Error('HTTP ' + r.status);
      apply(await r.json());
    } catch {
      if (box) box.querySelector('#session-text').textContent = say('sessionExtendFailed');
      later(5);
    }
  }

  function apply({ endsIn, extendable }) {
    alive = true;
    if (endsIn > WARN) {
      dismissed = false;
      close();
      later(endsIn - WARN);
      return;
    }
    const at = new Intl.DateTimeFormat(lang, { hour: 'numeric', minute: '2-digit' }).format(new Date(Date.now() + endsIn * 1000));
    if (extendable) {
      open('ending', say('sessionEnding'), say('sessionEndingText', { time: at }), [[say('staySignedIn'), extend, true]], extend);
    } else if (!dismissed) {
      const not = () => { dismissed = true; close(); };
      open('limit', say('sessionEnding'), say('sessionLimitText', { time: at }), [[say('notNow'), not], [say('signInAgain'), signIn, true]], not);
    }
    later(Math.min(endsIn + 1, 10)); // work in another tab may keep the session
  }

  async function check() {
    let r;
    try { r = await fetch(address, { credentials: 'same-origin', cache: 'no-store' }); } catch { later(30); return; }
    if (r.status === 401) { if (alive) ended(); return; }
    if (r.status >= 500) { later(30); return; }
    if (r.status !== 200) return; // sessions here do not end by themselves
    try { apply(await r.json()); } catch { later(30); }
  }

  // Timers stop while a computer sleeps.
  document.addEventListener('visibilitychange', () => { if (!document.hidden && alive && shown !== 'ended') check(); });
  check();
}
