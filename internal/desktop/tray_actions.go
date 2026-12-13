package desktop

// trayAction is a command chosen from the tray menu. The numbering is shared
// with the macOS status item, which reports the chosen entry as an integer.
type trayAction int

const (
	trayOpenManager trayAction = iota + 1
	trayShowController
	trayShowProjects
	trayRefresh
	trayPause
	trayResume
	trayQuit
)

// runTrayAction carries out a tray menu choice. Every platform's tray funnels
// through here so the menu behaves the same everywhere.
func (a *App) runTrayAction(action trayAction) {
	switch action {
	case trayOpenManager:
		_ = a.SetWindowMode("manager")
	case trayShowController:
		_ = a.SetWindowMode("compact")
		_ = a.ApplyWidgetVisibility(true)
	case trayShowProjects:
		_ = a.SetWindowMode("setup")
	case trayRefresh:
		_, _ = a.Discover(false)
	case trayPause:
		_ = a.Control("pause")
	case trayResume:
		_ = a.Control("resume")
	case trayQuit:
		a.Quit()
	}
}
