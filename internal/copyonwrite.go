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
)
