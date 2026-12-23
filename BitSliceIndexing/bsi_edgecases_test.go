package roaring

import (
	"math"
	"testing"

	"github.com/RoaringBitmap/roaring/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// identityBSI sets column x to value x for x in [1, 100), like Java's RBBsiTest.
func identityBSI() *BSI {
	bsi := NewDefaultBSI()
	for x := uint64(1); x < 100; x++ {
		bsi.SetValue(x, int64(x))
	}
	return bsi
}

func rangeArray(start, end uint32) []uint32 {
	out := make([]uint32, 0, end-start)
	for v := start; v < end; v++ {
		out = append(out, v)
	}
	return out
}

// Java RBBsiTest.testValueZero: value 0 is distinct from "absent".
func TestBSIValueZero(t *testing.T) {
	bsi := NewDefaultBSI()
	bsi.SetValue(0, 0)
	bsi.SetValue(1, 0)
	bsi.SetValue(2, 1)
	assert.Equal(t, []uint32{0, 1}, bsi.CompareValue(0, EQ, 0, 0, nil).ToArray())
	assert.Equal(t, []uint32{2}, bsi.CompareValue(0, EQ, 1, 0, nil).ToArray())
	v, ok := bsi.GetValue(0)
	assert.True(t, ok)
	assert.EqualValues(t, 0, v)
	v, ok = bsi.GetValue(3)
	assert.False(t, ok)
	assert.EqualValues(t, 0, v)
}

// Java RBBsiTest.testIssue753: RANGE bounds outside [min, max].
func TestBSIRangeOutsideBounds(t *testing.T) {
	bsi := identityBSI()
	cases := []struct {
		start, end int64
		card       uint64
	}{
		{-4, 56, 56}, {-4, 129, 99}, {-4, 200, 99}, {-4, 20000, 99}, {-4, -129, 0}, {-4, -2, 0},
		{4, 56, 53}, {4, 129, 96}, {4, 200, 96}, {4, 20000, 96}, {4, -129, 0}, {4, 2, 0},
		{-129, -14, 0}, {129, 2000, 0},
		{1, 200, 99}, {1000, 2000, 0}, {10, 20, 11},
	}
	for _, c := range cases {
		got := bsi.CompareValue(0, RANGE, c.start, c.end, nil)
		assert.Equal(t, c.card, got.GetCardinality(), "RANGE(%d, %d)", c.start, c.end)
	}
	// other comparisons with a negative value on a BSI without negative values
	assert.True(t, bsi.CompareValue(0, LT, -4, 0, nil).IsEmpty())
	assert.True(t, bsi.CompareValue(0, LE, -4, 0, nil).IsEmpty())
	assert.True(t, bsi.CompareValue(0, EQ, -4, 0, nil).IsEmpty())
	assert.EqualValues(t, 99, bsi.CompareValue(0, GE, -4, 0, nil).GetCardinality())
	assert.EqualValues(t, 99, bsi.CompareValue(0, GT, -4, 0, nil).GetCardinality())
	found := roaring.BitmapOf(5, 6, 50)
	assert.Equal(t, []uint32{5, 6, 50}, bsi.CompareValue(0, GT, -1, 0, found).ToArray())
	assert.Equal(t, []uint32{5, 6}, bsi.CompareValue(0, RANGE, -1, 6, found).ToArray())
}

// Java RBBsiTest.testAdd and testAddAndEvaluate: Add of BSIs with different column sets.
func TestBSIAddDifferentColumnSets(t *testing.T) {
	a := identityBSI()
	b := NewDefaultBSI()
	for x := uint64(1); x < 120; x++ {
		b.SetValue(x, int64(x))
	}
	a.Add(b)
	for x := uint64(1); x < 120; x++ {
		v, ok := a.GetValue(x)
		require.True(t, ok, "column %d", x)
		if x < 100 {
			require.EqualValues(t, 2*x, v, "column %d", x)
		} else {
			require.EqualValues(t, x, v, "column %d", x)
		}
	}

	a = identityBSI()
	b = NewDefaultBSI()
	for x := uint64(1); x < 120; x++ {
		b.SetValue(120-x, int64(x))
	}
	a.Add(b)
	assert.Equal(t, rangeArray(1, 100), a.CompareValue(0, EQ, 120, 0, nil).ToArray())
	assert.Equal(t, rangeArray(100, 120), a.CompareValue(0, RANGE, 1, 20, nil).ToArray())
}

// Java RBBsiTest.testIssue743, TestIO4Stream: serialization round trip.
func TestBSIMarshalRoundTrip(t *testing.T) {
	bsi := NewDefaultBSI()
	bsi.SetValue(100, 3)
	bsi.SetValue(1, 392)
	data, err := bsi.MarshalBinary()
	require.NoError(t, err)
	got := NewDefaultBSI()
	require.NoError(t, got.UnmarshalBinary(data))
	v, ok := got.GetValue(100)
	assert.True(t, ok)
	assert.EqualValues(t, 3, v)
	v, ok = got.GetValue(1)
	assert.True(t, ok)
	assert.EqualValues(t, 392, v)
	assert.EqualValues(t, 2, got.GetCardinality())

	bsi = identityBSI()
	data, err = bsi.MarshalBinary()
	require.NoError(t, err)
	got = NewDefaultBSI()
	require.NoError(t, got.UnmarshalBinary(data))
	assert.EqualValues(t, 99, got.GetExistenceBitmap().GetCardinality())
	for x := uint64(1); x < 100; x++ {
		v, ok := got.GetValue(x)
		require.True(t, ok)
		require.EqualValues(t, x, v)
	}
	assert.Equal(t, rangeArray(10, 21), got.CompareValue(0, RANGE, 10, 20, nil).ToArray())
}

// Java RBBsiTest.testGT/GE/LT/LE: comparisons at the extremes, with and without foundSet.
func TestBSICompareExtremes(t *testing.T) {
	bsi := identityBSI()
	all := rangeArray(1, 100)
	check := func(op Operation, v int64, found *roaring.Bitmap, expected []uint32) {
		t.Helper()
		got := bsi.CompareValue(0, op, v, 0, found).ToArray()
		if len(expected) == 0 {
			assert.Empty(t, got, "op %d value %d", op, v)
		} else {
			assert.Equal(t, expected, got, "op %d value %d", op, v)
		}
	}
	check(GT, 50, nil, rangeArray(51, 100))
	check(GT, 0, nil, all)
	check(GT, 99, nil, nil)
	check(GE, 50, nil, rangeArray(50, 100))
	check(GE, 1, nil, all)
	check(GE, 100, nil, nil)
	check(LT, 50, nil, rangeArray(1, 50))
	check(LT, 1, nil, nil)
	check(LT, math.MaxInt32, nil, all)
	check(LE, 50, nil, rangeArray(1, 51))
	check(LE, 0, nil, nil)
	check(LE, math.MaxInt32, nil, all)

	found := roaring.BitmapOf(51, 52, 53)
	check(GE, 50, found, []uint32{51, 52, 53})
	check(GE, 0, found, []uint32{51, 52, 53})
	check(GE, math.MaxInt32, found, nil)
	found = roaring.BitmapOf(1, 2, 3)
	check(LE, 50, found, []uint32{1, 2, 3})
	check(LE, math.MaxInt32, found, []uint32{1, 2, 3})
	check(LE, 0, found, nil)
}

// Sum: Go's Sum(nil) sums over every column (Java's sum(null) returns (0, 0);
// this is a known divergence). The count is the cardinality of the foundSet,
// even for columns that are absent from the BSI, as in Java.
func TestBSISumSemantics(t *testing.T) {
	bsi := identityBSI()
	sum, count := bsi.Sum(nil)
	assert.EqualValues(t, 99*100/2, sum)
	assert.EqualValues(t, 99, count)
	sum, count = bsi.Sum(roaring.New())
	assert.EqualValues(t, 0, sum)
	assert.EqualValues(t, 0, count)

	bsi = NewDefaultBSI()
	bsi.SetValue(1, 7)
	sum, count = bsi.Sum(roaring.BitmapOf(1, 1000))
	assert.EqualValues(t, 7, sum)
	assert.EqualValues(t, 2, count)
}

// Issue 583: RANGE with negative values, and foundSet columns that hold no value.
func TestBSICompareValueIssue583(t *testing.T) {
	bsi := NewDefaultBSI()
	bsi.SetValue(1, -5)
	bsi.SetValue(2, 3)
	bsi.SetValue(3, -100)
	assert.Equal(t, []uint32{1}, bsi.CompareValue(0, RANGE, -10, 0, nil).ToArray())

	bsi = NewDefaultBSI()
	bsi.SetValue(1, 10)
	bsi.SetValue(2, 20)
	foundSet := roaring.BitmapOf(1, 2, 99)
	assert.Equal(t, []uint32{1, 2}, bsi.CompareValue(0, GE, 0, 0, foundSet).ToArray())
	assert.Equal(t, []uint32{1}, bsi.CompareValue(0, LT, 15, 0, foundSet).ToArray())
	assert.Equal(t, []uint32{1, 2}, bsi.CompareValue(0, RANGE, 0, 100, foundSet).ToArray())
	assert.Equal(t, []uint32{1}, bsi.CompareValue(0, EQ, 10, 0, foundSet).ToArray())

	// A value and a bound of opposite signs and equal magnitude are not equal.
	bsi = NewDefaultBSI()
	bsi.SetValue(1, 100)
	bsi.SetValue(2, -100)
	assert.Equal(t, []uint32{2}, bsi.CompareValue(0, EQ, -100, 0, nil).ToArray())
	assert.Equal(t, []uint32{1}, bsi.CompareValue(0, GT, -100, 0, nil).ToArray())
	assert.Equal(t, []uint32{2}, bsi.CompareValue(0, LT, 100, 0, nil).ToArray())
}

// CompareValue must agree with a plain comparison of the stored values, for
// every operation, with and without a foundSet that has columns holding no value.
func TestBSICompareValueMatchesNaive(t *testing.T) {
	ops := []struct {
		name  string
		op    Operation
		naive func(v, start, end int64) bool
	}{
		{"LT", LT, func(v, start, _ int64) bool { return v < start }},
		{"LE", LE, func(v, start, _ int64) bool { return v <= start }},
		{"EQ", EQ, func(v, start, _ int64) bool { return v == start }},
		{"GE", GE, func(v, start, _ int64) bool { return v >= start }},
		{"GT", GT, func(v, start, _ int64) bool { return v > start }},
		{"RANGE", RANGE, func(v, start, end int64) bool { return v >= start && v <= end }},
	}
	sets := [][]int64{
		{-100, -10, -5, -3, -1, 0, 1, 3, 5, 10, 100, math.MinInt64, math.MaxInt64},
		{0, 1, 3, 5, 10, 100},
		{0, 1, 2, 3},
	}
	bounds := []int64{math.MinInt64, -200, -100, -11, -10, -5, -3, -1, 0, 1, 3, 5, 10, 11, 100, 200, math.MaxInt64}

	for _, values := range sets {
		bsi := NewDefaultBSI()
		foundSet := roaring.BitmapOf(500, 501) // these two columns hold no value
		for i, v := range values {
			bsi.SetValue(uint64(i+1), v)
			foundSet.Add(uint32(i + 1))
		}
		for _, o := range ops {
			ends := bounds
			if o.op != RANGE {
				ends = bounds[:1] // the end bound is only read by RANGE
			}
			for _, start := range bounds {
				for _, end := range ends {
					want := roaring.New()
					for i, v := range values {
						if o.naive(v, start, end) {
							want.Add(uint32(i + 1))
						}
					}
					for _, fs := range []*roaring.Bitmap{nil, foundSet} {
						got := bsi.CompareValue(0, o.op, start, end, fs)
						require.Truef(t, want.Equals(got), "%s(%d, %d) on %v, foundSet=%v: got %v, want %v",
							o.name, start, end, values, fs != nil, got.ToArray(), want.ToArray())
					}
				}
			}
		}
	}
}

// Add must not modify its argument: a plane of the receiver that is an array
// container is combined with a plane of the argument that is a bitmap container.
func TestAddPreservesArgument(t *testing.T) {
	b := NewBSI(1, 0)
	for i := uint64(0); i < 65536; i += 2 {
		b.SetValue(i, 1)
	}
	a := NewBSI(1, 0)
	for i := uint64(1); i < 10; i += 2 {
		a.SetValue(i, 1)
	}
	a.Add(b)
	for i := uint64(0); i < 65536; i++ {
		_, inB := b.GetValue(i)
		require.Equal(t, i%2 == 0, inB, "column %d", i)
		require.Equal(t, i%2 == 0, b.bA[0].Contains(uint32(i)), "column %d", i)
		v, inA := a.GetValue(i)
		require.Equal(t, i%2 == 0 || i < 10, inA, "column %d", i)
		require.Equal(t, inA, v == 1, "column %d", i)
	}
}
