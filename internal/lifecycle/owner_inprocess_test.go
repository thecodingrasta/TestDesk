package lifecycle

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strings"
	"testing"
	"time"
)

func startOwner(t *testing.T) *Owner {
	t.Helper()
	t.Setenv("TESTDESK_CONFIG_HOME", t.TempDir())
	owner, err := Start()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = owner.Close() })
	return owner
}

func dialOwner(t *testing.T, owner *Owner) (net.Conn, *bufio.Reader) {
	t.Helper()
	conn, err := net.DialTimeout("tcp", owner.listener.Addr().String(), 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
	t.Cleanup(func() { _ = conn.Close() })
	return conn, bufio.NewReader(conn)
}

// Only a client that presents the lease token is admitted, and what it may do
// after that depends on whether the desktop has a session handler.
func TestOwnerAdmitsOnlyAuthenticatedClients(t *testing.T) {
	owner := startOwner(t)

	conn, reader := dialOwner(t, owner)
	fmt.Fprintln(conn, "not-the-token")
	if _, err := reader.ReadString('\n'); err == nil {
		t.Fatal("a wrong token must be closed, not answered")
	}

	// Authenticated, but the owner has no MCP handler yet: it says so.
	conn, reader = dialOwner(t, owner)
	if err := authenticate(conn, owner.token); err != nil {
		t.Fatal(err)
	}
	fmt.Fprintln(conn, "mcp-v1")
	if line, _ := reader.ReadString('\n'); line != "unavailable\n" {
		t.Fatalf("before the handler is installed: %q", line)
	}
	if _, err := OpenMCP(context.Background()); err == nil || !strings.Contains(err.Error(), "session handler") {
		t.Fatalf("OpenMCP before the handler: %v", err)
	}

	// With a handler, the session is handed to it.
	owner.SetMCPHandler(func(in io.Reader, out io.Writer) {
		line, _ := bufio.NewReader(in).ReadString('\n')
		fmt.Fprintf(out, "echo:%s", line)
	})
	session, err := OpenMCP(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	fmt.Fprintln(session, "hello")
	_ = session.SetReadDeadline(time.Now().Add(5 * time.Second))
	if line, _ := bufio.NewReader(session).ReadString('\n'); line != "echo:hello\n" {
		t.Fatalf("handler output: %q", line)
	}

	// An unknown mode is ignored rather than guessed at.
	conn, reader = dialOwner(t, owner)
	if err = authenticate(conn, owner.token); err != nil {
		t.Fatal(err)
	}
	fmt.Fprintln(conn, "something-else")
	if _, err = reader.ReadString('\n'); err == nil {
		t.Fatal("an unknown mode gets no answer")
	}
}

func TestOwnerLifetimeIsVisibleToClientsAndTheLeaseIsTidied(t *testing.T) {
	owner := startOwner(t)
	ctx, cleanup, err := Connect(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	path, _ := leasePath()
	if _, statErr := os.Stat(path); statErr != nil {
		t.Fatalf("a running owner publishes its lease: %v", statErr)
	}
	if !(lease{Address: owner.listener.Addr().String(), Token: owner.token}).available() {
		t.Fatal("the lease of a running owner is available")
	}

	if err = owner.Close(); err != nil {
		t.Fatal(err)
	}
	if err = owner.Close(); err != nil {
		t.Fatalf("closing twice is harmless: %v", err)
	}
	select {
	case <-ctx.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("clients must learn that the desktop has gone")
	}
	if _, statErr := os.Stat(path); !os.IsNotExist(statErr) {
		t.Fatalf("a closed owner removes its own lease: %v", statErr)
	}
	if _, _, err = Connect(context.Background()); !errors.Is(err, ErrDesktopNotRunning) {
		t.Fatalf("after close: %v", err)
	}
	if _, err = OpenMCP(context.Background()); !errors.Is(err, ErrDesktopNotRunning) {
		t.Fatalf("OpenMCP after close: %v", err)
	}
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err = OpenMCP(cancelled); !errors.Is(err, context.Canceled) {
		t.Fatalf("OpenMCP with a cancelled context: %v", err)
	}
}

// A lease left behind by a crashed desktop must not block a new one, and a
// lease that now belongs to somebody else must not be deleted by an old owner.
func TestStaleAndForeignLeasesAreHandledSafely(t *testing.T) {
	t.Setenv("TESTDESK_CONFIG_HOME", t.TempDir())
	path, err := leasePath()
	if err != nil {
		t.Fatal(err)
	}
	if err = os.MkdirAll(dirOf(path), 0o755); err != nil {
		t.Fatal(err)
	}

	for name, body := range map[string]string{
		"not JSON":     "{",
		"empty fields": `{"address":"","token":""}`,
		"nobody there": `{"address":"127.0.0.1:1","token":"stale","pid":1}`,
	} {
		if err = os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		if current, readErr := readLease(path); readErr == nil && current.available() {
			t.Errorf("%s: a stale lease must not look alive", name)
		}
		if _, _, connectErr := Connect(context.Background()); !errors.Is(connectErr, ErrDesktopNotRunning) {
			t.Errorf("%s: Connect = %v", name, connectErr)
		}
	}

	owner, err := Start()
	if err != nil {
		t.Fatalf("a stale lease must not block a new desktop: %v", err)
	}
	foreign, _ := json.Marshal(lease{Address: "127.0.0.1:2", Token: "someone-else", PID: 2})
	if err = os.WriteFile(path, foreign, 0o600); err != nil {
		t.Fatal(err)
	}
	if err = owner.Close(); err != nil {
		t.Fatal(err)
	}
	if _, statErr := os.Stat(path); statErr != nil {
		t.Fatalf("an owner must only remove its own lease: %v", statErr)
	}
}

func dirOf(path string) string {
	index := strings.LastIndexAny(path, `/\`)
	return path[:index]
}
