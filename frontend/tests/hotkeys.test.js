// The hotkey combinations, the same rules as the service has, and their texts.
import test from 'node:test';
import assert from 'node:assert/strict';
import { HOTKEY_ACTIONS, actionOf, checkCombo, comboLabel, comboOf, conflictOf } from '../src/hotkeys.js';
import { messages } from '../src/i18n.js';

const DEFAULTS = {
  copy: 'Ctrl+Shift+KeyC', paste: 'Ctrl+Shift+KeyV', fontLarger: 'Ctrl+PageUp', fontSmaller: 'Ctrl+PageDown',
  find: 'Ctrl+Shift+KeyF',
};

const fkey = (n) => `F${n}`; // a function key by its number

const key = (code, mods = '', more = {}) => ({
  code, key: code, ctrlKey: mods.includes('c'), altKey: mods.includes('a'), shiftKey: mods.includes('s'),
  metaKey: mods.includes('m'), isComposing: false, getModifierState: () => false, ...more,
});

test('the actions in the order they are shown', () => {
  assert.deepEqual(HOTKEY_ACTIONS, ['copy', 'paste', 'fontLarger', 'fontSmaller', 'find']);
});

test('comboOf writes the modifiers in one order and takes the physical key', () => {
  assert.equal(comboOf(key('KeyC', 'cs', { key: 'С' })), 'Ctrl+Shift+KeyC');
  assert.equal(comboOf(key('KeyC', 'cs', { key: 'с' })), 'Ctrl+Shift+KeyC');
  assert.equal(comboOf(key('KeyA', 'sac')), 'Ctrl+Alt+Shift+KeyA');
  assert.equal(comboOf(key('PageUp', 'c')), 'Ctrl+PageUp');
  assert.equal(comboOf(key(fkey(5))), fkey(5));
  assert.equal(comboOf(key('Enter', 'c')), 'Ctrl+Enter', 'checkCombo refuses it, not comboOf');
});

test('comboOf gives nothing for Meta, AltGraph, composing and a modifier alone', () => {
  assert.equal(comboOf(key('KeyC', 'cm')), '');
  assert.equal(comboOf(key('KeyE', 'ca', { getModifierState: (m) => m === 'AltGraph' })), '');
  assert.equal(comboOf(key('KeyC', 'c', { isComposing: true })), '');
  for (const code of ['ControlLeft', 'ControlRight', 'ShiftLeft', 'ShiftRight', 'AltLeft', 'AltRight', 'MetaLeft',
    'MetaRight']) {
    assert.equal(comboOf(key(code, 'c')), '', code);
  }
});

test('checkCombo', () => {
  for (const combo of [...Object.values(DEFAULTS), 'Alt+KeyL', fkey(1), `Shift+${fkey(24)}`, 'Ctrl+Digit0', 'Alt+ArrowLeft',
    'Ctrl+NumpadSubtract', 'Ctrl+Backquote']) {
    assert.equal(checkCombo(combo), '', combo);
  }
  for (const combo of ['Ctrl+Enter', 'Ctrl+Tab', 'Ctrl+Escape', 'Ctrl+Space', 'Ctrl+Backspace', `Ctrl+${fkey(25)}`,
    'Ctrl+CapsLock', 'Ctrl+MediaPlayPause']) {
    assert.equal(checkCombo(combo), 'unsupportedKey', combo);
  }
  for (const combo of ['KeyA', 'Shift+KeyA', 'PageUp', 'Shift+Insert']) {
    assert.equal(checkCombo(combo), 'needModifier', combo);
  }
});

test('conflictOf names the other action, never the one asked about', () => {
  assert.equal(conflictOf(DEFAULTS, 'fontLarger', 'Ctrl+Shift+KeyC'), 'copy');
  assert.equal(conflictOf(DEFAULTS, 'copy', 'Ctrl+Shift+KeyC'), '');
  assert.equal(conflictOf(DEFAULTS, 'copy', 'Alt+KeyL'), '');
});

test('actionOf', () => {
  assert.equal(actionOf(DEFAULTS, key('KeyC', 'cs', { key: 'с' })), 'copy');
  assert.equal(actionOf(DEFAULTS, key('KeyV', 'cs')), 'paste');
  assert.equal(actionOf(DEFAULTS, key('PageUp', 'c')), 'fontLarger');
  assert.equal(actionOf(DEFAULTS, key('PageDown', 'c')), 'fontSmaller');
  assert.equal(actionOf(DEFAULTS, key('KeyF', 'cs', { key: 'а' })), 'find');
  for (const e of [key('KeyC', 'c'), key('KeyC', 'csa'), key('PageUp'), key('PageUp', 'cm'), key('ControlLeft', 'c'),
    key('KeyC', 'cs', { isComposing: true }), key('KeyC', 'cs', { getModifierState: (m) => m === 'AltGraph' })]) {
    assert.equal(actionOf(DEFAULTS, e), null, `${e.code} ${comboOf(e)}`);
  }
  assert.equal(actionOf({ ...DEFAULTS, fontLarger: 'Alt+KeyL' }, key('PageUp', 'c')), null);
  // an unbound action matches no key, not even one that is no combination
  const unbound = { ...DEFAULTS, copy: '' };
  assert.equal(actionOf(unbound, key('KeyC', 'cs')), null);
  assert.equal(actionOf(unbound, key('ControlLeft', 'c')), null);
});

test('comboLabel', () => {
  for (const [combo, label] of [['Ctrl+Shift+KeyC', 'Ctrl+Shift+C'], ['Ctrl+PageUp', 'Ctrl+PgUp'],
    ['Ctrl+PageDown', 'Ctrl+PgDn'], ['Alt+Digit1', 'Alt+1'], [fkey(5), fkey(5)]]) {
    assert.equal(comboLabel(combo), label);
  }
});

test('the texts are the specified ones', () => {
  const texts = {
    'settings.hotkeys': ['Hotkeys', 'Гарячі клавіші'],
    'settings.wheelZoom': ['Ctrl + mouse wheel changes the terminal font size',
      'Ctrl + колесо миші змінює розмір шрифту термінала'],
    'hotkeys.hint': ['Hotkeys work while a terminal has the keyboard.', 'Гарячі клавіші діють, коли клавіатура в терміналі.'],
    'hotkeys.copy': ['Copy the selection', 'Копіювати виділене'],
    'hotkeys.paste': ['Paste', 'Вставити'],
    'hotkeys.fontLarger': ['Larger terminal font', 'Збільшити шрифт термінала'],
    'hotkeys.fontSmaller': ['Smaller terminal font', 'Зменшити шрифт термінала'],
    'hotkeys.find': ['Search in the terminal history', 'Пошук в історії термінала'],
    'hotkeys.press': ['Press the new keys…', 'Натисніть нову комбінацію…'],
    'hotkeys.change': ['Change the hotkey for “{0}”, now {1}', 'Змінити гарячу клавішу для «{0}», зараз {1}'],
    'hotkeys.reset': ['Restore default settings', 'Повернути до типових налаштувань'],
    'hotkeys.needModifier': ['Use Ctrl or Alt with the key. Function keys work alone.',
      'Додайте Ctrl або Alt. Функціональні клавіші можна без них.'],
    'hotkeys.unsupportedKey': ['This key cannot be used in a hotkey.', 'Цю клавішу не можна використати в гарячій клавіші.'],
    'hotkeys.conflict': ['{0} is already used for “{1}”.', '{0} уже призначено для дії «{1}».'],
  };
  for (const [name, [en, uk]] of Object.entries(texts)) {
    assert.deepEqual([messages.en[name], messages.uk[name]], [en, uk], name);
  }
});
