// The width of the session list in the desktop layout, in pixels.
export const SIDEBAR_DEFAULT = 280;
export const SIDEBAR_MIN = 200;
export const SIDEBAR_STEP = 16; // one press of an arrow key
export const SIDEBAR_RAIL = 40; // the width of the hidden list, as in styles.css

// 15 % of the window, but never below the usual width.
export function sidebarMax(windowWidth) {
  return Math.max(SIDEBAR_DEFAULT, Math.floor(windowWidth * 0.15));
}

// stored is what the user chose, 0 for nothing; the window may allow less.
export function sidebarWidth(stored, windowWidth) {
  return Math.min(Math.max(stored || SIDEBAR_DEFAULT, SIDEBAR_MIN), sidebarMax(windowWidth));
}
