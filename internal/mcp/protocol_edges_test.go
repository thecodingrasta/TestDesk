package mcp_test

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/thecodingrasta/testdesk/internal/config"
	"github.com/thecodingrasta/testdesk/internal/domain"
	"github.com/thecodingrasta/testdesk/internal/manager"
	"github.com/thecodingrasta/testdesk/internal/mcp"
)

// serveLines sends newline-delimited requests down one connection and returns
// the responses keyed by id, in the order a client would read them.
func serveLines(t *testing.T, server *mcp.Server, lines ...string) []map[string]any {
	t.Helper()
	var out bytes.Buffer
	if err := server.Serve(context.Background(), strings.NewReader(strings.Join(lines, "\n")+"\n"), &out); err != nil {
		t.Fatal(err)
	}
	var responses []map[string]any
	for _, line := range strings.Split(strings.TrimSpace(out.String()), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var response map[string]any
		if err := json.Unmarshal([]byte(line), &response); err != nil {
			t.Fatalf("response %q is not JSON: %v", line, err)
		}
		responses = append(responses, response)
	}
	return responses
}

func errorMessage(response map[string]any) string {
	if rpc, ok := response["error"].(map[string]any); ok {
		message, _ := rpc["message"].(string)
		return message
	}
	return ""
}

func errorCode(response map[string]any) float64 {
	if rpc, ok := response["error"].(map[string]any); ok {
		code, _ := rpc["code"].(float64)
		return code
	}
	return 0
}

func resultText(t *testing.T, response map[string]any) string {
	t.Helper()
	result, ok := response["result"].(map[string]any)
	if !ok {
		t.Fatalf("no result in %v", response)
	}
	if contents, ok := result["contents"].([]any); ok {
		return contents[0].(map[string]any)["text"].(string)
	}
	if messages, ok := result["messages"].([]any); ok {
		return messages[0].(map[string]any)["content"].(map[string]any)["text"].(string)
	}
	t.Fatalf("result has neither contents nor messages: %v", result)
	return ""
}

func TestProtocolErrorsAreAnsweredAndTheConnectionSurvives(t *testing.T) {
	t.Setenv("TESTDESK_CONFIG_HOME", t.TempDir())
	configured := t.TempDir()
	if err := config.Save(configured, domain.ProjectConfig{Version: 1, Name: "session-project"}); err != nil {
		t.Fatal(err)
	}
	sessionParams, _ := json.Marshal(map[string]any{"projectRoot": configured})
	relativeParams := `{"projectRoot":"relative/path"}`

	responses := serveLines(t, mcp.New(nil),
		`this is not JSON`,
		``,
		`{"jsonrpc":"2.0","id":1,"method":"nope"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"testdesk_does_not_exist","arguments":{}}}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":"not an object"}`,
		`{"jsonrpc":"2.0","id":4,"method":"testdesk/session","params":`+relativeParams+`}`,
		`{"jsonrpc":"2.0","id":5,"method":"testdesk/session","params":"nope"}`,
		`{"jsonrpc":"2.0","id":6,"method":"testdesk/session","params":`+string(sessionParams)+`}`,
		`{"jsonrpc":"2.0","id":7,"method":"resources/read","params":{"uri":"testdesk://capabilities"}}`,
		`{"jsonrpc":"2.0","id":8,"method":"resources/read","params":{"uri":"testdesk://projects"}}`,
		`{"jsonrpc":"2.0","id":9,"method":"resources/read","params":{"uri":"testdesk://missing"}}`,
		`{"jsonrpc":"2.0","id":10,"method":"prompts/get","params":{"name":"testdesk-debug-failure","arguments":{"runId":"run-42"}}}`,
		`{"jsonrpc":"2.0","id":11,"method":"prompts/get","params":{"name":"testdesk-plan-suite","arguments":{"provider":"go"}}}`,
		`{"jsonrpc":"2.0","id":12,"method":"prompts/get","params":{"name":"testdesk-verify-changes","arguments":{"module":"auth"}}}`,
		`{"jsonrpc":"2.0","id":13,"method":"prompts/get","params":{"name":"missing"}}`,
		`{"jsonrpc":"2.0","id":14,"method":"ping"}`,
	)
	byID := map[float64]map[string]any{}
	var parseError map[string]any
	for _, response := range responses {
		if id, ok := response["id"].(float64); ok {
			byID[id] = response
		} else {
			parseError = response
		}
	}
	if parseError == nil || errorCode(parseError) != -32700 {
		t.Fatalf("malformed JSON must be answered with a parse error: %v", parseError)
	}
	if len(responses) != 15 {
		t.Fatalf("every request, and nothing else, gets an answer: got %d responses", len(responses))
	}

	for id, want := range map[float64]string{
		1: "method not found", 2: "unknown tool", 3: "", 4: "absolute configured project root", 5: "", 9: "not found", 13: "not found",
	} {
		if errorMessage(byID[id]) == "" || !strings.Contains(errorMessage(byID[id]), want) {
			t.Errorf("request %v: error %q, want it to mention %q", id, errorMessage(byID[id]), want)
		}
	}
	if errorCode(byID[1]) != -32601 || errorCode(byID[4]) != -32602 || errorCode(byID[5]) != -32602 {
		t.Errorf("error codes: %v %v %v", errorCode(byID[1]), errorCode(byID[4]), errorCode(byID[5]))
	}

	if session, _ := byID[6]["result"].(map[string]any); session == nil || !strings.EqualFold(filepath.Clean(session["projectRoot"].(string)), filepath.Clean(configured)) {
		t.Fatalf("session binding: %v", byID[6])
	}
	if !strings.Contains(resultText(t, byID[7]), "workflow") {
		t.Fatal("the capabilities resource must carry the workflow")
	}
	if !strings.Contains(resultText(t, byID[8]), "session-project") {
		t.Fatalf("the projects resource must list the session project: %s", resultText(t, byID[8]))
	}
	for id, want := range map[float64]string{10: "run-42", 11: `"go"`, 12: "auth"} {
		if !strings.Contains(resultText(t, byID[id]), want) {
			t.Errorf("prompt %v does not carry its argument %s", id, want)
		}
	}
	if byID[14]["result"] == nil {
		t.Fatal("ping must succeed")
	}
}

// Each case sends a tool call that must be refused with an explanation. They are
// the contract an agent relies on when it passes the wrong thing.
func TestToolsRefuseBadArgumentsWithAnExplanation(t *testing.T) {
	t.Setenv("TESTDESK_CONFIG_HOME", t.TempDir())
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	project := copySampleProject(t)
	mgr, err := manager.NewFromProject(project)
	if err != nil {
		t.Fatal(err)
	}
	server := mcp.New(mgr)
	empty := t.TempDir()
	file := filepath.Join(t.TempDir(), "file.txt")
	if err = os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		tool string
		args map[string]any
		want string
	}{
		{"testdesk_plan", map[string]any{"project": "no-such-project"}, "unknown project"},
		{"testdesk_project_activate", map[string]any{}, "project is required"},
		{"testdesk_project_activate", map[string]any{"projectRoot": empty}, "does not contain"},
		{"testdesk_project_add", map[string]any{"projectRoot": "relative-folder-that-does-not-exist"}, ""},
		{"testdesk_project_add", map[string]any{"projectRoot": filepath.Join(empty, "absent")}, ""},
		{"testdesk_project_add", map[string]any{"projectRoot": file}, "not a directory"},
		{"testdesk_project_forget_missing", map[string]any{"projectRoot": filepath.Join(empty, "never-registered")}, "not registered"},
		{"testdesk_artifacts", map[string]any{}, "runId is required"},
		{"testdesk_artifacts", map[string]any{"runId": "no-such-run"}, ""},
		{"testdesk_diagnostics", map[string]any{"runId": "no-such-run"}, ""},
		{"testdesk_test_details", map[string]any{}, "'testId' or 'testName'"},
		{"testdesk_test_details", map[string]any{"testId": "go:does.not.Exist"}, ""},
		{"testdesk_run", map[string]any{"project": "no-such-project"}, "unknown project"},
		{"testdesk_rerun_failed", map[string]any{"runId": "no-such-run"}, ""},
		{"testdesk_control", map[string]any{"action": "dance"}, ""},
	}
	for _, test := range tests {
		responses := serveLines(t, server, mustRequest(t, test.tool, test.args))
		message := errorMessage(responses[0])
		if message == "" {
			t.Errorf("%s %v succeeded", test.tool, test.args)
			continue
		}
		if !strings.Contains(message, test.want) {
			t.Errorf("%s %v: %q, want it to mention %q", test.tool, test.args, message, test.want)
		}
	}
}

func mustRequest(t *testing.T, tool string, args map[string]any) string {
	t.Helper()
	body, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{"name": tool, "arguments": args}})
	if err != nil {
		t.Fatal(err)
	}
	return string(body)
}

func toolPayload(t *testing.T, server *mcp.Server, tool string, args map[string]any) map[string]any {
	t.Helper()
	responses := serveLines(t, server, mustRequest(t, tool, args))
	if message := errorMessage(responses[0]); message != "" {
		t.Fatalf("%s %v: %s", tool, args, message)
	}
	text := responses[0]["result"].(map[string]any)["content"].([]any)[0].(map[string]any)["text"].(string)
	var payload map[string]any
	if err := json.Unmarshal([]byte(text), &payload); err != nil {
		t.Fatal(err)
	}
	return payload
}

func TestProjectLifecycleAndRunDataOverMCP(t *testing.T) {
	t.Setenv("TESTDESK_CONFIG_HOME", t.TempDir())
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	project := copySampleProject(t)
	mgr, err := manager.NewFromProject(project)
	if err != nil {
		t.Fatal(err)
	}
	server := mcp.New(mgr)

	// Registering an empty folder creates a configuration; a rename is saved to it.
	fresh := t.TempDir()
	added := toolPayload(t, server, "testdesk_project_add", map[string]any{"projectRoot": fresh, "name": "fresh-name", "activate": false})
	if added["created"] != true || added["name"] != "fresh-name" || added["active"] != false {
		t.Fatalf("project_add: %v", added)
	}
	if saved, err := config.Load(fresh); err != nil || saved.Name != "fresh-name" {
		t.Fatalf("the new configuration must carry the chosen name: %v %+v", err, saved.Name)
	}
	again := toolPayload(t, server, "testdesk_project_add", map[string]any{"projectRoot": fresh, "name": "renamed", "activate": true})
	if again["created"] != false || again["name"] != "renamed" || again["active"] != true {
		t.Fatalf("re-adding renames and activates: %v", again)
	}

	// No built-in provider matches an empty folder, so configuring it must say so.
	responses := serveLines(t, server, mustRequest(t, "testdesk_project_configure", map[string]any{"project": fresh}))
	if !strings.Contains(errorMessage(responses[0]), "no built-in test providers") {
		t.Fatalf("configure on an empty project: %v", responses[0])
	}
	// In a Go module the built-in provider is detected; replacing swaps the list for it
	// and merging keeps what is already there.
	module := t.TempDir()
	for name, body := range map[string]string{"go.mod": "module example.test/m\n\ngo 1.21\n", "m_test.go": "package m\n\nimport \"testing\"\n\nfunc TestM(t *testing.T) {}\n"} {
		if err = os.WriteFile(filepath.Join(module, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	toolPayload(t, server, "testdesk_project_add", map[string]any{"projectRoot": module, "name": "module", "activate": false})
	replaced := toolPayload(t, server, "testdesk_project_configure", map[string]any{"project": module, "replaceProviders": true})
	if replaced["replaced"] != true || replaced["providers"].(float64) < 1 {
		t.Fatalf("configure with replace: %v", replaced)
	}
	merged := toolPayload(t, server, "testdesk_project_configure", map[string]any{"project": module})
	if merged["replaced"] != false || merged["providersAdded"] != float64(0) {
		t.Fatalf("configure again must not duplicate providers: %v", merged)
	}

	// A registered project whose folder has gone is removable, but not while loaded.
	gone := t.TempDir()
	toolPayload(t, server, "testdesk_project_add", map[string]any{"projectRoot": gone, "name": "gone", "activate": true})
	if err = os.RemoveAll(gone); err != nil {
		t.Fatal(err)
	}
	responses = serveLines(t, server, mustRequest(t, "testdesk_project_forget_missing", map[string]any{"projectRoot": gone}))
	if !strings.Contains(errorMessage(responses[0]), "loaded in this session") {
		t.Fatalf("a loaded project must not be forgotten: %v", responses[0])
	}

	// Paging and name or id lookups.
	page := toolPayload(t, server, "testdesk_projects", map[string]any{"limit": "1", "offset": -4})
	if page["limit"] != float64(1) || page["offset"] != float64(0) || len(page["projects"].([]any)) != 1 {
		t.Fatalf("string limits and negative offsets must be normalised: %v", page)
	}
	if past := toolPayload(t, server, "testdesk_projects", map[string]any{"offset": 9999}); past["offset"] != past["total"] || len(past["projects"].([]any)) != 0 {
		t.Fatalf("an offset past the end is clamped to the end: %v", past)
	}
	if small := toolPayload(t, server, "testdesk_projects", map[string]any{"limit": -3}); small["limit"] != float64(50) {
		t.Fatalf("a non-positive limit falls back to the default: %v", small)
	}

	// Run data: plan with a string provider filter, history paging, clamped diagnostics.
	toolPayload(t, server, "testdesk_discover", map[string]any{"project": project})
	// A provider id given as a bare string is accepted, and an unknown one is refused
	// rather than quietly selecting nothing.
	responses = serveLines(t, server, mustRequest(t, "testdesk_plan", map[string]any{"project": project, "providerIds": "no-such-provider"}))
	if !strings.Contains(errorMessage(responses[0]), "unknown or disabled provider") {
		t.Fatalf("an unknown provider must be refused: %v", responses[0])
	}
	run := toolPayload(t, server, "testdesk_run", map[string]any{"project": project, "query": "ValidOrder"})
	runID, _ := run["runId"].(string)
	if runID == "" {
		t.Fatalf("run: %v", run)
	}
	toolPayload(t, server, "testdesk_wait", map[string]any{"project": project, "timeoutMs": 60000})

	for name, args := range map[string]map[string]any{
		"zero limit":       {"limit": 0},
		"huge limit":       {"limit": 100000},
		"negative offset":  {"offset": -1},
		"offset past end":  {"offset": 100000},
		"status filter":    {"status": "passed"},
		"unmatched status": {"status": "cancelled"},
	} {
		args["project"] = project
		history := toolPayload(t, server, "testdesk_history", args)
		if history["runs"] == nil && history["total"] == nil {
			t.Errorf("history %s: %v", name, history)
		}
	}
	for name, maxBytes := range map[string]int{"default": 0, "huge": 100000000, "tiny": 16} {
		diagnostics := toolPayload(t, server, "testdesk_diagnostics", map[string]any{"project": project, "runId": runID, "maxBytes": maxBytes, "includeRun": false, "includeLog": name != "tiny"})
		if diagnostics["path"] == nil {
			t.Errorf("diagnostics %s: %v", name, diagnostics)
		}
		if _, hasRun := diagnostics["run"]; hasRun {
			t.Errorf("includeRun=false must omit the run: %v", diagnostics)
		}
		if _, hasLog := diagnostics["log"]; hasLog != (name != "tiny") {
			t.Errorf("includeLog handling for %s: %v", name, diagnostics)
		}
	}
}
