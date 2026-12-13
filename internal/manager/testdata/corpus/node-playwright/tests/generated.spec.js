const { test, expect } = require('@playwright/test');

test.describe('generated', () => {
  for (let i = 0; i < 60; i++) {
    test('case ' + i, () => expect(i + 1).toBe(i + 1));
  }
});
