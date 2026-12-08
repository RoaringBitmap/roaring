package roaring

import (
	"bytes"
	"testing"

	"github.com/stretchr/testify/require"
)

// The unions below return a new bitmap: it must not share a writable
// container with an input, nor write to a buffer that an input was read from.

func requireIsolated(t *testing.T, result, input *Bitmap, v uint32) {
	t.Helper()
	got := result.Clone()
	input.Add(v + 1)
	require.True(t, got.Equals(result), "mutating an input changed the result")
	before := input.Clone()
	result.Add(v)
	require.True(t, before.Equals(input), "mutating the result changed an input")
}

func TestHeapOrXorSingleInputIsolated(t *testing.T) {
	a := BitmapOf(1, 2, 3)
	requireIsolated(t, HeapOr(a), a, 10)
	a = BitmapOf(1, 2, 3)
	requireIsolated(t, HeapXor(a), a, 10)
}

func TestParHeapOrLoneContainerIsolated(t *testing.T) {
	a := BitmapOf(1, 2, 3)          // key 0, only in a
	b := BitmapOf(1<<16+1, 1<<16+2) // key 1
	requireIsolated(t, ParHeapOr(0, a, b), a, 10)
}

func TestParOrInsertedContainerIsolated(t *testing.T) {
	// a and b first fill key 1 of the chunk, then c inserts key 0 before it.
	a := BitmapOf(1<<16+1, 8<<16)
	b := BitmapOf(1<<16 + 2)
	c := BitmapOf(1, 2, 3)
	requireIsolated(t, ParOr(1, a, b, c), c, 10)
}

func TestParOrFullRunFromBufferIsolated(t *testing.T) {
	src := NewBitmap()
	src.AddRange(0, 1<<16) // full run container at key 0
	src.Add(8 << 16)
	src.RunOptimize()
	buf, err := src.ToBytes()
	require.NoError(t, err)
	orig := bytes.Clone(buf)
	a := NewBitmap()
	_, err = a.FromBuffer(buf)
	require.NoError(t, err)

	// c unions key 0 into the full run container a shares with its buffer.
	r := ParOr(1, a, BitmapOf(1<<16), BitmapOf(5))
	r.Remove(5)
	require.Equal(t, orig, buf, "mutating the result wrote to the input buffer")
	require.True(t, a.Contains(5))
}
