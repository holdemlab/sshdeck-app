// The Catppuccin palettes, as in the sshdeck TUI.
export const FLAVOURS = ['latte', 'frappe', 'macchiato', 'mocha'];

export const palettes = {
  latte: {
    rosewater: '#dc8a78', flamingo: '#dd7878', pink: '#ea76cb', mauve: '#8839ef',
    red: '#d20f39', maroon: '#e64553', peach: '#fe640b', yellow: '#df8e1d',
    green: '#40a02b', teal: '#179299', sky: '#04a5e5', sapphire: '#209fb5',
    blue: '#1e66f5', lavender: '#7287fd', text: '#4c4f69', subtext1: '#5c5f77',
    subtext0: '#6c6f85', overlay2: '#7c7f93', overlay1: '#8c8fa1', overlay0: '#9ca0b0',
    surface2: '#acb0be', surface1: '#bcc0cc', surface0: '#ccd0da', base: '#eff1f5',
    mantle: '#e6e9ef', crust: '#dce0e8',
  },
  frappe: {
    rosewater: '#f2d5cf', flamingo: '#eebebe', pink: '#f4b8e4', mauve: '#ca9ee6',
    red: '#e78284', maroon: '#ea999c', peach: '#ef9f76', yellow: '#e5c890',
    green: '#a6d189', teal: '#81c8be', sky: '#99d1db', sapphire: '#85c1dc',
    blue: '#8caaee', lavender: '#babbf1', text: '#c6d0f5', subtext1: '#b5bfe2',
    subtext0: '#a5adce', overlay2: '#949cbb', overlay1: '#838ba7', overlay0: '#737994',
    surface2: '#626880', surface1: '#51576d', surface0: '#414559', base: '#303446',
    mantle: '#292c3c', crust: '#232634',
  },
  macchiato: {
    rosewater: '#f4dbd6', flamingo: '#f0c6c6', pink: '#f5bde6', mauve: '#c6a0f6',
    red: '#ed8796', maroon: '#ee99a0', peach: '#f5a97f', yellow: '#eed49f',
    green: '#a6da95', teal: '#8bd5ca', sky: '#91d7e3', sapphire: '#7dc4e4',
    blue: '#8aadf4', lavender: '#b7bdf8', text: '#cad3f5', subtext1: '#b8c0e0',
    subtext0: '#a5adcb', overlay2: '#939ab7', overlay1: '#8087a2', overlay0: '#6e738d',
    surface2: '#5b6078', surface1: '#494d64', surface0: '#363a4f', base: '#24273a',
    mantle: '#1e2030', crust: '#181926',
  },
  mocha: {
    rosewater: '#f5e0dc', flamingo: '#f2cdcd', pink: '#f5c2e7', mauve: '#cba6f7',
    red: '#f38ba8', maroon: '#eba0ac', peach: '#fab387', yellow: '#f9e2af',
    green: '#a6e3a1', teal: '#94e2d5', sky: '#89dceb', sapphire: '#74c7ec',
    blue: '#89b4fa', lavender: '#b4befe', text: '#cdd6f4', subtext1: '#bac2de',
    subtext0: '#a6adc8', overlay2: '#9399b2', overlay1: '#7f849c', overlay0: '#6c7086',
    surface2: '#585b70', surface1: '#45475a', surface0: '#313244', base: '#1e1e2e',
    mantle: '#181825', crust: '#11111b',
  },
};

export function resolveTheme(setting, prefersDark) {
  if (setting === 'auto') return prefersDark ? 'mocha' : 'latte';
  return setting;
}

export function cssVars(flavour) {
  return Object.fromEntries(Object.entries(palettes[flavour]).map(([name, value]) => [`--${name}`, value]));
}

// The terminal's built-in fonts: the first installed one is used.
export const FONT = '"JetBrains Mono", "Fira Code", "DejaVu Sans Mono", "Noto Sans Mono", "Roboto Mono", monospace';

// The rule of the service for a font name: it ends up in CSS.
const FAMILY = /^[\p{L}\p{Nd} \-_.+()]{1,64}$/u;

// The fonts that come with the app, in public/fonts. Their CSS names are their
// own, so that the built-in list above never picks them up by itself.
export const BUNDLED_FONTS = ['Fira Code', 'IBM Plex Mono', 'JetBrains Mono', 'Source Code Pro'];
export const bundledFamily = (name) => `sshdeck ${name}`;
export const FONT_LOAD_MS = 3000;

// fontStack puts the chosen font in front of the built-in ones.
export function fontStack(name) {
  if (typeof name !== 'string' || !FAMILY.test(name) || name.startsWith(' ') || name.endsWith(' ')
    || name.startsWith(bundledFamily(''))) return FONT;
  return `"${BUNDLED_FONTS.includes(name) ? bundledFamily(name) : name}", ${FONT}`;
}

// loadFont has a bundled font ready before a terminal is measured with it. It
// answers false, and never rejects, when a face does not arrive in time.
export function loadFont(name, fonts = globalThis.document?.fonts) {
  if (!BUNDLED_FONTS.includes(name)) return Promise.resolve(true);
  let timer;
  const late = new Promise((resolve) => { timer = setTimeout(resolve, FONT_LOAD_MS, false); });
  const loaded = (async () => {
    const lists = await Promise.all([400, 700].map((w) => fonts.load(`${w} 16px "${bundledFamily(name)}"`)));
    return lists.every((faces) => faces.length > 0 && faces.every((face) => face.status === 'loaded'));
  })().catch(() => false);
  return Promise.race([loaded, late]).finally(() => clearTimeout(timer));
}

export function xtermTheme(flavour) {
  const p = palettes[flavour];
  const light = flavour === 'latte';
  const colours = { red: p.red, green: p.green, yellow: p.yellow, blue: p.blue, magenta: p.pink, cyan: p.teal };
  const theme = {
    background: p.base,
    foreground: p.text,
    cursor: p.rosewater,
    cursorAccent: p.base,
    selectionBackground: `${p.overlay2}66`,
    black: light ? p.subtext1 : p.surface1,
    white: light ? p.surface2 : p.subtext1,
    brightBlack: light ? p.subtext0 : p.surface2,
    brightWhite: light ? p.surface1 : p.subtext0,
  };
  for (const [name, value] of Object.entries(colours)) {
    theme[name] = value;
    theme[`bright${name[0].toUpperCase()}${name.slice(1)}`] = value;
  }
  return theme;
}

const ALIASES = { subtext: 'subtext0', overlay: 'overlay1', surface: 'surface2' };

// mix puts share of one #rrggbb colour into another.
export const mix = (colour, into, share) => '#' + [1, 3, 5].map((i) => {
  const [a, b] = [colour, into].map((c) => parseInt(c.slice(i, i + 2), 16));
  return Math.round(a * share + b * (1 - share)).toString(16).padStart(2, '0');
}).join('');

// searchColours marks the matches of the search, the shown one apart.
export function searchColours(flavour) {
  const p = palettes[flavour];
  return {
    matchBackground: p.surface1,
    matchOverviewRuler: p.overlay1,
    activeMatchBackground: mix(p.peach, p.base, 0.4),
    activeMatchBorder: p.peach,
    activeMatchColorOverviewRuler: p.peach,
  };
}

export function markColor(name, flavour) {
  if (!name || name === 'none') return '';
  if (/^#[0-9a-f]{6}$/i.test(name)) return name;
  return palettes[flavour][ALIASES[name] ?? name] ?? '';
}
