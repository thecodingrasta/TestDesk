// Package sourcescan finds tests by reading source files, for test frameworks
// whose runner cannot list them. A scan only reports what the source states: the
// caller must treat a test the scan does not see as unknown, never as absent.
package sourcescan

import (
	"strings"
	"unicode"
)

type tokenKind int

const (
	tokIdent tokenKind = iota
	tokString
	tokPunct
	tokOther
)

type token struct {
	kind tokenKind
	text string
	line int
}

// lexJava splits Java source into identifiers, string literals and single
// punctuation characters. Comments are dropped, and the contents of strings and
// characters never reach the parser, so an annotation named in a comment or a
// string is not mistaken for code. Text blocks and escaped quotes are handled.
func lexJava(source string) []token {
	runes := []rune(source)
	var tokens []token
	line := 1
	for i := 0; i < len(runes); {
		r := runes[i]
		switch {
		case r == '\n':
			line++
			i++
		case unicode.IsSpace(r):
			i++
		case r == '/' && i+1 < len(runes) && runes[i+1] == '/':
			for i < len(runes) && runes[i] != '\n' {
				i++
			}
		case r == '/' && i+1 < len(runes) && runes[i+1] == '*':
			i += 2
			for i < len(runes) && !(runes[i] == '*' && i+1 < len(runes) && runes[i+1] == '/') {
				if runes[i] == '\n' {
					line++
				}
				i++
			}
			i += 2
		case r == '"' && i+2 < len(runes) && runes[i+1] == '"' && runes[i+2] == '"':
			start := line
			i += 3
			var text strings.Builder
			for i < len(runes) && !(runes[i] == '"' && i+2 < len(runes) && runes[i+1] == '"' && runes[i+2] == '"') {
				if runes[i] == '\\' && i+1 < len(runes) {
					i++
				}
				if runes[i] == '\n' {
					line++
				}
				text.WriteRune(runes[i])
				i++
			}
			i += 3
			tokens = append(tokens, token{tokString, text.String(), start})
		case r == '"':
			start := line
			i++
			var text strings.Builder
			for i < len(runes) && runes[i] != '"' && runes[i] != '\n' {
				if runes[i] == '\\' && i+1 < len(runes) {
					i++
				}
				text.WriteRune(runes[i])
				i++
			}
			i++
			tokens = append(tokens, token{tokString, text.String(), start})
		case r == '\'':
			start := line
			i++
			for i < len(runes) && runes[i] != '\'' && runes[i] != '\n' {
				if runes[i] == '\\' && i+1 < len(runes) {
					i++
				}
				i++
			}
			i++
			tokens = append(tokens, token{tokOther, "'", start})
		case unicode.IsLetter(r) || r == '_' || r == '$':
			start := i
			for i < len(runes) && (unicode.IsLetter(runes[i]) || unicode.IsDigit(runes[i]) || runes[i] == '_' || runes[i] == '$') {
				i++
			}
			tokens = append(tokens, token{tokIdent, string(runes[start:i]), line})
		case unicode.IsDigit(r):
			for i < len(runes) && (unicode.IsLetter(runes[i]) || unicode.IsDigit(runes[i]) || runes[i] == '.' || runes[i] == '_') {
				i++
			}
			tokens = append(tokens, token{tokOther, "0", line})
		default:
			tokens = append(tokens, token{tokPunct, string(r), line})
			i++
		}
	}
	return tokens
}
