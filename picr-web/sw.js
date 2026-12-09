// The service worker: keeps the page and its scripts so picr-web opens offline. Cached files are
// served at once and refreshed from the network in the background, so an update shows on the next
// visit. Raise VERSION when the file list changes. test/sw.test.js checks the list is complete.

const VERSION = 'picr-web-2';
const FILES = [
  "./",
  "index.html",
  "manifest.webmanifest",
  "styles.css",
  "icons/icon.svg",
  "js/main.js",
  "js/core/alerts.js",
  "js/core/breakdown.js",
  "js/core/columns.js",
  "js/core/config.js",
  "js/core/dups.js",
  "js/core/fields.js",
  "js/core/formnorm.js",
  "js/core/label.js",
  "js/core/parse.js",
  "js/core/picrjson.js",
  "js/core/range.js",
  "js/core/rank.js",
  "js/core/route.js",
  "js/core/settings.js",
  "js/core/states.js",
  "js/core/stats.js",
  "js/core/suggest.js",
  "js/core/when.js",
  "js/core/zone.js",
  "js/db/hlc.js",
  "js/db/repo.js",
  "js/db/stores.js",
  "js/ui/app.js",
  "js/ui/dialogs.js",
  "js/ui/dom.js",
  "js/ui/form.js",
  "js/ui/keys.js",
  "js/ui/view.js",
];

self.addEventListener('install', (event) => {
  event.waitUntil(caches.open(VERSION).then((c) => c.addAll(FILES)).then(() => self.skipWaiting()));
});

self.addEventListener('activate', (event) => {
  event.waitUntil(
    caches.keys()
      .then((keys) => Promise.all(keys.filter((k) => k !== VERSION).map((k) => caches.delete(k))))
      .then(() => self.clients.claim()),
  );
});

self.addEventListener('fetch', (event) => {
  if (event.request.method !== 'GET' || new URL(event.request.url).origin !== location.origin) return;
  event.respondWith(
    caches.open(VERSION).then(async (cache) => {
      const hit = await cache.match(event.request, { ignoreSearch: true });
      const fresh = fetch(event.request).then((res) => {
        if (res.ok) cache.put(event.request, res.clone());
        return res;
      }).catch(() => hit);
      return hit ?? fresh;
    }),
  );
});
