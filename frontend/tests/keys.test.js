import test from 'node:test';
import assert from 'node:assert/strict';
import * as keys from '../src/keys.js';

const { KEYBAR, createModifiers, applyModifiers, keySequence, createRepeater } = keys;

test('the key bar', () => {
  assert.deepEqual(KEYBAR, ['esc', 'tab', 'ctrl', 'alt', 'left', 'down', 'up', 'right', 'home', 'end', 'pgup', 'pgdn',
    'slash', 'dash', 'pipe', 'tilde', 'paste']);
});

test('modifier cycle', () => {
  const m = createModifiers();
  assert.deepEqual(m.get(), { ctrl: 'off', alt: 'off' });
  for (const want of ['armed', 'locked', 'off', 'armed']) {
    m.tap('ctrl');
    assert.equal(m.get().ctrl, want);
  }
  assert.deepEqual(m.active(), { ctrl: true, alt: false });
  m.tap('alt');
  m.tap('alt');
  m.used();
  assert.deepEqual(m.get(), { ctrl: 'off', alt: 'locked' });
  assert.deepEqual(m.active(), { ctrl: false, alt: true });
});

const ctrl = (data) => applyModifiers(data, { ctrl: true, alt: false });

test('ctrl', () => {
  const table = { a: '\x01', c: '\x03', C: '\x03', z: '\x1a', '@': '\0', ' ': '\0', '[': '\x1b', '\\': '\x1c',
    ']': '\x1d', '^': '\x1e', _: '\x1f', '?': '\x7f', 1: '1', 'ї': '\x1d' };
  for (const [data, want] of Object.entries(table)) assert.deepEqual(ctrl(data), { data: want, consumed: true }, data);
});

test('alt, ctrl+alt, none', () => {
  assert.deepEqual(applyModifiers('b', { ctrl: false, alt: true }), { data: '\x1bb', consumed: true });
  assert.deepEqual(applyModifiers('c', { ctrl: true, alt: true }), { data: '\x1b\x03', consumed: true });
  assert.deepEqual(applyModifiers('c', { ctrl: false, alt: false }), { data: 'c', consumed: false });
});

test('a paste or an IME commit does not use up a modifier', () => {
  for (const data of ['ab', 'слово', '\x1b[A', '', '😀a']) assert.deepEqual(ctrl(data), { data, consumed: false });
  assert.deepEqual(applyModifiers('😀', { ctrl: false, alt: true }), { data: '\x1b😀', consumed: true });
});

const seq = (id, mods = {}) => keySequence(id, { ctrl: false, alt: false, appCursor: false, ...mods });

test('keys without modifiers', () => {
  const table = { esc: '\x1b', tab: '\t', up: '\x1b[A', down: '\x1b[B', right: '\x1b[C', left: '\x1b[D', home: '\x1b[H',
    end: '\x1b[F', pgup: '\x1b[5~', pgdn: '\x1b[6~', slash: '/', dash: '-', pipe: '|', tilde: '~', ctrl: null, alt: null, paste: null };
  for (const [id, want] of Object.entries(table)) assert.equal(seq(id), want, id);
});

test('application cursor mode', () => {
  for (const [id, l] of Object.entries({ up: 'A', down: 'B', right: 'C', left: 'D', home: 'H', end: 'F' })) {
    assert.equal(seq(id, { appCursor: true }), `\x1bO${l}`, id);
  }
  assert.equal(seq('pgup', { appCursor: true }), '\x1b[5~');
});

test('keys with modifiers', () => {
  for (const [mods, m] of [[{ alt: true }, 3], [{ ctrl: true }, 5], [{ ctrl: true, alt: true }, 7]]) {
    for (const [id, l] of Object.entries({ up: 'A', down: 'B', right: 'C', left: 'D', home: 'H', end: 'F' })) {
      assert.equal(seq(id, { ...mods, appCursor: true }), `\x1b[1;${m}${l}`, id);
    }
    assert.equal(seq('pgup', mods), `\x1b[5;${m}~`);
    assert.equal(seq('pgdn', mods), `\x1b[6;${m}~`);
  }
  assert.equal(seq('esc', { alt: true }), '\x1b\x1b');
  assert.equal(seq('esc', { ctrl: true }), '\x1b');
  assert.equal(seq('tab', { alt: true }), '\x1b\t');
  assert.equal(seq('tab', { ctrl: true }), '\t');
  assert.equal(seq('slash', { alt: true }), '\x1b/');
  assert.equal(seq('slash', { ctrl: true }), '/');
});

// Fake timers in the shape the repeater accepts.
function clock() {
  let now = 0, next = 1;
  const pending = new Map();
  return {
    timers: {
      setTimeout: (f, ms) => { pending.set(next, { f, at: now + ms }); return next++; },
      clearTimeout: (id) => pending.delete(id),
    },
    advance(ms) {
      const end = now + ms;
      for (;;) {
        const due = [...pending].filter(([, t]) => t.at <= end).sort((a, b) => a[1].at - b[1].at)[0];
        if (!due) break;
        pending.delete(due[0]);
        now = due[1].at;
        due[1].f();
      }
      now = end;
    },
  };
}

test('repeater timing', () => {
  const c = clock();
  let n = 0;
  const r = createRepeater(() => n++, { timers: c.timers });
  r.start();
  assert.equal(n, 1);
  c.advance(399);
  assert.equal(n, 1);
  c.advance(1);
  assert.equal(n, 2);
  c.advance(79);
  assert.equal(n, 2);
  c.advance(81);
  assert.equal(n, 4);
  r.stop();
  c.advance(10_000);
  assert.equal(n, 4);
});

test('start while running restarts, with custom delays', () => {
  const c = clock();
  let n = 0;
  const r = createRepeater(() => n++, { delay: 10, interval: 5, timers: c.timers });
  r.start();
  c.advance(9);
  r.start();
  assert.equal(n, 2);
  c.advance(9);
  assert.equal(n, 2);
  c.advance(6);
  assert.equal(n, 4);
  r.stop();
});

// The Ukrainian layout over QWERTY: each pair is the letter and the Latin key.
const LETTERS = ('йq цw уe кr еt нy гu шi щo зp фa іs вd аf пg рh оj лk дl яz чx сc мv иb тn ьm').split(' ');
const MODS = [{ ctrl: true, alt: false }, { ctrl: false, alt: true }, { ctrl: true, alt: true }];
const all = (data) => MODS.map((mods) => applyModifiers(data, mods));
const used = (...out) => out.map((data) => ({ data, consumed: true }));

test('a Ukrainian letter with ctrl or alt sends what the Latin key would', () => {
  assert.equal(LETTERS.length, 26);
  assert.equal(new Set(LETTERS.map((pair) => pair[1])).size, 26);
  for (const [uk, latin] of LETTERS) {
    for (const [letter, key] of [[uk, latin], [uk.toUpperCase(), latin.toUpperCase()]]) {
      const code = String.fromCharCode(latin.charCodeAt(0) - 96);
      assert.deepEqual(all(letter), used(code, `\x1b${key}`, `\x1b${code}`), letter);
    }
  }
});

test('the Ukrainian keys outside the letter table', () => {
  const table = [
    ['і', '\x13', '\x1bs', '\x1b\x13'], // U+0456, not the Latin i
    ['i', '\x09', '\x1bi', '\x1b\x09'],
    ['х', '\x1b', '\x1bх', '\x1b\x1b'],
    ['Х', '\x1b', '\x1bХ', '\x1b\x1b'],
    ['ї', '\x1d', '\x1bї', '\x1b\x1d'],
    ...[...'жєбюґы'].map((l) => [l, l, `\x1b${l}`, `\x1b${l}`]),
  ];
  for (const [data, ...want] of table) assert.deepEqual(all(data), used(...want), data);
});

test('a Ukrainian word or a combined letter is left as typed', () => {
  for (const data of ['привіт', 'і\u0308']) {
    for (const got of all(data)) assert.deepEqual(got, { data, consumed: false }, data);
  }
});

test('isReport: what a terminal says by itself', () => {
  const reports = ['\x1b[I', '\x1b[O', '\x1b[?1;2c', '\x1b[>0;276;0c', '\x1b[0n', '\x1b[5;1R', '\x1b[?2004;2$y',
    '\x1b[8;24;80t', '\x1b[<0;10;5M', '\x1b[<0;10;5m', '\x1b[32;10;5M', '\x1b[?0u', '\x1b[M !!',
    '\x1b]10;rgb:cdcd/d6d6/f4f4\x07', '\x1b]11;rgb:1e1e/1e1e/2e2e\x1b\\', '\x1bP1$r0m\x1b\\'];
  for (const data of reports) assert.equal(keys.isReport(data), true, JSON.stringify(data));
});

test('isReport: text, keys and a paste are not reports', () => {
  const typed = ['a', 'привіт', '\r', '\x1b', '\x1bb', '\x1b[', '\x1b]', '\x1bP', '\x1b[A', '\x1bOA', '\x1b[1;5A',
    '\x1b[H', '\x1b[F', '\x1b[Z', '\x1b[5~', '\x1b[15~', '\x1b[1;2P', '\x1b[200~text\x1b[201~'];
  for (const data of typed) assert.equal(keys.isReport(data), false, JSON.stringify(data));
});
