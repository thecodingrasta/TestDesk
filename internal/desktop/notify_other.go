//go:build !windows && !darwin

package desktop

// sendNativeNotification uses notify-send (libnotify), present on the common
// desktops. Without it there is nothing to show the notice with, and the error
// is dropped by the caller.
func sendNativeNotification(title string, body string) error {
	return runNotifier("notify-send", linuxNotifyArgs(title, body)...)
}
