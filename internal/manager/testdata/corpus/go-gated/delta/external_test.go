package delta_test

import (
	"testing"

	"example.test/corpus/delta"
)

func TestExternal1(t *testing.T) { _ = delta.Double(1) }
func TestExternal2(t *testing.T) { _ = delta.Double(2) }
func TestExternal3(t *testing.T) { _ = delta.Double(3) }
