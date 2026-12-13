const { test, expect } = require('@playwright/test');

test.describe('math', () => {
  test.describe('add', () => {
    test.describe('integers', () => {
      test('adds positives', () => expect(2 + 3).toBe(5));
      test('adds zero', () => expect(7 + 0).toBe(7));
    });
  });
  test.skip('is skipped on purpose', () => {});
  test('intentionally fails: wrong sum', () => expect(1 + 1).toBe(99));
  test('naïve café 日本語 name', () => expect(1 + 2).toBe(3));
});

for (const [a, b, sum] of [[1, 1, 2], [2, 3, 5], [10, 5, 15]]) {
  test(`table ${a} + ${b}`, () => expect(a + b).toBe(sum));
}