const { test, expect } = require('@playwright/test');

test.describe('math', () => {
  test('adds positives', () => expect(2 + 3).toBe(5));
});
