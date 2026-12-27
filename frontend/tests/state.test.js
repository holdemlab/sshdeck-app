import test from 'node:test';
import assert from 'node:assert/strict';
import { initialState, reducer } from '../src/state.js';

const info = (id, over = {}) => ({ id, kind: 'shell', name: `s${id}`, configId: `f/s${id}`, color: '', state: 'connected',
  reason: '', route: 'u@h', prompt: null, ...over });
const freeze = (o) => {
  if (o && typeof o === 'object') Object.values(o).forEach(freeze);
  return Object.freeze(o);
};
// Every step runs on a frozen state: the reducer must be pure.
const run = (...actions) => actions.reduce((s, a) => reducer(freeze(s), a), initialState());
const open = (id, background) => ({ type: 'tab/open', info: info(id), background });
const prompt = { id: 3, text: 'p', echo: false, kind: 'secret' };
const tab = (s, id) => s.tabs.find((t) => t.id === id);

test('initial state and unknown actions', () => {
  const s = initialState();
  assert.deepEqual(s, { boot: null, tree: { root: null, error: '' }, tabs: [], active: null, drawer: false, dialog: null, toasts: [], query: '' });
  assert.equal(reducer(s, { type: 'nope' }), s);
});

test('boot adds a tab per running session', () => {
  const boot = { tree: { root: { name: '' }, error: '' }, settings: {}, language: 'en', sessions: [info(1), info(2)] };
  const s = run({ type: 'boot', boot });
  assert.equal(s.boot, boot);
  assert.deepEqual(s.tree, boot.tree);
  assert.deepEqual(s.tabs.map((t) => t.id), [1, 2]);
  assert.equal(s.active, 1);
  const t = s.tabs[0];
  for (const k of ['kind', 'name', 'configId', 'color', 'state', 'reason', 'route', 'prompt']) assert.equal(t[k], boot.sessions[0][k], k);
  assert.deepEqual(t.lines, []);
  assert.equal(t.needsInput, false);
  assert.equal(run({ type: 'boot', boot: { ...boot, sessions: [] } }).active, null);
});

test('tree and settings', () => {
  const tree = { root: { name: '' }, error: 'x' };
  assert.deepEqual(run({ type: 'tree', tree }).tree, tree);
  const s = run({ type: 'boot', boot: { tree, settings: { a: 1 }, language: 'en', sessions: [], version: 'v' } },
    { type: 'settings', settings: { a: 2 }, language: 'uk' });
  assert.deepEqual([s.boot.settings, s.boot.language, s.boot.version], [{ a: 2 }, 'uk', 'v']);
});

test('tab/open', () => {
  let s = run(open(1), open(2, true));
  assert.equal(s.active, 1);
  s = run(open(1), open(2), open(1));
  assert.deepEqual([s.tabs.length, s.active], [2, 1]);
});

test('tab/info and tab/prompt mark a background tab that needs input', () => {
  const next = info(1, { state: 'connecting', reason: 'r', route: 'x', configId: 'n', prompt });
  let s = run(open(1), open(2), { type: 'tab/info', info: next });
  for (const k of ['state', 'reason', 'route', 'configId', 'prompt']) assert.deepEqual(tab(s, 1)[k], next[k], k);
  assert.equal(tab(s, 1).needsInput, true);
  s = reducer(s, { type: 'tab/activate', id: 1 });
  assert.equal(tab(s, 1).needsInput, false);
  s = run(open(1), { type: 'tab/info', info: next });
  assert.equal(tab(s, 1).needsInput, false, 'the active tab');
  s = run(open(1), open(2), { type: 'tab/prompt', id: 1, prompt });
  assert.deepEqual([tab(s, 1).prompt, tab(s, 1).needsInput], [prompt, true]);
  s = reducer(s, { type: 'tab/prompt', id: 1, prompt: null });
  assert.deepEqual([tab(s, 1).prompt, tab(s, 1).needsInput], [null, false]);
  assert.equal(run(open(1), { type: 'tab/info', info: info(9) }).tabs.length, 1);
});

test('tab/line keeps five, tab/gone clears the prompt', () => {
  const lines = [1, 2, 3, 4, 5, 6, 7].map((n) => ({ type: 'tab/line', id: 1, text: `l${n}` }));
  assert.deepEqual(tab(run(open(1), ...lines), 1).lines, ['l3', 'l4', 'l5', 'l6', 'l7']);
  const s = run(open(1), { type: 'tab/prompt', id: 1, prompt }, { type: 'tab/gone', id: 1 });
  assert.deepEqual([tab(s, 1).state, tab(s, 1).prompt], ['gone', null]);
});

test('tab/close picks the right neighbour, then the left', () => {
  const three = [open(1), open(2), open(3)];
  const close = (id) => ({ type: 'tab/close', id });
  const at = (id) => ({ type: 'tab/activate', id });
  assert.equal(run(...three, at(2), close(2)).active, 3);
  assert.equal(run(...three, at(3), close(3)).active, 2);
  assert.equal(run(...three, at(1), close(3)).active, 1);
  assert.equal(run(open(1), close(1)).active, null);
});

test('drawer, dialog, query', () => {
  assert.equal(run({ type: 'drawer', open: true }).drawer, true);
  assert.equal(run(open(1), { type: 'drawer', open: true }, { type: 'tab/activate', id: 1 }).drawer, false);
  const dialog = { name: 'x' };
  assert.equal(run({ type: 'dialog', dialog }).dialog, dialog);
  assert.equal(run({ type: 'dialog', dialog }, { type: 'dialog', dialog: null }).dialog, null);
  assert.equal(run({ type: 'query', query: 'q' }).query, 'q');
});

test('toasts keep the newest four', () => {
  const add = [1, 2, 3, 4, 5].map((id) => ({ type: 'toast', toast: { id, kind: 'info', text: 't' } }));
  assert.deepEqual(run(...add).toasts.map((t) => t.id), [2, 3, 4, 5]);
  assert.deepEqual(run(...add, { type: 'toast/close', id: 3 }).toasts.map((t) => t.id), [2, 4, 5]);
});
