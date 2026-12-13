package mcp_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/thecodingrasta/testdesk/internal/config"
	"github.com/thecodingrasta/testdesk/internal/mcp"
)

func TestProjectAddRequiresExplicitCorruptRecovery(t *testing.T) {
	t.Setenv("TESTDESK_CONFIG_HOME", t.TempDir())
	root := t.TempDir()
	corrupt := []byte("{ not valid json")
	if err := os.WriteFile(filepath.Join(root, config.FileName), corrupt, 0o644); err != nil {
		t.Fatal(err)
	}
	rootJSON, _ := json.Marshal(root)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	var refused bytes.Buffer
	refusedInput := fmt.Sprintf(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"testdesk_project_add","arguments":{"projectRoot":%s,"activate":true}}}`+"\n", rootJSON)
	if err := mcp.New(nil).Serve(ctx, strings.NewReader(refusedInput), &refused); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(refused.String(), `"error"`) || !strings.Contains(refused.String(), "replaceCorrupt=true") {
		t.Fatalf("corrupt config must be rejected without replaceCorrupt: %s", refused.String())
	}
	afterRefusal, _ := os.ReadFile(filepath.Join(root, config.FileName))
	if string(afterRefusal) != string(corrupt) {
		t.Fatal("corrupt config was modified without explicit permission")
	}

	var recovered bytes.Buffer
	recoveredInput := fmt.Sprintf(`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"testdesk_project_add","arguments":{"projectRoot":%s,"activate":true,"replaceCorrupt":true}}}`+"\n", rootJSON)
	if err := mcp.New(nil).Serve(ctx, strings.NewReader(recoveredInput), &recovered); err != nil {
		t.Fatal(err)
	}
	text := recovered.String()
	for _, expected := range []string{`\"recovered\":true`, `\"configurationState\":\"valid\"`, `\"backupPath\"`} {
		if !strings.Contains(text, expected) {
			t.Fatalf("recovery response missing %q: %s", expected, text)
		}
	}
	if _, err := config.Load(root); err != nil {
		t.Fatalf("recovered config is not loadable: %v", err)
	}
	backups, err := filepath.Glob(filepath.Join(root, config.FileName+".corrupt-*.bak"))
	if err != nil || len(backups) != 1 {
		t.Fatalf("expected one preserved corrupt config, got %v (%v)", backups, err)
	}
	backup, _ := os.ReadFile(backups[0])
	if string(backup) != string(corrupt) {
		t.Fatal("backup did not preserve the original corrupt bytes")
	}
}
