// The outbox: every edit made on the phone goes here first and is sent from
// here, online or not. Online it is sent at once; offline it waits for the
// next flush - when the app is opened, every half minute while it is open,
// or from the service worker when Android says the network is back
// (Background Sync), whichever comes first.
//
// An op names its heading as the phone last saw it (Hash, File, Title, and
// for a keyword change From). The server refuses one whose heading has
// changed since (POST /mobile/batch), and the op stays here marked as a
// conflict for the person to look at - never applied to the wrong heading.
//
// Pictures and recordings ride along as blobs: a capture op lists its
// pictures' blob ids (Images) and a voice op its recording (Voice). They are
// uploaded just before the op is sent, and the op remembers what each upload
// answered, so a flush cut off half way does not upload twice.
//
// Money entries (Kind 'ledger') wait here too but go their own way, through
// POST /ledger/add in the order made, each with its id (ledgerq.js).

import { all, put, del, get } from './db.js';
import { call, postJSON, getJSON, OfflineError, AuthError, wallClock } from './api.js';
import { sendLedger, historyWith } from './ledgerq.js';

let seq = 0;

export function newId() {
  // Sorts by time, so the outbox store hands ops back in the order made.
  return Date.now().toString(36).padStart(9, '0') + (seq++ % 1296).toString(36).padStart(2, '0') +
    Math.random().toString(36).slice(2, 8);
}

const listeners = new Set();
export function onChange(fn) { listeners.add(fn); return () => listeners.delete(fn); }
function changed() { for (const fn of listeners) { try { fn(); } catch { /* a view gone */ } } }

export async function enqueue(op) {
  op.Id = op.Id || newId();
  op.At = op.At || wallClock();
  op.state = 'pending';
  await put('outbox', op);
  changed();
  // Ask Android to flush for us when the network is back, even if the app
  // is closed by then. Not everywhere: the page's own flush covers the rest.
  try {
    const reg = await navigator.serviceWorker?.ready;
    await reg?.sync?.register('outbox');
  } catch { /* no Background Sync */ }
  return op;
}

export const ops = () => all('outbox');

export async function drop(id) { await del('outbox', id); changed(); }

// amend puts an edited op back to be sent again, in its old place.
export async function amend(op) {
  op.state = 'pending';
  op.msg = '';
  op.inflight = false;
  await put('outbox', op);
  changed();
  return op;
}

export async function retry(id) {
  const op = await get('outbox', id);
  if (op) { op.state = 'pending'; op.msg = ''; await put('outbox', op); changed(); }
}

// The fields the server reads; the rest (state, msg, Images, Voice, the
// phone's notes for drawing it) stay here.
function wire(op) {
  const out = {};
  for (const k of ['Id', 'Kind', 'At', 'Hash', 'File', 'Title', 'From', 'To', 'Note', 'Name', 'When',
    'Text', 'Body', 'Template', 'Task', 'Target', 'TargetFile', 'TargetTitle']) {
    if (op[k] !== undefined && op[k] !== '') out[k] = op[k];
  }
  return out;
}

async function upload(path, form) {
  const r = await call(path, { method: 'POST', body: form });
  const j = await r.json().catch(() => null);
  if (!r.ok || !j || j.Ok === false) throw new Error((j && j.Msg) || `${path}: ${r.status}`);
  return j;
}

// prepare does an op's uploads. It answers true when the op was finished here
// (a voice note is filed by /voice/note, not by the batch).
async function prepare(op) {
  for (const id of [...(op.Images || [])]) {
    const blob = await get('blobs', id);
    if (blob) {
      const f = new FormData();
      f.append('image', blob, blob.name || 'photo.jpg');
      f.append('type', blob.type || '');
      f.append('stash', '1');
      if (op.Template) f.append('template', op.Template);
      const j = await upload('/image/paste', f);
      op.Body = ((op.Body || '') + `\n[[${j.link}]]`).trim();
    }
    op.Images = op.Images.filter((x) => x !== id);
    await put('outbox', op);
    await del('blobs', id);
  }
  if (op.Kind !== 'voice') return false;
  if (!op.RecId) {
    const blob = await get('blobs', op.Voice);
    if (!blob) throw new Error('the recording is gone');
    const f = new FormData();
    f.append('audio', blob, blob.name || 'note.webm');
    f.append('seconds', String(op.Seconds || 0));
    const j = await upload('/voice/recording', f);
    op.RecId = j.id;
    await put('outbox', op);
    await del('blobs', op.Voice);
  }
  if (op.Transcript === undefined) {
    const j = await postJSON('/voice/transcribe', { id: op.RecId });
    if (!j || j.Ok === false) throw new Error((j && j.Msg) || 'transcription failed');
    op.Transcript = j.text || '';
    op.Model = j.model || '';
    await put('outbox', op);
  }
  const text = op.Transcript.trim();
  const headline = (op.Text || '').trim() || firstWords(text) || 'Voice note';
  const j = await postJSON('/voice/note', {
    headline, text, id: op.RecId, keepAudio: true, seconds: op.Seconds || 0, model: op.Model || '',
  });
  if (!j || j.Ok === false) throw new Error((j && j.Msg) || 'could not file the voice note');
  await del('outbox', op.Id);
  return true;
}

export function firstWords(text, n = 8) {
  const w = text.replace(/\s+/g, ' ').trim().split(' ');
  const s = w.slice(0, n).join(' ').replace(/[.,;:!?]+$/, '');
  return w.length > n ? s + '…' : s;
}

let flushing = null;

// flush sends everything waiting. One at a time: a second call while one runs
// gets the running one.
export function flush() {
  if (!flushing) flushing = locked(doFlush).finally(() => { flushing = null; changed(); });
  return flushing;
}

// locked runs fn holding a lock the page and the service worker share: both
// flush (the page on an edit, the worker on Background Sync), and two
// flushes at once sent the same op twice - harmless for /mobile/batch, which
// remembers op ids, but a money entry was written twice.
function locked(fn) {
  const locks = globalThis.navigator && globalThis.navigator.locks;
  return locks ? locks.request('orgs-outbox', () => fn()) : fn();
}

// recordMoney keeps the phone's list of money entries up to date (ledgerq.js).
export async function recordMoney(op, state, extra) {
  const h = (await get('kv', 'ledgerHistory')) || [];
  await put('kv', historyWith(h, op, state, extra), 'ledgerHistory');
}

const transient = (e) => e instanceof OfflineError || e instanceof AuthError;

// Money entries go one at a time through POST /ledger/add (ledgerq.js).
function flushLedger(waiting) {
  return sendLedger(waiting, {
    post: (body) => postJSON('/ledger/add', body),
    save: (op) => put('outbox', op),
    remove: (op) => del('outbox', op.Id),
    record: recordMoney,
    isTransient: transient,
  });
}

async function doFlush() {
  const pending = (await all('outbox')).filter((o) => o.state === 'pending');
  const money = pending.filter((o) => o.Kind === 'ledger');
  const res = await flushHeadings(pending.filter((o) => o.Kind !== 'ledger'));
  if (!money.length || res.offline) return res;
  const m = await flushLedger(money);
  return { ...res, sent: (res.sent || 0) + m.written, money: m, offline: m.offline || undefined };
}

async function flushHeadings(waiting) {
  if (!waiting.length) return { sent: 0 };
  const ready = [];
  for (const op of waiting) {
    try {
      if (!(await prepare(op))) ready.push(op);
    } catch (e) {
      if (e instanceof OfflineError || e instanceof AuthError) return { offline: true, error: e };
      op.state = 'error';
      op.msg = e.message;
      await put('outbox', op);
    }
  }
  if (!ready.length) return { sent: 0 };
  let res;
  try {
    res = await postJSON('/mobile/batch', { Ops: ready.map(wire) });
  } catch (e) {
    if (e instanceof OfflineError || e instanceof AuthError) return { offline: true, error: e };
    throw e;
  }
  for (const r of (res && res.Results) || []) {
    const op = ready.find((o) => o.Id === r.Id);
    if (!op) continue;
    if (r.Ok) {
      await del('outbox', op.Id);
    } else {
      op.state = r.Status === 'conflict' ? 'conflict' : 'error';
      op.msg = r.Msg || r.Status;
      await put('outbox', op);
    }
  }
  return { sent: ready.length, results: res.Results, index: res.Index };
}
