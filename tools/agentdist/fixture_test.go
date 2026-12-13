package main

import (
	"encoding/json"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// fixtureRepository copies exactly the files the distribution tooling reads
// into a scratch repository, so tests can break one thing at a time and watch
// the validators object. Images are replaced with empty files because only
// their existence is checked.
func fixtureRepository(t *testing.T) string {
	t.Helper()
	source := repositoryRoot(t)
	target := t.TempDir()
	for _, directory := range []string{"agent-distribution", ".claude-plugin", ".cursor-plugin", ".github/plugin"} {
		copyTree(t, filepath.Join(source, filepath.FromSlash(directory)), filepath.Join(target, filepath.FromSlash(directory)))
	}
	for _, file := range []string{"LICENSE", "wails.json", "go.mod", "internal/mcp/server.go", "internal/mcp/v1.go", "cmd/testdesk/main.go"} {
		copyFile(t, filepath.Join(source, filepath.FromSlash(file)), filepath.Join(target, filepath.FromSlash(file)))
	}
	var metadata struct {
		VisualAssets []string `json:"visualAssets"`
		Screenshots  []string `json:"screenshots"`
	}
	readJSON(t, filepath.Join(target, "agent-distribution", "testdesk", "marketplace-metadata.json"), &metadata)
	for _, asset := range append(metadata.VisualAssets, metadata.Screenshots...) {
		writeFixture(t, target, asset, "")
	}
	return target
}

func copyTree(t *testing.T, from string, to string) {
	t.Helper()
	err := filepath.WalkDir(from, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		relative, _ := filepath.Rel(from, path)
		destination := filepath.Join(to, relative)
		if entry.IsDir() {
			return os.MkdirAll(destination, 0o755)
		}
		copyFile(t, path, destination)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func copyFile(t *testing.T, from string, to string) {
	t.Helper()
	in, err := os.Open(from)
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	if err = os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		t.Fatal(err)
	}
	out, err := os.Create(to)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = io.Copy(out, in); err != nil {
		t.Fatal(err)
	}
	if err = out.Close(); err != nil {
		t.Fatal(err)
	}
}

func readFixture(t *testing.T, root string, relative string) string {
	t.Helper()
	body, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(relative)))
	if err != nil {
		t.Fatal(err)
	}
	return string(body)
}

func writeFixture(t *testing.T, root string, relative string, body string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(relative))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func readJSON(t *testing.T, path string, into interface{}) {
	t.Helper()
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(body, into); err != nil {
		t.Fatal(err)
	}
}

// replaceInFixture fails the test when the text to replace is absent, so a
// mutation that silently changed nothing cannot make a negative test pass.
func replaceInFixture(t *testing.T, root string, relative string, old string, replacement string) {
	t.Helper()
	body := readFixture(t, root, relative)
	if !strings.Contains(body, old) {
		t.Fatalf("%s does not contain %q", relative, old)
	}
	writeFixture(t, root, relative, strings.Replace(body, old, replacement, 1))
}

// setFixtureVersion rewrites one version field to a value that cannot match the
// release, whatever version the repository currently carries.
func setFixtureVersion(t *testing.T, root string, relative string, key string, value string) {
	t.Helper()
	body := readFixture(t, root, relative)
	pattern := regexp.MustCompile(`("` + regexp.QuoteMeta(key) + `"\s*:\s*)"[^"]*"`)
	if !pattern.MatchString(body) {
		t.Fatalf("%s has no %q field", relative, key)
	}
	writeFixture(t, root, relative, pattern.ReplaceAllString(body, `${1}"`+value+`"`))
}

func editFixtureJSON(t *testing.T, root string, relative string, edit func(map[string]interface{})) {
	t.Helper()
	var document map[string]interface{}
	readJSON(t, filepath.Join(root, filepath.FromSlash(relative)), &document)
	edit(document)
	body, err := json.MarshalIndent(document, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	writeFixture(t, root, relative, string(body)+"\n")
}

const (
	definitionPath = "agent-distribution/testdesk/agentdist.json"
	pluginRoot     = "agent-distribution/testdesk/plugin"
	adapterRoot    = "agent-distribution/testdesk/adapters"
)

func TestFixtureRepositoryStartsValid(t *testing.T) {
	root := fixtureRepository(t)
	if err := validateDistribution(root); err != nil {
		t.Fatalf("the scratch repository must validate before any mutation: %v", err)
	}
}

// Each case breaks one rule in a valid distribution and expects validation to
// name it. They are the negative controls for the release gate: a validator
// that stopped checking a rule would let a broken plugin ship.
func TestValidationRejectsEachBrokenDistributionRule(t *testing.T) {
	skill := pluginRoot + "/skills/testdesk-guide/SKILL.md"
	tests := []validationCase{
		{"plugin version drifts from the definition", func(t *testing.T, r string) {
			setFixtureVersion(t, r, pluginRoot+"/plugin.json", "version", "9.9.9")
		}, "plugin manifest must target"},
		{"plugin manifest has an unknown field", func(t *testing.T, r string) {
			replaceInFixture(t, r, pluginRoot+"/plugin.json", `"license"`, `"surprise": true, "license"`)
		}, "invalid plugin manifest"},
		{"MCP server uses a URL instead of stdio", func(t *testing.T, r string) {
			replaceInFixture(t, r, pluginRoot+"/mcp.json", `"command": "testdesk",`, `"command": "testdesk", "url": "https://example.test",`)
		}, "valid stdio command"},
		{"MCP command is a path", func(t *testing.T, r string) {
			replaceInFixture(t, r, pluginRoot+"/mcp.json", `"command": "testdesk"`, `"command": "/usr/bin/testdesk"`)
		}, "valid stdio command"},
		{"MCP server sets a reserved variable", func(t *testing.T, r string) {
			replaceInFixture(t, r, pluginRoot+"/mcp.json", `"args"`, `"env": {"PLUGIN_ROOT": "x"}, "args"`)
		}, "reserved environment variable"},
		{"MCP env value uses an unsupported placeholder", func(t *testing.T, r string) {
			replaceInFixture(t, r, pluginRoot+"/mcp.json", `"args"`, `"env": {"HOME_DIR": "${HOME}"}, "args"`)
		}, "unsupported placeholder"},
		{"MCP argument uses an unsupported placeholder", func(t *testing.T, r string) {
			replaceInFixture(t, r, pluginRoot+"/mcp.json", `"args": ["mcp"]`, `"args": ["${HOME}"]`)
		}, "unsupported placeholder"},
		{"MCP working directory escapes the plugin", func(t *testing.T, r string) {
			replaceInFixture(t, r, pluginRoot+"/mcp.json", `"args"`, `"cwd": "../elsewhere", "args"`)
		}, "unsupported cwd"},
		{"MCP server name is not a slug", func(t *testing.T, r string) {
			replaceInFixture(t, r, pluginRoot+"/mcp.json", `"testdesk": {`, `"Test Desk": {`)
		}, "server name"},
		{"MCP configuration declares no servers", func(t *testing.T, r string) {
			editFixtureJSON(t, r, pluginRoot+"/mcp.json", func(m map[string]interface{}) { m["mcpServers"] = map[string]interface{}{} })
		}, "at least one server"},
		{"the root licence is missing", func(t *testing.T, r string) {
			if err := os.Remove(filepath.Join(r, "LICENSE")); err != nil {
				t.Fatal(err)
			}
		}, "required package license"},
		{"wails product version is behind the release", func(t *testing.T, r string) {
			setFixtureVersion(t, r, "wails.json", "productVersion", "0.0.1")
		}, "info.productVersion"},
		{"wails.json is not JSON", func(t *testing.T, r string) { writeFixture(t, r, "wails.json", "{") }, "parse wails.json"},
		{"marketplace metadata names another plugin", func(t *testing.T, r string) {
			replaceInFixture(t, r, "agent-distribution/testdesk/marketplace-metadata.json", `"pluginId": "testdesk"`, `"pluginId": "other"`)
		}, "must match the portable manifest"},
		{"marketplace metadata loses its keywords", func(t *testing.T, r string) {
			editFixtureJSON(t, r, "agent-distribution/testdesk/marketplace-metadata.json", func(m map[string]interface{}) { m["keywords"] = []interface{}{} })
		}, "requires identity"},
		{"a screenshot path climbs out of the repository", func(t *testing.T, r string) {
			replaceInFixture(t, r, "agent-distribution/testdesk/marketplace-metadata.json", "docs/assets/screenshots/manager-overview.png", "../manager-overview.png")
		}, "repository-relative"},
		{"a screenshot does not exist", func(t *testing.T, r string) {
			replaceInFixture(t, r, "agent-distribution/testdesk/marketplace-metadata.json", "docs/assets/screenshots/manager-overview.png", "docs/assets/screenshots/missing.png")
		}, "marketplace asset"},
		{"the GitHub marketplace lists a different plugin", func(t *testing.T, r string) {
			replaceInFixture(t, r, ".github/plugin/marketplace.json", `"name": "testdesk",`, `"name": "other",`)
		}, "does not list plugin"},
		{"the GitHub marketplace points at the wrong folder", func(t *testing.T, r string) {
			replaceInFixture(t, r, ".github/plugin/marketplace.json", `"source": "agent-distribution/testdesk/plugin"`, `"source": "agent-distribution/other"`)
		}, "must point to"},
		{"the GitHub marketplace source is not a string", func(t *testing.T, r string) {
			replaceInFixture(t, r, ".github/plugin/marketplace.json", `"source": "agent-distribution/testdesk/plugin"`, `"source": {"github": "x"}`)
		}, "relative source directory"},
		{"the GitHub marketplace has no plugins", func(t *testing.T, r string) {
			editFixtureJSON(t, r, ".github/plugin/marketplace.json", func(m map[string]interface{}) { m["plugins"] = []interface{}{} })
		}, "stable name, owner, and plugin list"},
		{"the GitHub marketplace repeats a plugin", func(t *testing.T, r string) {
			editFixtureJSON(t, r, ".github/plugin/marketplace.json", func(m map[string]interface{}) {
				plugins := m["plugins"].([]interface{})
				m["plugins"] = append(plugins, plugins[0])
			})
		}, "invalid or duplicate plugin"},
		{"the Claude marketplace lists nothing", func(t *testing.T, r string) {
			editFixtureJSON(t, r, ".claude-plugin/marketplace.json", func(m map[string]interface{}) { m["plugins"] = []interface{}{} })
		}, "Claude Code marketplace"},
		{"the Cursor marketplace is missing", func(t *testing.T, r string) {
			if err := os.Remove(filepath.Join(r, ".cursor-plugin", "marketplace.json")); err != nil {
				t.Fatal(err)
			}
		}, "Cursor marketplace"},
		{"a skill names a tool that is not registered", func(t *testing.T, r string) {
			appendFixture(t, r, skill, "\nCall testdesk_not_a_tool first.\n")
		}, "unregistered MCP tool"},
		{"a skill uses a CLI command that does not exist", func(t *testing.T, r string) {
			appendFixture(t, r, skill, "\nRun testdesk-cli nosuchcommand now.\n")
		}, "undeclared CLI command"},
		{"a skill does not match its folder", func(t *testing.T, r string) {
			replaceInFixture(t, r, skill, "name: testdesk-guide", "name: another-name")
		}, "match its directory"},
		{"a skill has no frontmatter", func(t *testing.T, r string) {
			writeFixture(t, r, skill, "# no frontmatter\n\nbody\n\nmore\n")
		}, "frontmatter"},
		{"a skill has an unsupported frontmatter field", func(t *testing.T, r string) {
			replaceInFixture(t, r, skill, "license: GPL-3.0", "colour: blue")
		}, "unsupported or empty frontmatter field"},
		{"a skill is far too long", func(t *testing.T, r string) {
			appendFixture(t, r, skill, strings.Repeat("filler line\n", 600))
		}, "keep the main instructions under 500"},
		{"a skill points at a resource that is missing", func(t *testing.T, r string) {
			appendFixture(t, r, skill, "\nSee `references/not-there.md`.\n")
		}, "missing resource"},
		{"a skill folder has an invalid name", func(t *testing.T, r string) {
			writeFixture(t, r, pluginRoot+"/skills/Bad_Name/SKILL.md", "---\nname: Bad_Name\ndescription: x\n---\nbody\n")
		}, "invalid or duplicate skill directory"},
		{"a skills file sits where a skill folder belongs", func(t *testing.T, r string) {
			writeFixture(t, r, pluginRoot+"/skills/stray.md", "x")
		}, "must be a regular directory"},
		{"a published skill copy is stale", func(t *testing.T, r string) {
			appendFixture(t, r, adapterRoot+"/cursor/skills/testdesk-guide/SKILL.md", "\nstale\n")
		}, "missing or stale"},
		{"a published skill copy has an extra file", func(t *testing.T, r string) {
			writeFixture(t, r, adapterRoot+"/claude-code/skills/testdesk-guide/extra.md", "x")
		}, "published skills tree has"},
		{"a published source has no README", func(t *testing.T, r string) {
			if err := os.Remove(filepath.Join(r, filepath.FromSlash(adapterRoot+"/cursor/README.md"))); err != nil {
				t.Fatal(err)
			}
		}, "requires README.md"},
		{"a published source README is blank", func(t *testing.T, r string) {
			writeFixture(t, r, adapterRoot+"/cursor/README.md", "  \n")
		}, "must not be empty"},
		{"a published licence copy is stale", func(t *testing.T, r string) {
			appendFixture(t, r, adapterRoot+"/cursor/LICENSE", "\nedited\n")
		}, "notice LICENSE is stale"},
		{"a published licence copy is missing", func(t *testing.T, r string) {
			if err := os.Remove(filepath.Join(r, filepath.FromSlash(adapterRoot+"/claude-code/LICENSE"))); err != nil {
				t.Fatal(err)
			}
		}, "requires notice LICENSE"},
		{"the Cursor manifest drifts in version", func(t *testing.T, r string) {
			editFixtureJSON(t, r, adapterRoot+"/cursor/.cursor-plugin/plugin.json", func(m map[string]interface{}) { m["version"] = "9.9.9" })
		}, "Cursor plugin manifest must have"},
		{"the Claude manifest has an unknown field", func(t *testing.T, r string) {
			editFixtureJSON(t, r, adapterRoot+"/claude-code/.claude-plugin/plugin.json", func(m map[string]interface{}) { m["surprise"] = true })
		}, "invalid Claude Code plugin manifest"},
		{"a native MCP server command has a space", func(t *testing.T, r string) {
			replaceInFixture(t, r, adapterRoot+"/claude-code/.mcp.json", `"command": "testdesk"`, `"command": "test desk"`)
		}, "invalid server"},
		{"the Antigravity logo is missing", func(t *testing.T, r string) {
			if err := os.Remove(filepath.Join(r, filepath.FromSlash(adapterRoot+"/antigravity/assets/logo.png"))); err != nil {
				t.Fatal(err)
			}
		}, "logo asset"},
		{"the Antigravity manifest loses its prompts", func(t *testing.T, r string) {
			editFixtureJSON(t, r, adapterRoot+"/antigravity/.antigravity-plugin/plugin.json", func(m map[string]interface{}) { m["suggestedPrompts"] = []interface{}{} })
		}, "suggestedPrompts"},
		{"the Antigravity prompts include a blank", func(t *testing.T, r string) {
			editFixtureJSON(t, r, adapterRoot+"/antigravity/.antigravity-plugin/plugin.json", func(m map[string]interface{}) { m["suggestedPrompts"] = []interface{}{"ok", " "} })
		}, "empty entries"},
		{"the OpenCode server is remote", func(t *testing.T, r string) {
			editFixtureJSON(t, r, adapterRoot+"/opencode/opencode.json", func(m map[string]interface{}) {
				for _, server := range m["mcp"].(map[string]interface{}) {
					server.(map[string]interface{})["type"] = "remote"
				}
			})
		}, "invalid local server"},
		{"the VS Code server is not stdio", func(t *testing.T, r string) {
			editFixtureJSON(t, r, adapterRoot+"/vscode-copilot/.vscode/mcp.json", func(m map[string]interface{}) {
				for _, server := range m["servers"].(map[string]interface{}) {
					server.(map[string]interface{})["type"] = "http"
				}
			})
		}, "invalid stdio server"},
		{"the Kiro MCP file is empty", func(t *testing.T, r string) {
			editFixtureJSON(t, r, adapterRoot+"/kiro/mcp.json", func(m map[string]interface{}) { m["mcpServers"] = map[string]interface{}{} })
		}, "at least one server"},
		{"an adapter packages invalid JSON", func(t *testing.T, r string) {
			writeFixture(t, r, adapterRoot+"/kiro/extra.json", "{")
		}, "invalid JSON"},
		{"an MCP tool registration disappears", func(t *testing.T, r string) {
			path := "internal/mcp/v1.go"
			body := readFixture(t, r, path)
			pattern := regexp.MustCompile(`"name":\s+"testdesk_capabilities"`)
			if !pattern.MatchString(body) {
				t.Fatal("registration not found")
			}
			writeFixture(t, r, path, pattern.ReplaceAllString(body, `"name": "renamed_capabilities"`))
		}, "found 23 MCP tool registrations"},
		{"a contract example uses the wrong type", func(t *testing.T, r string) {
			replaceInFixture(t, r, "agent-distribution/testdesk/contracts.json", `"limit": 50, "offset": 0}`, `"limit": "fifty", "offset": 0}`)
		}, "contract"},
		{"a contract example names an unknown field", func(t *testing.T, r string) {
			replaceInFixture(t, r, "agent-distribution/testdesk/contracts.json", `"testdesk_guide": {}`, `"testdesk_guide": {"bogus": 1}`)
		}, "contract"},
		{"the CLI help constant cannot be found", func(t *testing.T, r string) {
			replaceInFixture(t, r, "cmd/testdesk/main.go", "const cliUsage =", "const renamedUsage =")
		}, "cliUsage"},
	}
	checkValidationCases(t, tests)
}

// validationCase breaks one rule in a valid distribution and names the text the
// resulting error must contain.
type validationCase struct {
	name   string
	mutate func(t *testing.T, root string)
	want   string
}

// checkValidationCases runs each case against its own copy of the repository.
func checkValidationCases(t *testing.T, tests []validationCase) {
	t.Helper()
	// Skills are edited in the canonical tree and then published by the sync-skills
	// task. Doing the same here lets the skill rules be reached; without it the
	// published-copy check would fail first and hide them.
	for index := range tests {
		if strings.HasPrefix(tests[index].name, "a skill") {
			inner := tests[index].mutate
			tests[index].mutate = func(t *testing.T, root string) {
				inner(t, root)
				def, err := loadDefinition(root)
				if err == nil {
					err = syncPublishedSkills(root, def, true)
				}
				if err != nil {
					t.Fatal(err)
				}
			}
		}
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			root := fixtureRepository(t)
			test.mutate(t, root)
			err := validateDistribution(root)
			if err == nil {
				t.Fatalf("a distribution with this defect validated cleanly")
			}
			if !strings.Contains(err.Error(), test.want) {
				t.Fatalf("error %q does not mention %q", err, test.want)
			}
		})
	}
}
func appendFixture(t *testing.T, root string, relative string, extra string) {
	t.Helper()
	writeFixture(t, root, relative, readFixture(t, root, relative)+extra)
}

func TestDefinitionRejectsEachMalformedField(t *testing.T) {
	tests := []struct {
		name string
		edit func(m map[string]interface{})
		want string
	}{
		{"unknown schema", func(m map[string]interface{}) { m["schemaVersion"] = 2 }, "unsupported agentdist schemaVersion"},
		{"version is not semver", func(m map[string]interface{}) { m["defaultVersion"] = "latest" }, "invalid defaultVersion"},
		{"licence has padding", func(m map[string]interface{}) { m["license"] = " GPL-3.0" }, "without surrounding whitespace"},
		{"plugin root climbs", func(m map[string]interface{}) { m["pluginRoot"] = "../plugin" }, "local relative paths"},
		{"contract examples are absolute", func(m map[string]interface{}) { m["contractExamples"] = "/etc/passwd" }, "contractExamples"},
		{"MCP source climbs", func(m map[string]interface{}) { m["mcpRegistrationSource"] = "internal/mcp/server.go,../x.go" }, "MCP registration source path"},
		{"CLI source climbs", func(m map[string]interface{}) { m["cliHelpSource"] = "../main.go" }, "CLI source path"},
		{"marketplace path climbs", func(m map[string]interface{}) { m["githubMarketplace"] = "../m.json" }, "githubMarketplace"},
		{"MCP count without a count", func(m map[string]interface{}) { m["expectedMcpTools"] = 0 }, "declared together"},
		{"CLI name without a name", func(m map[string]interface{}) { m["cliName"] = "" }, "CLI help source, constant"},
		{"no targets", func(m map[string]interface{}) { m["targets"] = []interface{}{} }, "must declare targets"},
		{"licence file in a folder", func(m map[string]interface{}) { m["licenseFiles"] = []interface{}{"docs/LICENSE"} }, "root-level"},
		{"duplicate target", func(m map[string]interface{}) {
			targets := m["targets"].([]interface{})
			m["targets"] = append(targets, targets[0])
		}, "duplicate target id"},
		{"bad archive name", func(m map[string]interface{}) {
			m["targets"].([]interface{})[0].(map[string]interface{})["archive"] = "Not An Archive"
		}, "archive name"},
		{"bad executable path", func(m map[string]interface{}) {
			m["targets"].([]interface{})[0].(map[string]interface{})["executableFiles"] = []interface{}{"../run.sh"}
		}, "executable file path"},
		{"unknown field", func(m map[string]interface{}) { m["surprise"] = true }, "parse distribution definition"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			root := fixtureRepository(t)
			editFixtureJSON(t, root, definitionPath, test.edit)
			_, err := loadDefinition(root)
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("loadDefinition = %v, want %q", err, test.want)
			}
		})
	}

	root := fixtureRepository(t)
	for _, config := range []string{"/absolute.json", "../outside.json", "missing/agentdist.json"} {
		if _, err := loadDefinitionAt(root, config); err == nil {
			t.Errorf("config path %q was accepted", config)
		}
	}
	writeFixture(t, root, definitionPath, readFixture(t, root, definitionPath)+"{}")
	if _, err := loadDefinition(root); err == nil || !strings.Contains(err.Error(), "trailing") {
		t.Fatalf("trailing JSON was accepted: %v", err)
	}
}

func TestSyncSkillsRefreshesGeneratedCopiesAndNeverGuesses(t *testing.T) {
	root := fixtureRepository(t)
	def, err := loadDefinition(root)
	if err != nil {
		t.Fatal(err)
	}
	if err = syncPublishedSkills(root, def, false); err != nil {
		t.Fatalf("an in-sync repository needs no changes: %v", err)
	}

	stale := adapterRoot + "/cursor/skills/testdesk-guide/SKILL.md"
	canonical := readFixture(t, root, pluginRoot+"/skills/testdesk-guide/SKILL.md")
	appendFixture(t, root, stale, "\nlocal edit\n")
	if err = syncPublishedSkills(root, def, false); err == nil || !strings.Contains(err.Error(), "--overwrite") {
		t.Fatalf("a stale copy must not be replaced without --overwrite: %v", err)
	}
	if !strings.Contains(readFixture(t, root, stale), "local edit") {
		t.Fatal("the refused sync still changed the file")
	}
	if err = syncPublishedSkills(root, def, true); err != nil {
		t.Fatal(err)
	}
	if readFixture(t, root, stale) != canonical {
		t.Fatal("--overwrite did not restore the canonical copy")
	}

	// Missing files are created, with their folders, even without --overwrite.
	missing := adapterRoot + "/claude-code/skills/testdesk-guide/references/installation.md"
	if err = os.RemoveAll(filepath.Join(root, filepath.FromSlash(adapterRoot+"/claude-code/skills/testdesk-guide/references"))); err != nil {
		t.Fatal(err)
	}
	if err = syncPublishedSkills(root, def, false); err != nil {
		t.Fatal(err)
	}
	if readFixture(t, root, missing) != readFixture(t, root, pluginRoot+"/skills/testdesk-guide/references/installation.md") {
		t.Fatal("a deleted file was not regenerated")
	}

	// Licence notices follow the same rules.
	notice := adapterRoot + "/cursor/LICENSE"
	appendFixture(t, root, notice, "x")
	if err = syncPublishedSkills(root, def, false); err == nil || !strings.Contains(err.Error(), "notice LICENSE is stale") {
		t.Fatalf("stale notice: %v", err)
	}
	if err = syncPublishedSkills(root, def, true); err != nil {
		t.Fatal(err)
	}
	if readFixture(t, root, notice) != readFixture(t, root, "LICENSE") {
		t.Fatal("the notice was not refreshed")
	}

	// A file the canonical tree does not have is left for a person to review.
	writeFixture(t, root, adapterRoot+"/cursor/skills/testdesk-guide/orphan.md", "x")
	if err = syncPublishedSkills(root, def, true); err == nil || !strings.Contains(err.Error(), "stale generated skill file") {
		t.Fatalf("orphaned file: %v", err)
	}
	if err = os.Remove(filepath.Join(root, filepath.FromSlash(adapterRoot+"/cursor/skills/testdesk-guide/orphan.md"))); err != nil {
		t.Fatal(err)
	}

	// Structural problems stop the sync before anything is written.
	if err = os.RemoveAll(filepath.Join(root, filepath.FromSlash(adapterRoot+"/cursor/skills"))); err != nil {
		t.Fatal(err)
	}
	writeFixture(t, root, adapterRoot+"/cursor/skills", "a file where the folder belongs")
	if err = syncPublishedSkills(root, def, true); err == nil {
		t.Fatal("a file in place of the skills folder was accepted")
	}
}

func TestSyncSkillsRejectsEmptyOrUnpublishedDistributions(t *testing.T) {
	root := fixtureRepository(t)
	def, err := loadDefinition(root)
	if err != nil {
		t.Fatal(err)
	}
	unpublished := def
	unpublished.Targets = nil
	for _, item := range def.Targets {
		item.PublishSource = false
		unpublished.Targets = append(unpublished.Targets, item)
	}
	if err = syncPublishedSkills(root, unpublished, false); err == nil || !strings.Contains(err.Error(), "no publishSource targets") {
		t.Fatalf("nothing to publish: %v", err)
	}

	if err = os.RemoveAll(filepath.Join(root, filepath.FromSlash(pluginRoot+"/skills"))); err != nil {
		t.Fatal(err)
	}
	if err = syncPublishedSkills(root, def, false); err == nil {
		t.Fatal("missing canonical skills must be an error")
	}
	writeFixture(t, root, pluginRoot+"/skills/.keep", "")
	if err = os.Remove(filepath.Join(root, filepath.FromSlash(pluginRoot+"/skills/.keep"))); err != nil {
		t.Fatal(err)
	}
	if err = syncPublishedSkills(root, def, false); err == nil || !strings.Contains(err.Error(), "empty") {
		t.Fatalf("empty canonical skills: %v", err)
	}
}

func TestSymlinksNeverEnterThePublicationPipeline(t *testing.T) {
	root := fixtureRepository(t)
	outside := t.TempDir()
	link := filepath.Join(root, filepath.FromSlash(adapterRoot+"/cursor/skills"))
	if err := os.RemoveAll(link); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, link); err != nil {
		t.Skipf("symlinks are unavailable here: %v", err)
	}
	def, err := loadDefinition(root)
	if err != nil {
		t.Fatal(err)
	}
	if err = syncPublishedSkills(root, def, true); err == nil || !strings.Contains(err.Error(), "symlink") {
		t.Fatalf("sync followed a symlink: %v", err)
	}
	if err = validateDistribution(root); err == nil {
		t.Fatal("validation accepted a symlinked skills folder")
	}
	if entries, _ := os.ReadDir(outside); len(entries) != 0 {
		t.Fatalf("something was written through the symlink: %v", entries)
	}
	if err = requireExistingPathHasNoSymlinks(root, "../escape"); err == nil {
		t.Fatal("a path outside the repository was accepted")
	}
}

func TestGeneratedFilesAreWrittenAtomicallyAndOnlyWhereExpected(t *testing.T) {
	writers := map[string]func(string, []byte, bool) error{
		"platform default": writeGeneratedFile,
		"windows variant":  writeGeneratedFileWindows,
	}
	for name, write := range writers {
		t.Run(name, func(t *testing.T) {
			directory := t.TempDir()
			path := filepath.Join(directory, "out.txt")
			if err := write(path, []byte("one"), true); err == nil || !strings.Contains(err.Error(), "missing") {
				t.Fatalf("replacing a file that is not there: %v", err)
			}
			if err := write(path, []byte("one"), false); err != nil {
				t.Fatal(err)
			}
			if err := write(path, []byte("two"), false); err == nil || !strings.Contains(err.Error(), "appeared after preflight") {
				t.Fatalf("a file created since the preflight must not be overwritten: %v", err)
			}
			if err := write(path, []byte("two"), true); err != nil {
				t.Fatal(err)
			}
			if body, _ := os.ReadFile(path); string(body) != "two" {
				t.Fatalf("content = %q", body)
			}
			if err := write(directory, []byte("x"), true); err == nil || !strings.Contains(err.Error(), "regular file") {
				t.Fatalf("a directory is not a generated file: %v", err)
			}
			if err := write(filepath.Join(directory, "missing-dir", "f"), []byte("x"), false); err == nil {
				t.Fatal("writing into a missing folder must fail")
			}
			entries, _ := os.ReadDir(directory)
			for _, entry := range entries {
				if strings.HasPrefix(entry.Name(), ".agentdist-") {
					t.Fatalf("temporary file left behind: %s", entry.Name())
				}
			}
		})
	}
}

func TestPublicationFoldersAreCreatedOnlyAsRealDirectories(t *testing.T) {
	root := t.TempDir()
	if err := ensureRealDirectoryPath(root, "a/b/c"); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(filepath.Join(root, "a", "b", "c")); err != nil || !info.IsDir() {
		t.Fatalf("nested folders were not created: %v", err)
	}
	if err := ensureRealDirectoryPath(root, "."); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"../out", "a//b", "/abs"} {
		if err := ensureRealDirectoryPath(root, bad); err == nil {
			t.Errorf("%q was accepted", bad)
		}
	}
	writeFixture(t, root, "file", "x")
	if err := ensureRealDirectoryPath(root, "file/inside"); err == nil {
		t.Fatal("a file cannot be a parent folder")
	}
	if err := requireExistingPathHasNoSymlinks(root, "file/inside"); err == nil {
		t.Fatal("a file in the middle of a path was accepted")
	}
	if err := requireExistingPathHasNoSymlinks(root, "not/created/yet"); err != nil {
		t.Fatalf("paths that do not exist yet are fine: %v", err)
	}
}

func TestPackagingFailsCleanlyAndLeavesNothingBehind(t *testing.T) {
	root := fixtureRepository(t)
	def, err := loadDefinition(root)
	if err != nil {
		t.Fatal(err)
	}

	// Nested output folders are created.
	nested := filepath.Join(t.TempDir(), "a", "b")
	if err = packageDistribution(root, def, "2.0.0", nested); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(filepath.Join(nested, "AGENT_PLUGIN_SHA256SUMS")); err != nil {
		t.Fatal(err)
	}
	// Packaging again must refuse to overwrite and remove only what it just wrote.
	existing := os.ReadDir
	before, _ := existing(nested)
	if err = packageDistribution(root, def, "2.0.1", nested); err == nil || !strings.Contains(err.Error(), "without overwriting") {
		t.Fatalf("existing checksums were overwritten: %v", err)
	}
	after, _ := existing(nested)
	if len(after) != len(before) {
		t.Fatalf("a failed run left %d files behind", len(after)-len(before))
	}

	file := filepath.Join(t.TempDir(), "file")
	writeFixture(t, filepath.Dir(file), "file", "x")
	if err = packageDistribution(root, def, "2.0.0", file); err == nil || !strings.Contains(err.Error(), "real directory") {
		t.Fatalf("output that is a file: %v", err)
	}

	// A stale copy of a canonical skill inside an adapter stops packaging, and the
	// earlier targets' archives are removed again.
	appendFixture(t, root, adapterRoot+"/cursor/skills/testdesk-guide/SKILL.md", "\nstale\n")
	output := t.TempDir()
	if err = packageDistribution(root, def, "2.0.0", output); err == nil || !strings.Contains(err.Error(), "stale copy of canonical skill") {
		t.Fatalf("stale adapter: %v", err)
	}
	if entries, _ := os.ReadDir(output); len(entries) != 0 {
		t.Fatalf("partial packages were left in the output: %v", entries)
	}

	if err = packageDistribution(root, def, "not a version", t.TempDir()); err == nil {
		t.Fatal("an invalid version was accepted")
	}
}

func TestArchiveWriterRefusesUnsafeMembersAndExistingFiles(t *testing.T) {
	directory := t.TempDir()
	files := map[string][]byte{"README.md": []byte("hi"), "bin/run": []byte("#!/bin/sh\n")}

	good := filepath.Join(directory, "good.zip")
	if err := writePackageArchive(good, files, []string{"bin/run"}); err != nil {
		t.Fatal(err)
	}
	if err := writePackageArchive(good, files, nil); err == nil {
		t.Fatal("an existing archive was overwritten")
	}
	if _, err := os.Stat(good); err != nil {
		t.Fatal("a refused overwrite must not delete the existing archive")
	}

	for name, test := range map[string]struct {
		files      map[string][]byte
		executable []string
		want       string
	}{
		"missing executable": {files, []string{"bin/missing"}, "missing from package inputs"},
		"unsafe member":      {map[string][]byte{"../escape": []byte("x")}, nil, "unsafe archive member"},
	} {
		path := filepath.Join(directory, strings.ReplaceAll(name, " ", "-")+".zip")
		if err := writePackageArchive(path, test.files, test.executable); err == nil || !strings.Contains(err.Error(), test.want) {
			t.Errorf("%s: %v", name, err)
		}
		if _, err := os.Stat(path); err == nil {
			t.Errorf("%s: a failed archive was left on disk", name)
		}
	}
}

func TestManifestVersionRewriting(t *testing.T) {
	for _, test := range []struct {
		name, body, want, errPart string
	}{
		{"placeholder is replaced", `{"version": "{{VERSION}}", "a": 1}`, `"version": "3.0.0"`, ""},
		{"a release is replaced", `{"version": "1.2.3"}`, `"version": "3.0.0"`, ""},
		{"no version is left alone", `{"a": 1}`, `{"a": 1}`, ""},
		{"a non-string version", `{"version": 3}`, "", "JSON string"},
		{"an unexpected version", `{"version": "latest"}`, "", "unexpected manifest version"},
		{"not JSON", `{`, "", "unexpected end"},
	} {
		got, err := replaceManifestVersion([]byte(test.body), "3.0.0")
		if test.errPart != "" {
			if err == nil || !strings.Contains(err.Error(), test.errPart) {
				t.Errorf("%s: %v", test.name, err)
			}
			continue
		}
		if err != nil || !strings.Contains(got, test.want) {
			t.Errorf("%s: %q %v", test.name, got, err)
		}
	}
}

func TestCommandLineTasksReportUsageAndFailures(t *testing.T) {
	root := fixtureRepository(t)
	t.Chdir(root)

	if err := run(nil); err == nil || !strings.Contains(err.Error(), "usage") {
		t.Fatalf("no arguments: %v", err)
	}
	if err := run([]string{"frobnicate"}); err == nil || !strings.Contains(err.Error(), "unknown task") {
		t.Fatalf("unknown task: %v", err)
	}
	for _, arguments := range [][]string{
		{"validate", "extra"}, {"sync-skills", "extra"}, {"package", "extra"},
		{"validate", "--bogus"}, {"sync-skills", "--bogus"}, {"package", "--bogus"},
		{"validate", "--config", "missing.json", "--release-version", "1.0.0"},
		{"sync-skills", "--config", "missing.json"},
		{"package", "--config", "missing.json"},
		{"package", "--version", "v1"},
	} {
		if err := run(arguments); err == nil {
			t.Errorf("%v succeeded", arguments)
		}
	}

	if err := run([]string{"validate"}); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"sync-skills"}); err != nil {
		t.Fatal(err)
	}
	// A relative output folder is resolved from the repository root.
	if err := run([]string{"package", "--version", "2.3.4", "--output", "out"}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "out", "AGENT_PLUGIN_SHA256SUMS")); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"package"}); err != nil {
		t.Fatalf("the default version and output must work: %v", err)
	}

	// Outside a module root nothing is attempted.
	t.Chdir(t.TempDir())
	if err := run([]string{"validate"}); err == nil || !strings.Contains(err.Error(), "Go module source root") {
		t.Fatalf("not a module: %v", err)
	}
}
