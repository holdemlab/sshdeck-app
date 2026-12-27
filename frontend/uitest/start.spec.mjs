import { test, expect, id, sidebar, row, folder, isPhone, connect } from './fixtures.mjs';

test('starts with the tree, the welcome panel and the right layout', async ({ page }, info) => {
  const root = id(page, 'app');
  await expect(root).toHaveAttribute('data-layout', isPhone(info) ? 'phone' : 'desktop');
  await expect(root).toHaveAttribute('data-theme', 'mocha');
  await expect(root).toHaveAttribute('data-lang', 'en');
  await expect(id(page, 'welcome')).toBeVisible();
  await expect(id(page, 'welcome-add')).toBeVisible();
  await expect(id(page, 'welcome-local')).toBeVisible();
  await expect(id(page, 'welcome-import')).toHaveCount(0);
  await expect(id(page, 'keybar')).toHaveCount(isPhone(info) ? 1 : 0);
  await sidebar(page);
  await expect(folder(page, 'lab')).toBeVisible();
  await expect(row(page, 'lab/echo')).toContainText('echo');
  await expect(row(page, 'lab/echo').getByTestId('row-menu')).toHaveCount(1);
});

test('the layout follows the window width', async ({ page }, info) => {
  test.skip(isPhone(info), 'resizes a desktop window');
  await page.setViewportSize({ width: 719, height: 800 });
  await expect(id(page, 'app')).toHaveAttribute('data-layout', 'phone');
  await expect(id(page, 'btn-drawer')).toBeVisible();
  await page.setViewportSize({ width: 720, height: 800 });
  await expect(id(page, 'app')).toHaveAttribute('data-layout', 'desktop');
});

test('the drawer opens, and closes when a session is chosen', async ({ page }, info) => {
  test.skip(!isPhone(info), 'phone only');
  await expect(id(page, 'sidebar')).not.toBeInViewport();
  await sidebar(page);
  await row(page, 'lab/silent').click();
  await expect(id(page, 'sidebar')).not.toBeInViewport();
  await expect(id(page, 'tab')).toHaveCount(1);
});

test('touch targets are at least 44px', async ({ page }, info) => {
  test.skip(!isPhone(info), 'phone only');
  await connect(page, 'lab/hex');
  const targets = [id(page, 'btn-drawer'), id(page, 'key-esc'), id(page, 'key-ctrl'), id(page, 'key-slash')];
  for (const t of targets) {
    const box = await t.boundingBox();
    expect(Math.round(box.width), String(t)).toBeGreaterThanOrEqual(44);
    expect(Math.round(box.height), String(t)).toBeGreaterThanOrEqual(44);
  }
  await sidebar(page);
  expect(Math.round((await row(page, 'lab/echo').boundingBox()).height)).toBeGreaterThanOrEqual(44);
});

test.describe('import', () => {
  test.use({ seed: 'import' });
  test("offers sshdeck's sessions while the tree is empty", async ({ page }) => {
    await id(page, 'welcome-import').click();
    await sidebar(page);
    await expect(row(page, 'from-tui')).toBeVisible();
    await expect(id(page, 'welcome-import')).toHaveCount(0);
  });
});
