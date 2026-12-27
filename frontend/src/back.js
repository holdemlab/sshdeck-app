// Android Back closes the top layer of the page: the one Escape would close,
// by the same handler. Java calls window.sshdeckBack() (main.js) and is told
// whether something is open (App.js).

// topLayer is the element of the top layer inside the .app element, or null.
export function topLayer(app) {
  return app.querySelector('.menu')
    ?? [...app.querySelectorAll('.modal')].pop()
    ?? (app.dataset.layout === 'phone' ? app.querySelector('.sidebar.open') : null)
    ?? app.querySelector('.tunnels.sheet');
}

// closeTop sends the top layer an Escape and tells whether it was taken. The
// event never goes to the focused element or a terminal.
export function closeTop(app) {
  const layer = app && topLayer(app);
  if (!layer) return false;
  const escape = new KeyboardEvent('keydown', { key: 'Escape', bubbles: true, cancelable: true });
  layer.dispatchEvent(escape);
  return escape.defaultPrevented;
}
