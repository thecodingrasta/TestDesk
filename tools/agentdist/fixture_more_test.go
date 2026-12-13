package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func removeFixture(t *testing.T, root string, relative string) {
	t.Helper()
	if err := os.RemoveAll(filepath.Join(root, filepath.FromSlash(relative))); err != nil {
		t.Fatal(err)
	}
}

// More ways a distribution can be wrong: missing files, files that are not what
// they claim to be, and skill files that break the Agent Skills format.
func TestValidationRejectsMissingAndMalformedDistributionFiles(t *testing.T) {
	skill := pluginRoot + "/skills/testdesk-guide/SKILL.md"
	metadata := "agent-distribution/testdesk/marketplace-metadata.json"
	contracts := "agent-distribution/testdesk/contracts.json"
	tests := []validationCase{
		{"the portable manifest is missing", func(t *testing.T, r string) { removeFixture(t, r, pluginRoot+"/plugin.json") }, "plugin manifest"},
		{"the portable MCP file is missing", func(t *testing.T, r string) { removeFixture(t, r, pluginRoot+"/mcp.json") }, "MCP configuration"},
		{"the portable MCP file is not JSON", func(t *testing.T, r string) { writeFixture(t, r, pluginRoot+"/mcp.json", "{") }, "invalid MCP configuration"},
		{"the MCP command climbs out of the plugin", func(t *testing.T, r string) {
			replaceInFixture(t, r, pluginRoot+"/mcp.json", `"command": "testdesk"`, `"command": "./../elsewhere"`)
		}, "valid stdio command"},
		{"the MCP working directory uses an unknown placeholder", func(t *testing.T, r string) {
			replaceInFixture(t, r, pluginRoot+"/mcp.json", `"args"`, `"cwd": "${HOME}/x", "args"`)
		}, "cwd"},
		{"wails.json is missing", func(t *testing.T, r string) { removeFixture(t, r, "wails.json") }, "wails.json"},
		{"the marketplace metadata is missing", func(t *testing.T, r string) { removeFixture(t, r, metadata) }, "marketplace metadata"},
		{"the marketplace metadata has an unknown field", func(t *testing.T, r string) {
			replaceInFixture(t, r, metadata, `"license"`, `"surprise": 1, "license"`)
		}, "invalid marketplace metadata"},
		{"the GitHub marketplace is missing", func(t *testing.T, r string) { removeFixture(t, r, ".github/plugin/marketplace.json") }, "GitHub plugin marketplace"},
		{"the GitHub marketplace has an unknown field", func(t *testing.T, r string) {
			replaceInFixture(t, r, ".github/plugin/marketplace.json", `"name": "testdesk-tools",`, `"name": "testdesk-tools", "surprise": 1,`)
		}, "invalid GitHub plugin marketplace"},
		{"the GitHub marketplace version disagrees", func(t *testing.T, r string) {
			replaceInFixture(t, r, ".github/plugin/marketplace.json", `"license": "GPL-3.0",`, `"license": "GPL-3.0", "version": "9.9.9",`)
		}, "matching version"},
		{"the Claude marketplace has an unknown field", func(t *testing.T, r string) {
			replaceInFixture(t, r, ".claude-plugin/marketplace.json", `"description": "TestDesk agent plugins and skills.",`, `"description": "TestDesk agent plugins and skills.", "surprise": 1,`)
		}, "invalid manifest"},
		{"the Claude marketplace is missing", func(t *testing.T, r string) { removeFixture(t, r, ".claude-plugin/marketplace.json") }, "read manifest"},
		{"the Claude adapter manifest is missing", func(t *testing.T, r string) {
			removeFixture(t, r, adapterRoot+"/claude-code/.claude-plugin/plugin.json")
		}, "adapter manifest"},
		{"the OpenAI skills-only package loses its manifest", func(t *testing.T, r string) {
			removeFixture(t, r, adapterRoot+"/openai-skills-only/plugin.json")
		}, "root plugin.json"},
		{"the OpenAI skills-only manifest has an unknown field", func(t *testing.T, r string) {
			replaceInFixture(t, r, adapterRoot+"/openai-skills-only/plugin.json", `"license"`, `"surprise": 1, "license"`)
		}, "portable manifest"},
		{"the OpenAI skills-only manifest targets another schema", func(t *testing.T, r string) {
			replaceInFixture(t, r, adapterRoot+"/openai-skills-only/plugin.json", "agent-plugins.org/schemas/1.0.0/plugin.schema.json", "example.test/other.schema.json")
		}, "schema or version mismatch"},
		{"the contract examples are missing", func(t *testing.T, r string) { removeFixture(t, r, contracts) }, "contract examples"},
		{"the contract examples are not JSON", func(t *testing.T, r string) { writeFixture(t, r, contracts, "{") }, "invalid MCP contract examples"},
		{"a contract example is missing for a tool", func(t *testing.T, r string) {
			replaceInFixture(t, r, contracts, `  "testdesk_guide": {},`+"\n", "")
		}, "cover 23 tools"},
		{"a contract example names a tool that does not exist", func(t *testing.T, r string) {
			replaceInFixture(t, r, contracts, `"testdesk_guide": {}`, `"testdesk_not_registered": {}`)
		}, "unregistered MCP tool"},
		{"the MCP registration source does not parse", func(t *testing.T, r string) {
			writeFixture(t, r, "internal/mcp/v1.go", "this is not Go")
		}, "parse MCP source"},
		{"the CLI source does not parse", func(t *testing.T, r string) {
			writeFixture(t, r, "cmd/testdesk/main.go", "this is not Go")
		}, "parse CLI help"},
		{"a skill description is too long", func(t *testing.T, r string) {
			replaceInFixture(t, r, skill, "description: ", "description: "+strings.Repeat("long ", 300))
		}, "description must contain"},
		{"a skill compatibility note is too long", func(t *testing.T, r string) {
			replaceInFixture(t, r, skill, "license: GPL-3.0", "compatibility: "+strings.Repeat("x", 600))
		}, "compatibility exceeds"},
		{"a skill points outside its folder", func(t *testing.T, r string) {
			appendFixture(t, r, skill, "\nSee references/../escape.md for more.\n")
		}, "unsafe resource path"},
		{"a skill has a frontmatter line without a colon", func(t *testing.T, r string) {
			replaceInFixture(t, r, skill, "license: GPL-3.0", "this line has no separator")
		}, "invalid flat YAML frontmatter line"},
		{"a skill repeats a frontmatter field", func(t *testing.T, r string) {
			replaceInFixture(t, r, skill, "license: GPL-3.0", "license: GPL-3.0\nlicense: MIT")
		}, "duplicate frontmatter field"},
		{"a skill has no description", func(t *testing.T, r string) {
			content := readFixture(t, r, skill)
			start := strings.Index(content, "description:")
			end := strings.Index(content[start:], "\n")
			writeFixture(t, r, skill, content[:start]+content[start+end+1:])
		}, "requires name and description"},
		{"a skill has an empty description", func(t *testing.T, r string) {
			replaceInFixture(t, r, skill, "description: ", "description:    \n# ")
		}, "frontmatter field"},
	}
	checkValidationCases(t, tests)
}

// The placeholder forms the Agent Plugins specification allows must keep
// validating, so a stricter check cannot silently reject a valid plugin.
func TestValidationAcceptsTheDocumentedPluginPlaceholdersAndQuotedFrontmatter(t *testing.T) {
	root := fixtureRepository(t)
	replaceInFixture(t, root, pluginRoot+"/mcp.json", `"command": "testdesk",`, `"command": "./bin/testdesk", "cwd": "${PLUGIN_ROOT}/tools", "env": {"CACHE": "${PLUGIN_DATA}/cache"},`)
	replaceInFixture(t, root, pluginRoot+"/mcp.json", `"args": ["mcp"]`, `"args": ["mcp", "${PLUGIN_ROOT}/config", "${PLUGIN_DATA}/state"]`)
	if err := validateDistribution(root); err != nil {
		t.Fatalf("documented placeholders were rejected: %v", err)
	}
	for _, cwd := range []string{"./tools", "${PLUGIN_ROOT}", "${PLUGIN_DATA}/x"} {
		if !validPluginCWD(cwd) {
			t.Errorf("%q is a valid working directory", cwd)
		}
	}
	for _, cwd := range []string{"tools", "${PLUGIN_ROOT}/../x", "/abs", "./../x"} {
		if validPluginCWD(cwd) {
			t.Errorf("%q must not be a valid working directory", cwd)
		}
	}

	quoted := fixtureRepository(t)
	skill := pluginRoot + "/skills/testdesk-guide/SKILL.md"
	content := readFixture(t, quoted, skill)
	writeFixture(t, quoted, skill, strings.Replace(content, "license: GPL-3.0", `license: "GPL-3.0"`, 1))
	def, err := loadDefinition(quoted)
	if err != nil {
		t.Fatal(err)
	}
	if err = syncPublishedSkills(quoted, def, true); err != nil {
		t.Fatal(err)
	}
	if err = validateDistribution(quoted); err != nil {
		t.Fatalf("quoted frontmatter values are valid YAML: %v", err)
	}
}

// The packager reads from the same tree; each missing input is named.
func TestPackageInputsAreCheckedBeforeAnArchiveIsBuilt(t *testing.T) {
	for name, test := range map[string]struct {
		remove string
		want   string
	}{
		"the marketplace metadata": {"agent-distribution/testdesk/marketplace-metadata.json", "marketplace metadata"},
		"the licence":              {"LICENSE", "license file"},
		"the fallback README":      {pluginRoot + "/README.md", "canonical package README"},
	} {
		root := fixtureRepository(t)
		def, err := loadDefinition(root)
		if err != nil {
			t.Fatal(err)
		}
		// A target without a README of its own borrows the plugin's.
		removeFixture(t, root, adapterRoot+"/kiro/README.md")
		removeFixture(t, root, test.remove)
		var kiro target
		for _, item := range def.Targets {
			if item.ID == "kiro" {
				kiro = item
			}
		}
		if _, err = targetPackageFiles(root, def.root, def, kiro, def.DefaultVersion); err == nil || !strings.Contains(err.Error(), test.want) {
			t.Errorf("without %s: %v, want %q", name, err, test.want)
		}
	}
	root := fixtureRepository(t)
	def, _ := loadDefinition(root)
	removeFixture(t, root, adapterRoot+"/kiro/README.md")
	var kiro target
	for _, item := range def.Targets {
		if item.ID == "kiro" {
			kiro = item
		}
	}
	files, err := targetPackageFiles(root, def.root, def, kiro, def.DefaultVersion)
	if err != nil || !strings.Contains(string(files["README.md"]), "TestDesk") {
		t.Fatalf("a package with no README of its own gets the plugin's: %v", err)
	}
}
