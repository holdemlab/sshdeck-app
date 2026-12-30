// Handing a file of the service to Android, and the texts of import and export.
import test from 'node:test';
import assert from 'node:assert/strict';
import { handToAndroid } from '../src/handoff.js';
import { messages } from '../src/i18n.js';

const FILE = { name: 'a.conf', fetch: '/backup/0123' };
const saved = (detail) => new CustomEvent('sshdeck:saved', { detail });

// A window whose save screen answers only when the test says so.
function android(onSave = () => {}) {
  const win = new EventTarget();
  win.calls = [];
  win.sshdeckAndroid = { saveDocument: (...args) => { win.calls.push(args); onSave(win); } };
  return win;
}

const state = (promise) => Promise.race([promise, new Promise((r) => setTimeout(() => r('pending'), 10))]);

test('the outcome of the save screen is the result', async () => {
  // heard even when it comes before saveDocument returns
  const win = android((w) => w.dispatchEvent(saved({ ok: false, canceled: true })));
  assert.deepEqual(await state(handToAndroid(FILE, win).result), { ok: false, canceled: true });
  assert.deepEqual(win.calls, [['a.conf', '/backup/0123']]);

  const later = android();
  const { result } = handToAndroid(FILE, later);
  assert.equal(await state(result), 'pending');
  later.dispatchEvent(saved({ ok: true, canceled: false }));
  assert.deepEqual(await state(result), { ok: true, canceled: false });
});

test('a forgotten hand-over hears nothing', async () => {
  const win = android();
  const { result, forget } = handToAndroid(FILE, win);
  forget();
  win.dispatchEvent(saved({ ok: true, canceled: false }));
  assert.equal(await state(result), 'pending');
});

test('without the Android side the file cannot be saved', async () => {
  for (const win of [new EventTarget(), Object.assign(new EventTarget(), { sshdeckAndroid: {} })]) {
    const { result, forget } = handToAndroid(FILE, win);
    await assert.rejects(result, { code: 'E_UNSUPPORTED' });
    forget();
  }
});

test('the texts of import and export', () => {
  for (const [key, en, uk] of [
    ['scheme.import', 'Import .conf…', 'Імпортувати .conf…'],
    ['scheme.export', 'Export .conf…', 'Експортувати .conf…'],
    ['scheme.notConf', 'This file has no kitty colours.', 'У цьому файлі немає кольорів kitty.'],
    ['scheme.exported', 'Saved as {0}', 'Збережено як {0}'],
  ]) {
    assert.deepEqual([messages.en[key], messages.uk[key]], [en, uk], key);
  }
});
