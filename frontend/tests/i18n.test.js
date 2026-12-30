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
    'settings.appearance': ['Appearance', 'Зовнішній вигляд'],
    'settings.theme': ['Interface theme preset', 'Пресет теми інтерфейсу'],
    'appearance.theme': ['App theme', 'Тема застосунку'],
    'appearance.themeHint': ['Sets the colours of the sshdeck interface, apart from the palette of the terminal.', 'Керує кольорами інтерфейсу sshdeck незалежно від палітри термінала.'],
    'appearance.themeNote': ['The preset {0} applies only to the windows and panels of sshdeck.', 'Пресет {0} застосовується лише до вікон і панелей sshdeck.'],
    'appearance.scheme': ['Terminal colour scheme', 'Кольорова схема термінала'],
    'appearance.schemeHint': ['A separate collection of presets based on kitten themes, with a live preview of the ANSI palette.', 'Окрема колекція пресетів на основі kitten themes із живим переглядом ANSI-палітри.'],
    'scheme.filter': ['Filter', 'Фільтр'],
    'scheme.filterAll': ['All', 'Усі'],
    'scheme.filterDark': ['Dark', 'Темні'],
    'scheme.filterLight': ['Light', 'Світлі'],
    'scheme.filterRecent': ['Recent', 'Нещодавні'],
    'scheme.filterCustom': ['Custom', 'Користувацькі'],
    'scheme.search': ['Search {0} schemes…', 'Пошук серед {0} схем…'],
    'scheme.list': ['Colour schemes', 'Кольорові схеми'],
    'scheme.auto': ['Automatic (follows the system)', 'Автоматично (як у системі)'],
    'scheme.none': ['No schemes found', 'Схем не знайдено'],
    'scheme.preview': ['Preview of the scheme {0}', 'Перегляд схеми {0}'],
    'scheme.loadFailed': ['Could not load the colour schemes; the automatic one is used.', 'Не вдалося завантажити кольорові схеми; використано автоматичну.'],
    'look.light': ['Light', 'Світла'],
    'look.dark': ['Dark', 'Темна'],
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
    'update.closeWindow': ['Open Settings, About to check for updates.',
      'Щоб перевірити оновлення, відкрийте «Налаштування», «Про програму».'],
    'update.fromTray': ['Version v{0} is available. See Settings, About.',
      'Доступна версія v{0}. Дивіться «Налаштування», «Про програму».'],
    'ctx.findFiles': ['Search in the file system', 'Пошук у файловій системі'],
    'files.open': ['Open in the editor', 'Відкрити в редакторі'],
    'edit.parentText': ['“{0}” has files open in an editor. They will be closed, and changes that are not saved will be lost.',
      'У сесії «{0}» є файли, відкриті в редакторі. Їх буде закрито, а незбережені зміни втрачено.'],
    'edit.closeText': ['The editor of “{0}” is still open. Changes that are not saved will be lost.',
      'Редактор «{0}» ще відкритий. Незбережені зміни буде втрачено.'],
    'settings.editor': ['Editor for found files', 'Редактор для знайдених файлів'],
    'settings.editorHint': ['Empty: VISUAL or EDITOR of the machine, then nano or vi',
      'Порожньо: VISUAL або EDITOR тієї машини, далі nano чи vi'],
    'files.title': ['Find file', 'Знайти файл'],
    'files.dir': ['Start at', 'Почати з'],
    'files.dirHint': ['A full path, or ~ for the home folder', 'Повний шлях або ~ для домашньої теки'],
    'files.ignore': ['Ignore folders', 'Ігнорувати теки'],
    'files.ignoreList': ['Folders to ignore', 'Теки, які ігнорувати'],
    'files.ignoreHint': ['Folder names or full paths, separated by a colon', 'Назви тек або повні шляхи, розділені двокрапкою'],
    'files.nameGroup': ['Name', 'Назва'],
    'files.contentGroup': ['Content', 'Вміст'],
    'files.name': ['File name', 'Назва файлу'],
    'files.content': ['File content', 'Вміст файлу'],
    'files.recursive': ['Search in subfolders', 'Шукати в підтеках'],
    'files.followLinks': ['Follow symbolic links', 'Переходити за символічними посиланнями'],
    'files.pattern': ['Shell pattern (*, ?)', 'Шаблон оболонки (*, ?)'],
    'files.case': ['Match case', 'Враховувати регістр'],
    'files.skipHidden': ['Skip hidden', 'Пропускати приховані'],
    'files.words': ['Whole words', 'Цілі слова'],
    'files.regex': ['Regular expression', 'Регулярний вираз'],
    'files.firstHit': ['First match only', 'Лише перший збіг'],
    'files.charsets': ['All encodings', 'Усі кодування'],
    'files.search': ['Find', 'Знайти'],
    'files.stop': ['Stop', 'Зупинити'],
    'files.searching': ['Searching…', 'Пошук…'],
    'files.found': ['Found: {0}', 'Знайдено: {0}'],
    'files.none': ['Nothing found', 'Нічого не знайдено'],
    'files.truncated': ['Showing the first {0}. Narrow the search to see the rest.', 'Показано перші {0}. Уточніть пошук, щоб побачити решту.'],
    'files.timedOut': ['Stopped after {0} seconds; the list may be incomplete.', 'Зупинено через {0} с; список може бути неповним.'],
    'files.partial': ['Some folders or files could not be read.', 'Деякі теки або файли прочитати не вдалося.'],
    'files.pick': ['Choose a folder', 'Вибрати теку'],
    'files.up': ['Up one level', 'На рівень вище'],
    'files.choose': ['Choose this folder', 'Вибрати цю теку'],
    'files.noFolders': ['No folders here', 'Тут немає тек'],
    'files.foldersTruncated': ['Showing the first {0} folders.', 'Показано перші {0} тек.'],
  };
  for (const [key, [en, uk]] of Object.entries(table)) {
    assert.equal(messages.en[key], en);
    assert.equal(messages.uk[key], uk);
  }
  assert.ok(!('settings.look' in messages.en), 'settings.look is no longer used');
  assert.ok(!('files.nameHint' in messages.en), 'files.nameHint is no longer used');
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

test('the strings of the app themes', () => {
  for (const [key, en, uk] of [
    ['theme.customize', 'Customise the theme', 'Налаштувати тему'],
    ['theme.reset', 'Reset to {0}', 'Скинути до {0}'],
    ['theme.base', 'Based on {0}', 'На основі {0}'],
    ['theme.deleteTitle', 'Delete the theme?', 'Видалити тему?'],
    ['theme.deleteText', 'The theme “{0}” will be removed when you save the settings.',
      'Тему «{0}» буде видалено після збереження налаштувань.'],
    ['theme.t.bgPrimary', 'Window background', 'Основне тло вікна'],
    ['theme.t.bgSecondary', 'Sidebar and tab background', 'Тло бічної панелі та вкладок'],
    ['theme.t.surface', 'Fields and cards', 'Тло полів і карток'],
    ['theme.t.textPrimary', 'Text', 'Основний текст'],
    ['theme.t.textMuted', 'Secondary text', 'Вторинний текст'],
    ['theme.t.accent', 'Accent', 'Акцентний колір'],
    ['theme.t.border', 'Borders and dividers', 'Рамки та розділювачі'],
    ['theme.t.success', 'Success', 'Успіх'],
    ['theme.t.warning', 'Warning', 'Попередження'],
    ['theme.t.error', 'Error', 'Помилка'],
  ]) {
    assert.deepEqual([messages.en[key], messages.uk[key]], [en, uk], key);
  }
});

test('the strings of key names and of keys used in place', () => {
  for (const [key, en, uk] of [
    ['keys.labelHint', 'Shown in the lists of keys, for example prod, stage or dev. The file is not renamed.',
      'Показується у списках ключів, наприклад prod, stage чи dev. Файл не перейменовується.'],
    ['keys.fileOf', 'File: {0}', 'Файл: {0}'],
    ['keys.copyIn', 'Copy into sshdeck', 'Скопіювати до sshdeck'],
    ['keys.copyInHint', 'Without a copy the key is used where it lies. A copy stays when the original is removed.',
      'Без копії ключ використовується там, де лежить. Копія лишається, якщо оригінал видалити.'],
    ['keys.add', 'Add key', 'Додати ключ'],
    ['keys.rename', 'Rename', 'Перейменувати'],
    ['keys.missing', 'file unavailable', 'файл недоступний'],
    ['keys.missingOption', '{0} (file unavailable)', '{0} (файл недоступний)'],
    ['keys.known', '“{0}” is already in Keys', 'Ключ «{0}» уже є в «Ключах»'],
    ['keys.remove', 'Remove from the list', 'Прибрати зі списку'],
    ['keys.removeTitle', 'Remove the key from the list?', 'Прибрати ключ зі списку?'],
    ['keys.removeText',
      '“{0}” will be taken off the list and no longer offered to every server. Its file stays where it is and is not changed; sessions that name it keep using it.',
      'Ключ «{0}» буде прибрано зі списку, і він більше не пропонуватиметься всім серверам. Його файл лишиться на місці без змін; сесії, де його вказано, і далі ним користуватимуться.'],
    ['err.keyLabel', 'Use 1 to 64 characters, without line breaks or other control characters',
      'Від 1 до 64 символів, без розривів рядка та інших керівних символів'],
    ['err.keyNameTaken', 'Another key already has this name', 'Таку назву вже має інший ключ'],
    ['err.keyWaiting', 'Add the key or cancel it first', 'Спершу додайте ключ або скасуйте'],
    ['err.keyFile', 'This file is not a private key that can be used', 'Цей файл не є приватним ключем, яким можна скористатися'],
    ['form.identityOther', 'Other path…', 'Інший шлях…'],
    ['form.identityPath', 'Path to the private key', 'Шлях до приватного ключа'],
    ['form.keyKnown', '“{0}” is already in Keys and is chosen for this session',
      'Ключ «{0}» уже є в «Ключах», його вибрано для цієї сесії'],
  ]) {
    assert.deepEqual([messages.en[key], messages.uk[key]], [en, uk], key);
  }
});

test('the strings of keys in a backup and of the folder they are unpacked into', () => {
  for (const [key, en, uk] of [
    ['backup.keys', 'Include private keys', 'Додати приватні ключі'],
    ['backup.keysHint',
      'The keys kept in sshdeck and the key files from your folders that sessions and settings use. Without them these keys must be added again on the other device.',
      'Ключі, які зберігає sshdeck, і файли ключів із ваших тек, якими користуються сесії та налаштування. Без них на іншому пристрої ці ключі доведеться додати заново.'],
    ['backup.external', 'Key files that are not in the backup: {0}', 'Файли ключів, які не потрапили до копії: {0}'],
    ['backup.keysWhere', 'Where to put the keys', 'Куди покласти ключі'],
    ['backup.keysInApp', 'Keep in sshdeck', 'Залишити в sshdeck'],
    ['backup.keysInAppHint', 'The keys go into the app\u2019s own folder. A key this device already has is used where it is.', 'Ключі потраплять до власної теки застосунку. Ключ, який на цьому пристрої вже є, використовуватиметься там, де лежить.'],
    ['backup.keysInFolder', 'Unpack into a folder', 'Розпакувати до теки'],
    ['backup.keysInFolderHint', 'The keys are used from that folder. Files that are already there are not overwritten.',
      'Ключі використовуватимуться з цієї теки. Файли, які там уже є, не перезаписуються.'],
    ['backup.chooseFolder', 'Choose a folder…', 'Вибрати теку…'],
    ['backup.folder', 'Folder: {0}', 'Тека: {0}'],
    ['backup.folderRequired', 'Choose a folder for the keys', 'Виберіть теку для ключів'],
    ['backup.folderInvalid', 'Choose an existing folder outside the app\u2019s own', 'Виберіть наявну теку поза власною текою застосунку'],
    ['backup.keysTo', 'The keys are in {0}', 'Ключі лежать у {0}'],
  ]) {
    // either apostrophe
    assert.deepEqual([messages.en[key], messages.uk[key]].map((s) => s?.replaceAll('\u2019', "'")),
      [en, uk].map((s) => s.replaceAll('\u2019', "'")), key);
  }
});
