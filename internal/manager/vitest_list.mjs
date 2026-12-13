import { createRequire } from 'node:module';
import { writeFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { pathToFileURL } from 'node:url';

// Lists every test Vitest collects, including it.skip, it.todo and test.skip.
// `vitest list` leaves those out, but collection does not run any test body,
// so the same API the exact-selection launcher uses can enumerate all of them.
const [report] = process.argv.slice(1);
if (!report) throw new Error('Vitest listing is missing its report path');
const require = createRequire(resolve(process.cwd(), 'package.json'));
const { version } = require('vitest/package.json');
if (!/^4\./.test(version)) throw new Error(`Skipped-test listing currently requires Vitest 4; found ${version}`);
const { createVitest } = await import(pathToFileURL(require.resolve('vitest/node')).href);
const ctx = await createVitest('test', { watch: false, run: true, reporters: [] });
try {
  await ctx.standalone();
  const specifications = await ctx.globTestSpecifications();
  if (typeof ctx.collectTests !== 'function') throw new Error('This Vitest version cannot collect tests without running them');
  const tests = [];
  if (specifications.length > 0) {
    const collected = await ctx.collectTests(specifications);
    if (collected.unhandledErrors.length) throw new Error('Vitest collection reported an unhandled error');
    for (const module of collected.testModules) {
      if (module.errors().length || [...module.children.allSuites()].some(suite => suite.errors().length)) {
        throw new Error(`Vitest collection reported an error in ${module.moduleId}`);
      }
      for (const test of module.children.allTests()) {
        tests.push({
          name: test.fullName,
          file: module.moduleId,
          projectName: test.project.name || '',
          line: test.location ? test.location.line : 0,
          mode: (test.options && test.options.mode) || 'run',
        });
      }
    }
  }
  writeFileSync(report, JSON.stringify(tests));
} finally {
  await ctx.close();
}
