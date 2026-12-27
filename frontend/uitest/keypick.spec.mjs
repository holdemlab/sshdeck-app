// The "..." button of the private key field.
import { generateKeyPairSync } from 'node:crypto';
import { rm, writeFile } from 'node:fs/promises';
import path from 'node:path';
import { test, expect, id, sidebar, addMenu, expectFieldError, expectNoFieldError, isPhone } from './fixtures.mjs';

const keys = (page) => page.evaluate(() => window.sshdeckDebug.api.keys());

test('a picked key file is stored in Keys and chosen', async ({ page, app }, info) => {
  const { privateKey } = generateKeyPairSync('ed25519',
    { privateKeyEncoding: { type: 'pkcs8', format: 'pem' }, publicKeyEncoding: { type: 'spki', format: 'pem' } });
  const file = path.join(app.pickDir, 'id_lab');
  await addMenu(page, 'menu-add-session');
  const pick = id(page, 'identity-pick');
  await expect(pick).toHaveAttribute('aria-label', /\S/);
  if (isPhone(info)) {
    const box = await pick.boundingBox();
    expect(Math.min(box.width, box.height)).toBeGreaterThanOrEqual(43.5);
  }

  // nothing chosen: the request is answered and nothing changes
  const answered = page.waitForResponse((r) => r.request().postData()?.includes('.ImportKeyFile"'));
  await pick.click();
  await answered;
  await expect(id(page, 'f-identity')).toHaveValue('');
  await expectNoFieldError(page, 'f-identity', 'err.keyFile');

  await writeFile(file, 'not a key');
  await pick.click();
  await expectFieldError(page, 'f-identity', 'err.keyFile');

  await writeFile(file, privateKey);
  const stored = path.join(app.data, 'keys', 'id_lab');
  await pick.click();
  await expect(id(page, 'f-identity')).toHaveValue(stored);
  await expect(id(page, 'toast').filter({ hasText: 'id_lab' })).toBeVisible();
  await rm(file);
  await writeFile(path.join(app.pickDir, 'again'), privateKey);
  await id(page, 'f-identity').fill('');
  await pick.click();
  await expect(id(page, 'f-identity')).toHaveValue(stored);
  expect((await keys(page)).map((k) => k.name)).toEqual(['id_lab']);

  await id(page, 'form-cancel').click();
  await sidebar(page);
  await id(page, 'btn-keys').click();
  await expect(page.locator('[data-testid="key-row"][data-name="id_lab"]')).toBeVisible();
});
