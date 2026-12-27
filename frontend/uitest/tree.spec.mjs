import { test, expect, id, sidebar, row, folder, addMenu, rowAction, confirm,
  expectFieldError, expectNoFieldError } from './fixtures.mjs';

test('adds, moves and deletes a session', async ({ page }) => {
  await addMenu(page, 'menu-add-session');
  await expect(id(page, 'dlg-session')).toBeVisible();

  await id(page, 'form-save').click(); // nothing filled in: client validation
  await expect(id(page, 'dlg-session')).toBeVisible();

  await id(page, 'f-name').fill('web-01');
  await id(page, 'f-host').fill('10.0.0.1');
  await id(page, 'f-user').fill('deploy');
  await id(page, 'f-forwards').fill('nonsense');
  await id(page, 'form-save').click(); // refused by the service
  await expect(id(page, 'form-error')).toContainText('forwards');
  await id(page, 'f-forwards').fill('L 8080:localhost:80\n');
  await id(page, 'form-save').click();
  await expect(id(page, 'dlg-session')).toHaveCount(0);
  await sidebar(page);
  await expect(row(page, 'web-01')).toContainText('deploy@10.0.0.1');

  await rowAction(page, row(page, 'web-01'), 'act-edit');
  await expect(id(page, 'f-host')).toHaveValue('10.0.0.1');
  await id(page, 'f-folder').fill('prod/web');
  await id(page, 'form-save').click();
  await expect(id(page, 'dlg-session')).toHaveCount(0);
  await sidebar(page);
  await expect(row(page, 'prod/web/web-01')).toBeVisible();
  await expect(row(page, 'web-01')).toHaveCount(0);

  await rowAction(page, row(page, 'prod/web/web-01'), 'act-delete');
  await confirm(page);
  await expect(row(page, 'prod/web/web-01')).toHaveCount(0);
});

test('validation messages are tied to their fields', async ({ page }) => {
  await addMenu(page, 'menu-add-session');
  await id(page, 'form-save').click();
  await expectFieldError(page, 'f-name', 'err.nameRequired');
  await expectFieldError(page, 'f-host', 'err.hostRequired');
  await id(page, 'f-name').fill('a/b');
  await id(page, 'f-host').fill('h');
  await id(page, 'f-port').fill('70000');
  await id(page, 'form-save').click();
  await expectFieldError(page, 'f-name', 'err.nameSlash');
  await expectFieldError(page, 'f-port', 'err.port');
  await expectNoFieldError(page, 'f-host', 'err.hostRequired');
  await id(page, 'form-cancel').click();

  await addMenu(page, 'menu-add-folder');
  await id(page, 'f-name').fill(' / ');
  await id(page, 'form-save').click();
  await expectFieldError(page, 'f-name', 'err.nameRequired');
});

test('form text is shown as text', async ({ page }) => {
  await addMenu(page, 'menu-add-session');
  await id(page, 'f-name').fill('<img src=x onerror=window.pwned=1>');
  await id(page, 'f-host').fill('h');
  await id(page, 'form-save').click();
  await sidebar(page);
  await expect(id(page, 'tree')).toContainText('<img src=x');
  expect(await page.evaluate(() => window.pwned)).toBeUndefined();
});

test('search hides what does not match', async ({ page }) => {
  await sidebar(page);
  await id(page, 'search').fill('HEX');
  await expect(row(page, 'lab/hex')).toBeVisible();
  await expect(row(page, 'lab/echo')).toHaveCount(0);
  await id(page, 'search').fill('');
  await expect(row(page, 'lab/echo')).toBeVisible();
});

test('a folder is added, collapsed for good, and deleted with its sessions', async ({ page }) => {
  await addMenu(page, 'menu-add-folder');
  await id(page, 'f-name').fill('lab/stage');
  await id(page, 'form-save').click();
  await expect(id(page, 'dlg-folder')).toHaveCount(0);
  await sidebar(page);
  await expect(folder(page, 'lab/stage')).toBeVisible();

  await folder(page, 'lab').click();
  await expect(row(page, 'lab/echo')).toHaveCount(0);
  await expect.poll(async () => (await page.evaluate(() => window.sshdeckDebug.api.tree())).root.folders[0].collapsed).toBe(true);
  await page.reload();
  await sidebar(page);
  await expect(folder(page, 'lab')).toBeVisible();
  await expect(row(page, 'lab/echo')).toHaveCount(0);

  await rowAction(page, folder(page, 'lab'), 'act-delete');
  await expect(id(page, 'confirm-text')).toContainText('6');
  await confirm(page);
  await expect(folder(page, 'lab')).toHaveCount(0);
});

test('a slash in the name creates nested folders', async ({ page }) => {
  await addMenu(page, 'menu-add-folder');
  for (const gone of ['f-parent', 'f-user', 'f-port', 'f-jump', 'f-identity']) await expect(id(page, gone)).toHaveCount(0);
  await expect(id(page, 'f-color')).toBeVisible();
  await id(page, 'f-name').fill('deep/test');
  await id(page, 'form-save').click();
  await expect(id(page, 'dlg-folder')).toHaveCount(0);
  await sidebar(page);
  await expect(folder(page, 'deep')).toBeVisible();
  await expect(folder(page, 'deep/test')).toBeVisible();

  await rowAction(page, folder(page, 'lab'), 'act-add-folder');
  await expect(id(page, 'f-name')).toHaveValue('lab/');
  await id(page, 'form-cancel').click();
  await rowAction(page, folder(page, 'deep/test'), 'act-edit');
  await expect(id(page, 'f-name')).toHaveValue('deep/test');
  await expect(id(page, 'folder-inherits')).toHaveCount(0);
});

test.describe('a folder with its own user', () => {
  test.use({ seed: 'inherit' });

  test('shows what sessions take from it and keeps it on edit', async ({ page }) => {
    await rowAction(page, folder(page, 'team'), 'act-edit');
    await expect(id(page, 'folder-inherits')).toContainText('deploy');
    await id(page, 'f-color').selectOption('green');
    await id(page, 'form-save').click();
    await expect(id(page, 'dlg-folder')).toHaveCount(0);
    const team = (await page.evaluate(() => window.sshdeckDebug.api.tree())).root.folders[0];
    expect([team.defaults.user, team.defaults.color]).toEqual(['deploy', 'green']);
  });
});
