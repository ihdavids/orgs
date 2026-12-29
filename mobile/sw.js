// The service worker: what makes the app start with no signal, take things
// shared from other apps, show notifications, and send edits when the network
// comes back with the app closed.
//
// The app's own files are served from the cache at once and fetched again
// behind it (stale-while-revalidate), so an update to the app reaches the
// phone one start later without anybody bumping a version. Requests to the
// api are not touched here: the page caches the answers itself (IndexedDB),
// keyed on the server's reload counter, which is what knows when they are stale.

import { flush } from './js/outbox.js';
import { put } from './js/db.js';

const CACHE = 'orgs-m-3';
const SHELL = [
  './', 'index.html', 'app.css', 'manifest.webmanifest', 'icon-192.png', 'icon-512.png',
  'js/app.js', 'js/api.js', 'js/db.js', 'js/outbox.js', 'js/views.js', 'js/ui.js',
  'js/money.js', 'js/moneyview.js', 'js/ledgerq.js',
];

self.addEventListener('install', (e) => {
  e.waitUntil(caches.open(CACHE).then((c) => c.addAll(SHELL)).then(() => self.skipWaiting()));
});

self.addEventListener('activate', (e) => {
  e.waitUntil((async () => {
    for (const k of await caches.keys()) if (k !== CACHE) await caches.delete(k);
    await self.clients.claim();
  })());
});

async function fromShell(req) {
  const cache = await caches.open(CACHE);
  // ignoreVary: the server answers Vary: Origin (its cors handler), and a
  // module script is asked for with an Origin the precache's fetch did not
  // send - so without it the two never match and an offline start fails.
  const hit = await cache.match(req, { ignoreSearch: true, ignoreVary: true });
  const fresh = fetch(req).then((r) => {
    if (r.ok) cache.put(req, r.clone());
    return r;
  }).catch(() => null);
  if (hit) return hit;
  return (await fresh) || new Response('offline', { status: 503 });
}

// Something shared from another app (the manifest's share_target): kept for
// the page, which opens on the quick add with it filled in.
async function share(req) {
  const form = await req.formData();
  const files = form.getAll('media').filter((f) => f && f.size);
  await put('shares', {
    title: form.get('title') || '', text: form.get('text') || '', url: form.get('url') || '',
    files, at: Date.now(),
  }, Date.now());
  return Response.redirect('./#add?share=1', 303);
}

self.addEventListener('fetch', (e) => {
  const url = new URL(e.request.url);
  if (url.origin !== location.origin || !url.pathname.startsWith('/m/')) return;
  if (e.request.method === 'POST' && url.pathname === '/m/share') {
    e.respondWith(share(e.request));
    return;
  }
  if (e.request.method !== 'GET') return;
  if (e.request.mode === 'navigate') {
    e.respondWith(fromShell(new Request('./', { credentials: 'same-origin' })));
    return;
  }
  e.respondWith(fromShell(e.request));
});

// A notification from the server (mobilepush.go's pushPayload).
self.addEventListener('push', (e) => {
  let p = {};
  try { p = e.data ? e.data.json() : {}; } catch { p = { title: 'orgs', body: e.data && e.data.text() }; }
  e.waitUntil(self.registration.showNotification(p.title || 'orgs', {
    body: p.body || '',
    tag: p.tag || undefined,
    renotify: !!p.tag,
    icon: 'icon-192.png',
    badge: 'icon-192.png',
    requireInteraction: !!p.urgent,
    data: { hash: p.hash || '', file: p.file || '', headline: p.headline || '' },
    actions: p.hash ? [{ action: 'done', title: 'Done' }, { action: 'tomorrow', title: 'Tomorrow' }] : [],
  }));
});

// A tap on a notification opens the heading; its buttons edit it without
// opening anything (through the outbox, so they work on a poor signal too).
self.addEventListener('notificationclick', (e) => {
  const d = e.notification.data || {};
  e.notification.close();
  e.waitUntil((async () => {
    if ((e.action === 'done' || e.action === 'tomorrow') && d.hash) {
      const { enqueue } = await import('./js/outbox.js');
      if (e.action === 'done') {
        await enqueue({ Kind: 'state', Hash: d.hash, File: d.file, Title: d.headline, To: '*done', From: '*' });
      } else {
        await enqueue({ Kind: 'date', Hash: d.hash, File: d.file, Title: d.headline, Name: 'SCHEDULED', When: 'tomorrow' });
      }
      await flush().catch(() => {});
      return;
    }
    const target = d.hash ? './#h=' + encodeURIComponent(d.hash) : './#today';
    const open = await self.clients.matchAll({ type: 'window', includeUncontrolled: true });
    for (const c of open) {
      if (new URL(c.url).pathname.startsWith('/m/')) {
        await c.focus();
        c.postMessage({ go: target.slice(2) });
        return;
      }
    }
    await self.clients.openWindow(target);
  })());
});

self.addEventListener('sync', (e) => {
  if (e.tag === 'outbox') e.waitUntil(flush());
});
