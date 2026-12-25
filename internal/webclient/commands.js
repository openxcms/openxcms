// Both generated pages consume the same command and event contracts.

// signInIfAsked follows the API's request to sign in (ADR 0029): a 401
// that names its sign-in address sends the browser there, to come back to
// this page. With stepUp the user proves who they are again, as
// break-glass access requires. It reports whether it left the page.
async function signInIfAsked(r) {
  if (r.status !== 401) return false;
  let body;
  try { body = await r.clone().json(); } catch { return false; }
  if (!body || typeof body.signIn !== 'string' || !body.signIn.startsWith('/')) return false;
  const here = location.pathname + location.search + location.hash;
  location.assign(body.signIn + '?return=' + encodeURIComponent(here) + (body.stepUp ? '&stepUp=1' : ''));
  return true;
}

function commandClient(api, onEvent = () => {}, onReconnect = () => {}) {
  const pending = new Map();
  const early = new Map();
  let accepting = 0;

  function finish(id, result, error) {
    const wait = pending.get(id);
    if (!wait) return;
    clearTimeout(wait.timer);
    clearTimeout(wait.deadline);
    pending.delete(id);
    if (error) wait.reject(error);
    else wait.resolve(result);
  }

  function isOutcome(ev) {
    return ev?.type === 'commandOutcome' && typeof ev.commandId === 'string' &&
      ['committed', 'rejected', 'conflict', 'reconciliationPending'].includes(ev.outcome);
  }

  async function reconcile(id) {
    const wait = pending.get(id);
    if (!wait || wait.checking) return;
    clearTimeout(wait.timer);
    wait.checking = true;
    try {
      const r = await fetch(api + '/api/v1/commands/' + encodeURIComponent(id), {
        credentials: 'same-origin', cache: 'no-store', signal: AbortSignal.timeout(5000),
      });
      if (pending.get(id) !== wait) return;
      if (r.status === 404) {
        finish(id, null, new Error('outcomeUnavailable'));
      } else if (r.status === 200) {
        const event = await r.json();
        if (pending.get(id) === wait && isOutcome(event) && event.commandId === id) {
          finish(id, { event, recovered: true });
        }
      }
      // 202 is still pending and can have an empty body.
    } catch { /* A transport failure leaves the accepted command pending. */ }
    finally {
      wait.checking = false;
      if (pending.get(id) === wait) wait.timer = setTimeout(() => reconcile(id), 1500);
    }
  }

  // With a timeout (ms), a command still pending then rejects with
  // 'outcomeTimeout'; retrying with the same request ID follows it again.
  function follow(id, timeout) {
    if (early.has(id)) return Promise.resolve({ event: early.get(id), recovered: false });
    if (pending.has(id)) return pending.get(id).promise;
    const wait = {};
    wait.promise = new Promise((resolve, reject) => Object.assign(wait, { resolve, reject }));
    pending.set(id, wait);
    wait.timer = setTimeout(() => reconcile(id), 1500);
    if (timeout > 0) wait.deadline = setTimeout(() => finish(id, null, new Error('outcomeTimeout')), timeout);
    return wait.promise;
  }

  async function submit(command, { timeout = 0 } = {}) {
    accepting++;
    try {
      const r = await fetch(api + '/api/v1/commands', {
        method: 'POST', credentials: 'same-origin',
        headers: { 'Content-Type': 'application/json', Accept: 'application/json' },
        body: JSON.stringify(command), signal: AbortSignal.timeout(30000),
      });
      if (r.status !== 202) {
        if (await signInIfAsked(r)) return new Promise(() => {}); // leaving to sign in
        throw Object.assign(new Error('HTTP ' + r.status), { status: r.status });
      }
      const { commandId } = await r.json();
      if (typeof commandId !== 'string' || !commandId) throw new Error('missing command ID');
      return follow(commandId, timeout);
    } finally {
      if (--accepting === 0) early.clear();
    }
  }

  // Record subscriptions (ADR 0019): each pane names the rows it shows, and
  // the server sends recordChanged for them. They live with the socket, so
  // every one is sent again after a reconnect.
  let socket = null;
  const subscriptions = new Map(); // pane → [{ table, row }]
  function sendSubscription(pane, rows) {
    if (socket && socket.readyState === WebSocket.OPEN) socket.send(JSON.stringify({ type: 'subscribe', pane, rows }));
  }
  function subscribe(pane, rows) {
    if (rows.length) subscriptions.set(pane, rows); else subscriptions.delete(pane);
    sendSubscription(pane, rows);
  }

  function connect(delay = 1000, reconnecting = false) {
    const scheme = location.protocol === 'https:' ? 'wss' : 'ws';
    const ws = new WebSocket(scheme + '://' + location.host + api + '/api/v1/events');
    socket = ws;
    ws.onopen = () => {
      for (const [pane, rows] of subscriptions) sendSubscription(pane, rows);
      if (reconnecting) onReconnect();
      for (const id of pending.keys()) reconcile(id);
      delay = 1000;
    };
    ws.onmessage = e => {
      let event;
      try { event = JSON.parse(e.data); } catch { return; }
      if (isOutcome(event)) {
        if (pending.has(event.commandId)) finish(event.commandId, { event, recovered: false });
        else if (accepting) early.set(event.commandId, event);
      } else {
        onEvent(event);
      }
    };
    ws.onclose = () => setTimeout(() => connect(Math.min(delay * 2, 30000), true), delay);
  }

  return { submit, connect, subscribe };
}

// Only a change marker is shared across tabs. Draft contents stay in the filing tab.
const filingSessionMarker = api => 'natcms.session.change.' + api;
function announceSessionChange(api) {
  try { localStorage.setItem(filingSessionMarker(api), crypto.randomUUID()); } catch { /* storage unavailable */ }
}
