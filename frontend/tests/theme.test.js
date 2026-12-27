import test from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import * as theme from '../src/theme.js';

const { FLAVOURS, palettes, resolveTheme, cssVars, xtermTheme, markColor } = theme;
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

test('cssVars', () => {
  for (const f of FLAVOURS) {
    assert.deepEqual(cssVars(f), Object.fromEntries(Object.entries(palettes[f]).map(([n, v]) => [`--${n}`, v])));
  }
});

test('resolveTheme', () => {
  assert.equal(resolveTheme('auto', true), 'mocha');
  assert.equal(resolveTheme('auto', false), 'latte');
  for (const f of FLAVOURS) assert.equal(resolveTheme(f, true), f);
});

test('xtermTheme', () => {
  for (const f of FLAVOURS) {
    const p = palettes[f];
    const [black, white, brightBlack, brightWhite] = f === 'latte'
      ? [p.subtext1, p.surface2, p.subtext0, p.surface1] : [p.surface1, p.subtext1, p.surface2, p.subtext0];
    const colours = { red: p.red, green: p.green, yellow: p.yellow, blue: p.blue, magenta: p.pink, cyan: p.teal };
    const want = { background: p.base, foreground: p.text, cursor: p.rosewater, cursorAccent: p.base,
      selectionBackground: `${p.overlay2}66`, black, white, brightBlack, brightWhite, ...colours };
    for (const [n, v] of Object.entries(colours)) want['bright' + n[0].toUpperCase() + n.slice(1)] = v;
    const got = xtermTheme(f);
    for (const [k, v] of Object.entries(want)) assert.equal(got[k], v, `${f} ${k}`);
  }
});

test('markColor', () => {
  const p = palettes.mocha;
  for (const [name, want] of [['', ''], ['none', ''], ['#123abc', '#123abc'], ['subtext', p.subtext0],
    ['overlay', p.overlay1], ['surface', p.surface2], ['red', p.red], ['text', p.text], ['plaid', '']]) {
    assert.equal(markColor(name, 'mocha'), want, name);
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
