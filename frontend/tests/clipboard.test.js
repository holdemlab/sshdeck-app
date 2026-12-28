// Reading the clipboard: an empty one is "", not a failure.
import test from 'node:test';
import assert from 'node:assert/strict';
import { setTransport } from '@wailsio/runtime';
import { readClipboard } from '../src/clipboard.js';
import { messages } from '../src/i18n.js';

const refuses = () => Promise.reject(new Error('refused'));
const says = (text) => () => Promise.resolve(text);

// read sets what Wails and the browser answer, and reads.
function read(wails, browser) {
  setTransport({ call: wails });
  Object.defineProperty(globalThis, 'navigator', { value: { clipboard: { readText: browser } }, configurable: true });
  return readClipboard();
}

test('the first clipboard that has a text gives it', async () => {
  assert.equal(await read(says('w'), says('b')), 'w');
  assert.equal(await read(says(''), says('b')), 'b');
  assert.equal(await read(refuses, says('b')), 'b');
});

test('an empty clipboard is an empty text', async () => {
  assert.equal(await read(says(''), refuses), '', 'Wails says empty, the web view refuses');
  assert.equal(await read(says(''), says('')), '');
  assert.equal(await read(refuses, says('')), '');
});

test('it fails only when both fail', async () => {
  await assert.rejects(read(refuses, refuses));
});

test('the texts', () => {
  assert.equal(messages.en['keybar.pasteEmpty'], 'There is no text in the clipboard');
  assert.equal(messages.uk['keybar.pasteEmpty'], 'У буфері обміну немає тексту');
});
