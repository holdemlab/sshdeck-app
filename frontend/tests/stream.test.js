import test from 'node:test';
import assert from 'node:assert/strict';
import * as streams from '../src/stream.js';

const { createStream, ACK_EVERY } = streams;

const out = (att, offset, text, id = 1) => ({ id, att, kind: 'output', offset, data: Buffer.from(text).toString('base64') });
const state = (att, replayFrom, info = { state: 'connected' }) =>
  ({ id: 1, att, kind: 'state', offset: 0, info, ...(replayFrom === undefined ? {} : { replayFrom }) });
const writes = (actions) => actions.filter((a) => a.type === 'write').map((a) => [Buffer.from(a.data).toString(), a.end]);

function attached(att = 1) {
  const s = createStream(1);
  s.attached({ att });
  s.handle(state(att, 0));
  return s;
}

test('a new stream', () => {
  const s = createStream(7);
  assert.deepEqual([s.id, s.offset, s.att], [7, 0, 0]);
  assert.equal(s.attached({ att: 3 }), undefined);
  s.attached({ att: 2 });
  assert.equal(s.att, 3);
});

test('output is written in order', () => {
  const s = attached();
  assert.deepEqual(writes(s.handle(out(1, 0, 'abc'))), [['abc', 3]]);
  assert.deepEqual(writes(s.handle(out(1, 3, 'de'))), [['de', 5]]);
  assert.equal(s.offset, 5);
});

test('events of other sessions and older attachments are ignored', () => {
  const s = attached(5);
  assert.deepEqual(s.handle(out(5, 0, 'x', 2)), []);
  assert.deepEqual(s.handle(out(4, 0, 'x')), []);
  assert.deepEqual(s.handle(state(4, 100)), []);
  assert.equal(s.offset, 0);
});

test('overlap is cut off', () => {
  const s = attached();
  s.handle(out(1, 0, 'abcdef'));
  assert.deepEqual(s.handle(out(1, 0, 'abc')), []);
  assert.deepEqual(writes(s.handle(out(1, 4, 'efgh'))), [['gh', 8]]);
});

test('a gap asks for one reattach and drops output until it', () => {
  const s = attached();
  s.handle(out(1, 0, 'ab'));
  assert.deepEqual(s.handle(out(1, 5, 'x')), [{ type: 'reattach' }]);
  assert.deepEqual(s.handle(out(1, 2, 'cd')), []);
  s.attached({ att: 1 });
  assert.deepEqual(s.handle(out(1, 2, 'cd')), []);
  // the new attachment resumes at the offset
  assert.deepEqual(s.handle(state(2, 2)), [{ type: 'state', info: { state: 'connected' } }]);
  assert.deepEqual(writes(s.handle(out(2, 2, 'cd'))), [['cd', 4]]);
});

test('attached() with a higher attachment clears a gap', () => {
  const s = attached();
  s.handle(out(1, 0, 'ab'));
  assert.deepEqual(s.handle(out(1, 9, 'x')), [{ type: 'reattach' }]);
  // the result of attach arrives before the first event of that attachment
  s.attached({ att: 2 });
  assert.deepEqual(s.handle(state(2, 2)), [{ type: 'state', info: { state: 'connected' } }]);
  assert.deepEqual(writes(s.handle(out(2, 2, 'cd'))), [['cd', 4]]);
});

test('replayFrom different from the offset resets the terminal first', () => {
  const s = attached();
  s.handle(out(1, 0, 'ab'));
  const actions = s.handle(state(2, 1000, { state: 'closed' }));
  assert.deepEqual(actions, [{ type: 'reset' }, { type: 'state', info: { state: 'closed' } }]);
  assert.equal(s.offset, 1000);
  assert.deepEqual(s.consumed(1000 + ACK_EVERY - 1), []);
  assert.deepEqual(s.consumed(1000 + ACK_EVERY), [{ type: 'ack', att: 2, offset: 1000 + ACK_EVERY }]);
});

test('a state without replayFrom changes nothing', () => {
  const s = attached();
  s.handle(out(1, 0, 'ab'));
  assert.deepEqual(s.handle(state(1)), [{ type: 'state', info: { state: 'connected' } }]);
  assert.equal(s.offset, 2);
});

test('acknowledgements every 64 KiB', () => {
  assert.equal(ACK_EVERY, 64 * 1024);
  const s = attached(3);
  assert.deepEqual(s.consumed(ACK_EVERY - 1), []);
  assert.deepEqual(s.consumed(ACK_EVERY), [{ type: 'ack', att: 3, offset: ACK_EVERY }]);
  assert.deepEqual(s.consumed(ACK_EVERY + 10), []);
  assert.deepEqual(s.consumed(3 * ACK_EVERY), [{ type: 'ack', att: 3, offset: 3 * ACK_EVERY }]);
});

test('info, prompt and forward pass through', () => {
  const s = attached();
  assert.deepEqual(s.handle({ id: 1, att: 1, kind: 'info', offset: 0, text: 't' }), [{ type: 'info', text: 't' }]);
  const p = { id: 4, text: 'q', echo: false, kind: 'secret' };
  assert.deepEqual(s.handle({ id: 1, att: 1, kind: 'prompt', offset: 0, prompt: p }), [{ type: 'prompt', prompt: p }]);
  assert.deepEqual(s.handle({ id: 1, att: 1, kind: 'forward', offset: 0, spec: 'L 1:a:2', text: 'x', failed: true }),
    [{ type: 'forward', spec: 'L 1:a:2', text: 'x', failed: true }]);
});

// The first state event of an attachment, for replayOf.
const first = (replayFrom, connFrom, offset = 500) =>
  state(1, replayFrom, { state: 'connected', offset, ...(connFrom === undefined ? {} : { connFrom }) });

test('replayOf: a page without output, or one that is reset, replays', () => {
  assert.deepEqual(streams.replayOf(0, first(0, 0)), { end: 500, clearAt: 0 });
  assert.deepEqual(streams.replayOf(0, first(100, 0)), { end: 500, clearAt: 0 });
  assert.deepEqual(streams.replayOf(100, first(300, 0)), { end: 500, clearAt: 0 });
});

test('replayOf: a page that catches up, or any other event, does not', () => {
  assert.equal(streams.replayOf(300, first(300, 200)), null);
  assert.equal(streams.replayOf(0, out(1, 0, 'x')), null);
  assert.equal(streams.replayOf(0, state(1, undefined, { state: 'closed', offset: 5 })), null);
});

test('replayOf: the old modes are cleared where the newest connection begins', () => {
  assert.deepEqual(streams.replayOf(0, first(0, 200)), { end: 500, clearAt: 200 });
  assert.deepEqual(streams.replayOf(0, first(200, 200)), { end: 500, clearAt: 0 });
  assert.deepEqual(streams.replayOf(0, first(300, 200)), { end: 500, clearAt: 0 });
  assert.deepEqual(streams.replayOf(0, first(0, undefined)), { end: 500, clearAt: 0 });
});

test('cutAt counts the leading bytes below an offset', () => {
  const data = new Uint8Array(10); // offsets 100 to 110
  for (const [at, want] of [[104, 4], [100, 0], [110, 10], [50, 0], [500, 10]]) {
    assert.equal(streams.cutAt(data, 110, at), want, `at ${at}`);
  }
});
