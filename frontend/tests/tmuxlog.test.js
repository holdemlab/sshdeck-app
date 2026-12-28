// The log of a full-screen tmux: the history takes the place of its screen.
import test from 'node:test';
import assert from 'node:assert/strict';
import { logText } from '../src/termtext.js';
import { messages } from '../src/i18n.js';

const screen = (lines) => ({
  length: lines.length,
  getLine: (i) => ({ isWrapped: false, translateToString: () => lines[i] }),
});
const buffers = (active) => {
  const b = { normal: screen(['$ tmux', '']), alternate: screen(['screen of tmux', '[0] status']) };
  return { ...b, active: { type: active } };
};

test('a history takes the place of the alternate screen', () => {
  for (const history of ['one\n\ntwo', 'one\n\ntwo\n']) {
    assert.equal(logText(buffers('alternate'), history), '$ tmux\n\none\n\ntwo\n');
  }
});

test('without a history the log is as before', () => {
  for (const history of ['', undefined]) {
    assert.equal(logText(buffers('alternate'), history), '$ tmux\n\nscreen of tmux\n[0] status\n');
  }
});

test('outside the alternate screen there is no history', () => {
  assert.equal(logText(buffers('normal'), 'one'), '$ tmux\n');
});

test('the messages of a saved log', () => {
  const texts = {
    'log.saved': ['Log saved: {0}', 'Лог збережено: {0}'],
    'log.savedTmux': ['Log saved: {0}, with the history of tmux', 'Лог збережено: {0}, разом з історією tmux'],
    'log.savedScreen': ['Log saved: {0}. Of the full-screen program only the visible part was saved.',
      'Лог збережено: {0}. З повноекранної програми збережено лише видиму частину.'],
  };
  for (const [name, [en, uk]] of Object.entries(texts)) {
    assert.equal(messages.en[name], en, name);
    assert.equal(messages.uk[name], uk, name);
  }
});
