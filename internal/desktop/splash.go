package desktop

import (
	"time"

	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/windows"
)

// Startup card styles. The card is the first thing a person sees, so it opens as
// a small floating window instead of a full manager-sized one.
const (
	// splashNone opens the normal window straight away.
	splashNone = ""
	// splashFloating is a see-through borderless window. The page draws the card
	// and its shadow inside a margin that is otherwise transparent.
	splashFloating = "floating"
	// splashPlain is a borderless window exactly the size of the card, for systems
	// that cannot show a see-through window.
	splashPlain = "plain"
)

// The card is splashCardWidth by splashCardHeight. A floating window adds a
// margin on every side for the shadow to fall into. Keep these in step with
// --splash-card-* and --splash-margin in style.css.
const (
	splashCardWidth    = 560
	splashCardHeight   = 330
	splashShadowMargin = 44
)

// splashStuckAfter is how long the borderless card may stay up with no way to
// close it. If the page never hands over, the app opens a normal window.
//
// It is a variable so a test can shorten it.
var splashStuckAfter = 45 * time.Second

var splashStyleForPlatform = nativeSplashStyle

func splashWindowSize(style string) (width int, height int) {
	if style == splashFloating {
		return splashCardWidth + 2*splashShadowMargin, splashCardHeight + 2*splashShadowMargin
	}
	return splashCardWidth, splashCardHeight
}

// splashWindowsOptions makes the page see-through for the floating card. The
// settings last for the life of the window, so every screen paints its own opaque
// background. Other styles leave the Wails defaults alone.
func splashWindowsOptions(style string) *windows.Options {
	if style != splashFloating {
		return nil
	}
	return &windows.Options{
		WebviewIsTransparent: true,
		WindowIsTranslucent:  true,
		BackdropType:         windows.None,
	}
}

// SplashStyle tells the page how it is being presented, so it can draw the card
// with or without its own shadow margin. It is empty once the window has handed
// over to a normal view.
func (a *App) SplashStyle() string {
	a.mu.RLock()
	defer a.mu.RUnlock()
	if a.windowMode != "splash" {
		return splashNone
	}
	return a.splash
}

// openSplash turns the freshly created window into the floating card. It runs
// before the window is first shown.
func (a *App) openSplash() {
	if a.splash == splashNone || a.ctx == nil {
		return
	}
	width, height := splashWindowSize(a.splash)
	a.win().SetSplashFrame(true, width, height)
	a.armSplashWatchdog()
}

// armSplashWatchdog opens a normal window if the page never takes over from the
// card. A borderless window has no close button, so this is the way out of a
// page that failed to load.
func (a *App) armSplashWatchdog() {
	timer := time.AfterFunc(splashStuckAfter, func() {
		a.mu.RLock()
		stuck := a.windowMode == "splash"
		a.mu.RUnlock()
		if stuck {
			_ = a.SetWindowMode(a.splashFallbackMode())
		}
	})
	a.splashTimer = timer
}

func (a *App) splashFallbackMode() string {
	if a.initialConfigured {
		return "manager"
	}
	return "setup"
}

// closeSplashWatchdog stops the watchdog once the card has handed over.
func (a *App) closeSplashWatchdog() {
	if a.splashTimer != nil {
		a.splashTimer.Stop()
	}
}

// applySplashOptions fills the window options for a card start.
func applySplashOptions(opts *options.App, style string) {
	if style == splashNone {
		return
	}
	width, height := splashWindowSize(style)
	opts.Width, opts.Height = width, height
	opts.MinWidth, opts.MinHeight = width, height
	opts.Windows = splashWindowsOptions(style)
}
