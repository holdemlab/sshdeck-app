// Adding a key from a file in Keys: used where it lies, or copied.
import { existsSync } from 'node:fs';
import { readFile, readdir, rm, writeFile } from 'node:fs/promises';
import path from 'node:path';
import { test, expect, id, calls, connect, sessionAction, askThenConfirm, addMenu, expectFieldError,
  openKeys, closeModal, keyRow, listKeys, newPrivateKey } from './fixtures.mjs';
import { messages } from '../src/i18n.js';

const text = (key, arg) => messages.en[key].replace('{0}', arg);

async function keyInPickDir(app, name = 'id_lab') {
  const file = path.join(app.pickDir, name);
  const content = newPrivateKey();
  await writeFile(file, content, { mode: 0o600 });
  return { file, content };
}

async function pickFromFile(page) {
  await id(page, 'key-import-file').click();
  await expect(id(page, 'key-file-form')).toBeVisible();
}

async function addFromFile(page, name) {
  await pickFromFile(page);
  await id(page, 'f-key-label').fill(name);
  await id(page, 'key-add').click();
  await expect(id(page, 'key-file-form')).toHaveCount(0);
  await expect(keyRow(page, name)).toBeVisible();
}

test('a key from a file is used where it lies, under the given name', async ({ page, app }) => {
  const { file, content } = await keyInPickDir(app);
  await openKeys(page);
  await pickFromFile(page);
  await expect(id(page, 'key-file-name')).toHaveText(text('keys.fileOf', 'id_lab'));
  await expect(id(page, 'f-key-label')).toHaveValue('id_lab');
  await expect(id(page, 'key-copy')).not.toBeChecked();
  await expect(id(page, 'key-add')).toHaveText(messages.en['keys.add']);
  await id(page, 'f-key-label').fill('');
  await id(page, 'key-add').click();
  await expectFieldError(page, 'f-key-label', 'err.keyNameRequired');
  await id(page, 'f-key-label').fill('a'.repeat(65));
  await id(page, 'key-add').click();
  await expectFieldError(page, 'f-key-label', 'err.keyLabel');
  expect(existsSync(path.join(app.data, 'keys.yaml'))).toBe(false);

  await id(page, 'f-key-label').fill('prod');
  await id(page, 'key-add').click();
  await expect(id(page, 'key-file-form')).toHaveCount(0);
  const added = keyRow(page, 'prod');
  await expect(added).toHaveAttribute('data-linked', 'true');
  await expect(added.getByTestId('key-path')).toHaveText(file);
  await expect(added.getByTestId('key-missing')).toHaveCount(0);
  await expect(added.getByTestId('key-default')).toBeEnabled();
  await expect(added.getByTestId('key-delete')).toHaveAccessibleName(messages.en['keys.remove']);
  expect(existsSync(path.join(app.data, 'keys'))).toBe(false);
  expect(await readFile(file, 'utf8')).toBe(content);

  // the same file again: nothing to name
  await id(page, 'key-import-file').click();
  await expect(id(page, 'toast').filter({ hasText: text('keys.known', 'prod') })).toBeVisible();
  await expect(id(page, 'key-file-form')).toHaveCount(0);
  await expect(id(page, 'key-row')).toHaveCount(1);
});

test('a taken name and a file that is no key are refused', async ({ page, app }) => {
  const file = path.join(app.pickDir, 'id_lab');
  await openKeys(page);
  await writeFile(file, 'not a key');
  await id(page, 'key-import-file').click();
  await expect(id(page, 'toast').filter({ hasText: messages.en['err.keyFile'] })).toHaveAttribute('data-kind', 'error');
  await expect(id(page, 'key-file-form')).toHaveCount(0);

  await id(page, 'key-generate').click();
  await id(page, 'f-key-name').fill('prod');
  await id(page, 'key-create').click();
  await expect(keyRow(page, 'prod')).toBeVisible();
  await keyInPickDir(app);
  await pickFromFile(page);
  await id(page, 'f-key-label').fill('PROD');
  await id(page, 'f-key-label').press('Enter');
  await expectFieldError(page, 'f-key-label', 'err.keyNameTaken');
  await id(page, 'f-key-label').fill('stage');
  await id(page, 'f-key-label').press('Enter');
  await expect(keyRow(page, 'stage')).toHaveAttribute('data-linked', 'true');
});

test('with the box ticked the file is copied into the app', async ({ page, app }) => {
  const { content } = await keyInPickDir(app);
  await openKeys(page);
  await pickFromFile(page);
  await id(page, 'key-copy').check();
  await id(page, 'key-add').click();
  const added = keyRow(page, 'id_lab');
  await expect(added).toHaveAttribute('data-linked', 'false');
  await expect(added.getByTestId('key-path')).toHaveCount(0);
  await expect(added.getByTestId('key-delete')).toHaveAccessibleName(messages.en['common.delete']);
  expect(await readFile(path.join(app.data, 'keys', 'id_lab'), 'utf8')).toBe(content);
});

test('a cancelled or abandoned add leaves nothing', async ({ page, app }) => {
  await keyInPickDir(app);
  const made = calls(page);
  const cancels = () => made.filter((m) => m === 'CancelKeyFile').length;
  await openKeys(page);
  await pickFromFile(page);
  await id(page, 'key-add-cancel').click();
  await expect(id(page, 'key-file-form')).toHaveCount(0);
  await expect.poll(cancels).toBe(1);

  await pickFromFile(page);
  await closeModal(page, 'dlg-keys');
  await expect.poll(cancels).toBe(2);
  expect(await listKeys(page)).toEqual([]);
  expect(existsSync(path.join(app.data, 'keys.yaml'))).toBe(false);
  expect(existsSync(path.join(app.data, 'keys'))).toBe(false);
});

test.describe('with a temporary file, as on Android', () => {
  test.use({ pick: 'temp' });

  test('there is no choice: the key is copied', async ({ page, app }) => {
    await keyInPickDir(app);
    await openKeys(page);
    await pickFromFile(page);
    await expect(id(page, 'f-key-label')).toHaveValue('id_lab');
    await expect(id(page, 'key-copy')).toHaveCount(0);
    await id(page, 'f-key-label').fill('phone');
    await id(page, 'key-add').click();
    await expect(keyRow(page, 'phone')).toHaveAttribute('data-linked', 'false');
    expect(await readdir(path.join(app.data, 'keys'))).toEqual(['id_lab']);
  });
});

test('a file that is gone is marked and can be taken off the list', async ({ page, app }, info) => {
  const { file } = await keyInPickDir(app);
  await connect(page);
  await sessionAction(page, info, 'btn-install-key');
  await addFromFile(page, 'prod');
  await expect(keyRow(page, 'prod').getByTestId('key-install')).toBeEnabled();
  await keyRow(page, 'prod').getByTestId('key-install').click();
  await expect(id(page, 'key-result')).toContainText('prod');
  await closeModal(page, 'dlg-keys');

  await rm(file);
  await sessionAction(page, info, 'btn-install-key');
  const gone = keyRow(page, 'prod');
  await expect(gone.getByTestId('key-missing')).toHaveText(messages.en['keys.missing']);
  await expect(gone.getByTestId('key-install')).toBeDisabled();
  await expect(gone.getByTestId('key-path')).toHaveText(file);
  await closeModal(page, 'dlg-keys');
  await addMenu(page, 'menu-add-session');
  await expect(id(page, 'f-identity-key').locator('option').nth(1)).toHaveText(text('keys.missingOption', 'prod'));
  await id(page, 'form-cancel').click();

  await openKeys(page);
  await gone.getByTestId('key-delete').click();
  await expect(id(page, 'dlg-confirm')).toContainText(messages.en['keys.removeTitle']);
  await expect(id(page, 'dlg-confirm')).toContainText(text('keys.removeText', 'prod'));
  await expect(id(page, 'confirm-ok')).toHaveText(messages.en['keys.remove']);
  await id(page, 'confirm-cancel').click();
  await expect(gone).toHaveCount(1);
  await askThenConfirm(page, gone.getByTestId('key-delete'), gone);
  expect(await listKeys(page)).toEqual([]);
});

test('taking a key off the list leaves its file; only listed keys take the default box', async ({ page, app }) => {
  const { file, content } = await keyInPickDir(app);
  const identity = path.join(app.saveDir, 'id_identity');
  await writeFile(identity, newPrivateKey(), { mode: 0o600 });
  await page.evaluate(async (p) => {
    const boot = await window.sshdeckDebug.api.boot('en');
    await window.sshdeckDebug.api.saveSettings({ ...boot.settings, identities: [p] }, 'en');
  }, identity);
  await openKeys(page);
  await expect(keyRow(page, 'id_identity').getByTestId('key-default')).toBeDisabled();
  await expect(keyRow(page, 'id_identity').getByTestId('key-rename')).toBeVisible();
  await expect(keyRow(page, 'id_identity').getByTestId('key-delete')).toHaveCount(0);

  await addFromFile(page, 'prod');
  await expect(keyRow(page, 'prod').getByTestId('key-default')).toBeEnabled();
  await askThenConfirm(page, keyRow(page, 'prod').getByTestId('key-delete'), keyRow(page, 'prod'));
  expect(await readFile(file, 'utf8')).toBe(content);
});
