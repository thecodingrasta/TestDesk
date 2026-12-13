import { describe, it, expect } from 'vitest';
import { add } from '../src/math.js';

describe('math', () => {
  describe('add', () => {
    describe('integers', () => {
      it('adds positives', () => expect(add(2, 3)).toBe(5));
      it('adds zero', () => expect(add(7, 0)).toBe(7));
      it('adds negatives', () => expect(add(-1, -2)).toBe(-3));
    });
  });
  it.skip('is skipped on purpose', () => {});
  it('intentionally fails: wrong sum', () => expect(add(1, 1)).toBe(99));
  it('naïve café 日本語 name', () => expect(add(1, 2)).toBe(3));
});

describe.each([[1, 1, 2], [2, 3, 5], [10, 5, 15]])('table %i + %i', (a, b, expected) => {
  it('equals the expected sum', () => expect(add(a, b)).toBe(expected));
});

it.each([[1, 2], [3, 4]])('each row %i %i', (a, b) => expect(add(a, b)).toBeGreaterThan(0));