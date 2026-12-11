//go:build arm64 && !appengine
// +build arm64,!appengine

package roaring

import "testing"

func TestArrayNumberOfRunsUpToNEON(t *testing.T) {
	saved := useNEON
	defer func() { useNEON = saved }()
	for _, on := range []bool{false, true} {
		useNEON = on
		t.Run(map[bool]string{false: "scalar", true: "neon"}[on], testArrayNumberOfRunsUpTo)
	}
}

func TestArrayRunBreaksNEON(t *testing.T) {
	testArrayRunBreaksKernel(t, _arrayRunBreaksNEON, 8, false)
}
