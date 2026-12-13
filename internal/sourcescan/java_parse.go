package sourcescan

import "strings"

// annotation is one annotation as written on a member. Only the first string
// literal of its arguments is kept, which is what @DisplayName("...") needs.
type annotation struct {
	name   string
	string string
}

type javaMethod struct {
	name        string
	annotations []annotation
	private     bool
	abstract    bool
	line        int
}

type javaType struct {
	name        string
	line        int
	kind        string // class, interface
	abstract    bool
	static      bool
	annotations []annotation
	parents     []string // simple names after extends and implements
	methods     []javaMethod
	inner       []*javaType
}

type javaFile struct {
	pkg      string
	types    []*javaType
	testNG   bool
	parseErr string
}

var modifiers = map[string]bool{
	"public": true, "private": true, "protected": true, "static": true, "final": true, "abstract": true,
	"synchronized": true, "native": true, "strictfp": true, "default": true, "transient": true, "volatile": true,
	"sealed": true, "non": true,
}

type javaParser struct {
	tokens []token
	pos    int
}

func (p *javaParser) peek(offset int) token {
	if p.pos+offset < len(p.tokens) {
		return p.tokens[p.pos+offset]
	}
	return token{kind: tokOther}
}

func (p *javaParser) done() bool { return p.pos >= len(p.tokens) }

func (p *javaParser) isPunct(text string) bool {
	t := p.peek(0)
	return t.kind == tokPunct && t.text == text
}

// skipBalanced consumes a bracketed region starting at the opening token and
// returns the string literals found inside it.
func (p *javaParser) skipBalanced(open, close string) []string {
	var strings []string
	depth := 0
	for !p.done() {
		t := p.tokens[p.pos]
		p.pos++
		switch {
		case t.kind == tokPunct && t.text == open:
			depth++
		case t.kind == tokPunct && t.text == close:
			depth--
			if depth == 0 {
				return strings
			}
		case t.kind == tokString:
			strings = append(strings, t.text)
		}
	}
	return strings
}

func (p *javaParser) skipAngles() {
	depth := 0
	for !p.done() {
		t := p.tokens[p.pos]
		p.pos++
		if t.kind == tokPunct && t.text == "<" {
			depth++
		} else if t.kind == tokPunct && t.text == ">" {
			depth--
			if depth <= 0 {
				return
			}
		} else if t.kind == tokPunct && (t.text == ";" || t.text == "{") {
			p.pos--
			return
		}
	}
}

func (p *javaParser) parseAnnotation() annotation {
	p.pos++ // @
	name := ""
	for p.peek(0).kind == tokIdent {
		name = p.peek(0).text
		p.pos++
		if p.isPunct(".") && p.peek(1).kind == tokIdent {
			p.pos++
			continue
		}
		break
	}
	result := annotation{name: name}
	if p.isPunct("(") {
		if literals := p.skipBalanced("(", ")"); len(literals) > 0 {
			result.string = literals[0]
		}
	}
	return result
}

// parseBody reads the members of a class body (or the top level when topLevel
// is true) until its closing brace.
func (p *javaParser) parseBody(owner *javaType, topLevel bool, file *javaFile) {
	var annotations []annotation
	mods := map[string]bool{}
	lastIdent := ""
	reset := func() {
		annotations, mods, lastIdent = nil, map[string]bool{}, ""
	}
	for !p.done() {
		t := p.peek(0)
		switch {
		case t.kind == tokPunct && t.text == "}":
			p.pos++
			if !topLevel {
				return
			}
			reset()
		case t.kind == tokPunct && t.text == "@":
			if p.peek(1).kind == tokIdent && p.peek(1).text == "interface" {
				p.pos += 2
				p.skipToBodyAndSkipIt()
				reset()
				continue
			}
			annotations = append(annotations, p.parseAnnotation())
		case t.kind == tokIdent && (t.text == "class" || t.text == "interface" || t.text == "enum" || t.text == "record") && !(p.pos > 0 && p.tokens[p.pos-1].kind == tokPunct && p.tokens[p.pos-1].text == "."):
			p.parseType(owner, annotations, mods, file)
			reset()
		case t.kind == tokIdent && modifiers[t.text]:
			mods[t.text] = true
			p.pos++
		case t.kind == tokIdent:
			lastIdent = t.text
			p.pos++
		case t.kind == tokPunct && t.text == "<":
			p.skipAngles()
		case t.kind == tokPunct && t.text == "(":
			name := lastIdent
			line := t.line
			p.skipBalanced("(", ")")
			for !p.done() && !p.isPunct("{") && !p.isPunct(";") {
				p.pos++
			}
			if p.isPunct("{") {
				p.skipBalanced("{", "}")
			} else if p.isPunct(";") {
				p.pos++
			}
			if owner != nil && name != "" {
				owner.methods = append(owner.methods, javaMethod{name: name, annotations: annotations, private: mods["private"], abstract: mods["abstract"], line: line})
			}
			reset()
		case t.kind == tokPunct && t.text == "=":
			for !p.done() && !p.isPunct(";") {
				switch {
				case p.isPunct("("):
					p.skipBalanced("(", ")")
				case p.isPunct("{"):
					p.skipBalanced("{", "}")
				case p.isPunct("["):
					p.skipBalanced("[", "]")
				default:
					p.pos++
				}
			}
			reset()
		case t.kind == tokPunct && t.text == "{":
			p.skipBalanced("{", "}")
			reset()
		case t.kind == tokPunct && t.text == ";":
			p.pos++
			reset()
		default:
			p.pos++
		}
	}
}

func (p *javaParser) skipToBodyAndSkipIt() {
	for !p.done() && !p.isPunct("{") && !p.isPunct(";") {
		p.pos++
	}
	if p.isPunct("{") {
		p.skipBalanced("{", "}")
	}
}

// parseType reads a class or interface declaration. Enums and records are
// consumed without being recorded: a test class is neither.
func (p *javaParser) parseType(owner *javaType, annotations []annotation, mods map[string]bool, file *javaFile) {
	keyword := p.peek(0).text
	line := p.peek(0).line
	p.pos++
	name := ""
	if p.peek(0).kind == tokIdent {
		name = p.peek(0).text
		p.pos++
	}
	decl := &javaType{name: name, line: line, kind: keyword, abstract: mods["abstract"], static: mods["static"], annotations: annotations}
	section := ""
	for !p.done() && !p.isPunct("{") && !p.isPunct(";") {
		t := p.peek(0)
		switch {
		case t.kind == tokIdent && (t.text == "extends" || t.text == "implements" || t.text == "permits"):
			section = t.text
			p.pos++
		case t.kind == tokPunct && t.text == "<":
			p.skipAngles()
		case t.kind == tokPunct && t.text == "(":
			p.skipBalanced("(", ")")
		case t.kind == tokIdent && (section == "extends" || section == "implements"):
			// The simple name is the last identifier of a dotted path.
			last := t.text
			p.pos++
			for p.isPunct(".") && p.peek(1).kind == tokIdent {
				last = p.peek(1).text
				p.pos += 2
			}
			decl.parents = append(decl.parents, last)
		default:
			p.pos++
		}
	}
	if !p.isPunct("{") {
		p.pos++
		return
	}
	if keyword == "enum" || keyword == "record" {
		p.skipBalanced("{", "}")
		return
	}
	p.pos++ // {
	p.parseBody(decl, false, file)
	if owner != nil {
		owner.inner = append(owner.inner, decl)
	} else {
		file.types = append(file.types, decl)
	}
}

// parseJavaFile extracts the package, imports that identify TestNG, and every
// class with the methods declared in it.
func parseJavaFile(source string) javaFile {
	parser := &javaParser{tokens: lexJava(source)}
	var file javaFile
	for !parser.done() {
		t := parser.peek(0)
		if t.kind == tokIdent && t.text == "package" {
			parser.pos++
			var parts []string
			for !parser.done() && !parser.isPunct(";") {
				if parser.peek(0).kind == tokIdent {
					parts = append(parts, parser.peek(0).text)
				}
				parser.pos++
			}
			file.pkg = strings.Join(parts, ".")
			parser.pos++
			continue
		}
		if t.kind == tokIdent && t.text == "import" {
			parser.pos++
			var parts []string
			for !parser.done() && !parser.isPunct(";") {
				if parser.peek(0).kind == tokIdent {
					parts = append(parts, parser.peek(0).text)
				}
				parser.pos++
			}
			if strings.HasPrefix(strings.Join(parts, "."), "org.testng") {
				file.testNG = true
			}
			parser.pos++
			continue
		}
		break
	}
	parser.parseBody(nil, true, &file)
	return file
}
