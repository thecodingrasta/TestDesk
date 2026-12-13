//go:build !windows

package desktop

import (
	"context"

	"github.com/wailsapp/wails/v2/pkg/runtime"
)

func nativeWindowIsMinimised(_ context.Context) bool {
	return false
}

func nativeSetCompactFrame(context.Context, bool, int, int) {}

// nativeSetSplashFrame has nothing to do here: only Windows presents the startup
// card in a borderless window.
func nativeSetSplashFrame(context.Context, bool) {}

// nativeSplashStyle reports that this platform opens the normal window straight away.
func nativeSplashStyle() string { return splashNone }

func nativeShowCompact(ctx context.Context, _ bool) {
	runtime.WindowShow(ctx)
}

func nativeCompactPosition(int, int, int, int, bool) (int, int, bool) {
	return 0, 0, false
}

func nativeManagerGeometry(int, int, int, int, int, int, bool) (int, int, int, int, bool) {
	return 0, 0, 0, 0, false
}

// nativeShowManagerInBackground shows the manager. Only Windows offers a
// non-activating show here, so other platforms may take focus.
func nativeShowManagerInBackground(ctx context.Context) {
	runtime.WindowShow(ctx)
}
