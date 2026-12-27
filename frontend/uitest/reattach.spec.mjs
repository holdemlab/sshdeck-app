import { test, expect, id, open, tabs, activeTab, prompt, connect, expectConnected, expectBuffer, type, trustHost,
  typePassword, sessionId } from './fixtures.mjs';

test('a reloaded page finds the live session with its output', async ({ page }) => {
  const n = await connect(page);
  await type(page, 'before-reload\r');
  await expectBuffer(page, n, 'you said: before-reload');

  await page.reload();
  await expect(tabs(page)).toHaveCount(1);
  expect(await expectConnected(page)).toBe(n);
  // In server mode the first replay can be lost before the event socket opens;
  // the second 3 s poll repairs it, about 7 s in.
  await expectBuffer(page, n, 'you said: before-reload', { timeout: 15_000 });
  await expectBuffer(page, n, 'welcome');
  await expect(prompt(page)).toHaveCount(0);
  await type(page, 'after-reload\r');
  await expectBuffer(page, n, 'you said: after-reload');
  const text = await page.evaluate((i) => window.sshdeckDebug.bufferText(i), n);
  expect(text.split('you said: before-reload').length).toBe(2); // once, not twice
});

test('a pending question survives a reload', async ({ page }) => {
  await open(page, 'lab/echo');
  await trustHost(page);
  await expect(prompt(page)).toHaveAttribute('data-kind', 'secret');
  await page.reload();
  await typePassword(page);
  await expectConnected(page);
});

test('a detached page repairs itself and gets the output', async ({ page }) => {
  const n = await connect(page);
  await page.evaluate(() => window.sshdeckDebug.api.detachAll());
  await page.evaluate((i) => window.sshdeckDebug.api.write(i, 'while-detached\r'), n);
  await expectBuffer(page, n, 'you said: while-detached', { timeout: 5_000 });
  await expect(activeTab(page)).toHaveAttribute('data-state', 'connected');
  const text = await page.evaluate((i) => window.sshdeckDebug.bufferText(i), n);
  expect(text.split('you said: while-detached').length).toBe(2);
});

test('returning to the page reattaches without duplicates', async ({ page }) => {
  const n = await connect(page);
  await type(page, 'once\r');
  await expectBuffer(page, n, 'you said: once');
  await page.evaluate(() => window.dispatchEvent(new PageTransitionEvent('pageshow', { persisted: true })));
  await type(page, 'twice\r');
  await expectBuffer(page, n, 'you said: twice');
  const text = await page.evaluate((i) => window.sshdeckDebug.bufferText(i), n);
  expect(text.split('you said: once').length).toBe(2);
  expect(await sessionId(page)).toBe(n);
  await expect(id(page, 'overlay').filter({ visible: true })).toHaveCount(0);
});
