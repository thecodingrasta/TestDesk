package desktop

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/thecodingrasta/testdesk/internal/config"
	"github.com/thecodingrasta/testdesk/internal/domain"
	"github.com/thecodingrasta/testdesk/internal/manager"
	"github.com/thecodingrasta/testdesk/internal/prefs"
)

func isolatedPreferences(t *testing.T) {
	t.Helper()
	t.Setenv("TESTDESK_CONFIG_HOME", t.TempDir())
}

func TestDefaultManagerSizeIsAQuarterSmallerThanTheOldDefault(t *testing.T) {
	// The old forced default was 1250x825; the new one must be about 25% smaller.
	widthRatio := float64(domain.DefaultManagerWidth) / float64(domain.LegacyManagerWidth)
	heightRatio := float64(domain.DefaultManagerHeight) / float64(domain.LegacyManagerHeight)
	if widthRatio < 0.73 || widthRatio > 0.77 || heightRatio < 0.73 || heightRatio > 0.77 {
		t.Fatalf("default %dx%d is %.0f%% x %.0f%% of the old default, want about 75%%",
			domain.DefaultManagerWidth, domain.DefaultManagerHeight, widthRatio*100, heightRatio*100)
	}
}

// A size the user chose is theirs. The old code raised anything under 1200x790
// back to 1250x825, so a deliberately small window never survived a restart.
func TestAUserChosenManagerSizeIsKeptExactly(t *testing.T) {
	for _, size := range [][2]int{{900, 600}, {1000, 700}, {1600, 1000}, {2400, 1300}, {domain.MinManagerWidth, domain.MinManagerHeight}} {
		ui := safeUI(domain.UIConfig{ManagerWidth: size[0], ManagerHeight: size[1]})
		if ui.ManagerWidth != size[0] || ui.ManagerHeight != size[1] {
			t.Errorf("%dx%d was changed to %dx%d", size[0], size[1], ui.ManagerWidth, ui.ManagerHeight)
		}
	}
}

func TestOnlyUnusableOrLegacyDefaultSizesAreReplaced(t *testing.T) {
	for name, size := range map[string][2]int{
		"unset":              {0, 0},
		"too narrow":         {400, 700},
		"too short":          {1000, 200},
		"absurd":             {90000, 90000},
		"old forced default": {domain.LegacyManagerWidth, domain.LegacyManagerHeight},
	} {
		width, height := domain.NormaliseManagerSize(size[0], size[1])
		if name == "too narrow" {
			if width != domain.DefaultManagerWidth || height != 700 {
				t.Errorf("%s: %dx%d; only the unusable dimension should change", name, width, height)
			}
			continue
		}
		if name == "too short" {
			if width != 1000 || height != domain.DefaultManagerHeight {
				t.Errorf("%s: %dx%d; only the unusable dimension should change", name, width, height)
			}
			continue
		}
		if width != domain.DefaultManagerWidth || height != domain.DefaultManagerHeight {
			t.Errorf("%s: %dx%d, want the default", name, width, height)
		}
	}
}

func TestRememberedGeometryRoundTripsThroughUserPreferences(t *testing.T) {
	isolatedPreferences(t)
	app := &App{}
	app.rememberManager(prefs.WindowGeometry{X: 120, Y: 80, Width: 1111, Height: 777, PositionSet: true})
	app.rememberCompact(30, 900, true)

	// A new process reads the same file.
	fresh := &App{}
	ui := fresh.withWindowState(domain.UIConfig{ManagerWidth: domain.DefaultManagerWidth, ManagerHeight: domain.DefaultManagerHeight})
	if ui.ManagerWidth != 1111 || ui.ManagerHeight != 777 || ui.ManagerX != 120 || ui.ManagerY != 80 || !ui.ManagerPositionSet {
		t.Fatalf("manager geometry was not restored: %+v", ui)
	}
	if ui.CompactX != 30 || ui.CompactY != 900 || !ui.CompactPositionSet {
		t.Fatalf("compact position was not restored: %+v", ui)
	}
}

func TestMaximisedStateIsRememberedAndKeepsTheNormalSize(t *testing.T) {
	isolatedPreferences(t)
	app := &App{}
	app.rememberManager(prefs.WindowGeometry{X: 50, Y: 40, Width: 1200, Height: 800, PositionSet: true, Maximised: true})
	ui := (&App{}).withWindowState(domain.UIConfig{})
	if !ui.ManagerMaximised || ui.ManagerWidth != 1200 || ui.ManagerHeight != 800 {
		t.Fatalf("maximised window lost its normal size: %+v", ui)
	}
}

// Window geometry is the person's, not the repository's. Recording it in
// testdesk.json dirtied users' repos and tied a window to one project.
func TestWindowGeometryIsNeverWrittenToTheProjectFile(t *testing.T) {
	isolatedPreferences(t)
	root := t.TempDir()
	cfg := config.Normalise(root, domain.ProjectConfig{})
	if err := config.Save(root, cfg); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(filepath.Join(root, config.FileName))
	if err != nil {
		t.Fatal(err)
	}
	mgr, err := manager.NewFromProject(root)
	if err != nil {
		t.Fatal(err)
	}
	app := &App{projectRoot: root, managers: map[string]*manager.Manager{root: mgr}, windowMode: "manager"}
	app.rememberManager(prefs.WindowGeometry{X: 700, Y: 300, Width: 1333, Height: 888, PositionSet: true})
	app.rememberCompact(10, 20, true)
	if err := app.ResetWidgetPosition(); err != nil {
		t.Fatal(err)
	}
	after, err := os.ReadFile(filepath.Join(root, config.FileName))
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Fatalf("testdesk.json was modified by window changes:\n%s", after)
	}
	if strings.Contains(string(after), "1333") {
		t.Fatal("the remembered window size leaked into the project file")
	}
}

func TestOneRememberedWindowServesEveryProject(t *testing.T) {
	isolatedPreferences(t)
	(&App{}).rememberManager(prefs.WindowGeometry{X: 10, Y: 10, Width: 1500, Height: 900, PositionSet: true})
	for _, project := range []string{"alpha", "beta"} {
		cfg := config.Normalise(filepath.Join(t.TempDir(), project), domain.ProjectConfig{})
		ui := (&App{}).withWindowState(cfg.UI)
		if ui.ManagerWidth != 1500 || ui.ManagerHeight != 900 {
			t.Fatalf("%s opened at %dx%d, not where the user left the window", project, ui.ManagerWidth, ui.ManagerHeight)
		}
	}
}

func TestUnchangedGeometryIsNotRewritten(t *testing.T) {
	isolatedPreferences(t)
	app := &App{}
	geometry := prefs.WindowGeometry{X: 5, Y: 6, Width: 1000, Height: 700, PositionSet: true}
	app.rememberManager(geometry)
	path, err := prefs.Path()
	if err != nil {
		t.Fatal(err)
	}
	first, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 20; i++ {
		app.rememberManager(geometry)
	}
	second, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if !second.ModTime().Equal(first.ModTime()) {
		t.Fatal("identical geometry rewrote the preferences file")
	}
}

func TestPageBoundsOnlyEverRaiseAWindowToTheirMinimum(t *testing.T) {
	ui := domain.UIConfig{ManagerWidth: 1600, ManagerHeight: 1000}
	settings := boundsForWindowMode("settings", ui)
	width, height := clampWindowSize(2400, 1400, settings)
	if width != 2400 || height != 1400 {
		t.Fatalf("a large window must be left alone, got %dx%d", width, height)
	}
	width, height = clampWindowSize(700, 500, settings)
	if width != 700 || height != 500 {
		t.Fatalf("a window already above the minimum must be left alone: %dx%d", width, height)
	}
	width, height = clampWindowSize(480, 106, settings)
	if width != settings.MinWidth || height != settings.MinHeight {
		t.Fatalf("a compact-sized window must grow to the page minimum: %dx%d", width, height)
	}
}
