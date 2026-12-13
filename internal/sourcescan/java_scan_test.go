package sourcescan

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

func writeSource(t *testing.T, root, rel, source string) {
	t.Helper()
	full := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(source), 0o644); err != nil {
		t.Fatal(err)
	}
}

func listed(scan Scan) []string {
	out := make([]string, 0, len(scan.Tests))
	for _, test := range scan.Tests {
		out = append(out, test.Class+"#"+test.Method)
	}
	sort.Strings(out)
	return out
}

func TestTheCorpusFixtureIsScannedToTheExactMethodSet(t *testing.T) {
	scan, err := ScanJUnit(filepath.Join("..", "manager", "testdata", "corpus", "java-maven"), Options{SurefireDefaultIncludes: true})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"corpus.CalcTest#adds", "corpus.CalcTest#addsZero", "corpus.CalcTest#disabledOnPurpose", "corpus.CalcTest#dynamic",
		"corpus.CalcTest#failsOnPurpose", "corpus.CalcTest#positives", "corpus.CalcTest#repeated",
		"corpus.CalcTest$Inner#nestedPasses",
		"corpus.ChildTest#inheritedPasses", "corpus.ChildTest#ownPasses",
		"corpus.LegacyTest#legacyIgnored", "corpus.LegacyTest#legacyPasses",
	}
	if got := listed(scan); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if len(scan.Warnings) != 0 {
		t.Fatalf("a fully scannable project must not warn: %v", scan.Warnings)
	}
	kinds := map[string]string{}
	for _, test := range scan.Tests {
		kinds[test.Method] = test.Kind
		if test.Method == "inheritedPasses" && (!test.Inherited || !strings.HasSuffix(test.File, "AbstractBaseTest.java")) {
			t.Errorf("an inherited test points at the class that declares it: %+v", test)
		}
		if test.Module != "." || test.Line == 0 {
			t.Errorf("module/line: %+v", test)
		}
		wantDisabled := test.Method == "disabledOnPurpose" || test.Method == "legacyIgnored"
		if test.Disabled != wantDisabled {
			t.Errorf("%s disabled=%t", test.Method, test.Disabled)
		}
	}
	for method, kind := range map[string]string{"adds": "test", "positives": "parameterized", "repeated": "repeated", "dynamic": "dynamic"} {
		if kinds[method] != kind {
			t.Errorf("%s kind %q, want %q", method, kinds[method], kind)
		}
	}
}

func TestOnlyCodeCountsNotCommentsStringsOrDisabledLookalikes(t *testing.T) {
	root := t.TempDir()
	writeSource(t, root, "src/test/java/p/DecoyTest.java", `package p;
import org.junit.jupiter.api.Test;
class DecoyTest {
    // @Test void inComment() {}
    /* @Test void inBlock() {} */
    String text = "@Test void inString() {}";
    String block = """
        @Test void inTextBlock() {}
        """;
    @Test void real() {}
    @Test private void privateIsNotRun() {}
    void notAnnotated() {}
    @Test void withBody() { Runnable r = () -> { int x = 1; }; new Object() { @Test void anonymous() {} }; }
    @Test void afterBody() {}
}
`)
	scan, err := ScanJUnit(root, Options{})
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Join(listed(scan), ",")
	if got != "p.DecoyTest#afterBody,p.DecoyTest#real,p.DecoyTest#withBody" {
		t.Fatalf("got %s", got)
	}
}

func TestDisplayNamesNestingStaticsAndAnnotationArgumentsAreRead(t *testing.T) {
	root := t.TempDir()
	writeSource(t, root, "mod/src/test/java/p/OuterTest.java", `package p;
import org.junit.jupiter.api.*;
import org.junit.jupiter.params.ParameterizedTest;
import org.junit.jupiter.params.provider.ValueSource;
@DisplayName("outer")
class OuterTest {
    @DisplayName("Readable (name)")
    @Test void named() {}
    @ParameterizedTest(name = "{0} works")
    @ValueSource(strings = {"a", "}", ")"})
    void table(String s) {}
    @Nested class Level1 { @Nested class Level2 { @Test void deep() {} } }
    static class NotNested { @Test void skipped() {} }
    class AlsoNotNested { @Test void skippedToo() {} }
}
`)
	scan, err := ScanJUnit(root, Options{})
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Join(listed(scan), ",")
	if got != "p.OuterTest#named,p.OuterTest#table,p.OuterTest$Level1$Level2#deep" {
		t.Fatalf("got %s", got)
	}
	for _, test := range scan.Tests {
		if test.Method == "named" && test.DisplayName != "Readable (name)" {
			t.Errorf("display name %q", test.DisplayName)
		}
		if test.Module != "mod" {
			t.Errorf("module %q", test.Module)
		}
	}
}

func TestSurefireOnlyRunsClassesWithTestlikeNamesGradleRunsAll(t *testing.T) {
	root := t.TempDir()
	body := "package p;\nimport org.junit.jupiter.api.Test;\nclass %s { @Test void t() {} }\n"
	for _, name := range []string{"FooTest", "FooTests", "FooTestCase", "TestFoo", "Foo", "FooIT"} {
		writeSource(t, root, "src/test/java/p/"+name+".java", fmt.Sprintf(body, name))
	}
	maven, _ := ScanJUnit(root, Options{SurefireDefaultIncludes: true})
	gradle, _ := ScanJUnit(root, Options{})
	if len(maven.Tests) != 4 || len(gradle.Tests) != 6 {
		t.Fatalf("maven %v gradle %v", listed(maven), listed(gradle))
	}
}

func TestWhatTheScanCannotSeeIsReportedNotHidden(t *testing.T) {
	root := t.TempDir()
	writeSource(t, root, "src/test/java/p/NgTest.java", "package p;\nimport org.testng.annotations.Test;\npublic class NgTest { @Test public void t() {} }\n")
	writeSource(t, root, "src/test/java/p/ChildTest.java", "package p;\nimport org.junit.jupiter.api.Test;\nclass ChildTest extends LibraryBase { @Test void own() {} }\n")
	writeSource(t, root, "src/test/java/p/OverloadTest.java", "package p;\nimport org.junit.jupiter.api.Test;\nclass OverloadTest { @Test void same() {} @Test void same(int x) {} }\n")
	scan, _ := ScanJUnit(root, Options{})
	joined := strings.Join(scan.Warnings, " | ")
	for _, want := range []string{"TestNG", "LibraryBase", "overloaded"} {
		if !strings.Contains(joined, want) {
			t.Errorf("no warning mentions %q: %s", want, joined)
		}
	}
	if got := strings.Join(listed(scan), ","); got != "p.ChildTest#own,p.OverloadTest#same" {
		t.Fatalf("got %s", got)
	}
}

func TestInheritanceFollowsOverridesAndInterfaceDefaults(t *testing.T) {
	root := t.TempDir()
	writeSource(t, root, "src/test/java/p/Shapes.java", `package p;
import org.junit.jupiter.api.Test;
interface Shapes { @Test default void fromInterface() {} }
abstract class Base { @Test void kept() {} @Test void replaced() {} @Test void silenced() {} }
class ConcreteTest extends Base implements Shapes {
    @Test void replaced() {}
    void silenced() {}
}
`)
	scan, _ := ScanJUnit(root, Options{})
	got := strings.Join(listed(scan), ",")
	if got != "p.ConcreteTest#fromInterface,p.ConcreteTest#kept,p.ConcreteTest#replaced" {
		t.Fatalf("an overriding method without @Test is not a test, and an overriding @Test is listed once: %s", got)
	}
	for _, test := range scan.Tests {
		if test.Method == "replaced" && test.Inherited {
			t.Error("an overridden test is declared by the child, not inherited")
		}
	}
}

func TestTwoClassesWithOneSimpleNameDoNotGuessAParent(t *testing.T) {
	root := t.TempDir()
	writeSource(t, root, "a/src/test/java/x/Base.java", "package x;\nimport org.junit.jupiter.api.Test;\nabstract class Base { @Test void fromA() {} }\n")
	writeSource(t, root, "b/src/test/java/y/Base.java", "package y;\nimport org.junit.jupiter.api.Test;\nabstract class Base { @Test void fromB() {} }\n")
	writeSource(t, root, "c/src/test/java/z/ChildTest.java", "package z;\nimport org.junit.jupiter.api.Test;\nclass ChildTest extends Base { @Test void own() {} }\n")
	scan, _ := ScanJUnit(root, Options{})
	if got := strings.Join(listed(scan), ","); got != "z.ChildTest#own" {
		t.Fatalf("an ambiguous parent must not be guessed: %s", got)
	}
	if !strings.Contains(strings.Join(scan.Warnings, " "), "Base") {
		t.Fatalf("warnings: %v", scan.Warnings)
	}
}

func TestBuildOutputAndDependencyDirectoriesAreNeverScanned(t *testing.T) {
	root := t.TempDir()
	source := "package p;\nimport org.junit.jupiter.api.Test;\nclass GhostTest { @Test void t() {} }\n"
	for _, dir := range []string{"target", "build", "node_modules/pkg", ".gradle", ".git"} {
		writeSource(t, root, dir+"/src/test/java/p/GhostTest.java", source)
	}
	writeSource(t, root, "src/main/java/p/MainTest.java", source)
	scan, _ := ScanJUnit(root, Options{})
	if len(scan.Tests) != 0 {
		t.Fatalf("scanned %v", listed(scan))
	}
}

// One source that uses every construct the parser has to step over on its way to
// the tests: it must still find exactly the annotated methods, in the right classes.
const kitchenSink = `import static org.junit.jupiter.api.Assertions.*;
import org.junit.jupiter.api.Test;
import java.util.*;

@interface Marker { String value() default "x"; int[] nums() default {1, 2}; }

enum Level { LOW { int rank() { return 1; } }, HIGH; int rank() { return 2; } }
record Pair<A, B>(A first, B second) { @Test void notATestClass() {} }

interface Contract { void required(); }

abstract class Generic<T extends Comparable<T>> implements Contract, java.io.Serializable {
    static final char QUOTE = '\'';
    static final char LETTER = 'a';
    static final double RATIO = 1_000.5e-3;
    static final int[][] GRID = {{1, 2}, {3, 4}};
    static final Runnable ACTION = () -> { int unused = 0; };
    static final Object ANON = new Object() { @Test void anonymousIsNotRun() {} };
    static final String BLOCK = """
        has "quotes" and \\ backslash and @Test inside
        """;
    static { System.out.println("static init"); }
    { System.out.println("instance init"); }
    <R> R convert(T value) throws Exception, RuntimeException { return null; }
    @Test <X> void genericMethod(List<? extends X> items) {}
    public abstract void abstractMethod();
}

class $Weird_Name extends Generic<String> implements Comparable<$Weird_Name> {
    @Marker(value = "a (b) {c}", nums = {3}) @Test
    public void annotatedWithArguments() {}
    @org.junit.jupiter.api.Test void fullyQualified() {}
    @Test(timeout = 5) void withArgument() throws Exception {}
    @Test private void privateIsSkipped() {}
    @Test public void required() {}
    public int compareTo($Weird_Name other) { return 0; }
    public void abstractMethod() {}
}
`

func TestEveryJavaConstructAroundTheTestsIsSteppedOver(t *testing.T) {
	root := t.TempDir()
	writeSource(t, root, "src/test/java/Kitchen.java", kitchenSink)
	scan, err := ScanJUnit(root, Options{})
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Join(listed(scan), ",")
	want := "$Weird_Name#annotatedWithArguments,$Weird_Name#fullyQualified,$Weird_Name#genericMethod,$Weird_Name#required,$Weird_Name#withArgument"
	if got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
}

func TestSourceThatEndsInsideAConstructStillScansWhatCameBefore(t *testing.T) {
	root := t.TempDir()
	writeSource(t, root, "src/test/java/p/CutTest.java", "package p;\nimport org.junit.jupiter.api.Test;\nclass CutTest { @Test void kept() {}\n  /* unterminated comment @Test void lost() {}")
	writeSource(t, root, "src/test/java/p/StringTest.java", "package p;\nimport org.junit.jupiter.api.Test;\nclass StringTest { @Test void kept() {} String s = \"unterminated @Test void lost() {}")
	writeSource(t, root, "src/test/java/p/BlockTest.java", "package p;\nimport org.junit.jupiter.api.Test;\nclass BlockTest { @Test void kept() {} String s = \"\"\"\n never closed @Test void lost() {}")
	scan, err := ScanJUnit(root, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(listed(scan), ","); got != "p.BlockTest#kept,p.CutTest#kept,p.StringTest#kept" {
		t.Fatalf("got %s", got)
	}
}

func TestACypressScanReportsItsErrors(t *testing.T) {
	if _, err := ScanCypressSpecs(filepath.Join(t.TempDir(), "absent")); err == nil {
		t.Error("a root that does not exist is an error")
	}
	root := t.TempDir()
	writeSource(t, root, "cypress.config.js", "module.exports = { e2e: { specPattern: 'a/{b,c' } }")
	if _, err := ScanCypressSpecs(root); err == nil || !strings.Contains(err.Error(), "spec pattern") {
		t.Errorf("an unbalanced pattern is an error that names the pattern: %v", err)
	}
	writeSource(t, root, "cypress.config.js", "module.exports = { e2e: {}, component : { } }")
	if got, _ := ScanCypressSpecs(root); !strings.Contains(strings.Join(got.Warnings, "|"), "component") {
		t.Errorf("component testing with a space before the colon: %v", got.Warnings)
	}
}
