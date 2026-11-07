import test from 'node:test';
import assert from 'node:assert/strict';
import { createClock, parseStamp } from '../js/db/hlc.js';
import { memoryStore } from '../js/db/stores.js';
import { createRepo } from '../js/db/repo.js';
import { MIN } from '../js/core/parse.js';

const route = (o = {}) => ({ pay: 45, miles: 20, duration: 90 * MIN, deliveries: 3, ...o });
const newRepo = (wall) => {
  let n = 0;
  return createRepo(memoryStore(), { wall, uuid: () => `id${++n}-xxxxxxxx` });
};

test('clock stamps always increase and sort as text', () => {
  let t = 1000;
  const c = createClock('dev', () => t);
  const a = c.now();
  const b = c.now(); // same millisecond
  t = 999; // the wall clock went backwards
  const d = c.now();
  t = 5000;
  const e = c.now();
  assert.ok(a < b && b < d && d < e, [a, b, d, e].join(' '));
  assert.deepEqual(parseStamp(e), { ms: 5000, counter: 0, device: 'dev' });
});

test('a stamp received from another device makes the next one later', () => {
  const x = createClock('x', () => 100);
  const y = createClock('y', () => 100);
  y.receive(createClock('z', () => 9000).now());
  assert.ok(y.now() > x.now());
  assert.equal(parseStamp(y.now()).ms, 9000);
});

test('routes are kept in entry order, edited in place, and deleted by tombstone', async () => {
  const store = memoryStore();
  const repo = await createRepo(store, { uuid: (() => { let n = 0; return () => `id${++n}-xxxxxxxx`; })() });
  const a = await repo.saveRoute(route({ entry: 2, pay: 10 }));
  const b = await repo.saveRoute(route({ entry: 1, pay: 20 }));
  assert.deepEqual((await repo.loadRoutes()).map((r) => r.pay), [20, 10]);
  await repo.saveRoute({ ...a, pay: 11 });
  assert.equal((await repo.loadRoutes()).find((r) => r.id === a.id).pay, 11);
  await repo.removeRoute(b.id);
  assert.equal((await repo.loadRoutes()).length, 1);
  assert.equal((await store.get('routes', b.id)).deleted, true); // kept, as a tombstone, so sync can tell
  const loaded = (await repo.loadRoutes())[0];
  assert.equal('updatedAt' in loaded || 'setId' in loaded || 'deleted' in loaded, false);
});

test('importing adds to the pool, numbers the routes after the ones there, and notes the source', async () => {
  const repo = await newRepo();
  await repo.saveRoute(route({ entry: 4, pay: 5 }));
  const { added, skipped } = await repo.importRoutes([route({ pay: 1, entry: 1 }), route({ pay: 2, entry: 2 })], 'monday');
  assert.equal(added.length, 2);
  assert.equal(skipped, 0);
  assert.deepEqual((await repo.loadRoutes()).map((r) => [r.pay, r.entry, r.source]), [[1, 1 + 4, 'monday'], [2, 6, 'monday'], [5, 4, undefined]].sort((x, y) => x[1] - y[1]));
});

test('importing the same file again adds nothing', async () => {
  const repo = await newRepo();
  const file = [route({ pay: 1, postedAt: 5 }), route({ pay: 2, postedAt: 6, origin: 'Bowie, MD' })];
  assert.deepEqual(await repo.importRoutes(file).then((r) => [r.added.length, r.skipped]), [2, 0]);
  assert.deepEqual(await repo.importRoutes(file).then((r) => [r.added.length, r.skipped]), [0, 2]);
  // the same route twice in one file is one route; a different posted time is a different route
  assert.deepEqual(await repo.importRoutes([route({ pay: 9 }), route({ pay: 9 }), route({ pay: 9, postedAt: 7 })]).then((r) => [r.added.length, r.skipped]), [2, 1]);
  assert.equal((await repo.loadRoutes()).length, 4);
});

test('sets from the earlier version are merged into the pool, once', async () => {
  const store = memoryStore();
  await store.put('sets', { id: 's1', name: 'monday', updatedAt: 'x', deleted: false });
  await store.put('sets', { id: 's2', name: 'tuesday', updatedAt: 'x', deleted: false });
  await store.put('routes', { id: 'a', setId: 's1', entry: 1, ...route({ pay: 1 }), updatedAt: 'x', deleted: false });
  await store.put('routes', { id: 'b', setId: 's2', entry: 1, ...route({ pay: 2 }), updatedAt: 'x', deleted: false });
  await store.put('routes', { id: 'c', setId: 's2', entry: 2, ...route({ pay: 1 }), updatedAt: 'x', deleted: false }); // same as a
  const repo = await createRepo(store);
  assert.deepEqual((await repo.loadRoutes()).map((r) => [r.pay, r.entry, r.source]), [[1, 1, 'monday'], [2, 2, 'tuesday']]);
  assert.equal((await store.all('sets')).every((s) => s.deleted), true);
  assert.equal((await (await createRepo(store)).loadRoutes()).length, 2); // a second start changes nothing
});

test('settings are stamped per field, and defaults fill the rest', async () => {
  let t = 1000;
  const store = memoryStore();
  const repo = await createRepo(store, { wall: () => t });
  const s = await repo.loadSettings();
  assert.equal(s.mpg, 41);
  t = 2000;
  await repo.saveSettings({ ...s, mpg: 45 });
  t = 3000;
  await repo.saveSettings({ ...s, mpg: 45, gasPerGal: 3.5 });
  const doc = await store.get('settings', 'settings');
  assert.equal(parseStamp(doc.stamps.mpg).ms, 2000);
  assert.equal(parseStamp(doc.stamps.gasPerGal).ms, 3000);
  assert.equal('irsPerMile' in doc.stamps, false); // never changed
  assert.equal((await repo.loadSettings()).mpg, 45);
});
