import test from 'node:test';
import assert from 'node:assert/strict';
import { SIDEBAR_DEFAULT, SIDEBAR_MIN, SIDEBAR_STEP, SIDEBAR_RAIL, sidebarMax, sidebarWidth } from '../src/sidebar.js';

test('the sizes of the session list', () => {
  assert.deepEqual([SIDEBAR_DEFAULT, SIDEBAR_MIN, SIDEBAR_STEP, SIDEBAR_RAIL], [280, 200, 16, 40]);
});

test('the limit is 15 % of the window, never below the usual width', () => {
  for (const [window, max] of [[800, 280], [1200, 280], [1280, 280], [1873, 280], [1874, 281], [3440, 516]]) {
    assert.equal(sidebarMax(window), max, `window ${window}`);
  }
});

test('the stored width is shown within the limits', () => {
  for (const [stored, window, want] of [
    [0, 1280, 280], [0, 3440, 280], [150, 1280, 200], [200, 1280, 200], [230, 1280, 230],
    [900, 1280, 280], [900, 3440, 516], [400, 3440, 400],
  ]) {
    assert.equal(sidebarWidth(stored, window), want, `stored ${stored}, window ${window}`);
  }
});
