package roaring

import (
	"slices"

	"github.com/RoaringBitmap/roaring/v2/internal"
)

func init() {
	internal.MarkShared = func(rb any) {
		rb.(*Bitmap).highlowcontainer.markAllAsNeedingCopyOnWrite()
	}
	internal.CloneShared = func(rb any) any {
		ra := &rb.(*Bitmap).highlowcontainer
		answer := &Bitmap{highlowcontainer: roaringArray{
			keys:            slices.Clone(ra.keys),
			containers:      slices.Clone(ra.containers),
			needCopyOnWrite: slices.Clone(ra.needCopyOnWrite),
			copyOnWrite:     true,
		}}
		for i, shared := range ra.needCopyOnWrite {
			if !shared {
				answer.highlowcontainer.containers[i] = ra.containers[i].clone()
			}
		}
		return answer
	}
	internal.RunOptimizeShared = func(rb any, frozen bool) any {
		x := rb.(*Bitmap)
		optimized := x.highlowcontainer.runOptimizedCopy(frozen)
		if optimized == nil {
			return x
		}
		return &Bitmap{highlowcontainer: *optimized}
	}
}
