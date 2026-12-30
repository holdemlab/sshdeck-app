// Export and import of the encrypted backup.
import { existsSync } from 'node:fs';
import { copyFile, readdir, readFile, rm, writeFile } from 'node:fs/promises';
import path from 'node:path';
import { test, expect, id, row, sidebar, load, openSettings, isPhone, calls, openKeys, keyRow,
  closeModal, rowAction, newPrivateKey } from './fixtures.mjs';
import { messages } from '../src/i18n.js';

const PASS = 'correct horse battery';
const NAME = /^sshdeck-backup-\d{8}-\d{6}\.sshdeck$/;
const dialog = (page) => id(page, 'dlg-backup');
const api = (page, method, ...args) => page.evaluate(([m, a]) => window.sshdeckDebug.api[m](...a), [method, args]);
const addSession = (page, name, host) => api(page, 'saveSession', { oldId: '', folder: '', name, host });
// the header's close button comes first
const close = (page) => dialog(page).getByRole('button', { name: messages.en['common.close'], exact: true }).first().click();

async function start(page, button) {
  await openSettings(page, 'security');
  await id(page, button).click();
  await expect(dialog(page)).toBeVisible();
  await expect(id(page, 'dlg-settings')).toHaveCount(0);
}

async function exportWith(page, pass, repeat = pass) {
  await id(page, 'backup-pass').fill(pass);
  await id(page, 'backup-pass2').fill(repeat);
  await id(page, 'backup-save').click();
}

async function unlock(page, pass) {
  await id(page, 'backup-pass').fill(pass);
  await id(page, 'backup-unlock').click();
}

test.describe('between devices', () => {
  test.beforeEach(({}, info) => {
    test.skip(isPhone(info), 'the same code on both layouts');
  });

  test('a backup of one device is restored on another', async ({ page, app, another }) => {
    await addSession(page, 'hidden', 'hidden.example');
    await start(page, 's-export');
    for (const field of ['backup-pass', 'backup-pass2']) {
      await expect(id(page, field)).toHaveAttribute('type', 'password');
      await expect(id(page, field)).toHaveAttribute('autocomplete', 'new-password');
    }
    await expect(id(page, 'backup-keys')).not.toBeChecked();
    await exportWith(page, PASS);
    await expect(dialog(page)).toHaveCount(0);
    const [name, ...rest] = await readdir(app.saveDir);
    expect(rest).toEqual([]);
    expect(name).toMatch(NAME);
    await expect(id(page, 'toast').filter({ hasText: name })).toBeVisible();
    const data = await readFile(path.join(app.saveDir, name));
    expect(data.subarray(0, 8).toString()).toBe('SSHDKBAK');
    expect(data.includes('hidden.example')).toBe(false);

    const second = await another('empty');
    await copyFile(path.join(app.saveDir, name), path.join(second.pickDir, name));
    await load(page, second.url);
    await start(page, 's-import');
    await unlock(page, 'not the passphrase');
    await expect(dialog(page)).toContainText(messages.en['errors.E_PASSPHRASE']);
    await expect(id(page, 'backup-preview')).toHaveCount(0);
    await unlock(page, PASS);
    await expect(id(page, 'backup-preview')).toContainText('Folders: 1 · sessions: 7 · known hosts: 0');
    await expect(id(page, 'backup-mode-merge')).toBeChecked();
    await id(page, 'backup-import').click();
    await expect(id(page, 'backup-result')).toContainText('Sessions: 7');
    await close(page);
    await expect(dialog(page)).toHaveCount(0);
    await sidebar(page);
    await expect(row(page, 'hidden')).toBeVisible();
    await expect(row(page, 'lab/echo')).toBeVisible();
  });

  test('bad passphrases are refused at the form, and no file ends the import', async ({ page, app }) => {
    const made = calls(page);
    await start(page, 's-export');
    await exportWith(page, 'elevenchars');
    await expect(dialog(page)).toContainText(messages.en['backup.short']);
    await exportWith(page, PASS, `${PASS}!`);
    await expect(dialog(page)).toContainText(messages.en['backup.mismatch']);
    expect(made).not.toContain('ExportBackup');
    expect(await readdir(app.saveDir)).toEqual([]);
    await close(page);
    await expect.poll(() => made).toContain('CloseBackup');

    await openSettings(page, 'security');
    await id(page, 's-import').click(); // nothing to pick
    await expect.poll(() => made).toContain('OpenBackup');
    await expect(dialog(page)).toHaveCount(0);
  });

  test('replace asks before it removes', async ({ page, app }) => {
    await api(page, 'exportBackup', PASS, false);
    const [name] = await readdir(app.saveDir);
    await copyFile(path.join(app.saveDir, name), path.join(app.pickDir, name));
    await addSession(page, 'later', 'later.example');
    await start(page, 's-import');
    await unlock(page, PASS);
    await id(page, 'backup-mode-replace').check();
    await id(page, 'backup-import').click();
    await id(page, 'confirm-cancel').click();
    await expect(id(page, 'dlg-confirm')).toHaveCount(0);
    await expect(id(page, 'backup-result')).toHaveCount(0);
    expect((await api(page, 'tree')).root.sessions.map((s) => s.id)).toEqual(['later']);
    await id(page, 'backup-import').click();
    await id(page, 'confirm-ok').click();
    await expect(id(page, 'backup-result')).toBeVisible();
    await close(page);
    await sidebar(page);
    await expect(row(page, 'lab/echo')).toBeVisible();
    await expect(row(page, 'later')).toHaveCount(0);
  });

  test('sessions that take the jump host of this device are named', async ({ page, app, another }) => {
    await api(page, 'exportBackup', PASS, false);
    const [name] = await readdir(app.saveDir);
    const second = await another('jump');
    await copyFile(path.join(app.saveDir, name), path.join(second.pickDir, name));
    await load(page, second.url);
    await start(page, 's-import');
    await unlock(page, PASS);
    await id(page, 'backup-import').click();
    const ids = ['echo', 'hex', 'dead', 'silent', 'fwd', 'public'].map((s) => `lab/${s}`).join(', ');
    await expect(id(page, 'backup-result'))
      .toContainText(`had no jump host in the file and now go through the one set on this device: ${ids}`);
  });

  test('the names of keys travel with a backup', async ({ page, app, another }) => {
    const key = await api(page, 'generateKey', 'work', '');
    await api(page, 'renameKey', key.path, 'prod');
    await start(page, 's-export');
    await id(page, 'backup-keys').check();
    await exportWith(page, PASS);
    await expect(dialog(page)).toHaveCount(0);
    const [name] = await readdir(app.saveDir);
    const second = await another('empty');
    await copyFile(path.join(app.saveDir, name), path.join(second.pickDir, name));
    await load(page, second.url);
    await start(page, 's-import');
    await unlock(page, PASS);
    await expect(id(page, 'backup-preview')).toContainText(messages.en['backup.keysIn'].replace('{0}', 'prod'));
    await id(page, 'backup-import').click();
    await expect(id(page, 'backup-result')).toBeVisible();
    await close(page);
    await openKeys(page);
    await expect(keyRow(page, 'prod')).toBeVisible();
  });

  test('a file that is no backup is named as such', async ({ page, app }) => {
    await writeFile(path.join(app.pickDir, 'notes.txt'), 'not a backup');
    await start(page, 's-import');
    await expect(page.getByText(messages.en['errors.E_BACKUP']).first()).toBeVisible();
  });
});

// A key file of the user's own, listed as `prod` and named by the session s1.
async function backupOfAKeyInPlace(page, app) {
  const file = path.join(app.pickDir, 'id_prod');
  const content = newPrivateKey();
  await writeFile(file, content, { mode: 0o600 });
  await api(page, 'pickKeyFile');
  await api(page, 'addKeyFile', 'prod', false);
  await api(page, 'saveSession', { oldId: '', folder: '', name: 's1', host: 's1.example', identity: file });
  await start(page, 's-export');
  await id(page, 'backup-keys').check();
  await exportWith(page, PASS);
  await expect(dialog(page)).toHaveCount(0);
  const [name] = await readdir(app.saveDir);
  await expect(id(page, 'toast').filter({ hasText: name })).toBeVisible();
  await expect(id(page, 'toast').filter({ hasText: messages.en['backup.external'].replace('{0}', '') })).toHaveCount(0);
  return { content, backup: path.join(app.saveDir, name) };
}

// restoring opens the backup in another device, up to the preview.
async function restoring(page, device, backup) {
  await copyFile(backup, path.join(device.pickDir, path.basename(backup)));
  await load(page, device.url);
  await start(page, 's-import');
  await unlock(page, PASS);
  await expect(id(page, 'backup-preview')).toBeVisible();
}

// The session s1 shows the key `prod` in its key choice.
async function expectSessionKey(page) {
  await sidebar(page);
  await rowAction(page, row(page, 's1'), 'act-edit');
  const select = id(page, 'f-identity-key');
  await expect(select.locator('option:checked')).toHaveText('prod');
  await id(page, 'form-cancel').click();
  await expect(select).toHaveCount(0);
}

test.describe('the key files of a backup', () => {
  const text = (key, arg) => messages.en[key].replace('{0}', arg);

  test('a key used in place travels and is kept in the app', async ({ page, app, another }) => {
    const { backup, content } = await backupOfAKeyInPlace(page, app);
    const second = await another('empty');
    await restoring(page, second, backup);
    await expect(id(page, 'backup-preview')).toContainText(text('backup.keysIn', 'prod'));
    await expect(id(page, 'backup-keys-app')).toBeChecked();
    await expect(id(page, 'backup-keys-folder')).not.toBeChecked();
    await expect(id(page, 'backup-folder-pick')).toHaveCount(0);
    await id(page, 'backup-import').click();
    await expect(id(page, 'backup-result')).toBeVisible();
    await expect(id(page, 'backup-keys-folder-result')).toHaveCount(0);
    await closeModal(page, 'dlg-backup');
    await openKeys(page);
    await expect(keyRow(page, 'prod')).toHaveAttribute('data-linked', 'false');
    await closeModal(page, 'dlg-keys');
    await expectSessionKey(page);
    expect(await readFile(path.join(second.data, 'keys', 'id_prod'), 'utf8')).toBe(content);
    expect(await readdir(second.folderDir)).toEqual([]);
  });

  test('the keys are unpacked into a chosen folder', async ({ page, app, another }) => {
    const { backup, content } = await backupOfAKeyInPlace(page, app);
    const third = await another('empty');
    await restoring(page, third, backup);
    const made = calls(page);
    await id(page, 'backup-keys-folder').check();
    await expect(id(page, 'backup-folder')).toHaveCount(0);
    await id(page, 'backup-import').click();
    await expect(dialog(page)).toContainText(messages.en['backup.folderRequired']);
    expect(made).not.toContain('ImportBackup');

    await id(page, 'backup-folder-pick').click();
    await expect(id(page, 'backup-folder')).toHaveText(text('backup.folder', third.folderDir));
    await id(page, 'backup-import').click();
    await expect(id(page, 'backup-keys-folder-result')).toHaveText(text('backup.keysTo', third.folderDir));
    await closeModal(page, 'dlg-backup');
    expect(await readFile(path.join(third.folderDir, 'id_prod'), 'utf8')).toBe(content);
    expect(existsSync(path.join(third.data, 'keys'))).toBe(false);
    await openKeys(page);
    await expect(keyRow(page, 'prod')).toHaveAttribute('data-linked', 'true');
    await expect(keyRow(page, 'prod').getByTestId('key-path')).toHaveText(path.join(third.folderDir, 'id_prod'));
    await closeModal(page, 'dlg-keys');
    await expectSessionKey(page);
  });

  test('a folder that cannot be used is refused at the form', async ({ page, app }) => {
    await api(page, 'generateKey', 'work', '');
    await api(page, 'exportBackup', PASS, true);
    const [name] = await readdir(app.saveDir);
    await copyFile(path.join(app.saveDir, name), path.join(app.pickDir, name));
    await start(page, 's-import');
    await unlock(page, PASS);
    await id(page, 'backup-keys-folder').check();
    await rm(app.folderDir, { recursive: true }); // the dialog answers a folder that is gone
    await id(page, 'backup-folder-pick').click();
    await expect(dialog(page)).toContainText(messages.en['backup.folderInvalid']);
    await expect(id(page, 'backup-folder')).toHaveCount(0);
    await expect(id(page, 'backup-result')).toHaveCount(0);
  });

  test('a backup without keys asks for no folder', async ({ page, app }) => {
    // a key file that is not there is reported as left out
    await api(page, 'saveSession', { oldId: '', folder: '', name: 's1', host: 'h', identity: '/nonexistent/id' });
    await start(page, 's-export');
    await id(page, 'backup-keys').check();
    await exportWith(page, PASS);
    await expect(id(page, 'toast').filter({ hasText: text('backup.external', 1) })).toBeVisible();
    const [name] = await readdir(app.saveDir);
    await copyFile(path.join(app.saveDir, name), path.join(app.pickDir, name));
    await start(page, 's-import');
    await unlock(page, PASS);
    await expect(id(page, 'backup-preview')).toContainText(messages.en['backup.noKeys']);
    await expect(id(page, 'backup-keys-app')).toHaveCount(0);
    await expect(id(page, 'backup-keys-folder')).toHaveCount(0);
    await id(page, 'backup-import').click();
    await expect(id(page, 'backup-result')).toBeVisible();
    await expect(id(page, 'backup-keys-folder-result')).toHaveCount(0);
  });

  test.describe('with the folder dialog canceled', () => {
    test.use({ unpack: false });

    test('the choice stays and nothing is said', async ({ page, app }) => {
      await api(page, 'generateKey', 'work', '');
      await api(page, 'exportBackup', PASS, true);
      const [name] = await readdir(app.saveDir);
      await copyFile(path.join(app.saveDir, name), path.join(app.pickDir, name));
      await start(page, 's-import');
      await unlock(page, PASS);
      const made = calls(page);
      await id(page, 'backup-keys-folder').check();
      const answered = page.waitForResponse((r) => r.url().endsWith('/wails/runtime') &&
        r.request().postDataJSON()?.args?.methodName?.endsWith('.PickBackupFolder'));
      await id(page, 'backup-folder-pick').click();
      await answered;
      await expect(id(page, 'backup-folder-pick')).toBeEnabled();
      await expect(id(page, 'backup-keys-folder')).toBeChecked();
      await expect(id(page, 'backup-folder')).toHaveCount(0);
      await expect(id(page, 'form-error')).toHaveCount(0);
      expect(made).not.toContain('ImportBackup');
    });
  });
});

// Android has no save dialog for Go: Java gets a one-time path instead.
test.describe('saving as on Android', () => {
  test.use({ save: 'offer' });

  test('the page hands Java a one-time path and waits for the outcome', async ({ page, app }, info) => {
    test.skip(!isPhone(info), 'the phone layout');
    await page.addInitScript(() => {
      window.offered = [];
      window.sshdeckAndroid = { saveDocument: (name, fetch) => window.offered.push({ name, fetch }) };
    });
    await load(page, app.url);
    const outcome = (detail) => page.evaluate((d) => window.dispatchEvent(new CustomEvent('sshdeck:saved', { detail: d })), detail);
    const offered = () => page.evaluate(() => window.offered);
    await start(page, 's-export');

    await exportWith(page, PASS);
    await expect.poll(async () => (await offered()).length).toBe(1);
    await outcome({ ok: false, canceled: true }); // the user left the save screen
    await expect(id(page, 'backup-save')).toBeEnabled();
    await expect(id(page, 'toast')).toHaveCount(0);

    await exportWith(page, PASS);
    await expect.poll(async () => (await offered()).length).toBe(2);
    const { name, fetch } = (await offered())[1];
    expect(name).toMatch(NAME);
    expect(fetch).toMatch(/^\/backup\/[0-9a-f]{32}$/);
    const first = await page.request.get(app.url + fetch);
    expect(first.status()).toBe(200);
    expect((await first.body()).subarray(0, 8).toString()).toBe('SSHDKBAK');
    expect((await page.request.get(app.url + fetch)).status()).toBe(404);
    await expect(dialog(page)).toBeVisible();
    await outcome({ ok: true, canceled: false });
    await expect(dialog(page)).toHaveCount(0);
    await expect(id(page, 'toast').filter({ hasText: name })).toBeVisible();
  });
});
