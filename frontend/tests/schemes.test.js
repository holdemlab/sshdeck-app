import test from 'node:test';
import assert from 'node:assert/strict';
import { palettes, mix } from '../src/theme.js';
import { AUTO, COLOR_KEYS, ANSI_NAMES, KITTY_DEFAULTS, parseKittyConf, resolveColors, slug, decodeSchemes, ownSchemes } from '../src/schemes.js';

const ANSI = Array.from({ length: 16 }, (_, i) => `color${i}`);
const KEYS = ['background', 'foreground', 'cursor', 'cursor_text_color', 'selection_background',
  'selection_foreground', 'url_color', ...ANSI];

// kitty's documented defaults
const DEFAULTS = Object.fromEntries(KEYS.map((k, i) => [k, ('#000000 #dddddd #cccccc #111111 #fffacd #000000 #0087bd '
  + '#000000 #cc0403 #19cb00 #cecb00 #0d73cc #cb1ed1 #0dcdcd #dddddd '
  + '#767676 #f2201f #23fd00 #fffd00 #1a8fff #fd28ff #14ffff #ffffff').split(' ')[i]]));

test('constants', () => {
  assert.equal(AUTO, 'auto');
  assert.deepEqual(COLOR_KEYS, KEYS);
  assert.deepEqual(ANSI_NAMES, ['black', 'red', 'green', 'yellow', 'blue', 'magenta', 'cyan', 'white']);
  assert.deepEqual(KITTY_DEFAULTS, DEFAULTS);
});

test('parseKittyConf keeps the name and the 23 keys', () => {
  const got = parseKittyConf([
    '# a comment', '## Name:   My Scheme  ', '## name: Another', '', '   ', '#foreground #000000',
    '  foreground \t #AABBCC  trailing words', 'background #000000', 'background #111111', 'cursor NONE',
    'color15 #FfF', 'url_color red', 'tab_bar_background #222222', 'include /etc/passwd',
    '__proto__ #333333', 'constructor x', 'toString y',
  ].join('\r\n'));
  assert.equal(got.name, 'My Scheme');
  assert.deepEqual({ ...got.raw }, { foreground: '#aabbcc', background: '#111111', cursor: 'none', color15: '#fff',
    url_color: 'red' });
  assert.equal(parseKittyConf('foreground #000000\n').name, '');
  assert.equal(parseKittyConf('').name, '');
  assert.deepEqual({ ...parseKittyConf('').raw }, {});
});

test('resolveColors gives every missing key its default', () => {
  assert.deepEqual(resolveColors({}), { colors: DEFAULTS, problems: [] });
  const got = resolveColors({ background: '#AbC', color3: '#A0B0C0' });
  assert.deepEqual(got, { colors: { ...DEFAULTS, background: '#aabbcc', color3: '#a0b0c0' }, problems: [] });
});

test('resolveColors reads the special values', () => {
  const base = { background: '#101010', foreground: '#e0e0e0' };
  for (const [what, raw, want] of [
    ['cursor none', { cursor: 'none', cursor_text_color: '#ff0000' }, { cursor: '#e0e0e0', cursor_text_color: '#101010' }],
    ['cursor_text_color background', { cursor_text_color: 'background' }, { cursor_text_color: '#101010' }],
    ['selection_background none is reverse video', { selection_background: 'none', selection_foreground: '#ff0000' },
      { selection_background: '#e0e0e0', selection_foreground: '#101010' }],
    ['selection_foreground none keeps the text colour', { selection_foreground: 'none' }, { selection_foreground: '' }],
    ['both none', { selection_background: 'none', selection_foreground: 'none' },
      { selection_background: '#e0e0e0', selection_foreground: '#101010' }],
  ]) {
    assert.deepEqual(resolveColors({ ...base, ...raw }), { colors: { ...DEFAULTS, ...base, ...want }, problems: [] }, what);
  }
  // the defaults stand in for a colour that is not given
  assert.equal(resolveColors({ cursor: 'none' }).colors.cursor, DEFAULTS.foreground);
});

test('resolveColors reports a value it cannot use and takes the default', () => {
  for (const [key, value] of [
    ['background', 'red'], ['background', 'none'], ['foreground', 'background'], ['color0', '#12'], ['color1', '#1234'],
    ['color2', '#1234567'], ['color3', '#ggg'], ['color4', '#123456;}'], ['cursor', 'background'],
    ['cursor_text_color', 'none'], ['url_color', 'none'], ['selection_foreground', 'background'], ['color5', ''],
  ]) {
    assert.deepEqual(resolveColors({ [key]: value }), { colors: DEFAULTS, problems: [key] }, `${key} ${value}`);
  }
});

test('slug', () => {
  for (const [name, want] of [['Adventure Time', 'adventure-time'], ['Frappé', 'frappe'], ['  --A  B!! ', 'a-b'],
    ['1984 Dark', '1984-dark'], ['../x', 'x'], ['日本', 'scheme'], ['', 'scheme'], ['a'.repeat(70), 'a'.repeat(64)]]) {
    assert.equal(slug(name), want, JSON.stringify(name));
  }
});

test('decodeSchemes', () => {
  const hex = KEYS.map((_, i) => `0000${i.toString(16).padStart(2, '0')}`);
  const plain = Object.fromEntries(KEYS.map((k, i) => [k, `#${hex[i]}`]));
  const kept = [...hex];
  kept[5] = '------';
  assert.deepEqual(decodeSchemes([['a', 'A', 1, hex.join('')], ['b', 'B', 0, kept.join('')]]), [
    { id: 'a', name: 'A', category: 'dark', source: 'kitty', colors: plain },
    { id: 'b', name: 'B', category: 'light', source: 'kitty', colors: { ...plain, selection_foreground: '' } },
  ]);
});

// The four own schemes are the look the terminal had with the app theme.
test('ownSchemes follow the palettes', () => {
  const names = { latte: 'sshdeck Latte', frappe: 'sshdeck Frappé', macchiato: 'sshdeck Macchiato', mocha: 'sshdeck Mocha' };
  const want = Object.entries(names).map(([f, name]) => {
    const p = palettes[f];
    const light = f === 'latte';
    const six = [p.red, p.green, p.yellow, p.blue, p.pink, p.teal];
    const ansi = [light ? p.subtext1 : p.surface1, ...six, light ? p.surface2 : p.subtext1,
      light ? p.subtext0 : p.surface2, ...six, light ? p.surface1 : p.subtext0];
    const values = [p.base, p.text, p.rosewater, p.base, mix(p.overlay2, p.base, 0.4), '', p.blue, ...ansi];
    return { id: `sshdeck-${f}`, name, category: light ? 'light' : 'dark', source: 'sshdeck',
      colors: Object.fromEntries(KEYS.map((k, i) => [k, values[i]])) };
  });
  assert.deepEqual(ownSchemes(), want);
  // the selection is 40 % of overlay2 over the background, as an opaque colour
  const selections = ownSchemes().map((s) => s.colors.selection_background);
  assert.equal(selections[0], '#c1c3ce');
  assert.equal(selections[3], '#4d4f63');
});
