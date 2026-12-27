import test from 'node:test';
import assert from 'node:assert/strict';
import { reconcile } from '../src/reconcile.js';

const tab = (over = {}) => ({ id: 1, att: 2, state: 'connected', promptId: 0, offset: 10, attaching: false, ...over });
const info = (over = {}) => ({ id: 1, att: 2, state: 'connected', prompt: null, offset: 10, ...over });
const run = (tabs, infos, prev = {}) => reconcile(tabs, infos, prev);

test('in step: nothing to do', () => {
  assert.deepEqual(run([tab()], [info()]), { actions: [], next: {} });
});

test('a session without a tab is adopted, a tab without a session is gone once', () => {
  const i = info({ id: 9 });
  assert.deepEqual(run([], [i]).actions, [{ type: 'adopt', info: i }]);
  assert.deepEqual(run([tab()], []).actions, [{ type: 'gone', id: 1 }]);
  assert.deepEqual(run([tab({ state: 'gone' })], []).actions, []);
});

test('an attaching tab is left alone', () => {
  assert.deepEqual(run([tab({ attaching: true })], [info({ att: 0, state: 'closed' })]), { actions: [], next: {} });
});

test('a different attachment number reattaches at once', () => {
  for (const att of [0, 3]) assert.deepEqual(run([tab()], [info({ att })]).actions, [{ type: 'reattach', id: 1 }]);
});

for (const [name, over] of [['state', { state: 'closed' }], ['prompt', { prompt: { id: 4 } }], ['offset', { offset: 11 }]]) {
  test(`a ${name} mismatch reattaches only when seen twice`, () => {
    const first = run([tab()], [info(over)]);
    assert.deepEqual(first.actions, []);
    assert.ok(first.next[1], 'the mismatch is remembered');
    assert.deepEqual(run([tab()], [info(over)], first.next).actions, [{ type: 'reattach', id: 1 }]);
  });
}

test('progress on the page between two polls resets the count', () => {
  const first = run([tab()], [info({ offset: 100 })]);
  const second = run([tab({ offset: 50 })], [info({ offset: 100 })], first.next);
  assert.deepEqual(second.actions, []);
});

test('a page ahead of the snapshot is not a mismatch', () => {
  assert.deepEqual(run([tab({ offset: 20 })], [info()]), { actions: [], next: {} });
});
