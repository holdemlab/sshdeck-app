import { generateKeyPairSync } from 'node:crypto';
import { readdir } from 'node:fs/promises';
import path from 'node:path';
import { test, expect, id, row, connect, sessionAction, askThenConfirm, expectFieldError, expectNoFieldError,
  addMenu, rowAction, openKeys, closeModal, keyRow, listKeys as keys } from './fixtures.mjs';
import { messages } from '../src/i18n.js';

const api = (page, method, ...args) => page.evaluate(([m, a]) => window.sshdeckDebug.api[m](...a), [method, args]);
const identityOf = async (page, name) => (await api(page, 'tree')).root.sessions.find((s) => s.id === name)?.defaults.identity;

async function generate(page, name, pass = '', repeat = pass) {
  if (!(await id(page, 'f-key-name').isVisible())) await id(page, 'key-generate').click();
  await id(page, 'f-key-name').fill(name);
  await id(page, 'f-key-pass').fill(pass);
  await id(page, 'f-key-pass2').fill(repeat);
  await id(page, 'key-create').click();
}

test('generates, imports and deletes keys', async ({ page }) => {
  await openKeys(page);
  await generate(page, 'first', 'abc', 'abd'); // passphrases differ
  await expect(id(page, 'f-key-pass2')).toBeVisible();
  expect(await keys(page)).toEqual([]);
  await generate(page, 'first');
  await expect(keyRow(page, 'first')).toContainText('SHA256:');
  await expect.poll(async () => (await keys(page)).map((k) => k.default)).toEqual([true]);
  await generate(page, 'second');
  await expect(keyRow(page, 'second')).toBeVisible();
  await expect.poll(async () => (await keys(page)).map((k) => k.default)).toEqual([true, false]);

  const { privateKey } = generateKeyPairSync('ed25519', { privateKeyEncoding: { type: 'pkcs8', format: 'pem' }, publicKeyEncoding: { type: 'spki', format: 'pem' } });
  await id(page, 'key-import-paste').click();
  await id(page, 'f-key-name').fill('pasted');
  await id(page, 'f-key-text').fill(privateKey);
  await id(page, 'key-import-save').click();
  await expect(keyRow(page, 'pasted')).toContainText('SHA256:');

  await askThenConfirm(page, keyRow(page, 'second').getByTestId('key-delete'), keyRow(page, 'second'));
  expect((await keys(page)).map((k) => k.name)).toEqual(['first', 'pasted']);
});

test('a bad key name or passphrase is explained at its field', async ({ page }) => {
  await openKeys(page);
  await generate(page, 'a b', 'abc', 'abd');
  await expectFieldError(page, 'f-key-name', 'err.keyName');
  await expect(id(page, 'f-key-pass2')).toHaveAttribute('aria-describedby', /\S/);
  await expect(id(page, 'f-key-pass2')).toHaveAccessibleDescription(/\S/);
  await generate(page, 'fine', 'abc', 'abd');
  await expectNoFieldError(page, 'f-key-name', 'err.keyName');
});

test('installs a key on the server and uses it for the session', async ({ page }, info) => {
  await connect(page);
  await sessionAction(page, info, 'btn-install-key');
  await generate(page, 'work');
  await keyRow(page, 'work').getByTestId('key-install').click();
  await expect(id(page, 'key-result')).toBeVisible();
  const added = await id(page, 'key-result').textContent();
  await keyRow(page, 'work').getByTestId('key-install').click();
  await expect(id(page, 'key-result')).not.toHaveText(added);
  await id(page, 'key-use').filter({ visible: true }).first().click();
  await expect.poll(async () => {
    const tree = await page.evaluate(() => window.sshdeckDebug.api.tree());
    return tree.root.folders[0].sessions.find((s) => s.id === 'lab/echo').defaults.identity;
  }).toMatch(/\/keys\/work$/);
});

test('a key is renamed in the list; its file keeps its name', async ({ page, app }) => {
  await openKeys(page);
  await generate(page, 'first');
  await expect(keyRow(page, 'first')).toBeVisible();
  await expect(id(page, 'f-key-name')).toHaveCount(0); // the form is closed
  await generate(page, 'second');
  await expect(keyRow(page, 'second')).toBeVisible();

  await keyRow(page, 'first').getByTestId('key-rename').click();
  await expect(id(page, 'f-key-rename')).toHaveValue('first');
  await id(page, 'f-key-rename').fill('dropped');
  await id(page, 'key-rename-cancel').click();
  await expect(id(page, 'f-key-rename')).toHaveCount(0);
  await expect(keyRow(page, 'first')).toBeVisible();

  await keyRow(page, 'first').getByTestId('key-rename').click();
  for (const [typed, error] of [['   ', 'err.keyNameRequired'], ['a'.repeat(65), 'err.keyLabel'], ['SECOND', 'err.keyNameTaken']]) {
    await id(page, 'f-key-rename').fill(typed);
    await id(page, 'key-rename-save').click();
    await expectFieldError(page, 'f-key-rename', error);
  }
  await id(page, 'f-key-rename').fill('прод');
  await id(page, 'f-key-rename').press('Enter');
  await expect(keyRow(page, 'прод')).toBeVisible();
  await expect(keyRow(page, 'first')).toHaveCount(0);
  await expect(id(page, 'f-key-rename')).toHaveCount(0);
  await expect(id(page, 'dlg-keys')).toBeVisible();
  expect((await readdir(path.join(app.data, 'keys'))).sort()).toEqual(['first', 'first.pub', 'second', 'second.pub']);
});

test('the key of a session is chosen by name, or typed as a path', async ({ page }) => {
  const stored = [];
  for (const [file, name] of [['first', 'prod'], ['second', 'stage']]) {
    const key = await api(page, 'generateKey', file, '');
    await api(page, 'renameKey', key.path, name);
    stored.push(key.path);
  }
  const select = id(page, 'f-identity-key');

  await addMenu(page, 'menu-add-session');
  await id(page, 'f-name').fill('s1');
  await id(page, 'f-host').fill('s1.example');
  await expect(select.locator('option'))
    .toHaveText([messages.en['common.default'], 'prod', 'stage', messages.en['form.identityOther']]);
  await expect(select).toHaveAccessibleName(messages.en['form.identity']);
  await expect(select).toHaveValue('');
  await expect(id(page, 'f-identity')).toHaveCount(0);
  await select.selectOption({ label: 'stage' });
  await expect(id(page, 'f-identity')).toHaveCount(0);
  await id(page, 'form-save').click();
  await expect(id(page, 'dlg-session')).toHaveCount(0);
  await expect.poll(() => identityOf(page, 's1')).toBe(stored[1]);

  await rowAction(page, row(page, 's1'), 'act-edit');
  await expect(select.locator('option:checked')).toHaveText('stage');
  await select.selectOption('other');
  await expect(id(page, 'f-identity')).toHaveAccessibleName(messages.en['form.identityPath']);
  await id(page, 'f-identity').fill('~/.ssh/custom');
  await id(page, 'form-save').click();
  await expect(id(page, 'dlg-session')).toHaveCount(0);
  await expect.poll(() => identityOf(page, 's1')).toBe('~/.ssh/custom');

  // a path that is no listed key opens with the input shown and filled
  await rowAction(page, row(page, 's1'), 'act-edit');
  await expect(select).toHaveValue('other');
  await expect(id(page, 'f-identity')).toHaveValue('~/.ssh/custom');
  await select.selectOption('');
  await expect(id(page, 'f-identity')).toHaveCount(0);
  await id(page, 'form-save').click();
  await expect(id(page, 'dlg-session')).toHaveCount(0);
  await expect.poll(() => identityOf(page, 's1')).toBe('');
});

test('a renamed key is installed and used under its name', async ({ page }, info) => {
  await connect(page);
  await sessionAction(page, info, 'btn-install-key');
  await generate(page, 'work');
  await keyRow(page, 'work').getByTestId('key-rename').click();
  await id(page, 'f-key-rename').fill('prod');
  await id(page, 'f-key-rename').press('Enter');
  await keyRow(page, 'prod').getByTestId('key-install').click();
  await expect(id(page, 'key-result')).toContainText('prod');
  await id(page, 'key-use').filter({ visible: true }).first().click();
  await expect(id(page, 'key-result')).toContainText(messages.en['keys.used'].replace('{0}', 'prod'));
  await closeModal(page, 'dlg-keys');
});
