package roaring64

import (
	"encoding/binary"
	"errors"
	"fmt"

	"github.com/RoaringBitmap/roaring/v2"
	"github.com/RoaringBitmap/roaring/v2/internal"
)

// minSerializedBucketSize is the size in bytes of the smallest serialized bucket
// that is not empty: a key, and a 32-bit bitmap with a single value. The shortest
// one has the header for bitmaps with run containers (4 bytes for the cookie, 1
// for the flags, 4 for the key and the cardinality), but an array container.
const minSerializedBucketSize = 4 + 9 + 2

// serializedBucket is a 32-bit bitmap within a serialized 64-bit bitmap.
type serializedBucket struct {
	key uint32
	pos int // where the 32-bit bitmap starts in the buffer
}

// validateSerialized validates a whole serialized bitmap. It returns the buckets
// and the number of bytes used. It accepts the buffers for which ReadFrom
// followed by Validate succeeds, and no others.
func validateSerialized(buf []byte) ([]serializedBucket, int, error) {
	if len(buf) < 8 {
		return nil, 0, fmt.Errorf("malformed bitmap: truncated bucket count (%d bytes)", len(buf))
	}
	size := binary.LittleEndian.Uint64(buf)
	pos := 8
	// this also bounds the memory allocated below
	if size > uint64(len(buf)-pos)/minSerializedBucketSize {
		return nil, 0, fmt.Errorf("malformed bitmap: %d bytes are not enough for %d buckets", len(buf), size)
	}
	buckets := make([]serializedBucket, size)
	for i := range buckets {
		if len(buf)-pos < 4 {
			return nil, 0, fmt.Errorf("malformed bitmap: truncated key #%d", i)
		}
		key := binary.LittleEndian.Uint32(buf[pos:])
		pos += 4
		if i > 0 && key <= buckets[i-1].key {
			return nil, 0, ErrKeySortOrder
		}
		buckets[i] = serializedBucket{key: key, pos: pos}
		n, containers, err := internal.ValidateSerialized(buf[pos:])
		if err != nil {
			return nil, 0, fmt.Errorf("invalid bitmap for key #%d: %w", i, err)
		}
		if containers == 0 {
			return nil, 0, errors.New("empty container")
		}
		pos += n
	}
	return buckets, pos, nil
}

// OrFromBuffer computes the union of rb and the serialized bitmap in buf, in the
// format of WriteTo, storing the result in rb and returning the exact number of
// bytes consumed from buf. It does not create a temporary bitmap.
//
// OrFromBuffer validates its input in full before it modifies rb: it accepts the
// inputs for which ReadFrom followed by Validate succeeds, and no others. If buf
// is truncated or invalid, OrFromBuffer returns (0, err) and leaves rb unchanged.
// It is therefore safe to use with untrusted inputs, and there is no need to call
// Validate afterwards, provided that rb was valid to begin with and that buf is
// not modified during the call.
//
// OrFromBuffer does not modify buf and retains no references to it.
func (rb *Bitmap) OrFromBuffer(buf []byte) (int64, error) {
	buckets, consumed, err := validateSerialized(buf)
	if err != nil {
		return 0, err
	}
	rb.highlowcontainer.orFromBuckets(buf, buckets)
	return int64(consumed), nil
}

func (ra *roaringArray64) orFromBuckets(buf []byte, buckets []serializedBucket) {
	pos := 0
	for i, b := range buckets {
		if pos < len(ra.keys) && ra.keys[pos] < b.key {
			pos = ra.advanceUntil(b.key, pos)
		}
		if pos == len(ra.keys) {
			ra.appendBuckets(buf, buckets[i:])
			return
		}
		if ra.keys[pos] != b.key {
			ra.mergeBuckets(buf, buckets[i:], pos, pos, internal.OrSerialized)
			return
		}
		internal.OrSerialized(ra.getContainerToMerge(pos), buf[b.pos:])
		pos++
	}
}

// getContainerToMerge returns the container at index i, to be modified by an
// operation with a bucket. It is like getWritableContainerAtIndex, but if the
// container is shared, its own containers are copied only if they are modified.
// That requires that nobody modifies the shared container, which the caller can do
// if it is borrowed: it is then copied in full. We cannot mark its containers as
// needing copy-on-write instead: other goroutines may be reading it.
func (ra *roaringArray64) getContainerToMerge(i int) *roaring.Bitmap {
	if ra.isBorrowed(i) {
		return ra.getWritableContainerAtIndex(i)
	}
	if ra.needCopyOnWrite[i] {
		ra.containers[i] = internal.ShareContainers(ra.containers[i]).(*roaring.Bitmap)
		ra.needCopyOnWrite[i] = false
	}
	return ra.containers[i]
}

// appendBuckets appends copies of the buckets.
func (ra *roaringArray64) appendBuckets(buf []byte, buckets []serializedBucket) {
	for _, b := range buckets {
		c := roaring.NewBitmap()
		internal.OrSerialized(c, buf[b.pos:])
		ra.appendContainer(b.key, c, false)
	}
}

// mergeBuckets finishes an in-place operation in a single linear pass, once a
// bucket must be inserted before the last key of ra or removed. The first dst
// containers of ra are final, and those from pos on are not processed yet.
// Containers with the key of a bucket are merged with combine, and dropped if the
// result is empty.
func (ra *roaringArray64) mergeBuckets(buf []byte, buckets []serializedBucket, dst, pos int, combine func(rb any, buf []byte)) {
	total := dst + len(ra.keys) - pos + len(buckets)
	merged := roaringArray64{
		keys:            append(make([]uint32, 0, total), ra.keys[:dst]...),
		containers:      append(make([]*roaring.Bitmap, 0, total), ra.containers[:dst]...),
		needCopyOnWrite: append(make([]bool, 0, total), ra.needCopyOnWrite[:dst]...),
		copyOnWrite:     ra.copyOnWrite,
		borrowed:        ra.borrowed,
	}
	for i, b := range buckets {
		for ; pos < len(ra.keys) && ra.keys[pos] < b.key; pos++ {
			merged.appendContainer(ra.keys[pos], ra.containers[pos], ra.needCopyOnWrite[pos])
		}
		if pos < len(ra.keys) && ra.keys[pos] == b.key {
			c := ra.getContainerToMerge(pos)
			combine(c, buf[b.pos:])
			if !c.IsEmpty() {
				merged.appendContainer(b.key, c, false)
			}
			pos++
		} else {
			merged.appendBuckets(buf, buckets[i:i+1])
		}
	}
	for ; pos < len(ra.keys); pos++ {
		merged.appendContainer(ra.keys[pos], ra.containers[pos], ra.needCopyOnWrite[pos])
	}
	*ra = merged
}

// AndFromBuffer computes the intersection of rb and the serialized bitmap in buf,
// in the format of WriteTo, storing the result in rb and returning the exact
// number of bytes consumed from buf. It does not create a temporary bitmap.
//
// Like OrFromBuffer, it validates its input in full before it modifies rb, and it
// retains no references to buf: see OrFromBuffer for details.
func (rb *Bitmap) AndFromBuffer(buf []byte) (int64, error) {
	buckets, consumed, err := validateSerialized(buf)
	if err != nil {
		return 0, err
	}
	rb.highlowcontainer.andFromBuckets(buf, buckets)
	return int64(consumed), nil
}

func (ra *roaringArray64) andFromBuckets(buf []byte, buckets []serializedBucket) {
	pos, dst := 0, 0
	for _, b := range buckets {
		if pos < len(ra.keys) && ra.keys[pos] < b.key {
			pos = ra.advanceUntil(b.key, pos)
		}
		if pos == len(ra.keys) {
			break
		}
		if ra.keys[pos] != b.key {
			continue
		}
		c := ra.getContainerToMerge(pos)
		internal.AndSerialized(c, buf[b.pos:])
		if !c.IsEmpty() {
			ra.replaceKeyAndContainerAtIndex(dst, b.key, c, false)
			dst++
		}
		pos++
	}
	ra.resize(dst)
}

// AndNotFromBuffer computes the difference between rb and the serialized bitmap
// in buf, in the format of WriteTo, storing the result in rb and returning the
// exact number of bytes consumed from buf. It does not create a temporary bitmap.
//
// Like OrFromBuffer, it validates its input in full before it modifies rb, and it
// retains no references to buf: see OrFromBuffer for details.
func (rb *Bitmap) AndNotFromBuffer(buf []byte) (int64, error) {
	buckets, consumed, err := validateSerialized(buf)
	if err != nil {
		return 0, err
	}
	rb.highlowcontainer.andNotFromBuckets(buf, buckets)
	return int64(consumed), nil
}

func (ra *roaringArray64) andNotFromBuckets(buf []byte, buckets []serializedBucket) {
	pos, dst := 0, 0
	for _, b := range buckets {
		if pos < len(ra.keys) && ra.keys[pos] < b.key {
			next := ra.advanceUntil(b.key, pos)
			ra.moveContainers(dst, pos, next)
			dst += next - pos
			pos = next
		}
		if pos == len(ra.keys) {
			break
		}
		if ra.keys[pos] != b.key {
			continue
		}
		c := ra.getContainerToMerge(pos)
		internal.AndNotSerialized(c, buf[b.pos:])
		if !c.IsEmpty() {
			ra.replaceKeyAndContainerAtIndex(dst, b.key, c, false)
			dst++
		}
		pos++
	}
	ra.moveContainers(dst, pos, len(ra.keys))
	ra.resize(dst + len(ra.keys) - pos)
}

// moveContainers moves the containers in [begin, end) to dst, which must not
// exceed begin.
func (ra *roaringArray64) moveContainers(dst, begin, end int) {
	if dst == begin {
		return
	}
	copy(ra.keys[dst:], ra.keys[begin:end])
	copy(ra.containers[dst:], ra.containers[begin:end])
	copy(ra.needCopyOnWrite[dst:], ra.needCopyOnWrite[begin:end])
}

// XorFromBuffer computes the symmetric difference of rb and the serialized bitmap
// in buf, in the format of WriteTo, storing the result in rb and returning the
// exact number of bytes consumed from buf. It does not create a temporary bitmap.
//
// Like OrFromBuffer, it validates its input in full before it modifies rb, and it
// retains no references to buf: see OrFromBuffer for details.
func (rb *Bitmap) XorFromBuffer(buf []byte) (int64, error) {
	buckets, consumed, err := validateSerialized(buf)
	if err != nil {
		return 0, err
	}
	rb.highlowcontainer.xorFromBuckets(buf, buckets)
	return int64(consumed), nil
}

func (ra *roaringArray64) xorFromBuckets(buf []byte, buckets []serializedBucket) {
	pos := 0
	for i, b := range buckets {
		if pos < len(ra.keys) && ra.keys[pos] < b.key {
			pos = ra.advanceUntil(b.key, pos)
		}
		if pos == len(ra.keys) {
			ra.appendBuckets(buf, buckets[i:])
			return
		}
		if ra.keys[pos] != b.key {
			ra.mergeBuckets(buf, buckets[i:], pos, pos, internal.XorSerialized)
			return
		}
		c := ra.getContainerToMerge(pos)
		internal.XorSerialized(c, buf[b.pos:])
		if c.IsEmpty() {
			// drop the container at pos
			ra.mergeBuckets(buf, buckets[i+1:], pos, pos+1, internal.XorSerialized)
			return
		}
		pos++
	}
}
