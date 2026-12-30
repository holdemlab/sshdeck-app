// The user's own colour schemes: the helpers behind the editor and its texts.
import test from 'node:test';
import assert from 'node:assert/strict';
import { messages } from '../src/i18n.js';
import { COLOR_KEYS, KITTY_DEFAULTS, ownSchemes, editable, nextId, copyName, blankScheme } from '../src/schemes.js';

test('editable makes an entry of the settings from a scheme', () => {
  const [own] = ownSchemes();
  assert.equal(own.colors.selection_foreground, '');
  const got = editable(own, 'user-3', 'Mine');
  assert.deepEqual(got, {
    id: 'user-3', name: 'Mine', category: 'light',
    colors: { ...own.colors, selection_foreground: own.colors.foreground },
  });
  got.colors.background = '#000000';
  assert.notEqual(own.colors.background, '#000000', 'the source keeps its colours');
  const kept = { ...own, colors: { ...own.colors, selection_foreground: '#123456' } };
  assert.equal(editable(kept, 'user-1', 'x').colors.selection_foreground, '#123456');
});

test('nextId takes the smallest free number', () => {
  const list = (...n) => n.map((i) => ({ id: `user-${i}` }));
  assert.equal(nextId([]), 'user-1');
  assert.equal(nextId(list(2, 3)), 'user-1');
  assert.equal(nextId(list(3, 1)), 'user-2');
  assert.equal(nextId(list(1, 2, 3)), 'user-4');
});

test('copyName numbers the copies and stays within 40 characters', () => {
  assert.equal(copyName('Night', [], 'copy'), 'Night (copy)');
  assert.equal(copyName('Night', ['Night', 'Night (copy)'], 'copy'), 'Night (copy 2)');
  assert.equal(copyName('Night', ['Night (copy)', 'Night (copy 2)'], 'копія'), 'Night (копія)');
  assert.equal(copyName('Night', ['Night (copy)', 'Night (copy 2)'], 'copy'), 'Night (copy 3)');

  // the name is cut, not the mark of the copy
  const long = 'x'.repeat(40);
  assert.equal(copyName(long, [], 'copy'), `${'x'.repeat(33)} (copy)`);
  assert.equal(copyName(long, [`${'x'.repeat(33)} (copy)`], 'copy'), `${'x'.repeat(31)} (copy 2)`);
  // characters are counted as the service counts them
  const wide = copyName('𝔸'.repeat(40), [], 'copy');
  assert.ok([...wide].length <= 40 && wide.isWellFormed() && wide.endsWith(' (copy)'), wide);
});

test('blankScheme is a dark scheme in the colours of kitty', () => {
  const got = blankScheme('user-2', 'New scheme');
  assert.deepEqual(got, { id: 'user-2', name: 'New scheme', category: 'dark', colors: KITTY_DEFAULTS });
  assert.deepEqual(Object.keys(got.colors), COLOR_KEYS);
  got.colors.background = '#ffffff';
  assert.equal(KITTY_DEFAULTS.background, '#000000');
});

test('the texts of the scheme editor', () => {
  for (const [key, en, uk] of [
    ['scheme.editCopy', 'Edit a copy', 'Редагувати копію'],
    ['scheme.edit', 'Edit', 'Редагувати'],
    ['scheme.new', 'New scheme', 'Створити схему'],
    ['scheme.newName', 'New scheme', 'Нова схема'],
    ['scheme.deleteTitle', 'Delete the scheme?', 'Видалити схему?'],
    ['scheme.deleteText', 'The scheme “{0}” will be removed when you save the settings.',
      'Схему «{0}» буде видалено після збереження налаштувань.'],
    ['scheme.editorTitle', 'Colour scheme', 'Кольорова схема'],
    ['scheme.category', 'Type', 'Тип'],
    ['scheme.main', 'Main colours', 'Основні кольори'],
    ['scheme.ansi', 'ANSI palette', 'Палітра ANSI'],
    ['scheme.normal', 'Normal', 'Звичайні'],
    ['scheme.bright', 'Bright', 'Яскраві'],
    ['scheme.c.background', 'Background', 'Тло'],
    ['scheme.c.foreground', 'Text', 'Текст'],
    ['scheme.c.cursor', 'Cursor', 'Курсор'],
    ['scheme.c.cursor_text_color', 'Text under the cursor', 'Текст під курсором'],
    ['scheme.c.selection_background', 'Selection background', 'Тло виділення'],
    ['scheme.c.selection_foreground', 'Selected text', 'Текст виділення'],
    ['scheme.c.url_color', 'URL colour', 'Колір URL'],
    ['look.name', 'Name', 'Назва'],
    ['look.done', 'Done', 'Готово'],
    ['look.saveCopy', 'Save as a copy', 'Зберегти як копію'],
    ['look.copy', 'copy', 'копія'],
    ['look.badColour', 'Use a colour like #1a2b3c', 'Вкажіть колір у форматі #1a2b3c'],
    ['look.badName', 'Enter a name of up to 40 characters', 'Вкажіть назву до 40 символів'],
    ['look.limit', 'No more than {0} can be kept.', 'Можна зберігати не більше {0}.'],
    ['look.pick', 'Choose the colour: {0}', 'Вибрати колір: {0}'],
  ]) {
    assert.deepEqual([messages.en[key], messages.uk[key]], [en, uk], key);
  }
});
