package mcpbridge_test

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/thecodingrasta/testdesk/internal/config"
	"github.com/thecodingrasta/testdesk/internal/domain"
	"github.com/thecodingrasta/testdesk/internal/lifecycle"
	"github.com/thecodingrasta/testdesk/internal/mcpbridge"
)

func configuredProject(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	if err := config.Save(root, domain.ProjectConfig{Version: 1, Name: "edge"}); err != nil {
		t.Fatal(err)
	}
	return root
}

func serveOnce(t *testing.T, project string, desktop string, timeout time.Duration) error {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	return mcpbridge.Serve(ctx, strings.NewReader(""), io.Discard, project, desktop)
}

func TestBridgeExplainsWhyItCannotConnect(t *testing.T) {
	t.Setenv("TESTDESK_CONFIG_HOME", t.TempDir())
	project := configuredProject(t)

	if err := serveOnce(t, t.TempDir(), "", time.Second); err == nil || !strings.Contains(err.Error(), "does not contain") {
		t.Fatalf("a folder with no configuration: %v", err)
	}
	// With no desktop running and nothing to start, the message names the setting that fixes it.
	if err := serveOnce(t, project, "", time.Second); err == nil || !strings.Contains(err.Error(), "TESTDESK_DESKTOP_EXECUTABLE") {
		t.Fatalf("no desktop and no executable: %v", err)
	}
	if err := serveOnce(t, project, filepath.Join(t.TempDir(), "no-such-desktop"), 5*time.Second); err == nil || !strings.Contains(err.Error(), "start TestDesk desktop") {
		t.Fatalf("an executable that cannot start: %v", err)
	}
	// A desktop that keeps exiting is retried until the caller's deadline, not forever.
	started := time.Now()
	if err := serveOnce(t, project, os.Args[0], 1500*time.Millisecond); err == nil {
		t.Fatal("a desktop that always exits cannot serve")
	}
	if time.Since(started) > 20*time.Second {
		t.Fatalf("the retry loop ignored the deadline: %s", time.Since(started))
	}
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	if err := mcpbridge.Serve(cancelled, strings.NewReader(""), io.Discard, project, ""); err == nil {
		t.Fatal("a cancelled context must stop the bridge before it connects")
	}
}

func TestBridgeReportsAProjectSelectionTheDesktopRefuses(t *testing.T) {
	t.Setenv("TESTDESK_CONFIG_HOME", t.TempDir())
	project := configuredProject(t)
	owner, err := lifecycle.Start()
	if err != nil {
		t.Fatal(err)
	}
	defer owner.Close()

	for name, reply := range map[string]struct {
		line string
		want string
	}{
		"an error response":          {`{"jsonrpc":"2.0","id":"testdesk-session","error":{"code":-32602,"message":"no such project here"}}`, "no such project here"},
		"something that is not JSON": {`this is not json`, "read desktop project response"},
		"no answer at all":           {"", "select desktop project"},
	} {
		owner.SetMCPHandler(func(in io.Reader, out io.Writer) {
			_, _ = bufio.NewReader(in).ReadString('\n')
			if reply.line != "" {
				fmt.Fprintln(out, reply.line)
			}
		})
		err := serveOnce(t, project, "", 10*time.Second)
		if err == nil || !strings.Contains(err.Error(), reply.want) {
			t.Errorf("%s: %v, want %q", name, err, reply.want)
		}
	}
}

func TestDesktopExecutableCanBeChosenByTheUser(t *testing.T) {
	t.Setenv("TESTDESK_DESKTOP_EXECUTABLE", "  /opt/custom/testdesk  ")
	if got := mcpbridge.DesktopExecutableForCLI(); got != "/opt/custom/testdesk" {
		t.Fatalf("an explicit choice wins and is trimmed: %q", got)
	}
	t.Setenv("TESTDESK_DESKTOP_EXECUTABLE", "")
	// The test binary has no desktop beside it, so nothing is guessed.
	if got := mcpbridge.DesktopExecutableForCLI(); got != "" {
		t.Fatalf("no desktop beside the CLI: %q", got)
	}
}
