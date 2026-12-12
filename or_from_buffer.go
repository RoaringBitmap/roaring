package roaring

import (
	"encoding/binary"
	"fmt"
	"slices"
)

const bitmapContainerBytes = maxCapacity / 8

type parsedBufferHeader struct {
	size        int
	isRunBitmap []byte
	descStart   int
	dataStart   int
	consumed    int
}

// parseAndValidateBuffer validates the portable Roaring32 framing, container
// keys, and exact payload bounds before any mutation of the receiver.
func parseAndValidateBuffer(buf []byte) (parsedBufferHeader, error) {
	if len(buf) < 4 {
		return parsedBufferHeader{}, fmt.Errorf("error in roaringArray.orFromBuffer: truncated header (%d bytes)", len(buf))
	}

	cookie := binary.LittleEndian.Uint32(buf[0:4])
	var (
		size        int
		isRunBitmap []byte
		descStart   int
		hasOffsets  bool
	)

	if cookie&0x0000FFFF == serialCookie {
		size = int(cookie>>16) + 1
		isRunBitmapSize := (size + 7) / 8
		if isRunBitmapSize > len(buf)-4 {
			return parsedBufferHeader{}, fmt.Errorf("malformed bitmap: truncated is-run bitmap")
		}
		descStart = 4 + isRunBitmapSize
		isRunBitmap = buf[4:descStart]
		hasOffsets = size >= noOffsetThreshold
	} else if cookie == serialCookieNoRunContainer {
		if len(buf) < 8 {
			return parsedBufferHeader{}, fmt.Errorf("malformed bitmap: truncated container count")
		}
		sizeU32 := binary.LittleEndian.Uint32(buf[4:8])
		if sizeU32 > maxCapacity {
			return parsedBufferHeader{}, fmt.Errorf("it is logically impossible to have more than (1<<16) containers")
		}
		size = int(sizeU32)
		if size == 0 {
			return parsedBufferHeader{size: 0, consumed: 8}, nil
		}
		descStart = 8
		hasOffsets = true
	} else {
		return parsedBufferHeader{}, fmt.Errorf("error in roaringArray.orFromBuffer: did not find expected serialCookie in header")
	}

	headerTail := size * 4
	if hasOffsets {
		headerTail += size * 4
	}
	if headerTail > len(buf)-descStart {
		return parsedBufferHeader{}, fmt.Errorf("malformed bitmap: truncated descriptive or offset header")
	}
	dataStart := descStart + headerTail

	pos := dataStart
	var prevKey uint16
	for i := 0; i < size; i++ {
		d := descStart + i*4
		key := binary.LittleEndian.Uint16(buf[d:])
		card := int(binary.LittleEndian.Uint16(buf[d+2:])) + 1

		if i > 0 && key <= prevKey {
			return parsedBufferHeader{}, ErrKeySortOrder
		}
		prevKey = key

		if isRunBitmap != nil && isRunBitmap[i>>3]&(1<<uint(i&7)) != 0 {
			if 2 > len(buf)-pos {
				return parsedBufferHeader{}, fmt.Errorf("malformed bitmap: truncated run container size")
			}
			nRuns := int(binary.LittleEndian.Uint16(buf[pos:]))
			if nRuns == 0 {
				return parsedBufferHeader{}, ErrRunIntervalsEmpty
			}
			pos += 2
			need := nRuns * 4
			if need > len(buf)-pos {
				return parsedBufferHeader{}, fmt.Errorf("malformed bitmap: truncated run container content")
			}
			pos += need
		} else if card <= arrayDefaultMaxSize {
			need := card * 2
			if need > len(buf)-pos {
				return parsedBufferHeader{}, fmt.Errorf("malformed bitmap: truncated array container content")
			}
			pos += need
		} else {
			if bitmapContainerBytes > len(buf)-pos {
				return parsedBufferHeader{}, fmt.Errorf("malformed bitmap: truncated bitmap container content")
			}
			pos += bitmapContainerBytes
		}
	}

	return parsedBufferHeader{
		size:        size,
		isRunBitmap: isRunBitmap,
		descStart:   descStart,
		dataStart:   dataStart,
		consumed:    pos,
	}, nil
}

func nextSerializedContainer(buf []byte, isRunBitmap []byte, descStart, idx, dataPos int) (contype, int, []byte, int) {
	card := int(binary.LittleEndian.Uint16(buf[descStart+idx*4+2:])) + 1
	if isRunBitmap != nil && isRunBitmap[idx>>3]&(1<<uint(idx&7)) != 0 {
		nRuns := int(binary.LittleEndian.Uint16(buf[dataPos:]))
		start := dataPos + 2
		end := start + nRuns*4
		return run16Contype, card, buf[start:end], end
	}
	if card <= arrayDefaultMaxSize {
		end := dataPos + card*2
		return arrayContype, card, buf[dataPos:end], end
	}
	end := dataPos + bitmapContainerBytes
	return bitmapContype, card, buf[dataPos:end], end
}

func (ra *roaringArray) orFromBuffer(buf []byte) (int64, error) {
	hdr, err := parseAndValidateBuffer(buf)
	if err != nil {
		return 0, err
	}
	if hdr.size == 0 {
		return int64(hdr.consumed), nil
	}

	length1 := len(ra.keys)
	length2 := hdr.size
	pos1 := 0
	pos2 := 0
	dataPos := hdr.dataStart

main:
	for pos1 < length1 && pos2 < length2 {
		s1 := ra.keys[pos1]
		s2 := binary.LittleEndian.Uint16(buf[hdr.descStart+pos2*4:])
		for {
			if s1 < s2 {
				pos1 = ra.advanceUntil(s2, pos1)
				if pos1 == length1 {
					break main
				}
				s1 = ra.keys[pos1]
			} else if s1 > s2 {
				ra.mergeBulkFromBuffer(buf, hdr, pos1, pos2, dataPos)
				return int64(hdr.consumed), nil
			} else {
				kind, card, payload, nextPos := nextSerializedContainer(buf, hdr.isRunBitmap, hdr.descStart, pos2, dataPos)
				dataPos = nextPos
				newCont, newCOW := unionContainerWithBuffer(ra.containers[pos1], ra.needCopyOnWrite[pos1], kind, card, payload)
				ra.containers[pos1] = newCont
				ra.needCopyOnWrite[pos1] = newCOW
				pos1++
				pos2++
				if pos1 == length1 || pos2 == length2 {
					break main
				}
				s1 = ra.keys[pos1]
				s2 = binary.LittleEndian.Uint16(buf[hdr.descStart+pos2*4:])
			}
		}
	}

	if pos2 < length2 {
		rem := length2 - pos2
		ra.keys = slices.Grow(ra.keys, rem)
		ra.containers = slices.Grow(ra.containers, rem)
		ra.needCopyOnWrite = slices.Grow(ra.needCopyOnWrite, rem)
		for ; pos2 < length2; pos2++ {
			key := binary.LittleEndian.Uint16(buf[hdr.descStart+pos2*4:])
			kind, card, payload, nextPos := nextSerializedContainer(buf, hdr.isRunBitmap, hdr.descStart, pos2, dataPos)
			dataPos = nextPos
			ra.appendContainer(key, cloneContainerFromBuffer(kind, card, payload), false)
		}
	}

	return int64(hdr.consumed), nil
}

// mergeBulkFromBuffer finishes an in-place union in a single linear pass once a
// source-only key must be inserted before the end of ra.keys.
func (ra *roaringArray) mergeBulkFromBuffer(buf []byte, hdr parsedBufferHeader, pos1, pos2, dataPos int) {
	length1 := len(ra.keys)
	length2 := hdr.size

	distinct := 0
	l, r := pos1, pos2
	for l < length1 && r < length2 {
		k1 := ra.keys[l]
		k2 := binary.LittleEndian.Uint16(buf[hdr.descStart+r*4:])
		if k1 < k2 {
			l++
		} else if k1 > k2 {
			r++
		} else {
			l++
			r++
		}
		distinct++
	}
	distinct += (length1 - l) + (length2 - r)

	total := pos1 + distinct
	keys := make([]uint16, pos1, total)
	containers := make([]container, pos1, total)
	needCOW := make([]bool, pos1, total)
	copy(keys, ra.keys[:pos1])
	copy(containers, ra.containers[:pos1])
	copy(needCOW, ra.needCopyOnWrite[:pos1])

	for pos1 < length1 && pos2 < length2 {
		s1 := ra.keys[pos1]
		s2 := binary.LittleEndian.Uint16(buf[hdr.descStart+pos2*4:])
		if s1 < s2 {
			keys = append(keys, s1)
			containers = append(containers, ra.containers[pos1])
			needCOW = append(needCOW, ra.needCopyOnWrite[pos1])
			pos1++
		} else if s1 > s2 {
			kind, card, payload, nextPos := nextSerializedContainer(buf, hdr.isRunBitmap, hdr.descStart, pos2, dataPos)
			dataPos = nextPos
			keys = append(keys, s2)
			containers = append(containers, cloneContainerFromBuffer(kind, card, payload))
			needCOW = append(needCOW, false)
			pos2++
		} else {
			kind, card, payload, nextPos := nextSerializedContainer(buf, hdr.isRunBitmap, hdr.descStart, pos2, dataPos)
			dataPos = nextPos
			newCont, newCOW := unionContainerWithBuffer(ra.containers[pos1], ra.needCopyOnWrite[pos1], kind, card, payload)
			keys = append(keys, s1)
			containers = append(containers, newCont)
			needCOW = append(needCOW, newCOW)
			pos1++
			pos2++
		}
	}

	for ; pos1 < length1; pos1++ {
		keys = append(keys, ra.keys[pos1])
		containers = append(containers, ra.containers[pos1])
		needCOW = append(needCOW, ra.needCopyOnWrite[pos1])
	}
	for ; pos2 < length2; pos2++ {
		key := binary.LittleEndian.Uint16(buf[hdr.descStart+pos2*4:])
		kind, card, payload, nextPos := nextSerializedContainer(buf, hdr.isRunBitmap, hdr.descStart, pos2, dataPos)
		dataPos = nextPos
		keys = append(keys, key)
		containers = append(containers, cloneContainerFromBuffer(kind, card, payload))
		needCOW = append(needCOW, false)
	}

	ra.keys = keys
	ra.containers = containers
	ra.needCopyOnWrite = needCOW
}

func cloneContainerFromBuffer(kind contype, card int, payload []byte) container {
	switch kind {
	case arrayContype:
		src := arrayContainer{content: byteSliceAsUint16Slice(payload)}
		return src.clone()
	case bitmapContype:
		src := bitmapContainer{cardinality: card, bitmap: byteSliceAsUint64Slice(payload)}
		return src.clone()
	case run16Contype:
		src := runContainer16{iv: byteSliceAsInterval16Slice(payload)}
		return src.clone()
	}
	panic("unsupported container type")
}

func unionContainerWithBuffer(c container, cow bool, kind contype, card int, payload []byte) (container, bool) {
	switch dst := c.(type) {
	case *arrayContainer:
		switch kind {
		case arrayContype:
			src := arrayContainer{content: byteSliceAsUint16Slice(payload)}
			if cow {
				return dst.orArray(&src), false
			}
			return dst.iorArray(&src), false
		case bitmapContype:
			src := bitmapContainer{cardinality: card, bitmap: byteSliceAsUint64Slice(payload)}
			return src.orArray(dst), false
		case run16Contype:
			src := runContainer16{iv: byteSliceAsInterval16Slice(payload)}
			if src.isFull() {
				return newRunContainer16Range(0, MaxUint16), false
			}
			if cow {
				return src.orArray(dst), false
			}
			return dst.iorRun16(&src), false
		}
	case *bitmapContainer:
		if dst.isFull() {
			return dst, cow
		}
		switch kind {
		case arrayContype:
			src := arrayContainer{content: byteSliceAsUint16Slice(payload)}
			if cow {
				return dst.orArray(&src), false
			}
			return dst.iorArray(&src), false
		case bitmapContype:
			src := bitmapContainer{cardinality: card, bitmap: byteSliceAsUint64Slice(payload)}
			if cow {
				return dst.orBitmap(&src), false
			}
			return dst.iorBitmap(&src), false
		case run16Contype:
			src := runContainer16{iv: byteSliceAsInterval16Slice(payload)}
			if src.isFull() {
				return newRunContainer16Range(0, MaxUint16), false
			}
			if cow {
				return src.orBitmapContainer(dst), false
			}
			return dst.iorRun16(&src), false
		}
	case *runContainer16:
		if dst.isFull() {
			return dst, cow
		}
		switch kind {
		case arrayContype:
			src := arrayContainer{content: byteSliceAsUint16Slice(payload)}
			if cow {
				return dst.orArray(&src), false
			}
			return dst.iorArray(&src), false
		case bitmapContype:
			src := bitmapContainer{cardinality: card, bitmap: byteSliceAsUint64Slice(payload)}
			return dst.orBitmapContainer(&src), false
		case run16Contype:
			src := runContainer16{iv: byteSliceAsInterval16Slice(payload)}
			if src.isFull() {
				return newRunContainer16Range(0, MaxUint16), false
			}
			if cow {
				return dst.union(&src).limitRuns(), false
			}
			return dst.inplaceUnion(&src), false
		}
	}
	panic("unsupported container type")
}
