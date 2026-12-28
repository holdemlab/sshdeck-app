import test from 'node:test';
import assert from 'node:assert/strict';
import { createWriteQueue, createLatest } from '../src/queue.js';

// A send that resolves when the test says so.
function sender() {
  const calls = [];
  const send = (value) => new Promise((resolve, reject) => calls.push({ value, resolve, reject }));
  return { calls, send, values: () => calls.map((c) => c.value) };
}
const tick = () => new Promise((r) => setImmediate(r));

test('one send at a time, in order, joined while busy', async () => {
  const s = sender();
  const q = createWriteQueue(s.send);
  q.push('a');
  q.push('b');
  q.push('c');
  assert.deepEqual(s.values(), ['a']);
  s.calls[0].resolve();
  await tick();
  assert.deepEqual(s.values(), ['a', 'bc']);
  s.calls[1].resolve();
  await tick();
  q.push('d');
  assert.deepEqual(s.values(), ['a', 'bc', 'd']);
});

test('chunks never split a surrogate pair', async () => {
  const s = sender();
  const q = createWriteQueue(s.send, { maxChunk: 4 });
  const text = 'abc😀defg😀';
  q.push(text);
  for (let i = 0; i < s.calls.length; i++) {
    s.calls[i].resolve();
    await tick();
  }
  assert.equal(s.values().join(''), text);
  for (const v of s.values()) {
    assert.ok(v.length > 0 && v.length <= 4, v);
    assert.ok(v.isWellFormed(), 'split pair');
  }
});

test('the default chunk is 65536', async () => {
  const s = sender();
  createWriteQueue(s.send).push('x'.repeat(70000));
  assert.equal(s.calls[0].value.length, 65536);
});

test('a failure drops the pending data, reports once and recovers', async () => {
  const s = sender();
  const errors = [];
  const q = createWriteQueue(s.send, { onError: (e) => errors.push(e) });
  q.push('a');
  q.push('pending');
  const err = new Error('no');
  s.calls[0].reject(err);
  await tick();
  assert.deepEqual(errors, [err]);
  assert.deepEqual(s.values(), ['a']);
  q.push('z');
  assert.deepEqual(s.values(), ['a', 'z']);
});

test('latest keeps only the newest value and skips a repeat', async () => {
  const s = sender();
  const l = createLatest(s.send);
  l.set({ c: 80 });
  l.set({ c: 90 });
  l.set({ c: 100 });
  assert.deepEqual(s.values(), [{ c: 80 }]);
  s.calls[0].resolve();
  await tick();
  assert.deepEqual(s.values(), [{ c: 80 }, { c: 100 }]);
  l.set({ c: 50 });
  l.set({ c: 100 });
  s.calls[1].resolve();
  await tick();
  assert.equal(s.calls.length, 2, 'the value equals the last one sent');
});

test('latest forgets the waiting value on drop', async () => {
  const s = sender();
  const l = createLatest(s.send);
  l.set(1);
  l.set(2);
  l.drop();
  s.calls[0].resolve();
  await tick();
  assert.deepEqual(s.values(), [1]);
  l.set(3);
  assert.deepEqual(s.values(), [1, 3]);
});

test('latest swallows rejections', async () => {
  const s = sender();
  const l = createLatest(s.send);
  l.set(1);
  s.calls[0].reject(new Error('no'));
  await tick();
  l.set(2);
  assert.deepEqual(s.values(), [1, 2]);
});
