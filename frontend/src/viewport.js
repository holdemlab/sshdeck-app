// How much of the window the soft keyboard covers. A WebView may resize the
// layout viewport, the visual one or both, so the overlap is measured against
// the tallest layout viewport seen at this width.
export function createKeyboardMeter() {
  let width = null;
  let full = 0;
  return {
    measure(view) {
      full = view.width === width ? Math.max(full, view.innerHeight) : view.innerHeight;
      width = view.width;
      return Math.max(0, Math.round(full - view.offsetTop - view.height));
    },
  };
}
