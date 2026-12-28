// "Save session to a log" over a full-screen program: what the page asks for,
// writes and says. The answer of the app about tmux is given by the test.
import { readFile, readdir, rm } from 'node:fs/promises';
import path from 'node:path';
import { test, expect, id, expectBuffer, expectConnected, isPhone } from './fixtures.mjs';

const screen = (page) => page.locator('.term-host .xterm-screen');

// answer replaces the app's TmuxHistory; window.asked counts the calls.
const answer = (page, how) => page.evaluate((h) => {
  window.asked = 0;
  window.sshdeckDebug.api.tmuxHistory = () => {
    window.asked++;
    if (h === 'fails') return Promise.reject({ code: 'E_IO', message: 'no channel' });
    if (h === 'held') return new Promise((resolve) => { window.release = () => resolve('from tmux'); });
    return Promise.resolve(h);
  };
}, how);

async function save(page) {
  await screen(page).click({ button: 'right', modifiers: ['Shift'], position: { x: 100, y: 60 } });
  await id(page, 'ctx-save-log').click();
}

// saved saves and returns the file and the message. The name holds seconds only,
// so earlier files are removed first.
async function saved(page, app) {
  for (const old of await readdir(app.saveDir)) await rm(path.join(app.saveDir, old));
  await save(page);
  const toast = id(page, 'toast').filter({ hasText: 'Log saved:' });
  await expect(toast).toBeVisible();
  const [file, ...more] = await readdir(app.saveDir);
  expect(more).toEqual([]);
  const message = (await toast.textContent()).replace(file, 'FILE');
  const log = await readFile(path.join(app.saveDir, file), 'utf8');
  await id(page, 'toast-close').click();
  return { log, message };
}

// Typed so that the line that is echoed does not hold the words waited for.
async function type(page, line) {
  await screen(page).click();
  await page.keyboard.type(line);
  await page.keyboard.press('Enter');
}

test('the log of a full-screen program takes the history of tmux', async ({ page, app }) => {
  test.skip(isPhone(test.info()), 'the same on both');
  await id(page, 'welcome-local').click();
  const n = await expectConnected(page);

  // without a full-screen program nothing is asked
  await type(page, 'echo befo""re');
  await expectBuffer(page, n, 'before');
  await answer(page, 'from tmux');
  let got = await saved(page, app);
  expect(got.message).toContain('Log saved: FILE');
  expect(got.message).not.toContain('tmux');
  expect(got.log).not.toContain('from tmux');
  expect(await page.evaluate(() => window.asked)).toBe(0);

  await type(page, "printf '\\033[?1049h\\033[Hfull-%s\\n' screen; sleep 60");
  await expectBuffer(page, n, 'full-screen');

  await answer(page, 'first of tmux\nlast of tmux\n');
  got = await saved(page, app);
  expect(got.message).toContain('Log saved: FILE, with the history of tmux');
  expect(got.log).toContain('before');
  expect(got.log.endsWith('\n\nfirst of tmux\nlast of tmux\n')).toBe(true);
  expect(got.log).not.toContain('full-screen\n');

  for (const how of ['', 'fails']) {
    await answer(page, how);
    got = await saved(page, app);
    expect(got.message).toContain('Log saved: FILE. Of the full-screen program only the visible part was saved.');
    expect(got.log).toContain('full-screen');
  }

  // asked once while it runs
  await answer(page, 'held');
  await save(page);
  await save(page);
  await expect.poll(() => page.evaluate(() => window.asked)).toBe(1);
  await page.evaluate(() => window.release());
  await expect(id(page, 'toast').filter({ hasText: 'with the history of tmux' })).toHaveCount(1);
  expect(await page.evaluate(() => window.asked)).toBe(1);
});
