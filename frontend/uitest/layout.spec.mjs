// Control keys with a non-Latin keyboard layout. WebKitGTK reports no
// Latin keyCode there, which Chrome hides, so the events are built by hand.
// The hex shell shows which bytes reach the server.
import { test, expect, id, connect, buffer, isPhone, visible } from './fixtures.mjs';

test.beforeEach(({}, info) => {
  test.skip(isPhone(info), 'hardware keyboard');
});

const hex = (text) => Buffer.from(text, 'utf8').toString('hex');

// press acts as a browser does for one key: keydown, then, if nothing
// prevented it and the key types a character, keypress and the text itself.
async function press(page, init) {
  const textarea = visible(page, 'terminal').locator('textarea');
  const typed = await textarea.evaluate((el, i) => {
    const event = (type, more = {}) => new KeyboardEvent(type, { bubbles: true, cancelable: true, ...i, ...more });
    const types = i.key.length === 1 && !i.ctrlKey && !i.altKey;
    const go = el.dispatchEvent(event('keydown'))
      && types && el.dispatchEvent(event('keypress', { charCode: i.key.charCodeAt(0), keyCode: i.key.charCodeAt(0) }));
    return go;
  }, init);
  if (typed) await page.keyboard.insertText(init.key);
  await textarea.evaluate((el, i) => el.dispatchEvent(new KeyboardEvent('keyup', { bubbles: true, ...i })), init);
}

async function session(page) {
  const n = await connect(page, 'lab/hex');
  await visible(page, 'terminal').click();
  let sent = '';
  // Everything received so far must be exactly this: a press that sent its
  // bytes twice, or none, shows.
  const received = async (bytes, what) => {
    sent += bytes;
    await expect.poll(async () => (await buffer(page, n)).replace(/\n/g, ''), { message: what, timeout: 3_000 })
      .toBe('ready' + sent);
  };
  return { received };
}

const ctrl = (key, code, more = {}) => ({ key, code, keyCode: 0, ctrlKey: true, ...more });

test('Ctrl, Alt and Ctrl+Alt letters work with a Cyrillic layout', async ({ page }) => {
  const { received } = await session(page);
  for (const [key, code, bytes] of [['с', 'KeyC', '03'], ['в', 'KeyD', '04'], ['д', 'KeyL', '0c'], ['я', 'KeyZ', '1a'],
    ['ф', 'KeyA', '01']]) {
    await press(page, ctrl(key, code));
    await received(bytes, `Ctrl+${code}`);
  }
  await press(page, { key: 'и', code: 'KeyB', keyCode: 0, altKey: true });
  await received('1b62', 'Alt+KeyB');
  await press(page, ctrl('с', 'KeyC', { altKey: true }));
  await received('1b03', 'Ctrl+Alt+KeyC');
  // an engine that does report the Latin keyCode: still once
  await press(page, ctrl('с', 'KeyC', { keyCode: 67 }));
  await received('03', 'Ctrl+KeyC with keyCode 67');
  await press(page, { key: 'и', code: 'KeyB', keyCode: 66, altKey: true });
  await received('1b62', 'Alt+KeyB with keyCode 66');
  await page.keyboard.insertText('.');
  await received(hex('.'), 'nothing late');
});

test('the control punctuation keys work with a Cyrillic layout', async ({ page }) => {
  const { received } = await session(page);
  for (const [key, code, bytes] of [['х', 'BracketLeft', '1b'], ['ґ', 'Backslash', '1c'], ['ї', 'BracketRight', '1d']]) {
    await press(page, ctrl(key, code));
    await received(bytes, `Ctrl+${code}`);
  }
  await page.keyboard.insertText('.');
  await received(hex('.'), 'nothing late');
});

test('Cyrillic typing, AltGr, Latin layouts and copy stay as they were', async ({ page }) => {
  const { received } = await session(page);
  for (const [key, code] of [['п', 'KeyG'], ['р', 'KeyH'], ['і', 'KeyS'], ['х', 'BracketLeft']]) {
    await press(page, { key, code, keyCode: 0 });
    await received(hex(key), `typing ${key}`);
  }
  await press(page, { key: 'П', code: 'KeyG', keyCode: 0, shiftKey: true });
  await received(hex('П'), 'typing with Shift');
  await page.keyboard.insertText('привіт'); // as an input method commits it
  await received(hex('привіт'), 'committed text');
  await press(page, { key: '€', code: 'KeyE', keyCode: 0, modifierAltGraph: true });
  await received(hex('€'), 'AltGr');

  // an ASCII key on another physical key (Dvorak): the layout's letter counts
  await press(page, ctrl('j', 'KeyC', { keyCode: 74 }));
  await received('0a', 'Ctrl+j on KeyC');
  await press(page, ctrl('s', 'Semicolon', { keyCode: 83 }));
  await received('13', 'Ctrl+s on Semicolon');
  await press(page, { key: 'j', code: 'KeyC', keyCode: 74, altKey: true });
  await received('1b6a', 'Alt+j on KeyC');

  await press(page, ctrl('С', 'KeyC', { shiftKey: true })); // copy
  await page.keyboard.insertText('.');
  await received(hex('.'), 'Ctrl+Shift+C sends nothing');
});

// Opened from the keyboard, the panel must stay reachable by keyboard.
test('the tunnels panel opened from the keyboard does not hand the focus to the terminal', async ({ page }) => {
  await connect(page);
  await id(page, 'btn-tunnels').focus();
  await page.keyboard.press('Enter');
  await expect(id(page, 'panel-tunnels')).toBeVisible();
  await page.waitForTimeout(300); // a negative check: a deferred focus() has run
  await expect(visible(page, 'terminal').locator('textarea')).not.toBeFocused();
});
