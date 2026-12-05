//go:build !amd64 || appengine
// +build !amd64 appengine

package roaring

const useVectorFill = false

// fillLeastSignificant16bitsVector is never called on these targets. It returns
// -1, so that a caller that did reach it would fall back to the scalar loop.
func fillLeastSignificant16bitsVector(bitmap []uint64, x []uint32, pos int, mask uint32) int {
	return -1
}

// fillLeastSignificant16bitsVectorUnchecked is never called on these targets.
// It delegates to the bounds-checked scalar loop.
func fillLeastSignificant16bitsVectorUnchecked(bitmap []uint64, x []uint32, pos int, mask uint32) int {
	return fillLeastSignificant16bitsScalar(bitmap, x, pos, mask)
}
