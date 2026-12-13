package beta

import (
	"fmt"
	"os"
	"sync/atomic"
	"testing"
)

var ran atomic.Int32

// TestMain enforces a gate, like a coverage check. In `go test -list` mode no
// test runs, so the gate fails and the package exits non-zero after listing.
func TestMain(m *testing.M) {
	code := m.Run()
	if ran.Load() == 0 {
		fmt.Println("gate: no test ran, so the coverage check cannot pass")
		os.Exit(1)
	}
	os.Exit(code)
}

func TestB1(t *testing.T) { ran.Add(1) }
func TestB2(t *testing.T) { ran.Add(1) }
func TestB3(t *testing.T) { ran.Add(1) }
func TestB4(t *testing.T) { ran.Add(1) }
func TestB5(t *testing.T) { ran.Add(1) }
