package runner

import "regexp"

// terminalEscapes matches ANSI control sequences: CSI sequences such as colours
// and cursor moves ("\x1b[31m", "\x1b[2K"), and OSC sequences such as hyperlinks
// and window titles ("\x1b]8;;url\x07"). Captured output is shown in a log pane,
// not a terminal, so these carry no meaning and appear as garbage if kept.
var terminalEscapes = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]|\x1b\][^\x07\x1b]*(?:\x07|\x1b\\)|\x1b[()][0-9A-Za-z]`)

// StripTerminalEscapes removes ANSI escape sequences from one line of output.
func StripTerminalEscapes(line string) string {
	if !containsEscape(line) {
		return line
	}
	return terminalEscapes.ReplaceAllString(line, "")
}

func containsEscape(line string) bool {
	for i := 0; i < len(line); i++ {
		if line[i] == 0x1b {
			return true
		}
	}
	return false
}
