package lifecycle

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

func TestStartupParentRefusesCommandsItCannotControl(t *testing.T) {
	if _, err := NewStartupParent(nil); err == nil {
		t.Fatal("no command, no handoff")
	}
	started := exec.Command("x")
	started.Process = &os.Process{}
	if _, err := NewStartupParent(started); err == nil || !strings.Contains(err.Error(), "unstarted") {
		t.Fatalf("an already started command cannot be handed channels: %v", err)
	}

	cmd := exec.Command("x")
	cmd.Env = []string{"KEEP=1", startupReadEnv + "=stale", strings.ToLower(startupWriteEnv) + "=stale"}
	parent, err := NewStartupParent(cmd)
	if err != nil {
		t.Fatal(err)
	}
	defer parent.Close()
	var reads, writes int
	for _, entry := range cmd.Env {
		switch {
		case strings.HasPrefix(entry, startupReadEnv+"="):
			reads++
		case strings.HasPrefix(entry, startupWriteEnv+"="):
			writes++
		}
	}
	if reads != 1 || writes != 1 || !strings.Contains(strings.Join(cmd.Env, "\n"), "KEEP=1") || strings.Contains(strings.Join(cmd.Env, "\n"), "stale") {
		t.Fatalf("channel variables are replaced, never duplicated, and other variables survive: %v", cmd.Env)
	}

	if err = parent.Reclaim(); err == nil || !strings.Contains(err.Error(), "has not started") {
		t.Fatalf("there is nothing to reclaim before the process starts: %v", err)
	}
	// The child's ends are still open here, so the write has somewhere to go.
	if err = parent.Commit(); err != nil {
		t.Fatalf("commit writes to the child's channel: %v", err)
	}
	if err = parent.Commit(); err == nil || !strings.Contains(err.Error(), "already committed") {
		t.Fatalf("ownership is transferred exactly once: %v", err)
	}
}
