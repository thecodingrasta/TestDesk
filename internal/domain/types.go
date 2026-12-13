package domain

import "time"

// Status describes the lifecycle state of a test, item, or run.
type Status string

const (
	StatusUnknown   Status = "unknown"
	StatusQueued    Status = "queued"
	StatusRunning   Status = "running"
	StatusPassed    Status = "passed"
	StatusFailed    Status = "failed"
	StatusSkipped   Status = "skipped"
	StatusCancelled Status = "cancelled"
	StatusTimedOut  Status = "timed_out"
)

const (
	DefaultLiveOutputHeight = 220
	MinLiveOutputHeight     = 140
	MaxLiveOutputHeight     = 720
)

// VisibilityMode controls the compact controller window behaviour.
type VisibilityMode string

const (
	VisibilityOff        VisibilityMode = "off"
	VisibilityAlways     VisibilityMode = "always"
	VisibilityWhenActive VisibilityMode = "when_active"
)

// ProviderKind identifies the native runner family.
type ProviderKind string

const (
	ProviderDotNet     ProviderKind = "dotnet"
	ProviderPlaywright ProviderKind = "playwright"
	ProviderCypress    ProviderKind = "cypress"
	ProviderVitest     ProviderKind = "vitest"
	ProviderJest       ProviderKind = "jest"
	ProviderGo         ProviderKind = "go-test"
	ProviderPytest     ProviderKind = "pytest"
	ProviderCargo      ProviderKind = "cargo-test"
	ProviderMaven      ProviderKind = "maven"
	ProviderGradle     ProviderKind = "gradle"
	ProviderCustom     ProviderKind = "custom"
)

// CommandSpec is a native executable invocation. No shell is used unless the
// user explicitly configures the executable as a shell.
type CommandSpec struct {
	Exe            string            `json:"exe"`
	Args           []string          `json:"args,omitempty"`
	Env            map[string]string `json:"env,omitempty"`
	WorkingDir     string            `json:"workingDir,omitempty"`
	TimeoutSeconds int               `json:"timeoutSeconds,omitempty"`
}

func (c CommandSpec) IsZero() bool {
	return c.Exe == "" && len(c.Args) == 0
}

// DiscoverSpec defines how a provider enumerates tests.
type DiscoverSpec struct {
	Command CommandSpec `json:"command"`
	Parser  string      `json:"parser"`
}

// RunSpec defines how a provider runs all tests or one selected test.
type RunSpec struct {
	All  CommandSpec `json:"all"`
	Test CommandSpec `json:"test,omitempty"`
}

// ResultSpec tells TestDesk where native runner reports appear and how to parse
// them. The path supports the same templates as CommandSpec.
type ResultSpec struct {
	Format string `json:"format"`
	Path   string `json:"path"`
}

// Provider is the user-editable runner adapter. This gives first-class built-in
// adapters while still allowing any framework to be wired in without rebuilding
// TestDesk.
type Provider struct {
	ID       string       `json:"id"`
	Name     string       `json:"name"`
	Kind     ProviderKind `json:"kind"`
	Layer    string       `json:"layer,omitempty"`
	Root     string       `json:"root"`
	Enabled  bool         `json:"enabled"`
	Tags     []string     `json:"tags,omitempty"`
	Discover DiscoverSpec `json:"discover"`
	Run      RunSpec      `json:"run"`
	Results  ResultSpec   `json:"results,omitempty"`
}

// UIConfig is persisted user configuration for the native desktop experience.
type UIConfig struct {
	Theme                 string         `json:"theme"`
	WidgetMode            VisibilityMode `json:"widgetMode"`
	WidgetSize            string         `json:"widgetSize,omitempty"`
	AlwaysOnTop           bool           `json:"alwaysOnTop"`
	TopmostMode           VisibilityMode `json:"topmostMode,omitempty"`
	StartMinimized        bool           `json:"startMinimized"`
	MinimiseToTray        *bool          `json:"minimiseToTray,omitempty"`
	ColourFormattedOutput *bool          `json:"colourFormattedOutput,omitempty"`
	LiveOutputHeight      int            `json:"liveOutputHeight,omitempty"`
	LiveOutputCollapsed   bool           `json:"liveOutputCollapsed,omitempty"`
	CompactWidth          int            `json:"compactWidth"`
	CompactHeight         int            `json:"compactHeight"`
	CompactExpandedHeight int            `json:"compactExpandedHeight"`
	CompactX              int            `json:"compactX,omitempty"`
	CompactY              int            `json:"compactY,omitempty"`
	CompactPositionSet    bool           `json:"compactPositionSet,omitempty"`
	ManagerWidth          int            `json:"managerWidth"`
	ManagerHeight         int            `json:"managerHeight"`
	ManagerX              int            `json:"managerX,omitempty"`
	ManagerY              int            `json:"managerY,omitempty"`
	ManagerPositionSet    bool           `json:"managerPositionSet,omitempty"`
	ManagerMaximised      bool           `json:"managerMaximised,omitempty"`
	LogRetentionDays      int            `json:"logRetentionDays,omitempty"`
}

// Manager window sizes. The default is the size TestDesk opens at before a user
// has chosen one; the minimum is the smallest layout the UI is designed for.
const (
	DefaultManagerWidth  = 940
	DefaultManagerHeight = 620
	MinManagerWidth      = 800
	MinManagerHeight     = 520
	// LegacyManagerWidth and LegacyManagerHeight were the previous forced default.
	// A saved size equal to them was never a choice, so it is treated as unset.
	LegacyManagerWidth  = 1250
	LegacyManagerHeight = 825
	maxManagerDimension = 8000
)

// NormaliseManagerSize returns a usable manager window size. A missing, absurd,
// too-small or legacy-default size becomes the default; anything else is the
// user's own choice and is kept exactly.
func NormaliseManagerSize(width int, height int) (int, int) {
	if width == LegacyManagerWidth && height == LegacyManagerHeight {
		return DefaultManagerWidth, DefaultManagerHeight
	}
	if width < MinManagerWidth || width > maxManagerDimension {
		width = DefaultManagerWidth
	}
	if height < MinManagerHeight || height > maxManagerDimension {
		height = DefaultManagerHeight
	}
	return width, height
}

// Bool returns a pointer to value for optional boolean settings.
func Bool(value bool) *bool { return &value }

// BoolValue resolves an optional boolean with its backwards-compatible default.
func BoolValue(value *bool, fallback bool) bool {
	if value == nil {
		return fallback
	}
	return *value
}

// MinimiseToTrayEnabled defaults to true so existing installations retain the
// established minimise behaviour until the user explicitly changes it.
func (ui UIConfig) MinimiseToTrayEnabled() bool {
	return BoolValue(ui.MinimiseToTray, true)
}

// ColourFormattedOutputEnabled defaults to true for existing installations.
func (ui UIConfig) ColourFormattedOutputEnabled() bool {
	return BoolValue(ui.ColourFormattedOutput, true)
}

// ProjectConfig is stored in testdesk.json at the project root.
type ProjectConfig struct {
	Version   int        `json:"version"`
	Name      string     `json:"name"`
	Workspace string     `json:"workspace"`
	UI        UIConfig   `json:"ui"`
	Providers []Provider `json:"providers"`
}

// TestCase is a stable descriptor discovered from a provider.
type TestCase struct {
	ID           string       `json:"id"`
	ProviderID   string       `json:"providerId"`
	ProviderName string       `json:"providerName"`
	ProviderKind ProviderKind `json:"providerKind"`
	Name         string       `json:"name"`
	FullName     string       `json:"fullName"`
	Selector     string       `json:"selector"`
	GoPackage    string       `json:"goPackage,omitempty"`
	JestProject  string       `json:"jestProject,omitempty"`
	// JestTestName is the full name Jest gives one test (ancestor titles and
	// title, space separated). It is empty for a file-level entry.
	JestTestName    string `json:"jestTestName,omitempty"`
	VitestProject   string `json:"vitestProject,omitempty"`
	CargoPackage    string `json:"cargoPackage,omitempty"`
	CargoTargetKind string `json:"cargoTargetKind,omitempty"`
	CargoTargetName string `json:"cargoTargetName,omitempty"`
	// BuildModule is the directory of the Maven or Gradle module that owns a test,
	// relative to the provider root ("." for the root itself).
	BuildModule string `json:"buildModule,omitempty"`
	// JUnitDisplayName is a @DisplayName literal a runner may report in place of
	// the method name.
	JUnitDisplayName string `json:"junitDisplayName,omitempty"`
	// TitlePath is the describe/context titles and the test title of one Cypress
	// test, outermost first. It is empty for a whole-spec entry.
	TitlePath            []string  `json:"titlePath,omitempty"`
	DotNetFilterProperty string    `json:"dotNetFilterProperty,omitempty"`
	DotNetProject        string    `json:"dotNetProject,omitempty"`
	DotNetNUnitLegacy    bool      `json:"dotNetNUnitLegacy,omitempty"`
	File                 string    `json:"file,omitempty"`
	Line                 int       `json:"line,omitempty"`
	Layer                string    `json:"layer,omitempty"`
	Module               string    `json:"module,omitempty"`
	Tags                 []string  `json:"tags,omitempty"`
	LastStatus           Status    `json:"lastStatus"`
	LastDurationMillis   int64     `json:"lastDurationMillis,omitempty"`
	LastRunID            string    `json:"lastRunId,omitempty"`
	LastFailure          string    `json:"lastFailure,omitempty"`
	DiscoveredAt         time.Time `json:"discoveredAt"`
}

// TestStatus is the recorded result of one test: the part of a TestCase that
// changes when tests run. A UI that already holds the catalogue refreshes from
// these instead of fetching every test again.
type TestStatus struct {
	ID                 string `json:"id"`
	LastStatus         Status `json:"lastStatus"`
	LastDurationMillis int64  `json:"lastDurationMillis,omitempty"`
	LastRunID          string `json:"lastRunId,omitempty"`
	LastFailure        string `json:"lastFailure,omitempty"`
}

// TestResult is parsed from runner output artifacts.
type TestResult struct {
	Name     string `json:"name"`
	FullName string `json:"fullName"`
	Selector string `json:"selector"`
	File     string `json:"file,omitempty"`
	// Project is the suite's hostname attribute. Playwright puts the project name
	// there, which is what tells two copies of one test apart.
	Project        string `json:"project,omitempty"`
	Status         Status `json:"status"`
	DurationMillis int64  `json:"durationMillis,omitempty"`
	Message        string `json:"message,omitempty"`
	Output         string `json:"output,omitempty"`
}

// RunItem is a single executable unit. It can represent an entire provider or a
// selected test depending on the command available.
type RunItem struct {
	ID              string       `json:"id"`
	RunID           string       `json:"runId"`
	ProviderID      string       `json:"providerId"`
	ProviderName    string       `json:"providerName"`
	ProviderKind    ProviderKind `json:"providerKind"`
	TestID          string       `json:"testId,omitempty"`
	TestName        string       `json:"testName"`
	CommandPreview  string       `json:"commandPreview"`
	Warnings        []string     `json:"warnings,omitempty"`
	Status          Status       `json:"status"`
	StartedAt       *time.Time   `json:"startedAt,omitempty"`
	FinishedAt      *time.Time   `json:"finishedAt,omitempty"`
	DurationMillis  int64        `json:"durationMillis,omitempty"`
	EstimatedMillis int64        `json:"estimatedMillis,omitempty"`
	Error           string       `json:"error,omitempty"`
}

// Run represents a lifecycle-managed test run.
type Run struct {
	ID              string    `json:"id"`
	Status          Status    `json:"status"`
	CreatedAt       time.Time `json:"createdAt"`
	StartedAt       time.Time `json:"startedAt,omitempty"`
	FinishedAt      time.Time `json:"finishedAt,omitempty"`
	Items           []RunItem `json:"items"`
	CurrentIndex    int       `json:"currentIndex"`
	Passed          int       `json:"passed"`
	Failed          int       `json:"failed"`
	Skipped         int       `json:"skipped"`
	Cancelled       int       `json:"cancelled"`
	Total           int       `json:"total"`
	LogPath         string    `json:"logPath,omitempty"`
	DiagnosticsPath string    `json:"diagnosticsPath,omitempty"`
}

// Filter is intentionally small and serialisable so UI and MCP clients can use
// the same language without wasting tokens.
type Filter struct {
	ProviderIDs   []string `json:"providerIds,omitempty"`
	ProviderKinds []string `json:"providerKinds,omitempty"`
	Layers        []string `json:"layers,omitempty"`
	Modules       []string `json:"modules,omitempty"`
	Statuses      []Status `json:"statuses,omitempty"`
	Tags          []string `json:"tags,omitempty"`
	Query         string   `json:"query,omitempty"`
	Limit         int      `json:"limit,omitempty"`
	Offset        int      `json:"offset,omitempty"`
}

// DiscoveryIssue describes one provider-level problem found while discovering
// tests. It is structured so that every client can present it concisely, group
// repeats of one cause, and offer an action, instead of showing raw tool output.
type DiscoveryIssue struct {
	ProviderID   string `json:"providerId"`
	ProviderName string `json:"providerName,omitempty"`
	// Code is a stable machine-readable cause such as dotnet_sdk_missing.
	Code string `json:"code"`
	// Severity is "error" when the provider could not list tests, or "warning"
	// when it listed tests but something deserves attention.
	Severity string `json:"severity"`
	// Summary is one short sentence naming the cause.
	Summary string `json:"summary"`
	// Hint says what to do about it.
	Hint string `json:"hint,omitempty"`
	// Detail is a bounded excerpt of the tool's own output for diagnosis.
	Detail string `json:"detail,omitempty"`
	// Listed counts tests still listed despite the issue.
	Listed int `json:"listed,omitempty"`
	// Retained counts earlier results kept because discovery failed.
	Retained int `json:"retained,omitempty"`
}

// Discovery issue severities.
const (
	IssueError   = "error"
	IssueWarning = "warning"
)

// Snapshot is the compact state returned to UI and MCP clients.
type Snapshot struct {
	ProjectName   string `json:"projectName"`
	ProviderCount int    `json:"providerCount"`
	TestCount     int    `json:"testCount"`
	// CatalogRevision changes whenever the catalogue or any recorded result does.
	// A client holding the catalogue compares it with the one it last saw.
	CatalogRevision   uint64           `json:"catalogRevision"`
	QueuedCount       int              `json:"queuedCount"`
	Paused            bool             `json:"paused"`
	DiscoveryState    string           `json:"discoveryState,omitempty"`
	DiscoveryError    string           `json:"discoveryError,omitempty"`
	DiscoveryIssues   []DiscoveryIssue `json:"discoveryIssues,omitempty"`
	Running           *Run             `json:"running,omitempty"`
	RecentRuns        []Run            `json:"recentRuns"`
	Tests             []TestCase       `json:"tests,omitempty"`
	ActiveProviderIDs []string         `json:"activeProviderIds"`
	GeneratedAt       time.Time        `json:"generatedAt"`
}
