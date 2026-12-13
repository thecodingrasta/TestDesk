//go:build windows

package desktop

import (
	"strings"
	"testing"
	"time"
	"unsafe"
)

// The balloon is raised through a window and icon ID that getlantern/systray
// creates but does not export. This test starts the real tray, so an update of
// the library that changes either value fails here, not on a user's machine.
func TestTheRealTrayWindowCanBeFoundForNotifications(t *testing.T) {
	if _, err := findTrayWindow(); err == nil {
		t.Fatal("no tray is running yet, so there must be no window to find")
	}
	if err := sendNativeNotification("title", "body"); err == nil || !strings.Contains(err.Error(), "tray") {
		t.Fatalf("a notice with no tray must fail rather than claim success: %v", err)
	}

	tray, err := startNativeTray(&App{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(tray.stop)
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if hwnd, err := findTrayWindow(); err == nil && hwnd != 0 {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("the systray window of class " + systrayWindowClass + " never appeared; the library may have changed")
}

func TestNotifyIconDataMatchesTheWindowsStructure(t *testing.T) {
	want := uintptr(976) // sizeof(NOTIFYICONDATAW) on 64-bit Windows
	if unsafe.Sizeof(uintptr(0)) == 4 {
		want = 956
	}
	if got := unsafe.Sizeof(notifyIconData{}); got != want {
		t.Fatalf("notifyIconData is %d bytes, Windows expects %d", got, want)
	}
}

func TestLongNoticeTextIsCutToTheFieldAndStaysTerminated(t *testing.T) {
	var data notifyIconData
	copyUTF16(data.InfoTitle[:], strings.Repeat("t", 200))
	copyUTF16(data.Info[:], strings.Repeat("b", 600))
	if data.InfoTitle[len(data.InfoTitle)-1] != 0 || data.Info[len(data.Info)-1] != 0 {
		t.Fatal("a cut field must still end with a terminator")
	}
	if data.InfoTitle[62] != 't' || data.Info[254] != 'b' {
		t.Fatal("the text should fill the field up to its terminator")
	}
	copyUTF16(data.Info[:], "a\x00b") // an embedded NUL cannot be encoded
	if data.Info[0] != 0 {
		t.Fatal("unencodable text becomes an empty notice")
	}
}

// The balloon carries the program's own icon when the executable has one, and the
// handle is loaded once and kept, because Windows draws the balloon later.
func TestApplicationIconIsLoadedOnce(t *testing.T) {
	first := applicationIcon()
	if second := applicationIcon(); second != first {
		t.Fatalf("the icon handle changed between calls: %v then %v", first, second)
	}
}
