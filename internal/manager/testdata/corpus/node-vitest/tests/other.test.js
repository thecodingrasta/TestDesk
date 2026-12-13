import { describe, it, expect } from 'vitest';
import { add } from '../src/math.js';

describe('math', () => {
  it('adds positives', () => expect(add(2, 3)).toBe(5));
  it('intentionally fails: other file', () => expect(add(2, 2)).toBe(99));
});