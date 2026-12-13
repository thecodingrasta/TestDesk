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

// Test is one test method found in a Java source file. A parameterized,
// repeated or dynamic test is one Test: its invocations exist only at run time.
type Test struct {
	// Class is the binary class name a runner reports, with $ before a nested
	// class, for example "corpus.CalcTest$Inner".
	Class  string
	Method string
	// DisplayName is the literal from @DisplayName, which runners may report in
	// place of the method name.
	DisplayName string
	// Kind is test, parameterized, repeated, dynamic or template.
	Kind     string
	Disabled bool
	// Module is the directory that holds src/test/java, relative to the scan root
	// with forward slashes ("." for the root itself).
	Module string
	// File and Line locate the method's declaration, relative to the scan root.
	File      string
	Line      int
	Inherited bool
}

// Options select behaviour that differs between build tools.
type Options struct {
	// SurefireDefaultIncludes keeps only classes Maven Surefire runs by default:
	// Test*, *Test, *Tests and *TestCase. Gradle runs every class.
	SurefireDefaultIncludes bool
}

// Scan is the outcome of ScanJUnit.
type Scan struct {
	Tests []Test
	// Warnings describe what the scan could not see. They are facts about
	// coverage, not errors.
	Warnings []string
}

var skippedDirs = map[string]bool{
	".git": true, "node_modules": true, "target": true, "build": true, ".gradle": true, ".idea": true,
	"out": true, ".testdesk": true, "bin": true, "obj": true, ".mvn": true,
}

var surefireDefault = regexp.MustCompile(`^(Test.*|.*Test|.*Tests|.*TestCase)$`)

var testMarkers = map[string]string{
	"Test": "test", "ParameterizedTest": "parameterized", "RepeatedTest": "repeated",
	"TestFactory": "dynamic", "TestTemplate": "template",
}

type entry struct {
	decl     *javaType
	binary   string // pkg.Outer$Inner
	pkg      string
	module   string
	file     string // relative, slash separated
	topLevel string // simple name of the outermost class
	nested   bool   // declared inside another class (a $ in a name does not mean nesting)
}

// ScanJUnit finds JUnit 4 and JUnit 5 tests in every src/test/java tree below
// root. TestNG sources, Kotlin sources and tests inherited from classes outside
// the scanned trees are not found, and each is reported as a warning.
func ScanJUnit(root string, opts Options) (Scan, error) {
	var files []struct{ abs, rel, module string }
	err := filepath.WalkDir(root, func(current string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if current != root && skippedDirs[d.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		rel, relErr := filepath.Rel(root, current)
		if relErr != nil || !strings.HasSuffix(current, ".java") {
			return nil
		}
		slash := filepath.ToSlash(rel)
		// The leading slash lets a root-level src/test/java match like any other.
		prefixed := "/" + slash
		index := strings.Index(prefixed, "/src/test/java/")
		if index < 0 {
			return nil
		}
		module := strings.Trim(prefixed[:index], "/")
		if module == "" {
			module = "."
		}
		files = append(files, struct{ abs, rel, module string }{current, slash, module})
		return nil
	})
	if err != nil {
		return Scan{}, err
	}
	sort.Slice(files, func(i, j int) bool { return files[i].rel < files[j].rel })

	var scan Scan
	var entries []*entry
	testNGFiles := 0
	for _, f := range files {
		data, readErr := os.ReadFile(f.abs)
		if readErr != nil {
			scan.Warnings = append(scan.Warnings, fmt.Sprintf("%s could not be read", f.rel))
			continue
		}
		parsed := parseJavaFile(string(data))
		if parsed.testNG {
			testNGFiles++
			continue
		}
		var visit func(decl *javaType, prefix, top string, nested bool)
		visit = func(decl *javaType, prefix, top string, nested bool) {
			binary := prefix + decl.name
			entries = append(entries, &entry{decl: decl, binary: binary, pkg: parsed.pkg, module: f.module, file: f.rel, topLevel: top, nested: nested})
			for _, inner := range decl.inner {
				visit(inner, binary+"$", top, true)
			}
		}
		for _, decl := range parsed.types {
			prefix := ""
			if parsed.pkg != "" {
				prefix = parsed.pkg + "."
			}
			visit(decl, prefix, decl.name, false)
		}
	}
	if testNGFiles > 0 {
		scan.Warnings = append(scan.Warnings, fmt.Sprintf("%d TestNG source file(s) were not scanned", testNGFiles))
	}

	bySimple := map[string][]*entry{}
	for _, e := range entries {
		bySimple[e.decl.name] = append(bySimple[e.decl.name], e)
	}
	unresolved := map[string]bool{}
	resolve := func(from *entry, name string) *entry {
		candidates := bySimple[name]
		switch len(candidates) {
		case 0:
			switch name {
			case "Object", "Serializable", "Comparable", "Cloneable", "Runnable", "AutoCloseable":
			default:
				unresolved[name] = true
			}
			return nil
		case 1:
			return candidates[0]
		}
		var same []*entry
		for _, c := range candidates {
			if c.module == from.module && c.pkg == from.pkg {
				same = append(same, c)
			}
		}
		if len(same) == 1 {
			return same[0]
		}
		unresolved[name] = true
		return nil
	}

	type collected struct {
		method    javaMethod
		owner     *entry
		inherited bool
	}
	var collect func(e *entry, seen map[*entry]bool) (map[string]collected, map[string]bool)
	collect = func(e *entry, seen map[*entry]bool) (map[string]collected, map[string]bool) {
		methods := map[string]collected{}
		declared := map[string]bool{}
		if seen[e] {
			return methods, declared
		}
		seen[e] = true
		defer delete(seen, e)
		for _, parent := range e.decl.parents {
			if p := resolve(e, parent); p != nil {
				inherited, _ := collect(p, seen)
				for name, c := range inherited {
					c.inherited = true
					methods[name] = c
				}
			}
		}
		for _, m := range e.decl.methods {
			declared[m.name] = true
			delete(methods, m.name)
		}
		for _, m := range e.decl.methods {
			if m.private || m.abstract || testKind(m) == "" {
				continue
			}
			if _, dup := methods[m.name]; dup && !methods[m.name].inherited {
				continue
			}
			methods[m.name] = collected{method: m, owner: e}
		}
		return methods, declared
	}

	for _, e := range entries {
		if e.decl.kind != "class" || e.decl.abstract {
			continue
		}
		if e.nested && (e.decl.static || !hasAnnotation(e.decl.annotations, "Nested")) {
			continue
		}
		if opts.SurefireDefaultIncludes && !surefireDefault.MatchString(e.topLevel) {
			continue
		}
		methods, _ := collect(e, map[*entry]bool{})
		names := make([]string, 0, len(methods))
		for name := range methods {
			names = append(names, name)
		}
		sort.Slice(names, func(i, j int) bool {
			a, b := methods[names[i]], methods[names[j]]
			if a.owner.file != b.owner.file {
				return a.owner.file < b.owner.file
			}
			return a.method.line < b.method.line
		})
		classDisabled := hasAnnotation(e.decl.annotations, "Disabled") || hasAnnotation(e.decl.annotations, "Ignore")
		for _, name := range names {
			c := methods[name]
			display := ""
			for _, a := range c.method.annotations {
				if a.name == "DisplayName" {
					display = a.string
				}
			}
			scan.Tests = append(scan.Tests, Test{
				Class: e.binary, Method: name, DisplayName: display, Kind: testKind(c.method),
				Disabled: classDisabled || hasAnnotation(c.method.annotations, "Disabled") || hasAnnotation(c.method.annotations, "Ignore"),
				Module:   e.module, File: c.owner.file, Line: c.method.line, Inherited: c.inherited,
			})
		}
	}
	overloads := 0
	for _, e := range entries {
		seen := map[string]int{}
		for _, m := range e.decl.methods {
			if testKind(m) != "" && !m.private && !m.abstract {
				seen[m.name]++
			}
		}
		for _, n := range seen {
			if n > 1 {
				overloads += n - 1
			}
		}
	}
	if overloads > 0 {
		scan.Warnings = append(scan.Warnings, fmt.Sprintf("%d overloaded test method(s) share a name with another and are listed once", overloads))
	}
	if len(unresolved) > 0 {
		names := make([]string, 0, len(unresolved))
		for name := range unresolved {
			names = append(names, name)
		}
		sort.Strings(names)
		if len(names) > 5 {
			names = append(names[:5], "…")
		}
		scan.Warnings = append(scan.Warnings, "tests inherited from classes outside the scanned sources are not listed: "+strings.Join(names, ", "))
	}
	return scan, nil
}

func hasAnnotation(list []annotation, name string) bool {
	for _, a := range list {
		if a.name == name {
			return true
		}
	}
	return false
}

func testKind(m javaMethod) string {
	for _, a := range m.annotations {
		if kind, ok := testMarkers[a.name]; ok {
			return kind
		}
	}
	return ""
}
