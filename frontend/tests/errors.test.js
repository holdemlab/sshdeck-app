import test from 'node:test';
import assert from 'node:assert/strict';
import { parseError } from '../src/errors.js';
import { decodeBase64 } from '../src/b64.js';

test('parseError reads the code from any transport wrapping', () => {
  const want = { code: 'E_NOT_FOUND', message: 'no such session' };
  assert.deepEqual(parseError('[E_NOT_FOUND] no such session'), want);
  assert.deepEqual(parseError(new Error('Binding call failed: [E_NOT_FOUND] no such session ')), want);
  assert.deepEqual(parseError({ message: '{"message":"x"} [E_NOT_FOUND] no such session' }), want);
  assert.deepEqual(parseError(new Error('[E_INVALID] forwards: line\ntwo')), { code: 'E_INVALID', message: 'forwards: line\ntwo' });
});

test('parseError without a code', () => {
  assert.deepEqual(parseError('boom'), { code: 'E_INTERNAL', message: 'boom' });
  assert.deepEqual(parseError(new Error('boom')), { code: 'E_INTERNAL', message: 'boom' });
  assert.deepEqual(parseError(42), { code: 'E_INTERNAL', message: '42' });
  assert.deepEqual(parseError(null), { code: 'E_INTERNAL', message: 'null' });
});

test('decodeBase64', () => {
  assert.deepEqual(decodeBase64(''), new Uint8Array(0));
  assert.deepEqual(decodeBase64('aGk='), new Uint8Array([104, 105]));
  const all = Uint8Array.from({ length: 256 }, (_, i) => i);
  const got = decodeBase64(Buffer.from(all).toString('base64'));
  assert.ok(got instanceof Uint8Array);
  assert.deepEqual(got, all);
});
