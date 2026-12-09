// Start-up: open the database, make the repository, start the app, and register the service
// worker that makes the page work offline.

import { createRepo } from './db/repo.js';
import { indexedDbStore, memoryStore } from './db/stores.js';
import { startApp } from './ui/app.js';

async function main() {
  let store;
  let warning = '';
  try {
    store = await indexedDbStore();
  } catch (e) {
    // A private window or blocked site data: work in memory, and say that nothing will be kept.
    store = memoryStore();
    warning = `This browser would not open its database (${e.message}), so nothing will be kept after you close the page.`;
  }
  const app = await startApp({ repo: await createRepo(store) });
  if (warning) app.S.status = warning;
  app.render();
  if ('serviceWorker' in navigator && location.protocol !== 'file:') {
    navigator.serviceWorker.register('sw.js').catch(() => { /* offline support is a convenience */ });
  }
}

main().catch((e) => {
  document.body.insertAdjacentHTML('afterbegin', `<p class="readonly">picr could not start: ${String(e.message ?? e).replace(/</g, '&lt;')}</p>`);
  throw e;
});
