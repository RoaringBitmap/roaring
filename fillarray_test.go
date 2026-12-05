package roaring

import (
	"encoding/binary"
	"math/bits"
	"math/rand"
	"testing"
)

func fillArrayTestBitmap(cardinality int, seed int64) *bitmapContainer {
	r := rand.New(rand.NewSource(seed))
	bc := newBitmapContainer()
	for bc.cardinality < cardinality {
		bc.iadd(uint16(r.Intn(65536)))
	}
	return bc
}

func wordsToValues(words []uint64) []uint16 {
	out := make([]uint16, 0, 65536)
	for k, w := range words {
		for w != 0 {
			out = append(out, uint16(k*64+bits.TrailingZeros64(w)))
			w &= w - 1
		}
	}
	return out
}

func combineWords(a, b []uint64, op func(x, y uint64) uint64) []uint64 {
	out := make([]uint64, len(a))
	for i := range a {
		out[i] = op(a[i], b[i])
	}
	return out
}

// cardinalities straddle the skip/compress crossover and the 32-values-per-
// store and 64-values-per-word boundaries.
var fillArrayTestCardinalities = []int{0, 1, 31, 32, 33, 63, 64, 65, 511, 512, 513, 4096, 30000, 65535, 65536}

func TestFillArrayMatchesScalar(t *testing.T) {
	for _, cardinality := range fillArrayTestCardinalities {
		bc := fillArrayTestBitmap(cardinality, int64(cardinality)+1)

		want := make([]uint16, cardinality)
		fillArrayScalar(bc.bitmap, want)
		got := make([]uint16, cardinality)
		bc.fillArray(got)
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("fillArray card=%d at %d: got %d want %d", cardinality, i, got[i], want[i])
			}
		}

		other := fillArrayTestBitmap(cardinality, int64(cardinality)+99)
		for _, tc := range []struct {
			name string
			op   func(x, y uint64) uint64
			fn   func(container []uint16, bitmap1, bitmap2 []uint64)
		}{
			{"AND", func(x, y uint64) uint64 { return x & y }, fillArrayAND},
			{"ANDNOT", func(x, y uint64) uint64 { return x &^ y }, fillArrayANDNOT},
			{"XOR", func(x, y uint64) uint64 { return x ^ y }, fillArrayXOR},
		} {
			combined := combineWords(bc.bitmap, other.bitmap, tc.op)
			expected := wordsToValues(combined)
			got := make([]uint16, len(expected))
			tc.fn(got, bc.bitmap, other.bitmap)
			for i := range expected {
				if got[i] != expected[i] {
					t.Fatalf("fillArray%s card=%d at %d: got %d want %d",
						tc.name, cardinality, i, got[i], expected[i])
				}
			}
		}
	}
}

func benchFillArray(b *testing.B, cardinality int) {
	bc := fillArrayTestBitmap(cardinality, int64(cardinality)+1)
	out := make([]uint16, cardinality)
	for b.Loop() {
		bc.fillArray(out)
	}
	if cardinality > 0 {
		b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(b.N*cardinality), "ns/value")
	}
}

func BenchmarkFillArray(b *testing.B) {
	for _, c := range []int{64, 256, 512, 1024, 2048, 4096} {
		b.Run("card="+itoaFill(c), func(b *testing.B) { benchFillArray(b, c) })
	}
}

func BenchmarkFillArrayAND(b *testing.B) {
	// source containers sized so the AND lands at or below arrayDefaultMaxSize,
	// the only regime in which fillArrayAND is reached
	for _, src := range []int{4096, 8192, 12288, 16384} {
		a := fillArrayTestBitmap(src, 11)
		c := fillArrayTestBitmap(src, 22)
		n := 0
		for i := range a.bitmap {
			n += bits.OnesCount64(a.bitmap[i] & c.bitmap[i])
		}
		out := make([]uint16, n)
		b.Run("src="+itoaFill(src)+"/out="+itoaFill(n), func(b *testing.B) {
			for b.Loop() {
				fillArrayAND(out, a.bitmap, c.bitmap)
			}
			b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(b.N*n), "ns/value")
		})
	}
}

func itoaFill(v int) string {
	if v == 0 {
		return "0"
	}
	var buf [12]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	return string(buf[i:])
}

// End to end: bitmapContainer.and / andNot / xor when the result is small
// enough to become an array container, which is the only way the two-input
// fillArray helpers are reached.
func benchBitmapToArrayOp(b *testing.B, srcCardinality int, op func(x, y *bitmapContainer) container) {
	x := fillArrayTestBitmap(srcCardinality, 11)
	y := fillArrayTestBitmap(srcCardinality, 22)
	for b.Loop() {
		c := op(x, y)
		if c == nil {
			b.Fatal("nil container")
		}
	}
}

func BenchmarkBitmapContainerToArrayOps(b *testing.B) {
	for _, src := range []int{4096, 8192, 16384} {
		b.Run("and/src="+itoaFill(src), func(b *testing.B) {
			benchBitmapToArrayOp(b, src, func(x, y *bitmapContainer) container { return x.andBitmap(y) })
		})
		b.Run("andNot/src="+itoaFill(src), func(b *testing.B) {
			benchBitmapToArrayOp(b, src, func(x, y *bitmapContainer) container { return x.andNotBitmap(y) })
		})
	}
}

// The vector decoders must never write past the destination slice, even when
// it is too short for the values (a caller-supplied slice of the wrong size, or
// a bitmap whose stored cardinality was forged and not validated). They must
// behave like the scalar loops: panic at the slice bound, and leave the memory
// after the slice untouched.
func TestVectorFillRespectsDestinationLength(t *testing.T) {
	const guard = 256

	expectPanic := func(t *testing.T, name string, f func()) {
		t.Helper()
		defer func() {
			if recover() == nil {
				t.Errorf("%s: expected a panic", name)
			}
		}()
		f()
	}

	t.Run("ToExistingArray", func(t *testing.T) {
		rb := New()
		rb.AddRange(0, 4097)
		if err := rb.Validate(); err != nil {
			t.Fatal(err)
		}
		card := int(rb.GetCardinality())
		for _, short := range []int{1, 2, 33, 64, 65} {
			buf := make([]uint32, card+guard)
			for i := range buf {
				buf[i] = 0xDEADBEEF
			}
			dst := buf[:card-short]
			expectPanic(t, "ToExistingArray", func() { rb.ToExistingArray(&dst) })
			for i := card - short; i < len(buf); i++ {
				if buf[i] != 0xDEADBEEF {
					t.Fatalf("short by %d: wrote %#x at index %d, past the slice", short, buf[i], i)
				}
			}
		}
	})

	fill16 := func(t *testing.T, name string, card int, f func(dst []uint16)) {
		t.Helper()
		for _, short := range []int{1, 2, 33, 64, 65} {
			if short > card {
				continue
			}
			buf := make([]uint16, card+guard)
			for i := range buf {
				buf[i] = 0xBEEF
			}
			expectPanic(t, name, func() { f(buf[:card-short]) })
			for i := card - short; i < len(buf); i++ {
				if buf[i] != 0xBEEF {
					t.Fatalf("%s card %d short by %d: wrote %#x at index %d, past the slice", name, card, short, buf[i], i)
				}
			}
		}
	}

	for _, card := range []int{100, 700, 2000, 4096} {
		a := fillArrayTestBitmap(card, 1)
		b := fillArrayTestBitmap(card, 2)
		fill16(t, "fillArray", card, func(dst []uint16) { a.fillArray(dst) })
		fill16(t, "fillArrayAND", int(popcntAndSlice(a.bitmap, b.bitmap)),
			func(dst []uint16) { fillArrayAND(dst, a.bitmap, b.bitmap) })
		fill16(t, "fillArrayANDNOT", int(popcntMaskSlice(a.bitmap, b.bitmap)),
			func(dst []uint16) { fillArrayANDNOT(dst, a.bitmap, b.bitmap) })
		fill16(t, "fillArrayXOR", int(popcntXorSlice(a.bitmap, b.bitmap)),
			func(dst []uint16) { fillArrayXOR(dst, a.bitmap, b.bitmap) })
	}

	// A serialized bitmap container whose header understates its cardinality:
	// deserialization accepts it, Validate rejects it. Using it without
	// validation may panic, but must not write out of bounds.
	t.Run("ForgedCardinality", func(t *testing.T) {
		rb := New()
		for i := uint32(3); rb.GetCardinality() < 8000; i += 7 {
			rb.Add(i)
		}
		data, err := rb.ToBytes()
		if err != nil {
			t.Fatal(err)
		}
		binary.LittleEndian.PutUint16(data[10:12], 4097-1)

		forged := New()
		if _, err := forged.FromBuffer(data); err != nil {
			t.Fatal(err)
		}
		if forged.Validate() == nil {
			t.Fatal("Validate accepted a forged cardinality")
		}
		expectPanic(t, "ToArray", func() { forged.ToArray() })

		forged = New()
		if err := forged.UnmarshalBinary(data); err != nil {
			t.Fatal(err)
		}
		// Dropping to 4096 values converts the container to an array
		// container sized from the forged cardinality.
		expectPanic(t, "Remove", func() { forged.Remove(3) })
	})
}
