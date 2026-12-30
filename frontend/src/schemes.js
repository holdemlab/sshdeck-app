// The colour schemes of the terminal: kitty's colour names, the collection's
// compact rows and the four schemes of our own. No DOM.
import { FLAVOURS, mix, palettes } from './theme.js';

export const AUTO = 'auto';

export const COLOR_KEYS = ['background', 'foreground', 'cursor', 'cursor_text_color', 'selection_background',
  'selection_foreground', 'url_color', ...Array.from({ length: 16 }, (_, i) => `color${i}`)];

export const ANSI_NAMES = ['black', 'red', 'green', 'yellow', 'blue', 'magenta', 'cyan', 'white'];

// What kitty takes for a colour that a file does not give, in COLOR_KEYS order.
const DEFAULTS = ['#000000', '#dddddd', '#cccccc', '#111111', '#fffacd', '#000000', '#0087bd',
  '#000000', '#cc0403', '#19cb00', '#cecb00', '#0d73cc', '#cb1ed1', '#0dcdcd', '#dddddd',
  '#767676', '#f2201f', '#23fd00', '#fffd00', '#1a8fff', '#fd28ff', '#14ffff', '#ffffff'];
export const KITTY_DEFAULTS = Object.fromEntries(COLOR_KEYS.map((key, i) => [key, DEFAULTS[i]]));

// The words a key accepts besides a colour.
const SPECIAL = { cursor: 'none', selection_foreground: 'none', selection_background: 'none', cursor_text_color: 'background' };

// parseKittyConf reads the name and the colour values of a kitty .conf.
export function parseKittyConf(text) {
  let name;
  const raw = {};
  for (const line of text.split('\n').map((l) => l.trim())) {
    if (/^## name:/i.test(line)) name ??= line.slice('## name:'.length).trim();
    if (line.startsWith('#')) continue;
    const [key, value] = line.split(/\s+/);
    if (value !== undefined && COLOR_KEYS.includes(key)) raw[key] = value.toLowerCase();
  }
  return { name: name ?? '', raw };
}

// resolveColors gives all the colours as #rrggbb; selection_foreground is '' when
// the text keeps its colour. problems names the keys whose values were not used.
export function resolveColors(raw) {
  const problems = [];
  const colors = {};
  for (const key of COLOR_KEYS) {
    let value = raw[key]?.toLowerCase();
    if (/^#[0-9a-f]{3}$/.test(value)) value = value.replace(/[0-9a-f]/g, '$&$&');
    if (value !== undefined && !/^#[0-9a-f]{6}$/.test(value) && value !== SPECIAL[key]) {
      problems.push(key);
      value = undefined;
    }
    colors[key] = value ?? KITTY_DEFAULTS[key];
  }
  if (colors.cursor === 'none') {
    colors.cursor = colors.foreground;
    colors.cursor_text_color = colors.background;
  }
  if (colors.cursor_text_color === 'background') colors.cursor_text_color = colors.background;
  if (colors.selection_background === 'none') {
    // reverse video
    colors.selection_background = colors.foreground;
    colors.selection_foreground = colors.background;
  } else if (colors.selection_foreground === 'none') {
    colors.selection_foreground = '';
  }
  return { colors, problems };
}

export function slug(name) {
  return name.normalize('NFD').replace(/\p{M}/gu, '').toLowerCase()
    .replace(/[^a-z0-9]+/g, '-').replace(/^-|-$/g, '').slice(0, 64) || 'scheme';
}

// decodeSchemes reads the rows of schemes.data.js: id, name, 1 for a dark one
// and the colours in COLOR_KEYS order, six digits each.
export function decodeSchemes(rows) {
  return rows.map(([id, name, dark, hex]) => ({
    id, name, category: dark ? 'dark' : 'light', source: 'kitty',
    colors: Object.fromEntries(COLOR_KEYS.map((key, i) => {
      const value = hex.slice(i * 6, i * 6 + 6);
      return [key, value === '------' ? '' : `#${value}`];
    })),
  }));
}

// ownSchemes is the look of the terminal under each of the app's flavours.
export function ownSchemes() {
  return FLAVOURS.map((flavour) => {
    const p = palettes[flavour];
    const light = flavour === 'latte';
    const six = [p.red, p.green, p.yellow, p.blue, p.pink, p.teal];
    const values = [p.base, p.text, p.rosewater, p.base, mix(p.overlay2, p.base, 0.4), '', p.blue,
      light ? p.subtext1 : p.surface1, ...six, light ? p.surface2 : p.subtext1,
      light ? p.subtext0 : p.surface2, ...six, light ? p.surface1 : p.subtext0];
    return {
      id: `sshdeck-${flavour}`,
      name: `sshdeck ${{ latte: 'Latte', frappe: 'Frappé', macchiato: 'Macchiato', mocha: 'Mocha' }[flavour]}`,
      category: light ? 'light' : 'dark',
      source: 'sshdeck',
      colors: Object.fromEntries(COLOR_KEYS.map((key, i) => [key, values[i]])),
    };
  });
}

const data = () => import('./schemes.data.js');
let kept = null; // the collection, decoded once

// loadSchemes gives the own schemes and the collection.
export function loadSchemes(load = data) {
  const run = () => load().then((m) => [...ownSchemes(), ...decodeSchemes(m.default)]);
  if (load !== data) return run();
  kept ??= run().catch((err) => {
    kept = null;
    throw err;
  });
  return kept;
}

const byName = (a, b) => {
  const [x, y] = [a.name.toLowerCase(), b.name.toLowerCase()];
  if (x !== y) return x < y ? -1 : 1;
  return a.id < b.id ? -1 : 1;
};
const asUser = (scheme) => ({ ...scheme, source: 'user' });

export function allSchemes(builtin, custom) {
  return [...builtin, ...custom.map(asUser)].sort(byName);
}

// resolveScheme answers the scheme an id stands for. "auto", and an id that is
// not there, are the own scheme of the system.
export function resolveScheme(id, { custom = [], builtin = null, prefersDark }) {
  const mine = custom.find((s) => s.id === id);
  if (mine) return asUser(mine);
  const own = ownSchemes();
  return (builtin ?? own).find((s) => s.id === id)
    ?? own[FLAVOURS.indexOf(prefersDark ? 'mocha' : 'latte')];
}

export function filterSchemes(all, { filter, query, recent }) {
  let list;
  if (filter === 'recent') list = recent.map((id) => all.find((s) => s.id === id)).filter(Boolean);
  else if (filter === 'custom') list = all.filter((s) => s.source === 'user');
  else list = filter === 'all' ? all : all.filter((s) => s.category === filter);
  const q = query.trim().toLowerCase();
  return q ? list.filter((s) => s.name.toLowerCase().includes(q)) : list;
}

export function schemeCounts(all, recent) {
  return Object.fromEntries(['all', 'dark', 'light', 'recent', 'custom']
    .map((filter) => [filter, filterSchemes(all, { filter, query: '', recent }).length]));
}

export function pushRecent(recent, id) {
  return id === AUTO ? recent : [id, ...recent.filter((x) => x !== id)].slice(0, 10);
}

// xtermTheme is a scheme the way the terminal takes it.
export function xtermTheme(colors) {
  const theme = {
    background: colors.background,
    foreground: colors.foreground,
    cursor: colors.cursor,
    cursorAccent: colors.cursor_text_color,
    selectionBackground: colors.selection_background,
  };
  // without one the selected text keeps its colour
  if (colors.selection_foreground) theme.selectionForeground = colors.selection_foreground;
  ANSI_NAMES.forEach((name, i) => {
    theme[name] = colors[`color${i}`];
    theme[`bright${name[0].toUpperCase()}${name.slice(1)}`] = colors[`color${i + 8}`];
  });
  return theme;
}

// searchColours marks the matches of the search, the shown one apart.
export function searchColours({ foreground, background, color3 }) {
  return {
    matchBackground: mix(foreground, background, 0.25),
    matchOverviewRuler: mix(foreground, background, 0.5),
    activeMatchBackground: mix(color3, background, 0.4),
    activeMatchBorder: color3,
    activeMatchColorOverviewRuler: color3,
  };
}

// editable makes an entry of the settings from a scheme: a custom one has
// every colour.
export function editable(scheme, id, name) {
  const { colors } = scheme;
  return {
    id, name, category: scheme.category,
    colors: Object.fromEntries(COLOR_KEYS.map((key) => [key, colors[key] || colors.foreground])),
  };
}

export function nextId(list) {
  const used = new Set(list.map((x) => x.id));
  let n = 1;
  while (used.has(`user-${n}`)) n++;
  return `user-${n}`;
}

// copyName names a copy: the name, cut to leave room, and the mark of the copy.
export function copyName(name, taken, word) {
  for (let n = 1; ; n++) {
    const mark = n === 1 ? ` (${word})` : ` (${word} ${n})`;
    // characters, as the service counts them
    const full = [...name].slice(0, 40 - [...mark].length).join('').trimEnd() + mark;
    if (!taken.includes(full)) return full;
  }
}

export function blankScheme(id, name) {
  return { id, name, category: 'dark', colors: { ...KITTY_DEFAULTS } };
}
