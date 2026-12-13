package runner

import (
	"strings"
	"testing"
)

func TestTerminalEscapesAreRemovedFromCapturedLines(t *testing.T) {
	for name, tc := range map[string]struct{ in, want string }{
		"colour":             {"\x1b[31mFAIL\x1b[39m src/a.test.js", "FAIL src/a.test.js"},
		"bold and reset":     {"\x1b[1m\x1b[32mPASS\x1b[0m", "PASS"},
		"256 colour":         {"\x1b[38;5;208mwarn\x1b[0m", "warn"},
		"true colour":        {"\x1b[38;2;10;20;30mx\x1b[0m", "x"},
		"erase line":         {"\x1b[2Kprogress", "progress"},
		"cursor move":        {"\x1b[1A\x1b[Kdone", "done"},
		"private mode":       {"\x1b[?25lhidden\x1b[?25h", "hidden"},
		"hyperlink (BEL)":    {"\x1b]8;;https://x.test\x07link\x1b]8;;\x07", "link"},
		"hyperlink (ST)":     {"\x1b]8;;https://x.test\x1b\\link\x1b]8;;\x1b\\", "link"},
		"window title":       {"\x1b]0;title\x07text", "text"},
		"charset select":     {"\x1b(Btext", "text"},
		"no escapes":         {"plain text with [brackets] and (parens)", "plain text with [brackets] and (parens)"},
		"unicode untouched":  {"naïve café 日本語 ✔", "naïve café 日本語 ✔"},
		"lone bracket":       {"[31m not an escape", "[31m not an escape"},
		"test row with args": {"Suite.Test(a: \"\x1b[31mred\x1b[0m\")", "Suite.Test(a: \"red\")"},
		"empty":              {"", ""},
	} {
		if got := StripTerminalEscapes(tc.in); got != tc.want {
			t.Errorf("%s: StripTerminalEscapes(%q) = %q, want %q", name, tc.in, got, tc.want)
		}
	}
}

func TestCapturedOutputAndEventsCarryNoEscapes(t *testing.T) {
	var events []string
	capture := &lineCapture{eventType: EventStdout, onEvent: func(e Event) { events = append(events, e.Line) }}
	_, _ = capture.Write([]byte("\x1b[31mred\x1b[0m line\nsecond \x1b[1mbold\x1b[22m"))
	capture.finish()
	if got := capture.output.String(); got != "red line\nsecond bold\n" {
		t.Fatalf("captured output = %q", got)
	}
	if strings.Join(events, "|") != "red line|second bold" {
		t.Fatalf("events = %q", events)
	}
}
