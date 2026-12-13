package desktop

import (
	"testing"

	"github.com/thecodingrasta/testdesk/internal/domain"
)

func TestWindowBoundsNeverCapTheWindowThePersonSized(t *testing.T) {
	ui := domain.UIConfig{ManagerWidth: domain.DefaultManagerWidth, ManagerHeight: domain.DefaultManagerHeight}
	managerBounds := boundsForWindowMode("manager", ui)
	if managerBounds.MaxWidth != 0 || managerBounds.MaxHeight != 0 {
		t.Fatalf("manager must remain resizable: %+v", managerBounds)
	}
	if managerBounds.MinWidth != domain.MinManagerWidth || managerBounds.MinHeight != domain.MinManagerHeight {
		t.Fatalf("unexpected manager minimum: %+v", managerBounds)
	}

	for _, mode := range []string{"setup", "settings"} {
		bounds := boundsForWindowMode(mode, ui)
		if bounds.MaxWidth != 0 || bounds.MaxHeight != 0 {
			t.Errorf("%s must not cap the window, because opening a page must never shrink it: %+v", mode, bounds)
		}
		if bounds.Width != ui.ManagerWidth || bounds.Height != ui.ManagerHeight {
			t.Errorf("%s must open at the manager size %dx%d: %+v", mode, ui.ManagerWidth, ui.ManagerHeight, bounds)
		}
		if bounds.MinWidth > bounds.Width || bounds.MinHeight > bounds.Height || bounds.MinWidth <= 0 || bounds.MinHeight <= 0 {
			t.Errorf("%s minimum dimensions must allow shrinking below initial size: %+v", mode, bounds)
		}
	}
}
