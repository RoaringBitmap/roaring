//go:build !amd64 || appengine
// +build !amd64 appengine

package roaring

// On these targets useVectorFill is a compile-time constant false, so the
// branches that would reach these functions are eliminated and none of them is
// ever executed. They exist so that the shared call sites in bitmapcontainer.go
// and util.go compile. Each returns false, so that a caller that did reach one
// would fall back to its scalar loop.

func fillArrayVector(bitmap []uint64, container []uint16) bool {
	return false
}

func fillArraySkipVector(bitmap []uint64, container []uint16) bool {
	return false
}

func fillArrayANDVector(container []uint16, bitmap1, bitmap2 []uint64) bool {
	return false
}

func fillArrayANDNOTVector(container []uint16, bitmap1, bitmap2 []uint64) bool {
	return false
}

func fillArrayXORVector(container []uint16, bitmap1, bitmap2 []uint64) bool {
	return false
}
