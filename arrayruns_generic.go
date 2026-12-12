//go:build (!amd64 && !arm64) || appengine
// +build !amd64,!arm64 appengine

package roaring

// arrayRunBreaks returns the number of run breaks (s[i] != s[i-1]+1) for i in
// [1, counted), counted by SIMD, or -1 if s[:counted] is not sorted and
// deduplicated. It may stop once 1+breaks exceeds limit.
func arrayRunBreaks(s []uint16, limit int) (breaks, counted int) {
	return 0, 1
}
