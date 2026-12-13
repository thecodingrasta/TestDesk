context('deep', () => {
  specify('is found in a subfolder', () => {
    cy.wrap(1).should('eq', 1);
  });
});