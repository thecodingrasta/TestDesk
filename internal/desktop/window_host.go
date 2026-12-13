package desktop

import (
	"context"

	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// screenInfo is the part of a monitor description that window placement uses.
type screenInfo struct {
	Width     int
	Height    int
	IsCurrent bool
	IsPrimary bool
}

// windowHost is everything the window-mode logic asks of the operating system.
//
// The Wails runtime calls abort the process when they run without a live
// window, so the mode, geometry and visibility rules could only be exercised
// by hand. Routing them through this interface lets tests drive the same rules
// against a recording host while the app uses wailsWindow.
type windowHost interface {
	Show()
	Hide()
	Center()
	Minimise()
	Unminimise()
	Maximise()
	Unmaximise()
	ToggleMaximise()
	IsMaximised() bool
	SetSize(width int, height int)
	Size() (int, int)
	SetMinSize(width int, height int)
	SetMaxSize(width int, height int)
	SetPosition(x int, y int)
	Position() (int, int)
	SetAlwaysOnTop(onTop bool)
	Screens() ([]screenInfo, error)
	Emit(event string, data ...interface{})
	Quit()

	// Platform behaviour that Wails does not expose.
	IsMinimised() bool
	SetCompactFrame(compact bool, width int, height int)
	// SetSplashFrame turns the borderless startup card on or off. Turning it on also
	// sizes and centres the window; turning it off restores the native frame and
	// leaves sizing to the caller.
	SetSplashFrame(on bool, width int, height int)
	ShowCompact(activate bool)
	ShowManagerInBackground()
	CompactPosition(x int, y int, width int, height int, persisted bool) (int, int, bool)
	ManagerGeometry(x int, y int, width int, height int, minWidth int, minHeight int, persisted bool) (int, int, int, int, bool)
}

// wailsWindow is the production windowHost, bound to the Wails context.
type wailsWindow struct{ ctx context.Context }

func (w wailsWindow) Show()                        { runtime.WindowShow(w.ctx) }
func (w wailsWindow) Hide()                        { runtime.WindowHide(w.ctx) }
func (w wailsWindow) Center()                      { runtime.WindowCenter(w.ctx) }
func (w wailsWindow) Minimise()                    { runtime.WindowMinimise(w.ctx) }
func (w wailsWindow) Unminimise()                  { runtime.WindowUnminimise(w.ctx) }
func (w wailsWindow) Maximise()                    { runtime.WindowMaximise(w.ctx) }
func (w wailsWindow) Unmaximise()                  { runtime.WindowUnmaximise(w.ctx) }
func (w wailsWindow) ToggleMaximise()              { runtime.WindowToggleMaximise(w.ctx) }
func (w wailsWindow) IsMaximised() bool            { return runtime.WindowIsMaximised(w.ctx) }
func (w wailsWindow) SetSize(width, height int)    { runtime.WindowSetSize(w.ctx, width, height) }
func (w wailsWindow) Size() (int, int)             { return runtime.WindowGetSize(w.ctx) }
func (w wailsWindow) SetMinSize(width, height int) { runtime.WindowSetMinSize(w.ctx, width, height) }
func (w wailsWindow) SetMaxSize(width, height int) { runtime.WindowSetMaxSize(w.ctx, width, height) }
func (w wailsWindow) SetPosition(x, y int)         { runtime.WindowSetPosition(w.ctx, x, y) }
func (w wailsWindow) Position() (int, int)         { return runtime.WindowGetPosition(w.ctx) }
func (w wailsWindow) SetAlwaysOnTop(onTop bool)    { runtime.WindowSetAlwaysOnTop(w.ctx, onTop) }
func (w wailsWindow) Quit()                        { runtime.Quit(w.ctx) }

func (w wailsWindow) Emit(event string, data ...interface{}) {
	runtime.EventsEmit(w.ctx, event, data...)
}

func (w wailsWindow) Screens() ([]screenInfo, error) {
	screens, err := runtime.ScreenGetAll(w.ctx)
	if err != nil {
		return nil, err
	}
	out := make([]screenInfo, 0, len(screens))
	for _, screen := range screens {
		out = append(out, screenInfo{Width: screen.Width, Height: screen.Height, IsCurrent: screen.IsCurrent, IsPrimary: screen.IsPrimary})
	}
	return out, nil
}

func (w wailsWindow) IsMinimised() bool { return nativeWindowIsMinimised(w.ctx) }

func (w wailsWindow) SetCompactFrame(compact bool, width int, height int) {
	nativeSetCompactFrame(w.ctx, compact, width, height)
}

func (w wailsWindow) SetSplashFrame(on bool, width int, height int) {
	nativeSetSplashFrame(w.ctx, on)
	if on {
		runtime.WindowSetSize(w.ctx, width, height)
		runtime.WindowCenter(w.ctx)
	}
}

func (w wailsWindow) ShowCompact(activate bool) { nativeShowCompact(w.ctx, activate) }
func (w wailsWindow) ShowManagerInBackground()  { nativeShowManagerInBackground(w.ctx) }

func (w wailsWindow) CompactPosition(x int, y int, width int, height int, persisted bool) (int, int, bool) {
	return nativeCompactPosition(x, y, width, height, persisted)
}

func (w wailsWindow) ManagerGeometry(x int, y int, width int, height int, minWidth int, minHeight int, persisted bool) (int, int, int, int, bool) {
	return nativeManagerGeometry(x, y, width, height, minWidth, minHeight, persisted)
}

// win returns the window the app is driving: the injected host in tests, the
// Wails window otherwise. Callers check a.ctx first, as before, because a nil
// context means Wails has not started a window yet.
func (a *App) win() windowHost {
	if a.window != nil {
		return a.window
	}
	return wailsWindow{ctx: a.ctx}
}
