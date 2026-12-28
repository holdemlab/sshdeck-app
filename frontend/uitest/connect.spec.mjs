import { test, expect, id, open, sidebar, row, tabs, activeTab, prompt, overlay, connect, expectConnected, expectBuffer,
  type, trustHost, typePassword, confirm, rowAction, sessionAction, sessionId, expectNoFindEntry } from './fixtures.mjs';

test('connects through the host key and password dialogs, types, and opens a second tab', async ({ page }) => {
  const first = await connect(page);
  await expect(id(page, 'welcome')).toHaveCount(0);
  await type(page, 'hello\r');
  await expectBuffer(page, first, 'you said: hello');

  // a click on the row goes back to the existing tab
  await open(page, 'lab/echo');
  await expect(tabs(page)).toHaveCount(1);

  // known host, remembered password: no dialog
  await rowAction(page, row(page, 'lab/echo'), 'act-connect-new');
  await expect(tabs(page)).toHaveCount(2);
  const second = await expectConnected(page);
  expect(second).not.toBe(first);
  await expectBuffer(page, second, 'welcome');
  await expect(prompt(page)).toHaveCount(0);
  await type(page, 'two\r');
  await expectBuffer(page, second, 'you said: two');

  await page.locator(`[data-testid="tab"][data-id="${first}"]`).click();
  await expect(activeTab(page)).toHaveAttribute('data-id', String(first));
  await type(page, 'one\r');
  await expectBuffer(page, first, 'you said: one');
});

test('a wrong password asks again and cancel ends the attempt', async ({ page }) => {
  await open(page, 'lab/echo');
  await trustHost(page);
  await typePassword(page, 'wrong');
  await typePassword(page, 'wrong again');
  await expect(id(page, 'prompt-input')).toHaveValue('');
  await id(page, 'prompt-cancel').click();
  await expect(overlay(page)).toHaveAttribute('data-state', 'closed');
  await expect(activeTab(page)).toHaveAttribute('data-state', 'closed');
  await expect(prompt(page)).toHaveCount(0);
});

test('a clean exit can be reconnected', async ({ page }) => {
  const n = await connect(page);
  await type(page, 'exit\r');
  await expect(overlay(page)).toHaveAttribute('data-state', 'closed');
  await expect(overlay(page)).toContainText('Disconnected');
  await id(page, 'btn-reconnect').filter({ visible: true }).click();
  expect(await expectConnected(page)).toBe(n);
  await type(page, 'again\r');
  await expectBuffer(page, n, 'you said: again');
});

test('a closed port ends in an error with a reason', async ({ page }) => {
  await open(page, 'lab/dead');
  await expect(overlay(page)).toHaveAttribute('data-state', 'error');
  await expect(activeTab(page)).toHaveAttribute('data-state', 'error');
  await expect(id(page, 'overlay-reason').filter({ visible: true })).toContainText('refused');
  await expect(id(page, 'btn-reconnect').filter({ visible: true })).toBeVisible();
  // a closed tab closes without a question
  await id(page, 'tab-close').click();
  await expect(tabs(page)).toHaveCount(0);
  await expect(id(page, 'welcome')).toBeVisible();
});

test('a connection attempt can be canceled', async ({ page }) => {
  await open(page, 'lab/silent');
  await expect(overlay(page)).toHaveAttribute('data-state', 'connecting');
  await expect(overlay(page)).toContainText('Connecting…');
  await expect(overlay(page)).toContainText('demo@127.0.0.1');
  await id(page, 'btn-cancel-connect').filter({ visible: true }).click();
  await expect(overlay(page)).toHaveAttribute('data-state', 'closed');
});

test('closing a live tab asks first', async ({ page }) => {
  await connect(page);
  await id(page, 'tab-close').click();
  await id(page, 'confirm-cancel').click();
  await expect(tabs(page)).toHaveCount(1);
  await id(page, 'tab-close').click();
  await confirm(page);
  await expect(tabs(page)).toHaveCount(0);
  await expect.poll(async () => (await page.evaluate(() => window.sshdeckDebug.api.sessions())).length).toBe(0);
});

test('disconnect keeps the tab', async ({ page }, info) => {
  await connect(page);
  await sessionAction(page, info, 'btn-disconnect');
  await expect(overlay(page)).toHaveAttribute('data-state', 'closed');
  await expect(tabs(page)).toHaveCount(1);
  await expectNoFindEntry(page, info); // there is nothing to search on
});

test('a local shell runs', async ({ page }) => {
  await id(page, 'welcome-local').click();
  const n = await sessionId(page);
  await expectConnected(page);
  await type(page, 'echo mark-$((6*7))\r');
  await expectBuffer(page, n, 'mark-42');
  await sidebar(page);
  await id(page, 'btn-add').click();
  await expect(id(page, 'menu-local')).toBeVisible();
});
