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
	"github.com/thecodingrasta/testdesk/internal/domain"
	"github.com/thecodingrasta/testdesk/internal/manager"
	"github.com/thecodingrasta/testdesk/internal/mcp"
)

// gatedGoProject is the ParaGit shape: a package whose TestMain exits non-zero
// in `go test -list` mode after printing all its tests.
func gatedGoProject(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	files := map[string]string{
		"go.mod":         "module example.test/gated\n\ngo 1.22\n",
		"gated/gated.go": "package gated\n",
		"gated/gated_test.go": `package gated

import (
	"fmt"
	"os"
	"sync/atomic"
	"testing"
)

var ran atomic.Int32

func TestMain(m *testing.M) {
	code := m.Run()
	if ran.Load() == 0 {
		fmt.Println("gate: nothing ran")
		os.Exit(1)
	}
	os.Exit(code)
}

func TestOne(t *testing.T)   { ran.Add(1) }
func TestTwo(t *testing.T)   { ran.Add(1) }
func TestThree(t *testing.T) { ran.Add(1) }
`,
	}
	for name, content := range files {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cfg := config.Detect(root)
	cfg.Workspace = filepath.Join(t.TempDir(), "workspace")
	if err := config.Save(root, cfg); err != nil {
		t.Fatal(err)
	}
	return root
}

func callTool(t *testing.T, mgr *manager.Manager, name string, arguments string) map[string]any {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	request := fmt.Sprintf(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":%q,"arguments":%s}}`+"\n", name, arguments)
	var out bytes.Buffer
	if err := mcp.New(mgr).Serve(ctx, strings.NewReader(request), &out); err != nil {
		t.Fatal(err)
	}
	var response struct {
		Result struct {
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
		} `json:"result"`
		Error *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(bytes.TrimSpace(out.Bytes()), &response); err != nil {
		t.Fatalf("response is not JSON: %v\n%s", err, out.String())
	}
	if response.Error != nil || len(response.Result.Content) == 0 {
		t.Fatalf("tool call failed: %+v\n%s", response.Error, out.String())
	}
	var payload map[string]any
	if err := json.Unmarshal([]byte(response.Result.Content[0].Text), &payload); err != nil {
		t.Fatalf("tool payload is not JSON: %v\n%s", err, response.Result.Content[0].Text)
	}
	return payload
}

func TestDiscoverReportsAGatedPackageAsAShortStructuredNotice(t *testing.T) {
	t.Setenv("TESTDESK_CONFIG_HOME", t.TempDir())
	root := gatedGoProject(t)
	mgr, err := manager.NewFromProject(root)
	if err != nil {
		t.Fatal(err)
	}

	payload := callTool(t, mgr, "testdesk_discover", "{}")
	if count, _ := payload["count"].(float64); count != 3 {
		t.Fatalf("count = %v, want all 3 tests of the gated package: %+v", payload["count"], payload)
	}
	if payload["outcome"] != "completed" {
		t.Fatalf("a gated package is a notice, not a failure: outcome = %v", payload["outcome"])
	}
	warning, _ := payload["warning"].(string)
	if warning == "" || len(warning) > 200 || strings.Contains(warning, "gate: nothing ran") || strings.Contains(warning, "{") {
		t.Fatalf("warning must be one short sentence, not tool output: %q", warning)
	}
	issues, _ := payload["issues"].([]any)
	if len(issues) != 1 {
		t.Fatalf("issues = %+v", payload["issues"])
	}
	issue := issues[0].(map[string]any)
	if issue["code"] != "listed_with_failure" || issue["severity"] != "warning" || issue["listed"] != float64(3) || issue["hint"] == "" {
		t.Fatalf("issue = %+v", issue)
	}
}

func TestSnapshotCarriesTheNoticeSoAnAgentSeesItWithoutRediscovering(t *testing.T) {
	t.Setenv("TESTDESK_CONFIG_HOME", t.TempDir())
	root := gatedGoProject(t)
	mgr, err := manager.NewFromProject(root)
	if err != nil {
		t.Fatal(err)
	}
	callTool(t, mgr, "testdesk_discover", "{}")

	// A fresh process (a new manager) must still know why the catalog looks as it does.
	reopened, err := manager.NewFromProject(root)
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := reopened.Snapshot(domain.Filter{})
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.TestCount != 3 || len(snapshot.DiscoveryIssues) != 1 {
		t.Fatalf("tests=%d issues=%+v", snapshot.TestCount, snapshot.DiscoveryIssues)
	}
	status := callTool(t, reopened, "testdesk_run_status", "{}")
	if status["discoveryWarning"] == nil || status["discoveryIssues"] != float64(1) {
		t.Fatalf("the status payload hides the notice: %+v", status)
	}
}
