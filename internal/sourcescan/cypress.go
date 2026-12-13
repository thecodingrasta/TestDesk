package sourcescan

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// DefaultCypressSpecPattern is Cypress's own default for end-to-end specs.
const DefaultCypressSpecPattern = "cypress/e2e/**/*.cy.{js,jsx,ts,tsx}"

// CypressSpecs is the outcome of ScanCypressSpecs.
type CypressSpecs struct {
	// Specs are spec file paths relative to the root, with forward slashes.
	Specs    []string
	Warnings []string
}

var (
	configNames        = []string{"cypress.config.js", "cypress.config.cjs", "cypress.config.mjs", "cypress.config.ts"}
	specPatternLiteral = regexp.MustCompile("specPattern\\s*:\\s*(?:\\[([^\\]]*)\\]|([\"'`])([^\"'`]*)[\"'`])")
	quotedString       = regexp.MustCompile("[\"'`]([^\"'`]+)[\"'`]")
)

// ScanCypressSpecs lists the end-to-end spec files of the Cypress project at
// root. Cypress has no way to list specs or tests, so this applies the spec
// pattern: Cypress's default, or a string literal given as specPattern in the
// config file. The config file is not executed, so a computed pattern, an
// excludeSpecPattern and component testing are reported as warnings instead.
func ScanCypressSpecs(root string) (CypressSpecs, error) {
	var result CypressSpecs
	configPath, config := "", ""
	for _, name := range configNames {
		if data, err := os.ReadFile(filepath.Join(root, name)); err == nil {
			configPath, config = name, string(data)
			break
		}
	}
	patterns := []string{DefaultCypressSpecPattern}
	if configPath == "" {
		result.Warnings = append(result.Warnings, "no cypress.config file at the provider root; Cypress's default spec pattern was used")
	} else {
		if match := specPatternLiteral.FindStringSubmatch(config); match != nil {
			var custom []string
			if match[3] != "" {
				custom = []string{match[3]}
			} else {
				for _, quoted := range quotedString.FindAllStringSubmatch(match[1], -1) {
					custom = append(custom, quoted[1])
				}
			}
			if len(custom) > 0 {
				patterns = custom
			}
		} else if strings.Contains(config, "specPattern") {
			result.Warnings = append(result.Warnings, "specPattern in "+configPath+" is not a string literal, so Cypress's default spec pattern was used")
		}
		if strings.Contains(config, "excludeSpecPattern") {
			result.Warnings = append(result.Warnings, "excludeSpecPattern is not applied")
		}
		if strings.Contains(config, "component:") || strings.Contains(config, "component :") {
			result.Warnings = append(result.Warnings, "component test specs are not listed")
		}
	}
	matchers := make([]*regexp.Regexp, 0, len(patterns))
	for _, pattern := range patterns {
		compiled, err := compileGlob(strings.TrimPrefix(filepath.ToSlash(pattern), "./"))
		if err != nil {
			return CypressSpecs{}, fmt.Errorf("spec pattern %q: %w", pattern, err)
		}
		matchers = append(matchers, compiled)
	}
	err := filepath.WalkDir(root, func(current string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			if current != root && skippedDirs[entry.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		rel, relErr := filepath.Rel(root, current)
		if relErr != nil {
			return nil
		}
		slash := filepath.ToSlash(rel)
		for _, matcher := range matchers {
			if matcher.MatchString(slash) {
				result.Specs = append(result.Specs, slash)
				break
			}
		}
		return nil
	})
	if err != nil {
		return CypressSpecs{}, err
	}
	sort.Strings(result.Specs)
	return result, nil
}

// compileGlob turns a glob into an anchored regular expression. It supports
// "**" (any number of directories), "*", "?" and "{a,b}" alternatives, which is
// what Cypress spec patterns use.
func compileGlob(glob string) (*regexp.Regexp, error) {
	var out strings.Builder
	out.WriteString("^")
	braces := 0
	runes := []rune(glob)
	for i := 0; i < len(runes); i++ {
		switch r := runes[i]; r {
		case '*':
			if i+1 < len(runes) && runes[i+1] == '*' {
				i++
				if i+1 < len(runes) && runes[i+1] == '/' {
					i++
					out.WriteString("(?:.*/)?")
				} else {
					out.WriteString(".*")
				}
			} else {
				out.WriteString("[^/]*")
			}
		case '?':
			out.WriteString("[^/]")
		case '{':
			braces++
			out.WriteString("(?:")
		case '}':
			if braces == 0 {
				return nil, fmt.Errorf("unbalanced }")
			}
			braces--
			out.WriteString(")")
		case ',':
			if braces > 0 {
				out.WriteString("|")
			} else {
				out.WriteString(",")
			}
		default:
			out.WriteString(regexp.QuoteMeta(string(r)))
		}
	}
	if braces != 0 {
		return nil, fmt.Errorf("unbalanced {")
	}
	out.WriteString("$")
	return regexp.Compile(out.String())
}

var (
	supportFileLiteral = regexp.MustCompile("supportFile\\s*:\\s*(false|[\"'`][^\"'`]*[\"'`])")
	supportDefaults    = []string{"cypress/support/e2e.js", "cypress/support/e2e.jsx", "cypress/support/e2e.ts", "cypress/support/e2e.tsx"}
)

// CypressSupport is the project's own support file, which TestDesk's generated
// support file loads so the project's commands and hooks still apply.
type CypressSupport struct {
	// Path is the absolute path with forward slashes, or empty when the project
	// has no support file.
	Path string
	// Unresolved explains why the support file could not be determined. The
	// config file is not executed, so only a single literal is understood.
	Unresolved string
}

// ResolveCypressSupport finds the end-to-end support file the way Cypress does:
// the configured supportFile, or the default cypress/support/e2e file.
func ResolveCypressSupport(root string) CypressSupport {
	config, configName := "", ""
	for _, name := range configNames {
		if data, err := os.ReadFile(filepath.Join(root, name)); err == nil {
			config, configName = string(data), name
			break
		}
	}
	absolute := func(relative string) string {
		return filepath.ToSlash(filepath.Join(root, filepath.FromSlash(relative)))
	}
	matches := supportFileLiteral.FindAllStringSubmatch(config, -1)
	switch {
	case len(matches) > 1:
		return CypressSupport{Unresolved: "supportFile appears more than once in " + configName}
	case len(matches) == 0 && strings.Contains(config, "supportFile"):
		return CypressSupport{Unresolved: "supportFile in " + configName + " is not a string literal"}
	case len(matches) == 1:
		if matches[0][1] == "false" {
			return CypressSupport{}
		}
		relative := strings.Trim(matches[0][1], "\"'`")
		if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(relative))); err != nil {
			return CypressSupport{Unresolved: "the configured supportFile " + relative + " does not exist"}
		}
		return CypressSupport{Path: absolute(relative)}
	}
	for _, candidate := range supportDefaults {
		if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(candidate))); err == nil {
			return CypressSupport{Path: absolute(candidate)}
		}
	}
	return CypressSupport{}
}
