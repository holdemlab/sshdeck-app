import test from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';

// The Appearance section has no colours of its own: they follow the theme.
test('the styles of the appearance section take their colours from the theme', () => {
  const css = readFileSync(new URL('../src/styles.css', import.meta.url), 'utf8').replace(/\/\*[\s\S]*?\*\//g, '');
  const rules = [...css.matchAll(/([^{}]*)\{([^{}]*)\}/g)]
    .filter(([, selector]) => /\.appearance-|\.block-head|\.settings-tab|\.modal\.settings|\.scheme-|\.matrix-|\.theme-note/.test(selector));
  assert.ok(rules.some(([, s]) => /\.appearance-|\.block-head/.test(s)), 'no rule for the blocks');
  for (const part of ['.scheme-', '.matrix-']) assert.ok(rules.some(([, s]) => s.includes(part)), `no rule for ${part}`);
  for (const [, selector, block] of rules) {
    assert.doesNotMatch(block, /#[0-9a-f]{3,8}\b|\b(?:rgb|hsl)a?\(|(?<![-\w])(?:white|black|gray|grey|red|blue|green|teal|cyan)(?![-\w])/i, selector.trim());
  }
});
