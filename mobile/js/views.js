// The screens. Each is a function of the app's context (app.js) that fills
// ctx.view. Lists render from the cache at once and again when the server's
// answer arrives; edits go through the outbox and show at once, marked as
// waiting until the server has them.

import { h, set, icon, toast, sheet, swipe, empty, debounce } from './ui.js';
import { getJSON, postJSON, call, getAuth, setAuth, hashPath, wallClock, today, OfflineError } from './api.js';
import { enqueue, ops, drop, retry, flush, firstWords, recordMoney } from './outbox.js';
import { get, put, del, all, clear } from './db.js';
import { ledgerState, moneyEntry, describeMoney } from './moneyview.js';

// ---------------------------------------------------------------------------
// Rows, and what a row can do.
// ---------------------------------------------------------------------------

const dayName = (iso) => {
  const [y, m, d] = iso.split('-').map(Number);
  // Wall clock, never an instant (CLAUDE.md, org dates on the wire).
  return new Date(y, m - 1, d).toLocaleDateString(undefined, { weekday: 'short', day: 'numeric', month: 'short' });
};

const addDays = (iso, n) => {
  const [y, m, d] = iso.split('-').map(Number);
  return today(new Date(y, m - 1, d + n));
};

function doneKey(ctx, n) {
  return (n.DoneKeys && n.DoneKeys[0]) || ctx.config.DoneKeys?.[0] || 'DONE';
}

function isDone(ctx, status) {
  return !!status && (ctx.config.DoneKeys || ['DONE']).includes(status);
}

// What the outbox says about each heading, so a row shows an edit not sent yet.
async function pendingByHash() {
  const m = new Map();
  for (const op of await ops()) if (op.Hash) m.set(op.Hash, op);
  return m;
}

async function markDone(ctx, n) {
  const op = await enqueue({ Kind: 'state', Hash: n.Hash, File: n.Filename, Title: n.Headline,
    From: n.Status || '', To: doneKey(ctx, n) });
  toast(`${doneKey(ctx, n)}: ${n.Headline}`, { label: 'Undo', run: () => undo(ctx, op, n) });
  ctx.changed();
}

async function setState(ctx, n, to) {
  await enqueue({ Kind: 'state', Hash: n.Hash, File: n.Filename, Title: n.Headline, From: n.Status || '', To: to });
  toast(`${to || 'No keyword'}: ${n.Headline}`);
  ctx.changed();
}

// Undo takes the op back when it has not gone yet, else sends the reverse.
async function undo(ctx, op, n) {
  const still = (await ops()).find((o) => o.Id === op.Id && o.state === 'pending');
  if (still) await drop(op.Id);
  else await enqueue({ Kind: 'state', Hash: n.Hash, File: n.Filename, Title: n.Headline, From: op.To, To: op.From });
  ctx.changed();
}

const LATER = [
  { label: 'Tomorrow', value: 'tomorrow', icon: 'clock' },
  { label: 'This weekend', value: 'sat', icon: 'clock' },
  { label: 'Next week', value: '+1w', icon: 'clock' },
  { label: 'Pick a day…', value: '?', icon: 'today' },
  { label: 'Set a deadline…', value: 'deadline', icon: 'bell' },
  { label: 'Clear the scheduled date', value: '', icon: 'back' },
];

async function later(ctx, n) {
  const v = await sheet(n.Headline, LATER);
  if (v === null) return;
  let name = 'SCHEDULED', when = v;
  if (v === '?' || v === 'deadline') {
    if (v === 'deadline') name = 'DEADLINE';
    when = await askDate(ctx, name === 'DEADLINE' ? 'Deadline' : 'Schedule for');
    if (when === null) return;
  }
  await enqueue({ Kind: 'date', Hash: n.Hash, File: n.Filename, Title: n.Headline, Name: name, When: when });
  toast(when ? `${name === 'DEADLINE' ? 'Due' : 'Scheduled'} ${when}` : 'Date cleared');
  ctx.changed();
}

// askDate is a box for a typed date ("fri 2pm", "+3d", "2026-12-24"), read by
// the server when online so the person sees what it will be.
function askDate(ctx, title) {
  return sheet(title, null, (done) => {
    const out = h('div', { class: 'hint' }, 'tomorrow · fri 2pm · +3d · 2026-12-24 · mon +1w');
    const read = debounce(async (v) => {
      if (!v.trim()) { out.textContent = ' '; return; }
      try {
        const q = await postJSON('/mobile/quick', { Text: 'x ' + v, At: wallClock() });
        out.textContent = q && q.Scheduled ? q.Scheduled : 'not a date this reads';
      } catch { out.textContent = 'offline: read when it is sent'; }
    }, 300);
    const input = h('input', { type: 'text', class: 'field', placeholder: 'when?', autocomplete: 'off',
      enterkeyhint: 'done', oninput: (e) => read(e.target.value),
      onkeydown: (e) => { if (e.key === 'Enter') done(e.target.value.trim()); } });
    setTimeout(() => input.focus(), 50);
    return h('div', { class: 'ask' }, input, out,
      h('button', { class: 'primary', onclick: () => done(input.value.trim()) }, 'Set'));
  });
}

function rowFor(ctx, n, opts = {}) {
  const pend = opts.pending;
  let status = n.Status || '';
  const notes = [];
  if (pend && pend.Kind === 'state') status = pend.To === '*done' ? doneKey(ctx, n) : pend.To;
  if (pend && pend.Kind === 'date') notes.push(pend.When ? `→ ${pend.When}` : 'date cleared');
  if (pend && pend.Kind === 'refile') notes.push(`→ ${pend.TargetTitle}`);
  if (pend && pend.Kind === 'clockin') notes.push('clocking in');
  const done = isDone(ctx, status) || opts.done;
  const parent = n.Olp && n.Olp.length > 1 ? n.Olp[n.Olp.length - 2] : '';
  const file = (n.Filename || '').split('/').pop().replace(/\.org$/, '');
  const meta = h('div', { class: 'meta' },
    opts.time ? h('span', { class: 'time' }, opts.time) : null,
    opts.badge ? h('span', { class: 'badge ' + (opts.badgeClass || '') }, opts.badge) : null,
    n.Priority ? h('span', { class: 'prio' }, '#' + n.Priority) : null,
    h('span', { class: 'where' }, parent || file),
    (n.Tags || []).map((t) => h('span', { class: 'tag' }, t)),
    notes.map((t) => h('span', { class: 'pending-note' }, t)));
  const row = h('li', {
    class: 'row' + (done ? ' done' : '') + (pend ? ' pending' : ''),
    onclick: () => { if (!row.dataset.swiped) ctx.go('h=' + encodeURIComponent(n.Hash)); },
  }, h('div', { class: 'inner' },
    status ? h('span', { class: 'kw ' + (isDone(ctx, status) ? 'kw-done' : 'kw-todo') }, status) : null,
    h('div', { class: 'text' }, h('div', { class: 'title' }, opts.title || n.Headline), meta)));
  if (!done && n.Hash) {
    ctx.remember(n);
    swipe(row, { right: () => markDone(ctx, n), left: () => later(ctx, n) });
  }
  return row;
}

function section(title, rows, extra) {
  if (!rows.length) return null;
  return h('section', { class: 'group' }, h('h3', {}, title, extra ? h('small', {}, extra) : null),
    h('ul', { class: 'list' }, rows));
}

function errorBox(ctx, e) {
  if (e instanceof OfflineError) return empty('Offline, and nothing saved for this yet.', 'It fills in when the phone is back online.');
  return empty('Could not load this.', e.message);
}

// ---------------------------------------------------------------------------
// Today: the agenda from today through the week, overdue first.
// ---------------------------------------------------------------------------

export async function todayView(ctx) {
  ctx.title('Today');
  const t = today();
  const path = `/agenda?from=${t}&to=${addDays(t, 6)}&today=${t}`;
  await ctx.load(path, async (a, err) => {
    if (!a) { ctx.show(errorBox(ctx, err)); return; }
    const pend = await pendingByHash();
    const nodes = a.Nodes || [];
    const day0 = (a.Days || [])[0] || { Entries: [] };
    const late = [], timed = [], plain = [], due = [], closed = [];
    const seen = new Set();
    for (const e of day0.Entries || []) {
      const n = nodes[e.Node];
      if (!n) continue;
      const key = n.Hash + e.Kind;
      if (seen.has(key)) continue;
      seen.add(key);
      const time = e.HasTime ? e.Start.slice(11, 16) + (e.End && e.End.length > 11 ? '–' + e.End.slice(11, 16) : '') : '';
      const o = { pending: pend.get(n.Hash), time, title: e.Text || undefined };
      if (e.Kind === 'closed' || e.Done) { closed.push(rowFor(ctx, n, { ...o, done: true })); continue; }
      if (e.Late > 0) {
        late.push(rowFor(ctx, n, { ...o, badge: e.Kind === 'deadline' ? `due ${e.Late}d ago` : `${e.Late}d`, badgeClass: e.Kind === 'deadline' ? 'bad' : 'warn' }));
      } else if (e.Kind === 'deadline' && e.DueIn > 0) {
        due.push(rowFor(ctx, n, { ...o, badge: `due in ${e.DueIn}d`, badgeClass: 'warn' }));
      } else if (e.HasTime) {
        timed.push([e.Start, rowFor(ctx, n, { ...o, badge: e.Kind === 'deadline' ? 'due' : undefined, badgeClass: 'bad' })]);
      } else {
        plain.push(rowFor(ctx, n, { ...o, badge: e.Kind === 'deadline' ? 'due today' : n.IsHabit ? 'habit' : undefined, badgeClass: e.Kind === 'deadline' ? 'bad' : '' }));
      }
    }
    timed.sort((x, y) => (x[0] < y[0] ? -1 : 1));
    const upcoming = [];
    const warned = new Set((day0.Entries || []).filter((e) => e.Kind === 'deadline' && e.DueIn > 0).map((e) => e.Node));
    for (const d of (a.Days || []).slice(1)) {
      const rows = [];
      for (const e of d.Entries || []) {
        const n = nodes[e.Node];
        if (!n || e.Done || e.Kind === 'closed' || (e.Repeat && n.IsHabit)) continue;
        // A deadline already under "Coming due" is not listed again on its day.
        if (e.Kind === 'deadline' && warned.has(e.Node)) continue;
        rows.push(rowFor(ctx, n, { pending: pend.get(n.Hash), time: e.HasTime ? e.Start.slice(11, 16) : '',
          badge: e.Kind === 'deadline' ? 'due' : undefined, badgeClass: 'bad', title: e.Text || undefined }));
      }
      if (rows.length) upcoming.push(section(dayName(d.Date), rows));
    }
    const nothing = !late.length && !timed.length && !plain.length && !due.length;
    ctx.show(h('div', {},
      await clockBar(ctx),
      section('Overdue', late),
      section(dayName(t), [...timed.map((x) => x[1]), ...plain]),
      nothing ? empty('Nothing on today.', 'Swipe right on a task to finish it, left to put it off.') : null,
      section('Coming due', due),
      upcoming,
      closed.length ? h('details', { class: 'group' }, h('summary', {}, `Done today · ${closed.length}`), h('ul', { class: 'list' }, closed)) : null,
    ));
  });
}

async function clockBar(ctx) {
  const c = await ctx.peek('/clock');
  if (!c || !c.Active) return null;
  const since = c.Time && c.Time.Start ? String(c.Time.Start).slice(11, 16) : '';
  return h('div', { class: 'clockbar' }, icon('clock', 18), h('span', {}, since ? `Clocked in since ${since}` : 'A clock is running'),
    h('button', { onclick: async () => { await enqueue({ Kind: 'clockout' }); toast('Clocked out'); ctx.changed(); } }, 'Stop'));
}

// ---------------------------------------------------------------------------
// Inbox: what quick add filed, to sort out.
// ---------------------------------------------------------------------------

export async function inboxView(ctx) {
  ctx.title('Inbox');
  const q = ctx.config.Inbox || 'IsTask()';
  await ctx.load('/search?query=' + encodeURIComponent(q), async (list, err) => {
    const waiting = (await ops()).filter((o) => o.Kind === 'capture' || o.Kind === 'voice');
    const pend = await pendingByHash();
    const items = Array.isArray(list) ? list : [];
    if (!list && !waiting.length) { ctx.show(errorBox(ctx, err)); return; }
    const rows = items.filter((n) => !isDone(ctx, n.Status)).map((n) => {
      const row = rowFor(ctx, n, { pending: pend.get(n.Hash) });
      return row;
    });
    ctx.show(h('div', {},
      section('Waiting to send', waiting.map((o) => h('li', { class: 'row pending' }, h('div', { class: 'inner' },
        h('div', { class: 'text' }, h('div', { class: 'title' }, o.Text || (o.Kind === 'voice' ? 'Voice note' : '…')),
          h('div', { class: 'meta' }, h('span', { class: 'pending-note' }, o.state === 'pending' ? 'queued' : o.msg || o.state))))))),
      rows.length ? section(`To sort · ${rows.length}`, rows, 'swipe ← to schedule, tap to refile') :
        empty('Inbox zero.', 'Anything you add lands here.'),
    ));
  });
}

// ---------------------------------------------------------------------------
// Quick add, voice notes, and things shared from other apps.
// ---------------------------------------------------------------------------

export async function addView(ctx, params) {
  ctx.title('Add');
  let task = (await get('kv', 'task')) !== false;
  const images = []; // {id, url}
  const text = h('textarea', { class: 'quick', rows: 3, placeholder: 'Call the dentist fri 2pm #health !a',
    enterkeyhint: 'send', autocapitalize: 'sentences' });
  const body = h('textarea', { class: 'body', rows: 3, placeholder: 'Notes (optional)', hidden: true });
  const preview = h('div', { class: 'preview' }, ' ');
  const thumbs = h('div', { class: 'thumbs' });
  const recent = h('ul', { class: 'list recent' });
  const templates = ctx.config.Templates || [];
  const pick = templates.length > 1 ? h('select', { class: 'tpl' },
    templates.map((t) => h('option', { value: t, selected: t === ctx.config.Capture }, t))) : null;

  const read = debounce(async () => {
    const v = text.value.trim();
    if (!v) { set(preview, ' '); return; }
    try {
      const q = await postJSON('/mobile/quick', { Text: v, At: wallClock(), Task: task });
      if (!q || !q.Ok) { preview.textContent = (q && q.Msg) || ''; return; }
      set(preview, h('b', {}, q.Headline),
        q.Scheduled ? h('span', { class: 'chip' }, '⏰ ' + q.Scheduled) : null,
        q.Deadline ? h('span', { class: 'chip bad' }, 'due ' + q.Deadline) : null,
        q.Priority ? h('span', { class: 'chip' }, '#' + q.Priority) : null,
        (q.Tags || []).map((t) => h('span', { class: 'chip tag' }, t)));
    } catch { preview.textContent = 'Offline: dates and tags are read when it is sent.'; }
  }, 350);
  text.addEventListener('input', read);

  const seg = h('div', { class: 'seg' },
    h('button', { class: task ? 'on' : '', onclick: (e) => setTask(true, e) }, 'Task'),
    h('button', { class: task ? '' : 'on', onclick: (e) => setTask(false, e) }, 'Note'));
  // Money is a third kind of thing to add, there only when the server keeps books.
  ledgerState(ctx).then((st) => {
    if (st.state === 'on' && seg.isConnected) {
      seg.append(h('button', { onclick: () => location.replace('#money') }, 'Money'));
    }
  });
  function setTask(v) {
    task = v;
    put('kv', v, 'task');
    seg.children[0].className = v ? 'on' : '';
    seg.children[1].className = v ? '' : 'on';
    read();
  }

  const camera = h('input', { type: 'file', accept: 'image/*', capture: 'environment', multiple: true, hidden: true,
    onchange: async (e) => { for (const f of e.target.files) await addImage(f); e.target.value = ''; } });
  async function addImage(file) {
    const id = 'img-' + Date.now() + '-' + Math.random().toString(36).slice(2, 6);
    await put('blobs', file, id);
    const url = URL.createObjectURL(file);
    images.push({ id, url });
    thumbs.append(h('div', { class: 'thumb' }, h('img', { src: url, alt: '' }),
      h('button', { 'aria-label': 'Remove', onclick: async (ev) => {
        ev.currentTarget.parentElement.remove();
        images.splice(images.findIndex((x) => x.id === id), 1);
        await del('blobs', id);
      } }, '×')));
  }

  async function submit() {
    const v = text.value.trim();
    if (!v && !images.length) { text.focus(); return; }
    await enqueue({ Kind: 'capture', Text: v || 'Photo', Body: body.value.trim(), Task: task,
      Template: pick ? pick.value : '', Images: images.map((x) => x.id) });
    recent.prepend(h('li', { class: 'row pending' }, h('div', { class: 'inner' },
      h('div', { class: 'text' }, h('div', { class: 'title' }, v || 'Photo'), h('div', { class: 'meta' }, h('span', { class: 'pending-note' }, 'sending…'))))));
    text.value = '';
    body.value = '';
    body.hidden = true;
    set(thumbs);
    images.length = 0;
    set(preview, ' ');
    const r = await flush().catch(() => ({ offline: true }));
    const first = recent.firstChild?.querySelector('.pending-note');
    if (r.offline) { toast('Saved. It goes when the phone is back online.'); if (first) first.textContent = 'queued'; }
    else { toast('Added'); if (first) { first.textContent = 'added'; first.parentElement.parentElement.parentElement.parentElement.className = 'row'; } }
    ctx.changed();
    text.focus();
  }
  text.addEventListener('keydown', (e) => { if (e.key === 'Enter' && !e.shiftKey) { e.preventDefault(); submit(); } });

  ctx.show(h('div', { class: 'add' },
    text,
    preview,
    body,
    thumbs,
    h('div', { class: 'bar' },
      seg,
      pick,
      h('button', { class: 'round', 'aria-label': 'Add a photo', onclick: () => camera.click() }, icon('camera')),
      h('button', { class: 'round', 'aria-label': 'Record a voice note', onclick: () => voice(ctx) }, icon('mic')),
      h('button', { class: 'round', 'aria-label': 'Add notes', onclick: () => { body.hidden = !body.hidden; if (!body.hidden) body.focus(); } }, '¶'),
      h('button', { class: 'primary', onclick: submit }, 'Add')),
    camera,
    recent));

  // Something shared into the app: the newest share fills the form.
  if (params.get('share')) {
    const shares = await all('shares');
    const s = shares[shares.length - 1];
    await clear('shares');
    if (s) {
      const title = (s.title || '').trim();
      const url = (s.url || '').trim() || ((s.text || '').match(/https?:\/\/\S+/) || [''])[0];
      const words = (s.text || '').replace(url, '').trim();
      text.value = title || words || (url ? new URL(url).hostname : '');
      body.value = [url ? `[[${url}]${title ? `[${title.replace(/[\[\]]/g, '')}]` : ''}]` : '', title && words ? words : ''].filter(Boolean).join('\n');
      body.hidden = !body.value;
      for (const f of s.files || []) {
        if ((f.type || '').startsWith('image/')) await addImage(f);
        else if ((f.type || '').startsWith('audio/')) await reviewVoice(ctx, f, 0);
      }
      read();
    }
  }
  if (params.get('voice')) voice(ctx);
  else setTimeout(() => text.focus(), 80);
}

// voice records until stopped, then hands the take to reviewVoice.
async function voice(ctx) {
  if (!navigator.mediaDevices?.getUserMedia || !window.MediaRecorder) { toast('This browser cannot record.'); return; }
  let stream;
  try { stream = await navigator.mediaDevices.getUserMedia({ audio: true }); }
  catch { toast('The microphone was not allowed.'); return; }
  const mime = ['audio/webm;codecs=opus', 'audio/webm', 'audio/mp4'].find((m) => MediaRecorder.isTypeSupported(m)) || '';
  const rec = new MediaRecorder(stream, mime ? { mimeType: mime } : undefined);
  const parts = [];
  rec.ondataavailable = (e) => { if (e.data.size) parts.push(e.data); };
  const started = Date.now();
  rec.start();
  // One timer a second while recording, and none otherwise.
  const clock = h('div', { class: 'rec-time' }, '0:00');
  const tick = setInterval(() => {
    const s = Math.floor((Date.now() - started) / 1000);
    clock.textContent = `${Math.floor(s / 60)}:${String(s % 60).padStart(2, '0')}`;
  }, 1000);
  const keep = await sheet('Recording', null, (done) => h('div', { class: 'rec' },
    h('div', { class: 'rec-dot' }), clock,
    h('div', { class: 'rec-buttons' },
      h('button', { onclick: () => done(false) }, 'Cancel'),
      h('button', { class: 'primary', onclick: () => done(true) }, 'Stop'))));
  clearInterval(tick);
  const stopped = new Promise((r) => { rec.onstop = r; });
  rec.stop();
  await stopped;
  stream.getTracks().forEach((t) => t.stop());
  if (!keep) return;
  const blob = new Blob(parts, { type: rec.mimeType || 'audio/webm' });
  await reviewVoice(ctx, blob, (Date.now() - started) / 1000);
}

// reviewVoice transcribes a take while online so the words can be read and
// corrected before they are filed; offline (or with no transcriber) the take
// is queued and transcribed and filed as heard when the phone is back.
async function reviewVoice(ctx, blob, seconds) {
  const queue = async (why) => {
    const id = 'rec-' + Date.now();
    await put('blobs', blob, id);
    await enqueue({ Kind: 'voice', Voice: id, Seconds: seconds });
    flush().catch(() => {});
    toast(why || 'Voice note saved. It is transcribed and filed when the phone is back online.');
    ctx.changed();
  };
  if (!ctx.config.Voice) { await queue('Kept: the server has no transcriber (voice:), it will be filed as a recording.'); return; }
  let rec, tr;
  toast('Transcribing…');
  try {
    const f = new FormData();
    f.append('audio', blob, (blob.type || '').includes('mp4') ? 'note.m4a' : 'note.webm');
    f.append('seconds', String(seconds));
    const r = await call('/voice/recording', { method: 'POST', body: f });
    rec = await r.json();
    if (!r.ok || !rec.id) throw new Error(rec.Msg || 'upload failed');
    tr = await postJSON('/voice/transcribe', { id: rec.id });
    if (!tr || tr.Ok === false) throw new Error((tr && tr.Msg) || 'transcription failed');
  } catch (e) {
    if (e instanceof OfflineError) { await queue(); return; }
    if (!rec) { await queue(`Kept for later: ${e.message}`); return; }
    tr = { text: '' };
    toast(`Could not transcribe: ${e.message}`);
  }
  const words = (tr.text || '').trim();
  const headline = h('input', { class: 'field', value: firstWords(words) || 'Voice note' });
  const area = h('textarea', { class: 'body', rows: 6 }, words);
  const ok = await sheet('Voice note', null, (done) => h('div', { class: 'ask' }, headline, area,
    h('div', { class: 'rec-buttons' },
      h('button', { onclick: () => done(false) }, 'Discard'),
      h('button', { class: 'primary', onclick: () => done(true) }, 'File it'))));
  if (!ok) {
    call('/voice/recording/' + encodeURIComponent(rec.id), { method: 'DELETE' }).catch(() => {});
    return;
  }
  try {
    const j = await postJSON('/voice/note', { headline: headline.value.trim() || 'Voice note', text: area.value,
      id: rec.id, keepAudio: true, seconds, model: tr.model || '' });
    if (!j || j.Ok === false) throw new Error((j && j.Msg) || 'not filed');
    toast('Voice note filed');
    ctx.changed();
  } catch (e) {
    toast(`Not filed: ${e.message}`);
  }
}

// ---------------------------------------------------------------------------
// Search.
// ---------------------------------------------------------------------------

// Plain words search titles and text; anything that looks like a query (a
// call, a :tag:, a keyword) goes to the server as one.
function toQuery(s, ctx) {
  const v = s.trim();
  const keys = [...(ctx.config.TodoKeys || []), ...(ctx.config.DoneKeys || [])];
  if (/[()]/.test(v) || /(^|\s):\w/.test(v) || keys.includes(v.split(/\s+/)[0])) return v;
  const re = '(?i)' + v.replace(/[.*+?^${}()|[\]\\]/g, '\\$&').replace(/"/g, '\\"');
  return `MatchHeadline("${re}") || MatchContent("${re}")`;
}

export async function searchView(ctx, params) {
  ctx.title('Search');
  const recent = (await get('kv', 'searches')) || [];
  const results = h('div', {});
  const input = h('input', { type: 'search', class: 'field', placeholder: 'words, :tag:, IsTask() && HasTags("home")',
    value: params.get('q') || '', enterkeyhint: 'search' });
  const run = async (q) => {
    q = q.trim();
    if (!q) { showRecent(); return; }
    const next = [q, ...recent.filter((x) => x !== q)].slice(0, 8);
    put('kv', next, 'searches');
    history.replaceState(null, '', '#search?q=' + encodeURIComponent(q));
    await ctx.load('/search?query=' + encodeURIComponent(toQuery(q, ctx)), async (list, err) => {
      if (!list) { set(results, errorBox(ctx, err)); return; }
      if (!Array.isArray(list)) { set(results, empty('That query did not read.', list.Msg)); return; }
      const pend = await pendingByHash();
      set(results, list.length ? section(`${list.length} found`, list.slice(0, 200).map((n) => rowFor(ctx, n, { pending: pend.get(n.Hash) }))) : empty('Nothing found.'));
    }, results);
  };
  const showRecent = () => set(results, recent.length ? section('Recent', recent.map((q) =>
    h('li', { class: 'row', onclick: () => { input.value = q; run(q); } }, h('div', { class: 'inner' }, h('div', { class: 'text' }, h('div', { class: 'title' }, q)))))) : empty('Search your notes.', 'Results are kept, so a search made online still reads offline.'));
  input.addEventListener('keydown', (e) => { if (e.key === 'Enter') { input.blur(); run(input.value); } });
  ctx.show(h('div', {}, h('div', { class: 'searchbar' }, input), results));
  if (input.value) run(input.value); else showRecent();
}

// ---------------------------------------------------------------------------
// One heading.
// ---------------------------------------------------------------------------

export async function headingView(ctx, hash) {
  ctx.title('');
  const known = ctx.recall(hash);
  const hp = hashPath(hash);
  const body = h('div', { class: 'orgbody' });
  const head = h('div', {});
  ctx.show(h('div', { class: 'heading' }, h('button', { class: 'back', onclick: () => history.back() }, icon('back'), 'Back'), head, body));
  const draw = async (t) => {
    const n = { ...(known || {}), ...(t || {}) };
    if (!n.Hash) n.Hash = hash;
    const pend = (await pendingByHash()).get(hash);
    let status = n.Status || '';
    if (pend && pend.Kind === 'state') status = pend.To === '*done' ? doneKey(ctx, n) : pend.To;
    const keys = [...(n.TodoKeys || ctx.config.TodoKeys || []), ...(n.DoneKeys || ctx.config.DoneKeys || [])];
    const sched = n.Scheduled && n.Scheduled.Text, dl = n.Deadline && n.Deadline.Text;
    set(head, 
      h('div', { class: 'kws' }, [...keys, ''].map((k) => h('button', {
        class: 'kw ' + (k === status ? 'on ' : '') + (isDone(ctx, k) ? 'kw-done' : 'kw-todo'),
        onclick: () => { if (k !== status) setState(ctx, { ...n, Status: status }, k).then(() => draw(t)); },
      }, k || '—'))),
      h('h2', { class: 'htitle' }, n.Headline || '…'),
      h('div', { class: 'meta' },
        (n.Olp || []).slice(0, -1).map((o) => h('span', { class: 'where' }, o)),
        h('span', { class: 'where' }, (n.Filename || '').split('/').pop()),
        (n.Tags || []).map((x) => h('span', { class: 'tag' }, x))),
      sched || dl ? h('div', { class: 'dates' }, sched ? h('span', {}, 'Scheduled ', h('b', {}, sched)) : null,
        dl ? h('span', {}, 'Deadline ', h('b', {}, dl)) : null) : null,
      pend ? h('div', { class: 'pending-note' }, 'Waiting to send: ' + (pend.msg || pend.Kind)) : null,
      h('div', { class: 'actions' },
        h('button', { onclick: () => later(ctx, { ...n, Status: status }) }, icon('clock', 18), 'Schedule'),
        h('button', { onclick: async () => { await enqueue({ Kind: 'clockin', Hash: n.Hash, File: n.Filename, Title: n.Headline }); toast('Clocked in'); ctx.changed(); } }, icon('clock', 18), 'Clock in'),
        h('button', { onclick: () => refile(ctx, n) }, icon('inbox', 18), 'Refile')));
  };
  await draw(null);
  await ctx.load('/hash/' + hp, async (t) => { if (t && t.Hash !== undefined) { ctx.remember({ ...(known || {}), ...t }); await draw(t); } }, head);
  await ctx.load('/todohtml/' + hp, async (f, err) => {
    if (!f) { set(body, err instanceof OfflineError ? empty('Not saved for offline yet.') : empty('')); return; }
    // The server renders the heading; scripts in innerHTML do not run, and
    // links leave the app rather than replacing it.
    body.innerHTML = f.Content || '';
    for (const a of body.querySelectorAll('a[href]')) { a.target = '_blank'; a.rel = 'noopener'; }
  }, body);
}

async function refile(ctx, n) {
  const list = await ctx.peek('/refile/targets?depth=3', true);
  const targets = (list && list.Targets) || [];
  if (!targets.length) { toast('No refile targets (offline, and none saved yet).'); return; }
  const picked = await sheet('Refile to', null, (done) => {
    const ul = h('ul', { class: 'list targets' });
    const item = (t) => {
      const where = [(t.Filename || '').split('/').pop(), ...(t.Olp || []).slice(0, -1)].join(' / ');
      return h('li', { class: 'row', onclick: () => done(t) },
        h('div', { class: 'inner' },
          h('div', { class: 'text' },
            h('div', { class: 'title' }, (t.Olp || []).slice(-1)[0] || t.Filename),
            h('div', { class: 'meta' }, h('span', { class: 'where' }, where)))));
    };
    const fill = (q) => {
      const ql = q.toLowerCase();
      const hits = targets.filter((t) => t.Hash && t.Hash !== n.Hash && (!ql ||
        (t.Olp || []).join(' / ').toLowerCase().includes(ql) || (t.Filename || '').toLowerCase().includes(ql)));
      set(ul, ...hits.slice(0, 60).map(item));
    };
    const input = h('input', { type: 'search', class: 'field', placeholder: 'filter', oninput: (e) => fill(e.target.value) });
    fill('');
    return h('div', { class: 'ask' }, input, ul);
  });
  if (!picked) return;
  await enqueue({ Kind: 'refile', Hash: n.Hash, File: n.Filename, Title: n.Headline,
    Target: picked.Hash, TargetFile: picked.Filename, TargetTitle: (picked.Olp || []).slice(-1)[0] || '' });
  toast('Refiled to ' + ((picked.Olp || []).slice(-1)[0] || 'there'));
  ctx.changed();
}

// ---------------------------------------------------------------------------
// More: near me, the outbox, notifications, this phone.
// ---------------------------------------------------------------------------

const toRad = (d) => (d * Math.PI) / 180;
function km(a, b) {
  const R = 6371, dLat = toRad(b.lat - a.lat), dLon = toRad(b.lon - a.lon);
  const x = Math.sin(dLat / 2) ** 2 + Math.cos(toRad(a.lat)) * Math.cos(toRad(b.lat)) * Math.sin(dLon / 2) ** 2;
  return 2 * R * Math.asin(Math.sqrt(x));
}
const fmtKm = (k) => (k < 1 ? `${Math.round(k * 1000)} m` : k < 10 ? `${k.toFixed(1)} km` : `${Math.round(k)} km`);

export async function nearView(ctx) {
  ctx.title('Near me');
  const out = h('div', {}, empty('Finding where you are…'));
  ctx.show(h('div', {}, h('button', { class: 'back', onclick: () => history.back() }, icon('back'), 'Back'), out));
  // One fix, coarse, a few minutes old is fine: GPS is the costliest thing a
  // phone does, and "which errands are near" does not need it.
  const pos = await new Promise((res) => navigator.geolocation
    ? navigator.geolocation.getCurrentPosition((p) => res(p.coords), () => res(null), { enableHighAccuracy: false, maximumAge: 300000, timeout: 15000 })
    : res(null));
  if (!pos) { set(out, empty('Location is off or not allowed.')); return; }
  const here = { lat: pos.latitude, lon: pos.longitude };
  await ctx.load('/map/places?query=' + encodeURIComponent('IsTask()'), async (a, err) => {
    if (!a) { set(out, errorBox(ctx, err)); return; }
    const places = (a.Places || []).filter((p) => p.Has && !p.Done).map((p) => ({ p, d: km(here, { lat: p.Lat, lon: p.Lon }) }))
      .sort((x, y) => x.d - y.d).slice(0, 50);
    if (!places.length) { set(out, empty('No open tasks with a place.', 'Give a task a :LOCATION: and it shows here.')); return; }
    set(out, section('Open tasks by distance', places.map(({ p, d }) => rowFor(ctx,
      { Hash: p.Hash, Headline: p.Title, Status: p.Keyword, Filename: p.Filename, Tags: p.Tags },
      { badge: fmtKm(d), title: p.Title }))));
  }, out);
}

export async function moreView(ctx) {
  ctx.title('More');
  const a = await getAuth();
  const list = await ops();
  const stuck = list.filter((o) => o.state !== 'pending');
  const waiting = list.filter((o) => o.state === 'pending');
  const pushOn = !!(await get('kv', 'pushEndpoint'));
  const last = await get('kv', 'lastSync');
  const describe = (o) => o.Kind === 'state' ? `${o.To} ${o.Title}` : o.Kind === 'date' ? `${o.Name.toLowerCase()} ${o.When || 'cleared'}: ${o.Title}`
    : o.Kind === 'capture' ? `add ${o.Text}` : o.Kind === 'ledger' ? describeMoney(o) : o.Kind === 'refile' ? `refile ${o.Title} → ${o.TargetTitle}` : o.Kind === 'voice' ? 'voice note' : o.Kind;

  const money = await moneyEntry(ctx);
  ctx.show(h('div', { class: 'more' },
    ctx.config.Map ? h('button', { class: 'tile', onclick: () => ctx.go('near') }, icon('pin'), h('span', {}, 'Tasks near me')) : null,
    money.tile,
    section('Sync', [
      h('li', { class: 'kv' }, h('span', {}, 'Last synced'), h('b', {}, last ? new Date(last).toLocaleTimeString() : 'never')),
      h('li', { class: 'kv' }, h('span', {}, 'Waiting to send'), h('b', {}, String(waiting.length))),
      h('li', { class: 'kv' }, h('button', { onclick: async () => { await ctx.sync(true); moreView(ctx); } }, 'Sync now'),
        h('button', { onclick: async () => { await clear('cache'); toast('Saved copies cleared'); ctx.sync(true); } }, 'Clear saved copies')),
    ]),
    stuck.length ? section('Needs a look', stuck.map((o) => h('li', { class: 'row stuck' }, h('div', { class: 'inner' },
      h('div', { class: 'text' }, h('div', { class: 'title' }, describe(o)), h('div', { class: 'meta' }, h('span', { class: 'bad' }, o.msg || o.state))),
      h('div', { class: 'rowbtns' },
        o.Kind === 'ledger' ? h('button', { onclick: () => ctx.go('money?edit=' + encodeURIComponent(o.Id)) }, 'Edit') : null,
        h('button', { onclick: async () => { await retry(o.Id); await ctx.sync(true); moreView(ctx); } }, 'Retry'),
        h('button', { onclick: async () => { await drop(o.Id); if (o.Kind === 'ledger') await recordMoney(o, 'gone'); moreView(ctx); } }, 'Drop')))))) : null,
    section('Notifications', [
      h('li', { class: 'kv' }, h('span', {}, ctx.config.PushKey ? (pushOn ? 'On for this phone' : 'Off') : 'Off on the server (mobile.push)'),
        ctx.config.PushKey ? h('button', { onclick: async () => {
          try { pushOn ? await pushOff(a) : await pushUp(ctx, a); } catch (e) { toast(e.message); }
          moreView(ctx);
        } }, pushOn ? 'Turn off' : 'Turn on') : null),
      pushOn ? h('li', { class: 'kv' }, h('span', {}, 'Reminders, deadlines, watches'),
        h('button', { onclick: async () => { const j = await postJSON('/mobile/push/test', {}).catch((e) => ({ Msg: e.message })); toast(j.Msg || 'sent'); } }, 'Test')) : null,
    ]),
    section('This phone', [
      h('li', { class: 'kv' }, h('span', {}, 'Logged in as'), h('b', {}, a ? a.user : '')),
      h('li', { class: 'kv' }, h('span', {}, 'Server'), h('b', {}, location.host)),
      h('li', { class: 'kv' }, h('span', {}, 'Version'), h('b', {}, ctx.config.Version || '')),
      money.line,
      h('li', { class: 'kv' }, h('a', { href: '/', target: '_blank', rel: 'noopener' }, 'Open worg'),
        h('button', { class: 'danger', onclick: async () => {
          if (!confirm('Unpair this phone? Edits not sent yet are lost.')) return;
          await pushOff(a).catch(() => {});
          await setAuth(null);
          for (const s of ['cache', 'outbox', 'blobs', 'kv']) await clear(s);
          location.hash = '#pair';
          location.reload();
        } }, 'Unpair')),
    ])));
}

function keyBytes(b64) {
  const s = atob(b64.replace(/-/g, '+').replace(/_/g, '/') + '==='.slice((b64.length + 3) % 4));
  return Uint8Array.from(s, (c) => c.charCodeAt(0));
}

export async function pushUp(ctx, a) {
  if (!('PushManager' in window)) throw new Error('This browser has no push. Install the app from Chrome first.');
  const perm = await Notification.requestPermission();
  if (perm !== 'granted') throw new Error('Notifications were not allowed.');
  const reg = await navigator.serviceWorker.ready;
  let sub = await reg.pushManager.getSubscription();
  if (!sub) sub = await reg.pushManager.subscribe({ userVisibleOnly: true, applicationServerKey: keyBytes(ctx.config.PushKey) });
  const j = await postJSON('/mobile/push/subscribe', { Device: a.device, Subscription: sub.toJSON() });
  if (!j || !j.Ok) throw new Error((j && j.Msg) || 'the server did not take it');
  await put('kv', sub.endpoint, 'pushEndpoint');
  toast('Notifications on');
}

async function pushOff(a) {
  const reg = await navigator.serviceWorker.ready;
  const sub = await reg.pushManager.getSubscription();
  if (sub) {
    await postJSON('/mobile/push/unsubscribe', { Device: a.device, Endpoint: sub.endpoint }).catch(() => {});
    await sub.unsubscribe();
  }
  await del('kv', 'pushEndpoint');
}

// ---------------------------------------------------------------------------
// Pairing.
// ---------------------------------------------------------------------------

function deviceName() {
  const ua = navigator.userAgent;
  const m = ua.match(/Android [\d.]+; ([^;)]+?)(?: Build|\))/);
  if (m && m[1] && m[1] !== 'K') return m[1].trim();
  if (/Android/.test(ua)) return 'Android phone';
  if (/iPhone|iPad/.test(ua)) return 'iPhone';
  return 'Browser';
}

export async function pairView(ctx, code) {
  ctx.title('Pair');
  const msg = h('p', { class: 'hint' });
  const redeem = async (c) => {
    msg.textContent = 'Pairing…';
    let r, j;
    try {
      r = await fetch('/mobile/pair/redeem', { method: 'POST', headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ Code: c, Device: deviceName() }) });
      j = await r.json();
    } catch { msg.textContent = 'Could not reach the server from here.'; return; }
    if (!r.ok || !j.Ok) { msg.textContent = j.Msg || 'That code did not work.'; return; }
    await setAuth({ token: j.Token, expiresAt: j.ExpiresAt, user: j.User, device: j.Device });
    history.replaceState(null, '', '#today');
    await ctx.boot();
    if (ctx.config.PushKey && 'PushManager' in window) {
      const yes = await sheet('Notifications?', [
        { label: 'Yes, tell me about reminders and deadlines', value: true, icon: 'bell' },
        { label: 'Not now', value: false }]);
      if (yes) { try { await pushUp(ctx, await getAuth()); } catch (e) { toast(e.message); } }
    }
  };
  const input = h('input', { class: 'field code', placeholder: 'ABCD-EFGH-JK', autocapitalize: 'characters', autocomplete: 'off' });
  // On plain http (a VPN address before https is set up) the app works, but
  // Chrome will not install it, keep it offline or send it notifications.
  const insecure = !window.isSecureContext ? h('div', { class: 'notice' },
    h('b', {}, 'This address is not https.'),
    ' The app works, but cannot be installed, used offline or send notifications. If your server uses ',
    h('code', {}, 'orgs cert -ca'), ', ', h('a', { href: '/mobile/ca.crt' }, 'download its certificate'),
    ', install it (Settings › Security › Encryption & credentials › Install a certificate › CA certificate), then open the https address instead.') : null;
  ctx.show(h('div', { class: 'pair' },
    insecure,
    h('img', { src: 'icon-192.png', alt: '', width: 96, height: 96 }),
    h('h2', {}, 'Pair this phone'),
    h('p', {}, 'On your computer run ', h('code', {}, 'orgs pair'), ' and scan the QR code it shows with this phone\'s camera. Or type the code here:'),
    input,
    h('button', { class: 'primary', onclick: () => redeem(input.value) }, 'Pair'),
    msg));
  if (code) { input.value = code; redeem(code); }
}
