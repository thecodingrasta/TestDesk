package alpha

import (
	"fmt"
	"testing"
)

func TestAdd(t *testing.T) {
	if Add(2, 3) != 5 {
		t.Fatal("2+3 should be 5")
	}
}

// Subtests are not listed by `go test -list`; only this top-level test is.
func TestSubtractTable(t *testing.T) {
	for _, tc := range []struct{ a, b, want int }{{5, 3, 2}, {0, 0, 0}, {-1, -1, 0}, {10, 4, 6}, {1, 2, -1}} {
		t.Run(fmt.Sprintf("%d-%d", tc.a, tc.b), func(t *testing.T) {
			if tc.a-tc.b != tc.want {
				t.Fatal("wrong")
			}
		})
	}
}

func TestÉcole(t *testing.T) {}

func TestSkipped(t *testing.T) { t.Skip("skipped on purpose") }

func TestIntentionallyFails1(t *testing.T) { t.Fatal("intentional failure 1") }

func TestIntentionallyFails2(t *testing.T) { t.Fatal("intentional failure 2") }

func BenchmarkAdd(b *testing.B) {
	for i := 0; i < b.N; i++ {
		Add(1, 2)
	}
}

func ExampleAdd() {
	fmt.Println(Add(1, 2))
	// Output: 3
}

func FuzzAdd(f *testing.F) {
	f.Add(1, 2)
	f.Fuzz(func(t *testing.T, a, b int) {
		if Add(a, b) != Add(b, a) {
			t.Fatal("addition is not commutative")
		}
	})
}
