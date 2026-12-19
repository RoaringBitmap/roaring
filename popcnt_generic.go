//go:build (!amd64 && !arm64) || appengine
// +build !amd64,!arm64 appengine

package roaring

func popcntSlice(s []uint64) uint64 {
	return popcntSliceGo(s)
}

func popcntMaskSlice(s, m []uint64) uint64 {
	return popcntMaskSliceGo(s, m)
}

func popcntAndSlice(s, m []uint64) uint64 {
	return popcntAndSliceGo(s, m)
}

func popcntOrSlice(s, m []uint64) uint64 {
	return popcntOrSliceGo(s, m)
}

func popcntXorSlice(s, m []uint64) uint64 {
	return popcntXorSliceGo(s, m)
}

// hasPopcntRunStarts reports whether popcntRunStarts has a SIMD kernel; if not,
// numberOfRunsUpTo uses its pure-Go loop.
func hasPopcntRunStarts() bool {
	return false
}

func popcntRunStarts(s []uint64) uint64 {
	panic("popcntRunStarts needs a SIMD kernel")
}
