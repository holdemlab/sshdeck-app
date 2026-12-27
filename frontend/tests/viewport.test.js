import test from 'node:test';
import assert from 'node:assert/strict';
import { createKeyboardMeter } from '../src/viewport.js';

// One meter, as in the app: the calls depend on the ones before.
test('the keyboard overlap is measured against the tallest viewport at this width', () => {
  const meter = createKeyboardMeter();
  const steps = [
    // width, innerHeight, offsetTop, height, overlap
    [393, 851, 0, 851, 0],
    [393, 851, 0, 500, 351], // only the visual viewport shrinks
    [393, 500, 0, 500, 351], // the layout viewport shrinks too
    [393, 851, 120, 500, 231],
    [393, 851, 0, 850.6, 0],
    [851, 393, 0, 393, 0], // rotated: start again
    [851, 393, 0, 200, 193],
  ];
  steps.forEach(([width, innerHeight, offsetTop, height, want], i) => {
    assert.equal(meter.measure({ width, innerHeight, offsetTop, height }), want, `step ${i + 1}`);
  });
});
