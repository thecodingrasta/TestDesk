//go:build unix

package lifecycle

import (
	"bufio"
	"io"
	"os"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// handoff wires a StartupChild to pipes this test controls, the way a launching
// parent would, but inside the test process so the child code can be measured.
type handoff struct {
	toChild   *os.File // parent writes "commit" here
	fromChild *bufio.Reader
	closeRead func()
}

func inheritedDescriptor(t *testing.T, file *os.File) string {
	t.Helper()
	duplicate, err := syscall.Dup(int(file.Fd()))
	if err != nil {
		t.Fatal(err)
	}
	return strconv.Itoa(duplicate)
}

func newHandoff(t *testing.T) *handoff {
	t.Helper()
	childRead, parentWrite, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	parentRead, childWrite, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv(startupReadEnv, inheritedDescriptor(t, childRead))
	t.Setenv(startupWriteEnv, inheritedDescriptor(t, childWrite))
	_ = childRead.Close()
	_ = childWrite.Close()
	t.Cleanup(func() { _ = parentWrite.Close(); _ = parentRead.Close() })
	return &handoff{toChild: parentWrite, fromChild: bufio.NewReader(parentRead), closeRead: func() { _ = parentRead.Close() }}
}

func TestStartupChildSpeaksTheHandoffProtocol(t *testing.T) {
	h := newHandoff(t)
	child, err := TakeStartupChild()
	if err != nil || child == nil {
		t.Fatalf("take: %v", err)
	}
	defer child.Close()
	if line, _ := h.fromChild.ReadString('\n'); line != "hello\n" {
		t.Fatalf("the child announces itself first: %q", line)
	}
	if err = child.Ready(); err != nil {
		t.Fatal(err)
	}
	if line, _ := h.fromChild.ReadString('\n'); line != "ready\n" {
		t.Fatalf("then reports readiness: %q", line)
	}
	select {
	case <-child.Done():
		t.Fatal("the child must not consider itself owned before the commit")
	case <-time.After(50 * time.Millisecond):
	}
	if _, err = io.WriteString(h.toChild, "commit\n"); err != nil {
		t.Fatal(err)
	}
	if err = child.Wait(); err != nil {
		t.Fatalf("a commit is a clean handover: %v", err)
	}
	select {
	case <-child.Done():
	default:
		t.Fatal("Done must be closed after the commit")
	}
}

func TestStartupChildTreatsAnythingButACommitAsAFailure(t *testing.T) {
	for name, send := range map[string]func(*handoff){
		"garbage instead of a commit": func(h *handoff) { _, _ = io.WriteString(h.toChild, "maybe\n") },
		"the parent disappears":       func(h *handoff) { _ = h.toChild.Close() },
	} {
		h := newHandoff(t)
		child, err := TakeStartupChild()
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		send(h)
		if err = child.Wait(); err == nil {
			t.Errorf("%s: the handover must not look successful", name)
		}
		_ = child.Close()
	}
}

func TestStartupChildRejectsAMalformedOrBrokenChannel(t *testing.T) {
	clear := func() { _ = os.Unsetenv(startupReadEnv); _ = os.Unsetenv(startupWriteEnv) }
	for name, env := range map[string][2]string{
		"only a read handle":    {"3", ""},
		"unparseable read":      {"x", "4"},
		"unparseable write":     {"3", "y"},
		"both are the same one": {"5", "5"},
	} {
		clear()
		if env[0] != "" {
			t.Setenv(startupReadEnv, env[0])
		}
		if env[1] != "" {
			t.Setenv(startupWriteEnv, env[1])
		}
		if child, err := TakeStartupChild(); err == nil || child != nil {
			t.Errorf("%s: %v %v", name, child, err)
		}
	}
	clear()

	// A parent that has already gone cannot be told "hello".
	h := newHandoff(t)
	h.closeRead()
	if child, err := TakeStartupChild(); err == nil || !strings.Contains(err.Error(), "announce startup handoff") || child != nil {
		t.Fatalf("a closed channel: %v %v", child, err)
	}
}
