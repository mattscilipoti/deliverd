# picr-web TODO

picr-web is early and partly done. These come from the Copilot review of
PR #1 (https://github.com/mattscilipoti/deliverd/pull/1); each was checked
against the code on 2026-12-11. Fix them when picr-web work resumes, each with a test.

- [ ] **sw.js: activate deletes other apps' caches.** It removes every cache not named `VERSION`, including caches of other apps on the same origin. Delete only caches that start with `picr-web-`.
- [ ] **js/db/stores.js: `wrap` resolves too early.** It resolves on request success, before the transaction commits. Wait for the transaction to complete.
- [ ] **sw.js: background refresh is not kept alive.** After a cache hit the refresh can be cut short. Wrap it in `event.waitUntil`.
- [ ] **js/ui/keys.js: global Enter hijacks a focused button or link.** Leave Enter alone when a button, link or form control has focus.
- [ ] **picr/install.sh (picr, not picr-web):** `cd` runs before a relative binary path is used, so the path breaks. Resolve the path first.
