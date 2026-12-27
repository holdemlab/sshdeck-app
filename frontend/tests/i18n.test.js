import test from 'node:test';
import assert from 'node:assert/strict';
import { readdirSync, readFileSync } from 'node:fs';
import { messages, translate, resolveLanguage } from '../src/i18n.js';

const placeholders = (s) => [...new Set(s.match(/\{\d+\}/g) ?? [])].sort();

test('both tables have the same keys and placeholders', () => {
  assert.deepEqual(Object.keys(messages.uk).sort(), Object.keys(messages.en).sort());
  for (const [key, en] of Object.entries(messages.en)) {
    for (const v of [en, messages.uk[key]]) assert.ok(typeof v === 'string' && v !== '', key);
    assert.deepEqual(placeholders(messages.uk[key]), placeholders(en), key);
  }
});

test('fixed strings', () => {
  const table = {
    'common.save': ['Save', 'Зберегти'], 'common.cancel': ['Cancel', 'Скасувати'],
    'prompt.trust': ['Trust and connect', 'Довірити і підключитися'], 'state.connecting': ['Connecting…', 'Підключення…'],
    'state.connected': ['Connected', 'Підключено'], 'state.closed': ['Disconnected', 'Відключено'],
    'action.reconnect': ['Reconnect', 'Перепідключити'],
    'backup.jumpFromDevice': ['These sessions had no jump host in the file and now go through the one set on this device: {0}',
      'У файлі ці сесії не мали проміжного хоста, а тут підключаються через той, що заданий на цьому пристрої: {0}'],
    'settings.general': ['General', 'Загальне'],
    'settings.connection': ['Connection', 'З’єднання'],
    'settings.security': ['Security', 'Безпека'],
    'settings.knownHosts': ['Known hosts', 'Відомі хости'],
    'settings.sections': ['Settings sections', 'Розділи налаштувань'],
    'settings.font': ['Terminal font', 'Шрифт термінала'],
    'settings.fontDefault': ['Default (monospace)', 'Типовий (моноширинний)'],
    'settings.fontMissing': ['{0} (not installed here)', '{0} (не встановлено тут)'],
    'settings.fontNone': ['Only the built-in fonts are available on this device.',
      'На цьому пристрої доступні лише вбудовані шрифти.'],
    'settings.fontFailed': ['Could not load the font {0}; the default one is used.',
      'Не вдалося завантажити шрифт {0}; використано типовий.'],
    'settings.unsavedTitle': ['Unsaved changes', 'Незбережені зміни'],
    'settings.unsavedText': ['The changes in the settings are not saved and will be lost.',
      'Зміни в налаштуваннях не збережено, їх буде втрачено.'],
    'settings.discard': ['Discard', 'Відкинути'],
    'settings.about': ['About', 'Про програму'],
    'about.developer': ['Developer', 'Розробник'],
    'about.version': ['Version', 'Версія'],
    'about.source': ['GitHub', 'GitHub'],
    'about.open': ['Open in the browser', 'Відкрити в браузері'],
    'guide.open': ['User guide', 'Інструкція'],
    'update.check': ['Check for updates', 'Перевірити оновлення'],
    'update.checking': ['Checking…', 'Перевірка…'],
    'update.latest': ['This is the latest version.', 'Це найновіша версія.'],
    'update.available': ['Version v{0} is available.', 'Доступна версія v{0}.'],
    'update.manual': ['This copy cannot update itself. Download the new version from the release page.',
      'Ця копія не може оновити себе. Завантажте нову версію зі сторінки випуску.'],
    'update.open': ['Open the release page', 'Відкрити сторінку випуску'],
    'update.install': ['Install and restart', 'Встановити й перезапустити'],
    'update.confirmTitle': ['Install the update?', 'Встановити оновлення?'],
    'update.confirmText': ['sshdeck will download v{0}, close every session and tunnel, and restart.',
      'sshdeck завантажить v{0}, закриє всі сесії й тунелі та перезапуститься.'],
    'update.confirmTextPackage': [
      'sshdeck will download v{0} and install it with the system\'s package manager, which asks for an administrator\'s password. Then every session and tunnel is closed and sshdeck restarts.',
      'sshdeck завантажить v{0} і встановить її системним менеджером пакетів, який запитає пароль адміністратора. Після цього всі сесії й тунелі буде закрито, а sshdeck перезапуститься.'],
    'update.installing': ['Downloading and installing…', 'Завантаження і встановлення…'],
    'update.restarting': ['Restarting…', 'Перезапуск…'],
  };
  for (const [key, [en, uk]] of Object.entries(table)) {
    assert.equal(messages.en[key], en);
    assert.equal(messages.uk[key], uk);
  }
  assert.ok(!('settings.look' in messages.en), 'settings.look is no longer used');
});

test('every key used in the sources exists', () => {
  const src = new URL('../src/', import.meta.url);
  let used = 0;
  for (const file of readdirSync(src, { recursive: true }).filter((f) => f.endsWith('.js'))) {
    const text = readFileSync(new URL(file, src), 'utf8');
    for (const [, key] of text.matchAll(/(?<![\w$.])t\(\s*'([^']+)'/g)) {
      used++;
      assert.ok(key in messages.en, `${file}: unknown key ${key}`);
    }
  }
  assert.ok(used > 10, `only ${used} uses of t('…') found`);
  for (const key of ['err.nameRequired', 'err.nameSlash', 'err.hostRequired', 'err.port', 'err.keyName']) {
    assert.ok(key in messages.en, key);
  }
});

test('translate', () => {
  messages.en['test.only'] = '{0} and {1} and {0}';
  try {
    assert.equal(translate('en', 'test.only', 'a', 2), 'a and 2 and a');
    assert.equal(translate('uk', 'test.only', 'a', 'b'), 'a and b and a', 'falls back to en');
  } finally {
    delete messages.en['test.only'];
  }
  assert.equal(translate('uk', 'common.save'), 'Зберегти');
  assert.equal(translate('en', 'no.such.key'), 'no.such.key');
});

test('resolveLanguage follows the Go rule', () => {
  for (const [setting, locale, want] of [['auto', 'uk-UA', 'uk'], ['auto', 'UK', 'uk'], ['auto', 'en-GB', 'en'],
    ['auto', '', 'en'], ['en', 'uk', 'en'], ['uk', 'en', 'uk']]) {
    assert.equal(resolveLanguage(setting, locale), want, `${setting} ${locale}`);
  }
});
