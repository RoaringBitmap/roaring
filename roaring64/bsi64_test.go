package roaring64

import (
	"bytes"
	"cmp"
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"math/big"
	"math/rand"
	"os"
	"runtime"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	// Min64BitSigned - Minimum 64 bit value
	Min64BitSigned = -9223372036854775808
	// Max64BitSigned - Maximum 64 bit value
	Max64BitSigned = 9223372036854775807
)

func TestSetAndGetSimple(t *testing.T) {

	bsi := NewBSI(999, 0)
	require.NotNil(t, bsi.bA)
	assert.Equal(t, 10, bsi.BitCount())

	bsi.SetValue(1, 8)
	gv, ok := bsi.GetValue(1)
	assert.True(t, ok)
	assert.Equal(t, int64(8), gv)
}

func TestSetMany(t *testing.T) {
	bsi := setup()

	upd := BitmapOf(30, 31, 32, 33, 34, 35, 101, 102, 103)
	// update many including existing columns
	bsi.SetMany(upd, 35)

	matches := bsi.CompareValue(0, EQ, 35, 0, nil)

	assert.True(t, upd.Equals(matches))
}

func TestSetAndGetBigValue(t *testing.T) {

	// Set a large UUID value---
	bsi := NewDefaultBSI()
	bigUUID := big.NewInt(-578664753978847603) // Upper bits
	bigUUID.Lsh(bigUUID, 64)
	lowBits := big.NewInt(-5190910309365112881) // Lower bits
	bigUUID.Add(bigUUID, lowBits)               // Lower bits

	bsi.SetBigValue(1, bigUUID)
	assert.Equal(t, bigUUID.BitLen(), bsi.BitCount())
	bv, _ := bsi.GetBigValue(1)
	assert.Equal(t, bigUUID, bv)

	// Any code past this point will expect a panic error.  This will happen if a large value was set
	// with SetBigValue() followed by a call to GetValue() where the set value exceeds 64 bits.
	defer func() {
		if r := recover(); r == nil {
			t.Errorf("The code did not panic")
		}
	}()
	bsi.GetValue(1) // this should panic.  If so the test will pass.
}

func TestSetAndGetUUIDValue(t *testing.T) {
	uuidVal, _ := uuid.NewRandom()
	b, errx := uuidVal.MarshalBinary()
	assert.Nil(t, errx)
	bigUUID := new(big.Int)
	bigUUID.SetBytes(b)
	bsi := NewDefaultBSI()
	bsi.SetBigValue(1, bigUUID)
	assert.Equal(t, bigUUID.BitLen(), bsi.BitCount())
	bv, _ := bsi.GetBigValue(1)
	assert.Equal(t, bigUUID, bv)

	// big.Int.Bytes() drops leading zero bytes; use FillBytes to restore the
	// original length so uuid.FromBytes receives exactly len(b) bytes.
	bvBytes := make([]byte, len(b))
	bv.FillBytes(bvBytes)
	newUUID, err := uuid.FromBytes(bvBytes)
	assert.Nil(t, err)

	assert.Equal(t, uuidVal.String(), newUUID.String())
}

// TestSetAndGetUUIDValueLeadingZero is a deterministic regression test for the
// case where the UUID binary representation has a leading zero byte, which
// big.Int.Bytes() would silently drop.
func TestSetAndGetUUIDValueLeadingZero(t *testing.T) {
	// Construct a UUID whose MarshalBinary starts with 0x00.
	var uuidVal uuid.UUID
	uuidVal[0] = 0x00
	uuidVal[6] = 0x40 // version 4
	uuidVal[8] = 0x80 // variant bits
	b, errx := uuidVal.MarshalBinary()
	require.Nil(t, errx)
	require.Equal(t, 0x00, int(b[0]), "test requires leading zero byte")

	bigUUID := new(big.Int)
	bigUUID.SetBytes(b)
	bsi := NewDefaultBSI()
	bsi.SetBigValue(1, bigUUID)
	bv, _ := bsi.GetBigValue(1)

	bvBytes := make([]byte, len(b))
	bv.FillBytes(bvBytes)
	newUUID, err := uuid.FromBytes(bvBytes)
	assert.Nil(t, err)
	assert.Equal(t, uuidVal.String(), newUUID.String())
}

func secondsAndNanosToBigInt(seconds int64, nanos int32) *big.Int {
	b := make([]byte, 12)
	binary.BigEndian.PutUint64(b[:8], uint64(seconds))
	binary.BigEndian.PutUint32(b[8:], uint32(nanos))
	bigTime := new(big.Int)
	bigTime.SetBytes(b)
	return bigTime
}

func bigIntToSecondsAndNanos(big *big.Int) (seconds int64, nanos int32) {
	buf := make([]byte, 12)
	big.FillBytes(buf)
	seconds = int64(binary.BigEndian.Uint64(buf[:8]))
	nanos = int32(binary.BigEndian.Uint32(buf[8:]))
	return
}

func TestSetAndGetBigTimestamp(t *testing.T) {

	// Store a timestamp in a BSI as 2 values, seconds as int64 and nanosecond interval as int32 (96 bits)
	bigTime := secondsAndNanosToBigInt(int64(33286611346), int32(763295273))
	bsi := NewDefaultBSI()
	bsi.SetBigValue(1, bigTime)

	// Recover and check the known timestamp
	bv, _ := bsi.GetBigValue(1)
	seconds, nanoseconds := bigIntToSecondsAndNanos(bv)
	assert.Equal(t, seconds, int64(33286611346))
	assert.Equal(t, nanoseconds, int32(763295273))
	assert.Equal(t, 67, bsi.BitCount())
}

// This tests a corner case where a zero value is set on an empty BSI.  The bit count should never be zero.
func TestSetInitialValueZero(t *testing.T) {
	bsi := NewDefaultBSI()
	bsi.SetBigValue(1, big.NewInt(0))
	assert.Equal(t, 1, bsi.BitCount())
}

func TestRangeBig(t *testing.T) {

	bsi := NewDefaultBSI()

	// Use a fixed base time so values are deterministic and strictly ordered.
	base := time.Date(3026, 1, 1, 0, 0, 0, 0, time.UTC)
	for i := 0; i <= 100; i++ {
		ts := base.Add(time.Duration(i) * time.Second)
		secs := ts.UnixMilli() / 1000
		nano := int32(ts.Nanosecond())
		bigTime := secondsAndNanosToBigInt(secs, nano)
		bsi.SetBigValue(uint64(i), bigTime)
	}

	start, _ := bsi.GetBigValue(uint64(45)) // starting value at columnID 45
	end, _ := bsi.GetBigValue(uint64(55))   // ending value at columnID 55
	set := bsi.CompareBigValue(0, RANGE, start, end, nil)
	assert.Equal(t, uint64(11), set.GetCardinality())

	i := set.Iterator()
	for i.HasNext() {
		v := i.Next()
		assert.GreaterOrEqual(t, v, uint64(45))
		assert.LessOrEqual(t, v, uint64(55))
	}
	assert.Equal(t, 67, bsi.BitCount())
}

func setup() *BSI {
	bsi := NewBSI(100, 0)
	// Setup values
	for i := 0; i <= int(bsi.MaxValue); i++ {
		bsi.SetValue(uint64(i), int64(i))
	}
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

func setupRandom() (bsi *BSI, min, max int64) {
	bsi = NewBSI(99, -1)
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
	batch := make([]uint64, 100)
	iter := bsi.GetExistenceBitmap().ManyIterator()
	iter.NextMany(batch)
	min = Max64BitSigned
	max = Min64BitSigned
	for i := 0; i < len(batch); i++ {
		v, _ := bsi.GetValue(batch[i])
		if v > max {
			max = v
		}
		if v < min {
			min = v
		}
	}
	return bsi, min, max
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

func TestTwosComplement(t *testing.T) {
	assert.Equal(t, "1001110", twosComplement(big.NewInt(-50), 7).Text(2))
	assert.Equal(t, "110010", twosComplement(big.NewInt(50), 7).Text(2))
	assert.Equal(t, "0", twosComplement(big.NewInt(0), 7).Text(2))
	assert.Equal(t, "111001110", twosComplement(big.NewInt(-50), 9).Text(2))
	assert.Equal(t, "1111101", twosComplement(big.NewInt(-3), 7).Text(2))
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
		assert.Less(t, v, uint64(50))
	}
}

func TestGT(t *testing.T) {

	bsi := setup()
	gt := bsi.CompareValue(0, GT, 50, 0, nil)
	assert.Equal(t, uint64(50), gt.GetCardinality())

	i := gt.Iterator()
	for i.HasNext() {
		v := i.Next()
		assert.Greater(t, v, uint64(50))
	}
}

func TestNewBSI(t *testing.T) {
	bsi := NewBSI(100, 0)
	assert.Equal(t, 7, bsi.BitCount())
	bsi = NewBSI(5, -5)
	negBits := big.NewInt(-5)
	assert.Equal(t, negBits.BitLen(), bsi.BitCount())
	posBits := big.NewInt(5)
	assert.Equal(t, posBits.BitLen(), bsi.BitCount())

	bsi = NewDefaultBSI()
	assert.Equal(t, 0, bsi.BitCount())
	bsi.SetValue(1, int64(0))
	assert.Equal(t, 1, bsi.BitCount())
	bsi.SetValue(1, int64(-1))
	assert.Equal(t, 1, bsi.BitCount())
}

func TestGE(t *testing.T) {

	bsi := setup()
	ge := bsi.CompareValue(0, GE, 50, 0, nil)
	assert.Equal(t, uint64(51), ge.GetCardinality())

	i := ge.Iterator()
	for i.HasNext() {
		v := i.Next()
		assert.GreaterOrEqual(t, v, uint64(50))
	}
}

func TestLE(t *testing.T) {

	bsi := setup()
	le := bsi.CompareValue(0, LE, 50, 0, nil)
	assert.Equal(t, uint64(51), le.GetCardinality())

	i := le.Iterator()
	for i.HasNext() {
		v := i.Next()
		assert.LessOrEqual(t, v, uint64(50))
	}
}

func TestRangeSimple(t *testing.T) {

	bsi := setup()
	set := bsi.CompareValue(0, RANGE, 45, 55, nil)
	assert.Equal(t, uint64(11), set.GetCardinality())

	i := set.Iterator()
	for i.HasNext() {
		v := i.Next()
		assert.GreaterOrEqual(t, v, uint64(45))
		assert.LessOrEqual(t, v, uint64(55))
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

func TestSumSimple(t *testing.T) {

	bsi := setup()
	set := bsi.CompareValue(0, RANGE, 45, 55, nil)

	sum, count := bsi.Sum(set)
	assert.Equal(t, uint64(11), count)
	assert.Equal(t, int64(550), sum)
}

func TestTransposeSimple(t *testing.T) {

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
		assert.Equal(t, v, uint64(j))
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
	values := map[uint64]int64{1: 1000, 2: -1, 3: 1, 4: -1000}
	inputs := make([]*BSI, 0, len(values))
	for _, col := range []uint64{1, 2, 3, 4} {
		in := NewDefaultBSI()
		in.SetValue(col, values[col])
		inputs = append(inputs, in)
	}

	for _, runOptimized := range []bool{false, true} {
		for _, order := range [][]int{{0, 1, 2, 3}, {3, 2, 1, 0}, {1, 2, 0, 3}} {
			target := NewDefaultBSI()
			target.SetValue(5, -2) // narrow and negative: needs sign extension
			if runOptimized {
				target.RunOptimize()
			}
			bsis := make([]*BSI, len(order))
			for i, j := range order {
				bsis[i] = inputs[j]
			}
			target.ParOr(0, bsis...)
			for col, want := range values {
				gv, ok := target.GetValue(col)
				assert.True(t, ok)
				assert.Equal(t, want, gv, "column %d, order %v, runOptimized %v", col, order, runOptimized)
			}
			gv, ok := target.GetValue(5)
			assert.True(t, ok)
			assert.Equal(t, int64(-2), gv, "column 5, order %v, runOptimized %v", order, runOptimized)
		}
	}
}

// The planes ParOr builds must not share storage with each other or with
// the inputs: here several target planes come from the same sign plane.
func TestParOrDoesNotAliasInputs(t *testing.T) {
	narrow := NewDefaultBSI()
	narrow.SetValue(1, -1)
	wide := NewDefaultBSI()
	wide.SetValue(2, 1<<20)

	target := NewDefaultBSI()
	target.ParOr(0, narrow, wide)
	target.SetValue(1, 3)

	gv, ok := target.GetValue(1)
	assert.True(t, ok)
	assert.Equal(t, int64(3), gv)
	gv, ok = target.GetValue(2)
	assert.True(t, ok)
	assert.Equal(t, int64(1<<20), gv)
	gv, ok = narrow.GetValue(1)
	assert.True(t, ok)
	assert.Equal(t, int64(-1), gv)
	gv, ok = wide.GetValue(2)
	assert.True(t, ok)
	assert.Equal(t, int64(1<<20), gv)
}

func TestNewBSIRetainSet(t *testing.T) {

	bsi := setup()
	foundSet := BitmapOf(50)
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
	assert.Equal(t, uint64(574600), resultA.GetCardinality())

	resultB := bsi.BatchEqual(0, []int64{55, 57})
	assert.Equal(t, uint64(574600+515233), resultB.GetCardinality())

	bsi.ClearValues(resultA)
	resultC := bsi.BatchEqual(0, []int64{55, 57})
	assert.Equal(t, uint64(515233), resultC.GetCardinality())

}

func TestBSICopySignedValues(t *testing.T) {
	values := map[uint64]*big.Int{
		1: big.NewInt(-1),
		2: big.NewInt(-42),
		3: big.NewInt(Min64BitSigned),
		4: new(big.Int).Neg(new(big.Int).Lsh(big.NewInt(1), 100)),
		5: big.NewInt(0),
		6: big.NewInt(42),
	}
	for _, retain := range []bool{false, true} {
		t.Run(fmt.Sprintf("retain=%v", retain), func(t *testing.T) {
			bsi := NewDefaultBSI()
			for columnID, value := range values {
				bsi.SetBigValue(columnID, value)
			}
			var copied *BSI
			if retain {
				copied = bsi.NewBSIRetainSet(BitmapOf(1, 3, 4, 5, 6))
				assert.Equal(t, uint64(5), copied.GetCardinality())
				assert.False(t, copied.IsNegative(2))
			} else {
				copied = bsi.Clone()
				assert.Equal(t, uint64(6), copied.GetCardinality())
			}
			for columnID, value := range values {
				got, exists := copied.GetBigValue(columnID)
				if retain && columnID == 2 {
					assert.False(t, exists)
					continue
				}
				require.True(t, exists)
				assert.Equal(t, value, got, "column %d", columnID)
				assert.Equal(t, value.Sign() < 0, copied.IsNegative(columnID), "column %d", columnID)
			}
			copied.SetValue(1, 7)
			original, exists := bsi.GetBigValue(1)
			require.True(t, exists)
			assert.Equal(t, big.NewInt(-1), original)
			assert.True(t, bsi.IsNegative(1))
		})
	}
}

func BenchmarkBSIClone(b *testing.B) {
	bsi := NewDefaultBSI()
	for i := uint64(0); i < 1000; i++ {
		bsi.SetValue(i, int64(i)-500)
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		bsi.Clone()
	}
}

func TestCloneKeepsSettings(t *testing.T) {
	bsi := NewBSI(1000, -1000)
	bsi.SetValue(1, -5)
	bsi.SetValue(2, 7)
	bsi.RunOptimize()
	for name, copied := range map[string]*BSI{
		"Clone":           bsi.Clone(),
		"NewBSIRetainSet": bsi.NewBSIRetainSet(BitmapOf(1)),
	} {
		assert.Equal(t, int64(1000), copied.MaxValue, name)
		assert.Equal(t, int64(-1000), copied.MinValue, name)
		assert.True(t, copied.HasRunCompression(), name)
		assert.Equal(t, bsi.BitCount(), copied.BitCount(), name)
		v, ok := copied.GetValue(1)
		assert.True(t, ok, name)
		assert.Equal(t, int64(-5), v, name)
	}

	// A copy of a fixed-width BSI stays fixed-width: SetValue does not widen
	// it, just as it does not widen the original.
	clone := bsi.Clone()
	bsi.SetValue(3, 1<<40)
	clone.SetValue(3, 1<<40)
	assert.Equal(t, bsi.BitCount(), clone.BitCount())

	// A copy of an auto-sized BSI stays auto-sized.
	auto := NewDefaultBSI()
	auto.SetValue(1, 3)
	autoClone := auto.Clone()
	assert.False(t, autoClone.HasRunCompression())
	autoClone.SetValue(2, 1<<40)
	v, _ := autoClone.GetValue(2)
	assert.Equal(t, int64(1<<40), v)
}

func benchmarkBSIAddSetup(n int, bits uint, signed bool, seed int64) *BSI {
	r := rand.New(rand.NewSource(seed))
	bsi := NewDefaultBSI()
	for i := 0; i < n; i++ {
		v := r.Int63n(1 << bits)
		if signed {
			v -= 1 << (bits - 1)
		}
		bsi.SetValue(uint64(i), v)
	}
	return bsi
}

func BenchmarkBSIAdd(b *testing.B) {
	cases := []struct {
		name        string
		bits, oBits uint
		signed      bool
		increment   bool
	}{
		{name: "same-width-signed", bits: 30, oBits: 30, signed: true},
		{name: "same-width-unsigned", bits: 30, oBits: 30},
		{name: "narrow-other", bits: 40, oBits: 8},
		{name: "increment", bits: 30, increment: true},
	}
	for _, c := range cases {
		b.Run(c.name, func(b *testing.B) {
			base := benchmarkBSIAddSetup(100000, c.bits, c.signed, 1)
			var other *BSI
			if !c.increment {
				other = benchmarkBSIAddSetup(100000, c.oBits, c.signed, 2)
			}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				b.StopTimer()
				bsi := base.Clone()
				b.StartTimer()
				if c.increment {
					bsi.IncrementAll()
				} else {
					bsi.Add(other)
				}
			}
		})
	}
}

func TestClone(t *testing.T) {
	bsi := NewDefaultBSI()
	// Setup values
	for i := 1; i <= 10; i++ {
		bsi.SetValue(uint64(i), int64(i))
	}
	clone := bsi.Clone()
	for i := 0; i < 10; i++ {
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
	assert.Equal(t, uint64(10), clone.GetCardinality())
	bsi.Add(clone)
	assert.Equal(t, uint64(10), bsi.GetCardinality())
	for i := 1; i <= 10; i++ {
		a, _ := bsi.GetValue(uint64(i))
		b, _ := clone.GetValue(uint64(i))
		assert.Equal(t, b*2, a)
	}

}

func TestAddNegativeValues(t *testing.T) {
	cases := []struct{ a, b int64 }{
		{5, -3}, {-3, 5}, {1, -1}, {-1, -1}, {10, -20}, {-100, 1}, {0, -2}, {-7, 0},
	}
	for _, c := range cases {
		bsi := NewDefaultBSI()
		bsi.SetValue(1, c.a)
		other := NewDefaultBSI()
		other.SetValue(1, c.b)
		bsi.Add(other)
		v, ok := bsi.GetValue(1)
		assert.True(t, ok)
		assert.Equal(t, c.a+c.b, v, "%d + %d", c.a, c.b)
	}
}

func TestAddMixedSigns(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	bsi := NewDefaultBSI()
	other := NewDefaultBSI()
	want := map[uint64]int64{}
	for i := 0; i < 200; i++ {
		col := uint64(r.Intn(100))
		v := r.Int63n(1<<20) - 1<<19
		if i%2 == 0 {
			bsi.SetValue(col, v)
			want[col] = v
		} else {
			// columns may also be set only in other
			other.SetValue(col+50, v)
		}
	}
	for _, col := range other.GetExistenceBitmap().ToArray() {
		v, _ := other.GetValue(col)
		want[col] += v
	}
	bsi.Add(other)
	assert.Equal(t, uint64(len(want)), bsi.GetCardinality())
	for col, w := range want {
		v, ok := bsi.GetValue(col)
		assert.True(t, ok)
		assert.Equal(t, w, v, "column %d", col)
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

func TestBatchValueBig(t *testing.T) {
	bsi := NewDefaultBSI()

	// create a big value
	bv := big.NewInt(Max64BitSigned)
	bv.Mul(bv, big.NewInt(100))

	// Populate large timestamp values
	for i := 0; i <= 100; i++ {
		bsi.SetBigValue(uint64(i), bv)
	}
	result := bsi.BatchEqualBig(0, []*big.Int{bv})
	assert.Equal(t, uint64(101), result.GetCardinality())
}

func TestIncrementSimple(t *testing.T) {
	bsi := setup()
	bsi.IncrementAll()
	for i := 0; i < int(bsi.MaxValue); i++ {
		a, _ := bsi.GetValue(uint64(i))
		assert.Equal(t, int64(i+1), a)
	}
	bsi.Increment(BitmapOf(0))
	x, _ := bsi.GetValue(uint64(0))
	assert.Equal(t, int64(2), x)
	for i := 1; i < int(bsi.MaxValue); i++ {
		a, _ := bsi.GetValue(uint64(i))
		assert.Equal(t, int64(i+1), a)
	}
}

func TestIncrementFromZero(t *testing.T) {
	bsi := NewDefaultBSI()
	for i := 0; i < 10; i++ {
		bsi.SetValue(uint64(i), 0)
	}
	bsi.IncrementAll()

	assert.Equal(t, uint64(10), bsi.GetCardinality())
	sum, cnt := bsi.Sum(bsi.GetExistenceBitmap())
	assert.Equal(t, uint64(10), cnt)
	assert.Equal(t, int64(10), sum)
}

func TestIncrementNegative(t *testing.T) {
	bsi := NewDefaultBSI()
	bsi.SetValue(1, -1)
	bsi.SetValue(2, -2)
	bsi.SetValue(3, 3)
	bsi.IncrementAll()
	for col, want := range map[uint64]int64{1: 0, 2: -1, 3: 4} {
		v, ok := bsi.GetValue(col)
		assert.True(t, ok)
		assert.Equal(t, want, v, "column %d", col)
	}
}

func TestEqualsDifferentWidths(t *testing.T) {
	narrow := func(v int64) *BSI {
		bsi := NewDefaultBSI()
		bsi.SetValue(1, v)
		bsi.SetValue(2, 1)
		return bsi
	}
	wide := func(v int64) *BSI {
		bsi := NewBSI(1<<40, -(1 << 40))
		bsi.SetValue(1, v)
		bsi.SetValue(2, 1)
		return bsi
	}
	for _, v := range []int64{-1, -2, -5, 0, 3, 5} {
		n, w := narrow(v), wide(v)
		assert.NotEqual(t, n.BitCount(), w.BitCount())
		assert.True(t, n.Equals(w), "%d", v)
		assert.True(t, w.Equals(n), "%d", v)
	}

	// Different values must not compare equal, even when the low planes of
	// the narrower BSI match those of the wider one.
	minusOne := narrow(-1) // planes 11
	three := NewDefaultBSI()
	three.SetValue(1, 4) // planes 0010
	three.SetValue(1, 3) // planes 0011
	three.SetValue(2, 1)
	assert.Greater(t, three.BitCount(), minusOne.BitCount())
	assert.False(t, minusOne.Equals(three))
	assert.False(t, three.Equals(minusOne))
	assert.False(t, wide(-1).Equals(wide(3)))

	// A BSI with no planes holds only zeros.
	noPlanes := &BSI{}
	noPlanes.eBM.Add(1)
	zero := NewDefaultBSI()
	zero.SetValue(1, 0)
	assert.True(t, noPlanes.Equals(zero))
	assert.True(t, zero.Equals(noPlanes))
	zero.SetValue(1, -1)
	assert.False(t, noPlanes.Equals(zero))
	assert.False(t, zero.Equals(noPlanes))
}

func TestNewBSIBounds(t *testing.T) {
	// NewBSI(100, 0) is 7 bits plus a sign: -128..127, wider than [0, 100].
	bsi := NewBSI(100, 0)
	assert.Equal(t, 7, bsi.BitCount())
	bsi.SetValue(1, 120)
	bsi.SetValue(2, -1)
	bsi.SetValue(3, 128)
	bsi.SetValue(4, 200)
	for col, want := range map[uint64]int64{1: 120, 2: -1, 3: -128, 4: -56} {
		v, ok := bsi.GetValue(col)
		assert.True(t, ok)
		assert.Equal(t, want, v, "column %d", col)
	}

	many := NewBitmap()
	many.Add(5)
	bsi.SetMany(many, 200)
	v, ok := bsi.GetValue(5)
	assert.True(t, ok)
	assert.Equal(t, int64(-56), v)

	// Add widens a bounded BSI and leaves the recorded bounds alone.
	other := NewDefaultBSI()
	other.SetValue(4, -1<<20)
	before := bsi.BitCount()
	bsi.Add(other)
	assert.Greater(t, bsi.BitCount(), before)
	v, ok = bsi.GetValue(4)
	assert.True(t, ok)
	assert.Equal(t, int64(-56-1<<20), v)
	assert.Equal(t, int64(100), bsi.MaxValue)
	assert.Equal(t, int64(0), bsi.MinValue)
}

func TestAddWidth(t *testing.T) {
	// Repeated additions do not keep widening the BSI.
	bsi := NewDefaultBSI()
	bsi.SetValue(1, 3)
	one := NewDefaultBSI()
	one.SetValue(1, 1)
	for i := 0; i < 100; i++ {
		bsi.Add(one)
	}
	v, _ := bsi.GetValue(1)
	assert.Equal(t, int64(103), v)
	width := bsi.BitCount()
	assert.Equal(t, 7, width) // 103 needs 7 bits plus the sign

	// The width never shrinks, even when the values get smaller.
	minusOne := NewDefaultBSI()
	minusOne.SetValue(1, -1)
	for i := 0; i < 100; i++ {
		bsi.Add(minusOne)
	}
	v, _ = bsi.GetValue(1)
	assert.Equal(t, int64(3), v)
	assert.Equal(t, width, bsi.BitCount())

	// A fixed-width BSI keeps its width and its bounds when the sum fits,
	// and is widened when it does not. MaxValue and MinValue are unchanged.
	fixed := NewBSI(1000, -1000)
	fixedWidth := fixed.BitCount()
	fixed.SetValue(1, -500)
	fixed.Add(one)
	assert.Equal(t, fixedWidth, fixed.BitCount())
	v, _ = fixed.GetValue(1)
	assert.Equal(t, int64(-499), v)
	large := NewDefaultBSI()
	large.SetValue(1, -1<<20)
	fixed.Add(large)
	assert.Greater(t, fixed.BitCount(), fixedWidth)
	v, _ = fixed.GetValue(1)
	assert.Equal(t, int64(-499-1<<20), v)
	assert.Equal(t, int64(1000), fixed.MaxValue)
	assert.Equal(t, int64(-1000), fixed.MinValue)
}

func TestAddPastInt64(t *testing.T) {
	cases := []struct{ a, b int64 }{
		{math.MaxInt64, 1},
		{math.MaxInt64, math.MaxInt64},
		{math.MinInt64, -1},
		{math.MinInt64, math.MinInt64},
	}
	for _, c := range cases {
		bsi := NewDefaultBSI()
		bsi.SetValue(1, c.a)
		other := NewDefaultBSI()
		other.SetValue(1, c.b)
		bsi.Add(other)
		want := new(big.Int).Add(big.NewInt(c.a), big.NewInt(c.b))
		got, ok := bsi.GetBigValue(1)
		assert.True(t, ok)
		assert.Equal(t, 0, want.Cmp(got), "%d + %d: got %v", c.a, c.b, got)
		assert.Panics(t, func() { bsi.GetValue(1) }, "%d + %d", c.a, c.b)
	}

	bsi := NewDefaultBSI()
	bsi.SetValue(1, math.MaxInt64)
	bsi.IncrementAll()
	got, _ := bsi.GetBigValue(1)
	want := new(big.Int).Add(big.NewInt(math.MaxInt64), big.NewInt(1))
	assert.Equal(t, 0, want.Cmp(got), "got %v", got)
	assert.Panics(t, func() { bsi.GetValue(1) })

	// Adding back into range makes the value readable as int64 again.
	minusOne := NewDefaultBSI()
	minusOne.SetValue(1, -1)
	bsi.Add(minusOne)
	v, _ := bsi.GetValue(1)
	assert.Equal(t, int64(math.MaxInt64), v)
}

// Column IDs in different roaring64 high halves make the carry bitmap hold
// a key that the value plane does not.
func TestAddAcrossHighKeys(t *testing.T) {
	const hi = uint64(1) << 32

	t.Run("increment", func(t *testing.T) {
		bsi := NewDefaultBSI()
		bsi.SetValue(0, 1)
		bsi.SetValue(hi, 2)
		bsi.IncrementAll()
		got, ok := bsi.GetValue(0)
		assert.True(t, ok)
		assert.Equal(t, int64(2), got)
		got, ok = bsi.GetValue(hi)
		assert.True(t, ok)
		assert.Equal(t, int64(3), got)
	})

	t.Run("add one", func(t *testing.T) {
		bsi := NewDefaultBSI()
		bsi.SetValue(0, 1)
		bsi.SetValue(hi, 2)
		one := NewDefaultBSI()
		one.SetValue(0, 1)
		one.SetValue(hi, 1)
		bsi.Add(one)
		got, ok := bsi.GetValue(0)
		assert.True(t, ok)
		assert.Equal(t, int64(2), got)
		got, ok = bsi.GetValue(hi)
		assert.True(t, ok)
		assert.Equal(t, int64(3), got)
		got, ok = one.GetValue(0)
		assert.True(t, ok)
		assert.Equal(t, int64(1), got)
		got, ok = one.GetValue(hi)
		assert.True(t, ok)
		assert.Equal(t, int64(1), got)
	})

	t.Run("add minus one", func(t *testing.T) {
		bsi := NewDefaultBSI()
		bsi.SetValue(0, -1)
		bsi.SetValue(hi, 4)
		minus := NewDefaultBSI()
		minus.SetValue(0, -1)
		minus.SetValue(hi, -1)
		bsi.Add(minus)
		got, ok := bsi.GetValue(0)
		assert.True(t, ok)
		assert.Equal(t, int64(-2), got)
		got, ok = bsi.GetValue(hi)
		assert.True(t, ok)
		assert.Equal(t, int64(3), got)
		got, ok = minus.GetValue(0)
		assert.True(t, ok)
		assert.Equal(t, int64(-1), got)
	})
}

func TestTransposeWithCounts(t *testing.T) {
	bsi := setup()
	bsi.SetValue(101, 50)
	transposed := bsi.TransposeWithCounts(0, bsi.GetExistenceBitmap(), bsi.GetExistenceBitmap())
	a, ok := transposed.GetValue(uint64(50))
	assert.True(t, ok)
	assert.Equal(t, int64(2), a)
	a, ok = transposed.GetValue(uint64(49))
	assert.True(t, ok)
	assert.Equal(t, int64(1), a)
}

func TestRangeAllNegative(t *testing.T) {
	bsi := setupAllNegative()
	assert.Equal(t, uint64(100), bsi.GetCardinality())
	set := bsi.CompareValue(0, RANGE, -55, -45, nil)
	assert.Equal(t, uint64(11), set.GetCardinality())

	i := set.Iterator()
	for i.HasNext() {
		val, _ := bsi.GetValue(i.Next())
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
	//set := bsi.CompareValue(0, GE, 3, 0, nil)
	//assert.Equal(t, uint64(3), set.GetCardinality())
	set := bsi.CompareValue(0, GE, -3, 0, nil)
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
		val, _ := bsi.GetValue(i.Next())
		assert.GreaterOrEqual(t, val, int64(-3))
		assert.LessOrEqual(t, val, int64(3))
	}
}

func TestAutoSizeWithNegative(t *testing.T) {
	bsi := setupAutoSizeNegativeBoundary()
	assert.Equal(t, uint64(11), bsi.GetCardinality())
	set := bsi.CompareValue(0, RANGE, -3, 3, nil)

	i := set.Iterator()
	for i.HasNext() {
		val, _ := bsi.GetValue(i.Next())
		assert.GreaterOrEqual(t, val, int64(-3))
		assert.LessOrEqual(t, val, int64(3))
	}
}

func TestMinMaxSimple(t *testing.T) {
	bsi := setup()
	assert.Equal(t, int64(0), bsi.MinMax(0, MIN, bsi.GetExistenceBitmap()))
	assert.Equal(t, int64(100), bsi.MinMax(0, MAX, bsi.GetExistenceBitmap()))
}

func TestMinMaxAllNegative(t *testing.T) {
	bsi := setupAllNegative()
	assert.Equal(t, int64(-100), bsi.MinMax(0, MIN, bsi.GetExistenceBitmap()))
	assert.Equal(t, int64(-1), bsi.MinMax(0, MAX, bsi.GetExistenceBitmap()))
}

func TestMinMaxWithNegative(t *testing.T) {
	bsi := setupAutoSizeNegativeBoundary()
	assert.Equal(t, int64(-5), bsi.MinMax(0, MIN, bsi.GetExistenceBitmap()))
	assert.Equal(t, int64(5), bsi.MinMax(0, MAX, bsi.GetExistenceBitmap()))
}

func TestMinMaxWithRandom(t *testing.T) {
	bsi, min, max := setupRandom()
	assert.Equal(t, min, bsi.MinMax(0, MIN, bsi.GetExistenceBitmap()))
	assert.Equal(t, max, bsi.MinMax(0, MAX, bsi.GetExistenceBitmap()))
}

func TestMinMaxWithNilFoundSet(t *testing.T) {
	bsi, min, max := setupRandom()
	assert.Equal(t, min, bsi.MinMax(0, MIN, nil))
	assert.Equal(t, max, bsi.MinMax(0, MAX, nil))
}

func TestMinMaxWithSubset(t *testing.T) {
	bsi := NewDefaultBSI()
	bsi.SetValue(1, -40)
	bsi.SetValue(2, -10)
	bsi.SetValue(3, 5)
	bsi.SetValue(4, 20)
	bsi.SetValue(5, 100)

	foundSet := BitmapOf(2, 3, 4)
	assert.Equal(t, int64(-10), bsi.MinMax(0, MIN, foundSet))
	assert.Equal(t, int64(20), bsi.MinMax(0, MAX, foundSet))
}

func TestMinMaxBigWithLargeValues(t *testing.T) {
	bsi := NewDefaultBSI()
	minValue := new(big.Int).Lsh(big.NewInt(1), 90)
	midValue := new(big.Int).Lsh(big.NewInt(1), 95)
	maxValue := new(big.Int).Lsh(big.NewInt(1), 100)
	bsi.SetBigValue(10, minValue)
	bsi.SetBigValue(11, midValue)
	bsi.SetBigValue(12, maxValue)

	foundSet := BitmapOf(10, 12)
	assert.Equal(t, 0, bsi.MinMaxBig(0, MIN, foundSet).Cmp(minValue))
	assert.Equal(t, 0, bsi.MinMaxBig(0, MAX, foundSet).Cmp(maxValue))
}

func TestBSIWriteToReadFrom(t *testing.T) {
	file, err := os.CreateTemp(t.TempDir(), "bsi-test")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	bsi, min, max := setupRandom()
	_, err = bsi.WriteTo(file)
	if err != nil {
		t.Fatal(err)
	}

	file.Seek(io.SeekStart, 0)

	bsi2 := NewDefaultBSI()
	_, err3 := bsi2.ReadFrom(file)
	if err3 != nil {
		t.Fatal(err3)
	}
	assert.True(t, bsi.Equals(bsi2))
	assert.Equal(t, min, bsi2.MinMax(0, MIN, bsi2.GetExistenceBitmap()))
	assert.Equal(t, max, bsi2.MinMax(0, MAX, bsi2.GetExistenceBitmap()))
}

type bsiColValPair struct {
	col uint64
	val int64
}

func bytesToBsiColValPairs(b []byte) (slice []bsiColValPair, err error) {
	r := bytes.NewReader(b)
	for {
		var pair bsiColValPair
		pair.col, err = binary.ReadUvarint(r)
		if err == io.EOF {
			err = nil
			return
		}
		if err != nil {
			return
		}
		pair.val, err = binary.ReadVarint(r)
		if err != nil {
			return
		}
		slice = append(slice, pair)
	}
}

// Checks that the given column values write out and read back in to a BSI without changing. Slice
// should not have duplicate column indexes, as iterator will not render duplicates to match,
// and the BSI will contain the last value set.
func testBsiRoundTrip(t *testing.T, pairs []bsiColValPair) {
	bsi := NewDefaultBSI()
	for _, pair := range pairs {
		bsi.SetValue(pair.col, pair.val)
	}
	var buf bytes.Buffer
	_, err := bsi.WriteTo(&buf)
	if err != nil {
		t.Fatal(err)
	}
	_, err = bsi.ReadFrom(&buf)
	if err != nil {
		t.Fatal(err)
	}
	it := bsi.GetExistenceBitmap().Iterator()
	// The column ordering needs to match the one given by the iterator. This reorders the caller's
	// slice.
	slices.SortFunc(pairs, func(a, b bsiColValPair) int { return cmp.Compare(a.col, b.col) })
	for _, pair := range pairs {
		if !it.HasNext() {
			t.Fatalf("expected more columns: %v", pair.col)
		}
		bsiCol := it.Next()
		if pair.col != bsiCol {
			t.Fatalf("expected col %d, got %d", pair.col, bsiCol)
		}
		bsiVal, ok := bsi.GetValue(bsiCol)
		if !ok {
			t.Fatalf("expected col %d to exist", bsiCol)
		}
		if pair.val != bsiVal {
			t.Fatalf("expected col %d to have value %d, got %d", bsiCol, pair.val, bsiVal)
		}
	}
	if it.HasNext() {
		t.Fatal("expected no more columns")
	}

}

func TestBsiStreaming(t *testing.T) {
	testBsiRoundTrip(t, []bsiColValPair{})
	testBsiRoundTrip(t, []bsiColValPair{{0, 0}})
	testBsiRoundTrip(t, []bsiColValPair{{48, 0}})
}

// Test that the BSI can be mutated and still be equal to a fresh BSI with the same values.
func TestMutatedBsiEquality(t *testing.T) {
	mutated := NewDefaultBSI()
	mutated.SetValue(0, 2)
	mutated.SetValue(0, 1)
	fresh := NewDefaultBSI()
	fresh.SetValue(0, 1)
	assert.True(t, fresh.Equals(mutated))
	fresh.SetValue(0, 2)
	assert.False(t, fresh.Equals(mutated))
	// Now fresh has been mutated in the same pattern as mutated.
	fresh.SetValue(0, 1)
	assert.True(t, fresh.Equals(mutated))
}

func TestSumWithNil(t *testing.T) {
	bsi := setupNegativeBoundary()
	assert.Equal(t, uint64(11), bsi.GetCardinality())
	sum, cnt := bsi.Sum(nil)
	assert.Equal(t, uint64(11), cnt)
	assert.Equal(t, int64(0), sum)
}

func TestTransposeWithCountsNil(t *testing.T) {
	bsi := setup()
	bsi.SetValue(101, 50)
	transposed := bsi.TransposeWithCounts(0, nil, nil)
	a, ok := transposed.GetValue(uint64(50))
	assert.True(t, ok)
	assert.Equal(t, int64(2), a)
	a, ok = transposed.GetValue(uint64(49))
	assert.True(t, ok)
	assert.Equal(t, int64(1), a)
}

func TestRangeNilBig(t *testing.T) {

	bsi := NewDefaultBSI()

	// Populate large timestamp values
	for i := 0; i <= 100; i++ {
		t := time.Now()
		newTime := t.AddDate(1000, 0, 0) // Add 1000 years
		secs := newTime.UnixMilli() / 1000
		nano := int32(newTime.Nanosecond())
		bigTime := secondsAndNanosToBigInt(secs, nano)
		bsi.SetBigValue(uint64(i), bigTime)
	}

	start, _ := bsi.GetBigValue(uint64(45)) // starting value at columnID 45
	end, _ := bsi.GetBigValue(uint64(55))   // ending value at columnID 55
	setStart := bsi.CompareBigValue(0, RANGE, nil, end, nil)
	tmpStart := bsi.CompareBigValue(0, RANGE, bsi.MinMaxBig(0, MIN, nil), end, nil)
	assert.Equal(t, tmpStart.GetCardinality(), setStart.GetCardinality())

	setEnd := bsi.CompareBigValue(0, RANGE, start, nil, nil)
	tmpEnd := bsi.CompareBigValue(0, RANGE, start, bsi.MinMaxBig(0, MAX, nil), nil)
	assert.Equal(t, tmpEnd.GetCardinality(), setEnd.GetCardinality())

	setAll := bsi.CompareBigValue(0, RANGE, nil, nil, nil)
	tmpAll := bsi.CompareBigValue(0, RANGE, bsi.MinMaxBig(0, MIN, nil), bsi.MinMaxBig(0, MAX, nil), nil)
	assert.Equal(t, tmpAll.GetCardinality(), setAll.GetCardinality())
}

func TestRetain(t *testing.T) {
	bsi := setup() // values 0..100 inclusive = 101 entries
	retain := BitmapOf(50)
	dropped := bsi.Retain(retain)
	assert.Equal(t, uint64(100), dropped)
	assert.Equal(t, uint64(1), bsi.GetCardinality())
	val, ok := bsi.GetValue(50)
	assert.True(t, ok)
	assert.Equal(t, int64(50), val)

	// When retain covers all existing column IDs, nothing is dropped and bA is
	// not touched (the dropped==0 early-return path).
	dropped = bsi.Retain(BitmapOf(50, 99))
	assert.Equal(t, uint64(0), dropped)
	assert.Equal(t, uint64(1), bsi.GetCardinality())
}

func BenchmarkClearValues(b *testing.B) {
	bsi := setupLargeBSI(b)
	if bsi == nil {
		b.Skip("\n\nIMPORTANT: For testing file IO, the roaring library requires disk access.\nWe omit some tests for now.\n\n")
		return
	}
	resultA := bsi.CompareValue(0, EQ, 55, 0, nil)

	assert.Equal(b, uint64(574600), resultA.GetCardinality())
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		b.StopTimer()
		b2 := bsi.Clone()
		b.StartTimer()
		b2.ClearValues(resultA)
	}
}

// TestGetValueNegativeAfterGrowth checks that negative values stored in a
// NewDefaultBSI are returned correctly after bA grows because a larger positive
// value is added later. Previously, the sign bit was stranded at the old slot
// when bA was extended, causing wrong-sign results.
// See https://github.com/RoaringBitmap/roaring/issues/462
func TestGetValueNegativeAfterGrowth(t *testing.T) {
	bsi := NewDefaultBSI()
	for i := int64(-15); i <= 15; i++ {
		bsi.SetValue(uint64(i+15), i)
	}

	val, exists := bsi.GetValue(0)
	require.True(t, exists)
	assert.Equal(t, int64(-15), val, "before growth")

	// Adding 16 requires an extra bit and grows bA, shifting the sign slot.
	bsi.SetValue(uint64(16+15), 16)

	val, exists = bsi.GetValue(0)
	require.True(t, exists)
	assert.Equal(t, int64(-15), val, "after growth")
}

func TestSumBigValues(t *testing.T) {
	positive := new(big.Int).Lsh(big.NewInt(1), 149)
	positive.Add(positive, big.NewInt(7))
	negative := new(big.Int).Lsh(big.NewInt(1), 120)
	negative.Neg(negative)
	negative.Sub(negative, big.NewInt(11))
	values := []struct {
		columnID uint64
		value    *big.Int
	}{
		{1, big.NewInt(-9)},
		{2, positive},
		{3, negative},
		{4, big.NewInt(7)},
	}

	bsi := NewDefaultBSI()
	want := new(big.Int)
	for _, value := range values {
		bsi.SetBigValue(value.columnID, value.value)
		want.Add(want, value.value)
	}

	filteredWant := new(big.Int).Add(values[0].value, values[2].value)
	for _, test := range []struct {
		name     string
		foundSet *Bitmap
		want     *big.Int
		count    uint64
	}{
		{"all", nil, want, uint64(len(values))},
		{"filtered", BitmapOf(1, 3), filteredWant, 2},
	} {
		t.Run(test.name, func(t *testing.T) {
			sum, count := bsi.SumBigValues(test.foundSet)
			assert.Equal(t, test.count, count)
			assert.Zero(t, sum.Cmp(test.want))
		})
	}
}

// TestSumBigValuesParallel forces the parallel path of SumBigValues. It
// changes GOMAXPROCS, a process-wide setting, so it must not use t.Parallel.
func TestSumBigValuesParallel(t *testing.T) {
	previous := runtime.GOMAXPROCS(2)
	defer runtime.GOMAXPROCS(previous)

	const rows = 1 << 18
	columns := NewBitmap()
	columns.AddRange(0, rows)
	value := new(big.Int).Lsh(big.NewInt(-1), 64)
	bsi := NewDefaultBSI()
	bsi.SetBigMany(columns, value)
	bsi.SetValue(1, 7)
	want := new(big.Int).Mul(value, big.NewInt(rows-1))
	want.Add(want, big.NewInt(7))

	sum, count := bsi.SumBigValues(nil)
	assert.Equal(t, uint64(rows), count)
	assert.Zero(t, sum.Cmp(want))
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
		{-100, -10, -5, -3, -1, 0, 1, 3, 5, 10, 100},
		{0, 1, 3, 5, 10, 100},
	}
	bounds := []int64{math.MinInt64, -200, -100, -11, -10, -5, -3, -1, 0, 1, 3, 5, 10, 11, 100, 200, math.MaxInt64}

	for _, values := range sets {
		bsi := NewDefaultBSI()
		foundSet := BitmapOf(500, 501) // these two columns hold no value
		for i, v := range values {
			bsi.SetValue(uint64(i+1), v)
			foundSet.Add(uint64(i + 1))
		}
		// CompareValue documents that a bound outside of the range of the
		// stored values may give a wrong result, so only bounds in range are used.
		lo, hi := slices.Min(values), slices.Max(values)
		inRange := slices.DeleteFunc(slices.Clone(bounds), func(b int64) bool { return b < lo || b > hi })
		for _, o := range ops {
			ends := inRange
			if o.op != RANGE {
				ends = inRange[:1] // the end bound is only read by RANGE
			}
			for _, start := range inRange {
				for _, end := range ends {
					want := NewBitmap()
					for i, v := range values {
						if o.naive(v, start, end) {
							want.Add(uint64(i + 1))
						}
					}
					for _, fs := range []*Bitmap{nil, foundSet} {
						got := bsi.CompareValue(0, o.op, start, end, fs)
						require.Truef(t, want.Equals(got), "%s(%d, %d) on %v, foundSet=%v: got %v, want %v",
							o.name, start, end, values, fs != nil, got.ToArray(), want.ToArray())
					}
				}
			}
		}
	}
}
