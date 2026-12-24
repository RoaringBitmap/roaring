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

// strictlyIncreasingUint16LE reports whether payload, a sequence of
// little-endian uint16 values, is strictly increasing. The length of payload
// must be even.
//
// It compares four pairs of neighbours at a time: x holds four consecutive
// values and y the four values that follow each of them.
func strictlyIncreasingUint16LE(payload []byte) bool {
	const high = 0x8000800080008000

	if len(payload) < 10 {
		for i := 2; i+2 <= len(payload); i += 2 {
			if binary.LittleEndian.Uint16(payload[i-2:]) >= binary.LittleEndian.Uint16(payload[i:]) {
				return false
			}
		}
		return true
	}

	// The top bit of each 16-bit lane of bad is set if x >= y in that lane:
	// either only x has its top bit set, or the top bits agree and subtracting
	// the low 15 bits of y from those of x does not borrow.
	var bad uint64
	b := payload
	for len(b) >= 18 {
		x0 := binary.LittleEndian.Uint64(b)
		y0 := binary.LittleEndian.Uint64(b[2:])
		x1 := binary.LittleEndian.Uint64(b[8:])
		y1 := binary.LittleEndian.Uint64(b[10:])
		bad |= (x0 &^ y0) | (^(x0 ^ y0) & ((x0 | high) - (y0 &^ high)))
		bad |= (x1 &^ y1) | (^(x1 ^ y1) & ((x1 | high) - (y1 &^ high)))
		b = b[16:]
	}
	// At most 8 pairs are left. These two blocks may overlap pairs that were
	// already compared, which is harmless.
	if len(b) >= 10 {
		x := binary.LittleEndian.Uint64(b)
		y := binary.LittleEndian.Uint64(b[2:])
		bad |= (x &^ y) | (^(x ^ y) & ((x | high) - (y &^ high)))
	}
	b = payload[len(payload)-10:]
	x := binary.LittleEndian.Uint64(b)
	y := binary.LittleEndian.Uint64(b[2:])
	bad |= (x &^ y) | (^(x ^ y) & ((x | high) - (y &^ high)))
	return bad&high == 0
}

// validRunsLE reports whether payload, a sequence of little-endian
// (start, length) pairs, holds sorted runs that end within the container and
// are separated by at least one missing value. The length of payload must be a
// multiple of 4.
func validRunsLE(payload []byte) bool {
	// minStart is the smallest valid start for the next run. A run that ends
	// past the end of the container leaves minStart out of reach of any start,
	// so it is enough to check the end of the last run.
	//
	// bad becomes negative as soon as one check fails.
	var bad, minStart int64
	for ; len(payload) >= 8; payload = payload[8:] {
		v := binary.LittleEndian.Uint64(payload)
		start0 := int64(v & 0xFFFF)
		start1 := int64(v >> 32 & 0xFFFF)
		minStart1 := start0 + int64(v>>16&0xFFFF) + 2
		bad |= (start0 - minStart) | (start1 - minStart1)
		minStart = start1 + int64(v>>48) + 2
	}
	if len(payload) >= 4 {
		v := binary.LittleEndian.Uint32(payload)
		start := int64(v & 0xFFFF)
		bad |= start - minStart
		minStart = start + int64(v>>16) + 2
	}
	return bad|(MaxUint16+2-minStart) >= 0
}

// validateArrayPayload returns the error that Validate would return for an
// array container with this content.
func validateArrayPayload(payload []byte) error {
	if strictlyIncreasingUint16LE(payload) {
		return nil
	}
	return ErrArrayIncorrectSort
}

// validateRunPayload returns the error that Validate would return for a run
// container with this content.
func validateRunPayload(payload []byte) error {
	if validRunsLE(payload) {
		return nil
	}
	// slow path: find out which check failed
	rc := runContainer16{iv: byteSliceAsInterval16Slice(payload)}
	return rc.validate()
}

// validateBitmapPayload returns the error that Validate would return for a
// bitmap container with this content.
func validateBitmapPayload(card int, payload []byte) error {
	bc := bitmapContainer{cardinality: card, bitmap: byteSliceAsUint64Slice(payload)}
	return bc.validate()
}

// parseBufferHeader finds the parts of a serialized bitmap, and checks that buf
// is long enough for the header. It does not set consumed.
func parseBufferHeader(buf []byte) (parsedBufferHeader, error) {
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
			return parsedBufferHeader{size: 0, descStart: 8, dataStart: 8}, nil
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
	return parsedBufferHeader{
		size:        size,
		isRunBitmap: isRunBitmap,
		descStart:   descStart,
		dataStart:   descStart + headerTail,
	}, nil
}

// parseAndValidateBuffer validates the portable Roaring32 framing, the container
// keys, the payload bounds and the content of each container, before any mutation
// of the receiver. It accepts the buffers for which FromBuffer followed by
// Validate succeeds, and no others.
func parseAndValidateBuffer(buf []byte) (parsedBufferHeader, error) {
	hdr, err := parseBufferHeader(buf)
	if err != nil {
		return parsedBufferHeader{}, err
	}

	isRunBitmap := hdr.isRunBitmap
	pos := hdr.dataStart
	var prevKey uint16
	for i := 0; i < hdr.size; i++ {
		d := hdr.descStart + i*4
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
			if err := validateRunPayload(buf[pos : pos+need]); err != nil {
				return parsedBufferHeader{}, err
			}
			pos += need
		} else if card <= arrayDefaultMaxSize {
			need := card * 2
			if need > len(buf)-pos {
				return parsedBufferHeader{}, fmt.Errorf("malformed bitmap: truncated array container content")
			}
			if err := validateArrayPayload(buf[pos : pos+need]); err != nil {
				return parsedBufferHeader{}, err
			}
			pos += need
		} else {
			if bitmapContainerBytes > len(buf)-pos {
				return parsedBufferHeader{}, fmt.Errorf("malformed bitmap: truncated bitmap container content")
			}
			if err := validateBitmapPayload(card, buf[pos:pos+bitmapContainerBytes]); err != nil {
				return parsedBufferHeader{}, err
			}
			pos += bitmapContainerBytes
		}
	}

	hdr.consumed = pos
	return hdr, nil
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
	ra.orFromValidatedBuffer(buf, hdr)
	return int64(hdr.consumed), nil
}

// orFromValidatedBuffer is orFromBuffer for a buffer that was validated: hdr
// comes from parseBufferHeader or parseAndValidateBuffer.
func (ra *roaringArray) orFromValidatedBuffer(buf []byte, hdr parsedBufferHeader) {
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
				ra.mergeBulkFromBuffer(buf, hdr, pos1, pos1, pos2, dataPos, false)
				return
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

	ra.appendFromBuffer(buf, hdr, pos2, dataPos)
}

// appendFromBuffer appends copies of the serialized containers from pos2 on.
func (ra *roaringArray) appendFromBuffer(buf []byte, hdr parsedBufferHeader, pos2, dataPos int) {
	rem := hdr.size - pos2
	if rem <= 0 {
		return
	}
	ra.keys = slices.Grow(ra.keys, rem)
	ra.containers = slices.Grow(ra.containers, rem)
	ra.needCopyOnWrite = slices.Grow(ra.needCopyOnWrite, rem)
	for ; pos2 < hdr.size; pos2++ {
		key := binary.LittleEndian.Uint16(buf[hdr.descStart+pos2*4:])
		kind, card, payload, nextPos := nextSerializedContainer(buf, hdr.isRunBitmap, hdr.descStart, pos2, dataPos)
		dataPos = nextPos
		ra.appendContainer(key, cloneContainerFromBuffer(kind, card, payload), false)
	}
}

// mergeBulkFromBuffer finishes an in-place union or symmetric difference in a
// single linear pass once a source-only key must be inserted before the end of
// ra.keys, or a container must be dropped. The first dst containers are final,
// and pos1 and pos2 are the next positions in ra and in the buffer. Containers
// with the same key are merged with xorContainerWithBuffer if xor is set, and
// unionContainerWithBuffer otherwise. They are dropped if the result is empty.
//
// The operation is not a function parameter: with an indirect call, the compiler
// would move the buffers of the callers to the heap.
func (ra *roaringArray) mergeBulkFromBuffer(buf []byte, hdr parsedBufferHeader, dst, pos1, pos2, dataPos int, xor bool) {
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

	total := dst + distinct
	keys := make([]uint16, dst, total)
	containers := make([]container, dst, total)
	needCOW := make([]bool, dst, total)
	copy(keys, ra.keys[:dst])
	copy(containers, ra.containers[:dst])
	copy(needCOW, ra.needCopyOnWrite[:dst])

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
			newCont, newCOW := ra.containers[pos1], ra.needCopyOnWrite[pos1]
			if xor {
				newCont, newCOW = xorContainerWithBuffer(newCont, newCOW, kind, card, payload)
			} else {
				newCont, newCOW = unionContainerWithBuffer(newCont, newCOW, kind, card, payload)
			}
			if !newCont.isEmpty() {
				keys = append(keys, s1)
				containers = append(containers, newCont)
				needCOW = append(needCOW, newCOW)
			}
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
