// The app: routes, the cache, and when to talk to the server.
//
// Battery rules, which everything here keeps to:
//  - Nothing runs while the app is hidden. No stream, no timer: the server
//    reaches a pocketed phone by Web Push (mobilepush.go) and the outbox goes
//    by Background Sync (sw.js).
//  - Coming back costs one small request: GET /changes?since=<index>. Views
//    are fetched again only when it says something moved.
//  - While open, the same question every 30 seconds, and at once on an edit.
//  - Every answer is kept (IndexedDB) and shown first, so opening the app
//    draws at once from the phone, online or not.
//
// Forms (add, money) are never redrawn under the person typing in them.

import { get, put } from './db.js';
import { getJSON, getAuth, OfflineError, AuthError } from './api.js';
import { flush, ops, onChange } from './outbox.js';
import { closeSheet } from './ui.js';
import { todayView, inboxView, addView, searchView, headingView, moreView, nearView, pairView } from './views.js';
import { moneyView } from './moneyview.js';

const state = { index: 0, config: {}, seq: 0, nodes: new Map(), timer: null, route: '' };
const view = document.getElementById('view');

// load draws a path from the cache, then from the server when the cache is
// older than the server's reload counter. render(data, error) may run twice.
async function load(path, render) {
  const seq = state.seq;
  const c = await get('cache', path);
  if (c) await render(c.data, null);
  if (c && c.index === state.index) return;
  try {
    const data = await getJSON(path);
    await put('cache', { data, index: state.index, at: Date.now() }, path);
    if (seq === state.seq) await render(data, null);
  } catch (e) {
    if (e instanceof AuthError) { location.hash = '#pair'; return; }
    if (!c && seq === state.seq) await render(null, e);
  }
}

// peek answers a path from the cache when it is current, else from the server,
// else whatever the cache has.
async function peek(path) {
  const c = await get('cache', path);
  if (c && c.index === state.index) return c.data;
  try {
    const data = await getJSON(path);
    await put('cache', { data, index: state.index, at: Date.now() }, path);
    return data;
  } catch {
    return c ? c.data : null;
  }
}

let soon;
const ctx = {
  get config() { return state.config; },
  get index() { return state.index; },
  title(t) { document.getElementById('title').textContent = t; },
  show(node) { view.replaceChildren(node); },
  go(r) { location.hash = '#' + r; },
  remember(n) { if (n && n.Hash) state.nodes.set(n.Hash, n); },
  recall(h) { return state.nodes.get(h); },
  load, peek, boot, sync: (force) => sync(force),
  // An edit was queued: show it, then send it.
  changed() {
    badge();
    if (!/^(add|pair|money)/.test(state.route)) redraw();
    clearTimeout(soon);
    soon = setTimeout(() => sync(), 250);
  },
};

async function redraw() {
  const y = window.scrollY;
  await route(true);
  window.scrollTo(0, y);
}

async function route(again) {
  state.seq++;
  if (!again) closeSheet();
  const raw = decodeURI(location.hash.slice(1)) || 'today';
  const [name, qs] = raw.split('?');
  const params = new URLSearchParams(qs || '');
  if (!again) window.scrollTo(0, 0);
  state.route = name;
  for (const a of document.querySelectorAll('#tabs a')) a.classList.toggle('on', a.dataset.tab === (name === 'money' ? 'add' : name));
  document.body.dataset.route = name.split('=')[0];
  if (name.startsWith('pair')) return pairView(ctx, name.split('=')[1] || '');
  if (!(await getAuth())) return pairView(ctx, '');
  if (name.startsWith('h=')) return headingView(ctx, decodeURIComponent(name.slice(2)));
  switch (name) {
    case 'inbox': return inboxView(ctx);
    case 'add': return addView(ctx, params);
    case 'search': return searchView(ctx, params);
    case 'more': return moreView(ctx);
    case 'near': return nearView(ctx);
    case 'money': return moneyView(ctx, params);
    default: return todayView(ctx);
  }
}

function setSync(s) {
  const el = document.getElementById('sync');
  el.dataset.state = s;
  el.title = { busy: 'Syncing', ok: 'Up to date', offline: 'Offline', auth: 'Pair again' }[s] || '';
}

async function badge() {
  const list = await ops();
  const el = document.getElementById('sync');
  const stuck = list.filter((o) => o.state !== 'pending').length;
  el.textContent = stuck ? `${stuck}!` : list.length ? String(list.length) : '';
  el.classList.toggle('stuck', !!stuck);
}

let syncing = null;

// sync sends the outbox, then asks what changed and redraws when anything did.
function sync(force) {
  if (!syncing) syncing = doSync(force).finally(() => { syncing = null; badge(); });
  return syncing;
}

async function doSync(force) {
  if (!(await getAuth())) return;
  setSync('busy');
  const f = await flush().catch(() => ({}));
  try {
    const ch = await getJSON('/changes?since=' + state.index);
    const moved = ch.Full || ch.Index !== state.index;
    state.index = ch.Index;
    await put('kv', ch.Index, 'index');
    await put('kv', Date.now(), 'lastSync');
    if (moved) await config();
    if (moved || force || (f && f.sent)) { if (!/^(add|pair|money)/.test(state.route)) await redraw(); }
    setSync('ok');
  } catch (e) {
    setSync(e instanceof AuthError ? 'auth' : 'offline');
    if (!(e instanceof OfflineError) && !(e instanceof AuthError)) console.error(e);
  }
}

async function config() {
  try {
    const c = await getJSON('/mobile/config');
    state.config = c;
    await put('kv', c, 'config');
  } catch { /* keep the saved one */ }
}

function startTimer() {
  stopTimer();
  state.timer = setInterval(() => sync(), 30000);
}
function stopTimer() {
  if (state.timer) clearInterval(state.timer);
  state.timer = null;
}

async function boot() {
  state.index = (await get('kv', 'index')) || 0;
  state.config = (await get('kv', 'config')) || {};
  if ((await getAuth()) && !state.config.User) await config();
  await route();
  badge();
  if (await getAuth()) sync();
}

document.addEventListener('visibilitychange', () => {
  if (document.visibilityState === 'visible') { sync(); startTimer(); }
  else stopTimer();
});
window.addEventListener('online', () => sync());
window.addEventListener('hashchange', () => route());
onChange(badge);

if ('serviceWorker' in navigator) {
  navigator.serviceWorker.register('sw.js', { type: 'module', scope: './' }).catch((e) => console.warn('service worker:', e));
  navigator.serviceWorker.addEventListener('message', (e) => {
    if (e.data && e.data.go) location.hash = '#' + e.data.go;
  });
}

boot();
if (document.visibilityState === 'visible') startTimer();
