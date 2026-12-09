// picr's command keys, for when a keyboard is in use: they act whenever the cursor is not in a
// field and no dialog is open. Esc leaves the form for them.

const typing = (el) => el && (el.isContentEditable || ['INPUT', 'TEXTAREA', 'SELECT'].includes(el.tagName));

export function installKeys(app) {
  document.addEventListener('keydown', (e) => {
    if (e.ctrlKey || e.metaKey || e.altKey || typing(document.activeElement) || app.dialogOpen()) return;
    const sel = app.S.sel;
    const need = (fn) => { if (sel) fn(sel); };
    const keys = {
      ArrowDown: () => app.moveSel(1), j: () => app.moveSel(1),
      ArrowUp: () => app.moveSel(-1), k: () => app.moveSel(-1),
      e: () => need(app.editRoute), d: () => need(app.removeRoute), u: () => need(app.toggleClosed),
      s: () => app.stepSort(1), S: () => app.stepSort(-1),
      f: app.askMaxDuration, D: app.toggleDuplicates,
      n: () => app.setNorm(app.S.normView + 1),
      x: app.cycleBasis, b: app.toggleBreakdown, r: app.toggleLayout,
      g: app.costs, o: app.pickFiles, w: app.exportAll,
      a: app.focusForm, i: app.focusForm, Enter: app.focusForm,
      '?': app.help,
      Escape: () => app.select(null),
    };
    const fn = keys[e.key];
    if (!fn) return;
    e.preventDefault();
    fn();
  });
}
