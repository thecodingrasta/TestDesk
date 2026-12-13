package sourcescan

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCypressDefaultPatternFindsSpecsAtAnyDepthAndNothingElse(t *testing.T) {
	root := t.TempDir()
	writeSource(t, root, "cypress.config.js", "module.exports = { e2e: {} }\n")
	for _, rel := range []string{
		"cypress/e2e/a.cy.js", "cypress/e2e/deep/er/b.cy.ts", "cypress/e2e/c.cy.jsx", "cypress/e2e/d.cy.tsx",
		"cypress/e2e/notes.js", "cypress/e2e/a.spec.js", "cypress/support/e2e.js", "cypress/fixtures/x.cy.js",
		"node_modules/pkg/cypress/e2e/ghost.cy.js", "other/a.cy.js",
	} {
		writeSource(t, root, rel, "// spec\n")
	}
	got, err := ScanCypressSpecs(root)
	if err != nil {
		t.Fatal(err)
	}
	want := "cypress/e2e/a.cy.js,cypress/e2e/c.cy.jsx,cypress/e2e/d.cy.tsx,cypress/e2e/deep/er/b.cy.ts"
	if strings.Join(got.Specs, ",") != want || len(got.Warnings) != 0 {
		t.Fatalf("specs %v warnings %v", got.Specs, got.Warnings)
	}
}

func TestACustomStringSpecPatternIsUsedAndAnArrayToo(t *testing.T) {
	root := t.TempDir()
	writeSource(t, root, "cypress.config.ts", "export default { e2e: { specPattern: 'tests/**/*.e2e.ts' } }\n")
	writeSource(t, root, "tests/a/login.e2e.ts", "")
	writeSource(t, root, "tests/skip.cy.ts", "")
	writeSource(t, root, "cypress/e2e/ignored.cy.js", "")
	got, _ := ScanCypressSpecs(root)
	if strings.Join(got.Specs, ",") != "tests/a/login.e2e.ts" {
		t.Fatalf("string pattern: %v", got.Specs)
	}
	writeSource(t, root, "cypress.config.ts", "export default { e2e: { specPattern: [\"tests/**/*.e2e.ts\", 'extra/*.spec.js'] } }\n")
	writeSource(t, root, "extra/one.spec.js", "")
	got, _ = ScanCypressSpecs(root)
	if strings.Join(got.Specs, ",") != "extra/one.spec.js,tests/a/login.e2e.ts" {
		t.Fatalf("array pattern: %v", got.Specs)
	}
}

func TestWhatTheSpecListingCannotAccountForIsReported(t *testing.T) {
	for name, tc := range map[string]struct{ config, warning string }{
		"computed pattern": {"const p = pick(); module.exports = { e2e: { specPattern: p } }", "not a string literal"},
		"exclude":          {"module.exports = { e2e: { excludeSpecPattern: ['**/wip/**'] } }", "excludeSpecPattern"},
		"component":        {"module.exports = { e2e: {}, component: { devServer: {} } }", "component"},
	} {
		root := t.TempDir()
		writeSource(t, root, "cypress.config.js", tc.config)
		got, _ := ScanCypressSpecs(root)
		if !strings.Contains(strings.Join(got.Warnings, "|"), tc.warning) {
			t.Errorf("%s: warnings %v", name, got.Warnings)
		}
	}
	got, _ := ScanCypressSpecs(t.TempDir())
	if len(got.Warnings) != 1 || !strings.Contains(got.Warnings[0], "no cypress.config") {
		t.Errorf("a missing config is reported: %v", got.Warnings)
	}
}

func TestGlobsSupportDoubleStarBracesAndSingleStar(t *testing.T) {
	for glob, cases := range map[string]map[string]bool{
		"a/**/*.{js,ts}": {"a/x.js": true, "a/b/c/x.ts": true, "a/x.jsx": false, "b/a/x.js": false},
		"*.cy.js":        {"x.cy.js": true, "dir/x.cy.js": false},
		"spec?.js":       {"spec1.js": true, "spec12.js": false},
		"**/e2e/*.js":    {"e2e/a.js": true, "x/y/e2e/a.js": true, "x/e2e/n/a.js": false},
	} {
		re, err := compileGlob(glob)
		if err != nil {
			t.Fatal(err)
		}
		for path, want := range cases {
			if re.MatchString(path) != want {
				t.Errorf("%s vs %s: want %t", glob, path, want)
			}
		}
	}
	for _, bad := range []string{"a/{b,c", "a/b}"} {
		if _, err := compileGlob(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestTheCorpusCypressFixtureListsItsThreeSpecs(t *testing.T) {
	got, err := ScanCypressSpecs(filepath.Join("..", "manager", "testdata", "corpus", "node-cypress"))
	if err != nil {
		t.Fatal(err)
	}
	if _, statErr := os.Stat(filepath.Join("..", "manager", "testdata", "corpus", "node-cypress", "node_modules")); statErr == nil {
		t.Log("fixture has node_modules; it must be skipped")
	}
	if strings.Join(got.Specs, ",") != "cypress/e2e/math.cy.js,cypress/e2e/nested/deep.cy.js,cypress/e2e/other.cy.js" || len(got.Warnings) != 0 {
		t.Fatalf("%v %v", got.Specs, got.Warnings)
	}
}

func TestTheSupportFileIsFoundTheWayCypressFindsIt(t *testing.T) {
	for name, tc := range map[string]struct {
		files      map[string]string
		wantSuffix string // "" means no support file
		unresolved string
	}{
		"default e2e file":           {map[string]string{"cypress/support/e2e.js": "", "cypress.config.js": "module.exports = {}"}, "cypress/support/e2e.js", ""},
		"default typescript":         {map[string]string{"cypress/support/e2e.ts": ""}, "cypress/support/e2e.ts", ""},
		"no support file at all":     {map[string]string{"cypress.config.js": "module.exports = {}"}, "", ""},
		"explicitly disabled":        {map[string]string{"cypress/support/e2e.js": "", "cypress.config.js": "module.exports = { e2e: { supportFile: false } }"}, "", ""},
		"configured literal":         {map[string]string{"tests/setup.js": "", "cypress.config.js": "module.exports = { e2e: { supportFile: 'tests/setup.js' } }"}, "tests/setup.js", ""},
		"configured file is missing": {map[string]string{"cypress.config.js": "module.exports = { e2e: { supportFile: 'gone.js' } }"}, "", "does not exist"},
		"computed in the config":     {map[string]string{"cypress.config.js": "module.exports = { e2e: { supportFile: pick() } }"}, "", "not a string literal"},
		"set for two testing types":  {map[string]string{"cypress.config.js": "e2e: { supportFile: 'a.js' }, component: { supportFile: 'b.js' }"}, "", "more than once"},
	} {
		root := t.TempDir()
		for rel, text := range tc.files {
			writeSource(t, root, rel, text)
		}
		got := ResolveCypressSupport(root)
		if tc.wantSuffix == "" && got.Path != "" || tc.wantSuffix != "" && !strings.HasSuffix(got.Path, "/"+tc.wantSuffix) {
			t.Errorf("%s: path %q, want suffix %q", name, got.Path, tc.wantSuffix)
		}
		if tc.unresolved == "" && got.Unresolved != "" || tc.unresolved != "" && !strings.Contains(got.Unresolved, tc.unresolved) {
			t.Errorf("%s: unresolved %q, want %q", name, got.Unresolved, tc.unresolved)
		}
		if got.Path != "" && strings.Contains(got.Path, `\`) {
			t.Errorf("%s: the path must use forward slashes for the bundler: %q", name, got.Path)
		}
	}
}
