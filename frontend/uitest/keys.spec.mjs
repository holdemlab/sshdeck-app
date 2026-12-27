import { generateKeyPairSync } from 'node:crypto';
import { test, expect, id, sidebar, connect, sessionAction, askThenConfirm,
  expectFieldError, expectNoFieldError } from './fixtures.mjs';

const keyRow = (page, name) => page.locator(`[data-testid="key-row"][data-name="${name}"]`);
const keys = (page) => page.evaluate(() => window.sshdeckDebug.api.keys());

async function openKeys(page) {
  await sidebar(page);
  await id(page, 'btn-keys').click();
  await expect(id(page, 'dlg-keys')).toBeVisible();
}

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
