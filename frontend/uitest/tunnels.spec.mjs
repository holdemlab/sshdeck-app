import { test, expect, id, open, row, tabs, connect, rowAction, trustHost, typePassword, confirm, freePort,
  sessionAction, expectNoFindEntry } from './fixtures.mjs';

const rows = (page) => id(page, 'tunnel-row');

test('adds, toggles and removes a tunnel', async ({ page }, info) => {
  await connect(page);
  await sessionAction(page, info, 'btn-tunnels');
  await expect(id(page, 'panel-tunnels')).toBeVisible();
  await id(page, 'f-tunnel').fill(`L ${await freePort()}:127.0.0.1:1`);
  await id(page, 'tunnel-add').click();
  await expect(rows(page)).toHaveCount(1);
  await expect(rows(page)).toHaveAttribute('data-state', 'listening');
  await id(page, 'tunnel-toggle').click();
  await expect(rows(page)).toHaveAttribute('data-state', 'off');
  await id(page, 'tunnel-toggle').click();
  await expect(rows(page)).toHaveAttribute('data-state', 'listening');
  await id(page, 'tunnel-remove').click();
  await expect(rows(page)).toHaveCount(0);
});

test('a public tunnel needs a confirmation', async ({ page }, info) => {
  await connect(page);
  await sessionAction(page, info, 'btn-tunnels');
  await id(page, 'f-tunnel').fill('D 192.0.2.1:1081'); // a test address: binding fails
  await id(page, 'tunnel-add').click();
  await expect(id(page, 'confirm-text')).toContainText('192.0.2.1');
  await id(page, 'confirm-cancel').click();
  await expect(rows(page)).toHaveCount(0);
  await id(page, 'tunnel-add').click();
  await confirm(page);
  await expect(rows(page)).toHaveAttribute('data-state', 'failed');
});

test('a session with a public forward asks before connecting', async ({ page }) => {
  await open(page, 'lab/public');
  await expect(id(page, 'confirm-text')).toContainText('192.0.2.1');
  await id(page, 'confirm-cancel').click();
  await expect(tabs(page)).toHaveCount(0);
  await open(page, 'lab/public');
  await confirm(page);
  await expect(tabs(page)).toHaveCount(1);
});

test('tunnels only: the panel replaces the terminal', async ({ page }, info) => {
  await rowAction(page, row(page, 'lab/fwd'), 'act-connect-tunnels');
  await trustHost(page);
  await typePassword(page);
  await expect(id(page, 'panel-tunnels')).toBeVisible();
  await expect(rows(page)).toHaveAttribute('data-state', 'listening');
  await expect(id(page, 'terminal').filter({ visible: true })).toHaveCount(0);
  await expectNoFindEntry(page, info);
});
