package roaring

import (
	"encoding/binary"
	"slices"
)

// runScratchSize is the number of intervals of the stack buffers in which the
// operations between a run container and a serialized container write their
// result, before copying it to a slice of the right size.
const runScratchSize = 256

func (ra *roaringArray) andFromBuffer(buf []byte) (int64, error) {
	hdr, err := parseAndValidateBuffer(buf)
	if err != nil {
		return 0, err
	}
	ra.andFromValidatedBuffer(buf, hdr)
	return int64(hdr.consumed), nil
}

// andFromValidatedBuffer is andFromBuffer for a buffer that was validated.
func (ra *roaringArray) andFromValidatedBuffer(buf []byte, hdr parsedBufferHeader) {
	length1 := len(ra.keys)
	pos1 := 0
	dst := 0
	dataPos := hdr.dataStart
	for pos2 := 0; pos2 < hdr.size && pos1 < length1; pos2++ {
		key := binary.LittleEndian.Uint16(buf[hdr.descStart+pos2*4:])
		kind, card, payload, nextPos := nextSerializedContainer(buf, hdr.isRunBitmap, hdr.descStart, pos2, dataPos)
		dataPos = nextPos
		if ra.keys[pos1] < key {
			pos1 = ra.advanceUntil(key, pos1)
			if pos1 == length1 {
				break
			}
		}
		if ra.keys[pos1] != key {
			continue
		}
		c, cow := intersectContainerWithBuffer(ra.containers[pos1], ra.needCopyOnWrite[pos1], kind, card, payload)
		if !c.isEmpty() {
			ra.replaceKeyAndContainerAtIndex(dst, key, c, cow)
			dst++
		}
		pos1++
	}
	ra.resize(dst)
}

// intersectContainerWithBuffer returns the intersection of c with a serialized
// container, and whether the result still needs copy-on-write. It modifies c
// unless cow is set, and the result holds no reference to payload.
func intersectContainerWithBuffer(c container, cow bool, kind contype, card int, payload []byte) (container, bool) {
	switch dst := c.(type) {
	case *arrayContainer:
		switch kind {
		case arrayContype:
			src := arrayContainer{content: byteSliceAsUint16Slice(payload)}
			if cow {
				return dst.andArray(&src), false
			}
			return dst.iandArray(&src), false
		case bitmapContype:
			src := bitmapContainer{cardinality: card, bitmap: byteSliceAsUint64Slice(payload)}
			if cow {
				return dst.andBitmap(&src), false
			}
			return dst.iandBitmap(&src), false
		case run16Contype:
			src := runContainer16{iv: byteSliceAsInterval16Slice(payload)}
			if src.isFull() {
				return dst, cow
			}
			if cow {
				return src.andArray(dst), false
			}
			return dst.iandRun16(&src), false
		}
	case *bitmapContainer:
		switch kind {
		case arrayContype:
			src := arrayContainer{content: byteSliceAsUint16Slice(payload)}
			return dst.andArray(&src), false
		case bitmapContype:
			src := bitmapContainer{cardinality: card, bitmap: byteSliceAsUint64Slice(payload)}
			if cow {
				return dst.andBitmap(&src), false
			}
			return dst.iandBitmap(&src), false
		case run16Contype:
			src := runContainer16{iv: byteSliceAsInterval16Slice(payload)}
			if src.isFull() {
				return dst, cow
			}
			if cow {
				return newBitmapContainerFromRun(&src).iandBitmap(dst), false
			}
			return dst.iandRun16(&src), false
		}
	case *runContainer16:
		if dst.isFull() {
			return cloneContainerFromBuffer(kind, card, payload), false
		}
		switch kind {
		case arrayContype:
			src := arrayContainer{content: byteSliceAsUint16Slice(payload)}
			return dst.andArray(&src), false
		case bitmapContype:
			src := bitmapContainer{cardinality: card, bitmap: byteSliceAsUint64Slice(payload)}
			return newBitmapContainerFromRun(dst).iandBitmap(&src), false
		case run16Contype:
			src := runContainer16{iv: byteSliceAsInterval16Slice(payload)}
			if src.isFull() {
				return dst, cow
			}
			var scratch [runScratchSize]interval16
			return dst.replaceRuns(dst.intersectInto(scratch[:0], &src), cow), false
		}
	}
	panic("unsupported container type")
}

// iandRun16 computes the intersection in place.
func (ac *arrayContainer) iandRun16(rc *runContainer16) container {
	content := ac.content
	pos := 0
	i := 0
	for _, iv := range rc.iv {
		if i == len(content) {
			break
		}
		if content[i] < iv.start {
			i = advanceUntil(content, i, len(content), iv.start)
		}
		last := iv.last()
		for i < len(content) && content[i] <= last {
			content[pos] = content[i] // pos <= i
			pos++
			i++
		}
	}
	ac.content = content[:pos]
	return ac
}

// intersectInto appends the intervals of the intersection of rc and b to m and
// returns the resulting slice.
func (rc *runContainer16) intersectInto(m []interval16, b *runContainer16) []interval16 {
	i, j := 0, 0
	for i < len(rc.iv) && j < len(b.iv) {
		lastA, lastB := rc.iv[i].last(), b.iv[j].last()
		start := max(rc.iv[i].start, b.iv[j].start)
		last := min(lastA, lastB)
		if start <= last {
			m = append(m, interval16{start: start, length: last - start})
		}
		if lastA <= lastB {
			i++
		}
		if lastB <= lastA {
			j++
		}
	}
	return m
}

// replaceRuns returns an efficient container with the given intervals, which are
// copied. It reuses rc unless cow is set.
func (rc *runContainer16) replaceRuns(iv []interval16, cow bool) container {
	if cow {
		rc = &runContainer16{iv: slices.Clone(iv)}
	} else if len(iv) <= cap(rc.iv) {
		rc.iv = append(rc.iv[:0], iv...)
	} else {
		rc.iv = slices.Clone(iv)
	}
	return rc.toEfficientContainer()
}
