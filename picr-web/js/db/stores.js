// The storage underneath the repository: a few keyed collections with get, put, delete, list all
// and list by an indexed field. IndexedDB holds them in the browser; the in-memory one is for tests.
//   sets, routes: keyed by id; routes are indexed by setId
//   settings: keyed by id ("settings"); meta: keyed by key

const SPECS = {
  sets: { keyPath: 'id' },
  routes: { keyPath: 'id', indexes: ['setId'] },
  settings: { keyPath: 'id' },
  meta: { keyPath: 'key' },
};

export function memoryStore() {
  const data = Object.fromEntries(Object.keys(SPECS).map((n) => [n, new Map()]));
  const copy = (v) => (v === undefined ? v : structuredClone(v));
  return {
    async get(name, key) { return copy(data[name].get(key)); },
    async put(name, rec) { data[name].set(rec[SPECS[name].keyPath], copy(rec)); },
    async del(name, key) { data[name].delete(key); },
    async all(name) { return [...data[name].values()].map(copy); },
    async byIndex(name, index, value) { return [...data[name].values()].filter((r) => r[index] === value).map(copy); },
  };
}

const wrap = (req) => new Promise((resolve, reject) => {
  req.onsuccess = () => resolve(req.result);
  req.onerror = () => reject(req.error);
});

export async function indexedDbStore(name = 'picr-web') {
  const db = await new Promise((resolve, reject) => {
    const open = indexedDB.open(name, 1);
    open.onupgradeneeded = () => {
      for (const [n, spec] of Object.entries(SPECS)) {
        const os = open.result.createObjectStore(n, { keyPath: spec.keyPath });
        for (const i of spec.indexes ?? []) os.createIndex(i, i);
      }
    };
    open.onsuccess = () => resolve(open.result);
    open.onerror = () => reject(open.error);
  });
  const os = (n, mode = 'readonly') => db.transaction(n, mode).objectStore(n);
  return {
    get: (n, key) => wrap(os(n).get(key)),
    put: (n, rec) => wrap(os(n, 'readwrite').put(rec)),
    del: (n, key) => wrap(os(n, 'readwrite').delete(key)),
    all: (n) => wrap(os(n).getAll()),
    byIndex: (n, index, value) => wrap(os(n).index(index).getAll(value)),
  };
}
