//go:build amd64 && !appengine
// +build amd64,!appengine

package roaring

import (
	"math"

	"golang.org/x/sys/cpu"
)

// The functions below are implemented in arrayruns_avx2_amd64.s and
// arrayruns_avx512_amd64.s. They return the number of run breaks
// (s[i] != s[i-1]+1) for i in [1, 1+w*k), where w is the vector width in
// values (16 for AVX2, 32 for AVX-512) and k = (len(s)-1)/w, i.e. full
// vectors only. They may return a partial count once 1+breaks exceeds limit,
// and return -1 if s is not sorted and deduplicated there.

//go:noescape
func _arrayRunBreaksAVX2(s []uint16, limit int) int

//go:noescape
func _arrayRunBreaksAVX512(s []uint16, limit int) int

// useAVX512ArrayRuns selects the AVX-512 implementation, which needs
// AVX512BW for 16-bit lanes. x/sys/cpu verifies operating-system support for
// the ZMM state and honors GODEBUG=cpu.avx512bw=off.
var useAVX512ArrayRuns = cpu.X86.HasAVX512F && cpu.X86.HasAVX512BW

// arrayNumberOfRunsUpTo returns the number of runs of sorted deduplicated s,
// but may stop counting and return a partial count once it exceeds limit.
// It panics if the counted part of s is not sorted and deduplicated.
func arrayNumberOfRunsUpTo(s []uint16, limit int) int {
	if len(s) == 0 {
		return 0
	}
	var breaks, width int
	switch {
	case useAVX512ArrayRuns && len(s) > 32:
		breaks, width = _arrayRunBreaksAVX512(s, limit), 32
	case useAVX2 && len(s) > 16:
		breaks, width = _arrayRunBreaksAVX2(s, limit), 16
	default:
		return arrayNumberOfRunsUpToGo(s, 1, 1, limit)
	}
	if breaks < 0 {
		// not sorted or deduplicated: the full scalar count panics
		return arrayNumberOfRunsUpToGo(s, 1, 1, math.MaxInt)
	}
	runs := 1 + breaks
	if runs > limit {
		return runs
	}
	return arrayNumberOfRunsUpToGo(s, 1+(len(s)-1)/width*width, runs, limit)
}
