package desktop

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/thecodingrasta/testdesk/internal/agents"
	"github.com/thecodingrasta/testdesk/internal/config"
	"github.com/thecodingrasta/testdesk/internal/domain"
	"github.com/thecodingrasta/testdesk/internal/lifecycle"
	"github.com/thecodingrasta/testdesk/internal/manager"
	"github.com/thecodingrasta/testdesk/internal/mcp"
	"github.com/thecodingrasta/testdesk/internal/prefs"
	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

//go:embed assets/*
var assets embed.FS

// runWails and launchTray are the two calls that need a real display. They are
// variables so tests can run Run and the tray start-up path without opening a window
// or putting an icon in the user's notification area.
var (
	runWails   = wails.Run
	launchTray = startNativeTray
)

type ProjectEntry struct {
	Root               string `json:"root"`
	Name               string `json:"name"`
	Active             bool   `json:"active"`
	Configured         bool   `json:"configured"`
	ConfigurationState string `json:"configurationState"`
	ConfigurationError string `json:"configurationError,omitempty"`
	LastOpened         string `json:"lastOpened"`
	ProviderCount      int    `json:"providerCount"`
	TestCount          int    `json:"testCount"`
}

type ProjectActivity struct {
	Root     string `json:"root"`
	Name     string `json:"name"`
	Active   bool   `json:"active"`
	Selected bool   `json:"selected"`
}

type StartupState struct {
	Configured           bool                 `json:"configured"`
	ProjectRoot          string               `json:"projectRoot"`
	ProjectName          string               `json:"projectName"`
	SuggestedProjectRoot string               `json:"suggestedProjectRoot"`
	PreferencePath       string               `json:"preferencePath"`
	ConfigPath           string               `json:"configPath"`
	Providers            []domain.Provider    `json:"providers"`
	Projects             []ProjectEntry       `json:"projects"`
	UI                   domain.UIConfig      `json:"ui"`
	SetupError           string               `json:"setupError,omitempty"`
	DetectedPreview      domain.ProjectConfig `json:"detectedPreview"`
}

// Projects and Settings are forms, not workspaces, so they accept a smaller window
// than the manager does.
const (
	pageMinWidth  = 640
	pageMinHeight = 480
)

type windowBounds struct {
	MinWidth  int
	MinHeight int
	MaxWidth  int
	MaxHeight int
	Width     int
	Height    int
}

type SetupRequest struct {
	ProjectRoot  string                `json:"projectRoot"`
	Force        bool                  `json:"force"`
	AutoDiscover bool                  `json:"autoDiscover"`
	WidgetMode   domain.VisibilityMode `json:"widgetMode"`
	AlwaysOnTop  bool                  `json:"alwaysOnTop"`
	TopmostMode  domain.VisibilityMode `json:"topmostMode"`
}

type SetupResponse struct {
	ProjectRoot     string               `json:"projectRoot,omitempty"`
	Config          domain.ProjectConfig `json:"config"`
	Snapshot        domain.Snapshot      `json:"snapshot"`
	DiscoverWarning string               `json:"discoverWarning,omitempty"`
}

type discoveryRun struct {
	cancel     context.CancelFunc
	generation uint64
}

func (a *App) startDiscovery(mgr *manager.Manager) (context.Context, uint64) {
	a.discoveryMu.Lock()
	if a.discoveries == nil {
		a.discoveries = make(map[*manager.Manager]discoveryRun)
	}
	if current, exists := a.discoveries[mgr]; exists {
		current.cancel()
	}
	a.discoveryGeneration++
	generation := a.discoveryGeneration
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	a.discoveries[mgr] = discoveryRun{cancel: cancel, generation: generation}
	a.discoveryMu.Unlock()
	return ctx, generation
}

func (a *App) finishDiscovery(mgr *manager.Manager, generation uint64) {
	a.discoveryMu.Lock()
	if current, exists := a.discoveries[mgr]; exists && current.generation == generation {
		delete(a.discoveries, mgr)
		current.cancel()
	}
	a.discoveryMu.Unlock()
}

func discoveryWarning(err error, status manager.DiscoveryStatus) string {
	if status.Warning != "" {
		return status.Warning
	}
	if err != nil {
		return err.Error()
	}
	switch status.Outcome {
	case "failed", "partial", "cancelled":
		return "discovery " + status.Outcome
	default:
		return ""
	}
}

const loadingEvent = "testdesk:loading"

type LoadingState struct {
	Active        bool   `json:"active"`
	Operation     string `json:"operation"`
	Title         string `json:"title"`
	Detail        string `json:"detail"`
	Percent       int    `json:"percent,omitempty"`
	TotalTests    int    `json:"totalTests,omitempty"`
	ProviderTests int    `json:"providerTests,omitempty"`
	Current       int    `json:"current,omitempty"`
	Total         int    `json:"total,omitempty"`
	ProviderName  string `json:"providerName,omitempty"`
	LatestTest    string `json:"latestTest,omitempty"`
	StartedAt     string `json:"startedAt,omitempty"`
}

type WorkspaceResponse struct {
	ProjectRoot string          `json:"projectRoot,omitempty"`
	Warning     string          `json:"warning,omitempty"`
	Startup     StartupState    `json:"startup"`
	Snapshot    domain.Snapshot `json:"snapshot"`
}

type RegenerateConfigResponse struct {
	Outcome    config.RecoveryOutcome `json:"outcome"`
	State      config.ConfigState     `json:"state"`
	BackupPath string                 `json:"backupPath,omitempty"`
	Warnings   []string               `json:"warnings,omitempty"`
	Startup    StartupState           `json:"startup"`
}

type App struct {
	ctx context.Context

	mu                   sync.RWMutex
	managers             map[string]*manager.Manager
	projectRoot          string
	suggestedProjectRoot string
	setupError           string
	windowMode           string
	compactManual        bool
	compactPositioned    bool
	trayOnce             sync.Once
	tray                 *trayService
	nativeMonitorOnce    sync.Once
	initialRoot          string
	initialConfigured    bool
	initialiseOnce       sync.Once
	initialiseErr        error
	loading              LoadingState
	lifecycleOwner       *lifecycle.Owner
	automaticStart       bool
	chooserActive        bool
	projectSwitchMu      sync.Mutex
	discoveryMu          sync.Mutex
	discoveryGeneration  uint64
	discoveries          map[*manager.Manager]discoveryRun
	directoryChooser     func(context.Context, runtime.OpenDialogOptions) (string, error)
	window               windowHost
	windows              windowMemory
	// splash is how the startup card is shown (see splash.go). splashTimer is the
	// watchdog that opens a normal window if the page never takes over.
	splash      string
	splashTimer *time.Timer
	// monitorDone closes when the native window monitor has stopped, so a caller
	// can be sure nothing is still writing preferences.
	monitorDone chan struct{}
	// trayNoticePending is set when a person sends the window away, and cleared when
	// the tray notice is shown or the window comes back (see notify.go).
	trayNoticePending bool
}

func Run(projectRoot string, automatic ...bool) error {
	auto := len(automatic) > 0 && automatic[0]
	startup, err := lifecycle.TakeStartupChild()
	if err != nil {
		return err
	}
	if startup != nil {
		stopping := make(chan struct{})
		defer func() { close(stopping); _ = startup.Close() }()
		go func() {
			<-startup.Done()
			if startup.Wait() != nil {
				select {
				case <-stopping:
					return
				default:
					// Before commit no MCP client can have been admitted. Exit
					// even if native startup has stalled and cannot process Quit.
					os.Exit(1)
				}
			}
		}()
	}
	owner, err := lifecycle.Start()
	if err != nil {
		return err
	}
	defer owner.Close()
	// An agent that connects before MCP is ready is told which of these steps the
	// desktop is on, so a slow or stalled start names where it stopped.
	owner.SetStartupStage("creating the window and its WebView")
	initialRoot, err := resolveInitialProject(projectRoot)
	if err != nil {
		return err
	}
	configured := config.Exists(initialRoot)
	app := &App{
		suggestedProjectRoot: initialRoot,
		managers:             map[string]*manager.Manager{},
		windowMode:           "manager",
		automaticStart:       auto,
		initialRoot:          initialRoot,
		initialConfigured:    configured,
		lifecycleOwner:       owner,
		discoveries:          map[*manager.Manager]discoveryRun{},
		loading: LoadingState{
			Active: true, Operation: "startup", Title: "Opening TestDesk",
			Detail: "Preparing your test workspace…", StartedAt: time.Now().Format(time.RFC3339Nano),
		},
	}
	if auto {
		app.windowMode = "manager_hidden"
	} else if style := splashStyleForPlatform(); style != splashNone {
		app.windowMode = "splash"
		app.splash = style
	}
	assetRoot, err := fs.Sub(assets, "assets")
	if err != nil {
		return err
	}

	ui := safeUI(app.uiConfig())
	if configured {
		// Only the interface settings are needed to open the window. Loading the
		// whole project here made the window wait for provider detection.
		if saved, loadErr := config.LoadUI(initialRoot); loadErr == nil {
			ui = safeUI(app.withWindowState(saved))
		}
	}
	// The first window is the remembered manager size, or the default. Projects
	// and Settings reuse it rather than opening at a size of their own.
	initialWidth, initialHeight := ui.ManagerWidth, ui.ManagerHeight
	minWidth, minHeight := domain.MinManagerWidth, domain.MinManagerHeight
	if !configured {
		minWidth, minHeight = pageMinWidth, pageMinHeight
	}
	windowOptions := &options.App{
		Title:       "TestDesk",
		Width:       initialWidth,
		Height:      initialHeight,
		MinWidth:    minWidth,
		MinHeight:   minHeight,
		AlwaysOnTop: false,
		StartHidden: auto,
		// Standard native chrome is the v1 default. It provides reliable movement,
		// resizing and platform window controls across Windows, Linux and macOS.
		// The startup card is the one exception: it is the same window without its
		// frame until the page hands over (see splash.go).
		Frameless:         false,
		HideWindowOnClose: false,
		BackgroundColour:  &options.RGBA{R: 17, G: 24, B: 42, A: 255},
		OnBeforeClose: func(ctx context.Context) bool {
			if app.hasTray() {
				app.markLeftByPerson()
				_ = app.SetWindowMode("manager_hidden")
				return true
			}
			return false
		},
		AssetServer: &assetserver.Options{Assets: assetRoot},
		OnStartup: func(ctx context.Context) {
			owner.SetStartupStage("loading the window page")
			app.ctx = ctx
			app.openSplash()
		},
		OnDomReady: func(ctx context.Context) {
			owner.SetStartupStage("starting the tray icon")
			app.ctx = ctx
			app.startTrayOnce()
			app.mu.RLock()
			tray := app.tray
			app.mu.RUnlock()
			go func() {
				if tray != nil {
					timer := time.NewTimer(5 * time.Second)
					select {
					case <-tray.ready:
					case <-tray.failed:
					case <-timer.C:
					case <-ctx.Done():
						timer.Stop()
						return
					}
					timer.Stop()
				}
				if startup != nil {
					owner.SetStartupStage("waiting for the starting agent to confirm the handover")
					if err := startup.Ready(); err != nil {
						return
					}
					select {
					case <-startup.Done():
						if startup.Wait() != nil {
							return
						}
					case <-ctx.Done():
						return
					}
				}
				owner.SetMCPHandler(func(input io.Reader, output io.Writer) {
					server := mcp.NewWithManagerResolver(app.managerForProject)
					_ = server.ServeConnection(input, output)
				})
			}()
			app.startNativeWindowMonitor()
			app.emitLoading(app.LoadingState())
		},
		Bind: []interface{}{app},
	}
	applySplashOptions(windowOptions, app.splash)
	return runWails(windowOptions)
}

func resolveInitialProject(projectRoot string) (string, error) {
	if projectRoot != "" {
		return filepath.Abs(projectRoot)
	}
	userPrefs, err := prefs.Load()
	if err == nil {
		for _, project := range userPrefs.Projects {
			if config.Exists(project.Root) {
				return filepath.Abs(project.Root)
			}
		}
		if userPrefs.LastProjectRoot != "" && config.Exists(userPrefs.LastProjectRoot) {
			return filepath.Abs(userPrefs.LastProjectRoot)
		}
	}
	wd, err := os.Getwd()
	if err != nil {
		return "", err
	}
	return filepath.Abs(wd)
}

func (a *App) loadProject(projectRoot string) error {
	root, err := filepath.Abs(projectRoot)
	if err != nil {
		return err
	}
	cfg, err := config.Load(root)
	if err != nil {
		return err
	}

	mgr, err := a.managerForProject(root)
	if err != nil {
		return err
	}
	if err := mgr.UpdateConfig(cfg); err != nil {
		return err
	}
	if _, err := prefs.UpsertProject(root, cfg.Name); err != nil {
		return err
	}

	a.mu.Lock()
	a.managers[root] = mgr
	a.projectRoot = root
	a.suggestedProjectRoot = root
	a.setupError = ""
	a.mu.Unlock()
	return nil
}

// managerForProject owns one manager per desktop project, independent of the
// project currently selected in the UI or by an MCP session.
func (a *App) managerForProject(projectRoot string) (*manager.Manager, error) {
	root, err := filepath.Abs(projectRoot)
	if err != nil {
		return nil, err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.managers == nil {
		a.managers = make(map[string]*manager.Manager)
	}
	for existingRoot, mgr := range a.managers {
		if samePath(existingRoot, root) {
			return mgr, nil
		}
	}
	mgr, err := manager.NewFromProject(root)
	if err != nil {
		return nil, err
	}
	a.managers[root] = mgr
	return mgr, nil
}

func (a *App) uiConfig() domain.UIConfig {
	a.mu.RLock()
	mgr := a.activeManagerLocked()
	suggested := a.suggestedProjectRoot
	a.mu.RUnlock()
	if mgr != nil {
		return a.withWindowState(mgr.Config().UI)
	}
	return a.withWindowState(config.Normalise(suggested, domain.ProjectConfig{}).UI)
}

func (a *App) Initialise(includeTests bool) (WorkspaceResponse, error) {
	a.initialiseOnce.Do(func() {
		if a.initialConfigured {
			a.updateLoading("startup", "Opening your project", filepath.Base(a.initialRoot))
			if err := a.loadProject(a.initialRoot); err != nil {
				a.mu.Lock()
				a.setupError = err.Error()
				a.mu.Unlock()
				a.initialiseErr = err
			}
		}
	})
	if a.initialiseErr != nil {
		a.finishLoading("startup", "TestDesk needs attention", a.initialiseErr.Error())
		return WorkspaceResponse{Startup: a.currentStartupState()}, a.initialiseErr
	}
	response, err := a.workspaceResponse(includeTests)
	if err != nil {
		a.finishLoading("startup", "TestDesk needs attention", err.Error())
		return WorkspaceResponse{}, err
	}
	if a.automaticStart {
		response.Startup.UI.StartMinimized = true
	}
	a.finishLoading("startup", "TestDesk is ready", response.Startup.ProjectName)
	return response, nil
}

func (a *App) LoadingState() LoadingState {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.loading
}

func (a *App) beginLoading(operation string, title string, detail string) {
	state := LoadingState{Active: true, Operation: operation, Title: title, Detail: detail, StartedAt: time.Now().Format(time.RFC3339Nano)}
	a.mu.Lock()
	a.loading = state
	a.mu.Unlock()
	a.emitLoading(state)
}

func (a *App) updateLoading(operation string, title string, detail string) {
	a.updateLoadingWithProgress(operation, title, detail, 0)
}

func (a *App) updateLoadingWithProgress(operation string, title string, detail string, percent int) {
	a.updateLoadingState(LoadingState{
		Operation: operation,
		Title:     title,
		Detail:    detail,
		Percent:   percent,
	})
}

func (a *App) updateLoadingState(state LoadingState) {
	a.mu.Lock()
	if a.loading.Active && a.loading.Operation != "" && state.Operation != "" && a.loading.Operation != state.Operation {
		a.mu.Unlock()
		return
	}
	if state.StartedAt == "" {
		state.StartedAt = a.loading.StartedAt
		if state.StartedAt == "" {
			state.StartedAt = time.Now().Format(time.RFC3339Nano)
		}
	}
	if state.Percent == 0 && a.loading.Operation == state.Operation {
		state.Percent = a.loading.Percent
	}
	state.Active = true
	a.loading = state
	a.mu.Unlock()
	a.emitLoading(state)
}

func (a *App) finishLoading(operation string, title string, detail string) {
	state := LoadingState{Active: false, Operation: operation, Title: title, Detail: detail}
	a.mu.Lock()
	if a.loading.Active && a.loading.Operation != "" && a.loading.Operation != operation {
		a.mu.Unlock()
		return
	}
	a.loading = state
	a.mu.Unlock()
	a.emitLoading(state)
}

func (a *App) reportDiscoverProgress(operation string, p manager.DiscoverProgress) {
	detail := p.Detail
	if detail == "" {
		detail = "Scanning configured providers…"
	}
	a.updateLoadingState(LoadingState{
		Operation:     operation,
		Title:         "Discovering tests",
		Detail:        detail,
		TotalTests:    p.DiscoveredTotal,
		ProviderTests: p.ProviderTests,
		Current:       p.Current,
		Total:         p.Total,
		ProviderName:  p.Provider.Name,
		LatestTest:    p.LatestTest,
	})
}

func (a *App) emitLoading(state LoadingState) {
	if a.ctx != nil {
		a.win().Emit(loadingEvent, state)
	}
}

func (a *App) workspaceResponse(includeTests bool) (WorkspaceResponse, error) {
	return a.workspaceResponseForManager(a.manager(), a.activeProjectRoot(), includeTests)
}

func (a *App) workspaceResponseForManager(mgr *manager.Manager, root string, includeTests bool) (WorkspaceResponse, error) {
	state := a.currentStartupState()
	if mgr == nil {
		return WorkspaceResponse{ProjectRoot: root, Startup: state}, nil
	}
	a.updateLoading(a.LoadingState().Operation, "Loading test catalogue", state.ProjectName)
	// No cap: a large catalogue (14k+ tests) must reach the UI in full.
	snapshot, err := mgr.Snapshot(domain.Filter{})
	if err != nil {
		return WorkspaceResponse{}, err
	}
	if !includeTests {
		snapshot.Tests = nil
	}
	return WorkspaceResponse{ProjectRoot: root, Startup: state, Snapshot: snapshot}, nil
}

func (a *App) Startup() StartupState {
	return a.currentStartupState()
}

func (a *App) currentStartupState() StartupState {
	a.mu.RLock()
	mgr := a.activeManagerLocked()
	root := a.projectRoot
	suggested := a.suggestedProjectRoot
	setupError := a.setupError
	a.mu.RUnlock()

	preferencePath, _ := prefs.Path()
	if suggested == "" {
		suggested, _ = os.Getwd()
	}
	state := StartupState{
		Configured:           mgr != nil,
		ProjectRoot:          root,
		SuggestedProjectRoot: suggested,
		PreferencePath:       preferencePath,
		ConfigPath:           filepath.Join(suggested, config.FileName),
		SetupError:           setupError,
		Projects:             a.projectEntries(root),
	}
	if mgr != nil {
		cfg := mgr.Config()
		state.ProjectName = cfg.Name
		state.ConfigPath = filepath.Join(root, config.FileName)
		state.Providers = cfg.Providers
		state.UI = cfg.UI
		state.DetectedPreview = cfg
	} else {
		preview := config.Detect(suggested)
		state.DetectedPreview = preview
		state.UI = preview.UI
		state.Providers = preview.Providers
	}
	return state
}

func (a *App) projectEntries(activeRoot string) []ProjectEntry {
	userPrefs, err := prefs.Load()
	if err != nil {
		return nil
	}
	entries := make([]ProjectEntry, 0, len(userPrefs.Projects))
	for _, project := range userPrefs.Projects {
		entry := ProjectEntry{
			Root:               project.Root,
			Name:               project.Name,
			LastOpened:         project.LastOpenedAt.Format(time.RFC3339),
			Active:             samePath(project.Root, activeRoot),
			ConfigurationState: string(config.ConfigMissing),
		}
		a.mu.RLock()
		mgr := a.managers[project.Root]
		a.mu.RUnlock()
		if mgr != nil {
			cfg := mgr.Config()
			entry.Configured = true
			entry.ConfigurationState = string(config.ConfigValid)
			if cfg.Name != "" {
				entry.Name = cfg.Name
			}
			entry.TestCount, entry.ProviderCount = mgr.CatalogCounts()
		} else {
			inspection := config.Inspect(project.Root)
			entry.ConfigurationState = string(inspection.State)
			entry.Configured = inspection.State == config.ConfigValid
			if inspection.State == config.ConfigValid {
				if inspection.Config.Name != "" {
					entry.Name = inspection.Config.Name
				}
				entry.ProviderCount = len(inspection.Config.Providers)
			} else if inspection.Err != nil {
				entry.ConfigurationError = inspection.Err.Error()
			}
		}
		if entry.Name == "" {
			entry.Name = filepath.Base(project.Root)
		}
		entries = append(entries, entry)
	}
	return entries
}

func (a *App) ListProjects() []ProjectEntry {
	a.mu.RLock()
	active := a.projectRoot
	a.mu.RUnlock()
	return a.projectEntries(active)
}

// ActiveProjects includes managers loaded by MCP even when they have not been
// added to the persistent project registry.
func (a *App) ActiveProjects() []ProjectActivity {
	a.mu.RLock()
	selected := a.projectRoot
	managers := make([]*manager.Manager, 0, len(a.managers))
	seen := make(map[*manager.Manager]bool, len(a.managers))
	for _, mgr := range a.managers {
		if mgr != nil && !seen[mgr] {
			seen[mgr] = true
			managers = append(managers, mgr)
		}
	}
	a.mu.RUnlock()
	projects := make([]ProjectActivity, 0, len(managers))
	for _, mgr := range managers {
		root := mgr.ProjectRoot()
		projects = append(projects, ProjectActivity{Root: root, Name: mgr.Config().Name, Active: mgr.IsActive(), Selected: samePath(root, selected)})
	}
	sort.Slice(projects, func(i, j int) bool { return strings.ToLower(projects[i].Root) < strings.ToLower(projects[j].Root) })
	return projects
}

func (a *App) SwitchProject(projectRoot string, includeTests bool) (WorkspaceResponse, error) {
	if strings.TrimSpace(projectRoot) == "" {
		return WorkspaceResponse{}, errors.New("project root is required")
	}
	if !config.Exists(projectRoot) {
		return WorkspaceResponse{}, fmt.Errorf("%s does not contain %s", projectRoot, config.FileName)
	}
	// Switching is a single-writer operation. Serialising it prevents an older
	// slow project load from committing over a newer selection.
	a.projectSwitchMu.Lock()
	defer a.projectSwitchMu.Unlock()

	a.beginLoading("switch-project", "Switching project", filepath.Base(projectRoot))
	a.updateLoading("switch-project", "Reading project configuration", filepath.Base(projectRoot))
	if err := a.loadProject(projectRoot); err != nil {
		a.finishLoading("switch-project", "Project switch failed", err.Error())
		return WorkspaceResponse{}, err
	}
	a.updateLoadingWithProgress("switch-project", "Preparing project", "Reading providers and saved test state…", 40)
	response, err := a.workspaceResponse(includeTests)
	if err != nil {
		a.finishLoading("switch-project", "Project switch failed", err.Error())
		return WorkspaceResponse{}, err
	}
	a.finishLoading("switch-project", "Project ready", response.Startup.ProjectName)
	return response, nil
}

func (a *App) RefreshProject(projectRoot string, includeTests bool) (WorkspaceResponse, error) {
	if strings.TrimSpace(projectRoot) == "" {
		return WorkspaceResponse{}, errors.New("project root is required")
	}
	absRoot, err := filepath.Abs(projectRoot)
	if err != nil {
		return WorkspaceResponse{}, err
	}
	a.beginLoading("refresh-project", "Refreshing project", filepath.Base(absRoot))
	projectManager, err := a.managerForProject(absRoot)
	if err != nil {
		a.finishLoading("refresh-project", "Refresh failed", err.Error())
		return WorkspaceResponse{}, err
	}
	if cfg, loadErr := config.Load(absRoot); loadErr == nil {
		if err := projectManager.UpdateConfig(cfg); err != nil {
			a.finishLoading("refresh-project", "Refresh failed", err.Error())
			return WorkspaceResponse{}, err
		}
	} else {
		a.finishLoading("refresh-project", "Refresh failed", loadErr.Error())
		return WorkspaceResponse{}, loadErr
	}
	a.updateLoadingWithProgress("refresh-project", "Discovering tests", "Running configured provider discovery commands…", 15)
	ctx, generation := a.startDiscovery(projectManager)
	_, discoverErr := projectManager.DiscoverWithProgress(ctx, func(progress manager.DiscoverProgress) {
		a.reportDiscoverProgress("refresh-project", progress)
	})
	a.finishDiscovery(projectManager, generation)
	response, err := a.workspaceResponseForManager(projectManager, absRoot, includeTests)
	if err != nil {
		a.finishLoading("refresh-project", "Refresh failed", err.Error())
		return WorkspaceResponse{}, err
	}
	response.Warning = discoveryWarning(discoverErr, projectManager.DiscoveryStatus())
	title := "Project refreshed"
	detail := filepath.Base(absRoot)
	if response.Warning != "" {
		title = "Discovery completed with warnings"
		detail = response.Warning
	}
	a.finishLoading("refresh-project", title, detail)
	return response, nil
}
func (a *App) RenameProject(projectRoot string, displayName string) (StartupState, error) {
	displayName = strings.TrimSpace(displayName)
	if strings.TrimSpace(projectRoot) == "" {
		return StartupState{}, errors.New("project root is required")
	}
	if displayName == "" {
		return StartupState{}, errors.New("project display name cannot be empty")
	}
	absRoot, err := filepath.Abs(projectRoot)
	if err != nil {
		return StartupState{}, err
	}

	// 1. If testdesk.json exists on disk, update cfg.Name and save it
	if config.Exists(absRoot) {
		if cfg, err := config.Load(absRoot); err == nil {
			cfg.Name = displayName
			_ = config.Save(absRoot, cfg)
			a.mu.RLock()
			mgr := a.managers[absRoot]
			a.mu.RUnlock()
			if mgr != nil {
				_ = mgr.UpdateConfig(cfg)
			}
		}
	}

	// 2. Update user preferences
	if _, err := prefs.RenameProject(absRoot, displayName); err != nil {
		return StartupState{}, err
	}

	return a.currentStartupState(), nil
}
func (a *App) ForgetProject(projectRoot string) (StartupState, error) {
	if strings.TrimSpace(projectRoot) == "" {
		return StartupState{}, errors.New("project root is required")
	}
	absRoot, err := filepath.Abs(projectRoot)
	if err != nil {
		return StartupState{}, err
	}
	if _, err := prefs.ForgetProject(absRoot); err != nil {
		return StartupState{}, err
	}
	a.mu.Lock()
	delete(a.managers, absRoot)
	wasActive := samePath(a.projectRoot, absRoot)
	if wasActive {
		a.projectRoot = ""
	}
	a.mu.Unlock()
	if wasActive {
		for _, entry := range a.projectEntries("") {
			if entry.Configured {
				a.mu.Lock()
				a.projectRoot = entry.Root
				a.mu.Unlock()
				break
			}
		}
	}
	if a.activeProjectRoot() != "" {
		_ = a.loadProject(a.activeProjectRoot())
	}
	return a.currentStartupState(), nil
}

func (a *App) RegenerateProjectConfig(projectRoot string, replaceCorrupt bool) (RegenerateConfigResponse, error) {
	if strings.TrimSpace(projectRoot) == "" {
		return RegenerateConfigResponse{State: config.ConfigInaccessible}, errors.New("project root is required")
	}
	absRoot, err := filepath.Abs(strings.TrimSpace(projectRoot))
	if err != nil {
		return RegenerateConfigResponse{State: config.ConfigInaccessible}, err
	}
	displayName := ""
	if userPrefs, prefErr := prefs.Load(); prefErr == nil {
		for _, project := range userPrefs.Projects {
			if samePath(project.Root, absRoot) {
				displayName = project.Name
				break
			}
		}
	}
	var previous *domain.ProjectConfig
	a.mu.RLock()
	existing := a.managers[absRoot]
	a.mu.RUnlock()
	if existing != nil {
		cfg := existing.Config()
		previous = &cfg
	}
	result, err := config.RegenerateWithPrevious(absRoot, displayName, replaceCorrupt, previous)
	response := RegenerateConfigResponse{
		Outcome:    result.Outcome,
		State:      result.State,
		BackupPath: result.BackupPath,
		Warnings:   result.Warnings,
	}
	if err != nil {
		return response, err
	}
	mgr, err := a.managerForProject(absRoot)
	if err != nil {
		return response, err
	}
	if err := mgr.UpdateConfig(result.Config); err != nil {
		return response, err
	}
	if _, err := prefs.UpsertProject(absRoot, result.Config.Name); err != nil {
		return response, err
	}
	if result.Outcome == config.RecoveryUnchanged {
		response.Warnings = append(response.Warnings, "Configuration was already valid; no changes were needed.")
	}
	response.Startup = a.currentStartupState()
	return response, nil
}

func (a *App) ChooseProject() (string, error) {
	a.mu.Lock()
	if a.chooserActive {
		a.mu.Unlock()
		return "", nil
	}
	if a.ctx == nil {
		a.mu.Unlock()
		return "", errors.New("desktop context is not ready")
	}
	a.chooserActive = true
	ctx := a.ctx
	suggested := a.suggestedProjectRoot
	chooser := a.directoryChooser
	a.mu.Unlock()
	defer func() {
		a.mu.Lock()
		a.chooserActive = false
		a.mu.Unlock()
	}()

	// Open the native dialog without first building the full startup state.
	// Building it scans the suggested tree and delays the first dialog.
	if chooser == nil {
		chooser = runtime.OpenDirectoryDialog
	}
	chosen, err := chooser(ctx, runtime.OpenDialogOptions{
		Title:                "Choose a project folder for TestDesk",
		DefaultDirectory:     suggested,
		CanCreateDirectories: false,
		ShowHiddenFiles:      true,
	})
	if err != nil {
		return "", err
	}
	if chosen == "" {
		return "", nil
	}
	abs, err := filepath.Abs(chosen)
	if err != nil {
		return "", err
	}
	a.mu.Lock()
	a.suggestedProjectRoot = abs
	a.mu.Unlock()
	return abs, nil
}

func (a *App) PreviewProject(projectRoot string) (domain.ProjectConfig, error) {
	root, err := filepath.Abs(projectRoot)
	if err != nil {
		return domain.ProjectConfig{}, err
	}
	if stat, err := os.Stat(root); err != nil || !stat.IsDir() {
		if err == nil {
			err = fmt.Errorf("%s is not a directory", root)
		}
		return domain.ProjectConfig{}, err
	}
	cfg := config.Detect(root)
	a.mu.Lock()
	a.suggestedProjectRoot = root
	a.mu.Unlock()
	return cfg, nil
}

func (a *App) SetupProject(request SetupRequest) (response SetupResponse, resultErr error) {
	root := request.ProjectRoot
	if root == "" {
		root = a.currentStartupState().SuggestedProjectRoot
	}
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return SetupResponse{}, err
	}
	a.beginLoading("setup-project", "Setting up project", filepath.Base(absRoot))
	defer func() {
		if resultErr != nil {
			a.finishLoading("setup-project", "Project setup failed", resultErr.Error())
		}
	}()
	if stat, err := os.Stat(absRoot); err != nil || !stat.IsDir() {
		if err == nil {
			err = fmt.Errorf("%s is not a directory", absRoot)
		}
		return SetupResponse{}, err
	}

	var cfg domain.ProjectConfig
	if config.Exists(absRoot) && !request.Force {
		a.updateLoading("setup-project", "Reading project configuration", filepath.Base(absRoot))
		cfg, err = config.Load(absRoot)
		if err != nil {
			return SetupResponse{}, err
		}
	} else {
		a.updateLoading("setup-project", "Detecting test providers", filepath.Base(absRoot))
		cfg = config.Detect(absRoot)
	}
	if request.WidgetMode != "" {
		cfg.UI.WidgetMode = request.WidgetMode
	}
	if request.TopmostMode != "" {
		cfg.UI.TopmostMode = request.TopmostMode
	} else if request.AlwaysOnTop {
		cfg.UI.TopmostMode = domain.VisibilityAlways
	} else {
		cfg.UI.TopmostMode = domain.VisibilityOff
	}
	cfg.UI.AlwaysOnTop = cfg.UI.TopmostMode == domain.VisibilityAlways
	if err := config.Save(absRoot, cfg); err != nil {
		return SetupResponse{}, err
	}

	if err := a.loadProject(absRoot); err != nil {
		return SetupResponse{}, err
	}
	a.applyTopmost(cfg.UI)

	mgr := a.manager()
	var discoverWarning string
	if request.AutoDiscover && mgr != nil {
		a.updateLoadingWithProgress("setup-project", "Discovering tests", "Scanning configured providers…", 15)
		ctx, generation := a.startDiscovery(mgr)
		_, discoverErr := mgr.DiscoverWithProgress(ctx, func(progress manager.DiscoverProgress) {
			a.reportDiscoverProgress("setup-project", progress)
		})
		a.finishDiscovery(mgr, generation)
		if discoverErr != nil {
			discoverWarning = discoverErr.Error()
		}
	}
	a.updateLoadingWithProgress("setup-project", "Preparing test catalogue", cfg.Name, 90)
	var snapshot domain.Snapshot
	if mgr != nil {
		snapshot, err = mgr.Snapshot(domain.Filter{})
	} else {
		snapshot, err = a.Snapshot(domain.Filter{})
	}
	if err != nil {
		return SetupResponse{}, err
	}
	response = SetupResponse{ProjectRoot: absRoot, Config: cfg, Snapshot: snapshot, DiscoverWarning: discoverWarning}
	a.finishLoading("setup-project", "Project ready", cfg.Name)
	return response, nil
}

func (a *App) Snapshot(filter domain.Filter) (domain.Snapshot, error) {
	mgr := a.manager()
	if mgr == nil {
		return domain.Snapshot{ProjectName: "TestDesk", GeneratedAt: time.Now().UTC()}, nil
	}
	return mgr.Snapshot(filter)
}

// Overview is the poll the window makes every second: the Snapshot without the
// test list. The window already holds the catalogue and refreshes it from
// TestStatuses when CatalogRevision moves.
func (a *App) Overview() (domain.Snapshot, error) {
	mgr := a.manager()
	if mgr == nil {
		return domain.Snapshot{ProjectName: "TestDesk", GeneratedAt: time.Now().UTC()}, nil
	}
	return mgr.Overview()
}

// TestStatusResponse carries the recorded result of every test that has run.
type TestStatusResponse struct {
	Revision uint64              `json:"revision"`
	Statuses []domain.TestStatus `json:"statuses"`
}

// TestStatuses returns the recorded results, so the test list can show what ran
// without fetching the whole catalogue again.
func (a *App) TestStatuses() TestStatusResponse {
	mgr := a.manager()
	if mgr == nil {
		return TestStatusResponse{Statuses: []domain.TestStatus{}}
	}
	revision, statuses := mgr.TestStatuses()
	return TestStatusResponse{Revision: revision, Statuses: statuses}
}

func (a *App) Discover(includeTests bool) (WorkspaceResponse, error) {
	mgr := a.manager()
	if mgr == nil {
		return WorkspaceResponse{}, errors.New("set up a project before discovering tests")
	}
	root := mgr.ProjectRoot()
	a.beginLoading("discover", "Discovering tests", mgr.Config().Name)
	ctx, generation := a.startDiscovery(mgr)
	_, discoverErr := mgr.DiscoverWithProgress(ctx, func(progress manager.DiscoverProgress) {
		a.reportDiscoverProgress("discover", progress)
	})
	a.finishDiscovery(mgr, generation)
	a.updateLoading("discover", "Preparing test catalogue", mgr.Config().Name)
	response, err := a.workspaceResponseForManager(mgr, root, includeTests)
	if err != nil {
		a.finishLoading("discover", "Discovery failed", err.Error())
		return WorkspaceResponse{}, err
	}
	response.Warning = discoveryWarning(discoverErr, mgr.DiscoveryStatus())
	title := "Discovery complete"
	detail := response.Startup.ProjectName
	if response.Warning != "" {
		title = "Discovery completed with warnings"
		detail = response.Warning
	}
	a.finishLoading("discover", title, detail)
	return response, nil
}

func (a *App) RunTests(request manager.RunRequest) (domain.Run, error) {
	mgr := a.manager()
	if mgr == nil {
		return domain.Run{}, errors.New("set up a project before running tests")
	}
	run, err := mgr.Run(context.Background(), request)
	if err == nil {
		a.showWidgetForRun()
	}
	return run, err
}

func (a *App) RerunFailed(runID string) (domain.Run, error) {
	mgr := a.manager()
	if mgr == nil {
		return domain.Run{}, errors.New("set up a project before running tests")
	}
	run, source, err := mgr.RerunFailed(context.Background(), runID)
	if err != nil {
		return domain.Run{}, err
	}
	if run.ID == "" {
		return domain.Run{}, fmt.Errorf("no failed or interrupted tests found in run %s", source.ID)
	}
	a.showWidgetForRun()
	return run, nil
}

func (a *App) showWidgetForRun() {
	ui := safeUI(a.uiConfig())
	if ui.WidgetMode != domain.VisibilityOff {
		_ = a.SetWindowMode("compact_auto")
	}
	_ = a.ApplyWidgetVisibility(true)
}

func (a *App) Control(action string) error {
	mgr := a.manager()
	if mgr == nil {
		return errors.New("set up a project before controlling runs")
	}
	// The compact controller represents all loaded projects. When the selected
	// project is idle, route controls to the single project that owns the active
	// run so pause/stop cannot be acknowledged against the wrong queue.
	if !mgr.IsActive() {
		a.mu.RLock()
		active := make([]*manager.Manager, 0, 1)
		seen := map[*manager.Manager]bool{}
		for _, candidate := range a.managers {
			if candidate != nil && !seen[candidate] {
				seen[candidate] = true
				if candidate.IsActive() {
					active = append(active, candidate)
				}
			}
		}
		a.mu.RUnlock()
		if len(active) == 1 {
			mgr = active[0]
		} else if len(active) > 1 {
			return errors.New("multiple projects have active runs; select the project to control")
		}
	}
	return mgr.Control(manager.ControlAction(action))
}

func (a *App) Diagnostics(runID string, maxBytes int64) (manager.Diagnostics, error) {
	mgr := a.manager()
	if mgr == nil {
		return manager.Diagnostics{}, errors.New("set up a project before reading diagnostics")
	}
	return mgr.Diagnostics(runID, maxBytes)
}

func (a *App) MCPWorkspaces() ([]agents.Workspace, error) {
	root := a.activeProjectRoot()
	if strings.TrimSpace(root) == "" {
		root = a.suggestedProjectRoot
	}
	installer, err := agents.NewInstaller(root, "")
	if err != nil {
		return nil, err
	}
	return installer.Detect()
}

func (a *App) InstallMCP(target string) (agents.Workspace, error) {
	root := a.activeProjectRoot()
	if strings.TrimSpace(root) == "" {
		return agents.Workspace{}, errors.New("set up or switch to a project before installing MCP")
	}
	installer, err := agents.NewInstaller(root, "")
	if err != nil {
		return agents.Workspace{}, err
	}
	return installer.Install(agents.TargetID(target))
}

func (a *App) InstallSkills() (agents.SkillInstallResult, error) {
	root := a.activeProjectRoot()
	if strings.TrimSpace(root) == "" {
		root = a.suggestedProjectRoot
	}
	if strings.TrimSpace(root) == "" {
		return agents.SkillInstallResult{}, errors.New("set up or switch to a project before installing agent skills")
	}
	return agents.InstallSkills(root)
}

func applyWidgetSize(ui *domain.UIConfig, widgetSize string) {
	if widgetSize == "" || widgetSize == ui.WidgetSize {
		return
	}
	ui.WidgetSize = widgetSize
	switch strings.ToLower(widgetSize) {
	case "small":
		ui.CompactWidth = 380
		ui.CompactHeight = 96
		ui.CompactExpandedHeight = 180
	case "large":
		ui.CompactWidth = 580
		ui.CompactHeight = 118
		ui.CompactExpandedHeight = 230
	default:
		ui.WidgetSize = "medium"
		ui.CompactWidth = 480
		ui.CompactHeight = 106
		ui.CompactExpandedHeight = 200
	}
}

func (a *App) SaveUI(widgetMode string, topmostMode string, logRetentionDays int, widgetSize string) (domain.UIConfig, error) {
	return a.mutateUI(func(ui *domain.UIConfig) {
		if widgetMode != "" {
			ui.WidgetMode = domain.VisibilityMode(widgetMode)
		}
		if topmostMode != "" {
			ui.TopmostMode = domain.VisibilityMode(topmostMode)
		}
		applyWidgetSize(ui, widgetSize)
		if logRetentionDays >= 0 {
			ui.LogRetentionDays = logRetentionDays
		}
	})
}

// SavePreferences applies the desktop settings introduced for window and
// output behaviour while preserving the existing SaveUI contract.
func (a *App) SavePreferences(widgetMode string, topmostMode string, logRetentionDays int, widgetSize string, minimiseToTray bool, colourFormattedOutput bool) (domain.UIConfig, error) {
	return a.mutateUI(func(ui *domain.UIConfig) {
		if widgetMode != "" {
			ui.WidgetMode = domain.VisibilityMode(widgetMode)
		}
		if topmostMode != "" {
			ui.TopmostMode = domain.VisibilityMode(topmostMode)
		}
		applyWidgetSize(ui, widgetSize)
		if logRetentionDays >= 0 {
			ui.LogRetentionDays = logRetentionDays
		}
		ui.MinimiseToTray = domain.Bool(minimiseToTray)
		ui.ColourFormattedOutput = domain.Bool(colourFormattedOutput)
	})
}

// SetLiveOutputLayout persists presentation-only live output state.
func (a *App) SetLiveOutputLayout(height int, collapsed bool) (domain.UIConfig, error) {
	return a.mutateUI(func(ui *domain.UIConfig) {
		if height > 0 {
			ui.LiveOutputHeight = height
		}
		ui.LiveOutputCollapsed = collapsed
	})
}

func (a *App) mutateUI(update func(ui *domain.UIConfig)) (domain.UIConfig, error) {
	mgr := a.manager()
	if mgr == nil {
		return domain.UIConfig{}, errors.New("set up a project before changing UI preferences")
	}
	root := a.activeProjectRoot()
	if root == "" {
		return domain.UIConfig{}, errors.New("set up a project before changing UI preferences")
	}
	cfg := mgr.Config()
	update(&cfg.UI)
	cfg.UI.AlwaysOnTop = cfg.UI.TopmostMode == domain.VisibilityAlways
	cfg.UI = safeUI(cfg.UI)
	if err := config.Save(root, cfg); err != nil {
		return domain.UIConfig{}, err
	}
	if err := mgr.UpdateConfig(cfg); err != nil {
		return domain.UIConfig{}, err
	}
	a.applyTopmost(cfg.UI)
	return cfg.UI, nil
}

// ResetWidgetPosition forgets where the compact controller was left, so it
// returns to its default place on the next showing.
// applyTopmost applies the stay-on-top preference. Only the compact controller is
// ever pinned. The manager, Projects, Settings and the startup card are ordinary
// windows, so saving a preference from any of them must not raise the window above
// everything else.
func (a *App) applyTopmost(ui domain.UIConfig) {
	if a.ctx == nil {
		return
	}
	a.mu.RLock()
	mode := a.windowMode
	a.mu.RUnlock()
	a.win().SetAlwaysOnTop(mode == "compact" && shouldKeepWidgetOnTop(ui, a.runActive()))
}

func (a *App) ResetWidgetPosition() error {
	a.rememberCompact(0, 0, false)
	a.mu.Lock()
	a.compactPositioned = false
	mode := a.windowMode
	a.mu.Unlock()
	if a.ctx != nil && mode == "compact" {
		ui := safeUI(a.uiConfig())
		a.positionCompactOnce(ui, ui.CompactHeight)
	}
	return nil
}
func (a *App) SetWindowMode(mode string) error {
	if a.ctx == nil {
		return nil
	}
	ui := a.uiConfig()
	if ui.CompactWidth == 0 {
		ui = config.Normalise(a.suggestedProjectRoot, domain.ProjectConfig{}).UI
	}
	ui = safeUI(ui)
	requestedMode := mode
	// "manager_background" shows the manager without taking keyboard focus, for
	// returns the user did not ask for, such as a finished run.
	background := requestedMode == "manager_background"
	if background {
		mode = "manager"
	}
	if mode == "compact_auto" {
		mode = "compact"
	}
	if mode == "manager_hidden" {
		mode = "manager"
	}
	if requestedMode != "manager_hidden" && requestedMode != "compact_auto" {
		a.clearTrayNotice()
	}
	a.mu.RLock()
	previousMode := a.windowMode
	a.mu.RUnlock()
	if previousMode != mode {
		a.captureWindowGeometry(previousMode)
	}
	a.mu.Lock()
	a.windowMode = mode
	if requestedMode == "manager_hidden" {
		a.windowMode = requestedMode
	}
	a.compactManual = requestedMode == "compact"
	if mode != "compact" {
		a.compactPositioned = false
	}
	a.mu.Unlock()
	switch mode {
	case "compact":
		a.win().Unmaximise()
		a.win().SetCompactFrame(true, ui.CompactWidth, ui.CompactHeight)
		a.win().SetMaxSize(ui.CompactWidth, ui.CompactExpandedHeight)
		a.win().SetMinSize(ui.CompactWidth, ui.CompactHeight)
		a.win().SetSize(ui.CompactWidth, ui.CompactHeight)
		a.win().SetAlwaysOnTop(shouldKeepWidgetOnTop(ui, a.runActive()))
		a.positionCompactOnce(ui, ui.CompactHeight)
		a.win().ShowCompact(requestedMode == "compact")
	case "manager":
		bounds := boundsForWindowMode(mode, ui)
		if previousMode != "manager" {
			a.restoreFrame(previousMode, bounds)
			a.win().SetMaxSize(bounds.MaxWidth, bounds.MaxHeight)
			a.win().SetMinSize(bounds.MinWidth, bounds.MinHeight)
			a.win().SetAlwaysOnTop(false)
			a.win().SetSize(bounds.Width, bounds.Height)
		}
		switch {
		case requestedMode == "manager_hidden":
			a.win().Hide()
			a.announceTray()
		case background || previousMode == "splash":
			// The card already holds the foreground when it hands over, so the
			// manager appears in its place without asking for focus again.
			a.restoreManagerGeometry(ui, bounds, true)
			a.win().ShowManagerInBackground()
		case windowAlreadyVisible(previousMode):
			a.restoreManagerGeometry(ui, bounds, true)
		default:
			a.win().Unminimise()
			a.restoreManagerGeometry(ui, bounds, true)
			a.win().Show()
		}
	case "setup", "settings":
		bounds := boundsForWindowMode(mode, ui)
		if previousMode != mode {
			a.restoreFrame(previousMode, bounds)
			a.win().SetAlwaysOnTop(false)
			a.applyPageBounds(bounds, previousMode, ui)
		}
		// Pages are only ever opened from inside the window, so a move from the
		// manager is a change of view too.
		if previousMode != "manager" && !windowAlreadyVisible(previousMode) {
			a.win().Show()
		}
	case "hide":
		a.win().Hide()
	default:
		return fmt.Errorf("unknown window mode %q", mode)
	}
	a.win().Emit("testdesk:window-mode", mode)
	return nil
}

// windowAlreadyVisible reports whether the previous mode left a normal window on
// screen. A move between pages then changes the view only. It never asks the
// system to raise the window or take focus away from what the person is doing.
func windowAlreadyVisible(previousMode string) bool {
	switch previousMode {
	case "setup", "settings", "splash":
		return true
	default:
		return false
	}
}

// restoreFrame gives the window its native frame back when it leaves one of the
// borderless modes: the compact controller or the startup card.
func (a *App) restoreFrame(previousMode string, bounds windowBounds) {
	if previousMode == "splash" {
		a.closeSplashWatchdog()
		a.win().SetSplashFrame(false, bounds.Width, bounds.Height)
		return
	}
	a.win().SetCompactFrame(false, bounds.Width, bounds.Height)
}

// restoreManagerGeometry puts the manager window back where the user left it,
// moved onto a visible monitor if the saved place no longer exists.
func (a *App) restoreManagerGeometry(ui domain.UIConfig, bounds windowBounds, maximise bool) {
	if a.ctx == nil {
		return
	}
	if maximise && ui.ManagerMaximised {
		defer a.win().Maximise()
	}
	x, y, width, height, ok := a.win().ManagerGeometry(
		ui.ManagerX, ui.ManagerY, ui.ManagerWidth, ui.ManagerHeight,
		bounds.MinWidth, bounds.MinHeight, ui.ManagerPositionSet,
	)
	if ok {
		a.win().SetSize(width, height)
		a.win().SetPosition(x, y)
		return
	}

	// Wails exposes screen sizes but not work-area origins on every platform.
	// On those platforms accept only geometry that fits the current screen;
	// otherwise centre, rather than reopening partially off-screen.
	if ui.ManagerPositionSet && a.managerGeometryVisibleOnScreen(ui.ManagerX, ui.ManagerY, ui.ManagerWidth, ui.ManagerHeight) {
		a.win().SetSize(ui.ManagerWidth, ui.ManagerHeight)
		a.win().SetPosition(ui.ManagerX, ui.ManagerY)
		return
	}
	a.win().Center()
}

func (a *App) managerGeometryVisibleOnScreen(x int, y int, width int, height int) bool {
	if a.ctx == nil || x < 0 || y < 0 {
		return false
	}
	screens, err := a.win().Screens()
	if err != nil || len(screens) == 0 {
		return false
	}
	chosen := screens[0]
	for _, screen := range screens {
		if screen.IsCurrent {
			chosen = screen
			break
		}
		if screen.IsPrimary {
			chosen = screen
		}
	}
	if width > chosen.Width {
		width = chosen.Width
	}
	if height > chosen.Height {
		height = chosen.Height
	}
	return x+width <= chosen.Width && y+height <= chosen.Height
}

func boundsForWindowMode(mode string, ui domain.UIConfig) windowBounds {
	switch mode {
	case "setup", "settings":
		// Pages scroll instead of capping the window, so opening one never changes
		// the size the person chose.
		return windowBounds{MinWidth: pageMinWidth, MinHeight: pageMinHeight, Width: ui.ManagerWidth, Height: ui.ManagerHeight}
	default:
		return windowBounds{MinWidth: domain.MinManagerWidth, MinHeight: domain.MinManagerHeight, Width: ui.ManagerWidth, Height: ui.ManagerHeight}
	}
}

func (a *App) ApplyWidgetVisibility(_ bool) error {
	if a.ctx == nil {
		return nil
	}
	active := a.runActive()
	a.mu.RLock()
	mode := a.windowMode
	manual := a.compactManual
	a.mu.RUnlock()
	ui := safeUI(a.uiConfig())
	targetMode, err := widgetVisibilityTarget(mode, ui.WidgetMode, active, manual)
	if err != nil {
		return err
	}
	if targetMode != "" {
		return a.SetWindowMode(targetMode)
	}
	if mode != "compact" {
		return nil
	}
	a.win().SetAlwaysOnTop(shouldKeepWidgetOnTop(ui, active))
	a.positionCompactOnce(ui, ui.CompactHeight)
	a.win().ShowCompact(false)
	return nil
}

func widgetVisibilityTarget(currentMode string, visibility domain.VisibilityMode, active bool, manual bool) (string, error) {
	if manual && currentMode == "compact" {
		return "", nil
	}
	switch visibility {
	case domain.VisibilityOff:
		if currentMode == "compact" && !manual {
			return "manager_hidden", nil
		}
	case domain.VisibilityAlways:
		if currentMode == "manager_hidden" {
			return "compact_auto", nil
		}
	case domain.VisibilityWhenActive, "":
		if shouldDisplayWidget(visibility, active, manual) {
			if currentMode == "manager_hidden" {
				return "compact_auto", nil
			}
		} else if currentMode == "compact" && !manual {
			return "manager_hidden", nil
		}
	default:
		return "", fmt.Errorf("unknown widget mode %q", visibility)
	}
	return "", nil
}

func (a *App) startNativeWindowMonitor() {
	a.nativeMonitorOnce.Do(func() {
		a.monitorDone = make(chan struct{})
		go func() {
			defer close(a.monitorDone)
			ticker := time.NewTicker(500 * time.Millisecond)
			defer ticker.Stop()
			for {
				select {
				case <-a.ctx.Done():
					return
				case <-ticker.C:
					active := a.runActive()
					a.trackManagerGeometry()
					_, _ = a.HandleNativeWindowState(active)
					_ = a.ApplyWidgetVisibility(active)
				}
			}
		}()
	})
}

// HandleNativeWindowState lets the standard OS minimise button participate in
// widget policy without recreating native window controls in HTML.
func (a *App) HandleNativeWindowState(active bool) (string, error) {
	if a.ctx == nil || !a.win().IsMinimised() {
		return "", nil
	}
	a.mu.RLock()
	mode := a.windowMode
	a.mu.RUnlock()
	if mode == "compact" {
		return "", nil
	}
	ui := safeUI(a.uiConfig())
	if !shouldHandleMinimiseInApp(ui) {
		return "", nil
	}
	a.win().Unminimise()
	a.markLeftByPerson()
	if err := a.SetWindowMode("compact_auto"); err != nil {
		return "", err
	}
	return "compact", nil
}
func (a *App) SetCompactExpanded(expanded bool) error {
	if a.ctx == nil {
		return nil
	}
	a.mu.RLock()
	mode := a.windowMode
	a.mu.RUnlock()
	if mode != "compact" {
		return nil
	}
	ui := safeUI(a.uiConfig())
	height := ui.CompactHeight
	if expanded {
		height = ui.CompactExpandedHeight
	}
	a.win().SetMinSize(ui.CompactWidth, ui.CompactHeight)
	a.win().SetMaxSize(ui.CompactWidth, ui.CompactExpandedHeight)
	a.win().SetSize(ui.CompactWidth, height)
	return nil
}

func (a *App) WindowMinimise() {
	if a.ctx != nil {
		a.win().Minimise()
	}
}

func (a *App) WindowToggleMaximise() {
	if a.ctx != nil {
		a.win().ToggleMaximise()
	}
}

func (a *App) CloseWidget() error {
	if a.ctx == nil {
		return nil
	}
	a.markLeftByPerson()
	return a.SetWindowMode("manager_hidden")
}
func (a *App) WindowClose() {
	if a.ctx == nil {
		return
	}
	if !a.hasTray() {
		a.Quit()
		return
	}
	ui := safeUI(a.uiConfig())
	a.markLeftByPerson()
	if ui.WidgetMode == domain.VisibilityAlways || (ui.WidgetMode == domain.VisibilityWhenActive && a.runActive()) {
		_ = a.SetWindowMode("compact_auto")
		return
	}
	_ = a.SetWindowMode("manager_hidden")
}

func (a *App) WindowQuit() {
	a.Quit()
}

func (a *App) WindowSize() map[string]int {
	if a.ctx == nil {
		return map[string]int{"width": 0, "height": 0}
	}
	width, height := a.win().Size()
	return map[string]int{"width": width, "height": height}
}

func (a *App) ResizeWindow(width int, height int) error {
	if a.ctx == nil {
		return nil
	}
	a.mu.RLock()
	mode := a.windowMode
	a.mu.RUnlock()
	minWidth, minHeight := domain.MinManagerWidth, domain.MinManagerHeight
	if mode == "setup" || mode == "settings" {
		minWidth, minHeight = pageMinWidth, pageMinHeight
	}
	if width < minWidth {
		width = minWidth
	}
	if height < minHeight {
		height = minHeight
	}
	if width > 2200 {
		width = 2200
	}
	if height > 1400 {
		height = 1400
	}
	a.win().SetSize(width, height)
	return nil
}

func (a *App) Quit() {
	if a.lifecycleOwner != nil {
		_ = a.lifecycleOwner.Close()
	}
	a.mu.RLock()
	mode := a.windowMode
	a.mu.RUnlock()
	a.captureWindowGeometry(mode)
	a.mu.Lock()
	tray := a.tray
	a.tray = nil
	a.mu.Unlock()
	if tray != nil {
		tray.stop()
	}
	if a.ctx != nil {
		a.win().Quit()
		return
	}
	os.Exit(0)
}

func (a *App) hasTray() bool {
	a.mu.RLock()
	tray := a.tray
	a.mu.RUnlock()
	return tray != nil && tray.available()
}

func (a *App) runActive() bool {
	a.mu.RLock()
	managers := make([]*manager.Manager, 0, len(a.managers))
	for _, mgr := range a.managers {
		managers = append(managers, mgr)
	}
	a.mu.RUnlock()
	for _, mgr := range managers {
		if mgr.IsActive() {
			return true
		}
	}
	return false
}

func (a *App) manager() *manager.Manager {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.activeManagerLocked()
}

func (a *App) activeProjectRoot() string {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.projectRoot
}

func (a *App) activeManagerLocked() *manager.Manager {
	if a.projectRoot == "" {
		return nil
	}
	return a.managers[a.projectRoot]
}

// captureWindowGeometry records where a window was left, as the user sees it.
// A minimised window reports meaningless geometry, so it is never recorded; the
// manager's last settled geometry is already kept by trackManagerGeometry.
func (a *App) captureWindowGeometry(mode string) {
	if a.ctx == nil || (mode != "compact" && mode != "manager") || a.win().IsMinimised() {
		return
	}
	if mode == "compact" {
		x, y := a.win().Position()
		a.rememberCompact(x, y, true)
		return
	}
	if geometry, ok := a.liveManagerGeometry(); ok {
		a.rememberManager(geometry)
	}
}
func (a *App) positionCompact(ui domain.UIConfig, height int) {
	if a.ctx == nil {
		return
	}
	ui = safeUI(ui)
	if height <= 0 {
		height = ui.CompactHeight
	}

	if x, y, ok := a.win().CompactPosition(ui.CompactX, ui.CompactY, ui.CompactWidth, height, ui.CompactPositionSet); ok {
		a.win().SetPosition(x, y)
		return
	}
	x := 16
	y := 16
	if ui.CompactPositionSet {
		a.win().SetPosition(ui.CompactX, ui.CompactY)
		return
	}
	screens, err := a.win().Screens()
	if err == nil && len(screens) > 0 {
		chosen := screens[0]
		for _, screen := range screens {
			if screen.IsCurrent {
				chosen = screen
				break
			}
			if screen.IsPrimary {
				chosen = screen
			}
		}
		y = chosen.Height - height - 56
		if y < 16 {
			y = 16
		}
	}
	a.win().SetPosition(x, y)
}

// positionCompactOnce supplies a predictable first location without fighting a
// user who has dragged the compact controller while lifecycle polling continues.
func (a *App) positionCompactOnce(ui domain.UIConfig, height int) {
	a.mu.Lock()
	if a.compactPositioned {
		a.mu.Unlock()
		return
	}
	a.compactPositioned = true
	a.mu.Unlock()
	a.positionCompact(ui, height)
}

func (a *App) startTrayOnce() {
	a.trayOnce.Do(func() {
		tray, err := launchTray(a)
		if err != nil {
			return
		}
		a.mu.Lock()
		a.tray = tray
		a.mu.Unlock()
	})
}

func safeUI(ui domain.UIConfig) domain.UIConfig {
	switch strings.ToLower(ui.WidgetSize) {
	case "small":
		ui.WidgetSize = "small"
		if ui.CompactWidth < 340 || ui.CompactWidth > 440 {
			ui.CompactWidth = 380
		}
		if ui.CompactHeight < 85 || ui.CompactHeight > 130 {
			ui.CompactHeight = 96
		}
		ui.CompactExpandedHeight = ui.CompactHeight + 84
	case "large":
		ui.WidgetSize = "large"
		if ui.CompactWidth < 540 || ui.CompactWidth > 680 {
			ui.CompactWidth = 580
		}
		if ui.CompactHeight < 110 || ui.CompactHeight > 170 {
			ui.CompactHeight = 118
		}
		ui.CompactExpandedHeight = ui.CompactHeight + 112
	default:
		ui.WidgetSize = "medium"
		if ui.CompactWidth < 440 || ui.CompactWidth > 540 {
			ui.CompactWidth = 480
		}
		if ui.CompactHeight < 95 || ui.CompactHeight > 150 {
			ui.CompactHeight = 106
		}
		ui.CompactExpandedHeight = ui.CompactHeight + 94
	}
	ui.ManagerWidth, ui.ManagerHeight = domain.NormaliseManagerSize(ui.ManagerWidth, ui.ManagerHeight)
	if ui.LogRetentionDays <= 0 {
		ui.LogRetentionDays = 7
	}
	if ui.MinimiseToTray == nil {
		ui.MinimiseToTray = domain.Bool(true)
	}
	if ui.ColourFormattedOutput == nil {
		ui.ColourFormattedOutput = domain.Bool(true)
	}
	if ui.LiveOutputHeight == 0 {
		ui.LiveOutputHeight = domain.DefaultLiveOutputHeight
	}
	if ui.LiveOutputHeight < domain.MinLiveOutputHeight {
		ui.LiveOutputHeight = domain.MinLiveOutputHeight
	}
	if ui.LiveOutputHeight > domain.MaxLiveOutputHeight {
		ui.LiveOutputHeight = domain.MaxLiveOutputHeight
	}
	return ui
}

func samePath(left string, right string) bool {
	if strings.TrimSpace(left) == "" || strings.TrimSpace(right) == "" {
		return false
	}
	leftClean := filepath.Clean(strings.TrimSpace(left))
	rightClean := filepath.Clean(strings.TrimSpace(right))
	leftAbs, leftErr := filepath.Abs(leftClean)
	rightAbs, rightErr := filepath.Abs(rightClean)
	if leftErr == nil {
		leftClean = leftAbs
	}
	if rightErr == nil {
		rightClean = rightAbs
	}
	if leftClean == rightClean {
		return true
	}
	fi1, err1 := os.Stat(leftClean)
	fi2, err2 := os.Stat(rightClean)
	if err1 == nil && err2 == nil && os.SameFile(fi1, fi2) {
		return true
	}
	return strings.EqualFold(leftClean, rightClean)
}
