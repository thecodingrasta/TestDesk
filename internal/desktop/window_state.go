package desktop

import (
	"sync"

	"github.com/thecodingrasta/testdesk/internal/domain"
	"github.com/thecodingrasta/testdesk/internal/prefs"
)

// windowMemory is the user's remembered window geometry.
//
// Geometry belongs to the person and their screens, not to a project. It is kept
// in user preferences, loaded once, and written only when a window has settled
// somewhere new, so dragging a window never rewrites files on every pixel and a
// project's testdesk.json never records where somebody's window sat.
type windowMemory struct {
	mu     sync.Mutex
	loaded bool
	state  prefs.WindowState

	// lastSeen is the geometry observed on the previous poll. A geometry is saved
	// only after it has been seen twice in a row, i.e. once the user stopped dragging.
	lastSeen *prefs.WindowGeometry
}

func (w *windowMemory) snapshot() prefs.WindowState {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.loadLocked()
	return copyWindowState(w.state)
}

func (w *windowMemory) loadLocked() {
	if w.loaded {
		return
	}
	w.loaded = true
	if saved, err := prefs.Load(); err == nil {
		w.state = copyWindowState(saved.Window)
	}
}

func copyWindowState(state prefs.WindowState) prefs.WindowState {
	out := prefs.WindowState{}
	if state.Manager != nil {
		manager := *state.Manager
		out.Manager = &manager
	}
	if state.Compact != nil {
		compact := *state.Compact
		out.Compact = &compact
	}
	return out
}

func sameGeometry(a *prefs.WindowGeometry, b *prefs.WindowGeometry) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

// withWindowState overlays remembered geometry onto a UI configuration, so every
// consumer of the configuration sees where the user left the windows.
func (a *App) withWindowState(ui domain.UIConfig) domain.UIConfig {
	state := a.windows.snapshot()
	if g := state.Manager; g != nil && g.Width > 0 && g.Height > 0 {
		ui.ManagerWidth, ui.ManagerHeight = g.Width, g.Height
		ui.ManagerX, ui.ManagerY, ui.ManagerPositionSet = g.X, g.Y, g.PositionSet
		ui.ManagerMaximised = g.Maximised
	}
	if g := state.Compact; g != nil {
		ui.CompactX, ui.CompactY, ui.CompactPositionSet = g.X, g.Y, g.PositionSet
	}
	return ui
}

// rememberManager stores the manager window geometry when it changed.
func (a *App) rememberManager(geometry prefs.WindowGeometry) {
	a.windows.mu.Lock()
	a.windows.loadLocked()
	if sameGeometry(a.windows.state.Manager, &geometry) {
		a.windows.mu.Unlock()
		return
	}
	stored := geometry
	a.windows.state.Manager = &stored
	a.windows.mu.Unlock()
	_, _ = prefs.UpdateWindow(func(state *prefs.WindowState) {
		saved := geometry
		state.Manager = &saved
	})
}

// rememberCompact stores where the compact controller was left.
func (a *App) rememberCompact(x int, y int, set bool) {
	geometry := prefs.WindowGeometry{X: x, Y: y, PositionSet: set}
	a.windows.mu.Lock()
	a.windows.loadLocked()
	if sameGeometry(a.windows.state.Compact, &geometry) {
		a.windows.mu.Unlock()
		return
	}
	stored := geometry
	a.windows.state.Compact = &stored
	a.windows.mu.Unlock()
	_, _ = prefs.UpdateWindow(func(state *prefs.WindowState) {
		saved := geometry
		state.Compact = &saved
	})
}

// liveManagerGeometry reads the manager window as it is now, or reports false
// when the reading cannot be trusted (minimised, hidden, or smaller than the
// layout supports).
func (a *App) liveManagerGeometry() (prefs.WindowGeometry, bool) {
	if a.ctx == nil || a.win().IsMinimised() {
		return prefs.WindowGeometry{}, false
	}
	width, height := a.win().Size()
	x, y := a.win().Position()
	if width < domain.MinManagerWidth || height < domain.MinManagerHeight {
		return prefs.WindowGeometry{}, false
	}
	geometry := prefs.WindowGeometry{X: x, Y: y, Width: width, Height: height}
	if validX, validY, validWidth, validHeight, ok := a.win().ManagerGeometry(x, y, width, height, domain.MinManagerWidth, domain.MinManagerHeight, true); ok {
		geometry = prefs.WindowGeometry{X: validX, Y: validY, Width: validWidth, Height: validHeight, PositionSet: true}
	} else if a.managerGeometryVisibleOnScreen(x, y, width, height) {
		geometry.PositionSet = true
	}
	if a.win().IsMaximised() {
		// The maximised rectangle is not the user's chosen size. Keep the previous
		// normal geometry so un-maximising returns to it.
		state := a.windows.snapshot()
		previous := prefs.WindowGeometry{Width: domain.DefaultManagerWidth, Height: domain.DefaultManagerHeight}
		if state.Manager != nil && state.Manager.Width > 0 {
			previous = *state.Manager
		}
		previous.Maximised = true
		return previous, true
	}
	return geometry, true
}

// trackManagerGeometry runs on the window monitor's tick. It saves the manager
// geometry once the window has stopped moving, so the last place the user left
// it is known even if the window is minimised or hidden afterwards.
func (a *App) trackManagerGeometry() {
	a.mu.RLock()
	mode := a.windowMode
	a.mu.RUnlock()
	if mode != "manager" {
		return
	}
	geometry, ok := a.liveManagerGeometry()
	if !ok {
		return
	}
	a.windows.mu.Lock()
	settled := sameGeometry(a.windows.lastSeen, &geometry)
	seen := geometry
	a.windows.lastSeen = &seen
	a.windows.mu.Unlock()
	if settled {
		a.rememberManager(geometry)
	}
}

// pageBounds is how Projects and Settings use the window. They keep the size
// and position the window already has, limited to what their layout supports,
// instead of jumping to a fixed size and re-centring.
func (a *App) applyPageBounds(bounds windowBounds, previousMode string, ui domain.UIConfig) {
	a.win().SetMinSize(bounds.MinWidth, bounds.MinHeight)
	a.win().SetMaxSize(bounds.MaxWidth, bounds.MaxHeight)
	switch previousMode {
	case "manager", "setup", "settings":
		width, height := a.win().Size()
		clampedWidth, clampedHeight := clampWindowSize(width, height, bounds)
		if clampedWidth != width || clampedHeight != height {
			a.win().SetSize(clampedWidth, clampedHeight)
		}
	default:
		// From the compact controller or the tray there is no window to keep: start
		// from the remembered manager geometry.
		width, height := clampWindowSize(ui.ManagerWidth, ui.ManagerHeight, bounds)
		a.win().SetSize(width, height)
		a.restoreManagerGeometry(ui, windowBounds{MinWidth: bounds.MinWidth, MinHeight: bounds.MinHeight, Width: width, Height: height}, false)
	}
}

func clampWindowSize(width int, height int, bounds windowBounds) (int, int) {
	if bounds.MaxWidth > 0 && width > bounds.MaxWidth {
		width = bounds.MaxWidth
	}
	if bounds.MaxHeight > 0 && height > bounds.MaxHeight {
		height = bounds.MaxHeight
	}
	if width < bounds.MinWidth {
		width = bounds.MinWidth
	}
	if height < bounds.MinHeight {
		height = bounds.MinHeight
	}
	return width, height
}
