// The list of the colour scheme picker: loading, choosing, filtering and the
// colours the terminal gets.
import test from 'node:test';
import assert from 'node:assert/strict';
import * as theme from '../src/theme.js';
import { COLOR_KEYS, ownSchemes, loadSchemes, allSchemes, resolveScheme, filterSchemes, schemeCounts, pushRecent,
  xtermTheme, searchColours } from '../src/schemes.js';

const OWN = ['sshdeck-latte', 'sshdeck-frappe', 'sshdeck-macchiato', 'sshdeck-mocha'];
const colours = Object.fromEntries(COLOR_KEYS.map((k) => [k, '#000000']));
const scheme = (id, name, category = 'dark', source = 'kitty') => ({ id, name, category, source, colors: colours });
const ids = (list) => list.map((s) => s.id);

test('loadSchemes gives the own schemes and the decoded rows, and a failure is not kept', async () => {
  await assert.rejects(loadSchemes(() => Promise.reject(new Error('no chunk'))), /no chunk/);
  const got = await loadSchemes(() => Promise.resolve({ default: [['x', 'X', 0, '010203'.repeat(23)]] }));
  assert.deepEqual(got.slice(0, 4), ownSchemes());
  assert.deepEqual(got.slice(4), [{ id: 'x', name: 'X', category: 'light', source: 'kitty',
    colors: Object.fromEntries(COLOR_KEYS.map((k) => [k, '#010203'])) }]);

  const all = await loadSchemes();
  assert.equal(all.length, 502);
  assert.equal(await loadSchemes(), all, 'the collection is decoded once');
});

test('allSchemes sorts built-in and custom schemes by name, then id', () => {
  const builtin = [scheme('b', 'beta'), scheme('z', 'Same'), scheme('a', 'Alpha')];
  const custom = [{ id: 'user-1', name: 'same', category: 'light', colors: colours }];
  const got = allSchemes(builtin, custom);
  assert.deepEqual(ids(got), ['a', 'b', 'user-1', 'z']);
  assert.equal(got[2].source, 'user');
  assert.deepEqual(ids(builtin), ['b', 'z', 'a'], 'the input is left alone');
});

test('resolveScheme falls back to the own scheme of the system', () => {
  const custom = [{ id: 'user-1', name: 'Mine', category: 'dark', colors: { ...colours, background: '#123456' } }];
  const builtin = [...ownSchemes(), scheme('dracula', 'Dracula')];
  for (const [id, options, want] of [
    ['auto', {}, 'mocha'], ['gone', { builtin }, 'mocha'], ['dracula', {}, 'mocha'], ['user-9', { custom }, 'mocha'],
    ['constructor', { builtin }, 'mocha'], ['__proto__', {}, 'mocha'],
  ]) {
    assert.equal(resolveScheme(id, { ...options, prefersDark: true }).id, `sshdeck-${want}`, id);
    assert.equal(resolveScheme(id, { ...options, prefersDark: false }).id, 'sshdeck-latte', id);
  }
  assert.equal(resolveScheme('dracula', { builtin, prefersDark: true }).id, 'dracula');
  for (const own of ownSchemes()) assert.deepEqual(resolveScheme(own.id, { prefersDark: true }), own);
  const mine = resolveScheme('user-1', { custom, prefersDark: true });
  assert.deepEqual([mine.id, mine.name, mine.source, mine.colors.background], ['user-1', 'Mine', 'user', '#123456']);
});

const LIST = [scheme('a', 'Night Owl'), scheme('b', 'Owl Day', 'light'), scheme('c', 'Paper', 'light', 'user'),
  scheme('d', 'Tokyo', 'dark', 'sshdeck')];

test('filterSchemes joins the filter and the query', () => {
  const recent = ['d', 'gone', 'a'];
  for (const [filter, query, want] of [
    ['all', '', ['a', 'b', 'c', 'd']], ['dark', '', ['a', 'd']], ['light', '', ['b', 'c']],
    ['recent', '', ['d', 'a']], ['custom', '', ['c']], ['all', '  OWL ', ['a', 'b']], ['light', 'owl', ['b']],
    ['recent', 'owl', ['a']], ['custom', 'owl', []], ['all', 'auto', []],
  ]) {
    assert.deepEqual(ids(filterSchemes(LIST, { filter, query, recent })), want, `${filter} "${query}"`);
  }
});

test('schemeCounts and pushRecent', () => {
  assert.deepEqual(schemeCounts(LIST, ['d', 'gone', 'a']), { all: 4, dark: 2, light: 2, recent: 2, custom: 1 });
  assert.deepEqual(schemeCounts([], []), { all: 0, dark: 0, light: 0, recent: 0, custom: 0 });

  const recent = ['a', 'b'];
  assert.deepEqual(pushRecent(recent, 'c'), ['c', 'a', 'b']);
  assert.deepEqual(pushRecent(recent, 'b'), ['b', 'a']);
  assert.deepEqual(pushRecent(recent, 'auto'), ['a', 'b']);
  assert.deepEqual(recent, ['a', 'b'], 'the input is left alone');
  const ten = [...'abcdefghij'];
  assert.deepEqual(pushRecent(ten, 'k'), ['k', ...'abcdefghi']);
});

// Golden: what the terminal looked like when the app theme coloured it. The
// selection is the one change: an opaque mix, and the text keeps its colour.
test('the own schemes give the terminal the look it had', () => {
  for (const [f, row] of Object.entries({
    latte: '#eff1f5 #4c4f69 #dc8a78 #c1c3ce #5c5f77 #acb0be #6c6f85 #bcc0cc #d20f39 #40a02b #df8e1d #1e66f5 #ea76cb #179299',
    frappe: '#303446 #c6d0f5 #f2d5cf #585e75 #51576d #b5bfe2 #626880 #a5adce #e78284 #a6d189 #e5c890 #8caaee #f4b8e4 #81c8be',
    macchiato: '#24273a #cad3f5 #f4dbd6 #50556c #494d64 #b8c0e0 #5b6078 #a5adcb #ed8796 #a6da95 #eed49f #8aadf4 #f5bde6 #8bd5ca',
    mocha: '#1e1e2e #cdd6f4 #f5e0dc #4d4f63 #45475a #bac2de #585b70 #a6adc8 #f38ba8 #a6e3a1 #f9e2af #89b4fa #f5c2e7 #94e2d5',
  })) {
    const [background, foreground, cursor, selectionBackground, black, white, brightBlack, brightWhite,
      red, green, yellow, blue, magenta, cyan] = row.split(' ');
    assert.deepEqual(xtermTheme(ownSchemes()[OWN.indexOf(`sshdeck-${f}`)].colors), {
      background, foreground, cursor, cursorAccent: background, selectionBackground,
      black, red, green, yellow, blue, magenta, cyan, white,
      brightBlack, brightRed: red, brightGreen: green, brightYellow: yellow, brightBlue: blue,
      brightMagenta: magenta, brightCyan: cyan, brightWhite,
    }, f);
  }
});

test('xtermTheme passes on a selection colour of its own', () => {
  const got = xtermTheme({ ...colours, selection_foreground: '#abcdef', cursor_text_color: '#111111', color9: '#222222' });
  assert.equal(got.selectionForeground, '#abcdef');
  assert.equal(got.cursorAccent, '#111111');
  assert.equal(got.brightRed, '#222222');
});

test('searchColours come from the scheme', () => {
  assert.deepEqual(searchColours({ ...colours, foreground: '#ffffff', color3: '#ff0000' }), {
    matchBackground: '#404040',
    matchOverviewRuler: '#808080',
    activeMatchBackground: '#660000',
    activeMatchBorder: '#ff0000',
    activeMatchColorOverviewRuler: '#ff0000',
  });
});

test('the terminal colours no longer come from the app theme', () => {
  assert.equal(theme.xtermTheme, undefined);
  assert.equal(theme.searchColours, undefined);
});
