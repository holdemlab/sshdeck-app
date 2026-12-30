// Fixtures and page helpers. Only the public UI surface is
// used: data-testid values, data-* attributes and window.sshdeckDebug.
import { test as base, expect } from '@playwright/test';
import { spawn } from 'node:child_process';
import { generateKeyPairSync, randomInt } from 'node:crypto';
import { mkdtemp, mkdir, readFile, readdir, rm, writeFile } from 'node:fs/promises';
import net from 'node:net';
import os from 'node:os';
import path from 'node:path';
import { messages } from '../src/i18n.js';

export { expect };
export const PASSWORD = process.env.SSH_PASSWORD;

export function freePort() {
  return new Promise((resolve, reject) => {
    const s = net.createServer();
    // Below the ports a system gives to outgoing connections: one of those
    // could be taken again before the app listens on it.
    s.once('error', (err) => (err.code === 'EADDRINUSE' ? resolve(freePort()) : reject(err)));
    s.listen(randomInt(20000, 32000), '127.0.0.1', () => {
      const { port } = s.address();
      s.close(() => resolve(port));
    });
  });
}

const split = (addr) => ({ host: addr.slice(0, addr.lastIndexOf(':')), port: Number(addr.slice(addr.lastIndexOf(':') + 1)) });

function entry(name, addr, extra = '') {
  const { host, port } = split(addr);
  return `      - name: ${name}\n        host: ${host}\n        port: ${port}\n        user: demo\n${extra}`;
}

async function seedYaml() {
  const dead = `127.0.0.1:${await freePort()}`;
  const forward = await freePort();
  return 'folders:\n  - name: lab\n    sessions:\n' +
    entry('echo', process.env.ECHO_ADDR) +
    entry('hex', process.env.HEX_ADDR) +
    entry('dead', dead) +
    entry('silent', process.env.SILENT_ADDR) +
    entry('fwd', process.env.ECHO_ADDR, `        forwards: ["L ${forward}:127.0.0.1:1"]\n`) +
    entry('public', process.env.ECHO_ADDR, '        forwards: ["D 192.0.2.1:1080"]\n');
}

async function filesUnder(dir) {
  const out = [];
  for (const e of await readdir(dir, { withFileTypes: true, recursive: true })) {
    if (e.isFile()) out.push(path.join(e.parentPath, e.name));
  }
  return out;
}

async function startApp(home, extra) {
  for (let attempt = 0; ; attempt++) {
    const port = await freePort();
    let log = '';
    const child = spawn(process.env.APP_BIN, [], {
      cwd: home,
      env: {
        PATH: process.env.PATH, HOME: home, XDG_CONFIG_HOME: path.join(home, '.config'),
        XDG_STATE_HOME: path.join(home, '.local', 'state'), SHELL: '/bin/sh', LANG: 'C', LC_ALL: 'C',
        WAILS_SERVER_PORT: String(port), ...extra,
      },
      stdio: ['ignore', 'pipe', 'pipe'],
    });
    child.stdout.on('data', (d) => { log += d; });
    child.stderr.on('data', (d) => { log += d; });
    const exited = new Promise((resolve) => child.once('exit', resolve));
    const url = `http://localhost:${port}`;
    const deadline = Date.now() + 15_000;
    while (child.exitCode === null && Date.now() < deadline) {
      try {
        if ((await fetch(`${url}/health`)).ok) return { child, exited, url, log: () => log };
      } catch { /* not listening yet */ }
      await new Promise((r) => setTimeout(r, 25));
    }
    child.kill('SIGKILL');
    await exited;
    if (attempt > 0) throw new Error(`the app did not start:\n${log}`);
  }
}

// One sshdeck process in its own temporary directory. pickDir is what the
// file picker reads (the first file by name), saveDir is where a save dialog
// writes; with save 'offer' there is no dialog, as on Android. folderDir is what
// the folder dialog answers; without unpack it is canceled.
async function makeApp(seed, save, testInfo, fonts = '', update = '', settings = '', find = '', pick = '', unpack = true) {
  const tmp = await mkdtemp(path.join(os.tmpdir(), 'sshdeck-ui-'));
  const home = path.join(tmp, 'home');
  const data = path.join(home, '.config', 'sshdeck-app');
  const pickDir = path.join(tmp, 'pick');
  const saveDir = path.join(tmp, 'save');
  const folderDir = path.join(tmp, 'unpack');
  // where the server build writes the address it would open in a browser
  const opened = path.join(tmp, 'opened.log');
  for (const dir of [data, pickDir, saveDir, folderDir]) await mkdir(dir, { recursive: true, mode: 0o700 });
  const source = path.join(home, '.config', 'sshdeck', 'sessions.yaml');
  const sourceText = 'sessions:\n  - name: from-tui\n    host: tui.example\n';
  if (seed === 'lab') await writeFile(path.join(data, 'sessions.yaml'), await seedYaml(), { mode: 0o600 });
  if (seed === 'inherit') {
    await writeFile(path.join(data, 'sessions.yaml'),
      'folders:\n  - name: team\n    user: deploy\n    color: red\n    sessions:\n      - name: web\n        host: web.example\n',
      { mode: 0o600 });
  }
  if (seed === 'jump') {
    await writeFile(path.join(data, 'sessions.yaml'),
      'folders:\n  - name: lab\n    jump: gate\n    sessions:\n      - name: own\n        host: own.example\n' +
      'sessions:\n  - name: gate\n    host: gate.example\n', { mode: 0o600 });
  }
  if (seed === 'import') {
    await mkdir(path.dirname(source), { recursive: true });
    await writeFile(source, sourceText);
  }
  if (settings) await writeFile(path.join(data, 'settings.yaml'), settings, { mode: 0o600 });
  // a find of the test's own, ahead of the system's
  const bin = path.join(tmp, 'bin');
  if (find) {
    await mkdir(bin);
    await writeFile(path.join(bin, 'find'), `#!/bin/sh\n${find}\n`, { mode: 0o700 });
  }
  const env = {
    SSHDECK_APP_PICK_DIR: pickDir, SSHDECK_APP_SAVE_DIR: saveDir, SSHDECK_APP_OPEN_LOG: opened, ...(save === 'offer' ? { SSHDECK_APP_SAVE: 'offer' } : {}),
    ...(fonts ? { SSHDECK_APP_FONTS: fonts } : {}),
    ...(update ? { SSHDECK_APP_UPDATE: update } : {}),
    ...(find ? { PATH: `${bin}:${process.env.PATH}` } : {}),
    ...(pick ? { SSHDECK_APP_PICK: pick } : {}),
    ...(unpack ? { SSHDECK_APP_FOLDER_DIR: folderDir } : {}),
  };
  let app = await startApp(home, env);
  const quit = async () => {
    app.child.kill('SIGTERM');
    const kill = setTimeout(() => app.child.kill('SIGKILL'), 3000);
    await app.exited;
    clearTimeout(kill);
  };
  // restart: the same data directory, a new process at a new address.
  const restart = async () => {
    await quit();
    app = await startApp(home, env);
    return app.url;
  };
  const stop = async () => {
    await quit();
    if (testInfo.status !== testInfo.expectedStatus) await testInfo.attach('app.log', { body: app.log() });
    // No password on disk, nothing written outside the data directory.
    for (const file of await filesUnder(home)) {
      if (file === source) expect(await readFile(file, 'utf8')).toBe(sourceText);
      else expect(file.startsWith(data + path.sep), `written outside the data directory: ${file}`).toBe(true);
      expect((await readFile(file, 'utf8')).includes(PASSWORD), `password in ${file}`).toBe(false);
    }
    await rm(tmp, { recursive: true, force: true });
  };
  return { url: app.url, home, data, bin, pickDir, saveDir, folderDir, opened, restart, stop };
}

export const test = base.extend({
  // seed: 'lab' is the standard tree; 'empty' has no sessions.yaml; 'import'
  // has none either but sshdeck has one; 'inherit' has a folder with a user, 'jump' one with a jump
  // host.
  seed: ['lab', { option: true }],
  save: ['dialog', { option: true }],
  // fonts: the installed fonts the app reports, comma-separated; '' is a
  // device that has no list.
  fonts: ['', { option: true }],
  // update: '<mode>:<version>' for the fake updater of the server build, mode
  // 'self', 'manual', 'package' (installs through the package manager),
  // 'dismiss' (the password window is closed) or 'fail' (the package manager
  // fails), an empty version meaning up to date; '' is a build that cannot
  // update itself.
  update: ['', { option: true }],
  // settings: the text of a settings.yaml that is there before the app starts
  settings: ['', { option: true }],
  // find: the body of an sh script that stands in for find; '' is the system's
  find: ['', { option: true }],
  // pick: 'temp' makes the file picker hand out temporary copies, as on
  // Android; '' is a desktop dialog, whose files are the user's own.
  pick: ['', { option: true }],
  // unpack: false makes the folder dialog answer as when it is canceled.
  unpack: [true, { option: true }],
  app: async ({ seed, save, fonts, update, settings, find, pick, unpack }, use, testInfo) => {
    const app = await makeApp(seed, save, testInfo, fonts, update, settings, find, pick, unpack);
    await use(app);
    await app.stop();
  },
  // another(seed) starts a second app: another device.
  another: async ({}, use, testInfo) => {
    const started = [];
    await use(async (seed) => {
      started.push(await makeApp(seed, 'dialog', testInfo));
      return started.at(-1);
    });
    for (const app of started) await app.stop();
  },
  page: async ({ page, app }, use) => {
    const errors = [];
    page.on('pageerror', (e) => errors.push(String(e)));
    await load(page, app.url);
    await use(page);
    expect(errors, 'uncaught errors in the page').toEqual([]);
  },
});

export async function load(page, url) {
  await page.goto(url);
  await expect(page.getByTestId('app')).toBeVisible();
  await page.waitForFunction(() => window.sshdeckDebug);
}

// openSettings opens the dialog, at its first section unless another is named:
// general, appearance, hotkeys, connection, security, hosts or about.
export async function openSettings(page, section) {
  await sidebar(page);
  await page.getByTestId('btn-settings').click();
  await expect(page.getByTestId('dlg-settings')).toBeVisible();
  if (section) await settingsSection(page, section);
}

// closeDrawer: on a phone the drawer that led to a dialog stays open after it;
// only activating or connecting closes it.
export async function closeDrawer(page) {
  const scrim = page.locator('.scrim');
  if (await scrim.count()) await scrim.click({ position: { x: 380, y: 400 } });
  await expect(scrim).toHaveCount(0);
}

export async function settingsSection(page, section) {
  await page.getByTestId(`settings-tab-${section}`).click();
  await expect(page.getByTestId(`settings-panel-${section}`)).toBeVisible();
}

// knownHost is a known_hosts line with a new ed25519 key.
export function knownHost(host) {
  const part = (bytes) => Buffer.concat([Buffer.from([0, 0, 0, bytes.length]), bytes]);
  const der = generateKeyPairSync('ed25519').publicKey.export({ type: 'spki', format: 'der' });
  const blob = Buffer.concat([part(Buffer.from('ssh-ed25519')), part(der.subarray(-32))]);
  return `${host} ssh-ed25519 ${blob.toString('base64')}\n`;
}

// calls lists the bound methods the page calls from now on.
export function calls(page) {
  const out = [];
  page.on('request', (r) => {
    if (r.url().endsWith('/wails/runtime')) out.push(r.postDataJSON()?.args?.methodName?.split('.').pop());
  });
  return out;
}

export const id = (page, testid) => page.getByTestId(testid);
export const visible = (page, testid) => page.getByTestId(testid).filter({ visible: true });
export const isPhone = (testInfo) => testInfo.project.name === 'phone';
export const row = (page, sessionId) => page.locator(`[data-testid="row-session"][data-id="${sessionId}"]`);
export const folder = (page, p) => page.locator(`[data-testid="row-folder"][data-path="${p}"]`);
export const tabs = (page) => id(page, 'tab');
export const activeTab = (page) => page.locator('[data-testid="tab"][data-active="true"]');
export const prompt = (page) => id(page, 'dlg-prompt');
export const overlay = (page) => visible(page, 'overlay');

// inViewport tells whether an element is at least partly on screen.
const onScreen = (locator) => locator.evaluate((el) => {
  const r = el.getBoundingClientRect();
  return r.width > 0 && r.right > 1 && r.left < innerWidth - 1 && getComputedStyle(el).visibility !== 'hidden';
});

// sidebar makes the tree reachable: on a phone it is a drawer.
export async function sidebar(page) {
  if ((await id(page, 'app').getAttribute('data-layout')) !== 'phone') return;
  const bar = id(page, 'sidebar');
  if (!(await bar.count()) || !(await onScreen(bar))) await id(page, 'btn-drawer').click();
  await expect(bar).toBeInViewport({ ratio: 0.9 });
}

export async function open(page, sessionId) {
  await sidebar(page);
  await row(page, sessionId).click();
}

export async function rowAction(page, locator, action) {
  await sidebar(page);
  await locator.hover();
  await locator.getByTestId('row-menu').click();
  await id(page, action).click();
}

export async function addMenu(page, item) {
  await sidebar(page);
  await id(page, 'btn-add').click();
  await id(page, item).click();
}

export async function trustHost(page) {
  await expect(prompt(page)).toHaveAttribute('data-kind', 'hostkey');
  await expect(id(page, 'prompt-fingerprint')).toHaveText(/SHA256:[A-Za-z0-9+/=]+/);
  await id(page, 'prompt-ok').click();
}

export async function typePassword(page, password = PASSWORD) {
  await expect(prompt(page)).toHaveAttribute('data-kind', 'secret');
  const input = id(page, 'prompt-input');
  await expect(input).toHaveAttribute('type', 'password');
  await expect(input).toHaveAttribute('autocomplete', 'off');
  await input.fill(password);
  await input.press('Enter');
}

export async function sessionId(page) {
  await expect(activeTab(page)).toHaveCount(1);
  return Number(await activeTab(page).getAttribute('data-id'));
}

export const buffer = (page, n) => page.evaluate((i) => window.sshdeckDebug.bufferText(i), n);

export async function expectBuffer(page, n, text, options) {
  await expect.poll(() => buffer(page, n), options).toContain(text);
}

export async function expectConnected(page) {
  await expect(activeTab(page)).toHaveAttribute('data-state', 'connected');
  await expect(overlay(page)).toHaveCount(0);
  return sessionId(page);
}

// connect opens a session of the standard tree and logs in for the first time.
export async function connect(page, configId = 'lab/echo') {
  await open(page, configId);
  await trustHost(page);
  await typePassword(page);
  const n = await expectConnected(page);
  await expectBuffer(page, n, configId.endsWith('hex') ? 'ready' : 'welcome');
  return n;
}

export async function type(page, text) {
  await visible(page, 'terminal').click();
  await page.keyboard.type(text);
}

export async function confirm(page) {
  await expect(id(page, 'dlg-confirm')).toBeVisible();
  await id(page, 'confirm-ok').click();
  await expect(id(page, 'dlg-confirm')).toHaveCount(0);
}

// sessionAction runs an action of the active session: a button in the tab bar
// on a desktop, an entry of the "more" menu on a phone.
export async function sessionAction(page, testInfo, testid) {
  if (isPhone(testInfo)) await id(page, 'more').click();
  await id(page, testid).click();
}

// expectNoFindEntry: the tab in front offers no file search beside its actions,
// neither in the tab bar nor, on a phone, in the menu of it.
export async function expectNoFindEntry(page, testInfo) {
  if (isPhone(testInfo)) {
    await id(page, 'more').click();
    await expect(page.getByRole('menuitem').first()).toBeVisible();
  }
  await expect(id(page, 'menu-find-files')).toHaveCount(0);
  if (isPhone(testInfo)) await page.keyboard.press('Escape');
}

// The Keys dialog.
export const keyRow = (page, name) => page.locator(`[data-testid="key-row"][data-name="${name}"]`);
export const listKeys = (page) => page.evaluate(() => window.sshdeckDebug.api.keys());
export const newPrivateKey = () => generateKeyPairSync('ed25519',
  { privateKeyEncoding: { type: 'pkcs8', format: 'pem' }, publicKeyEncoding: { type: 'spki', format: 'pem' } }).privateKey;

export async function openKeys(page) {
  await sidebar(page);
  await id(page, 'btn-keys').click();
  await expect(id(page, 'dlg-keys')).toBeVisible();
}

// closeModal presses the close button in the header of a dialog.
export async function closeModal(page, testid) {
  await id(page, testid).getByRole('button', { name: messages.en['common.close'], exact: true }).first().click();
  await expect(id(page, testid)).toHaveCount(0);
}

// askThenConfirm checks a destructive action: cancel keeps the row, confirm
// removes it.
export async function askThenConfirm(page, trigger, gone) {
  await trigger.click();
  await expect(id(page, 'dlg-confirm')).toBeVisible();
  await id(page, 'confirm-cancel').click();
  await expect(id(page, 'dlg-confirm')).toHaveCount(0);
  await expect(gone).toHaveCount(1);
  await trigger.click();
  await confirm(page);
  await expect(gone).toHaveCount(0);
}

const literally = (text) => new RegExp(text.replace(/[.*+?^${}()|[\]\\]/g, '\\$&'));

// expectFieldError: the message is on screen and tied to its field with
// aria-describedby.
export async function expectFieldError(page, testid, key) {
  const text = messages.en[key];
  await expect(id(page, testid)).toHaveAttribute('aria-describedby', /\S/);
  await expect(id(page, testid)).toHaveAccessibleDescription(literally(text));
  await expect(page.getByText(text).first()).toBeVisible();
}

export async function expectNoFieldError(page, testid, key) {
  await expect(id(page, testid)).not.toHaveAccessibleDescription(literally(messages.en[key]));
}

// The buffer as one line, what the program got written to it, and a paste.
export const joined = async (page, n) => (await buffer(page, n)).replace(/\n/g, '');
export const write = (page, n, data) => page.evaluate(([i, d]) => window.sshdeckDebug.api.write(i, d), [n, data]);
export const paste = (page, text) => visible(page, 'terminal').locator('textarea').evaluate((el, value) => {
  const clipboardData = new DataTransfer();
  clipboardData.setData('text/plain', value);
  el.dispatchEvent(new ClipboardEvent('paste', { clipboardData, bubbles: true, cancelable: true }));
}, text);
