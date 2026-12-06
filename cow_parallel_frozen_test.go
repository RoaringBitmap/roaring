//go:build (386 && !appengine) || (amd64 && !appengine) || (arm && !appengine) || (arm64 && !appengine) || (ppc64le && !appengine) || (mipsle && !appengine) || (mips64le && !appengine) || (mips64p32le && !appengine) || (wasm && !appengine)
// +build 386,!appengine amd64,!appengine arm,!appengine arm64,!appengine ppc64le,!appengine mipsle,!appengine mips64le,!appengine mips64p32le,!appengine wasm,!appengine

package roaring

// The frozen view exists only for the little-endian serialization format, so its
// input kind carries the same build constraint.

import (
	"bytes"
	"testing"

	"github.com/stretchr/testify/require"
)

func frozenCowInputKind() cowInputKind {
	return cowInputKind{
		name:     "FrozenView",
		readOnly: true,
		build: func(t *testing.T, src *Bitmap) (*Bitmap, func(*testing.T)) {
			buf, err := src.Freeze()
			require.NoError(t, err)
			orig := bytes.Clone(buf)
			rb := New()
			require.NoError(t, rb.FrozenView(buf))
			return rb, func(t *testing.T) {
				require.True(t, bytes.Equal(orig, buf), "backing buffer modified")
			}
		},
	}
}

func TestFrozenViewAggregationsDoNotShareCopyOnWriteContainers(t *testing.T) {
	testAggregationIsolation(t, []cowInputKind{frozenCowInputKind()})
}
