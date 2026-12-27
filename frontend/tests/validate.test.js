import test from 'node:test';
import assert from 'node:assert/strict';
import { validateSession, validateFolder, validateKeyName } from '../src/validate.js';

test('sessions', () => {
  assert.deepEqual(validateSession({ name: 'a', host: 'h', port: '' }), {});
  for (const port of ['0', '22', '65535', 22]) assert.deepEqual(validateSession({ name: 'a', host: 'h', port }), {}, String(port));
  assert.deepEqual(validateSession({ name: '  ', host: '  ', port: '' }), { name: 'err.nameRequired', host: 'err.hostRequired' });
  assert.deepEqual(validateSession({ name: 'a/b', host: 'h', port: '' }), { name: 'err.nameSlash' });
  for (const port of ['-1', '65536', '1.5', 'abc']) {
    assert.deepEqual(validateSession({ name: 'a', host: 'h', port }), { port: 'err.port' }, port);
  }
});

test('a folder is a path: at least one part, no port to check', () => {
  for (const name of ['a', 'a/b', ' lab // test ', 'my lab/x', '/a/']) assert.deepEqual(validateFolder({ name }), {}, name);
  for (const name of ['', '   ', '/', ' / / ']) assert.deepEqual(validateFolder({ name }), { name: 'err.nameRequired' }, name);
});

test('key names', () => {
  for (const ok of ['', 'a', '_x', 'id_ed25519', 'A.b-c', 'a'.repeat(64)]) assert.equal(validateKeyName(ok), '', ok);
  for (const bad of ['.a', '-a', 'a/b', '../a', 'a b', 'a.pub', 'ключ', 'a'.repeat(65)]) {
    assert.equal(validateKeyName(bad), 'err.keyName', bad);
  }
});
