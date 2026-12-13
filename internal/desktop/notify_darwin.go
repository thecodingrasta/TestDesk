//go:build darwin

package desktop

// sendNativeNotification posts through the system's own notification centre.
// osascript works without a signed application bundle, which a command line
// build does not have. Its notices carry the Script Editor name and icon.
func sendNativeNotification(title string, body string) error {
	return runNotifier("osascript", darwinNotifyArgs(title, body)...)
}
