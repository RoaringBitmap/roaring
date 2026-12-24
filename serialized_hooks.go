package roaring

import (
	"slices"

	"github.com/RoaringBitmap/roaring/v2/internal"
)

func init() {
	internal.ValidateSerialized = func(buf []byte) (size, containers int, err error) {
		hdr, err := parseBuffer(buf, false)
		return hdr.consumed, hdr.size, err
	}
	internal.ShareContainers = func(rb any) any {
		ra := &rb.(*Bitmap).highlowcontainer
		shared := &Bitmap{highlowcontainer: roaringArray{
			keys:            slices.Clone(ra.keys),
			containers:      slices.Clone(ra.containers),
			needCopyOnWrite: make([]bool, len(ra.keys)),
			copyOnWrite:     ra.copyOnWrite,
		}}
		shared.highlowcontainer.markAllAsNeedingCopyOnWrite()
		return shared
	}
	internal.OrSerialized = func(rb any, buf []byte) {
		mustSucceed(rb.(*Bitmap).highlowcontainer.orFromBuffer(buf, true))
	}
	internal.AndSerialized = func(rb any, buf []byte) {
		mustSucceed(rb.(*Bitmap).highlowcontainer.andFromBuffer(buf, true))
	}
	internal.AndNotSerialized = func(rb any, buf []byte) {
		mustSucceed(rb.(*Bitmap).highlowcontainer.andNotFromBuffer(buf, true))
	}
	internal.XorSerialized = func(rb any, buf []byte) {
		mustSucceed(rb.(*Bitmap).highlowcontainer.xorFromBuffer(buf, true))
	}
}

// mustSucceed panics if an operation with a validated buffer fails: the buffer
// was not validated, or it was modified since.
func mustSucceed(_ int64, err error) {
	if err != nil {
		panic(err)
	}
}
