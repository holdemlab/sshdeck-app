// What a cut deletes, what a saved log holds, and the texts of the terminal
// menu and the find bar.
import test from 'node:test';
import assert from 'node:assert/strict';
import { cutLength, logText } from '../src/termtext.js';
import { messages } from '../src/i18n.js';

// A terminal with a selection and a cursor, as xterm 6 reports them: columns
// from 0, rows of the whole buffer, the end excluded.
const term = ({ text, start, end, cursor, baseY = 10, type = 'normal', wrapped = [], rows = {} }) => ({
  getSelection: () => text,
  getSelectionPosition: () => (text ? { start: { x: start[0], y: start[1] }, end: { x: end[0], y: end[1] } } : undefined),
  buffer: {
    active: {
      type, baseY, cursorX: cursor[0], cursorY: cursor[1] - baseY,
      getLine: (y) => ({
        isWrapped: wrapped.includes(y),
        translateToString: (trim, from = 0) => (rows[y] ?? '').slice(from),
      }),
    },
  },
});
const oneRow = { text: 'abc', start: [2, 12], end: [5, 12], cursor: [5, 12] };

test('cutLength is the length of a selection that ends at the cursor', () => {
  assert.equal(cutLength(term(oneRow)), 3);
  assert.equal(cutLength(term({ ...oneRow, text: 'я😀' })), 2, 'characters, not UTF-16 units');
  assert.equal(cutLength(term({ text: 'x'.repeat(170), start: [70, 11], end: [80, 13], cursor: [80, 13],
    wrapped: [12, 13] })), 170, 'over wrapped rows');
});

test('cutLength is 0 for what cannot be cut', () => {
  for (const [name, change] of Object.entries({
    empty: { text: '' },
    'ends before the cursor': { cursor: [6, 12] },
    'ends after the cursor': { cursor: [4, 12] },
    'the row above the cursor': { cursor: [5, 13] },
    'a row of the scrollback': { baseY: 20, cursor: [5, 22] },
    'two lines': { text: 'ab\nc' },
    'the alternate screen': { type: 'alternate' },
    'a row that is not wrapped': { start: [2, 11], wrapped: [] },
    'one row of the selection is not wrapped': { start: [2, 10], wrapped: [12] },
  })) {
    assert.equal(cutLength(term({ ...oneRow, ...change })), 0, name);
  }
});

// What the screen does not tell how many characters the line editor holds.
test('cutLength is 0 where the count of characters is not certain', () => {
  const selected = (text) => cutLength(term({ ...oneRow, text }));
  for (const [name, text] of Object.entries({
    'a control character shown as ^C': 'a^Cb',
    'several spaces, as a pasted tab leaves': 'a  b',
    'a character zsh shows as <200b>': 'a<200b>b',
    'the end of such a text': '00b>x',
    'a combining mark': 'e\u0301',
    'a joiner': 'a\u200db',
    'an emoji modifier': '👍🏽',
    'joined jamo': '\u1100\u1161',
  })) {
    assert.equal(selected(text), 0, name);
  }
  for (const text of ['ls -l a b', 'a < b > c', '<div>', 'é']) assert.equal(selected(text), [...text].length, text);
});

test('cutLength is 0 with a wide emoji after the cursor, also on a wrapped row', () => {
  const rows = (map, wrapped = []) => cutLength(term({ ...oneRow, rows: map, wrapped }));
  assert.equal(rows({ 12: '$ abc 😀' }), 0);
  assert.equal(rows({ 12: '$ abc def', 13: 'g😀' }, [13]), 0);
  assert.equal(rows({ 12: '😀abc def', 13: '😀' }), 3, 'before the cursor, and on another line');
});

test('cutLength is 0 for a line that ends at the right margin, where the shell puts the cursor below', () => {
  assert.equal(cutLength(term({ text: 'abc', start: [77, 12], end: [80, 12], cursor: [0, 13], wrapped: [13] })), 0);
});

// A line that starts with + continues the one above.
const screen = (type, lines) => ({
  type,
  length: lines.length,
  getLine: (i) => (i < lines.length ? {
    isWrapped: lines[i].startsWith('+'),
    translateToString: (trim) => {
      const s = lines[i].replace(/^\+/, '');
      return trim ? s.trimEnd() : s.padEnd(20);
    },
  } : undefined),
});
const buffers = (normal, alternate, active = 'normal') => {
  const b = { normal: screen('normal', normal), alternate: screen('alternate', alternate) };
  return { ...b, active: b[active] };
};

test('logText joins wrapped lines, drops trailing empty ones and ends with one break', () => {
  assert.equal(logText(buffers(['$ cat  ', 'a long li', '+ne', '', '  indented', '', ''], ['stale'])),
    '$ cat\na long line\n\n  indented\n');
});

test('logText adds the alternate screen only while it is active', () => {
  const normal = ['$ vim', ''];
  const alternate = ['~ text', 'status', ''];
  assert.equal(logText(buffers(normal, alternate, 'alternate')), '$ vim\n\n~ text\nstatus\n');
  assert.equal(logText(buffers(normal, alternate)), '$ vim\n');
});

test('the texts are the specified ones', () => {
  const texts = {
    'ctx.copy': ['Copy', 'Копіювати'],
    'ctx.paste': ['Paste', 'Вставити'],
    'ctx.cut': ['Cut', 'Вирізати'],
    'ctx.find': ['Find', 'Знайти'],
    'ctx.findHistory': ['Search in the terminal history', 'Пошук в історії термінала'],
    'ctx.terminal': ['Terminal', 'Термінал'],
    'ctx.reset': ['Reset', 'Скинути'],
    'ctx.resetClear': ['Reset and clear', 'Скинути та очистити'],
    'ctx.saveLog': ['Save session to a log', 'Зберегти сесію в лог'],
    'log.saved': ['Log saved: {0}', 'Лог збережено: {0}'],
    'find.placeholder': ['Find in the history', 'Пошук в історії'],
    'find.next': ['Next match', 'Наступний збіг'],
    'find.prev': ['Previous match', 'Попередній збіг'],
    'find.case': ['Match case', 'Враховувати регістр'],
    'find.count': ['{0} of {1}', '{0} з {1}'],
    'find.none': ['No matches', 'Збігів немає'],
  };
  for (const [name, [en, uk]] of Object.entries(texts)) {
    assert.deepEqual([messages.en[name], messages.uk[name]], [en, uk], name);
  }
});
