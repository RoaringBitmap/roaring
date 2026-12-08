package roaring

import (
	"fmt"
	"math/rand"
	"os"
	"testing"
	"time"

	"github.com/RoaringBitmap/roaring/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSetAndGet(t *testing.T) {

	bsi := NewBSI(999, 0)
	require.NotNil(t, bsi.bA)
	assert.Equal(t, 10, len(bsi.bA))

	bsi.SetValue(1, 8)
	gv, ok := bsi.GetValue(1)
	assert.True(t, ok)
	assert.Equal(t, int64(8), gv)
}

func TestSetMany(t *testing.T) {
	bsi := setup()
	// update with mix of existing and new columns
	upd := roaring.BitmapOf(30, 31, 32, 33, 34, 35, 101, 102, 103)
	bsi.SetMany(upd, 35)

	matches := bsi.CompareValue(0, EQ, 35, 0, nil)

	assert.True(t, upd.Equals(matches))
}

func setup() *BSI {

	bsi := NewBSI(100, 0)
	// Setup values
	for i := 0; i < int(bsi.MaxValue); i++ {
		bsi.SetValue(uint64(i), int64(i))
	}
	return bsi
}

func setupLargeBSI(t testing.TB) *BSI {
	t.Helper()

	datEBM, err := os.ReadFile("./testdata/age/EBM")
	if err != nil {
		return nil
	}
	b := make([][]byte, 9)
	b[0] = datEBM
	for i := 1; i <= 8; i++ {
		b[i], err = os.ReadFile(fmt.Sprintf("./testdata/age/%d", i))
		if err != nil {
			return nil
		}
	}
	bsi := NewDefaultBSI()
	err = bsi.UnmarshalBinary(b)
	require.NoError(t, err)
	return bsi
}

func setupNegativeBoundary() *BSI {

	bsi := NewBSI(5, -5)
	// Setup values
	for i := int(bsi.MinValue); i <= int(bsi.MaxValue); i++ {
		bsi.SetValue(uint64(i), int64(i))
	}
	return bsi
}

func setupAllNegative() *BSI {
	bsi := NewBSI(-1, -100)
	// Setup values
	for i := int(bsi.MinValue); i <= int(bsi.MaxValue); i++ {
		bsi.SetValue(uint64(i), int64(i))
	}
	return bsi
}

func setupAutoSizeNegativeBoundary() *BSI {
	bsi := NewDefaultBSI()
	// Setup values
	for i := int(-5); i <= int(5); i++ {
		bsi.SetValue(uint64(i), int64(i))
	}
	return bsi
}

func setupRandom() *BSI {
	bsi := NewBSI(99, -1)
	rg := rand.New(rand.NewSource(time.Now().UnixNano()))
	// Setup values
	for i := 0; bsi.GetExistenceBitmap().GetCardinality() < 100; {
		rv := rg.Int63n(bsi.MaxValue) - 50
		_, ok := bsi.GetValue(uint64(i))
		if ok {
			continue
		}
		bsi.SetValue(uint64(i), rv)
		i++
	}
	batch := make([]uint32, 100)
	iter := bsi.GetExistenceBitmap().ManyIterator()
	iter.NextMany(batch)
	var min, max int64
	min = Max64BitSigned
	max = Min64BitSigned
	for i := 0; i < len(batch); i++ {
		v, _ := bsi.GetValue(uint64(batch[i]))
		if v > max {
			max = v
		}
		if v < min {
			min = v
		}
	}
	bsi.MinValue = min
	bsi.MaxValue = max
	return bsi
}

const runOptimizedQueryResultCardinality = 10_000

func setupRunOptimizedQueryBSI(t testing.TB, cardinality int, valueForColumn func(int) int64) *BSI {
	t.Helper()

	bsi := NewDefaultBSI()
	for columnID := 0; columnID < cardinality; columnID++ {
		bsi.SetValue(uint64(columnID), valueForColumn(columnID))
	}
	bsi.RunOptimize()
	return bsi
}

func TestEQ(t *testing.T) {
	bsi := setup()
	eq := bsi.CompareValue(0, EQ, 50, 0, nil)
	assert.Equal(t, uint64(1), eq.GetCardinality())

	assert.True(t, eq.ContainsInt(50))
}

func TestLT(t *testing.T) {

	bsi := setup()
	lt := bsi.CompareValue(0, LT, 50, 0, nil)
	assert.Equal(t, uint64(50), lt.GetCardinality())

	i := lt.Iterator()
	for i.HasNext() {
		v := i.Next()
		assert.Less(t, uint64(v), uint64(50))
	}
}

func TestGT(t *testing.T) {

	bsi := setup()
	gt := bsi.CompareValue(0, GT, 50, 0, nil)
	assert.Equal(t, uint64(49), gt.GetCardinality())

	i := gt.Iterator()
	for i.HasNext() {
		v := i.Next()
		assert.Greater(t, uint64(v), uint64(50))
	}
}

func TestGE(t *testing.T) {

	bsi := setup()
	ge := bsi.CompareValue(0, GE, 50, 0, nil)
	assert.Equal(t, uint64(50), ge.GetCardinality())

	i := ge.Iterator()
	for i.HasNext() {
		v := i.Next()
		assert.GreaterOrEqual(t, uint64(v), uint64(50))
	}
}

func TestLE(t *testing.T) {

	bsi := setup()
	le := bsi.CompareValue(0, LE, 50, 0, nil)
	assert.Equal(t, uint64(51), le.GetCardinality())

	i := le.Iterator()
	for i.HasNext() {
		v := i.Next()
		assert.LessOrEqual(t, uint64(v), uint64(50))
	}
}

func TestRange(t *testing.T) {

	bsi := setup()
	set := bsi.CompareValue(0, RANGE, 45, 55, nil)
	assert.Equal(t, uint64(11), set.GetCardinality())

	i := set.Iterator()
	for i.HasNext() {
		v := i.Next()
		assert.GreaterOrEqual(t, uint64(v), uint64(45))
		assert.LessOrEqual(t, uint64(v), uint64(55))
	}
}

func TestExists(t *testing.T) {

	bsi := NewBSI(10, 0)
	// Setup values
	for i := 1; i < int(bsi.MaxValue); i++ {
		bsi.SetValue(uint64(i), int64(i))
	}

	assert.Equal(t, uint64(9), bsi.GetCardinality())
	assert.False(t, bsi.ValueExists(uint64(0)))
	bsi.SetValue(uint64(0), int64(0))
	assert.Equal(t, uint64(10), bsi.GetCardinality())
	assert.True(t, bsi.ValueExists(uint64(0)))
}

func TestSum(t *testing.T) {

	bsi := setup()
	set := bsi.CompareValue(0, RANGE, 45, 55, nil)

	sum, count := bsi.Sum(set)
	assert.Equal(t, uint64(11), count)
	assert.Equal(t, int64(550), sum)
}

func TestTranspose(t *testing.T) {

	bsi := NewBSI(100, 0)
	// Setup values
	for i := 0; i < int(bsi.MaxValue); i++ {
		bsi.SetValue(uint64(i+100), int64(i))
	}

	set := bsi.Transpose()
	assert.Equal(t, uint64(100), set.GetCardinality())

	i := set.Iterator()
	j := 0
	for i.HasNext() {
		v := i.Next()
		assert.Equal(t, uint64(v), uint64(j))
		j++
	}
}

func TestAutoSize(t *testing.T) {

	bsi := NewDefaultBSI()
	for i := 0; i < 100; i++ {
		bsi.SetValue(uint64(i), int64(i))
	}

	require.NotNil(t, bsi.bA)
	assert.Equal(t, 7, bsi.BitCount())

	for i := 0; i < 100; i++ {
		gv, ok := bsi.GetValue(uint64(i))
		assert.True(t, ok)
		assert.Equal(t, int64(i), gv)
	}
}

func TestParOr(t *testing.T) {

	bsi1 := NewDefaultBSI()
	for i := 0; i < 100; i++ {
		bsi1.SetValue(uint64(i), int64(i))
	}
	bsi2 := NewDefaultBSI()
	for i := 0; i < 100; i++ {
		bsi2.SetValue(uint64(i+100), int64(i+100))
	}
	bsi1.ParOr(0, bsi2)
	for i := 0; i < 200; i++ {
		gv, ok := bsi1.GetValue(uint64(i))
		assert.True(t, ok)
		assert.Equal(t, int64(i), gv)
	}
	assert.Equal(t, uint64(200), bsi1.eBM.GetCardinality())
}

func TestParOrDifferentWidths(t *testing.T) {
	wide := NewDefaultBSI()
	wide.SetValue(1, 8)
	narrow := NewDefaultBSI()
	narrow.SetValue(2, 1)

	bsi := NewDefaultBSI()
	bsi.ParOr(0, wide, narrow)
	gv, ok := bsi.GetValue(1)
	assert.True(t, ok)
	assert.Equal(t, int64(8), gv)
	gv, ok = bsi.GetValue(2)
	assert.True(t, ok)
	assert.Equal(t, int64(1), gv)
}

func TestNewBSIRetainSet(t *testing.T) {

	bsi := setup()
	foundSet := roaring.BitmapOf(50)
	newBSI := bsi.NewBSIRetainSet(foundSet)
	assert.Equal(t, uint64(1), newBSI.GetCardinality())
	val, ok := newBSI.GetValue(50)
	assert.True(t, ok)
	assert.Equal(t, val, int64(50))
}

func TestLargeFile(t *testing.T) {

	bsi := setupLargeBSI(t)
	if bsi == nil {
		fmt.Fprintf(os.Stderr, "\n\nIMPORTANT: For testing file IO, the roaring library requires disk access.\nWe omit some tests for now.\n\n")
		return
	}

	resultA := bsi.CompareValue(0, EQ, 55, 0, nil)
	assert.Equal(t, uint64(520157), resultA.GetCardinality())

	resultB := bsi.BatchEqual(0, []int64{55, 57})
	assert.Equal(t, uint64(520157+486001), resultB.GetCardinality())

	bsi.ClearValues(resultA)
	resultC := bsi.BatchEqual(0, []int64{55, 57})
	assert.Equal(t, uint64(486001), resultC.GetCardinality())

}

func TestClone(t *testing.T) {
	bsi := setup()
	clone := bsi.Clone()
	for i := 0; i < int(bsi.MaxValue); i++ {
		a, _ := bsi.GetValue(uint64(i))
		b, _ := clone.GetValue(uint64(i))
		assert.Equal(t, a, b)
	}
}

func TestAdd(t *testing.T) {
	bsi := NewDefaultBSI()
	// Setup values
	for i := 1; i <= 10; i++ {
		bsi.SetValue(uint64(i), int64(i))
	}
	clone := bsi.Clone()
	bsi.Add(clone)
	assert.Equal(t, uint64(10), bsi.GetCardinality())
	for i := 1; i <= 10; i++ {
		a, _ := bsi.GetValue(uint64(i))
		b, _ := clone.GetValue(uint64(i))
		assert.Equal(t, b*2, a)
	}

}

func TestAddToItself(t *testing.T) {
	bsi := NewDefaultBSI()
	bsi.SetValue(1, -3)
	bsi.SetValue(2, 4)
	bsi.Add(bsi)
	v, _ := bsi.GetValue(1)
	assert.Equal(t, int64(-6), v)
	v, _ = bsi.GetValue(2)
	assert.Equal(t, int64(8), v)
}

func TestIncrement(t *testing.T) {
	bsi := setup()
	bsi.IncrementAll()
	for i := 0; i < int(bsi.MaxValue); i++ {
		a, _ := bsi.GetValue(uint64(i))
		assert.Equal(t, int64(i+1), a)
	}
	bsi.Increment(roaring.BitmapOf(0))
	x, _ := bsi.GetValue(uint64(0))
	assert.Equal(t, int64(2), x)
	for i := 1; i < int(bsi.MaxValue); i++ {
		a, _ := bsi.GetValue(uint64(i))
		assert.Equal(t, int64(i+1), a)
	}
}

func TestTransposeWithCounts(t *testing.T) {
	bsi := setup()
	bsi.SetValue(101, 50)
	transposed := bsi.TransposeWithCounts(0, bsi.GetExistenceBitmap())
	a, ok := transposed.GetValue(uint64(50))
	assert.True(t, ok)
	assert.Equal(t, int64(2), a)
}

func TestRunOptimizedBitmapQueryResults(t *testing.T) {
	expected := roaring.NewBitmap()
	expected.AddRange(0, runOptimizedQueryResultCardinality)

	constantValues := setupRunOptimizedQueryBSI(t, runOptimizedQueryResultCardinality, func(int) int64 { return 1 })
	sequentialValues := setupRunOptimizedQueryBSI(t, runOptimizedQueryResultCardinality, func(columnID int) int64 { return int64(columnID) })
	results := []struct {
		name   string
		result *roaring.Bitmap
	}{
		{"BatchEqual", constantValues.BatchEqual(4, []int64{1})},
		{"CompareValue", constantValues.CompareValue(4, EQ, 1, 0, nil)},
		{"Transpose", sequentialValues.IntersectAndTranspose(4, nil)},
	}

	for _, test := range results {
		t.Run(test.name, func(t *testing.T) {
			assert.True(t, test.result.Equals(expected))
			assert.True(t, test.result.HasRunCompression())
		})
	}
}

func TestRunOptimizedTransposeWithCountsResult(t *testing.T) {
	input := setupRunOptimizedQueryBSI(t, runOptimizedQueryResultCardinality, func(columnID int) int64 { return int64(columnID) })
	result := input.TransposeWithCounts(4, nil)

	assert.Equal(t, uint64(runOptimizedQueryResultCardinality), result.GetCardinality())
	assert.True(t, result.HasRunCompression())
	assert.True(t, result.GetExistenceBitmap().HasRunCompression())
	require.Len(t, result.bA, 1)
	assert.True(t, result.bA[0].HasRunCompression())
	for _, columnID := range []uint64{0, 1, runOptimizedQueryResultCardinality - 1} {
		value, exists := result.GetValue(columnID)
		assert.True(t, exists)
		assert.Equal(t, int64(1), value)
	}
}

func TestRunOptimizedTransposeWithCountsEmptyResultIsMutable(t *testing.T) {
	input := NewDefaultBSI()
	input.SetValue(0, 1)
	input.RunOptimize()

	result := input.TransposeWithCounts(4, roaring.NewBitmap())
	assert.Zero(t, result.GetCardinality())
	assert.False(t, result.HasRunCompression())

	result.SetValue(0, 1)
	value, exists := result.GetValue(0)
	assert.True(t, exists)
	assert.Equal(t, int64(1), value)
}

func TestRunOptimizedBSISettersCanGrowBitSlices(t *testing.T) {
	const expandedValue int64 = 1 << 10

	t.Run("SetValue", func(t *testing.T) {
		bsi := NewDefaultBSI()
		bsi.SetValue(0, 1)
		bsi.RunOptimize()
		bsi.SetValue(1, expandedValue)

		value, exists := bsi.GetValue(1)
		assert.True(t, exists)
		assert.Equal(t, expandedValue, value)
		assert.Equal(t, 11, bsi.BitCount())
	})

	t.Run("SetMany", func(t *testing.T) {
		bsi := NewDefaultBSI()
		bsi.SetValue(0, 1)
		bsi.RunOptimize()
		foundSet := roaring.BitmapOf(1, 2)
		bsi.SetMany(foundSet, expandedValue)

		for _, columnID := range []uint64{1, 2} {
			value, exists := bsi.GetValue(columnID)
			assert.True(t, exists)
			assert.Equal(t, expandedValue, value)
		}
		assert.Equal(t, 11, bsi.BitCount())
	})
}

func TestRangeAllNegative(t *testing.T) {
	bsi := setupAllNegative()
	assert.Equal(t, uint64(100), bsi.GetCardinality())
	set := bsi.CompareValue(0, RANGE, -55, -45, nil)
	assert.Equal(t, uint64(11), set.GetCardinality())

	i := set.Iterator()
	for i.HasNext() {
		val, _ := bsi.GetValue(uint64(i.Next()))
		assert.GreaterOrEqual(t, val, int64(-55))
		assert.LessOrEqual(t, val, int64(-45))
	}
}

func TestSumWithNegative(t *testing.T) {
	bsi := setupNegativeBoundary()
	assert.Equal(t, uint64(11), bsi.GetCardinality())
	sum, cnt := bsi.Sum(bsi.GetExistenceBitmap())
	assert.Equal(t, uint64(11), cnt)
	assert.Equal(t, int64(0), sum)
}

func TestGEWithNegative(t *testing.T) {
	bsi := setupNegativeBoundary()
	assert.Equal(t, uint64(11), bsi.GetCardinality())
	set := bsi.CompareValue(0, GE, 3, 0, nil)
	assert.Equal(t, uint64(3), set.GetCardinality())
	set = bsi.CompareValue(0, GE, -3, 0, nil)
	assert.Equal(t, uint64(9), set.GetCardinality())
}

func TestLEWithNegative(t *testing.T) {
	bsi := setupNegativeBoundary()
	assert.Equal(t, uint64(11), bsi.GetCardinality())
	set := bsi.CompareValue(0, LE, -3, 0, nil)
	assert.Equal(t, uint64(3), set.GetCardinality())
	set = bsi.CompareValue(0, LE, 3, 0, nil)
	assert.Equal(t, uint64(9), set.GetCardinality())
}

func TestRangeWithNegative(t *testing.T) {
	bsi := setupNegativeBoundary()
	assert.Equal(t, uint64(11), bsi.GetCardinality())
	set := bsi.CompareValue(0, RANGE, -3, 3, nil)
	assert.Equal(t, uint64(7), set.GetCardinality())

	i := set.Iterator()
	for i.HasNext() {
		val, _ := bsi.GetValue(uint64(i.Next()))
		assert.GreaterOrEqual(t, val, int64(-3))
		assert.LessOrEqual(t, val, int64(3))
	}
}

func TestAutoSizeWithNegative(t *testing.T) {
	bsi := setupAutoSizeNegativeBoundary()
	assert.Equal(t, uint64(11), bsi.GetCardinality())
	assert.Equal(t, 64, bsi.BitCount())
	set := bsi.CompareValue(0, RANGE, -3, 3, nil)
	assert.Equal(t, uint64(7), set.GetCardinality())

	i := set.Iterator()
	for i.HasNext() {
		val, _ := bsi.GetValue(uint64(i.Next()))
		assert.GreaterOrEqual(t, val, int64(-3))
		assert.LessOrEqual(t, val, int64(3))
	}
}

func TestMinMaxWithRandom(t *testing.T) {
	bsi := setupRandom()
	assert.Equal(t, bsi.MinValue, bsi.MinMax(0, MIN, bsi.GetExistenceBitmap()))
	assert.Equal(t, bsi.MaxValue, bsi.MinMax(0, MAX, bsi.GetExistenceBitmap()))
}

func BenchmarkSetRoaring(b *testing.B) {
	b.StopTimer()
	r := rand.New(rand.NewSource(0))
	sz := 100_000_000
	s := NewDefaultBSI()
	b.StartTimer()
	for i := 0; i < b.N; i++ {
		for j := 0; j < 100; j++ {
			s.SetValue(uint64(r.Int31n(int32(sz))), int64(r.Int31n(int32(sz))))
		}
	}
}

func BenchmarkClearValues(b *testing.B) {
	bsi := setupLargeBSI(b)
	if bsi == nil {
		b.Skip("\n\nIMPORTANT: For testing file IO, the roaring library requires disk access.\nWe omit some tests for now.\n\n")
		return
	}
	resultA := bsi.CompareValue(0, EQ, 55, 0, nil)
	assert.Equal(b, uint64(520157), resultA.GetCardinality())
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		b.StopTimer()
		b2 := bsi.Clone()
		b.StartTimer()
		b2.ClearValues(resultA)
	}
}

func TestIssue426(t *testing.T) {
	bsi := NewBSI(101, 0)
	bsi.SetValue(3, 5)
	bitmap := bsi.CompareValue(0, EQ, 101, 0, nil)
	fmt.Println(bitmap.ToArray())
	assert.Equal(t, uint64(0), bitmap.GetCardinality())
}

func TestMinMaxWithNil(t *testing.T) {
	bsi := setupRandom()
	assert.Equal(t, bsi.MinValue, bsi.MinMax(0, MIN, nil))
	assert.Equal(t, bsi.MaxValue, bsi.MinMax(0, MAX, nil))
}

func TestSumWithNil(t *testing.T) {

	bsi := setup()

	sum, count := bsi.Sum(bsi.GetExistenceBitmap())
	sumNil, countNil := bsi.Sum(nil)
	assert.Equal(t, countNil, count)
	assert.Equal(t, sumNil, sum)
}

func TestTransposeWithCountsNil(t *testing.T) {
	bsi := setup()
	bsi.SetValue(101, 50)
	transposed := bsi.TransposeWithCounts(0, nil)
	a, ok := transposed.GetValue(uint64(50))
	assert.True(t, ok)
	assert.Equal(t, int64(2), a)
}

func TestBatchEqualCarry(t *testing.T) {
	for _, operation := range []string{"IncrementAll", "Add"} {
		t.Run(operation, func(t *testing.T) {
			bsi := NewBSI(Max64BitSigned, Min64BitSigned)
			bsi.SetValue(1, -1)
			require.Equal(t, 64, bsi.BitCount())
			require.Equal(t, []uint32{1}, bsi.BatchEqual(0, []int64{-1}).ToArray())

			switch operation {
			case "IncrementAll":
				bsi.IncrementAll()
			case "Add":
				other := NewDefaultBSI()
				other.SetValue(1, 1)
				bsi.Add(other)
			}

			require.Equal(t, 65, bsi.BitCount())
			value, exists := bsi.GetValue(1)
			require.True(t, exists)
			require.Equal(t, int64(0), value)
			actual := bsi.BatchEqual(0, []int64{0}).ToArray()
			if len(actual) != 1 || actual[0] != 1 {
				t.Fatalf("BatchEqual([0]) = %v, want [1] after %s", actual, operation)
			}
		})
	}
}

// newSignedBoundaryCarryBSI returns a BSI holding values near both signed
// limits, after applying the first steps operations of
// SetValue (none), IncrementAll and Add, so that it spans 64+steps planes.
func newSignedBoundaryCarryBSI(steps int) (*BSI, []int64) {
	rg := rand.New(rand.NewSource(42))
	bsi := NewDefaultBSI()
	values := []int64{Min64BitSigned, Min64BitSigned + 1, -1, 0, 1, Max64BitSigned - 1, Max64BitSigned}
	for i := 0; i < 256; i++ {
		value := values[i%len(values)]
		if i >= len(values) {
			switch i % 3 {
			case 0:
				value = Min64BitSigned + rg.Int63n(256)
			case 1:
				value = Max64BitSigned - rg.Int63n(256)
			case 2:
				value = int64(rg.Uint64())
			}
		}
		bsi.SetValue(uint64(i*3), value)
	}
	if steps >= 1 {
		bsi.IncrementAll()
	}
	if steps >= 2 {
		bsi.Add(bsi.Clone())
	}
	return bsi, values
}

// filterByValue returns the columns whose GetValue satisfies keep.
func filterByValue(bsi *BSI, keep func(int64) bool) *roaring.Bitmap {
	expected := roaring.NewBitmap()
	iter := bsi.GetExistenceBitmap().Iterator()
	for iter.HasNext() {
		column := iter.Next()
		value, exists := bsi.GetValue(uint64(column))
		if exists && keep(value) {
			expected.Add(column)
		}
	}
	return expected
}

func TestBatchEqualSignedBoundaryCarries(t *testing.T) {
	for step, operation := range []string{"SetValue", "IncrementAll", "Add"} {
		t.Run(operation, func(t *testing.T) {
			bsi, values := newSignedBoundaryCarryBSI(step)
			require.Equal(t, 64+step, bsi.BitCount())

			rg := rand.New(rand.NewSource(int64(step)))
			queries := [][]int64{nil, {0}, {-1}, {Min64BitSigned}, {Max64BitSigned}, values}
			present := make([]int64, 0, bsi.GetCardinality())
			iter := bsi.GetExistenceBitmap().Iterator()
			for iter.HasNext() {
				value, exists := bsi.GetValue(uint64(iter.Next()))
				require.True(t, exists)
				present = append(present, value)
			}
			queries = append(queries, present)
			query := make([]int64, 256)
			for i := range query {
				if i%2 == 0 {
					query[i] = Min64BitSigned + rg.Int63n(512)
				} else {
					query[i] = Max64BitSigned - rg.Int63n(512)
				}
			}
			queries = append(queries, query)

			for _, query := range queries {
				want := make(map[int64]bool, len(query))
				for _, value := range query {
					want[value] = true
				}
				expected := filterByValue(bsi, func(v int64) bool { return want[v] })
				for _, parallelism := range []int{0, 1, 4} {
					actual := bsi.BatchEqual(parallelism, query)
					if !actual.Equals(expected) {
						t.Fatalf("BatchEqual(%v), parallelism %d = %v, want %v", query, parallelism, actual.ToArray(), expected.ToArray())
					}
				}
			}
		})
	}
}

// TestCompareValueAndMinMaxSignedBoundaryCarries checks that CompareValue and
// MinMax agree with GetValue once arithmetic has carried into planes above 63.
func TestCompareValueAndMinMaxSignedBoundaryCarries(t *testing.T) {
	for step, operation := range []string{"SetValue", "IncrementAll", "Add"} {
		t.Run(operation, func(t *testing.T) {
			bsi, values := newSignedBoundaryCarryBSI(step)
			require.Equal(t, 64+step, bsi.BitCount())

			for _, v := range values {
				for _, tc := range []struct {
					op   Operation
					keep func(int64) bool
				}{
					{EQ, func(x int64) bool { return x == v }},
					{LT, func(x int64) bool { return x < v }},
					{LE, func(x int64) bool { return x <= v }},
					{GT, func(x int64) bool { return x > v }},
					{GE, func(x int64) bool { return x >= v }},
				} {
					expected := filterByValue(bsi, tc.keep)
					actual := bsi.CompareValue(0, tc.op, v, 0, nil)
					if !actual.Equals(expected) {
						t.Fatalf("CompareValue(op %v, %d) = %v, want %v", tc.op, v, actual.ToArray(), expected.ToArray())
					}
				}
			}
			for _, r := range [][2]int64{{-1, 1}, {Min64BitSigned, -1}, {Min64BitSigned + 1, -2}, {0, Max64BitSigned}, {1, Max64BitSigned - 1}, {Min64BitSigned, Max64BitSigned}} {
				expected := filterByValue(bsi, func(x int64) bool { return x >= r[0] && x <= r[1] })
				actual := bsi.CompareValue(0, RANGE, r[0], r[1], nil)
				if !actual.Equals(expected) {
					t.Fatalf("CompareValue(RANGE, %d, %d) = %v, want %v", r[0], r[1], actual.ToArray(), expected.ToArray())
				}
			}

			wantMin, wantMax := int64(Max64BitSigned), int64(Min64BitSigned)
			iter := bsi.GetExistenceBitmap().Iterator()
			for iter.HasNext() {
				value, _ := bsi.GetValue(uint64(iter.Next()))
				wantMin = min(wantMin, value)
				wantMax = max(wantMax, value)
			}
			assert.Equal(t, wantMin, bsi.MinMax(0, MIN, nil))
			assert.Equal(t, wantMax, bsi.MinMax(0, MAX, nil))
		})
	}
}

// TestBatchEqualLargeQueryValues drives the scattered-query scan path: a large
// existence bitmap and a 128+ value query push BatchEqual past the crossover, and
// the result is pinned to the GetValue ground truth across parallelism levels, so
// the linear scan and its partitioning stay authoritative (subset of eBM) and exact.
func TestBatchEqualLargeQueryValues(t *testing.T) {
	rg := rand.New(rand.NewSource(12345))
	for run := 0; run < 10; run++ {
		// Large values (>= 2^20) and a big column set push past the scan crossover.
		bsi := NewDefaultBSI()
		numCols := rg.Intn(50000) + 120000
		for col := 0; col < numCols; col++ {
			if rg.Float64() < 0.8 {
				val := rg.Int63n(100000) + 1048500
				bsi.SetValue(uint64(col), val)
			}
		}

		querySize := rg.Intn(100) + 128
		query := make([]int64, querySize)
		for i := range query {
			query[i] = rg.Int63n(100100) + 1048500
		}

		// Ground truth: GetValue per existing column.
		expected := roaring.NewBitmap()
		valMap := make(map[int64]bool)
		for _, q := range query {
			valMap[q] = true
		}
		iter := bsi.GetExistenceBitmap().Iterator()
		for iter.HasNext() {
			col := iter.Next()
			val, ok := bsi.GetValue(uint64(col))
			if ok && valMap[val] {
				expected.Add(col)
			}
		}

		for _, parallelism := range []int{0, 1, 2, 4} {
			actual := bsi.BatchEqual(parallelism, query)
			if !actual.Equals(expected) {
				t.Fatalf("mismatch in run %d parallelism %d: expected %v, got %v", run, parallelism, expected.ToArray(), actual.ToArray())
			}
		}
	}
}

func TestMinMaxMixedSign(t *testing.T) {
	// One negative and one positive value. The maximum is the positive one,
	// and the minimum the negative one, whatever the parallelism argument.
	bsi := NewBSI(99, -1)
	bsi.SetValue(0, -45)
	bsi.SetValue(1, 1)
	for _, parallelism := range []int{0, 1, 3} {
		assert.Equal(t, int64(1), bsi.MinMax(parallelism, MAX, nil))
		assert.Equal(t, int64(-45), bsi.MinMax(parallelism, MIN, nil))
	}

	// Zero alongside negatives: zero is the maximum.
	zeroAndNegatives := NewBSI(99, -1)
	for column, value := range []int64{0, -46, -29} {
		zeroAndNegatives.SetValue(uint64(column), value)
	}
	for _, parallelism := range []int{0, 1, 3} {
		assert.Equal(t, int64(0), zeroAndNegatives.MinMax(parallelism, MAX, nil))
		assert.Equal(t, int64(-46), zeroAndNegatives.MinMax(parallelism, MIN, nil))
	}
}

// TestCompareValueSignedDifferential checks every CompareValue operation
// against GetValue on mixed-sign data, including values whose sign differs
// from the query (EQ -5 used to match 5) and the int64 extremes.
func TestCompareValueSignedDifferential(t *testing.T) {
	rg := rand.New(rand.NewSource(7))
	extremes := []int64{Min64BitSigned, Min64BitSigned + 1, -7, -5, -1, 0, 1, 5, 7, Max64BitSigned - 1, Max64BitSigned}
	randomValue := func() int64 {
		switch rg.Intn(3) {
		case 0:
			return extremes[rg.Intn(len(extremes))]
		case 1:
			return rg.Int63n(41) - 20
		default:
			return int64(rg.Uint64())
		}
	}

	bsi := NewDefaultBSI()
	for i, v := range extremes {
		bsi.SetValue(uint64(i), v)
	}
	for i := len(extremes); i < 400; i++ {
		bsi.SetValue(uint64(i*5), randomValue())
	}
	require.Equal(t, 64, bsi.BitCount())

	queries := append([]int64{}, extremes...)
	for i := 0; i < 40; i++ {
		queries = append(queries, randomValue())
	}
	ops := []struct {
		op   Operation
		keep func(x, v int64) bool
	}{
		{LT, func(x, v int64) bool { return x < v }},
		{LE, func(x, v int64) bool { return x <= v }},
		{EQ, func(x, v int64) bool { return x == v }},
		{GE, func(x, v int64) bool { return x >= v }},
		{GT, func(x, v int64) bool { return x > v }},
	}
	for _, v := range queries {
		for _, tc := range ops {
			expected := filterByValue(bsi, func(x int64) bool { return tc.keep(x, v) })
			for _, parallelism := range []int{1, 4} {
				actual := bsi.CompareValue(parallelism, tc.op, v, 0, nil)
				if !actual.Equals(expected) {
					t.Fatalf("CompareValue(op %v, %d) = %v, want %v", tc.op, v, actual.ToArray(), expected.ToArray())
				}
			}
		}
	}
	for i := 0; i < 200; i++ {
		lo, hi := queries[rg.Intn(len(queries))], queries[rg.Intn(len(queries))]
		expected := filterByValue(bsi, func(x int64) bool { return x >= lo && x <= hi })
		actual := bsi.CompareValue(0, RANGE, lo, hi, nil)
		if !actual.Equals(expected) {
			t.Fatalf("CompareValue(RANGE, %d, %d) = %v, want %v", lo, hi, actual.ToArray(), expected.ToArray())
		}
	}
}

// TestCompareValueNarrowDifferential checks CompareValue on BSIs narrower
// than 64 planes (non-negative values only) with queries outside their range.
func TestCompareValueNarrowDifferential(t *testing.T) {
	rg := rand.New(rand.NewSource(11))
	for _, maxValue := range []int64{1, 100, 1 << 20, 1<<40 + 3} {
		bsi := NewBSI(maxValue, 0)
		require.Less(t, bsi.BitCount(), 64)
		for i := 0; i < 300; i++ {
			bsi.SetValue(uint64(i*3), rg.Int63n(maxValue+1))
		}
		queries := []int64{Min64BitSigned, -1, 0, 1, maxValue - 1, maxValue, maxValue + 1, 2 * maxValue, Max64BitSigned}
		for i := 0; i < 20; i++ {
			queries = append(queries, rg.Int63n(maxValue+1))
		}
		for _, v := range queries {
			for _, tc := range []struct {
				op   Operation
				keep func(x int64) bool
			}{
				{LT, func(x int64) bool { return x < v }},
				{LE, func(x int64) bool { return x <= v }},
				{EQ, func(x int64) bool { return x == v }},
				{GE, func(x int64) bool { return x >= v }},
				{GT, func(x int64) bool { return x > v }},
			} {
				expected := filterByValue(bsi, tc.keep)
				actual := bsi.CompareValue(0, tc.op, v, 0, nil)
				if !actual.Equals(expected) {
					t.Fatalf("max %d: CompareValue(op %v, %d) = %v, want %v", maxValue, tc.op, v, actual.ToArray(), expected.ToArray())
				}
			}
			for _, hi := range queries {
				expected := filterByValue(bsi, func(x int64) bool { return x >= v && x <= hi })
				actual := bsi.CompareValue(0, RANGE, v, hi, nil)
				if !actual.Equals(expected) {
					t.Fatalf("max %d: CompareValue(RANGE, %d, %d) = %v, want %v", maxValue, v, hi, actual.ToArray(), expected.ToArray())
				}
			}
		}
	}
}
