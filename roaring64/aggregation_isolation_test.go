package roaring64

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestParOrInsertedContainerIsolated(t *testing.T) {
	// a and b first fill key 1 of the chunk, then c inserts key 0 before it.
	a := BitmapOf(1<<32+1, 8<<32)
	b := BitmapOf(1<<32 + 2)
	c := BitmapOf(1, 2, 3)
	r := ParOr(1, a, b, c)

	c.Add(20)
	require.False(t, r.Contains(20), "mutating an input changed the result")
	r.Add(10)
	require.False(t, c.Contains(10), "mutating the result changed an input")
}
