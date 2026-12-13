import { createRequire } from 'node:module';
import { resolve } from 'node:path';

// Runs the project's own Jest with exactly the arguments it is given.
//
// A test-name pattern is a regular expression full of characters that a Windows
// command shim (npx.cmd) re-interprets, so it cannot safely travel through one.
// Starting Jest from Node passes every argument through untouched, on every OS.
//
// This file must be run as a script (node jest-run.mjs ...), never with
// `node --eval`: Jest forks workers with the parent's Node options.
const require = createRequire(resolve(process.cwd(), 'package.json'));
let bin;
try {
  bin = require.resolve('jest/bin/jest');
} catch {
  throw new Error('Jest is not installed in this project; run the project\'s dependency install first');
}
process.argv = [process.argv[0], bin, ...process.argv.slice(2)];
require(bin);
