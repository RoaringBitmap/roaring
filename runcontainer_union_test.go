package roaring

import (
	"fmt"
	"math/rand"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"
)

// unionValues is the reference: the sorted union of the values in a and b.
func unionValues(a, b []uint16) []uint16 {
	out := slices.Concat(a, b)
	slices.Sort(out)
	return slices.Compact(out)
}

func containerValues(c container) []uint16 {
	var out []uint16
	for it := c.getShortIterator(); it.hasNext(); {
		out = append(out, it.next())
	}
	return out
}

// randomRuns returns a run container of up to maxRuns runs starting at or
// after lo, each 1..maxLen long, separated by gaps of 1..maxGap.
func randomRuns(r *rand.Rand, lo, maxRuns, maxLen, maxGap int) *runContainer16 {
	var vals []uint16
	v := lo
	for k := 0; k < maxRuns && v < 1<<16; k++ {
		for end := min(v+1+r.Intn(maxLen), 1<<16); v < end; v++ {
			vals = append(vals, uint16(v))
		}
		v += 1 + r.Intn(maxGap)
	}
	return newRunContainer16FromVals(true, vals...)
}

func TestRunContainerUnionExhaustive(t *testing.T) {
	// every pair of subsets of an 8-value window, at both ends of the range
	for _, base := range []int{0, 1<<16 - 8} {
		for x := 0; x < 256; x++ {
			for y := 0; y < 256; y++ {
				var av, bv []uint16
				for i := 0; i < 8; i++ {
					if x&(1<<i) != 0 {
						av = append(av, uint16(base+i))
					}
					if y&(1<<i) != 0 {
						bv = append(bv, uint16(base+i))
					}
				}
				a, b := newRunContainer16FromVals(true, av...), newRunContainer16FromVals(true, bv...)
				want := unionValues(av, bv)
				require.Equal(t, want, containerValues(a.union(b)))
				var both []uint16
				for _, v := range av {
					if slices.Contains(bv, v) {
						both = append(both, v)
					}
				}
				require.Equal(t, both, containerValues(a.intersect(b)))
				got := a.Clone().inplaceUnion(b)
				require.Equal(t, want, containerValues(got))
				if len(want) > 0 {
					require.NoError(t, got.validate())
				}
			}
		}
	}
}

func TestRunContainerInplaceUnionRandom(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	for trial := 0; trial < 500; trial++ {
		maxLen, maxGap := 1+r.Intn(100), 1+r.Intn(100)
		a := randomRuns(r, r.Intn(64), 1+r.Intn(3000), maxLen, maxGap)
		// small operands straddle runInsertMaxRuns; every other trial uses a large one
		b := randomRuns(r, r.Intn(1<<16), 1+r.Intn(2*runInsertMaxRuns), maxLen, maxGap)
		if trial%2 == 1 {
			b = randomRuns(r, r.Intn(64), 1+r.Intn(3000), maxLen, maxGap)
		}
		av, bv := containerValues(a), containerValues(b)

		got := a.inplaceUnion(b)
		require.Equal(t, unionValues(av, bv), containerValues(got))
		require.NoError(t, got.validate())
		require.Equal(t, bv, containerValues(b), "operand modified")
	}
	// self-union
	a := randomRuns(r, 0, 10, 50, 50)
	want := containerValues(a)
	require.Equal(t, want, containerValues(a.inplaceUnion(a)))
}

func TestArrayContainerIorRun16Random(t *testing.T) {
	r := rand.New(rand.NewSource(2))
	for trial := 0; trial < 2000; trial++ {
		ac := newArrayContainer()
		for n := 1 + r.Intn(arrayDefaultMaxSize); n > 0; n-- {
			ac.iadd(uint16(r.Intn(1 << 16)))
		}
		rc := randomRuns(r, r.Intn(1<<16), 1+r.Intn(4*arrayRunInsertMaxRuns), 1+r.Intn(20), 1+r.Intn(2000))
		acv, rcv := containerValues(ac), containerValues(rc)

		got := ac.iorRun16(rc)
		require.Equal(t, unionValues(acv, rcv), containerValues(got))
		require.Equal(t, rcv, containerValues(rc), "operand modified")
		if len(rcv) < len(acv) && len(rcv)+len(acv) < arrayDefaultMaxSize {
			require.Same(t, ac, got)
		}
	}
}

func TestRunContainerToArrayContainer(t *testing.T) {
	r := rand.New(rand.NewSource(3))
	for trial := 0; trial < 500; trial++ {
		rc := randomRuns(r, r.Intn(1000), 1+r.Intn(200), 1+r.Intn(40), 1+r.Intn(300))
		require.Equal(t, containerValues(rc), rc.toArrayContainer().content)
	}
}

func BenchmarkRunContainerInplaceUnion(b *testing.B) {
	receiver := newRunContainer16()
	for v := 0; v < 1<<16; v += 64 {
		receiver.iv = append(receiver.iv, newInterval16Range(uint16(v), uint16(v+31)))
	}
	for _, runs := range []int{4, 1024} {
		operand := newRunContainer16()
		for i := 0; i < runs; i++ {
			v := i * (1 << 16) / runs
			operand.iv = append(operand.iv, newInterval16Range(uint16(v+40), uint16(v+47)))
		}
		b.Run(fmt.Sprintf("runs=%d", runs), func(b *testing.B) {
			for i := 0; i < b.N; i++ {
				receiver.Clone().inplaceUnion(operand)
			}
		})
	}
}

func BenchmarkArrayContainerIorRun16(b *testing.B) {
	ac := newArrayContainer()
	for v := 0; v < 1<<16; v += 32 {
		ac.content = append(ac.content, uint16(v))
	}
	for _, runs := range []int{4, 100} {
		rc := newRunContainer16()
		for i := 0; i < runs; i++ {
			v := i*(1<<16)/runs + 7
			rc.iv = append(rc.iv, newInterval16Range(uint16(v), uint16(v+2)))
		}
		b.Run(fmt.Sprintf("runs=%d", runs), func(b *testing.B) {
			for i := 0; i < b.N; i++ {
				ac.clone().(*arrayContainer).iorRun16(rc)
			}
		})
	}
}

// The merge happens in the storage of the receiver when there is room for all
// of the runs, and otherwise allocates a single time.
func TestRunContainerInplaceUnionStorage(t *testing.T) {
	r := rand.New(rand.NewSource(4))
	for trial := 0; trial < 300; trial++ {
		maxLen, maxGap := 1+r.Intn(60), 1+r.Intn(60)
		b := randomRuns(r, r.Intn(1<<15), runInsertMaxRuns+1+r.Intn(900), maxLen, maxGap)
		a := randomRuns(r, r.Intn(1<<15), 1+r.Intn(900), maxLen, maxGap)
		av, bv := containerValues(a), containerValues(b)
		want := unionValues(av, bv)
		total := len(a.iv) + len(b.iv)
		for _, capacity := range []int{len(a.iv), total - 1, total, total + 100} {
			capacity = max(capacity, len(a.iv))
			storage := make([]interval16, len(a.iv), capacity)
			copy(storage, a.iv)
			allocs := testing.AllocsPerRun(1, func() {
				rc := runContainer16{iv: storage[:copy(storage, a.iv)]}
				rc.iv = rc.mergeRuns(b)
			})
			require.LessOrEqual(t, allocs, 1.0)
			if capacity >= total {
				require.Zero(t, allocs)
			}
			rc := &runContainer16{iv: storage[:copy(storage, a.iv)]}
			got := rc.inplaceUnion(b)
			require.Equal(t, want, containerValues(got))
			require.NoError(t, got.validate())
			require.Equal(t, bv, containerValues(b), "operand modified")
		}
	}
}

// A receiver that covers the argument keeps its storage.
func TestRunContainerInplaceUnionCovered(t *testing.T) {
	r := rand.New(rand.NewSource(5))
	b := randomRuns(r, 100, 1000, 10, 10)
	last := int(b.iv[len(b.iv)-1].last())
	for _, iv := range []interval16{
		newInterval16Range(100, uint16(last)),
		newInterval16Range(0, uint16(last+1)),
	} {
		rc := &runContainer16{iv: []interval16{iv}}
		require.Zero(t, testing.AllocsPerRun(10, func() { rc.iv = rc.mergeRuns(b) }))
		require.Equal(t, []interval16{iv}, rc.iv)
		require.Equal(t, 1, cap(rc.iv))
	}
	// the last value of b is missing
	rc := &runContainer16{iv: []interval16{newInterval16Range(100, uint16(last-1))}}
	rc.iv = rc.mergeRuns(b)
	require.Equal(t, []interval16{newInterval16Range(100, uint16(last))}, rc.iv)
	require.Equal(t, 1, cap(rc.iv))
}

// The first run of the argument may cover runs of the receiver, or come after
// some of them: those runs are not moved when merging in place.
func TestRunContainerInplaceUnionFirstRun(t *testing.T) {
	r := rand.New(rand.NewSource(6))
	a := randomRuns(r, 100, 1000, 10, 10)
	alen := len(a.iv)
	last := int(a.iv[alen-1].last())
	mid := a.iv[alen/2]
	tail := randomRuns(r, last+100, 40, 10, 10).iv
	for _, first := range []interval16{
		newInterval16Range(0, uint16(last+10)),               // covers all of a
		newInterval16Range(100, uint16(last)),                // exactly
		newInterval16Range(0, mid.last()),                    // covers the first half
		newInterval16Range(0, mid.last()-1),                  // ends within or before a run
		newInterval16Range(mid.start, uint16(last+10)),       // covers the second half
		newInterval16Range(mid.last(), uint16(last+10)),      // starts at the end of a run
		newInterval16Range(mid.last()+1, uint16(last+10)),    // starts next to a run
		newInterval16Range(uint16(last+1), uint16(last+10)),  // next to the last run
		newInterval16Range(uint16(last+10), uint16(last+20)), // after all of a
	} {
		b := &runContainer16{iv: append([]interval16{first}, tail...)}
		want := unionValues(containerValues(a), containerValues(b))
		storage := make([]interval16, alen, alen+len(b.iv))
		var rc runContainer16
		require.Zero(t, testing.AllocsPerRun(1, func() {
			rc.iv = storage[:copy(storage, a.iv)]
			rc.iv = rc.mergeRuns(b)
		}))
		require.Equal(t, want, containerValues(&rc), "first run %v", first)
		require.NoError(t, rc.validate())
	}
}

// If the result is small, there is no allocation, even if the containers have
// many runs.
func TestRunContainerInplaceUnionSmallResult(t *testing.T) {
	r := rand.New(rand.NewSource(7))
	many := randomRuns(r, 100, 2000, 10, 10)
	last := many.iv[len(many.iv)-1].last()
	mid := many.iv[1000].start - 1
	few := []interval16{newInterval16Range(0, mid-1), newInterval16Range(mid+1, last+5)}
	want := unionValues(containerValues(many), containerValues(&runContainer16{iv: few}))

	// the receiver has few runs
	rc := &runContainer16{iv: slices.Clone(few)}
	require.Zero(t, testing.AllocsPerRun(10, func() { rc.iv = rc.mergeRuns(many) }))
	require.Equal(t, want, containerValues(rc))
	require.Equal(t, 2, cap(rc.iv))

	// the receiver has many runs, with and without spare capacity
	for _, spare := range []int{0, 1000} {
		storage := make([]interval16, len(many.iv), len(many.iv)+spare)
		require.Zero(t, testing.AllocsPerRun(1, func() {
			rc.iv = storage[:copy(storage, many.iv)]
			rc.iv = rc.mergeRuns(&runContainer16{iv: few})
		}))
		require.Equal(t, want, containerValues(rc))
	}
}

// Many runs before or after the values of the argument do not require more space.
func TestRunContainerInplaceUnionLocal(t *testing.T) {
	r := rand.New(rand.NewSource(9))
	before := randomRuns(r, 0, 1000, 10, 10).iv
	b := randomRuns(r, 20000, 600, 10, 10)
	after := randomRuns(r, 40000, 1000, 10, 10).iv
	cover := newInterval16Range(b.iv[0].start, b.iv[len(b.iv)-1].last())
	for _, runs := range [][]interval16{
		slices.Concat(before, []interval16{cover}),
		slices.Concat([]interval16{cover}, after),
		slices.Concat(before, []interval16{cover}, after),
	} {
		rc := &runContainer16{iv: slices.Clip(slices.Clone(runs))}
		require.Zero(t, testing.AllocsPerRun(10, func() { rc.iv = rc.mergeRuns(b) }))
		require.Equal(t, runs, rc.iv)
	}
	// the argument has many runs only within the last run of the receiver
	rc := &runContainer16{iv: slices.Clip(slices.Concat(before[:250], []interval16{cover}))}
	runs := slices.Clone(rc.iv)
	arg := &runContainer16{iv: slices.Concat(before[:1], b.iv)}
	require.Zero(t, testing.AllocsPerRun(10, func() { rc.iv = rc.mergeRuns(arg) }))
	require.Equal(t, runs, rc.iv)

	for _, runs := range [][]interval16{before, after, slices.Concat(before, after)} {
		rc := &runContainer16{iv: slices.Clone(runs)}
		want := unionValues(containerValues(rc), containerValues(b))
		rc.iv = rc.mergeRuns(b)
		require.Equal(t, want, containerValues(rc))
		require.NoError(t, rc.validate())
	}
}

// The last run of the argument ends right before the last run of the receiver.
func TestRunContainerInplaceUnionAdjacentToLast(t *testing.T) {
	r := rand.New(rand.NewSource(10))
	b := randomRuns(r, 100, 1000, 10, 10)
	last := int(b.iv[len(b.iv)-1].last())
	for _, start := range []int{last, last + 1, last + 2} {
		rc := &runContainer16{iv: []interval16{
			newInterval16Range(0, 50),
			newInterval16Range(uint16(start), uint16(start+10)),
		}}
		want := unionValues(containerValues(rc), containerValues(b))
		rc.iv = rc.mergeRuns(b)
		require.Equal(t, want, containerValues(rc))
		require.NoError(t, rc.validate())
	}
}

// unionInto may stop at any limit, and merging what is left completes the union.
func TestRunContainerUnionIntoLimit(t *testing.T) {
	r := rand.New(rand.NewSource(8))
	for trial := 0; trial < 200; trial++ {
		maxLen, maxGap := 1+r.Intn(60), 1+r.Intn(60)
		a := randomRuns(r, r.Intn(1000), 1+r.Intn(60), maxLen, maxGap)
		b := randomRuns(r, r.Intn(1000), 1+r.Intn(60), maxLen, maxGap)
		want := a.union(b).iv
		for limit := 0; limit <= len(want)+1; limit++ {
			m, na, nb := a.unionInto(nil, b, limit)
			require.LessOrEqual(t, len(m), limit)
			finished := na == len(a.iv) && nb == len(b.iv)
			require.Equal(t, limit >= len(want), finished)
			require.Equal(t, want, continueUnion(m, a.iv[na:], b.iv[nb:]))
		}
	}
}

// A run other than the last one covers all that is left of the argument once the
// result is large.
func TestRunContainerInplaceUnionCoveredAfterLimit(t *testing.T) {
	r := rand.New(rand.NewSource(11))
	before := randomRuns(r, 0, 400, 10, 10).iv
	b := randomRuns(r, 20000, 1000, 10, 10)
	first, last := b.iv[0].start, b.iv[len(b.iv)-1].last()
	end := newInterval16Range(60000, 60010)
	arg := &runContainer16{iv: slices.Concat(before[:1], b.iv, []interval16{end})}

	rc := &runContainer16{iv: slices.Clip(slices.Concat(before, []interval16{newInterval16Range(first, last), end}))}
	runs := slices.Clone(rc.iv)
	require.Zero(t, testing.AllocsPerRun(10, func() { rc.iv = rc.mergeRuns(arg) }))
	require.Equal(t, runs, rc.iv)

	// one value is missing on either side, or in the middle
	mid := b.iv[500].start
	for _, cover := range [][]interval16{
		{newInterval16Range(first+1, last)},
		{newInterval16Range(first, last-1)},
		{newInterval16Range(first, mid-1), newInterval16Range(mid+1, last)},
	} {
		rc := &runContainer16{iv: slices.Concat(before, cover, []interval16{end})}
		rc.iv = rc.mergeRuns(arg)
		require.Equal(t, runs, rc.iv)
	}
}

// A union with few runs makes one allocation for the runs and one for the container.
func TestRunContainerUnionAllocations(t *testing.T) {
	r := rand.New(rand.NewSource(12))
	for _, n := range []int{1, 4, 8, 32} {
		a, b := randomRuns(r, 0, n, 100, 100), randomRuns(r, 50, n, 100, 100)
		require.LessOrEqual(t, testing.AllocsPerRun(10, func() { a.union(b) }), 2.0)
	}
}

// Adding runs apart from those of the receiver does not reserve much more space
// than needed when there are few runs.
func TestRunContainerInplaceUnionDisjointCapacity(t *testing.T) {
	r := rand.New(rand.NewSource(13))
	a, b := randomRuns(r, 0, 200, 20, 20), randomRuns(r, 30000, 17, 20, 20)
	for _, c := range [][2]*runContainer16{{a, b}, {b, a}} {
		rc := &runContainer16{iv: slices.Clip(slices.Clone(c[0].iv))}
		arg := slices.Clone(c[1].iv)
		rc.iv = rc.mergeRuns(c[1])
		require.Equal(t, slices.Concat(a.iv, b.iv), rc.iv)
		require.Less(t, cap(rc.iv), 240)
		require.Equal(t, arg, c[1].iv)

		// with enough space, there is no allocation
		roomy := &runContainer16{iv: make([]interval16, 0, 300)}
		require.Zero(t, testing.AllocsPerRun(10, func() {
			roomy.iv = append(roomy.iv[:0], c[0].iv...)
			roomy.iv = roomy.mergeRuns(c[1])
		}))
		require.Equal(t, rc.iv, roomy.iv)
	}
}
