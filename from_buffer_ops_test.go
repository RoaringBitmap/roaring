package roaring

import (
	"bytes"
	"fmt"
	"math/rand"
	"testing"

	"github.com/stretchr/testify/require"
)

// fromBufferOp is an in-place operation with a serialized bitmap, and the same
// operation with a bitmap in memory.
type fromBufferOp struct {
	name       string
	fromBuffer func(rb *Bitmap, buf []byte) (int64, error)
	reference  func(x1, x2 *Bitmap) *Bitmap
	inPlace    func(rb, x2 *Bitmap)
}

var fromBufferOps = []fromBufferOp{
	{"Or", (*Bitmap).OrFromBuffer, Or, (*Bitmap).Or},
	{"And", (*Bitmap).AndFromBuffer, And, (*Bitmap).And},
	{"AndNot", (*Bitmap).AndNotFromBuffer, AndNot, (*Bitmap).AndNot},
	{"Xor", (*Bitmap).XorFromBuffer, Xor, func(rb, x2 *Bitmap) {
		// the method Xor may modify x2, and thus the buffer behind it
		*rb = *Xor(rb, x2)
	}},
}

// checkFromBufferOp applies op to dst and buf, and compares with FromBuffer,
// Validate and the operation in memory: the same inputs must be accepted, with
// the same result, and rejected inputs must leave the receiver unchanged. The
// input must neither be modified nor be referenced by the result, and clones of
// the receiver must not change. It returns the error of op.
func checkFromBufferOp(t *testing.T, op fromBufferOp, dst *Bitmap, buf []byte, cow bool) error {
	t.Helper()

	var ref Bitmap
	wantN, refErr := ref.ReadFrom(bytes.NewReader(buf))
	if refErr == nil {
		refErr = ref.Validate()
	}

	got := dst.Clone()
	got.SetCopyOnWrite(cow)
	shared := got.Clone()
	in := bytes.Clone(buf)
	n, err := op.fromBuffer(got, in)
	if !bytes.Equal(in, buf) {
		t.Fatalf("%s: input modified", op.name)
	}
	for i := range in {
		in[i] = 0xAA
	}

	if (err == nil) != (refErr == nil) {
		t.Fatalf("%s: returned %v, but ReadFrom and Validate returned %v", op.name, err, refErr)
	}
	want := dst
	if err == nil {
		want = op.reference(dst, &ref)
	} else {
		wantN = 0
	}
	if n != wantN {
		t.Fatalf("%s: consumed %d bytes, want %d", op.name, n, wantN)
	}
	if vErr := got.Validate(); vErr != nil {
		t.Fatalf("%s: invalid result: %v (returned %v)", op.name, vErr, err)
	}
	if !got.Equals(want) {
		t.Fatalf("%s: wrong result (returned %v): cardinality %d, want %d", op.name, err, got.GetCardinality(), want.GetCardinality())
	}
	if vErr := shared.Validate(); vErr != nil || !shared.Equals(dst) {
		t.Fatalf("%s: clone of the receiver modified (%v)", op.name, vErr)
	}
	return err
}

// opContainers returns bitmaps with a single container at key 0, of all types
// and with various sizes and densities, including the edges of the container.
func opContainers(t testing.TB) []*Bitmap {
	t.Helper()
	var all []*Bitmap
	for _, kind := range []contype{arrayContype, bitmapContype, run16Contype} {
		for variant := 0; variant < 4; variant++ {
			all = append(all, makeContainerBitmap(kind, 0, variant))
		}
	}
	all = append(all, BitmapOf(0), BitmapOf(MaxUint16), BitmapOf(0, 1, 2, 64, 65, MaxUint16-1, MaxUint16))
	// more runs than fit in the scratch space
	for offset := uint64(0); offset < 40; offset += 20 {
		manyRuns := New()
		for v := offset; v < maxCapacity; v += 100 {
			manyRuns.AddRange(v, min(v+70, maxCapacity))
		}
		manyRuns.RunOptimize()
		all = append(all, manyRuns)
	}
	// a full container that is not a run container
	fullBitmap := New()
	fullBitmap.highlowcontainer.appendContainer(0, newBitmapContainerwithRange(0, MaxUint16), false)
	all = append(all, fullBitmap)
	// complements: operations that empty or fill a container
	for _, rb := range all[:8] {
		c := Flip(rb, 0, maxCapacity)
		all = append(all, c)
	}
	for _, rb := range all {
		if err := rb.Validate(); err != nil {
			t.Fatal(err)
		}
	}
	return all
}

func TestFromBufferOps_ContainerMatrix(t *testing.T) {
	all := opContainers(t)
	for _, op := range fromBufferOps {
		for _, dst := range all {
			for _, src := range all {
				buf := mustToBytes(t, src)
				for _, cow := range []bool{false, true} {
					if err := checkFromBufferOp(t, op, dst, buf, cow); err != nil {
						t.Fatal(err)
					}
				}
			}
		}
	}
}

// randomOpBitmap returns a bitmap with a few containers of random types.
func randomOpBitmap(rng *rand.Rand) *Bitmap {
	rb := New()
	for n := rng.Intn(8); n > 0; n-- {
		base := uint64(rng.Intn(10)) << 16
		switch rng.Intn(5) {
		case 0:
			for i := rng.Intn(300); i >= 0; i-- {
				rb.Add(uint32(base) + uint32(rng.Intn(maxCapacity)))
			}
		case 1:
			for i := 4000 + rng.Intn(9000); i >= 0; i-- {
				rb.Add(uint32(base) + uint32(rng.Intn(maxCapacity)))
			}
		case 2:
			for i := rng.Intn(400); i >= 0; i-- {
				start := uint64(rng.Intn(maxCapacity))
				rb.AddRange(base+start, base+min(start+uint64(rng.Intn(200))+1, maxCapacity))
			}
		case 3:
			rb.AddRange(base, base+maxCapacity)
		case 4:
			rb.Add(uint32(base) + uint32(rng.Intn(8)))
		}
	}
	if rng.Intn(3) != 0 {
		rb.RunOptimize()
	}
	return rb
}

func TestFromBufferOps_Random(t *testing.T) {
	rng := rand.New(rand.NewSource(644))
	for _, op := range fromBufferOps {
		for i := 0; i < 300; i++ {
			dst, src := randomOpBitmap(rng), randomOpBitmap(rng)
			if rng.Intn(4) == 0 {
				src = dst // aligned containers that are equal
			}
			if err := checkFromBufferOp(t, op, dst, mustToBytes(t, src), i%2 == 0); err != nil {
				t.Fatal(err)
			}
		}

		// a receiver that borrows its containers from another buffer
		for i := 0; i < 50; i++ {
			backing := mustToBytes(t, randomOpBitmap(rng))
			saved := bytes.Clone(backing)
			var dst Bitmap
			if _, err := dst.FromBuffer(backing); err != nil {
				t.Fatal(err)
			}
			src := randomOpBitmap(rng)
			want := op.reference(&dst, src)
			if _, err := op.fromBuffer(&dst, mustToBytes(t, src)); err != nil {
				t.Fatal(err)
			}
			if !dst.Equals(want) || dst.Validate() != nil {
				t.Fatalf("%s: wrong result with a borrowed receiver", op.name)
			}
			if !bytes.Equal(backing, saved) {
				t.Fatalf("%s: buffer of the receiver modified", op.name)
			}
		}
	}
}

func TestFromBufferOps_InvalidContent(t *testing.T) {
	valid := rawContainer{key: 0, card: 3, payload: []uint16{4, 6, 8}}
	for _, op := range fromBufferOps {
		for _, buf := range [][]byte{
			nil,
			buildSerialized(valid)[:18],
			buildSerialized(rawContainer{card: 3, payload: []uint16{9, 5, 7}}),
			// the invalid container is at a key that the receivers do not have
			buildSerialized(valid, rawContainer{key: 9, card: 2, payload: []uint16{2, 1}}),
			buildSerialized(rawContainer{card: 5000, payload: make([]uint16, 4096)}),
			buildSerialized(valid, rawContainer{key: 1, card: 2, isRun: true, payload: []uint16{9, 0, 5, 0}}),
		} {
			for _, dst := range orFromBufferReceivers() {
				if checkFromBufferOp(t, op, dst, buf, true) == nil {
					t.Fatalf("%s: expected an error", op.name)
				}
			}
		}
	}
}

func FuzzFromBufferOps(f *testing.F) {
	for _, kind := range []contype{arrayContype, bitmapContype, run16Contype} {
		b, err := makeContainerBitmap(kind, 0, 0).ToBytes()
		if err != nil {
			f.Fatal(err)
		}
		f.Add(b, uint8(0), uint8(0), true)
	}
	f.Add(buildSerialized(rawContainer{card: 3, payload: []uint16{9, 5, 7}}), uint8(1), uint8(4), false)
	receivers := opContainers(f)
	f.Fuzz(func(t *testing.T, buf []byte, op, receiver uint8, cow bool) {
		_ = checkFromBufferOp(t, fromBufferOps[int(op)%len(fromBufferOps)], receivers[int(receiver)%len(receivers)], buf, cow)
	})
}

// BenchmarkFromBufferOps applies each operation to a copy of a receiver with 16
// containers. The time includes making the copy, which is reported separately.
func BenchmarkFromBufferOps(b *testing.B) {
	rng := rand.New(rand.NewSource(1))
	const containers = 16
	inputs := map[contype]*Bitmap{arrayContype: New(), bitmapContype: New(), run16Contype: New()}
	receivers := map[contype]*Bitmap{arrayContype: New(), bitmapContype: New(), run16Contype: New()}
	for _, m := range []map[contype]*Bitmap{inputs, receivers} {
		for c := uint64(0); c < containers; c++ {
			for i := 0; i < 2000; i++ {
				m[arrayContype].Add(uint32(c<<16) + uint32(rng.Intn(maxCapacity)))
			}
			for i := 0; i < 30000; i++ {
				m[bitmapContype].Add(uint32(c<<16) + uint32(rng.Intn(maxCapacity)))
			}
			for i := uint64(0); i < 100; i++ {
				start := c<<16 + i*650 + uint64(rng.Intn(300))
				m[run16Contype].AddRange(start, start+300)
			}
		}
		m[run16Contype].RunOptimize()
	}
	names := map[contype]string{arrayContype: "array", bitmapContype: "bitmap", run16Contype: "run"}
	kinds := []contype{arrayContype, bitmapContype, run16Contype}
	for _, dk := range kinds {
		dst := receivers[dk]
		b.Run("copy/"+names[dk], func(b *testing.B) {
			for i := 0; i < b.N; i++ {
				_ = dst.Clone()
			}
		})
	}
	for _, op := range fromBufferOps {
		for _, dk := range kinds {
			for _, sk := range kinds {
				dst := receivers[dk]
				buf, err := inputs[sk].ToBytes()
				if err != nil {
					b.Fatal(err)
				}
				name := fmt.Sprintf("%s/%s-%s", op.name, names[dk], names[sk])
				b.Run(name+"/impl=FromBuffer+Validate+"+op.name, func(b *testing.B) {
					b.ReportAllocs()
					var tmp Bitmap
					for i := 0; i < b.N; i++ {
						rb := dst.Clone()
						if _, err := tmp.FromBuffer(buf); err != nil {
							b.Fatal(err)
						}
						if err := tmp.Validate(); err != nil {
							b.Fatal(err)
						}
						op.inPlace(rb, &tmp)
					}
				})
				b.Run(name+"/impl="+op.name+"FromBuffer", func(b *testing.B) {
					b.ReportAllocs()
					for i := 0; i < b.N; i++ {
						rb := dst.Clone()
						if _, err := op.fromBuffer(rb, buf); err != nil {
							b.Fatal(err)
						}
					}
				})
			}
		}
	}
}

// The functions must not force the callers to allocate their buffers on the heap.
func TestFromBufferOps_StackBuffer(t *testing.T) {
	rb := BitmapOf(1, 2, 3, 200000, 200001)
	data, err := BitmapOf(2, 3, 4, 100000, 200000).ToBytes()
	require.NoError(t, err)
	var dst *Bitmap
	run := func(op func(buf []byte) (int64, error)) float64 {
		return testing.AllocsPerRun(100, func() {
			dst = rb.Clone()
			_, err := op(data)
			require.NoError(t, err)
		})
	}
	for name, allocs := range map[string][2]float64{
		"or": {
			run(func(buf []byte) (int64, error) { return dst.OrFromBuffer(buf) }),
			run(func(buf []byte) (int64, error) {
				var page [4096]byte
				return dst.OrFromBuffer(page[:copy(page[:], buf)])
			}),
		},
		"and": {
			run(func(buf []byte) (int64, error) { return dst.AndFromBuffer(buf) }),
			run(func(buf []byte) (int64, error) {
				var page [4096]byte
				return dst.AndFromBuffer(page[:copy(page[:], buf)])
			}),
		},
		"andnot": {
			run(func(buf []byte) (int64, error) { return dst.AndNotFromBuffer(buf) }),
			run(func(buf []byte) (int64, error) {
				var page [4096]byte
				return dst.AndNotFromBuffer(page[:copy(page[:], buf)])
			}),
		},
		"xor": {
			run(func(buf []byte) (int64, error) { return dst.XorFromBuffer(buf) }),
			run(func(buf []byte) (int64, error) {
				var page [4096]byte
				return dst.XorFromBuffer(page[:copy(page[:], buf)])
			}),
		},
	} {
		require.Equal(t, allocs[0], allocs[1], name)
	}
}
