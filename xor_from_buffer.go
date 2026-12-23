package roaring

import (
	"encoding/binary"
	"slices"
)

func (ra *roaringArray) xorFromBuffer(buf []byte) (int64, error) {
	hdr, err := parseAndValidateBuffer(buf)
	if err != nil {
		return 0, err
	}
	ra.xorFromValidatedBuffer(buf, hdr)
	return int64(hdr.consumed), nil
}

// xorFromValidatedBuffer is xorFromBuffer for a buffer that was validated.
func (ra *roaringArray) xorFromValidatedBuffer(buf []byte, hdr parsedBufferHeader) {
	length1 := len(ra.keys)
	length2 := hdr.size
	pos1 := 0
	pos2 := 0
	dataPos := hdr.dataStart
	for pos1 < length1 && pos2 < length2 {
		key := binary.LittleEndian.Uint16(buf[hdr.descStart+pos2*4:])
		if ra.keys[pos1] < key {
			pos1 = ra.advanceUntil(key, pos1)
			if pos1 == length1 {
				break
			}
		}
		if ra.keys[pos1] > key {
			ra.mergeBulkFromBuffer(buf, hdr, pos1, pos1, pos2, dataPos, xorContainerWithBuffer)
			return
		}
		kind, card, payload, nextPos := nextSerializedContainer(buf, hdr.isRunBitmap, hdr.descStart, pos2, dataPos)
		dataPos = nextPos
		c, cow := xorContainerWithBuffer(ra.containers[pos1], ra.needCopyOnWrite[pos1], kind, card, payload)
		if c.isEmpty() {
			// drop the container at pos1
			ra.mergeBulkFromBuffer(buf, hdr, pos1, pos1+1, pos2+1, dataPos, xorContainerWithBuffer)
			return
		}
		ra.containers[pos1] = c
		ra.needCopyOnWrite[pos1] = cow
		pos1++
		pos2++
	}
	ra.appendFromBuffer(buf, hdr, pos2, dataPos)
}

// xorContainerWithBuffer returns the symmetric difference of c and a serialized
// container, and whether the result still needs copy-on-write. It modifies c
// unless cow is set, and the result holds no reference to payload.
//
// Beware that ixor may modify its argument, and thus the payload.
func xorContainerWithBuffer(c container, cow bool, kind contype, card int, payload []byte) (container, bool) {
	switch dst := c.(type) {
	case *arrayContainer:
		switch kind {
		case arrayContype:
			src := arrayContainer{content: byteSliceAsUint16Slice(payload)}
			return dst.xorArray(&src), false
		case bitmapContype:
			src := bitmapContainer{cardinality: card, bitmap: byteSliceAsUint64Slice(payload)}
			return src.xorArray(dst), false
		case run16Contype:
			src := runContainer16{iv: byteSliceAsInterval16Slice(payload)}
			return src.xorArrayRuns(dst, nil), false
		}
	case *bitmapContainer:
		if kind == bitmapContype {
			src := bitmapContainer{cardinality: card, bitmap: byteSliceAsUint64Slice(payload)}
			if cow {
				return dst.xorBitmap(&src), false
			}
			return dst.ixorBitmap(&src), false
		}
		if cow {
			dst = dst.clone().(*bitmapContainer)
		}
		switch kind {
		case arrayContype:
			src := arrayContainer{content: byteSliceAsUint16Slice(payload)}
			dst.flipValues(src.content)
		case run16Contype:
			src := runContainer16{iv: byteSliceAsInterval16Slice(payload)}
			dst.flipRuns(src.iv)
		}
		return dst.fitToCardinality(), false
	case *runContainer16:
		switch kind {
		case arrayContype:
			src := arrayContainer{content: byteSliceAsUint16Slice(payload)}
			if cow {
				return dst.xorArrayRuns(&src, nil), false
			}
			return dst.xorArrayRuns(&src, dst), false
		case bitmapContype:
			src := bitmapContainer{cardinality: card, bitmap: byteSliceAsUint64Slice(payload)}
			bc := src.clone().(*bitmapContainer)
			bc.flipRuns(dst.iv)
			return bc.fitToCardinality(), false
		case run16Contype:
			src := runContainer16{iv: byteSliceAsInterval16Slice(payload)}
			var scratch [runScratchSize]interval16
			return dst.replaceRuns(dst.xorInto(scratch[:0], &src), cow), false
		}
	}
	panic("unsupported container type")
}

// xorArrayRuns returns the symmetric difference of rc and ac. If reuse is not
// nil, the result may use its memory; reuse may be rc.
func (rc *runContainer16) xorArrayRuns(ac *arrayContainer, reuse *runContainer16) container {
	if len(rc.iv)+len(ac.content) <= runScratchSize {
		var scratch1, scratch2 [runScratchSize]interval16
		runs := runContainer16{iv: ac.appendRuns(scratch1[:0])}
		merged := rc.xorInto(scratch2[:0], &runs)
		if reuse != nil {
			return reuse.replaceRuns(merged, false)
		}
		return (&runContainer16{iv: slices.Clone(merged)}).toEfficientContainer()
	}
	bc := newBitmapContainerFromRun(rc)
	bc.flipValues(ac.content)
	return bc.fitToCardinality()
}

// xorInto appends the intervals of the symmetric difference of rc and b to m
// and returns the resulting slice.
//
// A value belongs to the result if an odd number of interval bounds precede it,
// counting the start and the end (exclusive) of each interval. The function goes
// through the bounds in order, and equal bounds cancel out.
func (rc *runContainer16) xorInto(m []interval16, b *runContainer16) []interval16 {
	const done = 2 * maxCapacity // greater than any bound
	bound := func(iv []interval16, i int) int {
		if i/2 >= len(iv) {
			return done
		}
		if i%2 == 0 {
			return int(iv[i/2].start)
		}
		return int(iv[i/2].last()) + 1
	}

	open := false // whether an interval starting at start is under construction
	start := 0
	i, j := 0, 0
	boundA, boundB := bound(rc.iv, 0), bound(b.iv, 0)
	for boundA != done || boundB != done {
		at := min(boundA, boundB)
		toggle := boundA != boundB
		if boundA == at {
			i++
			boundA = bound(rc.iv, i)
		}
		if boundB == at {
			j++
			boundB = bound(b.iv, j)
		}
		if !toggle {
			continue
		}
		if open {
			m = append(m, interval16{start: uint16(start), length: uint16(at - 1 - start)})
		}
		open = !open
		start = at
	}
	return m
}

// flipValues flips the bits at the given values, and updates the cardinality.
func (bc *bitmapContainer) flipValues(values []uint16) {
	for _, v := range values {
		word := bc.bitmap[v/64]
		bc.cardinality += 1 - 2*int(word>>(v%64)&1)
		bc.bitmap[v/64] = word ^ 1<<(v%64)
	}
}

// flipRuns flips the bits in the given intervals, and updates the cardinality.
func (bc *bitmapContainer) flipRuns(iv []interval16) {
	for i := range iv {
		flipBitmapRange(bc.bitmap, int(iv[i].start), int(iv[i].last())+1)
	}
	bc.cardinality = int(popcntSlice(bc.bitmap))
}

// fitToCardinality returns a container with the content of bc that is valid for
// its cardinality. Like Xor, it does not look for runs, except that a full
// container becomes a run container.
func (bc *bitmapContainer) fitToCardinality() container {
	if bc.isFull() {
		return newRunContainer16Range(0, MaxUint16)
	}
	if bc.cardinality <= arrayDefaultMaxSize {
		return bc.toArrayContainer()
	}
	return bc
}
