// Pasting an empty clipboard says so and sends nothing.
import { test, expect, id, connect, joined, visible, write, isPhone } from './fixtures.mjs';

// What the web view's own clipboard does when Wails has answered "".
const WEB_VIEW = {
  refuses: () => { navigator.clipboard.readText = () => Promise.reject(new DOMException('no', 'NotAllowedError')); },
  'is empty too': () => { navigator.clipboard.readText = () => Promise.resolve(''); },
};

// Server mode has no system clipboard: answer Wails' Clipboard.Text call
// (object 1, method 1) as a device with an empty one would.
const emptyClipboard = (page) => page.route('**/wails/runtime', (route) => {
  const body = route.request().postDataJSON();
  if (body?.object !== 1 || body?.method !== 1) return route.fallback();
  return route.fulfill({ contentType: 'application/json', body: JSON.stringify('') });
});

async function saysEmpty(page) {
  await expect(id(page, 'toast')).toHaveText('There is no text in the clipboard');
  await expect(id(page, 'toast')).toHaveAttribute('data-kind', 'info');
  await id(page, 'toast-close').click();
  await expect(id(page, 'toast')).toHaveCount(0);
}

for (const [how, stub] of Object.entries(WEB_VIEW)) {
  test(`the web view ${how}: every paste says the clipboard is empty`, async ({ page }, info) => {
    const n = await connect(page, 'lab/hex');
    await page.evaluate(stub);
    await emptyClipboard(page);
    if (isPhone(info)) {
      await id(page, 'key-paste').tap();
      await saysEmpty(page);
      await id(page, 'key-esc').tap();
      await expect.poll(() => joined(page, n)).toBe('ready1b');
      return;
    }
    // a program that takes bracketed paste must not even get the brackets
    await write(page, n, '\x0e');
    await expect.poll(() => joined(page, n)).toContain('fullscreen');
    await page.keyboard.down('Shift'); // the program has the mouse
    await visible(page, 'terminal').locator('.xterm-screen').click({ button: 'right', position: { x: 200, y: 100 } });
    await page.keyboard.up('Shift');
    await id(page, 'ctx-paste').click();
    await saysEmpty(page);
    await visible(page, 'terminal').locator('textarea').focus();
    await page.keyboard.press('Control+Shift+V');
    await saysEmpty(page);
    await visible(page, 'terminal').locator('textarea').focus();
    await page.keyboard.type('.');
    await expect.poll(() => joined(page, n)).toMatch(/fullscreen2e$/);
  });
}
