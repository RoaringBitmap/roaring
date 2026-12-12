package roaring

import (
	"bytes"
	"encoding/binary"
	"math/rand"
	"os"
	"path/filepath"
	"testing"
)

func mustToBytes(t *testing.T, rb *Bitmap) []byte {
	t.Helper()
	b, err := rb.ToBytes()
	if err != nil {
		t.Fatalf("ToBytes failed: %v", err)
	}
	return b
}

func makeContainerBitmap(kind contype, key uint16, variant int) *Bitmap {
	rb := New()
	base := uint32(key) << 16
	switch kind {
	case arrayContype:
		switch variant {
		case 0:
			for i := uint32(0); i < 500; i++ {
				rb.Add(base + i*13)
			}
		case 1:
			rb.Add(base + 0)
			rb.Add(base + MaxUint16)
			for i := uint32(0); i < 500; i++ {
				rb.Add(base + i*17 + 1)
			}
		case 2:
			for i := uint32(0); i < 3000; i++ {
				rb.Add(base + i*2)
			}
		case 3:
			for i := uint32(0); i < 3000; i++ {
				rb.Add(base + i*2 + 1)
			}
		}
	case bitmapContype:
		switch variant {
		case 0:
			for i := uint32(0); i < 10000; i++ {
				rb.Add(base + i*3)
			}
		case 1:
			for i := uint32(0); i < 10000; i++ {
				rb.Add(base + i*3 + 1)
			}
		case 2:
			for i := uint32(0); i < maxCapacity; i += 2 {
				rb.Add(base + i)
			}
		case 3:
			for i := uint32(1); i < maxCapacity; i += 2 {
				rb.Add(base + i)
			}
		}
	case run16Contype:
		switch variant {
		case 0:
			rb.AddRange(uint64(base+100), uint64(base+200))
			rb.AddRange(uint64(base+1000), uint64(base+1500))
			rb.AddRange(uint64(base+65000), uint64(base+65536))
			rb.RunOptimize()
		case 1:
			for r := uint32(0); r < 25; r++ {
				start := r * 200
				rb.AddRange(uint64(base+start), uint64(base+start+50))
			}
			rb.RunOptimize()
		case 2:
			rb.AddRange(uint64(base+10000), uint64(base+20000))
			rb.RunOptimize()
		case 3:
			rb.AddRange(uint64(base), uint64(base+maxCapacity))
			rb.RunOptimize()
		}
	}
	return rb
}

func checkOrFromBufferParity(t *testing.T, dstInit, src *Bitmap, cow bool) {
	t.Helper()

	srcBytes := mustToBytes(t, src)
	want := Or(dstInit, src)

	got := dstInit.Clone()
	var cowSnap *Bitmap
	if cow {
		got.SetCopyOnWrite(true)
		cowSnap = got.Clone()
	}
	dstBefore := dstInit.Clone()

	mutBuf := append([]byte(nil), srcBytes...)
	consumed, err := got.OrFromBuffer(mutBuf)
	if err != nil {
		t.Fatalf("OrFromBuffer failed: %v", err)
	}
	if consumed != int64(len(srcBytes)) {
		t.Fatalf("consumed bytes mismatch: got %d, want %d", consumed, len(srcBytes))
	}

	// Poison mutBuf immediately to verify zero retained references.
	for i := range mutBuf {
		mutBuf[i] = 0xAA
	}

	if err := got.Validate(); err != nil {
		t.Fatalf("Validate failed after OrFromBuffer: %v", err)
	}
	if !got.Equals(want) {
		t.Fatalf("OrFromBuffer != Or(dst, src) (got card=%d, want card=%d)", got.GetCardinality(), want.GetCardinality())
	}
	if cow {
		if !cowSnap.Equals(dstBefore) {
			t.Fatalf("COW clone was mutated by OrFromBuffer")
		}
		if err := cowSnap.Validate(); err != nil {
			t.Fatalf("COW clone failed Validate: %v", err)
		}
	}
}

func TestOrFromBuffer_ContainerMatrix(t *testing.T) {
	kinds := []contype{arrayContype, bitmapContype, run16Contype}
	for _, dk := range kinds {
		for _, sk := range kinds {
			for dv := 0; dv < 4; dv++ {
				for sv := 0; sv < 4; sv++ {
					for _, cow := range []bool{false, true} {
						dst := makeContainerBitmap(dk, 0, dv)
						src := makeContainerBitmap(sk, 0, sv)
						if dst.highlowcontainer.containers[0].containerType() != dk {
							t.Fatalf("unexpected dst container type %v", dst.highlowcontainer.containers[0].containerType())
						}
						if src.highlowcontainer.containers[0].containerType() != sk {
							t.Fatalf("unexpected src container type %v", src.highlowcontainer.containers[0].containerType())
						}
						checkOrFromBufferParity(t, dst, src, cow)
					}
				}
			}
		}
	}
}

func TestOrFromBuffer_EmptyAndCookies(t *testing.T) {
	empty := New()
	nonEmpty := BitmapOf(1, 2, 3, 100000, 200000)

	checkOrFromBufferParity(t, empty, empty, false)
	checkOrFromBufferParity(t, nonEmpty, empty, false)
	checkOrFromBufferParity(t, nonEmpty, empty, true)
	checkOrFromBufferParity(t, empty, nonEmpty, false)

	// Cookie 12346 (no runs): 1, 3, 4, 10 containers.
	for _, n := range []uint16{1, 3, 4, 10} {
		src := New()
		for k := uint16(0); k < n; k++ {
			src.Add((uint32(k) << 16) + 42)
		}
		b := mustToBytes(t, src)
		if binary.LittleEndian.Uint32(b[0:4]) != serialCookieNoRunContainer {
			t.Fatalf("expected serialCookieNoRunContainer")
		}
		checkOrFromBufferParity(t, New(), src, false)
		checkOrFromBufferParity(t, BitmapOf(7, (uint32(n)<<16)+99), src, false)
		checkOrFromBufferParity(t, BitmapOf(7, (uint32(n)<<16)+99), src, true)
	}

	// Cookie 12347 (with runs): both < noOffsetThreshold and >= noOffsetThreshold.
	for _, n := range []uint16{1, 2, 3, 4, 8} {
		src := New()
		for k := uint16(0); k < n; k++ {
			base := uint64(k) << 16
			src.AddRange(base+10, base+100)
		}
		src.RunOptimize()
		b := mustToBytes(t, src)
		if binary.LittleEndian.Uint32(b[0:4])&0xFFFF != serialCookie {
			t.Fatalf("expected serialCookie for n=%d", n)
		}
		dst := New()
		dst.Add((uint32(1) << 16) + 500)
		dst.Add((uint32(n+2) << 16) + 1)
		checkOrFromBufferParity(t, New(), src, false)
		checkOrFromBufferParity(t, dst, src, false)
		checkOrFromBufferParity(t, dst, src, true)
	}
}

func TestOrFromBuffer_MaxContainersAndUnaligned(t *testing.T) {
	// 65,536 containers with cookie 12346 (all arrays) and cookie 12347 (with run container).
	for _, withRun := range []bool{false, true} {
		src := New()
		for k := 0; k < maxCapacity; k++ {
			src.Add((uint32(k) << 16) + 1)
		}
		if withRun {
			src.AddRange(0, 100)
			src.RunOptimize()
		}
		raw := mustToBytes(t, src)
		// Test unaligned slice (offset by 1 byte) to verify safety under -race and checkptr=2.
		unaligned := append([]byte{0xFF}, raw...)[1:]

		got := BitmapOf(0, (uint32(maxCapacity-1)<<16)+2)
		want := Or(got, src)
		n, err := got.OrFromBuffer(unaligned)
		if err != nil {
			t.Fatalf("withRun=%v: OrFromBuffer failed: %v", withRun, err)
		}
		if n != int64(len(raw)) {
			t.Fatalf("withRun=%v: consumed=%d, want=%d", withRun, n, len(raw))
		}
		for i := range unaligned {
			unaligned[i] = 0
		}
		if err := got.Validate(); err != nil {
			t.Fatalf("withRun=%v: Validate failed: %v", withRun, err)
		}
		if !got.Equals(want) {
			t.Fatalf("withRun=%v: mismatch (got=%d, want=%d)", withRun, got.GetCardinality(), want.GetCardinality())
		}
	}

	// Unaligned mixed Array/Bitset/Run containers unioned into existing containers.
	src := BitmapOf(1, 5, 9)
	for i := uint32(0); i < 5000; i++ {
		src.Add((1 << 16) + i*3)
	}
	src.AddRange((2<<16)+100, (2<<16)+500)
	src.RunOptimize()
	raw := mustToBytes(t, src)
	unaligned := append([]byte{0xFF}, raw...)[1:]

	dst := BitmapOf(2, 6, 10)
	for i := uint32(0); i < 5000; i++ {
		dst.Add((1 << 16) + i*3 + 1)
	}
	dst.AddRange((2<<16)+400, (2<<16)+800)
	dst.RunOptimize()
	want := Or(dst, src)

	if _, err := dst.OrFromBuffer(unaligned); err != nil {
		t.Fatalf("unaligned mixed OrFromBuffer failed: %v", err)
	}
	for i := range unaligned {
		unaligned[i] = 0x55
	}
	if err := dst.Validate(); err != nil {
		t.Fatalf("Validate failed: %v", err)
	}
	if !dst.Equals(want) {
		t.Fatalf("unaligned mixed mismatch")
	}
}

func TestOrFromBuffer_MultiContainerPatterns(t *testing.T) {
	makeMulti := func(keys []uint16, runOpt bool) *Bitmap {
		rb := New()
		for i, k := range keys {
			base := uint64(k) << 16
			switch i % 3 {
			case 0:
				for x := uint64(0); x < 20; x++ {
					rb.Add(uint32(base + x*7))
				}
			case 1:
				for x := uint64(0); x < 5000; x++ {
					rb.Add(uint32(base + x*3))
				}
			case 2:
				rb.AddRange(base+50, base+500)
			}
		}
		if runOpt {
			rb.RunOptimize()
		}
		return rb
	}

	cases := []struct {
		dstKeys []uint16
		srcKeys []uint16
	}{
		{[]uint16{10, 20, 30}, []uint16{1, 2, 3}},
		{[]uint16{1, 2, 3}, []uint16{10, 20, 30}},
		{[]uint16{0, 2, 4, 6, 8, 10}, []uint16{1, 3, 5, 7, 9, 11}},
		{[]uint16{0, 2, 4, 6, 8, 10}, []uint16{2, 3, 6, 7, 10, 12}},
		{[]uint16{0, 1, 2, 3, 4, 5}, []uint16{1, 3, 5}},
		{[]uint16{1, 3, 5}, []uint16{0, 1, 2, 3, 4, 5}},
		{[]uint16{0, 5, 10, 15, 20}, []uint16{0, 5, 10, 15, 20}},
	}

	for _, tc := range cases {
		for _, dstRun := range []bool{false, true} {
			for _, srcRun := range []bool{false, true} {
				for _, cow := range []bool{false, true} {
					checkOrFromBufferParity(t, makeMulti(tc.dstKeys, dstRun), makeMulti(tc.srcKeys, srcRun), cow)
				}
			}
		}
	}
}

func TestOrFromBuffer_FromBufferBackedReceiverCOW(t *testing.T) {
	initBM := BitmapOf(1, 2, 3)
	for i := uint32(0); i < 6000; i++ {
		initBM.Add((1 << 16) + i*2)
	}
	initBM.AddRange((2<<16)+10, (2<<16)+1000)
	initBM.RunOptimize()

	backing := mustToBytes(t, initBM)
	backingOrig := append([]byte(nil), backing...)

	var dst Bitmap
	if _, err := dst.FromBuffer(backing); err != nil {
		t.Fatalf("FromBuffer failed: %v", err)
	}

	src := BitmapOf(4, 5, 6)
	for i := uint32(0); i < 6000; i++ {
		src.Add((1 << 16) + i*2 + 1)
	}
	src.AddRange((2<<16)+500, (2<<16)+1500)
	src.Add((3 << 16) + 99)
	src.RunOptimize()
	srcBytes := mustToBytes(t, src)

	if _, err := dst.OrFromBuffer(srcBytes); err != nil {
		t.Fatalf("OrFromBuffer failed: %v", err)
	}
	for i := range srcBytes {
		srcBytes[i] = 0
	}

	if !bytes.Equal(backing, backingOrig) {
		t.Fatalf("FromBuffer backing slice was mutated")
	}
	if !dst.Equals(Or(initBM, src)) {
		t.Fatalf("result mismatch")
	}
	if err := dst.Validate(); err != nil {
		t.Fatalf("Validate failed: %v", err)
	}
}

func TestOrFromBuffer_BackToBackStream(t *testing.T) {
	bms := []*Bitmap{
		New(),
		BitmapOf(1, 2, 3),
		makeContainerBitmap(run16Contype, 0, 0),
		makeContainerBitmap(bitmapContype, 2, 0),
		makeContainerBitmap(arrayContype, 5, 1),
	}

	var combined bytes.Buffer
	want := New()
	for _, bm := range bms {
		if _, err := bm.WriteTo(&combined); err != nil {
			t.Fatalf("WriteTo failed: %v", err)
		}
		want.Or(bm)
	}

	data := combined.Bytes()
	got := New()
	off := int64(0)
	for i := range bms {
		n, err := got.OrFromBuffer(data[off:])
		if err != nil {
			t.Fatalf("bitmap %d: OrFromBuffer failed: %v", i, err)
		}
		if n <= 0 {
			t.Fatalf("bitmap %d: expected positive consumed bytes, got %d", i, n)
		}
		off += n
	}
	if off != int64(len(data)) {
		t.Fatalf("total consumed bytes = %d, want %d", off, len(data))
	}
	for i := range data {
		data[i] = 0xFF
	}
	if err := got.Validate(); err != nil {
		t.Fatalf("Validate failed: %v", err)
	}
	if !got.Equals(want) {
		t.Fatalf("back-to-back union mismatch")
	}
}

func TestOrFromBuffer_MalformedFraming(t *testing.T) {
	validTwo := mustToBytes(t, BitmapOf(1, 2, (1<<16)+3, (1<<16)+4))
	validBitset := mustToBytes(t, makeContainerBitmap(bitmapContype, 0, 0))
	validRun := mustToBytes(t, makeContainerBitmap(run16Contype, 0, 0))

	putU32 := func(n int, v0, v1 uint32) []byte {
		b := make([]byte, n)
		binary.LittleEndian.PutUint32(b[0:4], v0)
		if n >= 8 {
			binary.LittleEndian.PutUint32(b[4:8], v1)
		}
		return b
	}
	patch := func(src []byte, off int, vals ...uint16) []byte {
		cp := append([]byte(nil), src...)
		for i, v := range vals {
			binary.LittleEndian.PutUint16(cp[off+i*2:], v)
		}
		return cp
	}

	cases := []struct {
		name string
		buf  []byte
	}{
		{"nil", nil},
		{"empty", []byte{}},
		{"short_3", []byte{1, 2, 3}},
		{"bad_cookie", []byte{0xDE, 0xAD, 0xBE, 0xEF, 0, 0, 0, 0}},
		{"norun_truncated_size", putU32(6, serialCookieNoRunContainer, 0)},
		{"norun_size_65537", putU32(8, serialCookieNoRunContainer, 65537)},
		{"run_truncated_isrun", putU32(4, serialCookie|(15<<16), 0)},
		{"truncated_desc", putU32(10, serialCookieNoRunContainer, 2)},
		{"truncated_offsets", putU32(8+2*4+4, serialCookieNoRunContainer, 2)},
		{"unsorted_keys", patch(validTwo, 8, 5, 1, 2, 1)},
		{"duplicate_keys", patch(validTwo, 8, 1, 1, 1, 1)},
		{"truncated_array", validTwo[:len(validTwo)-1]},
		{"truncated_bitset", validBitset[:len(validBitset)-1]},
		{"truncated_run_count", validRun[:10]},
		{"truncated_run_payload", validRun[:len(validRun)-1]},
		{"zero_runs", patch(validRun, 9, 0)},
	}

	for _, tc := range cases {
		dst := BitmapOf(1, 5, 10)
		dst.AddRange((1<<16)+100, (1<<16)+500)
		dst.RunOptimize()
		before := dst.Clone()

		n, err := dst.OrFromBuffer(tc.buf)
		if err == nil {
			t.Errorf("%s: expected error, got nil (consumed=%d)", tc.name, n)
			continue
		}
		if n != 0 {
			t.Errorf("%s: expected consumed=0 on error, got %d", tc.name, n)
		}
		if !dst.Equals(before) {
			t.Errorf("%s: receiver modified on error", tc.name)
		}
		if err := dst.Validate(); err != nil {
			t.Errorf("%s: receiver invalid after error: %v", tc.name, err)
		}
	}
}

func TestOrFromBuffer_TestdataFiles(t *testing.T) {
	for _, name := range []string{"bitmapwithruns.bin", "bitmapwithoutruns.bin"} {
		data, err := os.ReadFile(filepath.Join("testdata", name))
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		var ref Bitmap
		wantN, err := ref.ReadFrom(bytes.NewReader(data))
		if err != nil {
			t.Fatalf("ReadFrom %s: %v", name, err)
		}
		got := BitmapOf(1, 2, 999999)
		refUnion := Or(got, &ref)

		n, err := got.OrFromBuffer(data)
		if err != nil {
			t.Fatalf("OrFromBuffer %s failed: %v", name, err)
		}
		if n != wantN {
			t.Fatalf("%s: consumed=%d, want=%d", name, n, wantN)
		}
		if err := got.Validate(); err != nil {
			t.Fatalf("%s: Validate failed: %v", name, err)
		}
		if !got.Equals(refUnion) {
			t.Fatalf("%s: union mismatch", name)
		}
	}
}

func TestOrFromBuffer_RandomizedParity(t *testing.T) {
	rng := rand.New(rand.NewSource(42))

	genRandomBitmap := func() *Bitmap {
		rb := New()
		nCont := rng.Intn(8)
		for c := 0; c < nCont; c++ {
			key := uint64(rng.Intn(20)) << 16
			switch rng.Intn(4) {
			case 0:
				cnt := 1 + rng.Intn(300)
				for i := 0; i < cnt; i++ {
					rb.Add(uint32(key) + uint32(rng.Intn(maxCapacity)))
				}
			case 1:
				cnt := 4500 + rng.Intn(8000)
				for i := 0; i < cnt; i++ {
					rb.Add(uint32(key) + uint32(rng.Intn(maxCapacity)))
				}
			case 2:
				nRuns := 1 + rng.Intn(25)
				for r := 0; r < nRuns; r++ {
					start := uint64(rng.Intn(maxCapacity - 1))
					end := min(start+uint64(1+rng.Intn(500)), uint64(maxCapacity))
					rb.AddRange(key+start, key+end)
				}
			case 3:
				rb.AddRange(key, key+maxCapacity)
			}
		}
		if rng.Intn(2) == 0 {
			rb.RunOptimize()
		}
		return rb
	}

	for i := 0; i < 200; i++ {
		checkOrFromBufferParity(t, genRandomBitmap(), genRandomBitmap(), i%3 == 0)
	}

	accGot := New()
	accRef := New()
	for i := 0; i < 100; i++ {
		src := genRandomBitmap()
		b := mustToBytes(t, src)
		n, err := accGot.OrFromBuffer(b)
		if err != nil {
			t.Fatalf("step %d: OrFromBuffer failed: %v", i, err)
		}
		if n != int64(len(b)) {
			t.Fatalf("step %d: consumed=%d, want=%d", i, n, len(b))
		}
		for j := range b {
			b[j] = 0
		}
		accRef.Or(src)
		if err := accGot.Validate(); err != nil {
			t.Fatalf("step %d: Validate failed: %v", i, err)
		}
		if !accGot.Equals(accRef) {
			t.Fatalf("step %d: mismatch (got=%d, want=%d)", i, accGot.GetCardinality(), accRef.GetCardinality())
		}
	}
}
