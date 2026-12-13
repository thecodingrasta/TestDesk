package discovery

import (
	"strings"
	"testing"

	"github.com/thecodingrasta/testdesk/internal/config"
)

// Theory arguments are arbitrary text. Rows whose arguments mention errors,
// warnings, arrows or file names were being dropped as if they were MSBuild
// output: 41 of Intellagent's 13,815 unit tests disappeared this way.
func TestDotNetTheoryRowsWithDiagnosticLookingArgumentsAreKept(t *testing.T) {
	rows := []string{
		`Suite.Lifecycle.TerminalFailure(terminalStatus: "ERROR", error: "authentication required; try again")`,
		`Suite.Lifecycle.TerminalFailure(terminalStatus: "ERROR", warning: "slow")`,
		`Suite.Projection.Receipt(read: True, nativeActionHost: False, error: "none")`,
		`Suite.Paths.Resolve(input: "a -> b", expected: "b")`,
		`Suite.Paths.Resolve(input: "C:\\work\\bin\\app.dll")`,
		`Suite.Messages.Format(text: "Build succeeded in 3s. Time Elapsed 00:01")`,
		`Suite.Messages.Format(text: "x.csproj]")`,
		`Suite.Plain.NoArguments`,
	}
	input := "The following Tests are available:\n    " + strings.Join(rows, "\n    ") + "\n"
	tests, err := Parse(config.DotNetProvider(), input)
	if err != nil || len(tests) != len(rows) {
		t.Fatalf("kept %d of %d rows, err=%v", len(tests), len(rows), err)
	}
}

func TestDotNetDiagnosticsAreStillRejectedInEveryShape(t *testing.T) {
	diagnostics := []string{
		`Program.cs(3,1): error CS1002: ; expected [C:\src\App\App.csproj]`,
		`Program.cs(12,5): warning CS8618: Non-nullable property 'X' must contain a non-null value`,
		`C:\src\Tests\Tests.csproj : error NU1101: Unable to find package Foo`,
		`MSBUILD : error MSB1009: Project file does not exist.`,
		`C:\src\App.csproj(8,5): error MSB4019: The imported project was not found`,
		`  App -> C:\src\App\bin\Debug\net10.0\App.dll`,
		`Build succeeded.`,
		`    0 Warning(s)`,
		`Time Elapsed 00:00:04.12`,
		`Determining projects to restore...`,
		`/usr/lib/App.dll`,
	}
	input := "The following Tests are available:\n    " + strings.Join(diagnostics, "\n    ") + "\n"
	tests, err := Parse(config.DotNetProvider(), input)
	if err != nil || len(tests) != 0 {
		names := make([]string, 0, len(tests))
		for _, c := range tests {
			names = append(names, c.FullName)
		}
		t.Fatalf("build output was accepted as tests (err=%v): %q", err, names)
	}
}

func TestDotNetDuplicateRowsAreAllKept(t *testing.T) {
	row := `Suite.Orchestrator.Plan(request: "Copy a long argument that the adapter truncates")`
	input := "The following Tests are available:\n    " + row + "\n    " + row + "\n    " + row + "\n"
	tests, err := Parse(config.DotNetProvider(), input)
	if err != nil || len(tests) != 3 {
		t.Fatalf("identical rows must stay distinct cases: %d, %v", len(tests), err)
	}
	ids := map[string]bool{}
	for _, c := range tests {
		ids[c.ID] = true
	}
	if len(ids) != 3 {
		t.Fatalf("IDs collide: %v", ids)
	}
}

// xunit truncates long theory display names with a "···" marker, so the argument
// list never closes. 39 of Intellagent's unit tests were dropped for that reason.
func TestDotNetTruncatedTheoryRowsAreKept(t *testing.T) {
	rows := []string{
		`Suite.Projection.Receipt(read: True, recursiveListing: False, directoryCreation: Fa···`,
		`Suite.Projection.Receipt(read: True, recursiveListing: False, directoryCreation: Tr···`,
		`Suite.Orchestrator.Plan(request: "Copy a very long request that xunit shortens ···`,
	}
	input := "The following Tests are available:\n    " + strings.Join(rows, "\n    ") + "\n"
	tests, err := Parse(config.DotNetProvider(), input)
	if err != nil || len(tests) != len(rows) {
		t.Fatalf("kept %d of %d truncated rows, err=%v", len(tests), len(rows), err)
	}
}

// DisplayName and theory data are free text.
func TestDotNetFreeTextDisplayNamesInsideTheListAreKept(t *testing.T) {
	rows := []string{
		`Suite.Names.Check(name: "O'Brien [admin]")`,
		`Suite.Names.Check(name: "naïve café 日本語")`,
		`Suite.Names.Check(path: "C:/work/a b/c.txt")`,
		`Suite.Names.Check(json: "{\"a\":[1,2,3]}")`,
		`Suite.Names.Check(expr: "a && b || !c")`,
		`Suite.Names.Check(value: 5/3 = 1.66)`,
		`Suite.Names.Check(value: 100%)`,
		`Suite.Names.Check(tag: #1; $x=@y)`,
	}
	input := "The following Tests are available:\n    " + strings.Join(rows, "\n    ") + "\n"
	tests, err := Parse(config.DotNetProvider(), input)
	if err != nil || len(tests) != len(rows) {
		names := []string{}
		for _, c := range tests {
			names = append(names, c.FullName)
		}
		t.Fatalf("kept %d of %d rows, err=%v: %q", len(tests), len(rows), err, names)
	}
}

// Outside the official list the strict, qualified-name rule still applies.
func TestDotNetStrictRuleStillAppliesOutsideTheList(t *testing.T) {
	input := "  Some indented banner text without dots\n  Another: line\nThe following Tests are available:\n    Real.Suite.Test1\n"
	tests, err := Parse(config.DotNetProvider(), input)
	if err != nil || len(tests) != 1 || tests[0].FullName != "Real.Suite.Test1" {
		t.Fatalf("tests=%+v err=%v", tests, err)
	}
}

// Some SDKs print the rows flush-left under the header.
func TestDotNetRowsAreKeptWhetherOrNotTheyAreIndented(t *testing.T) {
	flush := "The following Tests are available:\nSuite.A.One\nSuite.A.Two(x: 1)\n"
	indented := "The following Tests are available:\n    Suite.A.One\n    Suite.A.Two(x: 1)\n"
	for name, input := range map[string]string{"flush-left": flush, "indented": indented} {
		tests, err := Parse(config.DotNetProvider(), input)
		if err != nil || len(tests) != 2 {
			t.Errorf("%s: got %d tests, err=%v", name, len(tests), err)
		}
	}
}

// xunit DisplayName and NUnit short names carry no namespace and no dot. Found by
// running the real tools against the corpus: the rows were being dropped.
func TestDotNetShortAndDisplayNameRowsAreKept(t *testing.T) {
	rows := []string{
		`Adds_Cases(1,2,3)`,
		`Adds_Two_Numbers`,
		`Separators_In_Arguments("a.b.c")`,
		`Separators_In_Arguments("x:y")`,
		`Custom display name (with brackets) [ok](n: 1)`,
		`[Smoke] Home page renders`,
	}
	input := "The following Tests are available:\n    " + strings.Join(rows, "\n    ") + "\n"
	tests, err := Parse(config.DotNetProvider(), input)
	if err != nil || len(tests) != len(rows) {
		names := []string{}
		for _, c := range tests {
			names = append(names, c.FullName)
		}
		t.Fatalf("kept %d of %d rows, err=%v: %q", len(tests), len(rows), err, names)
	}
}

// With two test projects the SDK prints build chatter between the lists. Only
// rows at test indentation, under a header, are tests.
func TestDotNetBuildChatterBetweenProjectListsIsNotTests(t *testing.T) {
	input := "Build started...\n  Determining projects to restore...\n  All projects are up-to-date for restore.\n  Unit -> C:\\src\\Unit\\bin\\Debug\\Unit.dll\nThe following Tests are available:\n    Unit.A.One\n    Unit.A.Two\n  Build succeeded in 2.3s\n    0 Warning(s)\n    0 Error(s)\n"
	tests, err := Parse(config.DotNetProvider(), input)
	if err != nil || len(tests) != 2 {
		names := []string{}
		for _, c := range tests {
			names = append(names, c.FullName)
		}
		t.Fatalf("got %d tests, want 2: %q (err=%v)", len(tests), names, err)
	}
}

// Tests of text handling put invisible format characters (zero-width space,
// byte-order mark) in their arguments on purpose. Four of Intellagent's unit
// tests were dropped because the row contained such a character.
func TestDotNetRowsWithInvisibleFormatCharactersAreKept(t *testing.T) {
	rows := []string{
		"Suite.Names.Rename(displayName: \"\u200bPhone\")",
		"Suite.Names.Rename(displayName: \"\ufeffPhone\")",
		"Suite.Names.Rename(displayName: \"a\u200db\")",
		"Suite.Names.Rename(displayName: \"soft\u00adhyphen\")",
		"Suite.Names.Rename(displayName: \"line\u2028break\")",
	}
	input := "The following Tests are available:\n    " + strings.Join(rows, "\n    ") + "\n"
	tests, err := Parse(config.DotNetProvider(), input)
	if err != nil || len(tests) != len(rows) {
		t.Fatalf("kept %d of %d rows, err=%v", len(tests), len(rows), err)
	}
}

// A real control code means the line is not test text (binary output, a
// terminal escape that survived), and must never become a test.
func TestDotNetRowsWithControlCodesAreRejected(t *testing.T) {
	for name, row := range map[string]string{
		"nul":       "Suite.A.Test\x00",
		"bell":      "Suite.A.Test(x: \"\x07\")",
		"escape":    "Suite.A.\x1b[31mTest",
		"backspace": "Suite.A.Te\x08st",
		"c1":        "Suite.A.Test\u0085more",
	} {
		input := "The following Tests are available:\n    " + row + "\n"
		if tests, _ := Parse(config.DotNetProvider(), input); len(tests) != 0 {
			t.Errorf("%s: accepted %q as a test", name, tests[0].FullName)
		}
	}
}
