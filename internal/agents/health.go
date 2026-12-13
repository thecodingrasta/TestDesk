package agents

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
)

// Health says whether TestDesk is set up for a workspace (an agent host such as
// Claude or Codex) and whether that setup would work if the host started now.
type Health string

const (
	// HealthActive: the workspace's config launches an existing TestDesk with the mcp argument.
	HealthActive Health = "active"
	// HealthMisconfigured: the entry exists but the host would not start the MCP
	// server from it (switched off, or the mcp argument is missing).
	HealthMisconfigured Health = "misconfigured"
	// HealthBroken: the entry cannot work (the program is gone, or the file cannot be read).
	HealthBroken Health = "broken"
	// HealthDetected: the workspace is present and TestDesk is not set up for it yet.
	HealthDetected Health = "detected"
	// HealthAvailable: the workspace was not found.
	HealthAvailable Health = "available"
)

func (h Health) severity() int {
	switch h {
	case HealthBroken:
		return 3
	case HealthMisconfigured:
		return 2
	case HealthActive:
		return 1
	default:
		return 0
	}
}

type configFormat int

const (
	// formatServers is a JSON object holding servers by name under Key, each with
	// command and args.
	formatServers configFormat = iota
	// formatOpenCode is the same shape but with command as one array.
	formatOpenCode
	// formatCodexTOML is a [mcp_servers.testdesk] table.
	formatCodexTOML
)

// configSource is one file an agent reads its MCP servers from.
type configSource struct {
	Path   string
	Key    string
	Format configFormat
}

// serverEntry is the part of the TestDesk entry that decides whether it runs.
type serverEntry struct {
	Command  string
	Args     []string
	Disabled bool
}

// sources lists every file that can hold the TestDesk entry for a target. The
// lists match what Detect uses to decide a target is installed.
func (i Installer) sources(target TargetID) []configSource {
	switch target {
	case TargetClaude:
		return []configSource{
			{Path: filepath.Join(i.ProjectRoot, ".mcp.json"), Key: "mcpServers"},
			{Path: claudeDesktopConfigPath(), Key: "mcpServers"},
		}
	case TargetCursorGemini:
		return []configSource{
			{Path: filepath.Join(homeDir(), ".gemini", "config", "mcp_config.json"), Key: "mcpServers"},
			{Path: filepath.Join(homeDir(), ".gemini", "antigravity", "mcp_config.json"), Key: "mcpServers"},
			{Path: filepath.Join(i.ProjectRoot, ".cursor", "mcp.json"), Key: "mcpServers"},
		}
	case TargetWindsurf:
		return []configSource{{Path: filepath.Join(homeDir(), ".codeium", "windsurf", "mcp_config.json"), Key: "mcpServers"}}
	case TargetCline:
		path := filepath.Join(i.ProjectRoot, ".vscode", "mcp.json")
		return []configSource{{Path: path, Key: "servers"}, {Path: path, Key: "mcpServers"}}
	case TargetCodex:
		return []configSource{{Path: filepath.Join(homeDir(), ".codex", "config.toml"), Format: formatCodexTOML}}
	case TargetOpenCode:
		return []configSource{{Path: filepath.Join(i.ProjectRoot, "opencode.json"), Key: "mcp", Format: formatOpenCode}}
	default:
		return nil
	}
}

// assess reports the health of one target and, unless it is active and
// unremarkable, a sentence that says why.
func (i Installer) assess(workspace Workspace) (Health, string) {
	worst := Health("")
	detail := ""
	record := func(level Health, text string) {
		if level.severity() > worst.severity() {
			worst, detail = level, text
		}
	}
	for _, source := range i.sources(workspace.ID) {
		entry, state := readEntry(source)
		switch state {
		case entryAbsent:
			continue
		case entryUnreadable:
			record(HealthBroken, fmt.Sprintf("%s cannot be read as %s, so this workspace will ignore TestDesk. Reinstall to repair it (a backup is kept).", filepath.Base(source.Path), formatName(source.Format)))
		default:
			level, text := i.checkEntry(entry)
			record(level, text)
		}
	}
	if worst != "" {
		return worst, detail
	}
	if workspace.Detected {
		return HealthDetected, "TestDesk is not set up for this workspace yet."
	}
	return HealthAvailable, "This workspace was not found on this machine."
}

func formatName(format configFormat) string {
	if format == formatCodexTOML {
		return "TOML"
	}
	return "JSON"
}

func (i Installer) checkEntry(entry serverEntry) (Health, string) {
	command := strings.TrimSpace(entry.Command)
	if command == "" {
		return HealthBroken, "The TestDesk entry has no command to run. Reinstall to repair it."
	}
	resolved, err := resolveCommand(command)
	if err != nil {
		return HealthBroken, fmt.Sprintf("%s was not found, so this workspace cannot start TestDesk. Reinstall to point it at this copy.", command)
	}
	if len(entry.Args) == 0 || entry.Args[len(entry.Args)-1] != "mcp" {
		return HealthMisconfigured, "The entry starts TestDesk without the mcp argument, so no MCP server runs. Reinstall to correct it."
	}
	if entry.Disabled {
		return HealthMisconfigured, "The entry is switched off in this workspace's config. Enable it there or reinstall."
	}
	if i.BinaryPath != "" && !sameFile(resolved, i.BinaryPath) {
		return HealthActive, fmt.Sprintf("Runs %s, a different copy from the one you are using now.", resolved)
	}
	return HealthActive, ""
}

type entryState int

const (
	entryAbsent entryState = iota
	entryFound
	entryUnreadable
)

func readEntry(source configSource) (serverEntry, entryState) {
	data, err := os.ReadFile(source.Path)
	if err != nil {
		return serverEntry{}, entryAbsent
	}
	if source.Format == formatCodexTOML {
		return readTOMLEntry(string(data))
	}
	root := map[string]any{}
	if err := json.Unmarshal(data, &root); err != nil {
		// A file that is not JSON only matters if it was meant to hold our entry.
		if strings.Contains(strings.ToLower(string(data)), ServerID) {
			return serverEntry{}, entryUnreadable
		}
		return serverEntry{}, entryAbsent
	}
	servers, ok := root[source.Key].(map[string]any)
	if !ok {
		return serverEntry{}, entryAbsent
	}
	raw, ok := servers[ServerID].(map[string]any)
	if !ok {
		if _, present := servers[ServerID]; present {
			return serverEntry{}, entryUnreadable
		}
		return serverEntry{}, entryAbsent
	}
	entry := serverEntry{}
	if source.Format == formatOpenCode {
		parts := stringList(raw["command"])
		if len(parts) > 0 {
			entry.Command, entry.Args = parts[0], parts[1:]
		}
	} else {
		entry.Command, _ = raw["command"].(string)
		entry.Args = stringList(raw["args"])
	}
	if disabled, ok := raw["disabled"].(bool); ok && disabled {
		entry.Disabled = true
	}
	if enabled, ok := raw["enabled"].(bool); ok && !enabled {
		entry.Disabled = true
	}
	return entry, entryFound
}

func stringList(value any) []string {
	items, ok := value.([]any)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(items))
	for _, item := range items {
		if text, ok := item.(string); ok {
			out = append(out, text)
		}
	}
	return out
}

var tomlStringPattern = regexp.MustCompile(`"((?:[^"\\]|\\.)*)"|'([^']*)'`)

// readTOMLEntry reads the [mcp_servers.testdesk] table. Codex's config is
// hand-edited TOML, so only the keys TestDesk writes are interpreted.
func readTOMLEntry(content string) (serverEntry, entryState) {
	inTable, found := false, false
	entry := serverEntry{}
	for _, line := range strings.Split(content, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "[") && strings.HasSuffix(trimmed, "]") {
			inTable = trimmed == "["+"mcp_servers."+ServerID+"]"
			found = found || inTable
			continue
		}
		if !inTable {
			continue
		}
		key, value, ok := strings.Cut(trimmed, "=")
		if !ok {
			continue
		}
		key, value = strings.TrimSpace(key), strings.TrimSpace(value)
		switch key {
		case "command":
			if values := tomlStrings(value); len(values) > 0 {
				entry.Command = values[0]
			}
		case "args":
			entry.Args = tomlStrings(value)
		case "enabled":
			if value == "false" {
				entry.Disabled = true
			}
		}
	}
	if !found {
		return serverEntry{}, entryAbsent
	}
	return entry, entryFound
}

func tomlStrings(value string) []string {
	var out []string
	for _, match := range tomlStringPattern.FindAllStringSubmatch(value, -1) {
		if match[2] != "" || strings.HasPrefix(match[0], "'") {
			out = append(out, match[2])
			continue
		}
		text, err := strconv.Unquote(`"` + match[1] + `"`)
		if err != nil {
			text = match[1]
		}
		out = append(out, text)
	}
	return out
}

// resolveCommand finds the program an agent would launch. It must exist and, off
// Windows, be executable.
func resolveCommand(command string) (string, error) {
	if !strings.ContainsAny(command, `/\`) {
		return exec.LookPath(command)
	}
	info, err := os.Stat(command)
	if err != nil {
		return "", err
	}
	if info.IsDir() {
		return "", fmt.Errorf("%s is a directory", command)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm()&0o111 == 0 {
		return "", errors.New("not executable")
	}
	return command, nil
}

func sameFile(a string, b string) bool {
	infoA, errA := os.Stat(a)
	infoB, errB := os.Stat(b)
	if errA != nil || errB != nil {
		return filepath.Clean(a) == filepath.Clean(b)
	}
	return os.SameFile(infoA, infoB)
}
