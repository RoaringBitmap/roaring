package roaring

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/RoaringBitmap/roaring/v2/internal"
)

func TestCloneShared(t *testing.T) {
	rb := BitmapOf(1, 1<<16, 2<<16, 3<<16)
	rb.SetCopyOnWrite(true)
	marks := rb.highlowcontainer.needCopyOnWrite
	marks[1], marks[3] = true, true
	before := slices.Clone(marks)

	c := internal.CloneShared(rb).(*Bitmap)
	assert.Equal(t, before, rb.highlowcontainer.needCopyOnWrite)
	assert.Equal(t, before, c.highlowcontainer.needCopyOnWrite)
	assert.True(t, c.GetCopyOnWrite())
	assert.True(t, c.Equals(rb))
	for i, shared := range before {
		assert.Equal(t, shared, rb.highlowcontainer.containers[i] == c.highlowcontainer.containers[i])
	}

	// changes to the copy do not reach the bitmap
	for i := uint32(0); i < 4; i++ {
		c.Add(i<<16 | 5)
	}
	c.Add(4 << 16)
	assert.Equal(t, []uint32{1, 1 << 16, 2 << 16, 3 << 16}, rb.ToArray())

	internal.MarkShared(rb)
	assert.NotContains(t, rb.highlowcontainer.needCopyOnWrite, false)
	assert.True(t, internal.CloneShared(NewBitmap()).(*Bitmap).IsEmpty())
}
