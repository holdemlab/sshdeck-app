// The "..." button of the private key field.
import { writeFile } from 'node:fs/promises';
import path from 'node:path';
import { test, expect, id, addMenu, calls, expectFieldError, expectNoFieldError, isPhone,
  openKeys, keyRow, listKeys, newPrivateKey } from './fixtures.mjs';
import { messages } from '../src/i18n.js';

const text = (key, arg) => messages.en[key].replace('{0}', arg);
const identityOf = (page, name) => page.evaluate(async (n) => (await window.sshdeckDebug.api.tree())
  .root.sessions.find((s) => s.id === n)?.defaults.identity, name);

test('a picked key file is named, listed and chosen', async ({ page, app }, info) => {
  const file = path.join(app.pickDir, 'id_lab');
  const made = calls(page);
  const select = id(page, 'f-identity-key');
  await addMenu(page, 'menu-add-session');
  await id(page, 'f-name').fill('s1');
  await id(page, 'f-host').fill('s1.example');
  const pick = id(page, 'identity-pick');
  await expect(pick).toHaveAttribute('aria-label', /\S/);
  if (isPhone(info)) {
    const box = await pick.boundingBox();
    expect(Math.min(box.width, box.height)).toBeGreaterThanOrEqual(43.5);
  }

  // nothing chosen: the request is answered and nothing changes
  const answered = page.waitForResponse((r) => r.request().postData()?.includes('.PickKeyFile"'));
  await pick.click();
  await answered;
  await expect(select).toHaveValue('');
  await expect(id(page, 'key-file-form')).toHaveCount(0);
  await expectNoFieldError(page, 'f-identity-key', 'err.keyFile');

  await writeFile(file, 'not a key');
  await pick.click();
  await expectFieldError(page, 'f-identity-key', 'err.keyFile');

  await writeFile(file, newPrivateKey(), { mode: 0o600 });
  await pick.click();
  await expect(id(page, 'key-file-form')).toBeVisible();
  await expect(id(page, 'f-key-label')).toHaveValue('id_lab');
  await id(page, 'key-add-cancel').click();
  await expect(id(page, 'key-file-form')).toHaveCount(0);
  await expect(select).toHaveValue('');
  await expect.poll(() => made).toContain('CancelKeyFile');
  expect(await listKeys(page)).toEqual([]);

  // Enter in the name adds the key and leaves the session form open
  await pick.click();
  await id(page, 'f-key-label').fill('prod');
  await id(page, 'f-key-label').press('Enter');
  await expect(id(page, 'key-file-form')).toHaveCount(0);
  await expect(id(page, 'dlg-session')).toBeVisible();
  await expect(select).toHaveValue(file);
  await expect(select.locator('option:checked')).toHaveText('prod');
  await expect(id(page, 'toast').filter({ hasText: text('form.keyPicked', 'prod') })).toBeVisible();
  expect(made).not.toContain('SaveSession');
  await id(page, 'form-save').click();
  await expect(id(page, 'dlg-session')).toHaveCount(0);
  await expect.poll(() => identityOf(page, 's1')).toBe(file);

  // the same file again: chosen at once, nothing to name
  await addMenu(page, 'menu-add-session');
  await expect(select).toHaveValue('');
  await pick.click();
  await expect(select).toHaveValue(file);
  await expect(id(page, 'toast').filter({ hasText: text('form.keyKnown', 'prod') })).toBeVisible();
  await expect(id(page, 'key-file-form')).toHaveCount(0);
  expect((await listKeys(page)).map((k) => k.name)).toEqual(['prod']);

  await id(page, 'form-cancel').click();
  await openKeys(page);
  await expect(keyRow(page, 'prod')).toHaveAttribute('data-linked', 'true');
});

test('closing the session form drops a file that waits for its name', async ({ page, app }) => {
  const file = path.join(app.pickDir, 'id_lab');
  await writeFile(file, newPrivateKey(), { mode: 0o600 });
  const made = calls(page);
  await addMenu(page, 'menu-add-session');
  await id(page, 'identity-pick').click();
  await expect(id(page, 'key-file-form')).toBeVisible();
  await id(page, 'form-cancel').click();
  await expect(id(page, 'dlg-session')).toHaveCount(0);
  await expect.poll(() => made).toContain('CancelKeyFile');
  expect(await listKeys(page)).toEqual([]);
});

// sessionWithWaitingFile opens a new session form with a picked file that
// still waits for its name.
async function sessionWithWaitingFile(page, app) {
  const file = path.join(app.pickDir, 'id_lab');
  await writeFile(file, newPrivateKey(), { mode: 0o600 });
  await addMenu(page, 'menu-add-session');
  await id(page, 'f-name').fill('s1');
  await id(page, 'f-host').fill('s1.example');
  await id(page, 'identity-pick').click();
  await expect(id(page, 'key-file-form')).toBeVisible();
  return file;
}

async function expectHeldBack(page) {
  await expectFieldError(page, 'f-key-label', 'err.keyWaiting');
  await expect(id(page, 'f-key-label')).toBeFocused();
  await expect(id(page, 'dlg-session')).toBeVisible();
  await expect(id(page, 'key-file-form')).toBeVisible();
}

test('the session is not saved while a picked file waits for its name', async ({ page, app }) => {
  const made = calls(page);
  const saves = () => made.filter((m) => m === 'SaveSession').length;
  const file = await sessionWithWaitingFile(page, app);
  await id(page, 'form-save').click();
  await expectHeldBack(page);
  // Enter in another field; the focus moving back shows that it was handled
  await id(page, 'f-name').press('Enter');
  await expectHeldBack(page);
  expect(saves()).toBe(0);

  await id(page, 'key-add').click();
  await expect(id(page, 'key-file-form')).toHaveCount(0);
  await id(page, 'form-save').click();
  await expect(id(page, 'dlg-session')).toHaveCount(0);
  await expect.poll(() => identityOf(page, 's1')).toBe(file);
  expect(saves()).toBe(1);
});

test('after the waiting file is cancelled the session saves', async ({ page, app }) => {
  await sessionWithWaitingFile(page, app);
  await id(page, 'form-save').click();
  await expectHeldBack(page);
  await id(page, 'key-add-cancel').click();
  await expect(id(page, 'key-file-form')).toHaveCount(0);
  await id(page, 'form-save').click();
  await expect(id(page, 'dlg-session')).toHaveCount(0);
  await expect.poll(() => identityOf(page, 's1')).toBe('');
});
