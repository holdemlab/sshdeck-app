// Security rules of the page sources.
import test from 'node:test';
import assert from 'node:assert/strict';
import { readdirSync, readFileSync } from 'node:fs';

const src = new URL('../src/', import.meta.url);
const files = readdirSync(src, { recursive: true }).filter((f) => /\.(m?js|css)$/.test(f));
// Only a comment that starts a line or follows a separator is removed, so that
// htm's closing tag <//> and "image/*" in a string do not hide the code after.
const comments = /(^|[\s;{}(),])(?:\/\*[\s\S]*?\*\/|\/\/.*$)/gm;
const code = (f) => readFileSync(new URL(f, src), 'utf8').replace(comments, '$1');

test('no HTML sinks, no eval, no web storage', () => {
  assert.ok(files.length > 10, 'sources not found');
  const banned = /innerHTML|outerHTML|insertAdjacentHTML|dangerouslySetInnerHTML|document\.write|\beval\(|new Function|localStorage|sessionStorage/;
  for (const f of files) assert.doesNotMatch(code(f), banned, f);
});

test('api.js and the prompt view log no values', () => {
  // only a console call with a single string literal is allowed
  const variable = /console\.\w+\((?!\s*(?:'[^'\n]*'|"[^"\n]*")\s*\))/;
  for (const f of files.filter((n) => n === 'api.js' || n.endsWith('PromptDialog.js'))) assert.doesNotMatch(code(f), variable, f);
  assert.ok(files.some((n) => n.endsWith('PromptDialog.js')), 'the prompt view');
});

test('terminal links are disabled', () => {
  assert.match(code('terminals.js'), /linkHandler/);
});

test('no remote content', () => {
  const page = readFileSync(new URL('../index.html', import.meta.url), 'utf8');
  for (const text of [page, ...files.map(code)]) assert.doesNotMatch(text, /(src|href)\s*=\s*["']https?:|@import\s+url\(\s*["']?https?:/);
});

// The only way to a browser is the OpenProject method, which takes no address.
test('the page opens no window and no address', () => {
  const banned = /\bwindow\s*(?:\?\.|\.)\s*open\b|\bBrowser\s*\.\s*OpenURL|\bimport\s*\{[^}]*\bBrowser\b[^}]*\}\s*from\s*['"]@wailsio\/runtime/;
  for (const f of files) assert.doesNotMatch(code(f), banned, f);
});

test('the safe-area insets are read once, in :root', () => {
  const uses = (text) => text.split('env(safe-area-inset-').length - 1;
  const css = code('styles.css');
  const root = [...css.matchAll(/(?:^|\})\s*:root\s*\{[^{}]*/g)].map((m) => m[0]).join('');
  assert.equal(uses(css), 4, 'every other rule uses --inset-*');
  assert.equal(uses(root), 4, 'all four are in :root');
});

// A new page drops what the old one left unlocked.
test('the backup is closed before the first boot', () => {
  const body = code('controller.js').match(/function start\(\) \{[\s\S]*?\n {2}\}/)?.[0];
  assert.ok(body, 'no start()');
  const close = body.indexOf('api.closeBackup().catch(');
  assert.ok(close >= 0 && close < body.indexOf('boot()'), body);
});

// The bundled fonts have names of their own, so that the default list, which
// begins with "JetBrains Mono" and "Fira Code", looks as it did.
test('eight @font-face rules declare the bundled fonts and nothing else', () => {
  const rules = files.flatMap((f) => [...code(f).matchAll(/@font-face\s*\{([^}]*)\}/g)].map(([, body]) => ({ f, body })));
  const got = rules.map(({ f, body }) => {
    assert.equal(f, 'styles.css');
    return Object.fromEntries(body.split(';').filter((d) => d.trim()).map((d) => {
      const at = d.indexOf(':');
      return [d.slice(0, at).trim(), d.slice(at + 1).trim()];
    }));
  });
  const want = [['Fira Code', 'FiraCode'], ['IBM Plex Mono', 'IBMPlexMono'], ['JetBrains Mono', 'JetBrainsMono'],
    ['Source Code Pro', 'SourceCodePro']].flatMap(([family, file]) => [['400', 'Regular'], ['700', 'Bold']]
    .map(([weight, face]) => ({
      'font-family': `"sshdeck ${family}"`, 'font-style': 'normal', 'font-weight': weight, 'font-display': 'block',
      src: `url("/fonts/${file}-${face}.woff2") format("woff2")`,
    })));
  const order = (a, b) => a.src.localeCompare(b.src);
  assert.deepEqual(got.sort(order), want.sort(order));
});

// The find window has no colours of its own: they follow the theme.
test('the styles of the find window take their colours from the theme', () => {
  const rules = [...code('styles.css').matchAll(/([^{}]*)\{([^{}]*)\}/g)]
    .filter(([, selector]) => /\.find(?![-\w])|\.find-columns|\.check\.off|\.ff-/.test(selector));
  for (const selector of ['.modal.find', '.find-columns', '.check.off']) {
    assert.ok(rules.some(([, s]) => s.includes(selector)), `no rule for ${selector}`);
  }
  for (const [, selector, block] of rules) {
    assert.doesNotMatch(block, /#[0-9a-f]{3,8}\b|\b(?:rgb|hsl)a?\(|(?<![-\w])(?:white|black|gray|grey|red|blue|green|teal|cyan)(?![-\w])/i, selector.trim());
  }
});
