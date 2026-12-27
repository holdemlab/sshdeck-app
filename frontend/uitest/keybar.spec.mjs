import { test, expect, id, connect, buffer, isPhone } from './fixtures.mjs';

test.beforeEach(({}, info) => {
  test.skip(!isPhone(info), 'the key bar is for touch screens');
});

// The server prints what it receives in hex, after "ready".
async function expectSent(page, n, hex) {
  await expect.poll(async () => (await buffer(page, n)).replace(/\n/g, '')).toBe('ready' + hex);
}

test('keys send their bytes and modifiers arm and lock', async ({ page }) => {
  const n = await connect(page, 'lab/hex');
  await id(page, 'terminal').filter({ visible: true }).tap();
  let sent = '';
  const press = async (key, hex) => {
    await id(page, `key-${key}`).tap();
    sent += hex;
    await expectSent(page, n, sent);
  };
  const typed = async (text, hex) => {
    await page.keyboard.type(text); // the bar must not take the focus away
    sent += hex;
    await expectSent(page, n, sent);
  };

  await press('esc', '1b');
  await press('tab', '09');
  await press('up', '1b5b41');
  await press('left', '1b5b44');
  await press('pgup', '1b5b357e');
  await press('pipe', '7c');
  await press('tilde', '7e');

  const ctrl = id(page, 'key-ctrl');
  await expect(ctrl).toHaveAttribute('data-mod', 'off');
  await ctrl.tap();
  await expect(ctrl).toHaveAttribute('data-mod', 'armed');
  await typed('c', '03');
  await expect(ctrl).toHaveAttribute('data-mod', 'off');
  await typed('c', '63');

  await ctrl.tap();
  await ctrl.tap();
  await expect(ctrl).toHaveAttribute('data-mod', 'locked');
  await typed('ab', '0102');
  await press('right', '1b5b313b3543');
  await ctrl.tap();
  await expect(ctrl).toHaveAttribute('data-mod', 'off');

  await id(page, 'key-alt').tap();
  await typed('b', '1b62');
  await expect(id(page, 'key-alt')).toHaveAttribute('data-mod', 'off');
});

test('paste sends the clipboard and keeps an armed ctrl', async ({ page, context }) => {
  await context.grantPermissions(['clipboard-read', 'clipboard-write']);
  const n = await connect(page, 'lab/hex');
  await page.evaluate(() => navigator.clipboard.writeText('hi'));
  // Server mode has no system clipboard: answer Wails' Clipboard.Text call
  // (object 1, method 1) as a device would.
  await page.route('**/wails/runtime', (route) => {
    const body = route.request().postDataJSON();
    if (body?.object !== 1 || body?.method !== 1) return route.fallback();
    return route.fulfill({ contentType: 'application/json', body: JSON.stringify('hi') });
  });
  await id(page, 'key-ctrl').tap();
  await id(page, 'key-paste').tap();
  await expectSent(page, n, '6869');
  await expect(id(page, 'key-ctrl')).toHaveAttribute('data-mod', 'armed');
});

async function hex(page) {
  const n = await connect(page, 'lab/hex');
  await id(page, 'terminal').filter({ visible: true }).tap();
  return n;
}

test('ctrl and alt with a Ukrainian letter send what the Latin key would', async ({ page }) => {
  const n = await hex(page);
  let sent = '';
  for (const [mod, letter, bytes] of [['ctrl', 'с', '03'], ['alt', 'и', '1b62'], ['ctrl', 'ї', '1d']]) {
    await id(page, `key-${mod}`).tap();
    await page.keyboard.type(letter);
    sent += bytes;
    await expectSent(page, n, sent);
    await expect(id(page, `key-${mod}`)).toHaveAttribute('data-mod', 'off');
  }
});

test('ctrl works on a composed letter and waits through a composed word', async ({ page, context }) => {
  const n = await hex(page);
  const cdp = await context.newCDPSession(page);
  // as a soft keyboard does: a composition, then its commit
  const compose = async (text) => {
    await cdp.send('Input.imeSetComposition', { text, selectionStart: text.length, selectionEnd: text.length });
    await cdp.send('Input.insertText', { text });
  };
  const ctrl = id(page, 'key-ctrl');
  await ctrl.tap();
  await compose('с');
  await expectSent(page, n, '03');
  await expect(ctrl).toHaveAttribute('data-mod', 'off');

  await ctrl.tap();
  await compose('привіт');
  await expectSent(page, n, '03' + Buffer.from('привіт').toString('hex'));
  await expect(ctrl).toHaveAttribute('data-mod', 'armed');
});
