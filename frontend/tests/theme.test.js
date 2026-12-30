import test from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import * as theme from '../src/theme.js';

const { FLAVOURS, palettes, resolveTheme, cssVars, markColor } = theme;
// The font list of the terminal before there was a setting.
const FONT = '"JetBrains Mono", "Fira Code", "DejaVu Sans Mono", "Noto Sans Mono", "Roboto Mono", monospace';

// Golden: the palettes of the sshdeck TUI (internal/ui/theme.go).
const golden = readFileSync(new URL('./golden/palettes.json', import.meta.url), 'utf8');

test('palettes match the golden file byte for byte', () => {
  assert.deepEqual(FLAVOURS, ['latte', 'frappe', 'macchiato', 'mocha']);
  const ordered = Object.fromEntries(FLAVOURS.map((f) =>
    [f, Object.fromEntries(Object.keys(JSON.parse(golden)[f]).map((n) => [n, palettes[f][n]]))]));
  assert.equal(JSON.stringify(ordered, null, 2) + '\n', golden);
  for (const f of FLAVOURS) assert.equal(Object.keys(palettes[f]).length, 26, f);
});

const TOKENS = ['bgPrimary', 'bgSecondary', 'surface', 'textPrimary', 'textMuted', 'accent', 'border',
  'success', 'warning', 'error'];
// the palette colour each token of a theme stands for, in the order of TOKENS
const TOKEN_COLOURS = ['base', 'mantle', 'surface0', 'text', 'subtext0', 'mauve', 'surface1', 'green', 'yellow', 'red'];
// a theme of the user's own, with numbers that make the computed colours easy
// to follow
const OWN = {
  bgPrimary: '#804010', bgSecondary: '#c03004', surface: '#111111', textPrimary: '#c8c8c8', textMuted: '#646464',
  accent: '#222222', border: '#000000', success: '#333333', warning: '#444444', error: '#555555',
};

test('tokensOf gives the ten tokens of a flavour', () => {
  assert.deepEqual(theme.TOKENS, TOKENS);
  for (const f of FLAVOURS) {
    assert.deepEqual(theme.tokensOf(f), Object.fromEntries(TOKENS.map((t, i) => [t, palettes[f][TOKEN_COLOURS[i]]])), f);
  }
});

test('themePalette takes ten colours from the tokens, computes six and borrows ten from the base', () => {
  for (const base of FLAVOURS) {
    const b = palettes[base];
    assert.deepEqual(theme.themePalette({ base, tokens: OWN }), {
      base: '#804010', mantle: '#c03004', surface0: '#111111', text: '#c8c8c8', subtext0: '#646464',
      mauve: '#222222', surface1: '#000000', green: '#333333', yellow: '#444444', red: '#555555',
      // the muted text over the border: 20, 40, 60 and 80 per cent
      surface2: '#141414', overlay0: '#282828', overlay1: '#3c3c3c', overlay2: '#505050',
      subtext1: '#969696', // half way between the two texts
      crust: '#ff2000', // as far past the sidebar as that is from the window, kept within a byte
      rosewater: b.rosewater, flamingo: b.flamingo, pink: b.pink, maroon: b.maroon, peach: b.peach,
      teal: b.teal, sky: b.sky, sapphire: b.sapphire, blue: b.blue, lavender: b.lavender,
    }, base);
  }
});

test('isDark weighs the channels and halves the range', () => {
  for (const [hex, dark] of [['#000000', true], ['#ffffff', false], ['#ff0000', true], ['#00ff00', false],
    ['#0000ff', true], ['#7f7f7f', true], ['#808080', false]]) {
    assert.equal(theme.isDark(hex), dark, hex);
  }
  for (const f of FLAVOURS) assert.equal(theme.isDark(palettes[f].base), f !== 'latte', f);
});

test('cssVars', () => {
  for (const p of [...Object.values(palettes), theme.themePalette({ base: 'mocha', tokens: OWN })]) {
    assert.deepEqual(cssVars(p), Object.fromEntries(Object.entries(p).map(([n, v]) => [`--${n}`, v])));
  }
});

test('resolveTheme', () => {
  const of = (id) => ({ id, palette: palettes[id], dark: id !== 'latte' });
  // light by its window, whatever it was made from
  const own = { id: 'user-2', name: 'Paper', base: 'mocha', tokens: { ...OWN, bgPrimary: '#fafafa' } };
  const night = { id: 'user-3', name: 'Night', base: 'latte', tokens: { ...OWN, bgPrimary: '#050505' } };
  assert.deepEqual(resolveTheme('auto', true), of('mocha'));
  assert.deepEqual(resolveTheme('auto', false, [own]), of('latte'));
  for (const f of FLAVOURS) assert.deepEqual(resolveTheme(f, true, [own]), of(f));
  assert.deepEqual(resolveTheme('user-2', true, [night, own]),
    { id: 'user-2', palette: theme.themePalette(own), dark: false });
  assert.deepEqual(resolveTheme('user-3', false, [night, own]),
    { id: 'user-3', palette: theme.themePalette(night), dark: true });
  for (const gone of ['user-9', 'plaid', '', 'constructor']) {
    assert.deepEqual(resolveTheme(gone, true, [own]), of('mocha'), gone);
    assert.deepEqual(resolveTheme(gone, false), of('latte'), gone);
  }
});

test('markColor', () => {
  const p = palettes.mocha;
  for (const [name, want] of [['', ''], ['none', ''], ['#123abc', '#123abc'], ['subtext', p.subtext0],
    ['overlay', p.overlay1], ['surface', p.surface2], ['red', p.red], ['text', p.text], ['plaid', '']]) {
    assert.equal(markColor(name, p), want, name);
  }
  const own = theme.themePalette({ base: 'mocha', tokens: OWN });
  for (const [name, want] of [['mauve', '#222222'], ['red', '#555555'], ['surface', '#141414'], ['pink', p.pink]]) {
    assert.equal(markColor(name, own), want, `own ${name}`);
  }
});

test('fontStack puts a usable name, quoted, in front of the built-in fonts', () => {
  assert.equal(theme.FONT, FONT);
  for (const name of ['Hack', 'JetBrainsMono Nerd Font', 'M+ 1mn', 'Terminus (TTF)', 'Source_Code-Pro 2.0',
    'Моноширинний', 'a'.repeat(64)]) {
    assert.equal(theme.fontStack(name), `"${name}", ${FONT}`, name);
  }
});

// Nothing else may reach the style: not quoted, not escaped, not at all.
test('fontStack ignores anything that is not a font name', () => {
  for (const name of ['', 'a'.repeat(65), ' Hack', 'Hack ', 'a"b', "a'b", 'a;b', 'a,b', 'a\\b', 'a\nb', 'a\tb',
    'a/b', 'x} body{display:none', 'url(a:b)', undefined, null, 14, {}, ['Hack']]) {
    assert.equal(theme.fontStack(name), FONT, JSON.stringify(name));
  }
});

// ---- bundled fonts ----------------------------------------------------------

const BUNDLED = ['Fira Code', 'IBM Plex Mono', 'JetBrains Mono', 'Source Code Pro'];

test('a bundled font is used under its own CSS name', () => {
  assert.deepEqual(theme.BUNDLED_FONTS, BUNDLED);
  assert.equal(theme.FONT_LOAD_MS, 3000);
  for (const name of BUNDLED) {
    assert.equal(theme.bundledFamily(name), `sshdeck ${name}`);
    assert.equal(theme.fontStack(name), `"sshdeck ${name}", ${FONT}`);
  }
  // the internal names cannot be chosen from outside
  for (const name of ['sshdeck Fira Code', 'sshdeck Hack', 'sshdeck x']) assert.equal(theme.fontStack(name), FONT, name);
  assert.equal(theme.fontStack('Hack'), `"Hack", ${FONT}`);
  assert.equal(theme.fontStack(''), FONT);
});

const LOADS = ['400 16px "sshdeck Fira Code"', '700 16px "sshdeck Fira Code"'];

// fakeFonts stands for document.fonts; bold says what the 700 load does.
function fakeFonts(bold = () => Promise.resolve([{ status: 'loaded' }])) {
  const asked = [];
  return {
    asked,
    load(font) {
      asked.push(font);
      return font.startsWith('700') ? bold() : Promise.resolve([{ status: 'loaded' }]);
    },
  };
}

test('loadFont leaves the fonts alone for a name that is not bundled', async () => {
  const untouchable = new Proxy({}, { get: () => assert.fail('document.fonts was touched') });
  for (const name of ['', 'Hack', 'sshdeck Fira Code', 'fira code', undefined]) {
    assert.equal(await theme.loadFont(name, untouchable), true, String(name));
  }
});

test('loadFont loads the regular and the bold face', async () => {
  const fonts = fakeFonts();
  assert.equal(await theme.loadFont('Fira Code', fonts), true);
  assert.deepEqual([...fonts.asked].sort(), LOADS);
});

test('loadFont answers false, and never rejects, when a face does not arrive', async () => {
  for (const [what, bold] of [
    ['a rejection', () => Promise.reject(new Error('network'))],
    ['no face', () => Promise.resolve([])],
    ['a failed face', () => Promise.resolve([{ status: 'error' }])],
    ['one face of two not loaded', () => Promise.resolve([{ status: 'loaded' }, { status: 'loading' }])],
  ]) {
    assert.equal(await theme.loadFont('Fira Code', fakeFonts(bold)), false, what);
  }
});

test('loadFont gives up on a load that never settles after FONT_LOAD_MS', async (t) => {
  t.mock.timers.enable({ apis: ['setTimeout'] });
  let answer;
  const loading = theme.loadFont('Fira Code', fakeFonts(() => new Promise(() => {}))).then((ok) => { answer = ok; });
  const turn = () => new Promise((resolve) => setImmediate(resolve));
  await turn();
  t.mock.timers.tick(2999);
  await turn();
  assert.equal(answer, undefined, 'too early');
  t.mock.timers.tick(1);
  await turn();
  assert.equal(answer, false);
  await loading;
});
