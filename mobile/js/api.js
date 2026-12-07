// Talking to the server: the login, renewing it, and every request.
//
// The login is the token POST /mobile/pair/redeem gave, kept in IndexedDB so
// the service worker can send the outbox with it too. It is renewed with POST
// /refresh shortly before it runs out (server.tokenExpiry, an hour by
// default) and again on a 401; renewal works for server.refreshExpiry (30
// days) after the last one, so a phone used once a month stays logged in.

import { get, put, del } from './db.js';

export class OfflineError extends Error {}
export class AuthError extends Error {}

let auth;

export async function getAuth() {
  if (auth === undefined) auth = (await get('kv', 'auth')) || null;
  return auth;
}

export async function setAuth(a) {
  auth = a || null;
  if (a) await put('kv', a, 'auth');
  else await del('kv', 'auth');
}

let renewing = null;

async function renew(a) {
  if (!renewing) {
    renewing = (async () => {
      const r = await fetch('/refresh', { method: 'POST', headers: { Authorization: 'Bearer ' + a.token } });
      if (!r.ok) return null;
      const j = await r.json();
      const n = { ...a, token: j.token, expiresAt: Date.parse(j.ExpiresAt) || Date.now() + 3600e3 };
      await setAuth(n);
      return n;
    })().catch(() => null).finally(() => { renewing = null; });
  }
  return renewing;
}

// call is fetch with the login on it. It throws OfflineError when the server
// cannot be reached (no signal, server down) and AuthError when the login is
// gone for good; any answer at all is handed back for the caller to read.
export async function call(path, { method = 'GET', json, body, headers = {}, retry = true } = {}) {
  let a = await getAuth();
  if (!a) throw new AuthError('This phone is not paired yet.');
  if (a.expiresAt && a.expiresAt - Date.now() < 5 * 60e3) a = (await renew(a)) || a;
  const h = { Authorization: 'Bearer ' + a.token, 'X-Orgs-Device': a.device || '', ...headers };
  if (json !== undefined) {
    h['Content-Type'] = 'application/json';
    body = JSON.stringify(json);
  }
  let r;
  try {
    r = await fetch(path, { method, headers: h, body, cache: 'no-store' });
  } catch (e) {
    throw new OfflineError(e.message || 'offline');
  }
  if (r.status === 401 && retry) {
    const n = await renew(a);
    if (n) return call(path, { method, json, body: json === undefined ? body : undefined, headers, retry: false });
    throw new AuthError('The login ran out. Pair this phone again with orgs pair.');
  }
  // A proxy in front of a server that is down (tailscale serve) answers 502.
  if (r.status === 502 || r.status === 503 || r.status === 504) throw new OfflineError('server unreachable');
  return r;
}

export async function getJSON(path) {
  const r = await call(path);
  if (!r.ok) throw new Error(`${path}: ${r.status}`);
  return r.json();
}

export async function postJSON(path, json) {
  const r = await call(path, { method: 'POST', json });
  let j = null;
  try { j = await r.json(); } catch { /* not json */ }
  if (!r.ok && !j) throw new Error(`${path}: ${r.status}`);
  return j;
}

// A heading hash in a url path is base64 again (commands.HashPath): a raw
// hash has + and / in it.
export function hashPath(hash) {
  const bytes = new TextEncoder().encode(hash);
  let s = '';
  for (const b of bytes) s += String.fromCharCode(b);
  return btoa(s).replace(/\+/g, '-').replace(/\//g, '_');
}

// The phone's wall clock as the server reads it (mobileNow): a date typed as
// "tomorrow" is read against this, not against when it is finally sent.
export function wallClock(d = new Date()) {
  const p = (n) => String(n).padStart(2, '0');
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())}T${p(d.getHours())}:${p(d.getMinutes())}`;
}

export function today(d = new Date()) {
  return wallClock(d).slice(0, 10);
}
