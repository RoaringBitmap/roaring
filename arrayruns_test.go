package roaring

import (
	"fmt"
	"math"
	"math/rand"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// arrayNumberOfRunsRef is the reference run count of sorted deduplicated s
func arrayNumberOfRunsRef(s []uint16) int {
	runs := 0
	for i, x := range s {
		if i == 0 || x != s[i-1]+1 {
			runs++
		}
	}
	return runs
}

// randomRunsArray returns up to n sorted values in runs of up to maxRunLen.
func randomRunsArray(r *rand.Rand, n, maxRunLen int) []uint16 {
	s := make([]uint16, 0, n)
	x := r.Intn(100)
	for len(s) < n && x <= math.MaxUint16 {
		for l := 1 + r.Intn(maxRunLen); l > 0 && len(s) < n && x <= math.MaxUint16; l-- {
			s = append(s, uint16(x))
			x++
		}
		x += 1 + r.Intn(maxRunLen*2)
	}
	return s
}

func TestArrayNumberOfRunsUpTo(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	for iter := 0; iter < 3000; iter++ {
		n := iter % 200 // all tails of the 64-value blocks
		if iter >= 1000 {
			n = r.Intn(arrayDefaultMaxSize + 1)
		}
		s := randomRunsArray(r, n, 1+r.Intn(8))
		want := arrayNumberOfRunsRef(s)
		require.Equal(t, want, (&arrayContainer{content: s}).numberOfRunsUpTo(math.MaxInt), "iter %d, n %d", iter, len(s))
		for _, limit := range []int{0, 1, want / 2, want - 1, want, want + 1} {
			got := (&arrayContainer{content: s}).numberOfRunsUpTo(limit)
			if want <= limit {
				require.Equal(t, want, got, "iter %d, n %d, limit %d", iter, len(s), limit)
			} else {
				require.True(t, got > limit && got <= want, "iter %d, n %d, limit %d: %d runs, got %d", iter, len(s), limit, want, got)
			}
		}
	}

	// not sorted or not deduplicated content panics, wherever the bad pair is
	for n := 2; n < 200; n++ {
		s := randomRunsArray(r, n, 3)
		if len(s) < 2 {
			continue
		}
		for i := 1; i < len(s); i++ {
			bad := append([]uint16(nil), s...)
			bad[i] = bad[i-1] // duplicate
			assert.Panics(t, func() { (&arrayContainer{content: bad}).numberOfRunsUpTo(math.MaxInt) }, "n %d, duplicate at %d", len(s), i)
			if bad[i-1] > 0 {
				bad[i] = bad[i-1] - 1 // not sorted
				assert.Panics(t, func() { (&arrayContainer{content: bad}).numberOfRunsUpTo(math.MaxInt) }, "n %d, unsorted at %d", len(s), i)
			}
		}
	}
}

// TestArrayRunBreaks checks the SIMD kernel directly: numberOfRunsUpTo would
// hide its errors by falling back to the scalar loop.
func TestArrayRunBreaks(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	for iter := 0; iter < 3000; iter++ {
		n := iter % 200
		if iter >= 1000 {
			n = r.Intn(arrayDefaultMaxSize + 1)
		}
		s := randomRunsArray(r, n, 1+r.Intn(8))
		if len(s) == 0 {
			continue
		}
		breaks, counted := arrayRunBreaks(s, math.MaxInt)
		require.True(t, counted >= 1 && counted <= len(s), "iter %d, n %d: counted %d", iter, len(s), counted)
		want := arrayNumberOfRunsRef(s[:counted]) - 1
		require.Equal(t, want, breaks, "iter %d, n %d", iter, len(s))
		for _, limit := range []int{0, want / 2, want, want + 1} {
			got, _ := arrayRunBreaks(s, limit)
			if want+1 <= limit {
				require.Equal(t, want, got, "iter %d, n %d, limit %d", iter, len(s), limit)
			} else {
				require.True(t, got+1 > limit && got <= want, "iter %d, n %d, limit %d: %d breaks, got %d", iter, len(s), limit, want, got)
			}
		}
	}
	for n := 2; n < 200; n++ {
		s := randomRunsArray(r, n, 3)
		for i := 1; i < len(s); i++ {
			bad := append([]uint16(nil), s...)
			bad[i] = bad[i-1] // duplicate
			breaks, counted := arrayRunBreaks(bad, math.MaxInt)
			if i < counted {
				require.Equal(t, -1, breaks, "n %d, duplicate at %d", len(s), i)
			} else {
				require.Equal(t, arrayNumberOfRunsRef(bad[:counted])-1, breaks, "n %d, duplicate at %d", len(s), i)
			}
			if bad[i-1] > 0 && i < counted {
				bad[i] = bad[i-1] - 1 // not sorted
				breaks, _ = arrayRunBreaks(bad, math.MaxInt)
				require.Equal(t, -1, breaks, "n %d, unsorted at %d", len(s), i)
			}
		}
	}
}

func TestArrayToEfficientContainerRuns(t *testing.T) {
	// check the choice around the early-stop threshold
	r := rand.New(rand.NewSource(1))
	for iter := 0; iter < 2000; iter++ {
		s := randomRunsArray(r, 1+r.Intn(arrayDefaultMaxSize), 1+r.Intn(4))
		ac := &arrayContainer{content: s}
		runs := arrayNumberOfRunsRef(s)
		wantRun := runContainer16SerializedSizeInBytes(runs) < arrayContainerSizeInBytes(len(s))
		_, isRun := ac.toEfficientContainer().(*runContainer16)
		require.Equal(t, wantRun, isRun, "iter %d: n %d, runs %d", iter, len(s), runs)
	}
}

func BenchmarkArrayContainerRuns(b *testing.B) {
	for _, card := range []int{64, 256, 1024, 4096} {
		r := rand.New(rand.NewSource(1))
		ac := newArrayContainer()
		for ac.getCardinality() < card {
			ac.iadd(uint16(r.Intn(1 << 16))) // sparse, i.e. not run compressible
		}
		b.Run(fmt.Sprintf("numberOfRuns/card=%d", card), func(b *testing.B) {
			for i := 0; i < b.N; i++ {
				ac.numberOfRuns()
			}
		})
		b.Run(fmt.Sprintf("toEfficientContainer/card=%d", card), func(b *testing.B) {
			for i := 0; i < b.N; i++ {
				ac.toEfficientContainer()
			}
		})
	}
}
