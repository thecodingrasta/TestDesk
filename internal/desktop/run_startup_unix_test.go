//go:build unix

package desktop

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/wailsapp/wails/v2/pkg/options"

	"github.com/thecodingrasta/testdesk/internal/lifecycle"
)

func inheritedDescriptor(t *testing.T, file *os.File) string {
	t.Helper()
	duplicate, err := syscall.Dup(int(file.Fd()))
	if err != nil {
		t.Fatal(err)
	}
	return strconv.Itoa(duplicate)
}

// A desktop started by an MCP client waits for the client's commit before it
// admits anyone. Run drives that handshake with the launching parent's pipes.
func TestRunWaitsForTheLaunchingParentBeforeAdmittingMCPClients(t *testing.T) {
	isolatedPreferences(t)
	childRead, parentWrite, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	parentRead, childWrite, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("TESTDESK_STARTUP_READ_HANDLE", inheritedDescriptor(t, childRead))
	t.Setenv("TESTDESK_STARTUP_WRITE_HANDLE", inheritedDescriptor(t, childWrite))
	_ = childRead.Close()
	_ = childWrite.Close()
	defer parentWrite.Close()
	defer parentRead.Close()
	fromChild := bufio.NewReader(parentRead)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	runWithoutAWindow(t, t.TempDir(), func(opts *options.App, app *App) {
		app.window = &fakeWindow{width: 1000, height: 700, screens: []screenInfo{{Width: 1920, Height: 1080, IsPrimary: true}}}
		if line, _ := fromChild.ReadString('\n'); line != "hello\n" {
			t.Errorf("the child announces itself first: %q", line)
			return
		}
		opts.OnDomReady(ctx)
		if line, _ := fromChild.ReadString('\n'); line != "ready\n" {
			t.Errorf("then reports readiness once the window is up: %q", line)
			return
		}
		// Not committed yet: no client may be admitted.
		blocked, cancelBlocked := context.WithTimeout(ctx, 300*time.Millisecond)
		if session, openErr := lifecycle.OpenMCP(blocked); openErr == nil {
			session.Close()
			t.Error("an MCP session was admitted before the parent committed")
		}
		cancelBlocked()

		if _, err := io.WriteString(parentWrite, "commit\n"); err != nil {
			t.Error(err)
			return
		}
		deadline := time.Now().Add(10 * time.Second)
		for time.Now().Before(deadline) {
			session, openErr := lifecycle.OpenMCP(ctx)
			if openErr == nil {
				defer session.Close()
				fmt.Fprintln(session, `{"jsonrpc":"2.0","id":1,"method":"ping"}`)
				line, _ := bufio.NewReader(session).ReadString('\n')
				if !strings.Contains(line, `"result"`) {
					t.Errorf("a committed desktop answers: %q", line)
				}
				return
			}
			time.Sleep(50 * time.Millisecond)
		}
		t.Error("the desktop never admitted a client after the commit")
	})
}
