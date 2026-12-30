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

// isDark tells a background on which light text is read.
export const isDark = (hex) => [0.2126, 0.7152, 0.0722]
  .reduce((sum, share, i) => sum + share * parseInt(hex.slice(1 + 2 * i, 3 + 2 * i), 16), 0) / 255 < 0.5;

// What a theme of the user sets, and the palette colour each one is.
export const TOKENS = ['bgPrimary', 'bgSecondary', 'surface', 'textPrimary', 'textMuted', 'accent', 'border',
  'success', 'warning', 'error'];
const TOKEN_COLOURS = ['base', 'mantle', 'surface0', 'text', 'subtext0', 'mauve', 'surface1', 'green', 'yellow', 'red'];

export function tokensOf(flavour) {
  return Object.fromEntries(TOKENS.map((token, i) => [token, palettes[flavour][TOKEN_COLOURS[i]]]));
}

// themePalette is all the colours of a theme of the user: its ten, six between
// them and the accents of the flavour it was made from.
export function themePalette({ base, tokens }) {
  const own = Object.fromEntries(TOKEN_COLOURS.map((name, i) => [name, tokens[TOKENS[i]]]));
  const muted = (share) => mix(own.subtext0, own.surface1, share);
  const beyond = (i) => {
    const [from, to] = [own.base, own.mantle].map((c) => parseInt(c.slice(i, i + 2), 16));
    return Math.min(255, Math.max(0, 2 * to - from)).toString(16).padStart(2, '0');
  };
  return {
    ...palettes[base], ...own,
    surface2: muted(0.2), overlay0: muted(0.4), overlay1: muted(0.6), overlay2: muted(0.8),
    subtext1: mix(own.text, own.subtext0, 0.5),
    crust: `#${[1, 3, 5].map(beyond).join('')}`,
  };
}

// resolveTheme is the theme a setting stands for. "auto", and an id that is not
// there, are the flavour of the system.
export function resolveTheme(setting, prefersDark, customThemes = []) {
  const own = customThemes.find((x) => x.id === setting);
  const fallback = prefersDark ? 'mocha' : 'latte';
  const id = own || FLAVOURS.includes(setting) ? setting : fallback;
  const palette = own ? themePalette(own) : palettes[id];
  return { id, palette, dark: isDark(palette.base) };
}

export function cssVars(palette) {
  return Object.fromEntries(Object.entries(palette).map(([name, value]) => [`--${name}`, value]));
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

const ALIASES = { subtext: 'subtext0', overlay: 'overlay1', surface: 'surface2' };

// mix puts share of one #rrggbb colour into another.
export const mix = (colour, into, share) => '#' + [1, 3, 5].map((i) => {
  const [a, b] = [colour, into].map((c) => parseInt(c.slice(i, i + 2), 16));
  return Math.round(a * share + b * (1 - share)).toString(16).padStart(2, '0');
}).join('');

export function markColor(name, palette) {
  if (!name || name === 'none') return '';
  if (/^#[0-9a-f]{6}$/i.test(name)) return name;
  return palette[ALIASES[name] ?? name] ?? '';
}
