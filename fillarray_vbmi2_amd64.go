//go:build amd64 && !appengine
// +build amd64,!appengine

package roaring

// Implemented in fillarray_vbmi2_amd64.s. Only called when useVectorFill (see
// fillbits_vbmi2_amd64.go) reports that the CPU can run them.
//
// Each returns false, without writing past the end of container, when the
// values do not fit in container. The caller then runs the scalar loop, which
// panics at the slice bound.

//go:noescape
func fillArrayVector(bitmap []uint64, container []uint16) bool

//go:noescape
func fillArraySkipVector(bitmap []uint64, container []uint16) bool

//go:noescape
func fillArrayANDVector(container []uint16, bitmap1, bitmap2 []uint64) bool

//go:noescape
func fillArrayANDNOTVector(container []uint16, bitmap1, bitmap2 []uint64) bool

//go:noescape
func fillArrayXORVector(container []uint16, bitmap1, bitmap2 []uint64) bool
