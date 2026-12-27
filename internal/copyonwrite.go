package internal

// The roaring package sets these functions for the roaring64 package. Their
// bitmaps have type *roaring.Bitmap, which this package cannot import.
var (
	// MarkShared marks all the containers of a bitmap as needing copy-on-write.
	MarkShared func(rb any)

	// CloneShared returns a copy of a bitmap, with copy-on-write enabled, without
	// modifying the bitmap. The copy shares the containers that are marked as needing
	// copy-on-write, it has its own copy of the others.
	CloneShared func(rb any) any

	// RunOptimizeShared is like RunOptimize, but it does not modify the bitmap. If a
	// container changes, it returns a new bitmap, otherwise it returns the bitmap itself.
	// If frozen is true, nobody modifies the bitmap from then on: the new bitmap shares
	// the containers that do not change, and marks them as needing copy-on-write. If
	// frozen is false, it does so only for those that are already marked in the bitmap,
	// and it has its own copy of the others.
	RunOptimizeShared func(rb any, frozen bool) any
)
