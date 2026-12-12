//go:build amd64 && !appengine
// +build amd64,!appengine

package roaring

// Implemented in arrayruns_avx2_amd64.s: counts full 16-value vectors only.
//
//go:noescape
func _arrayRunBreaksAVX2(s []uint16, limit int) int

func arrayRunBreaks(s []uint16, limit int) (breaks, counted int) {
	if !useAVX2 || len(s) <= 16 {
		return 0, 1
	}
	return _arrayRunBreaksAVX2(s, limit), 1 + (len(s)-1)/16*16
}
