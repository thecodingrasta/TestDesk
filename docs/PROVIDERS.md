# Test providers

TestDesk provides built-in provider templates for common runners plus a configurable provider schema for bespoke commands. A provider template or automatic detection path is not, by itself, proof of broad compatibility across every framework version and operating system.

## Compatibility

| Tool | Ecosystem | Discovery | Single-test run | Tested with |
| --- | --- | --- | --- | --- |
| Go test | Go | Yes | Yes | Unit tests and manager flows in CI |
| .NET (xUnit, NUnit, MSTest) | C#, F#, .NET | Yes | Yes | Real `dotnet test` projects in CI on Windows, Linux and macOS |
| Playwright | Node.js | Yes, per test | Yes | A real Playwright fixture in the corpus |
| Vitest | JavaScript, TypeScript | Yes, including `it.skip` and `it.todo` (Vitest 4) | Vitest 4 only | A real Vitest 4 fixture in CI |
| Jest | JavaScript, TypeScript | Yes, per test | Yes, per test | A real Jest fixture in CI |
| pytest | Python | Yes | Yes | A real pytest fixture in the corpus |
| Cargo test | Rust | Yes, including doc tests | Standard libtest targets and doc tests | Real Cargo fixtures in CI |
| Maven, Gradle | Java (JUnit 4 and 5) | Read from the test sources, per method | Yes, per method | Real Maven and Gradle fixtures in the corpus |
| Cypress | Web end-to-end | Yes, per test (Cypress 13 and 16 checked) | Yes, per test | A real Cypress 16 fixture in the corpus |
| Custom script or executable | Any | Configurable | Configurable | Configurable |

"Tested in CI" means the real-provider job runs on Windows, Linux and macOS (Intel and Apple silicon) with the tool versions pinned in `scripts/prepare_provider_tests.py`. Other versions of a tool may work; they haven't been checked. The macOS jobs have never run on a real runner for the Maven, Gradle and Cypress fixtures yet, so treat those combinations as unverified until a CI run says otherwise.

## Discovery accuracy

TestDesk shows the number of tests the tool itself lists. `internal/manager/testdata/corpus` holds ten real projects (Go, .NET, Node.js, Python, Rust and Java) whose expected counts were taken from each tool's own listing. `TESTDESK_REAL_CORPUS=1 go test ./internal/manager -run TestCorpus -count=1 -timeout 50m -v` discovers and runs them and fails on any difference. CI runs the same command. A second corpus test runs one test of each project on its own and requires that only the selected test changes.

| Fixture | Listed | Passed / failed / skipped | Limit |
| --- | --- | --- | --- |
| Go with a `TestMain` gate | 19 | 16 / 2 / 1 | The gated package is reported as a warning |
| .NET (xUnit and NUnit) | 30 | 25 / 3 / 2 | Needs the .NET 10 SDK |
| Jest | 133 | 130 / 2 / 1 | Loads every test file to list its tests (see below) |
| Vitest | 133 | 130 / 2 / 1 | Needs Vitest 4 to include `it.skip` and `it.todo` |
| Playwright | 138 | 134 / 2 / 2 | |
| pytest | 105 | 101 / 2 / 2 | Uses the project's `.venv` when present |
| Cargo | 54 | 50 / 3 / 1 | A doc test is selected by a fragment of its name |
| Maven (JUnit 4 and 5) | 12 | 9 / 1 / 2 | Read from sources; 16 test cases at run time |
| Gradle (JUnit 4 and 5) | 12 | 6 / 1 / 2, 3 unknown | Read from sources; see Gradle below |
| Cypress | 10 | 7 / 1 / 2 | Loads each spec to list its tests (see below) |

Go lists a package even when its `TestMain` exits non-zero. TestDesk keeps those names and shows the package as a warning. A package that fails to build, or lists nothing, is an error and keeps the previous catalog.

For .NET, `dotnet test` and `dotnet build` need an SDK. If the `dotnet` on `PATH` has only runtimes, TestDesk uses `DOTNET_ROOT`, then a `PATH` entry with an SDK, then the standard install locations (for example `~/.dotnet`).

Whole-provider Playwright and pytest runs execute as a single process, and each result is matched by identity from the report. A test the report does not mention stays `unknown`.

Vitest's built-in selection isolates one project, file and case. It needs Vitest 4 and fails closed on other major versions.

### How each framework is listed

- **Jest** lists individual tests. Jest cannot list tests directly, so TestDesk runs it once with a test-name pattern that matches nothing (`--testNamePattern="(?!)"`): Jest loads every test file and registers its tests but runs none of them, and its JSON report names all of them. Code outside a test body still runs (module-level code and `describe` callbacks), exactly as in a normal run; `beforeAll`/`afterAll` hooks do not. A file that fails to load keeps one whole-file entry and is reported as a warning. One test runs with an anchored `--testNamePattern`. Two tests with the same full name in one file cannot be selected apart, so they stay in the catalog and share an outcome.
- **Vitest** adds the tests `vitest list` leaves out. `it.skip`, `test.skip` and `it.todo` tests never run, but Vitest 4 still collects them, and collection executes no test body. They are listed once and settle as skipped. With an older Vitest the extra step is skipped silently and the list is what `vitest list` returns.
- **Cargo** lists doc tests with `cargo test --doc -- --list`. rustdoc splits its test arguments on whitespace, so `--exact` never matches a doc test and a multi-word name becomes several unrelated filters. A doc test therefore runs with one whitespace-free fragment of its name (the item path, or the file for crate-level docs), and its result is picked by exact name from what ran. If the fragment also matches a neighbour, that neighbour runs too but never changes this test's outcome.
- **Maven and Gradle** cannot list tests, so TestDesk reads `src/test/java` in every module, applies Surefire's default class-name filter for Maven (`Test*`, `*Test`, `*Tests`, `*TestCase`), and follows `extends` and `implements` inside the scanned sources so inherited tests are listed under the class that runs them. An entry is a test method: a parameterized, repeated or dynamic test is one entry (its invocations only exist at run time) and its outcome is the worst of its invocations. One test runs with `-Dtest=Class#method` (Maven) or `--tests Class.method` (Gradle) in its own module. The scan does not see Kotlin or TestNG sources, tests inherited from classes outside the scanned trees, or a Surefire `<includes>` configuration (a warning says so). Results are matched to methods by class and name; a result that cannot be attributed to exactly one method settles nothing and is noted in the run log. Gradle reports an invocation of a templated test by its display name alone (`[1] 1`, `repetition 1 of 2`), so after a whole-provider run a class with several templated methods leaves them `unknown` until each is run on its own.
- **Cypress** lists individual tests, found by Cypress itself rather than by reading the source. Cypress has no listing mode and no way to select a test, but Mocha has registered every test by the time a root-level `before` hook runs. TestDesk therefore runs `cypress run` once with a generated support file (passed with `--config supportFile=...`, so the project is not modified) whose first hook records each spec's tests and marks them all pending. A pending test runs no hook and no body, so none of the project's own code executes. Because the specs are loaded for real, tests generated in a loop or with computed titles are found, which a source reader cannot do, and `it.skip` and `describe.skip` tests are found and shown as skipped. One test runs with the same file marking every other test pending. The generated file loads the project's own support file afterwards, so its commands still apply. Spec files come from Cypress's default pattern or a string literal `specPattern` (the config is not executed, so a computed pattern, `excludeSpecPattern` and component specs are reported as warnings). If the support file cannot be determined (a computed or repeated `supportFile`), or a spec fails to load, that spec keeps one whole-spec entry and a warning says so. Cypress omits pending tests from its reports, so a pending test is settled from what its spec declares, and only once the spec is known to have run. Two tests with the same titles in one spec cannot be selected apart, so they stay in the catalog and share an outcome. Checked with Cypress 13.17.0 and 16.5.1 on Windows and Linux; other versions need the same `Cypress.mocha` API.

The built-in .NET provider performs a second, no-build discovery pass to distinguish NUnit case identities from other adapters. For a solution with mixed adapters, it also identifies the owning project. If a project contains both NUnit and another adapter, generated targeted commands use NUnit's `DiscoveryMethod=Legacy` setting so its current filter parser does not reject the other adapter's case filter. If identities or project ownership cannot be matched unambiguously, discovery reports an error and retains that provider's previous catalog. Identical selectors within a provider cannot be targeted individually. Customized discovery and run commands remain under the provider author's control. Real-project tests cover individual xUnit and NUnit parameterized cases in separate and shared projects with NUnit adapter 4.5.0, on the .NET 8 and 10 runtimes with the .NET 10 SDK. Other adapter versions need their own check.

Multi-target .NET runs can report the same case name once per target framework. TestDesk counts each report record as an execution, but marks catalog entries with indistinguishable identities as unknown for that run instead of assigning an outcome to an arbitrary entry.

---

## Add support for another tool

If your test tool is not in the table, a custom provider can run it today (see [the schema](#provider-configuration-schema)), and [CONTRIBUTING.md](../CONTRIBUTING.md#add-support-for-a-test-tool) describes how to turn that into a built-in provider with a corpus project, so its counts are checked against the tool's own.

## Report compatibility

If you use a tool the table marks as untested, or a version it doesn't list, telling us how it went helps everyone:

1. Add your project in TestDesk (**Projects**, or `testdesk_project_add` over MCP).
2. Review the detected providers in `testdesk.json`. Detection looks for a project's own configuration, in one pass over the folder. It skips hidden folders and folders of dependencies or build output (`node_modules`, `vendor`, `bin`, `obj`, `target`, `dist`, `build`, `artifacts` and `TestResults`), so a provider whose only configuration sits in one of those is not detected. Add it to `testdesk.json` by hand.
3. Discover and run tests from the UI or through your agent.
4. Open a [compatibility report](https://github.com/thecodingrasta/TestDesk/issues/new?template=compatibility_report.yml), or send a pull request. See [CONTRIBUTING.md](../CONTRIBUTING.md).

---
## Provider Configuration Schema

Each provider in `testdesk.json` is configured with clear, reproducible command definitions:

```json
{
  "version": 1,
  "name": "My Project",
  "workspace": ".testdesk",
  "providers": [
    {
      "id": "unit-tests",
      "name": "Unit Tests",
      "kind": "go-test",
      "layer": "unit",
      "root": ".",
      "enabled": true,
      "discover": {
        "command": {
          "exe": "go",
          "args": ["test", "-json", "./...", "-list", "."],
          "timeoutSeconds": 120
        },
        "parser": "go-json-list"
      },
      "run": {
        "all": {
          "exe": "go",
          "args": ["test", "./...", "-json"],
          "timeoutSeconds": 1800
        },
        "test": {
          "exe": "go",
          "args": ["test", "{{test.goPackage}}", "-run", "^{{test.selector}}$", "-json"],
          "timeoutSeconds": 900
        }
      },
      "results": {"format": "go-json", "path": ""},
      "tags": ["core", "fast"]
    }
  ]
}
```

The Go discovery stream supplies a package identity for each test. After upgrading an older generated Go provider, rediscover before selecting an existing test: older catalog entries do not contain the package needed to target it safely. Custom provider commands are preserved. Selected Go benchmarks run with `-bench` in their owning package; successful results require measurement output and a successful package result.

The built-in Cargo provider builds test artifacts and lists each standard libtest target separately. Selected runs specify the package and target and use an exact case name; they require a matching case result, so a zero-match exit is not treated as a pass. Rediscover after upgrading an older generated provider: old catalog entries lack the target identity. Custom Cargo commands are preserved and require their own selection and result-evidence review. Documentation tests are discovered separately (see below) and run with a name fragment instead of `--exact`. Custom harnesses, additional target types and platforms have not been qualified; unsupported artifact kinds or nonstandard listings fail discovery rather than replacing the prior catalog.

### Discovery parsers

A parser turns the discovery command's output into tests: `lines` (one test name per line), `go-list` and `go-json-list`, `dotnet-list`, `playwright-list`, `vitest-json`, `pytest-collect`, `cargo-list`, and `none`.

Two parsers need no discovery command:
- `junit-source` - reads JUnit tests from `src/test/java` (Maven, Gradle)
- `cypress-specs` - lists Cypress spec files, then lists each spec's tests by loading it

### Result Formats
TestDesk supports structured parsing for:
- `go-json` - Standard Go test streaming JSON
- `vitest-json` - Vitest JSON reporter
- `junit` - Standard JUnit XML test reports
- `trx` - .NET Visual Studio test result format
- `trx-dir` - TRX reports in a directory
- `cargo-text` - Standard libtest text results
- `junit-dir` - JUnit XML files in a result directory
- `junit-modules` - the JUnit XML reports of every Maven or Gradle module below the provider root, ignoring reports written before the run started
- `none` - Keep process status without structured result parsing

## Version-specific selection

Vitest built-in targeted execution uses the version 4 programmatic API to select one file, named project and collected case. Other major versions fail closed. Generated Jest commands use exact file paths and named-project selection; they require the configured JUnit reporter and report identity. Customized commands remain the provider author's responsibility. Python Playwright is not auto-detected by the Node.js Playwright template; configure it as a custom provider.
