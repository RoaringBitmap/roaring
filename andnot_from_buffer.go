package roaring

import (
	"encoding/binary"
)

func (ra *roaringArray) andNotFromBuffer(buf []byte) (int64, error) {
	hdr, err := parseAndValidateBuffer(buf)
	if err != nil {
		return 0, err
	}
	ra.andNotFromValidatedBuffer(buf, hdr)
	return int64(hdr.consumed), nil
}

// andNotFromValidatedBuffer is andNotFromBuffer for a buffer that was validated.
func (ra *roaringArray) andNotFromValidatedBuffer(buf []byte, hdr parsedBufferHeader) {
	length1 := len(ra.keys)
	pos1 := 0
	dst := 0
	dataPos := hdr.dataStart
	for pos2 := 0; pos2 < hdr.size && pos1 < length1; pos2++ {
		key := binary.LittleEndian.Uint16(buf[hdr.descStart+pos2*4:])
		kind, card, payload, nextPos := nextSerializedContainer(buf, hdr.isRunBitmap, hdr.descStart, pos2, dataPos)
		dataPos = nextPos
		if ra.keys[pos1] < key {
			next := ra.advanceUntil(key, pos1)
			ra.moveContainers(dst, pos1, next)
			dst += next - pos1
			pos1 = next
			if pos1 == length1 {
				break
			}
		}
		if ra.keys[pos1] != key {
			continue
		}
		c := subtractBufferFromContainer(ra.containers[pos1], ra.needCopyOnWrite[pos1], kind, card, payload)
		if !c.isEmpty() {
			ra.replaceKeyAndContainerAtIndex(dst, key, c, false)
			dst++
		}
		pos1++
	}
	ra.moveContainers(dst, pos1, length1)
	ra.resize(dst + length1 - pos1)
}

// moveContainers moves the containers in [begin, end) to dst, which must not
// exceed begin.
func (ra *roaringArray) moveContainers(dst, begin, end int) {
	if dst == begin {
		return
	}
	copy(ra.keys[dst:], ra.keys[begin:end])
	copy(ra.containers[dst:], ra.containers[begin:end])
	copy(ra.needCopyOnWrite[dst:], ra.needCopyOnWrite[begin:end])
}

// subtractBufferFromContainer returns the values of c that are not in a
// serialized container. It modifies c unless cow is set. The result is not
// shared, and it holds no reference to payload.
func subtractBufferFromContainer(c container, cow bool, kind contype, card int, payload []byte) container {
	switch dst := c.(type) {
	case *arrayContainer:
		switch kind {
		case arrayContype:
			src := arrayContainer{content: byteSliceAsUint16Slice(payload)}
			if cow {
				return dst.andNotArray(&src)
			}
			return dst.iandNotArray(&src)
		case bitmapContype:
			src := bitmapContainer{cardinality: card, bitmap: byteSliceAsUint64Slice(payload)}
			if cow {
				return dst.andNotBitmap(&src)
			}
			return dst.iandNotBitmap(&src)
		case run16Contype:
			src := runContainer16{iv: byteSliceAsInterval16Slice(payload)}
			if cow {
				return dst.andNotRun16(&src)
			}
			return dst.iandNotRun16(&src)
		}
	case *bitmapContainer:
		switch kind {
		case arrayContype:
			src := arrayContainer{content: byteSliceAsUint16Slice(payload)}
			if cow {
				return dst.andNotArray(&src)
			}
			return dst.iandNotArray(&src)
		case bitmapContype:
			src := bitmapContainer{cardinality: card, bitmap: byteSliceAsUint64Slice(payload)}
			if cow {
				return dst.andNotBitmap(&src)
			}
			return dst.iandNotBitmapSurely(&src)
		case run16Contype:
			src := runContainer16{iv: byteSliceAsInterval16Slice(payload)}
			if src.isFull() {
				return newArrayContainer()
			}
			if cow {
				dst = dst.clone().(*bitmapContainer)
			}
			return dst.iandNotRun16(&src)
		}
	case *runContainer16:
		switch kind {
		case arrayContype:
			src := arrayContainer{content: byteSliceAsUint16Slice(payload)}
			if len(dst.iv)+len(src.content) <= runScratchSize {
				var scratch1, scratch2 [runScratchSize]interval16
				runs := runContainer16{iv: src.appendRuns(scratch1[:0])}
				return dst.replaceRuns(dst.andNotInto(scratch2[:0], &runs), cow)
			}
			bc := newBitmapContainerFromRun(dst)
			for _, v := range src.content {
				word := bc.bitmap[v/64]
				bc.cardinality -= int(word >> (v % 64) & 1)
				bc.bitmap[v/64] = word &^ (1 << (v % 64))
			}
			return bc.toEfficientContainer()
		case bitmapContype:
			src := bitmapContainer{cardinality: card, bitmap: byteSliceAsUint64Slice(payload)}
			bc := newBitmapContainerFromRun(dst)
			andNotSlice(bc.bitmap, bc.bitmap, src.bitmap)
			bc.cardinality = int(popcntSlice(bc.bitmap))
			return bc.toEfficientContainer()
		case run16Contype:
			src := runContainer16{iv: byteSliceAsInterval16Slice(payload)}
			var scratch [runScratchSize]interval16
			return dst.replaceRuns(dst.andNotInto(scratch[:0], &src), cow)
		}
	}
	panic("unsupported container type")
}

// appendRuns appends the runs of consecutive values of ac to m and returns the
// resulting slice.
func (ac *arrayContainer) appendRuns(m []interval16) []interval16 {
	for i, v := range ac.content {
		if i > 0 && ac.content[i-1]+1 == v {
			m[len(m)-1].length++
		} else {
			m = append(m, interval16{start: v})
		}
	}
	return m
}
