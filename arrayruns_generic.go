//go:build (!amd64 && !arm64) || appengine
// +build !amd64,!arm64 appengine

package roaring

// arrayNumberOfRunsUpTo returns the number of runs of sorted deduplicated s,
// but may stop counting and return a partial count once it exceeds limit.
// It panics if the counted part of s is not sorted and deduplicated.
func arrayNumberOfRunsUpTo(s []uint16, limit int) int {
	if len(s) == 0 {
		return 0
	}
	return arrayNumberOfRunsUpToGo(s, 1, 1, limit)
}
