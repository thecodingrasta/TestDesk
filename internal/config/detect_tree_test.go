package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/thecodingrasta/testdesk/internal/domain"
)

func writeTreeFile(t *testing.T, root string, relative string, content string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(relative))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func detectedKinds(root string) map[domain.ProviderKind]bool {
	kinds := map[domain.ProviderKind]bool{}
	for _, provider := range Detect(root).Providers {
		kinds[provider.Kind] = true
	}
	return kinds
}

// One walk finds what used to take one walk per question, and it must keep finding
// the same things at depth while ignoring generated folders. One real workspace had
// 26,000 folders under artifacts, and walking them was most of its start-up time.
func TestDetectFindsDeepEvidenceAndSkipsGeneratedFolders(t *testing.T) {
	root := t.TempDir()
	writeTreeFile(t, root, "apps/web/e2e/playwright.config.ts", "export default {}")
	writeTreeFile(t, root, "apps/web/cypress.config.js", "module.exports = {}")
	writeTreeFile(t, root, "services/Billing.Tests/Billing.Tests.csproj", "<Project><ItemGroup><PackageReference Include=\"xunit\"/></ItemGroup></Project>")
	kinds := detectedKinds(root)
	for _, want := range []domain.ProviderKind{domain.ProviderPlaywright, domain.ProviderCypress, domain.ProviderDotNet} {
		if !kinds[want] {
			t.Errorf("%s evidence several folders down was not found: %v", want, kinds)
		}
	}

	generated := t.TempDir()
	for _, folder := range []string{"artifacts", "TestResults", "node_modules", "bin", "obj", "dist", "build", "target", "vendor", ".cache"} {
		writeTreeFile(t, generated, folder+"/deep/playwright.config.ts", "")
		writeTreeFile(t, generated, folder+"/deep/cypress.config.ts", "")
		writeTreeFile(t, generated, folder+"/deep/Copy.Tests.csproj", "<Project/>")
	}
	if kinds := detectedKinds(generated); len(kinds) != 0 {
		t.Fatalf("generated folders must not create providers: %v", kinds)
	}
}

// Detection finishes early once everything it looks for has been found, and also
// when nothing is there: neither may change the answer.
func TestDetectScanStopsEarlyWithoutChangingTheAnswer(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"a", "b", "c"} {
		writeTreeFile(t, root, name+"/playwright.config.js", "")
		writeTreeFile(t, root, name+"/cypress.config.js", "")
		writeTreeFile(t, root, name+"/App.csproj", "")
	}
	if evidence := scanTree(root); !evidence.csproj || !evidence.playwright || !evidence.cypress {
		t.Fatalf("evidence = %+v", evidence)
	}
	if evidence := scanTree(t.TempDir()); evidence != (treeEvidence{}) {
		t.Fatalf("an empty folder has no evidence: %+v", evidence)
	}
	if evidence := scanTree(filepath.Join(root, "missing")); evidence != (treeEvidence{}) {
		t.Fatalf("a missing folder has no evidence: %+v", evidence)
	}
}

// Opening the window needs the interface settings and nothing else, so reading
// them must not look at the project's files.
func TestLoadUIReadsOnlyTheInterfaceSettings(t *testing.T) {
	root := t.TempDir()
	// Evidence that a full load would turn into providers.
	writeTreeFile(t, root, "go.mod", "module example.com/m\n")
	writeTreeFile(t, root, "package.json", `{"devDependencies":{"jest":"1"}}`)
	writeTreeFile(t, root, FileName, "\xEF\xBB\xBF"+`{"version":1,"name":"x","ui":{"widgetSize":"small","managerWidth":1200,"managerHeight":800,"colourFormattedOutput":false}}`)

	ui, err := LoadUI(root)
	if err != nil {
		t.Fatal(err)
	}
	if ui.WidgetSize != "small" || ui.CompactWidth != 380 || ui.ManagerWidth != 1200 || ui.ManagerHeight != 800 {
		t.Fatalf("settings were not read and normalised: %+v", ui)
	}
	if ui.ColourFormattedOutput == nil || *ui.ColourFormattedOutput {
		t.Fatalf("an explicit false must survive: %+v", ui.ColourFormattedOutput)
	}

	empty := t.TempDir()
	writeTreeFile(t, empty, FileName, `{"version":1}`)
	if ui, err := LoadUI(empty); err != nil || ui.WidgetMode != domain.VisibilityWhenActive || ui.ManagerWidth != domain.DefaultManagerWidth {
		t.Fatalf("defaults are applied to a file with no interface settings: %+v, %v", ui, err)
	}
	if _, err := LoadUI(t.TempDir()); err == nil {
		t.Fatal("a folder with no testdesk.json is an error")
	}
	broken := t.TempDir()
	writeTreeFile(t, broken, FileName, `{"ui":`)
	if _, err := LoadUI(broken); err == nil || !strings.Contains(err.Error(), FileName) {
		t.Fatalf("a corrupt file must name itself: %v", err)
	}
}
