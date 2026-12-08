//go:build amd64 && !appengine
// +build amd64,!appengine

package roaring

import "testing"

func TestArrayNumberOfRunsUpToAMD64(t *testing.T) {
	savedAVX2, savedAVX512 := useAVX2, useAVX512ArrayRuns
	defer func() { useAVX2, useAVX512ArrayRuns = savedAVX2, savedAVX512 }()
	for _, tc := range []struct {
		name         string
		avx2, avx512 bool
	}{{"scalar", false, false}, {"avx2", savedAVX2, false}, {"avx512", savedAVX2, savedAVX512}} {
		useAVX2, useAVX512ArrayRuns = tc.avx2, tc.avx512
		t.Run(tc.name, testArrayNumberOfRunsUpTo)
	}
}

func TestArrayRunBreaksAVX2(t *testing.T) {
	if !useAVX2 {
		t.Skip("AVX2 is not supported by CPU")
	}
	testArrayRunBreaksKernel(t, _arrayRunBreaksAVX2, 16, true)
}

func TestArrayRunBreaksAVX512(t *testing.T) {
	if !useAVX512ArrayRuns {
		t.Skip("AVX-512 (AVX512BW) is not supported by CPU")
	}
	testArrayRunBreaksKernel(t, _arrayRunBreaksAVX512, 32, true)
}
