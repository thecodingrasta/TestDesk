package mcp

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/thecodingrasta/testdesk/internal/config"
	"github.com/thecodingrasta/testdesk/internal/domain"
	"github.com/thecodingrasta/testdesk/internal/manager"
	"github.com/thecodingrasta/testdesk/internal/runner"
)

// stabilityRunner stands in for the project's test tool. Discovery lists a fixed
// number of tests and a run takes a short, varying time, so the test is about how
// TestDesk handles many projects and agents at once, not about any real tool.
type stabilityRunner struct {
	tests int
	delay time.Duration
	runs  *atomic.Int64
}

func (r stabilityRunner) Run(ctx context.Context, command domain.CommandSpec, onEvent func(runner.Event)) (runner.Result, error) {
	started := time.Now()
	var out strings.Builder
	if len(command.Args) > 0 && command.Args[0] == "discover" {
		for i := 0; i < r.tests; i++ {
			fmt.Fprintf(&out, "Test%03d\n", i)
		}
	} else {
		r.runs.Add(1)
		select {
		case <-time.After(r.delay + time.Duration(r.runs.Load()%5)*time.Millisecond):
		case <-ctx.Done():
			return runner.Result{}, ctx.Err()
		}
		fmt.Fprintf(&out, "ran %d tests\n", r.tests)
	}
	if onEvent != nil {
		for _, line := range strings.Split(strings.TrimSpace(out.String()), "\n") {
			onEvent(runner.Event{Type: runner.EventStdout, Line: line, Timestamp: time.Now()})
		}
	}
	return runner.Result{Stdout: out.String(), Started: started, Finished: time.Now()}, nil
}

// runIDPattern matches a run identifier such as 20261212T210100.413417000.
var runIDPattern = regexp.MustCompile(`\d{8}T\d{6}\.\d+`)

func uniqueRunIDs(text string) map[string]struct{} {
	found := map[string]struct{}{}
	for _, id := range runIDPattern.FindAllString(text, -1) {
		found[id] = struct{}{}
	}
	return found
}

func stabilityScale(t *testing.T, name string, fallback int) int {
	t.Helper()
	if raw := os.Getenv(name); raw != "" {
		value, err := strconv.Atoi(raw)
		if err != nil || value < 1 {
			t.Fatalf("%s must be a positive integer, got %q", name, raw)
		}
		return value
	}
	return fallback
}

// agent is one MCP client connected to the shared owner over its own pipe, as a
// stdio bridge is.
type agent struct {
	t       *testing.T
	name    string
	input   *io.PipeWriter
	replies chan response
	nextID  int
	done    chan struct{}
}

func connectAgent(t *testing.T, server *Server, name string) *agent {
	t.Helper()
	inputReader, inputWriter := io.Pipe()
	outputReader, outputWriter := io.Pipe()
	a := &agent{t: t, name: name, input: inputWriter, replies: make(chan response, 64), done: make(chan struct{})}
	go func() {
		defer close(a.done)
		_ = server.ServeConnection(inputReader, outputWriter)
		_ = outputWriter.Close()
	}()
	go func() {
		scanner := bufio.NewScanner(outputReader)
		scanner.Buffer(make([]byte, 1<<20), 16<<20)
		for scanner.Scan() {
			var res response
			if json.Unmarshal(scanner.Bytes(), &res) == nil && len(res.ID) > 0 {
				a.replies <- res
			}
		}
		close(a.replies)
	}()
	return a
}

// call makes one tool call and returns the text the tool answered with.
func (a *agent) call(tool string, arguments string) (string, error) {
	a.nextID++
	id := a.nextID
	if _, err := fmt.Fprintf(a.input, `{"jsonrpc":"2.0","id":%d,"method":"tools/call","params":{"name":%q,"arguments":%s}}`+"\n", id, tool, arguments); err != nil {
		return "", err
	}
	deadline := time.After(60 * time.Second)
	for {
		select {
		case res, open := <-a.replies:
			if !open {
				return "", fmt.Errorf("%s: connection closed during %s", a.name, tool)
			}
			if string(res.ID) != strconv.Itoa(id) {
				continue
			}
			if res.Error != nil {
				return "", fmt.Errorf("%s: %s: %s", a.name, tool, res.Error.Message)
			}
			raw, _ := json.Marshal(res.Result)
			var result struct {
				IsError bool `json:"isError"`
				Content []struct {
					Text string `json:"text"`
				} `json:"content"`
			}
			if err := json.Unmarshal(raw, &result); err != nil {
				return "", err
			}
			text := ""
			if len(result.Content) > 0 {
				text = result.Content[0].Text
			}
			if result.IsError {
				return text, fmt.Errorf("%s: %s failed: %s", a.name, tool, text)
			}
			return text, nil
		case <-deadline:
			return "", fmt.Errorf("%s: %s did not answer within a minute", a.name, tool)
		}
	}
}

func (a *agent) close() {
	_ = a.input.Close()
	<-a.done
}

type latencies struct {
	mu      sync.Mutex
	samples map[string][]time.Duration
}

func (l *latencies) add(tool string, d time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.samples == nil {
		l.samples = map[string][]time.Duration{}
	}
	l.samples[tool] = append(l.samples[tool], d)
}

func percentile(samples []time.Duration, p float64) time.Duration {
	if len(samples) == 0 {
		return 0
	}
	sorted := append([]time.Duration(nil), samples...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i] < sorted[j] })
	return sorted[int(float64(len(sorted)-1)*p)]
}

// TestManyProjectsAndAgentsShareOneOwner is the stability check for the way a team
// of agents uses TestDesk: one owner, many projects, many agents, all at once.
//
// Every agent runs every project, and several agents run the same project at the
// same time. It fails if a call errors or a run does not pass, if one project's
// results show up in another, if a run is lost or counted twice, or if goroutines
// or memory do not return to where they started once the agents disconnect.
// TESTDESK_STABILITY_PROJECTS, _AGENTS and _ROUNDS scale it up; the report lines
// it logs are the measurements quoted in docs/ARCHITECTURE.md.
func TestManyProjectsAndAgentsShareOneOwner(t *testing.T) {
	t.Setenv("TESTDESK_CONFIG_HOME", t.TempDir())
	projectCount := stabilityScale(t, "TESTDESK_STABILITY_PROJECTS", 8)
	agentCount := stabilityScale(t, "TESTDESK_STABILITY_AGENTS", 6)
	rounds := stabilityScale(t, "TESTDESK_STABILITY_ROUNDS", 4)
	if testing.Short() {
		projectCount, agentCount, rounds = 3, 3, 2
	}
	const testsPerProject = 40

	var executed atomic.Int64
	roots := make([]string, projectCount)
	names := make([]string, projectCount)
	managers := map[string]*manager.Manager{}
	var managersMu sync.Mutex
	for i := range roots {
		names[i] = fmt.Sprintf("Project-%02d", i)
		roots[i] = t.TempDir()
		provider := domain.Provider{
			ID: "fake", Name: "Fake", Kind: domain.ProviderCustom, Root: ".", Enabled: true,
			Discover: domain.DiscoverSpec{Command: domain.CommandSpec{Exe: "fake", Args: []string{"discover"}}, Parser: "lines"},
			Run:      domain.RunSpec{All: domain.CommandSpec{Exe: "fake", Args: []string{"run"}}},
			Results:  domain.ResultSpec{Format: "none"},
		}
		cfg := config.Normalise(roots[i], domain.ProjectConfig{Version: 1, Name: names[i], Providers: []domain.Provider{provider}})
		if err := config.Save(roots[i], cfg); err != nil {
			t.Fatal(err)
		}
	}
	resolve := func(root string) (*manager.Manager, error) {
		managersMu.Lock()
		defer managersMu.Unlock()
		if mgr, ok := managers[root]; ok {
			return mgr, nil
		}
		cfg, err := config.Load(root)
		if err != nil {
			return nil, err
		}
		mgr, err := manager.New(root, cfg, stabilityRunner{tests: testsPerProject, delay: 15 * time.Millisecond, runs: &executed})
		if err != nil {
			return nil, err
		}
		managers[root] = mgr
		return mgr, nil
	}
	server := NewWithManagerResolver(resolve)

	// Measure from a settled baseline.
	runtime.GC()
	var baseline runtime.MemStats
	runtime.ReadMemStats(&baseline)
	baselineGoroutines := runtime.NumGoroutine()

	setup := connectAgent(t, server, "setup")
	for i, root := range roots {
		if _, err := setup.call("testdesk_project_add", fmt.Sprintf(`{"projectRoot":%q,"name":%q}`, root, names[i])); err != nil {
			t.Fatal(err)
		}
		if _, err := setup.call("testdesk_discover", fmt.Sprintf(`{"project":%q}`, names[i])); err != nil {
			t.Fatal(err)
		}
	}
	setup.close()

	var latency latencies
	timed := func(a *agent, tool string, arguments string) (string, error) {
		started := time.Now()
		text, err := a.call(tool, arguments)
		latency.add(tool, time.Since(started))
		return text, err
	}

	started := time.Now()
	var failures atomic.Int64
	var runsIssued atomic.Int64
	issued := make([]atomic.Int64, projectCount)
	var group sync.WaitGroup
	fail := func(format string, args ...any) {
		failures.Add(1)
		t.Errorf(format, args...)
	}
	for agentIndex := 0; agentIndex < agentCount; agentIndex++ {
		group.Add(1)
		go func(agentIndex int) {
			defer group.Done()
			a := connectAgent(t, server, fmt.Sprintf("agent-%02d", agentIndex))
			defer a.close()
			for round := 0; round < rounds; round++ {
				// Start each agent on a different project so the load is spread, then walk all of them.
				for step := 0; step < projectCount; step++ {
					index := (agentIndex + round + step) % projectCount
					project := names[index]
					arguments := fmt.Sprintf(`{"project":%q}`, project)
					if _, err := timed(a, "testdesk_run", arguments); err != nil {
						fail("%v", err)
						continue
					}
					runsIssued.Add(1)
					issued[index].Add(1)
					status, err := timed(a, "testdesk_run_status", arguments)
					if err != nil {
						fail("%v", err)
					} else if !strings.Contains(status, project) && !strings.Contains(status, `"status"`) {
						fail("%s status for %s did not describe a run: %s", a.name, project, status)
					}
					waited, err := timed(a, "testdesk_wait", fmt.Sprintf(`{"project":%q,"timeoutMs":55000}`, project))
					if err != nil {
						fail("%v", err)
						continue
					}
					if strings.Contains(waited, `"status":"failed"`) || strings.Contains(waited, `"status":"timed_out"`) || strings.Contains(waited, `"status":"cancelled"`) {
						fail("%s run of %s did not pass: %s", a.name, project, waited)
					}
					for _, other := range names {
						if other != project && strings.Contains(waited, other) {
							fail("%s: the result for %s mentions another project, %s", a.name, project, other)
						}
					}
					if _, err := timed(a, "testdesk_snapshot", arguments); err != nil {
						fail("%v", err)
					}
				}
			}
		}(agentIndex)
	}
	group.Wait()
	elapsed := time.Since(started)

	// Every run an agent was told about must be on disk exactly once, for its own project.
	reader := connectAgent(t, server, "auditor")
	totalRecorded := 0
	for index, project := range names {
		text, err := reader.call("testdesk_history", fmt.Sprintf(`{"project":%q,"limit":500}`, project))
		if err != nil {
			t.Fatal(err)
		}
		recorded := len(uniqueRunIDs(text))
		want := int(issued[index].Load())
		if recorded != want {
			t.Errorf("%s: %d runs are recorded for %d issued (a run was lost or recorded twice)", project, recorded, want)
		}
		totalRecorded += recorded
	}
	reader.close()
	executedRuns := executed.Load()

	// Once every agent has gone, nothing may be left running.
	settled := false
	var goroutines int
	for attempt := 0; attempt < 100 && !settled; attempt++ {
		runtime.GC()
		goroutines = runtime.NumGoroutine()
		settled = goroutines <= baselineGoroutines+6
		if !settled {
			time.Sleep(50 * time.Millisecond)
		}
	}
	var after runtime.MemStats
	runtime.ReadMemStats(&after)
	growthMB := (float64(after.HeapInuse) - float64(baseline.HeapInuse)) / (1 << 20)

	t.Logf("stability: %d projects x %d agents x %d rounds: %d runs requested, %d executed, %d recorded, %.1fs", projectCount, agentCount, rounds, runsIssued.Load(), executedRuns, totalRecorded, elapsed.Seconds())
	for _, tool := range []string{"testdesk_run", "testdesk_run_status", "testdesk_wait", "testdesk_snapshot"} {
		samples := latency.samples[tool]
		t.Logf("stability: %-20s calls=%-5d p50=%-8s p95=%-8s max=%s", tool, len(samples), percentile(samples, 0.5).Round(time.Millisecond), percentile(samples, 0.95).Round(time.Millisecond), percentile(samples, 1).Round(time.Millisecond))
	}
	t.Logf("stability: goroutines %d -> %d, heap in use %+.1f MB, peak heap %.1f MB", baselineGoroutines, goroutines, growthMB, float64(after.HeapSys)/(1<<20))

	if failures.Load() > 0 {
		t.Fatalf("%d calls failed", failures.Load())
	}
	if !settled {
		buf := make([]byte, 1<<16)
		n := runtime.Stack(buf, true)
		t.Fatalf("goroutines did not return to the baseline (%d, now %d):\n%s", baselineGoroutines, goroutines, buf[:n])
	}
	if growthMB > 64 {
		t.Fatalf("heap grew by %.1f MB across the run", growthMB)
	}
	if executedRuns == 0 {
		t.Fatal("no run was executed")
	}
}
