package desktop

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"
)

func TestChooseProjectCoalescesPendingNativeDialog(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	var calls atomic.Int32
	app := &App{
		ctx:                  context.Background(),
		suggestedProjectRoot: t.TempDir(),
	}
	app.directoryChooser = func(context.Context, runtime.OpenDialogOptions) (string, error) {
		calls.Add(1)
		close(started)
		<-release
		return app.suggestedProjectRoot, nil
	}

	firstDone := make(chan string, 1)
	go func() {
		chosen, _ := app.ChooseProject()
		firstDone <- chosen
	}()
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("native chooser did not start")
	}

	const concurrent = 12
	var wg sync.WaitGroup
	wg.Add(concurrent)
	for i := 0; i < concurrent; i++ {
		go func() {
			defer wg.Done()
			chosen, err := app.ChooseProject()
			if err != nil || chosen != "" {
				t.Errorf("concurrent chooser returned %q, %v", chosen, err)
			}
		}()
	}
	wg.Wait()
	if calls.Load() != 1 {
		t.Fatalf("concurrent requests queued %d native dialogs, want one", calls.Load())
	}
	close(release)
	select {
	case chosen := <-firstDone:
		if chosen != app.suggestedProjectRoot {
			t.Fatalf("first chooser returned %q", chosen)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("first chooser did not finish")
	}

	// The next request must be able to open immediately after completion.
	app.directoryChooser = func(context.Context, runtime.OpenDialogOptions) (string, error) {
		calls.Add(1)
		return app.suggestedProjectRoot, nil
	}
	if chosen, err := app.ChooseProject(); err != nil || chosen != app.suggestedProjectRoot {
		t.Fatalf("chooser could not reopen after completion: %q, %v", chosen, err)
	}
	if calls.Load() != 2 {
		t.Fatalf("expected exactly two native calls, got %d", calls.Load())
	}
}

func TestChooseProjectErrorReleasesGuard(t *testing.T) {
	app := &App{ctx: context.Background(), suggestedProjectRoot: t.TempDir()}
	app.directoryChooser = func(context.Context, runtime.OpenDialogOptions) (string, error) {
		return "", errors.New("native chooser unavailable")
	}
	if _, err := app.ChooseProject(); err == nil {
		t.Fatal("expected the native error")
	}
	if app.chooserActive {
		t.Fatal("native error left the chooser guard set")
	}
	app.directoryChooser = func(context.Context, runtime.OpenDialogOptions) (string, error) {
		return app.suggestedProjectRoot, nil
	}
	if _, err := app.ChooseProject(); err != nil {
		t.Fatalf("chooser did not recover after an error: %v", err)
	}
}

func TestChooseProjectCoalescesBeforeContextIsReady(t *testing.T) {
	app := &App{chooserActive: true}
	chosen, err := app.ChooseProject()
	if err != nil || chosen != "" {
		t.Fatalf("concurrent request before context must be ignored: %q, %v", chosen, err)
	}
	if !app.chooserActive {
		t.Fatal("an in-flight chooser must retain ownership of the guard")
	}
}
