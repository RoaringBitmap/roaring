//go:build amd64 && !appengine
// +build amd64,!appengine

package roaring

import "testing"

// TestArrayRunsAMD64 runs the array run tests with each implementation.
func TestArrayRunsAMD64(t *testing.T) {
	savedAVX2, savedAVX512 := useAVX2ArrayRuns, useAVX512ArrayRuns
	defer func() { useAVX2ArrayRuns, useAVX512ArrayRuns = savedAVX2, savedAVX512 }()
	for _, tc := range []struct {
		name         string
		avx2, avx512 bool
	}{{"scalar", false, false}, {"avx2", savedAVX2, false}, {"avx512", false, savedAVX512}} {
		useAVX2ArrayRuns, useAVX512ArrayRuns = tc.avx2, tc.avx512
		t.Run(tc.name+"/NumberOfRunsUpTo", TestArrayNumberOfRunsUpTo)
		t.Run(tc.name+"/RunBreaks", TestArrayRunBreaks)
		t.Run(tc.name+"/ToEfficientContainer", TestArrayToEfficientContainerRuns)
	}
}
