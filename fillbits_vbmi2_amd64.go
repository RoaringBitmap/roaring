//go:build amd64 && !appengine
// +build amd64,!appengine

package roaring

import "golang.org/x/sys/cpu"

// fillLeastSignificant16bitsVector is implemented in fillbits_vbmi2_amd64.s.
// It is only called when useVectorFill reports that the CPU can run it.
//
// It returns the position after the last value written, or -1, without writing
// past the end of x, when the values do not fit in x. The caller then runs the
// scalar loop, which panics at the slice bound.
//
//go:noescape
func fillLeastSignificant16bitsVector(bitmap []uint64, x []uint32, pos int, mask uint32) int

// fillLeastSignificant16bitsVectorUnchecked is fillLeastSignificant16bitsVector
// without the bounds check, for callers that guarantee len(x)-pos >= 64*len(bitmap).
//
//go:noescape
func fillLeastSignificant16bitsVectorUnchecked(bitmap []uint64, x []uint32, pos int, mask uint32) int

// useVectorFill reports whether the assembly decoder may be used. It needs
// VPCOMPRESSB, that is AVX512_VBMI2 (Ice Lake and later, Zen 4 and later).
// x/sys/cpu also verifies that the operating system saves the opmask and ZMM
// state, and it honors GODEBUG=cpu.avx512vbmi2=off, so the vector path can be
// turned off at run time without rebuilding.
var useVectorFill = cpu.X86.HasAVX512VBMI2
