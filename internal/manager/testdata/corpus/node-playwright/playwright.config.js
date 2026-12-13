const { defineConfig } = require('@playwright/test');

// Two projects, so every test is listed once per project, as in real suites.
module.exports = defineConfig({
  testDir: './tests',
  projects: [{ name: 'alpha' }, { name: 'beta' }],
});
