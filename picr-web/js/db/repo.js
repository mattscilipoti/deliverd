// The repository: every route in one pool, plus the settings, kept in a store. Each record has an
// id, a hybrid logical clock stamp (updatedAt) and a tombstone (deleted) instead of being removed.
// That is what lets two devices merge later: per record, the later stamp wins, and settings are
// stamped per field so two devices that changed different costs both keep their change.
//
// A route here is picr's route plus id, setId (always POOL), updatedAt and deleted; loadRoutes
// gives back the plain route (with its id, and source if it was imported) and nothing else. The
// "sets" collection is only read, once, to merge the sets an earlier version kept into the pool.

import { nextEntry } from '../core/route.js';
import { defaultSettings } from '../core/settings.js';
import { createClock } from './hlc.js';

export const POOL = 'pool';

const BOOKKEEPING = ['setId', 'updatedAt', 'deleted'];
const plain = (rec) => Object.fromEntries(Object.entries(rec).filter(([k]) => !BOOKKEEPING.includes(k)));

// sameRoute is what makes two routes the same one when a file is imported again: when it was
// posted and what it is. The entry number and the closed time are left out, as those change.
export const routeKey = (r) => [r.postedAt ?? 0, r.pay, r.miles, r.duration, r.deliveries, r.origin ?? '', r.destination ?? '', r.vendor ?? '', r.carrier ?? '']
  .map((v) => String(v).toLowerCase()).join('|');

export async function createRepo(store, { wall = Date.now, uuid = () => crypto.randomUUID() } = {}) {
  let deviceMeta = await store.get('meta', 'deviceId');
  if (!deviceMeta) {
    deviceMeta = { key: 'deviceId', value: uuid().slice(0, 8) };
    await store.put('meta', deviceMeta);
  }
  const clock = createClock(deviceMeta.value, wall);

  const live = async () => (await store.byIndex('routes', 'setId', POOL)).filter((r) => !r.deleted);

  const repo = {
    deviceId: deviceMeta.value,

    async getMeta(key) { return (await store.get('meta', key))?.value; },
    async setMeta(key, value) { await store.put('meta', { key, value }); },

    // loadRoutes is every route, in the order they were entered (by entry number).
    async loadRoutes() {
      const recs = await live();
      recs.sort((a, b) => (a.entry ?? 1e9) - (b.entry ?? 1e9) || (a.id < b.id ? -1 : 1));
      return recs.map(plain);
    },

    // saveRoute adds or changes a route (giving it an id if it has none) and returns it.
    async saveRoute(route) {
      const r = { ...route, id: route.id ?? uuid() };
      await store.put('routes', { ...r, setId: POOL, updatedAt: clock.now(), deleted: false });
      return r;
    },

    async removeRoute(id) {
      const r = await store.get('routes', id);
      if (r) await store.put('routes', { ...r, deleted: true, updatedAt: clock.now() });
    },

    // importRoutes adds routes, e.g. read from a picr file, skipping any already here (same
    // sameRoute key) and numbering the rest after the ones that are. source says where they came
    // from. It returns {added, skipped}, with the routes that were added.
    async importRoutes(routes, source = '') {
      const have = new Set((await repo.loadRoutes()).map(routeKey));
      let entry = nextEntry(await repo.loadRoutes());
      const added = [];
      let skipped = 0;
      for (const r of routes) {
        const key = routeKey(r);
        if (have.has(key)) {
          skipped++;
          continue;
        }
        have.add(key);
        const { id, ...rest } = r;
        added.push(await repo.saveRoute({ ...rest, entry: entry++, ...(source ? { source } : {}) }));
      }
      return { added, skipped };
    },

    // mergeOldSets moves the routes of the named sets an earlier version kept into the pool, once.
    async mergeOldSets() {
      const sets = (await store.all('sets')).filter((s) => !s.deleted).sort((a, b) => a.name.localeCompare(b.name));
      for (const s of sets) {
        const old = (await store.byIndex('routes', 'setId', s.id)).filter((r) => !r.deleted)
          .sort((a, b) => (a.entry ?? 1e9) - (b.entry ?? 1e9));
        await repo.importRoutes(old.map(plain), s.name);
        for (const r of old) await store.put('routes', { ...r, deleted: true, updatedAt: clock.now() });
        await store.put('sets', { ...s, deleted: true, updatedAt: clock.now() });
      }
      return sets.length;
    },

    // settings are kept as values with the stamp of each field's last change
    async loadSettings() {
      const doc = await store.get('settings', 'settings');
      return { ...defaultSettings(), ...(doc?.values ?? {}) };
    },

    async saveSettings(next) {
      const doc = (await store.get('settings', 'settings')) ?? { id: 'settings', values: {}, stamps: {} };
      const before = { ...defaultSettings(), ...doc.values };
      for (const [k, v] of Object.entries(next)) {
        if (JSON.stringify(v) === JSON.stringify(before[k])) continue;
        doc.values[k] = v;
        doc.stamps[k] = clock.now();
      }
      await store.put('settings', doc);
    },
  };
  await repo.mergeOldSets();
  return repo;
}
