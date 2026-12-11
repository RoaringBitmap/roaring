//go:build (386 && !appengine) || (amd64 && !appengine) || (arm && !appengine) || (arm64 && !appengine) || (ppc64le && !appengine) || (mipsle && !appengine) || (mips64le && !appengine) || (mips64p32le && !appengine) || (wasm && !appengine)

package roaring64

import (
	"testing"

	"github.com/RoaringBitmap/roaring/v2"
	"github.com/stretchr/testify/require"
)

func TestCloneCOWContainersSharedInner(t *testing.T) {
	src := roaring.BitmapOf(1, 7)
	data, err := src.Freeze()
	require.NoError(t, err)
	view := roaring.New()
	require.NoError(t, view.FrozenView(data))
	// A clone of a frozen view has copy-on-write enabled and is modifiable.
	rb := Roaring32AsRoaring64(view.Clone())
	rb.SetCopyOnWrite(true)
	sibling := rb.Clone()

	rb.CloneCopyOnWriteContainers()
	rb.Add(2 << 16)
	require.False(t, sibling.Contains(2<<16), "detaching a bitmap broke copy-on-write isolation")
	require.True(t, view.Equals(src))
	sibling.CloneCopyOnWriteContainers()
	for i := range data {
		data[i] = 0xff
	}
	require.NoError(t, rb.Validate())
	require.Equal(t, []uint64{1, 7, 2 << 16}, rb.ToArray())
	require.NoError(t, sibling.Validate())
	require.Equal(t, []uint64{1, 7}, sibling.ToArray())
}
