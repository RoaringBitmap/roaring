//go:build arm64 && !appengine
// +build arm64,!appengine

package roaring

// Implemented in arrayruns_neon_arm64.s: counts full 8-value vectors only.
//
//go:noescape
func _arrayRunBreaksNEON(s []uint16, limit int) int

func arrayRunBreaks(s []uint16, limit int) (breaks, counted int) {
	if len(s) <= 8 {
		return 0, 1
	}
	return _arrayRunBreaksNEON(s, limit), 1 + (len(s)-1)/8*8
}
