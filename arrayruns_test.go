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

// randomRunsArray returns a sorted deduplicated array of n values made of runs
// of random lengths up to maxRunLen, so that both dense and sparse arrays and
// the run count thresholds are covered.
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

// testArrayNumberOfRunsUpTo checks arrayNumberOfRunsUpTo with the currently
// selected implementation against the reference count
func testArrayNumberOfRunsUpTo(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	for iter := 0; iter < 3000; iter++ {
		n := iter % 100 // all tails of the vector widths
		if iter >= 1000 {
			n = r.Intn(arrayDefaultMaxSize + 1)
		}
		s := randomRunsArray(r, n, 1+r.Intn(8))
		want := arrayNumberOfRunsRef(s)
		require.Equal(t, want, arrayNumberOfRunsUpTo(s, math.MaxInt), "iter %d, n %d", iter, len(s))
		for _, limit := range []int{0, 1, want / 2, want - 1, want, want + 1} {
			got := arrayNumberOfRunsUpTo(s, limit)
			if want <= limit {
				require.Equal(t, want, got, "iter %d, n %d, limit %d", iter, len(s), limit)
			} else {
				require.True(t, got > limit && got <= want, "iter %d, n %d, limit %d: %d runs, got %d", iter, len(s), limit, want, got)
			}
		}
	}

	// not sorted or not deduplicated content panics, wherever the bad pair is
	for n := 2; n < 100; n++ {
		s := randomRunsArray(r, n, 3)
		if len(s) < 2 {
			continue
		}
		for i := 1; i < len(s); i++ {
			bad := append([]uint16(nil), s...)
			bad[i] = bad[i-1] // duplicate
			assert.Panics(t, func() { arrayNumberOfRunsUpTo(bad, math.MaxInt) }, "n %d, duplicate at %d", len(s), i)
			if bad[i-1] > 0 {
				bad[i] = bad[i-1] - 1 // not sorted
				assert.Panics(t, func() { arrayNumberOfRunsUpTo(bad, math.MaxInt) }, "n %d, unsorted at %d", len(s), i)
			}
		}
	}
}

// testArrayRunBreaksKernel checks a vectorized kernel directly (the wrappers fall
// back to the scalar count on its "not sorted" result, which would hide errors):
// it must return the exact number of run breaks in the full vectors of width
// values, or in all values if tail is set (unless it stops early beyond limit),
// and -1 only if the content is not sorted and deduplicated there. Kernels which
// count the tail need more than width values.
func testArrayRunBreaksKernel(t *testing.T, kernel func(s []uint16, limit int) int, width int, tail bool) {
	counted := func(s []uint16) int { // the number of values counted by the kernel
		if tail {
			return len(s)
		}
		return 1 + (len(s)-1)/width*width
	}
	breaksRef := func(s []uint16) int {
		if len(s) == 0 {
			return 0
		}
		return arrayNumberOfRunsRef(s[:counted(s)]) - 1
	}
	minLen := 1
	if tail {
		minLen = width + 1
	}
	r := rand.New(rand.NewSource(1))
	for iter := 0; iter < 3000; iter++ {
		n := minLen + iter%(4*width)
		if iter >= 1000 {
			n = minLen + r.Intn(arrayDefaultMaxSize-minLen+1)
		}
		s := randomRunsArray(r, n, 1+r.Intn(8))
		if len(s) < minLen {
			continue // randomRunsArray may return fewer values near the end of the range
		}
		want := breaksRef(s)
		require.Equal(t, want, kernel(s, math.MaxInt), "iter %d, n %d", iter, len(s))
		for _, limit := range []int{0, want / 2, want, want + 1} {
			got := kernel(s, limit)
			if want+1 <= limit {
				require.Equal(t, want, got, "iter %d, n %d, limit %d", iter, len(s), limit)
			} else {
				require.True(t, got+1 > limit && got <= want, "iter %d, n %d, limit %d: %d breaks, got %d", iter, len(s), limit, want, got)
			}
		}
	}
	for n := max(2, minLen); n < 5*width; n++ {
		s := randomRunsArray(r, n, 3)
		if len(s) < minLen {
			continue
		}
		end := counted(s)
		for i := 1; i < len(s); i++ {
			bad := append([]uint16(nil), s...)
			bad[i] = bad[i-1] // duplicate
			want := breaksRef(bad)
			if i < end {
				want = -1
			}
			require.Equal(t, want, kernel(bad, math.MaxInt), "n %d, duplicate at %d", len(s), i)
			if bad[i-1] > 0 && i < end {
				bad[i] = bad[i-1] - 1 // not sorted
				require.Equal(t, -1, kernel(bad, math.MaxInt), "n %d, unsorted at %d", len(s), i)
			}
		}
	}
}

func TestArrayNumberOfRunsUpTo(t *testing.T) {
	testArrayNumberOfRunsUpTo(t)
}

func TestArrayToEfficientContainerRuns(t *testing.T) {
	// toEfficientContainer stops counting runs once a run container can't be
	// smaller, check the choice around the threshold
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
