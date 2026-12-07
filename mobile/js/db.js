// IndexedDB, as small as it can be. Shared by the page and the service worker
// (which is why it is not localStorage: a worker cannot read that).
//
// Stores:
//   kv      - the login, the reload counter last seen, settings
//   cache   - answers from the server by path: {data, index, at}
//   outbox  - edits not yet applied on the server, by Id (sorts by time)
//   blobs   - pictures and recordings waiting to go up with an edit
//   shares  - something shared into the app, waiting for the page to open

const NAME = 'orgs-mobile';
const VERSION = 1;
const STORES = ['kv', 'cache', 'outbox', 'blobs', 'shares'];

let opening = null;

function open() {
  if (!opening) {
    opening = new Promise((resolve, reject) => {
      const req = indexedDB.open(NAME, VERSION);
      req.onupgradeneeded = () => {
        const d = req.result;
        for (const s of STORES) {
          if (!d.objectStoreNames.contains(s)) {
            d.createObjectStore(s, s === 'outbox' ? { keyPath: 'Id' } : undefined);
          }
        }
      };
      req.onsuccess = () => resolve(req.result);
      req.onerror = () => { opening = null; reject(req.error); };
    });
  }
  return opening;
}

async function run(store, mode, fn) {
  const d = await open();
  return new Promise((resolve, reject) => {
    const t = d.transaction(store, mode);
    const req = fn(t.objectStore(store));
    t.oncomplete = () => resolve(req ? req.result : undefined);
    t.onerror = () => reject(t.error);
    t.onabort = () => reject(t.error);
  });
}

export const get = (store, key) => run(store, 'readonly', (s) => s.get(key));
export const all = (store) => run(store, 'readonly', (s) => s.getAll());
export const keys = (store) => run(store, 'readonly', (s) => s.getAllKeys());
export const del = (store, key) => run(store, 'readwrite', (s) => s.delete(key));
export const clear = (store) => run(store, 'readwrite', (s) => s.clear());
// put(store, value) for the outbox (its key is in the value), put(store, value, key) elsewhere.
export const put = (store, value, key) =>
  run(store, 'readwrite', (s) => (key === undefined ? s.put(value) : s.put(value, key)));
