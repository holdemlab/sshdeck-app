// What an OSC 52 sequence of a program puts into the clipboard.
import test from 'node:test';
import assert from 'node:assert/strict';
import { osc52Text } from '../src/osc52.js';
import { messages } from '../src/i18n.js';

const b64 = (data) => Buffer.from(data).toString('base64');
const LIMIT = 120 << 10;

test('every target means the clipboard, and the text is unchanged', () => {
  for (const target of ['', 'c', 'p', 'q', 's', '0', '7', 'cp', 'pc0', 'cpqs01234567']) {
    assert.equal(osc52Text(`${target};${b64('hi')}`), 'hi', `target ${target}`);
  }
  for (const text of ['привіт, світ 🙂', 'a\nb\r\nc\n', '\t\x1b[31m  ', '\ufeffx']) {
    assert.equal(osc52Text(`c;${b64(text)}`), text, JSON.stringify(text));
  }
});

test('everything else is ignored', () => {
  const hi = b64('hi');
  for (const data of [
    '', 'c', hi, // no payload
    `x;${hi}`, `8;${hi}`, `C;${hi}`, `c ;${hi}`, `cx;${hi}`, // not targets
    'c;?', ';?', // a question
    'c;', 'c;!!!!', 'c;a', 'c;aGk$', 'c;aGk=aGk=', `c;${hi};${hi}`, // not base64, or nothing
    `c;${b64([0xff, 0xfe])}`, `c;${b64([0x61, 0xd0])}`, // not UTF-8
  ]) {
    assert.equal(osc52Text(data), null, JSON.stringify(data));
  }
});

test('at most 120 KiB of text, counted in bytes', () => {
  assert.equal(osc52Text(`c;${b64('a'.repeat(LIMIT))}`).length, LIMIT);
  assert.equal(osc52Text(`c;${b64('a'.repeat(LIMIT + 1))}`), null);
  assert.equal(osc52Text(`c;${b64('ї'.repeat(LIMIT / 2))}`).length, LIMIT / 2);
  assert.equal(osc52Text(`c;${b64(`${'ї'.repeat(LIMIT / 2)}a`)}`), null);
});

test('the label of the setting', () => {
  assert.equal(messages.en['settings.programClipboard'], 'Programs in the terminal may copy to the clipboard');
  assert.equal(messages.uk['settings.programClipboard'], 'Програми в терміналі можуть копіювати в буфер обміну');
});
