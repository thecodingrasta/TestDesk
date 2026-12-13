import { describe, it, expect } from 'vitest';
import { add } from '../src/math.js';

describe('generated', () => {
  for (let i = 0; i < 120; i++) {
    it('case ' + i, () => expect(add(i, 1)).toBe(i + 1));
  }
});
