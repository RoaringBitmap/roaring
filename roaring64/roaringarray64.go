package roaring64

import (
	"errors"

	"github.com/RoaringBitmap/roaring/v2"
	"github.com/RoaringBitmap/roaring/v2/internal"
)

type roaringArray64 struct {
	keys            []uint32
	containers      []*roaring.Bitmap
	needCopyOnWrite []bool
	copyOnWrite     bool
	// borrowed is true if the container with key 0 may be a 32-bit bitmap that the
	// caller can still modify (see Roaring32AsRoaring64), even with needCopyOnWrite
	// set. The other containers are never borrowed.
	borrowed bool
}

var (
	// ErrKeySortOrder reports that container keys are out of order.
	ErrKeySortOrder = errors.New("keys were out of order")
	// ErrCardinalityConstraint reports inconsistent array cardinality metadata.
	ErrCardinalityConstraint = errors.New("size of arrays was not coherent")
)

// runOptimize compresses the element containers to minimize space consumed.
// Another bitmap, possibly used by another goroutine, may hold the containers that
// need copy-on-write. We do not modify them: if there is something to optimize, we
// replace them with an optimized copy. The caller can still modify a borrowed
// container, so that the copy cannot share its containers.
func (ra *roaringArray64) runOptimize() {
	for i, c := range ra.containers {
		if !ra.needCopyOnWrite[i] {
			c.RunOptimize()
		} else if optimized := internal.RunOptimizeShared(c, !ra.isBorrowed(i)).(*roaring.Bitmap); optimized != c {
			ra.replaceSharedContainer(i, optimized)
		}
	}
}

// isBorrowed returns true if the caller may still modify the container at index i.
func (ra *roaringArray64) isBorrowed(i int) bool {
	return ra.borrowed && ra.keys[i] == 0
}

func (ra *roaringArray64) appendContainer(key uint32, value *roaring.Bitmap, mustCopyOnWrite bool) {
	ra.keys = append(ra.keys, key)
	ra.containers = append(ra.containers, value)
	ra.needCopyOnWrite = append(ra.needCopyOnWrite, mustCopyOnWrite)
}

func (ra *roaringArray64) appendWithoutCopy(sa roaringArray64, startingindex int) {
	mustCopyOnWrite := sa.needCopyOnWrite[startingindex]
	ra.borrowed = ra.borrowed || sa.borrowed
	ra.appendContainer(sa.keys[startingindex], sa.containers[startingindex], mustCopyOnWrite)
}

func (ra *roaringArray64) appendCopy(sa roaringArray64, startingindex int) {
	// cow only if the two request it, or if we already have a lightweight copy
	copyonwrite := (ra.copyOnWrite && sa.copyOnWrite) || sa.needsCopyOnWrite(startingindex)
	if !copyonwrite {
		// since there is no copy-on-write, we need to clone the container (this is important)
		ra.appendContainer(sa.keys[startingindex], sa.cloneContainerAtIndex(startingindex), copyonwrite)
	} else {
		if !sa.needsCopyOnWrite(startingindex) {
			sa.setNeedsCopyOnWrite(startingindex)
		}
		ra.appendContainer(sa.keys[startingindex], sa.cloneContainerAtIndex(startingindex), copyonwrite)
	}
}

func (ra *roaringArray64) appendWithoutCopyMany(sa roaringArray64, startingindex, end int) {
	for i := startingindex; i < end; i++ {
		ra.appendWithoutCopy(sa, i)
	}
}

func (ra *roaringArray64) appendCopyMany(sa roaringArray64, startingindex, end int) {
	for i := startingindex; i < end; i++ {
		ra.appendCopy(sa, i)
	}
}

func (ra *roaringArray64) appendCopiesUntil(sa roaringArray64, stoppingKey uint32) {
	// cow only if the two request it, or if we already have a lightweight copy
	copyonwrite := ra.copyOnWrite && sa.copyOnWrite
	ra.borrowed = ra.borrowed || sa.borrowed

	for i := 0; i < sa.size(); i++ {
		if sa.keys[i] >= stoppingKey {
			break
		}
		thiscopyonewrite := copyonwrite || sa.needsCopyOnWrite(i)
		if thiscopyonewrite {
			ra.appendContainer(sa.keys[i], sa.containers[i], thiscopyonewrite)
			if !sa.needsCopyOnWrite(i) {
				sa.setNeedsCopyOnWrite(i)
			}

		} else {
			// since there is no copy-on-write, we need to clone the container (this is important)
			ra.appendContainer(sa.keys[i], sa.containers[i].Clone(), thiscopyonewrite)
		}
	}
}

func (ra *roaringArray64) appendCopiesAfter(sa roaringArray64, beforeStart uint32) {
	// cow only if the two request it, or if we already have a lightweight copy
	copyonwrite := ra.copyOnWrite && sa.copyOnWrite
	ra.borrowed = ra.borrowed || sa.borrowed

	startLocation := sa.getIndex(beforeStart)
	if startLocation >= 0 {
		startLocation++
	} else {
		startLocation = -startLocation - 1
	}

	for i := startLocation; i < sa.size(); i++ {
		thiscopyonewrite := copyonwrite || sa.needsCopyOnWrite(i)
		if thiscopyonewrite {
			ra.appendContainer(sa.keys[i], sa.containers[i], thiscopyonewrite)
			if !sa.needsCopyOnWrite(i) {
				sa.setNeedsCopyOnWrite(i)
			}
		} else {
			// since there is no copy-on-write, we need to clone the container (this is important)
			ra.appendContainer(sa.keys[i], sa.containers[i].Clone(), thiscopyonewrite)
		}
	}
}

func (ra *roaringArray64) removeIndexRange(begin, end int) {
	if end <= begin {
		return
	}

	r := end - begin

	copy(ra.keys[begin:], ra.keys[end:])
	copy(ra.containers[begin:], ra.containers[end:])
	copy(ra.needCopyOnWrite[begin:], ra.needCopyOnWrite[end:])

	ra.resize(len(ra.keys) - r)
}

func (ra *roaringArray64) resize(newsize int) {
	for k := newsize; k < len(ra.containers); k++ {
		ra.keys[k] = 0
		ra.needCopyOnWrite[k] = false
		ra.containers[k] = nil
	}

	ra.keys = ra.keys[:newsize]
	ra.containers = ra.containers[:newsize]
	ra.needCopyOnWrite = ra.needCopyOnWrite[:newsize]
	if newsize == 0 {
		ra.borrowed = false
	}
}

// reserveForRead empties ra before deserializing size buckets into it. The
// preallocation is capped so that a corrupt header claiming billions of buckets
// costs nothing until the buckets actually show up.
func (ra *roaringArray64) reserveForRead(size uint64) {
	ra.resize(0)
	if size > 1024 {
		size = 1024
	}
	if uint64(cap(ra.keys)) < size {
		ra.keys = make([]uint32, 0, size)
	}
	if uint64(cap(ra.containers)) < size {
		ra.containers = make([]*roaring.Bitmap, 0, size)
	}
	if uint64(cap(ra.needCopyOnWrite)) < size {
		ra.needCopyOnWrite = make([]bool, 0, size)
	}
}

func (ra *roaringArray64) clear() {
	ra.resize(0)
	ra.copyOnWrite = false
}

func (ra *roaringArray64) clone() *roaringArray64 {
	sa := roaringArray64{}
	sa.copyOnWrite = ra.copyOnWrite

	// this is where copyOnWrite is used.
	if ra.copyOnWrite {
		sa.borrowed = ra.borrowed
		sa.keys = make([]uint32, len(ra.keys))
		copy(sa.keys, ra.keys)
		sa.containers = make([]*roaring.Bitmap, len(ra.containers))
		copy(sa.containers, ra.containers)
		sa.needCopyOnWrite = make([]bool, len(ra.needCopyOnWrite))

		ra.markAllAsNeedingCopyOnWrite()
		copy(sa.needCopyOnWrite, ra.needCopyOnWrite)

		// sa.needCopyOnWrite is shared
	} else {
		// make a full copy

		sa.keys = make([]uint32, len(ra.keys))
		copy(sa.keys, ra.keys)

		sa.containers = make([]*roaring.Bitmap, len(ra.containers))
		for i := range sa.containers {
			sa.containers[i] = ra.cloneContainerAtIndex(i)
		}

		sa.needCopyOnWrite = make([]bool, len(ra.needCopyOnWrite))
	}
	return &sa
}

// clone all containers which have needCopyOnWrite set to true
// This can be used to make sure it is safe to munmap a []byte
// that the roaring array may still have a reference to.
func (ra *roaringArray64) cloneCopyOnWriteContainers() {
	for i, needCopyOnWrite := range ra.needCopyOnWrite {
		if needCopyOnWrite {
			ra.replaceSharedContainer(i, ra.cloneContainerAtIndex(i))
		}
		// Even an unshared bucket may contain buffer-backed containers.
		ra.containers[i].CloneCopyOnWriteContainers()
	}
}

// unused function:
// func (ra *roaringArray64) containsKey(x uint32) bool {
//	return (ra.binarySearch(0, int64(len(ra.keys)), x) >= 0)
// }

func (ra *roaringArray64) getContainer(x uint32) *roaring.Bitmap {
	i := ra.binarySearch(0, int64(len(ra.keys)), x)
	if i < 0 {
		return nil
	}
	return ra.containers[i]
}

func (ra *roaringArray64) getContainerForContains(x uint32) *roaring.Bitmap {
	keys := ra.keys
	low, high := 0, len(keys)
	for high-low > 16 {
		middle := int(uint(low+high) >> 1)
		if keys[middle] < x {
			low = middle + 1
		} else {
			high = middle
		}
	}
	for low < high && keys[low] < x {
		low++
	}
	if low < len(keys) && keys[low] == x {
		return ra.containers[low]
	}
	return nil
}

func (ra *roaringArray64) getContainerAtIndex(i int) *roaring.Bitmap {
	return ra.containers[i]
}

func (ra *roaringArray64) getWritableContainerAtIndex(i int) *roaring.Bitmap {
	if ra.needCopyOnWrite[i] {
		ra.replaceSharedContainer(i, ra.cloneContainerAtIndex(i))
	}
	return ra.containers[i]
}

// replaceSharedContainer replaces the container at index i, which needs copy-on-write,
// with a copy that only ra holds. The copy is therefore not borrowed.
func (ra *roaringArray64) replaceSharedContainer(i int, c *roaring.Bitmap) {
	if ra.isBorrowed(i) {
		ra.borrowed = false
	}
	ra.containers[i] = c
	ra.needCopyOnWrite[i] = false
}

// cloneContainerAtIndex returns a copy of the container at index i. If the
// container is shared, other goroutines may be using it through another bitmap,
// so it must not be modified. Its Clone method does modify it when it uses
// copy-on-write: it marks its own containers as shared.
func (ra *roaringArray64) cloneContainerAtIndex(i int) *roaring.Bitmap {
	c := ra.containers[i]
	if !ra.needCopyOnWrite[i] || !c.GetCopyOnWrite() {
		return c.Clone()
	}
	// This shares the containers that are marked as shared: normally all of them,
	// since setNeedsCopyOnWrite marks them.
	return internal.CloneShared(c).(*roaring.Bitmap)
}

// orContainerAtIndex computes the union of the container at index i with the
// container of other at index j, in place, and returns it. Like
// cloneContainerAtIndex, it does not modify the container of other if it is shared.
func (ra *roaringArray64) orContainerAtIndex(i int, other *roaringArray64, j int) *roaring.Bitmap {
	c := ra.getWritableContainerAtIndex(i)
	if other.needCopyOnWrite[j] && c.GetCopyOnWrite() {
		// If both used copy-on-write, Or could mark containers of other as shared.
		c.SetCopyOnWrite(false)
		c.Or(other.containers[j])
		c.SetCopyOnWrite(true)
	} else {
		c.Or(other.containers[j])
	}
	return c
}

func (ra *roaringArray64) getIndex(x uint32) int {
	// before the binary search, we optimize for frequent cases
	size := len(ra.keys)
	if (size == 0) || (ra.keys[size-1] == x) {
		return size - 1
	}
	return ra.binarySearch(0, int64(size), x)
}

func (ra *roaringArray64) getKeyAtIndex(i int) uint32 {
	return ra.keys[i]
}

func (ra *roaringArray64) insertNewKeyValueAt(i int, key uint32, value *roaring.Bitmap) {
	ra.keys = append(ra.keys, 0)
	ra.containers = append(ra.containers, nil)

	copy(ra.keys[i+1:], ra.keys[i:])
	copy(ra.containers[i+1:], ra.containers[i:])

	ra.keys[i] = key
	ra.containers[i] = value

	ra.needCopyOnWrite = append(ra.needCopyOnWrite, false)
	copy(ra.needCopyOnWrite[i+1:], ra.needCopyOnWrite[i:])
	ra.needCopyOnWrite[i] = false
}

// mergeBulk finishes an in-place union (xor == false) or symmetric difference
// (xor == true) once the receiver's structure must change and continuing in
// place would shift the aligned suffix once per changed key -- quadratic when
// many keys are interleaved. It merges the two suffixes forward into fresh
// slices in a single pass instead. It mirrors roaringArray.mergeBulk in the
// root package.
//
// The change that triggers it is a source-only key that must be inserted, or
// (xor only) an aligned pair that cancelled to an empty container. dst is the
// write cursor: the prefix [0, dst) is already final and copied over unchanged.
// left/right are the receiver/source scan positions; the caller advances them
// past an already-consumed aligned-empty pair. For a union a source-only key is
// always inserted, so dst == left; the xor caller may pass dst < left to drop
// the emptied container.
func (ra *roaringArray64) mergeBulk(other *roaringArray64, dst, left, right int, xor bool) {
	length1 := ra.size()
	length2 := other.size()

	// First pass over the keys only: count the distinct keys of the two
	// suffixes, the exact result size for a union and a tight upper bound for
	// a xor, so the appends below never reallocate.
	distinct := 0
	l, r := left, right
	for l < length1 && r < length2 {
		if ra.keys[l] < other.keys[r] {
			l++
		} else if ra.keys[l] > other.keys[r] {
			r++
		} else {
			l++
			r++
		}
		distinct++
	}
	distinct += (length1 - l) + (length2 - r)
	total := dst + distinct
	keys := make([]uint32, dst, total)
	containers := make([]*roaring.Bitmap, dst, total)
	needCopyOnWrite := make([]bool, dst, total)
	copy(keys, ra.keys[:dst])
	copy(containers, ra.containers[:dst])
	copy(needCopyOnWrite, ra.needCopyOnWrite[:dst])

	for left < length1 && right < length2 {
		s1 := ra.keys[left]
		s2 := other.keys[right]
		if s1 < s2 {
			keys = append(keys, s1)
			containers = append(containers, ra.containers[left])
			needCopyOnWrite = append(needCopyOnWrite, ra.needCopyOnWrite[left])
			left++
		} else if s1 > s2 {
			// An interior source-only key: always cloned, so that later
			// receiver mutations cannot leak into the source.
			keys = append(keys, s2)
			containers = append(containers, other.cloneContainerAtIndex(right))
			needCopyOnWrite = append(needCopyOnWrite, false)
			right++
		} else {
			var c *roaring.Bitmap
			if xor {
				c = roaring.Xor(ra.containers[left], other.containers[right])
			} else {
				c = ra.orContainerAtIndex(left, other, right)
			}
			// The union of two non-empty containers is never empty, so this
			// only ever drops a container for xor.
			if !c.IsEmpty() {
				keys = append(keys, s1)
				containers = append(containers, c)
				needCopyOnWrite = append(needCopyOnWrite, false)
			}
			left++
			right++
		}
	}
	for ; left < length1; left++ {
		keys = append(keys, ra.keys[left])
		containers = append(containers, ra.containers[left])
		needCopyOnWrite = append(needCopyOnWrite, ra.needCopyOnWrite[left])
	}

	ra.keys = keys
	ra.containers = containers
	ra.needCopyOnWrite = needCopyOnWrite
	// The source keys left over are all past the receiver's last key: append
	// them as Or and Xor do for their trailing suffix.
	ra.appendCopyMany(*other, right, length2)
}

// openGap shifts the entries from index i onward by n positions, leaving n
// stale entries at i. The caller must overwrite them or remove them with
// removeIndexRange.
func (ra *roaringArray64) openGap(i, n int) {
	ra.keys = append(ra.keys, make([]uint32, n)...)
	ra.containers = append(ra.containers, make([]*roaring.Bitmap, n)...)
	ra.needCopyOnWrite = append(ra.needCopyOnWrite, make([]bool, n)...)
	copy(ra.keys[i+n:], ra.keys[i:])
	copy(ra.containers[i+n:], ra.containers[i:])
	copy(ra.needCopyOnWrite[i+n:], ra.needCopyOnWrite[i:])
}

func (ra *roaringArray64) remove(key uint32) bool {
	i := ra.binarySearch(0, int64(len(ra.keys)), key)
	if i >= 0 { // if a new key
		ra.removeAtIndex(i)
		return true
	}
	return false
}

func (ra *roaringArray64) removeAtIndex(i int) {
	copy(ra.keys[i:], ra.keys[i+1:])
	copy(ra.containers[i:], ra.containers[i+1:])

	copy(ra.needCopyOnWrite[i:], ra.needCopyOnWrite[i+1:])

	ra.resize(len(ra.keys) - 1)
}

func (ra *roaringArray64) setContainerAtIndex(i int, c *roaring.Bitmap) {
	ra.containers[i] = c
}

func (ra *roaringArray64) replaceKeyAndContainerAtIndex(i int, key uint32, c *roaring.Bitmap, mustCopyOnWrite bool) {
	ra.keys[i] = key
	ra.containers[i] = c
	ra.needCopyOnWrite[i] = mustCopyOnWrite
}

func (ra *roaringArray64) size() int {
	return len(ra.keys)
}

func (ra *roaringArray64) binarySearch(begin, end int64, ikey uint32) int {
	low := begin
	high := end - 1
	for low+16 <= high {
		middleIndex := low + (high-low)/2 // avoid overflow
		middleValue := ra.keys[middleIndex]

		if middleValue < ikey {
			low = middleIndex + 1
		} else if middleValue > ikey {
			high = middleIndex - 1
		} else {
			return int(middleIndex)
		}
	}
	for ; low <= high; low++ {
		val := ra.keys[low]
		if val >= ikey {
			if val == ikey {
				return int(low)
			}
			break
		}
	}
	return -int(low + 1)
}

func (ra *roaringArray64) equals(o interface{}) bool {
	srb, ok := o.(roaringArray64)
	if ok {

		if srb.size() != ra.size() {
			return false
		}
		for i, k := range ra.keys {
			if k != srb.keys[i] {
				return false
			}
		}

		for i, c := range ra.containers {
			if !c.Equals(srb.containers[i]) {
				return false
			}
		}
		return true
	}
	return false
}

func (ra *roaringArray64) hasRunCompression() bool {
	for _, c := range ra.containers {
		if c.HasRunCompression() {
			return true
		}
	}
	return false
}

/**
 * Find the smallest integer index strictly larger than pos such that array[index].key&gt;=min. If none can
 * be found, return size. Based on code by O. Kaser.
 *
 * @param min minimal value
 * @param pos index to exceed
 * @return the smallest index greater than pos such that array[index].key is at least as large as
 *         min, or size if it is not possible.
 */
func (ra *roaringArray64) advanceUntil(min uint32, pos int) int {
	lower := pos + 1

	if lower >= len(ra.keys) || ra.keys[lower] >= min {
		return lower
	}

	spansize := 1

	for lower+spansize < len(ra.keys) && ra.keys[lower+spansize] < min {
		spansize *= 2
	}
	var upper int
	if lower+spansize < len(ra.keys) {
		upper = lower + spansize
	} else {
		upper = len(ra.keys) - 1
	}

	if ra.keys[upper] == min {
		return upper
	}

	if ra.keys[upper] < min {
		// means
		// array
		// has no
		// item
		// >= min
		// pos = array.length;
		return len(ra.keys)
	}

	// we know that the next-smallest span was too small
	lower += (spansize >> 1)

	mid := 0
	for lower+1 != upper {
		mid = (lower + upper) >> 1
		if ra.keys[mid] == min {
			return mid
		} else if ra.keys[mid] < min {
			lower = mid
		} else {
			upper = mid
		}
	}
	return upper
}

func (ra *roaringArray64) markAllAsNeedingCopyOnWrite() {
	for i := range ra.needCopyOnWrite {
		if !ra.needCopyOnWrite[i] {
			ra.setNeedsCopyOnWrite(i)
		}
	}
}

func (ra *roaringArray64) needsCopyOnWrite(i int) bool {
	return ra.needCopyOnWrite[i]
}

// setNeedsCopyOnWrite records that the container at index i is shared. From then
// on, the container must not be modified. If it uses copy-on-write, we therefore
// mark its own containers as shared now, so that they can be shared later without
// modifying it (see cloneContainerAtIndex).
func (ra *roaringArray64) setNeedsCopyOnWrite(i int) {
	if c := ra.containers[i]; c.GetCopyOnWrite() {
		internal.MarkShared(c)
	}
	ra.needCopyOnWrite[i] = true
}

// should be dirt cheap
func (ra *roaringArray64) serializedSizeInBytes() uint64 {
	answer := uint64(8)
	for _, c := range ra.containers {
		answer += 4
		answer += c.GetSerializedSizeInBytes()
	}
	return answer
}

func (ra *roaringArray64) checkKeysSorted() bool {
	if len(ra.keys) == 0 || len(ra.keys) == 1 {
		return true
	}
	previous := ra.keys[0]
	for nextIdx := 1; nextIdx < len(ra.keys); nextIdx++ {
		next := ra.keys[nextIdx]
		if previous >= next {
			return false
		}
		previous = next

	}
	return true
}

// validate checks the referential integrity
// ensures len(keys) == len(containers), recurses and checks each container type
func (ra *roaringArray64) validate() error {
	if !ra.checkKeysSorted() {
		return ErrKeySortOrder
	}

	if len(ra.keys) != len(ra.containers) {
		return ErrCardinalityConstraint
	}

	if len(ra.keys) != len(ra.needCopyOnWrite) {
		return ErrCardinalityConstraint
	}

	for _, maps := range ra.containers {
		err := maps.Validate()
		if err != nil {
			return err
		}
		if maps.IsEmpty() {
			return errors.New("empty container")
		}
	}

	return nil
}
