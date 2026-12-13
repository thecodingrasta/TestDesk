# Multi-project operation

TestDesk keeps a per-user registry of recent projects under the OS user configuration directory. Each project owns an independent `.testdesk` workspace with its own test catalog, run history, logs, and diagnostics.

![Projects screen showing TestDesk with an Active badge and Workcopy with a Switch button, plus Add Project](assets/screenshots/projects.png)

Use the active-project dropdown in the manager header (or compact widget project selector when multiple projects are active) to switch views quickly. On the **Projects** screen you can:

- view provider/test counts and last-opened timestamps;
- **Switch** to another configured workspace (the currently selected workspace shows an **Active** badge);
- **Add Project**, browse to a folder, **Preview Detection**, and register it;
- **Refresh** provider configuration or **Rename** the display name;
- **Forget** a project entry without deleting files in the repository.

<img src="assets/screenshots/compact-multi-project.png" width="480" alt="Compact controller with the project switcher dropdown showing TestDesk and Workcopy">

Over MCP, use `testdesk_projects`, `testdesk_project_add`, and `testdesk_project_activate`. Calling `testdesk_project_activate` updates only that MCP connection's session default without cancelling or modifying other projects. Every project-scoped MCP tool also accepts an optional `project` parameter (name or absolute root) so agents can run and inspect tests across multiple repositories concurrently.

## Many agents, one desktop

A team of agents on one machine shares one desktop. Each agent's MCP bridge opens its own authenticated session, and each project has one queue, so several agents can ask for runs of the same project and the runs queue in order while other projects run alongside. One agent stopping or disconnecting cancels only its own work.

The desktop listens on the loopback interface only, and admits a session only for a random 256-bit token, compared in constant time. The token sits in a lease file in your configuration directory, which is written readable by your account only (mode 0600 on Linux and macOS; on Windows it takes the access of your profile folder). Any program running as you can read it, as any program running as you can already run your tests. `scripts/desktop_stability.py` checks that a client with the wrong token is refused.

### Measured

Two checks run on every change.

`TestManyProjectsAndAgentsShareOneOwner` (`internal/mcp/stability_test.go`) drives the owner in process with a fake test tool. Every agent runs every project, with several agents on one project at a time. It fails if a call errors, a run fails, a result names another project, a run is lost or recorded twice, or goroutines or memory do not return to where they started once the agents disconnect.

`scripts/desktop_stability.py` runs the same shape against the packaged desktop, with a real process for every run.

| Check | Shape | Result |
| --- | --- | --- |
| In process | 20 projects, 16 agents, 5 rounds: 1,600 runs | 1,600 recorded once each, 19.8 s. Run request p50 9 ms, p95 60 ms. Goroutines 2 before and after. Heap +1.9 MB |
| Packaged desktop | 6 projects, 8 agents, 6 rounds: 336 runs | 336 recorded once each, 11.7 runs a second. Run request p50 7.5 ms, p95 43 ms. Snapshot p95 169 ms. After a warm-up round, memory 41 to 43 MB, threads 35 to 35, handles 550 to 557 |
| Packaged desktop, machine busy | the same, while another program held the CPU near 100% | 336 recorded once each, 6.5 runs a second. Run request p50 24 ms, p95 207 ms. Memory 42 to 43 MB, and the second half of the run added 0 MB, -2 threads and +1 handle |

The same packaged check also passes on Linux under a virtual display (4 projects, 4 agents, 2 rounds: 48 runs recorded once each, memory 188 to 188 MB and threads 36 to 36), and CI runs it on every platform. The figures above come from one Windows 11 machine and a trivial test tool, so they show how much TestDesk adds, not how fast your tests are. Waiting for a run is dominated by the queue ahead of it, and throughput follows how busy the machine is, as the two packaged rows show. What stays the same under load is that nothing fails, every run is recorded once, and memory, threads and handles stop growing. The script judges growth by comparing its two halves, because handles and threads settle upward after the first runs. To run the same checks at another size:

```powershell
python scripts/desktop_stability.py dist/TestDesk.exe --projects 12 --agents 16 --rounds 4
$env:TESTDESK_STABILITY_PROJECTS = '20'; $env:TESTDESK_STABILITY_AGENTS = '16'; go test ./internal/mcp -run TestManyProjectsAndAgents -v
```
