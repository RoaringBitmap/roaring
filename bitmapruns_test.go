package roaring

import (
	"fmt"
	"math"
	"math/rand"
	"testing"

	"github.com/stretchr/testify/require"
)

// popcntRunStartsRef counts run starts in s[1:] bit by bit
func popcntRunStartsRef(s []uint64) uint64 {
	cnt := uint64(0)
	for i := 1; i < len(s); i++ {
		for j := 0; j < 64; j++ {
			prev := s[i-1]>>63 != 0
			if j > 0 {
				prev = s[i]>>(j-1)&1 != 0
			}
			if s[i]>>j&1 != 0 && !prev {
				cnt++
			}
		}
	}
	return cnt
}

// runStartsTestSlices returns slices of lengths 0-70 and 1024 with various
// patterns, including alternating bits and zero blocks.
func runStartsTestSlices(r *rand.Rand) [][]uint64 {
	gens := []func(i int) uint64{
		func(int) uint64 { return r.Uint64() },
		func(int) uint64 { return r.Uint64() & r.Uint64() & r.Uint64() },
		func(int) uint64 { return 0x5555555555555555 },
		func(int) uint64 { return 0xAAAAAAAAAAAAAAAA },
		func(int) uint64 { return math.MaxUint64 },
		func(int) uint64 { return 0 },
		func(i int) uint64 { // zero blocks between random words
			if i/8%2 == 0 {
				return 0
			}
			return r.Uint64()
		},
		func(int) uint64 { // long runs
			if r.Intn(4) == 0 {
				return r.Uint64()
			}
			return []uint64{0, math.MaxUint64}[r.Intn(2)]
		},
	}
	var res [][]uint64
	for _, n := range append([]int{1024}, func() []int {
		ns := make([]int, 71)
		for i := range ns {
			ns[i] = i
		}
		return ns
	}()...) {
		for _, gen := range gens {
			s := make([]uint64, n)
			for i := range s {
				s[i] = gen(i)
			}
			res = append(res, s)
		}
	}
	return res
}

// testPopcntRunStartsKernel checks a run starts kernel against the reference
func testPopcntRunStartsKernel(t *testing.T, kernel func(s []uint64) uint64) {
	r := rand.New(rand.NewSource(1))
	for i, s := range runStartsTestSlices(r) {
		require.Equal(t, popcntRunStartsRef(s), kernel(s), "slice %d, len %d", i, len(s))
	}
}

func TestPopcntRunStarts(t *testing.T) {
	if !hasPopcntRunStarts() {
		t.Skip("no SIMD kernel")
	}
	testPopcntRunStartsKernel(t, popcntRunStarts)
}

func TestBitmapNumberOfRunsUpTo(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	for iter, s := range runStartsTestSlices(r) {
		if len(s) != 1024 {
			continue
		}
		bc := newBitmapContainer()
		copy(bc.bitmap, s)
		bc.computeCardinality()
		want := 0
		if bc.cardinality > 0 {
			want = int(popcntRunStartsRef(append([]uint64{0}, s...)))
		}
		require.Equal(t, want, bc.numberOfRuns(), "iter %d", iter)
		for _, limit := range []int{0, 1, want / 2, want - 1, want, want + 1} {
			for _, got := range []int{bc.numberOfRunsUpTo(limit), bc.numberOfRunsUpToGo(limit)} {
				if want <= limit {
					require.Equal(t, want, got, "iter %d, limit %d", iter, limit)
				} else {
					require.True(t, got > limit && got <= want, "iter %d, limit %d: %d runs, got %d", iter, limit, want, got)
				}
			}
		}
	}
}

func BenchmarkBitmapContainerRuns(b *testing.B) {
	r := rand.New(rand.NewSource(1))
	for _, tc := range []struct {
		name string
		gen  func(bc *bitmapContainer)
	}{
		{"random-30000", func(bc *bitmapContainer) {
			for bc.cardinality < 30000 {
				bc.iadd(uint16(r.Intn(1 << 16)))
			}
		}},
		{"random-5000", func(bc *bitmapContainer) {
			for bc.cardinality < 5000 {
				bc.iadd(uint16(r.Intn(1 << 16)))
			}
		}},
		{"runs-100", func(bc *bitmapContainer) {
			for i := 0; i < 100; i++ {
				start := r.Intn(1<<16 - 600)
				for x := start; x < start+500; x++ {
					bc.iadd(uint16(x))
				}
			}
		}},
		{"alternating", func(bc *bitmapContainer) { // earliest exit
			for i := range bc.bitmap {
				bc.bitmap[i] = 0x5555555555555555
			}
			bc.computeCardinality()
		}},
		{"clustered", func(bc *bitmapContainer) { // mostly zero blocks
			for i := 900; i < 1000; i++ {
				bc.bitmap[i] = r.Uint64()
			}
			bc.computeCardinality()
		}},
	} {
		bc := newBitmapContainer()
		tc.gen(bc)
		b.Run(fmt.Sprintf("numberOfRuns/%s", tc.name), func(b *testing.B) {
			for i := 0; i < b.N; i++ {
				bc.numberOfRuns()
			}
		})
		b.Run(fmt.Sprintf("toEfficientContainer/%s", tc.name), func(b *testing.B) {
			for i := 0; i < b.N; i++ {
				bc.toEfficientContainer()
			}
		})
	}
}
