// The host key dialog. A prompt in the core's own wording is condensed; any
// other text is shown as it is, so nothing a server says gets hidden.
import { test, expect, id, open, prompt, typePassword, expectConnected, connect, sessionId, knownHost, visible }
  from './fixtures.mjs';
import { writeFile } from 'node:fs/promises';
import path from 'node:path';
import { messages } from '../src/i18n.js';

const FINGERPRINT = /SHA256:[A-Za-z0-9+/=]+/g;
const port = (addr) => addr.slice(addr.lastIndexOf(':') + 1);

async function expectCondensed(page, lang, hostPort) {
  await expect(prompt(page)).toHaveAttribute('data-kind', 'hostkey');
  await expect(prompt(page)).toContainText(hostPort);
  await expect(prompt(page)).toContainText('ED25519');
  await expect(prompt(page)).toContainText(messages[lang]['prompt.hostkeyHint']);
  const fingerprint = (await id(page, 'prompt-fingerprint').innerText()).trim();
  expect(fingerprint).toMatch(/^SHA256:[A-Za-z0-9+/=]+$/);
  const shown = await prompt(page).innerText();
  expect(shown.match(FINGERPRINT)).toEqual([fingerprint]);
  expect(shown).not.toMatch(/yes\/no|так\/ні|\?\s*$/m);
}

for (const lang of ['en', 'uk']) {
  test(`${lang}: host, key type and the fingerprint once, no yes/no question`, async ({ page }) => {
    // the jump host is asked about first, and it is not the session's address
    await page.evaluate(async ({ lang, host, port: p }) => {
      const api = window.sshdeckDebug.api;
      await api.saveSession({ oldId: '', folder: '', name: 'via', host, port: p, user: 'demo', jump: 'lab/hex' });
      const { settings } = await api.boot('en-US');
      await api.saveSettings({ ...settings, language: lang }, 'en-US');
    }, { lang, host: '127.0.0.1', port: Number(port(process.env.ECHO_ADDR)) });
    await page.reload();
    await expect(id(page, 'app')).toHaveAttribute('data-lang', lang);

    await open(page, 'via');
    await expectCondensed(page, lang, `127.0.0.1:${port(process.env.HEX_ADDR)}`);
    await id(page, 'prompt-ok').click();
    await typePassword(page);
    await expectCondensed(page, lang, `127.0.0.1:${port(process.env.ECHO_ADDR)}`);
    await id(page, 'prompt-ok').click(); // the answer is still accepted
    await typePassword(page);
    await expectConnected(page);
  });
}

const FP = 'SHA256:AbCdEfGhIjKlMnOpQrStUvWxYz0123456789+/abcde';
const EN = "The authenticity of host 'h.example:2222' can't be established.\r\n" +
  `ED25519 key fingerprint is ${FP}.\r\n` +
  'Are you sure you want to continue connecting (yes/no)? ';
const UK = "Справжність хоста 'h.example:2222' не підтверджено.\r\n" +
  `Відбиток ключа ED25519: ${FP}.\r\n` +
  'Продовжити підключення (yes/no, так/ні)? ';

const foreign = {
  'a line added after it': `${EN}\r\nThe administrator says: read this first`,
  'a line added before it': `Notice from the server\r\n${EN}`,
  'another question': EN.replace('(yes/no)? ', '(yes/no) and send your PIN? '),
  'an extra line inside the Ukrainian text': UK.replace('\r\nВідбиток', '\r\nУвага!\r\nВідбиток'),
  'its own wording': `Please confirm ${FP} (yes/no)?`,
};

// The dialog is given the prompt through the store, as an event would give it.
test('a prompt in any other wording is shown in full and unchanged', async ({ page }) => {
  await connect(page);
  const n = await sessionId(page);
  let promptId = 1000;
  const tidy = (s) => s.replace(/\r/g, '').trim();
  for (const [name, text] of Object.entries(foreign)) {
    await page.evaluate(({ id: tab, p }) => window.sshdeckDebug.store.dispatch({ type: 'tab/prompt', id: tab, prompt: p }),
      { id: n, p: { id: promptId++, text, echo: true, kind: 'hostkey' } });
    await expect.poll(async () => tidy(await id(page, 'prompt-text').innerText()), { message: name }).toBe(tidy(text));
  }
});

test('a changed host key leads to the known hosts in the settings', async ({ page, app }) => {
  const host = `[127.0.0.1]:${port(process.env.ECHO_ADDR)}`;
  await writeFile(path.join(app.data, 'known_hosts'), knownHost(host), { mode: 0o600 });
  await open(page, 'lab/echo');
  await visible(page, 'btn-known-hosts').click();
  await expect(id(page, 'dlg-settings')).toHaveAttribute('data-section', 'hosts');
  await expect(id(page, 'settings-tab-hosts')).toHaveAttribute('aria-selected', 'true');
  await expect(id(page, 'settings-tab-hosts')).toBeInViewport({ ratio: 0.9 });
  await expect(id(page, 'known-host-row')).toHaveAttribute('data-host', host);
});
