package main

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// sourceRoot is resolved before any test changes directory.
var sourceRoot = findRepositoryRoot()

func findRepositoryRoot() string {
	dir, err := os.Getwd()
	if err != nil {
		panic(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			panic("go.mod not found above the test directory")
		}
		dir = parent
	}
}

func repositoryRoot(t *testing.T) string {
	t.Helper()
	return sourceRoot
}

// scratchRepository holds only what the tool reads: a module marker, the root
// licence and the canonical skills.
func scratchRepository(t *testing.T) string {
	t.Helper()
	source := repositoryRoot(t)
	target := t.TempDir()
	for _, name := range []string{"go.mod", "LICENSE"} {
		body, err := os.ReadFile(filepath.Join(source, name))
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(filepath.Join(target, name), body, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	from := filepath.Join(source, filepath.FromSlash(canonicalSkillsDir))
	err := filepath.WalkDir(from, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		relative, _ := filepath.Rel(from, path)
		destination := filepath.Join(target, filepath.FromSlash(canonicalSkillsDir), relative)
		if entry.IsDir() {
			return os.MkdirAll(destination, 0o755)
		}
		body, readErr := os.ReadFile(path)
		if readErr != nil {
			return readErr
		}
		return os.WriteFile(destination, body, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
	return target
}

func runIn(t *testing.T, directory string, check bool) (int, string) {
	t.Helper()
	t.Chdir(directory)
	var stderr bytes.Buffer
	code := run(check, &stderr)
	return code, stderr.String()
}

func TestTheCommittedAgentAssetsAreInSync(t *testing.T) {
	if code, output := runIn(t, repositoryRoot(t), true); code != 0 {
		t.Fatalf("generated agent assets have drifted; run `go run ./scripts/sync-agent-assets`:\n%s", output)
	}
}

func TestSyncWritesChecksAndPrunesGeneratedAssets(t *testing.T) {
	root := scratchRepository(t)

	if code, output := runIn(t, root, true); code != 1 || !strings.Contains(output, "outdated agent asset: AGENTS.md") {
		t.Fatalf("a fresh checkout has nothing generated yet: code=%d\n%s", code, output)
	}
	if code, output := runIn(t, root, false); code != 0 {
		t.Fatalf("sync failed: %s", output)
	}
	for _, generated := range []string{
		"AGENTS.md", ".cursor/rules/testdesk.mdc", ".github/copilot-instructions.md",
		".claude/skills/testdesk-guide/SKILL.md", ".gemini/skills/testdesk/SKILL.md",
		"internal/agents/embedded/skills/testdesk-running/SKILL.md",
		"agent-distribution/testdesk/adapters/cursor/LICENSE",
	} {
		if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(generated))); err != nil {
			t.Errorf("%s was not generated: %v", generated, err)
		}
	}
	if code, output := runIn(t, root, true); code != 0 {
		t.Fatalf("a freshly synchronised tree must pass its own check: %s", output)
	}

	// Hand edits are reported by -check and undone by a sync.
	edited := filepath.Join(root, "CLAUDE.md")
	if err := os.WriteFile(edited, []byte("hand edit\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, output := runIn(t, root, true); code != 1 || !strings.Contains(output, "outdated agent asset: CLAUDE.md") {
		t.Fatalf("edited asset: code=%d\n%s", code, output)
	}
	if code, _ := runIn(t, root, false); code != 0 {
		t.Fatal("sync failed")
	}
	if body, _ := os.ReadFile(edited); strings.Contains(string(body), "hand edit") {
		t.Fatal("sync did not restore the generated content")
	}

	// A stray file inside a generated skills tree is reported, then removed.
	stray := filepath.Join(root, ".claude", "skills", "testdesk-guide", "stray.md")
	if err := os.WriteFile(stray, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, output := runIn(t, root, true); code != 1 || !strings.Contains(output, "unexpected stale agent asset: .claude/skills/testdesk-guide/stray.md") {
		t.Fatalf("stray file: code=%d\n%s", code, output)
	}
	if _, err := os.Stat(stray); err != nil {
		t.Fatal("-check must never delete anything")
	}
	if code, _ := runIn(t, root, false); code != 0 {
		t.Fatal("sync failed")
	}
	if _, err := os.Stat(stray); !os.IsNotExist(err) {
		t.Fatal("sync should remove the stray file")
	}
}

func TestSyncRefusesToRunWhereItCannotBeTrusted(t *testing.T) {
	notARepository := t.TempDir()
	if code, output := runIn(t, notARepository, false); code != 1 || !strings.Contains(output, "repository root") {
		t.Fatalf("outside a repository: code=%d\n%s", code, output)
	}

	noSkills := scratchRepository(t)
	if err := os.RemoveAll(filepath.Join(noSkills, "agent-distribution")); err != nil {
		t.Fatal(err)
	}
	if code, output := runIn(t, noSkills, false); code != 1 || !strings.Contains(output, "read canonical skills") {
		t.Fatalf("missing skills: code=%d\n%s", code, output)
	}

	emptySkills := scratchRepository(t)
	skills := filepath.Join(emptySkills, filepath.FromSlash(canonicalSkillsDir))
	if err := os.RemoveAll(skills); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(skills, 0o755); err != nil {
		t.Fatal(err)
	}
	if code, output := runIn(t, emptySkills, false); code != 1 || !strings.Contains(output, "tree is empty") {
		t.Fatalf("empty skills: code=%d\n%s", code, output)
	}

	noLicence := scratchRepository(t)
	if err := os.Remove(filepath.Join(noLicence, "LICENSE")); err != nil {
		t.Fatal(err)
	}
	if code, output := runIn(t, noLicence, false); code != 1 || !strings.Contains(output, "read notice LICENSE") {
		t.Fatalf("missing licence: code=%d\n%s", code, output)
	}

	blocked := scratchRepository(t)
	if err := os.WriteFile(filepath.Join(blocked, ".claude"), []byte("a file, not a folder"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, output := runIn(t, blocked, false); code != 1 || output == "" {
		t.Fatalf("unwritable target: code=%d\n%s", code, output)
	}
}

func TestNormalisationGivesEveryAssetOneTrailingNewline(t *testing.T) {
	if got := string(normalizeBytes([]byte("a\r\nb\r\n\r\n\r\n"))); got != "a\nb\n" {
		t.Fatalf("normalised = %q", got)
	}
	if got := string(norm("  x  ")); got != "x\n" {
		t.Fatalf("norm = %q", got)
	}
}
