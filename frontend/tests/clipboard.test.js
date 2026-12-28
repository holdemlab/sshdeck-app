// Reading the clipboard: an empty one is "", not a failure.
import test from 'node:test';
import assert from 'node:assert/strict';
import { setTransport } from '@wailsio/runtime';
import { fitRows, readClipboard, tooLongForGTK } from '../src/clipboard.js';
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

// The text of the whole list of results can be selected and copied, and GTK
// stops the app when it is asked for too much of it.
test('the rows of a search stay short enough to copy', () => {
  const hit = (path, text, line = 7) => ({ path, line, text });
  const fits = (rows) => !tooLongForGTK(rows.join('\n'));

  const few = [hit('/a/one', 'x'.repeat(500)), hit('/a/two', '', 0)];
  assert.deepEqual(fitRows(few), [`/a/one:7: ${'x'.repeat(500)}`, '/a/two']);

  // long lines are cut to 100 characters, two bytes each counted as GTK may
  const long = Array.from({ length: 400 }, (_, i) => hit(`/a/${i}`, 'ї'.repeat(i ? 500 : 100)));
  const cut = fitRows(long);
  assert.equal(cut.length, 400);
  assert.equal(cut[0], `/a/0:7: ${'ї'.repeat(100)}`, 'a line of 100 characters is whole');
  assert.equal(cut[399], `/a/399:7: ${'ї'.repeat(100)}…`);
  assert.ok(fits(cut));

  // long paths: the first rows that fit, each with its whole path
  const deep = Array.from({ length: 1000 }, (_, i) => hit(`/${'d'.repeat(400)}/${i}`, '', 0));
  const some = fitRows(deep);
  assert.ok(some.length > 0 && some.length < 1000, `${some.length} rows`);
  assert.deepEqual(some, deep.slice(0, some.length).map((h) => h.path));
  assert.ok(fits(some));
  assert.ok(!fits([...some, deep[some.length].path]), 'as many as fit');
});
