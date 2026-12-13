describe('math', () => {
  describe('add', () => {
    it('adds positives', () => {
      cy.wrap(2 + 3).should('eq', 5);
    });
    it('adds zero', () => {
      cy.wrap(7 + 0).should('eq', 7);
    });
  });
  it.skip('is skipped on purpose', () => {});
  it('intentionally fails: wrong sum', () => {
    cy.wrap(1 + 1).should('eq', 99);
  });
});