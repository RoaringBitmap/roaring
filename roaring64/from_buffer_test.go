package roaring64

import (
	"bytes"
	"encoding/binary"
	"math"
	"math/rand"
	"runtime"
	"slices"
	"sync"
	"testing"

	"github.com/RoaringBitmap/roaring/v2"
)

// fromBufferOp is an in-place operation with a serialized bitmap, and the same
// operation with bitmaps in memory.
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
	{"Xor", (*Bitmap).XorFromBuffer, Xor, (*Bitmap).Xor},
}

// checkFromBufferOp applies op to dst and buf, and compares with ReadFrom,
// Validate and the operation in memory: the same inputs must be accepted, with
// the same result, and rejected inputs must leave the receiver unchanged. The
// input must neither be modified nor be referenced by the result, and clones of
// the receiver must not change. It returns the error of op.
func checkFromBufferOp(t *testing.T, op fromBufferOp, dst *Bitmap, buf []byte, cow bool) error {
	t.Helper()

	ref := New()
	wantN, refErr := ref.ReadFrom(bytes.NewReader(buf))
	if refErr == nil {
		refErr = ref.Validate()
	}

	got := dst.Clone()
	got.SetCopyOnWrite(cow)
	shared := got.Clone()
	modified := got.Clone()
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
		want = op.reference(dst, ref)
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
	if got.GetCopyOnWrite() != cow {
		t.Fatalf("%s: copy-on-write setting changed", op.name)
	}

	// the result must not share anything that a clone can modify
	modified.Flip(0, 1<<17)
	modified.AddRange(3<<32, 3<<32+10)
	modified.RunOptimize()
	if !got.Equals(want) {
		t.Fatalf("%s: result modified through a clone of the receiver", op.name)
	}

	// the clone must not share anything that the result can modify
	got.Flip(0, 1<<17)
	got.AddRange(3<<32, 3<<32+10)
	if vErr := shared.Validate(); vErr != nil || !shared.Equals(dst) {
		t.Fatalf("%s: clone of the receiver modified (%v)", op.name, vErr)
	}
	return err
}

// randomOpBitmap returns a bitmap with containers of random types in up to
// maxBuckets buckets among 2*maxBuckets possible ones, spread over all keys.
func randomOpBitmap(rng *rand.Rand, maxBuckets int) *Bitmap {
	rb := New()
	for n := rng.Intn(maxBuckets + 1); n > 0; n-- {
		bucket := uint64(rng.Intn(2 * maxBuckets))
		if bucket%2 == 1 {
			bucket = math.MaxUint32 - bucket
		}
		for c := rng.Intn(3); c >= 0; c-- {
			base := bucket<<32 | uint64(rng.Intn(4))*0x5555<<16
			switch rng.Intn(6) {
			case 0:
				for i := rng.Intn(300); i >= 0; i-- {
					rb.Add(base + uint64(rng.Intn(1<<16)))
				}
			case 1:
				for i := 4000 + rng.Intn(5000); i >= 0; i-- {
					rb.Add(base + uint64(rng.Intn(1<<16)))
				}
			case 2:
				for i := rng.Intn(20); i >= 0; i-- {
					start := base + uint64(rng.Intn(1<<16-300))
					rb.AddRange(start, start+uint64(rng.Intn(300))+1)
				}
			case 3:
				rb.AddRange(base, base+1<<16-1)
			default:
				rb.Add(base + uint64(rng.Intn(8)))
			}
		}
	}
	if rng.Intn(3) != 0 {
		rb.RunOptimize()
	}
	return rb
}

func mustPortableBytes(t testing.TB, rb *Bitmap) []byte {
	t.Helper()
	buf, err := rb.ToPortableBytes()
	if err != nil {
		t.Fatal(err)
	}
	return buf
}

func TestFromBufferOpsRandom(t *testing.T) {
	rng := rand.New(rand.NewSource(64))
	for _, op := range fromBufferOps {
		for i := 0; i < 400; i++ {
			maxBuckets := 1 + rng.Intn(12)
			dst, src := randomOpBitmap(rng, maxBuckets), randomOpBitmap(rng, maxBuckets)
			if i%4 == 0 {
				// some buckets are equal
				src = Or(src, dst)
				src.RemoveRange(1<<32, 3<<32)
			}
			buf := mustPortableBytes(t, src)
			if i%3 == 0 {
				buf = append(buf, 1, 2, 3) // must be ignored
			}
			if err := checkFromBufferOp(t, op, dst, buf, i%2 == 0); err != nil {
				t.Fatal(err)
			}
		}
	}
}

// serializeBuckets writes the buckets without any check.
func serializeBuckets(t testing.TB, count uint64, keys []uint32, bitmaps ...*roaring.Bitmap) []byte {
	t.Helper()
	buf := binary.LittleEndian.AppendUint64(nil, count)
	for i, b := range bitmaps {
		buf = binary.LittleEndian.AppendUint32(buf, keys[i])
		content, err := b.ToBytes()
		if err != nil {
			t.Fatal(err)
		}
		buf = append(buf, content...)
	}
	return buf
}

func TestFromBufferOpsInvalid(t *testing.T) {
	one, two := roaring.BitmapOf(1, 2, 3), roaring.BitmapOf(4, 1<<20)
	run := roaring.New()
	run.AddRange(5, 5000)
	run.RunOptimize()
	valid := serializeBuckets(t, 3, []uint32{0, 7, math.MaxUint32}, one, two, run)
	badContent := bytes.Clone(valid)
	badContent[8+4+16], badContent[8+4+18] = 9, 3 // the values of the first array

	invalid := map[string][]byte{
		"decreasing keys":    serializeBuckets(t, 2, []uint32{7, 3}, one, two),
		"equal keys":         serializeBuckets(t, 2, []uint32{7, 7}, one, two),
		"empty bucket":       serializeBuckets(t, 2, []uint32{0, 7}, one, roaring.New()),
		"only empty bucket":  serializeBuckets(t, 1, []uint32{0}, roaring.New()),
		"one bucket missing": serializeBuckets(t, 3, []uint32{0, 7}, one, two),
		"many buckets":       serializeBuckets(t, 1<<32, []uint32{0, 7}, one, two),
		"too many buckets":   serializeBuckets(t, math.MaxUint64, []uint32{0, 7}, one, two),
		"unsorted array":     badContent,
	}
	receivers := []*Bitmap{New(), BitmapOf(1, 7<<32, 9<<32), randomOpBitmap(rand.New(rand.NewSource(3)), 8)}
	for _, op := range fromBufferOps {
		for _, dst := range receivers {
			for _, cow := range []bool{false, true} {
				if err := checkFromBufferOp(t, op, dst, valid, cow); err != nil {
					t.Fatal(err)
				}
				if err := checkFromBufferOp(t, op, dst, serializeBuckets(t, 0, nil), cow); err != nil {
					t.Fatal(err)
				}
				for name, buf := range invalid {
					if checkFromBufferOp(t, op, dst, buf, cow) == nil {
						t.Fatalf("%s: %s: expected an error", op.name, name)
					}
				}
				for n := range valid {
					if checkFromBufferOp(t, op, dst, valid[:n:n], cow) == nil {
						t.Fatalf("%s: truncated to %d bytes: expected an error", op.name, n)
					}
				}
			}
		}
	}
}

// With copy-on-write, an operation copies only the containers that it modifies.
func TestFromBufferOpsShared(t *testing.T) {
	rb := New()
	for i := uint64(0); i < 100; i++ {
		for v := uint64(0); v < 1<<16; v += 2 {
			rb.Add(i<<16 | v)
		}
	}
	rb.SetCopyOnWrite(true)
	buf := mustPortableBytes(t, BitmapOf(1, 5<<16))
	for _, op := range fromBufferOps {
		if op.name == "And" {
			continue // it drops the containers
		}
		clone := rb.Clone()
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		_, err := op.fromBuffer(clone, buf)
		runtime.ReadMemStats(&after)
		if err != nil {
			t.Fatal(err)
		}
		if bytes := after.TotalAlloc - before.TotalAlloc; bytes > 50000 {
			t.Errorf("%s: %d bytes allocated", op.name, bytes)
		}
	}
}

// A 32-bit bitmap wrapped with Roaring32AsRoaring64 can be modified after an
// operation with a clone that uses copy-on-write: the result must not change.
func TestFromBufferOpsBorrowed(t *testing.T) {
	sources := []struct {
		name string
		make func(t *testing.T, wrapped *Bitmap) *Bitmap
	}{
		{"clone", func(_ *testing.T, wrapped *Bitmap) *Bitmap { return wrapped.Clone() }},
		{"clone of a clone", func(_ *testing.T, wrapped *Bitmap) *Bitmap { return wrapped.Clone().Clone() }},
		{"flip after", func(_ *testing.T, wrapped *Bitmap) *Bitmap { return Flip(wrapped.Clone(), 9<<32, 9<<32+5) }},
		{"flip before", func(_ *testing.T, wrapped *Bitmap) *Bitmap {
			wrapped.highlowcontainer.keys[0] = 1
			flipped := Flip(wrapped.Clone(), 0, 5)
			flipped.RemoveRange(0, 1<<32)
			flipped.highlowcontainer.keys[0] = 0
			return flipped
		}},
		{"merged", func(t *testing.T, wrapped *Bitmap) *Bitmap {
			wrapped.Add(5 << 32)
			clone := wrapped.Clone()
			if _, err := clone.OrFromBuffer(mustPortableBytes(t, BitmapOf(3<<32))); err != nil {
				t.Fatal(err)
			}
			return clone
		}},
	}
	for _, op := range fromBufferOps {
		for _, source := range sources {
			bm32 := roaring.BitmapOf(1, 2<<16, 3<<16, 3<<16+1)
			wrapped := Roaring32AsRoaring64(bm32)
			wrapped.SetCopyOnWrite(true)
			rb := source.make(t, wrapped)
			if !rb.highlowcontainer.needCopyOnWrite[0] || rb.highlowcontainer.containers[0] != bm32 {
				t.Fatalf("%s: the 32-bit bitmap is not shared", source.name)
			}
			if _, err := op.fromBuffer(rb, mustPortableBytes(t, BitmapOf(1<<16, 2<<16, 3<<16))); err != nil {
				t.Fatal(err)
			}
			want := rb.ToArray()
			bm32.Remove(1)
			bm32.Remove(3<<16 + 1)
			bm32.Add(3<<16 + 7)
			if err := rb.Validate(); err != nil {
				t.Errorf("%s, %s: %v", op.name, source.name, err)
			}
			if !slices.Equal(rb.ToArray(), want) {
				t.Errorf("%s, %s: the result changed with the 32-bit bitmap", op.name, source.name)
			}
		}
	}
}

// Clones that use copy-on-write can be modified by different goroutines: this is
// for the race detector.
func TestFromBufferOpsConcurrentClones(t *testing.T) {
	bitmaps := []*Bitmap{BitmapOf(1, 1<<16, 1<<17), Roaring32AsRoaring64(roaring.BitmapOf(1, 1<<16, 1<<17))}
	buf := mustPortableBytes(t, BitmapOf(1, 5))
	for _, rb := range bitmaps {
		rb.SetCopyOnWrite(true)
		var wg sync.WaitGroup
		for _, op := range append(fromBufferOps, fromBufferOps...) {
			clone := rb.Clone()
			wg.Add(1)
			go func() {
				defer wg.Done()
				if _, err := op.fromBuffer(clone, buf); err != nil {
					t.Error(err)
				}
				clone.Add(9)
			}()
		}
		wg.Wait()
		if !rb.Equals(BitmapOf(1, 1<<16, 1<<17)) {
			t.Error("the original changed")
		}
	}
}

func TestFromBufferOpsSmallestBuckets(t *testing.T) {
	// the header allows run containers, but there is none
	bucket := []byte{0x3b, 0x30, 0, 0, 0, 5, 0, 0, 0, 7, 0}
	for _, op := range fromBufferOps {
		for count := 0; count < 4; count++ {
			buf := binary.LittleEndian.AppendUint64(nil, uint64(count))
			for key := 0; key < count; key++ {
				buf = binary.LittleEndian.AppendUint32(buf, uint32(key))
				buf = append(buf, bucket...)
			}
			for _, dst := range []*Bitmap{New(), BitmapOf(5<<16+7, 1<<32)} {
				if err := checkFromBufferOp(t, op, dst, buf, false); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
}

func FuzzFromBufferOps(f *testing.F) {
	rng := rand.New(rand.NewSource(1))
	receivers := []*Bitmap{New(), BitmapOf(0, 1, 1<<32, 5<<32)}
	for i := 0; i < 6; i++ {
		receivers = append(receivers, randomOpBitmap(rng, 4))
	}
	f.Add(serializeBuckets(f, 0, nil), uint8(0), uint8(0), true)
	f.Add(serializeBuckets(f, 2, []uint32{0, 7}, roaring.BitmapOf(1, 2), roaring.BitmapOf(3)), uint8(0), uint8(1), false)
	for i := range receivers {
		f.Add(mustPortableBytes(f, receivers[i]), uint8(i), uint8(i+1), i%2 == 0)
	}
	f.Fuzz(func(t *testing.T, buf []byte, op, receiver uint8, cow bool) {
		_ = checkFromBufferOp(t, fromBufferOps[int(op)%len(fromBufferOps)], receivers[int(receiver)%len(receivers)], buf, cow)
	})
}

// BenchmarkFromBufferOps applies each operation to a copy of the receiver. The
// time includes making the copy, which is reported separately.
func BenchmarkFromBufferOps(b *testing.B) {
	rng := rand.New(rand.NewSource(1))
	shapes := []struct {
		name string
		make func() *Bitmap
	}{
		{"sparse", func() *Bitmap { // a value or two per bucket, half of the buckets in common
			rb := New()
			for i := 0; i < 2000; i++ {
				rb.Add(uint64(rng.Intn(3000))<<32 + uint64(rng.Intn(1<<16)))
			}
			return rb
		}},
		{"arrays", func() *Bitmap {
			rb := New()
			for i := 0; i < 40000; i++ {
				rb.Add(uint64(rng.Intn(4))<<32 + uint64(rng.Intn(10<<16)))
			}
			return rb
		}},
		{"bitmaps", func() *Bitmap {
			rb := New()
			for i := 0; i < 400000; i++ {
				rb.Add(uint64(rng.Intn(4))<<32 + uint64(rng.Intn(5<<16)))
			}
			return rb
		}},
		{"runs", func() *Bitmap {
			rb := New()
			for i := uint64(0); i < 4000; i++ {
				start := (i%4)<<32 + i/4*650 + uint64(rng.Intn(300))
				rb.AddRange(start, start+300)
			}
			rb.RunOptimize()
			return rb
		}},
	}
	for _, shape := range shapes {
		dst, src := shape.make(), shape.make()
		buf := mustPortableBytes(b, src)
		b.Run("copy/"+shape.name, func(b *testing.B) {
			for i := 0; i < b.N; i++ {
				_ = dst.Clone()
			}
		})
		for _, op := range fromBufferOps {
			b.Run(op.name+"/"+shape.name+"/impl=ReadFrom+Validate+"+op.name, func(b *testing.B) {
				b.ReportAllocs()
				for i := 0; i < b.N; i++ {
					rb, tmp := dst.Clone(), New()
					if _, err := tmp.ReadFrom(bytes.NewReader(buf)); err != nil {
						b.Fatal(err)
					}
					if err := tmp.Validate(); err != nil {
						b.Fatal(err)
					}
					op.inPlace(rb, tmp)
				}
			})
			b.Run(op.name+"/"+shape.name+"/impl=FromUnsafeBytes+Validate+"+op.name, func(b *testing.B) {
				b.ReportAllocs()
				for i := 0; i < b.N; i++ {
					rb, tmp := dst.Clone(), New()
					if _, err := tmp.FromUnsafeBytes(buf); err != nil {
						b.Fatal(err)
					}
					if err := tmp.Validate(); err != nil {
						b.Fatal(err)
					}
					op.inPlace(rb, tmp)
				}
			})
			b.Run(op.name+"/"+shape.name+"/impl="+op.name+"FromBuffer", func(b *testing.B) {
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
