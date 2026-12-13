describe('other', () => {
  it('passes', () => {
    cy.wrap('ok').should('eq', 'ok');
  });
  it('passes too', () => {
    cy.wrap(true).should('be.true');
  });
  // Titles built at run time: a source reader cannot know them.
  [1, 2].forEach((n) => {
    it(`generated ${n}`, () => {
      cy.wrap(n).should('be.greaterThan', 0);
    });
  });
});

describe.skip('a skipped suite', () => {
  it('inside the skipped suite', () => {});
});