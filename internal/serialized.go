package internal

// These functions let the roaring64 package use the operations of the roaring
// package with serialized 32-bit bitmaps, without validating them again. The
// roaring package sets them when it is initialized. The parameter rb is always a
// *roaring.Bitmap, which this package cannot name.
var (
	// ValidateSerialized validates the 32-bit bitmap at the start of buf, as
	// roaring.Bitmap.Validate does after FromBuffer, and returns its size in
	// bytes and its number of containers.
	ValidateSerialized func(buf []byte) (size, containers int, err error)

	// ShareContainers returns a new *roaring.Bitmap with the containers of rb,
	// which it copies only when it modifies them. It does not modify rb, but the
	// containers of rb must not be modified afterwards.
	ShareContainers func(rb any) any

	// OrSerialized computes the union of rb with the 32-bit bitmap at the start
	// of buf, for which ValidateSerialized must have succeeded.
	OrSerialized func(rb any, buf []byte)

	// AndSerialized is like OrSerialized, for the intersection.
	AndSerialized func(rb any, buf []byte)

	// AndNotSerialized is like OrSerialized, for the difference.
	AndNotSerialized func(rb any, buf []byte)

	// XorSerialized is like OrSerialized, for the symmetric difference.
	XorSerialized func(rb any, buf []byte)
)
