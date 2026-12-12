//go:build amd64 && !appengine
// +build amd64,!appengine

package roaring

import "golang.org/x/sys/cpu"

// Implemented in arrayruns_avx2_amd64.s and arrayruns_avx512_amd64.s:
// they count full 16-value (32-value) vectors only.
//
//go:noescape
func _arrayRunBreaksAVX2(s []uint16, limit int) int

//go:noescape
func _arrayRunBreaksAVX512(s []uint16, limit int) int

// useAVX512ArrayRuns needs AVX512BW for 16-bit lanes; x/sys/cpu checks that
// the OS saves the ZMM state and honors GODEBUG=cpu.avx512bw=off.
var useAVX512ArrayRuns = cpu.X86.HasAVX512BW && cpu.X86.HasPOPCNT

func arrayRunBreaks(s []uint16, limit int) (breaks, counted int) {
	switch {
	case useAVX512ArrayRuns && len(s) > 32:
		return _arrayRunBreaksAVX512(s, limit), 1 + (len(s)-1)/32*32
	case useAVX2 && len(s) > 16:
		return _arrayRunBreaksAVX2(s, limit), 1 + (len(s)-1)/16*16
	}
	return 0, 1
}
