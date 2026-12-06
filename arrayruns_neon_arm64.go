//go:build arm64 && !appengine
// +build arm64,!appengine

package roaring

import "math"

// _arrayRunBreaksNEON is implemented in arrayruns_neon_arm64.s. It returns
// the number of run breaks (s[i] != s[i-1]+1) for i in [1, 1+8*k), where
// k = (len(s)-1)/8, i.e. full 8-value vectors only. It may return a partial
// count once 1+breaks exceeds limit, and returns -1 if s is not sorted and
// deduplicated there.
//
//go:noescape
func _arrayRunBreaksNEON(s []uint16, limit int) int

// arrayNumberOfRunsUpTo returns the number of runs of sorted deduplicated s,
// but may stop counting and return a partial count once it exceeds limit.
// It panics if the counted part of s is not sorted and deduplicated.
func arrayNumberOfRunsUpTo(s []uint16, limit int) int {
	if len(s) == 0 {
		return 0
	}
	runs, i := 1, 1
	if useNEON && len(s) > 8 {
		breaks := _arrayRunBreaksNEON(s, limit)
		if breaks < 0 {
			// not sorted or deduplicated: the full scalar count panics
			return arrayNumberOfRunsUpToGo(s, 1, 1, math.MaxInt)
		}
		if runs += breaks; runs > limit {
			return runs
		}
		i += (len(s) - 1) / 8 * 8
	}
	return arrayNumberOfRunsUpToGo(s, i, runs, limit)
}
