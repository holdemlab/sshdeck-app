// "All encodings" in the window "Find file": files written in a code page are
// found and listed, and a refusal marks its field.
import { mkdir, writeFile } from 'node:fs/promises';
import path from 'node:path';
import { test, expect, id, load, visible, activeTab, isPhone } from './fixtures.mjs';

const rows = (page) => id(page, 'ff-row');

async function openWindow(page) {
  await id(page, 'welcome-local').click();
  await expect(activeTab(page)).toHaveAttribute('data-state', 'connected');
  if (isPhone(test.info())) {
    await id(page, 'more').tap();
    await id(page, 'menu-find-files').tap();
  } else {
    await visible(page, 'terminal').locator('.term-host .xterm-screen').click({ button: 'right', position: { x: 150, y: 100 } });
    await id(page, 'ctx-find').click();
    await id(page, 'ctx-find-files').click();
  }
  await expect(id(page, 'dlg-find')).toBeVisible();
}

test('text in Windows-1251 is found with the box only, and a refusal marks its field', async ({ page, app }) => {
  const root = path.join(app.data, 'pages');
  await mkdir(root);
  await writeFile(path.join(root, 'utf'), 'жук utf\n');
  await writeFile(path.join(root, 'old'), Buffer.from([0xe6, 0xf3, 0xea, ...Buffer.from(' old\n')]));
  await load(page, app.url);
  await openWindow(page);
  const find = () => id(page, 'ff-content').press('Enter');
  await id(page, 'ff-dir').fill(root);
  await id(page, 'ff-content').fill('жук');
  await find();
  await expect(rows(page)).toHaveText([`${root}/utf:1: жук utf`]);
  await id(page, 'ff-content-charsets').check();
  await find();
  await expect(rows(page)).toHaveCount(2);
  await expect(rows(page).filter({ hasText: `${root}/old:1:` })).toHaveText(`${root}/old:1: жук old`);

  const refused = async (field) => {
    await expect(id(page, field)).toHaveAttribute('aria-invalid', 'true');
    await expect(id(page, 'form-error')).toContainText('All encodings');
    await expect(rows(page)).toHaveCount(0);
  };
  await id(page, 'ff-regex').check();
  await find();
  await refused('ff-content');
  await id(page, 'ff-regex').uncheck();
  await id(page, 'ff-name').fill('Жук');
  await id(page, 'ff-name-case').uncheck();
  await id(page, 'ff-name-charsets').check();
  await find();
  await refused('ff-name');
});
