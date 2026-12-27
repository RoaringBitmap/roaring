package roaring64

import (
	"bytes"
	"fmt"
	"log"
	"math/rand"
	"strconv"
	"sync"
	"testing"

	"github.com/RoaringBitmap/roaring/v2"
	"github.com/bits-and-blooms/bitset"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestIssue386(t *testing.T) {
	a := NewBitmap()
	for i := uint64(0); i < 1000; i++ {
		a.Add(i)
	}
	a.SetCopyOnWrite(true)
	aClone := a.Clone()
	assert.False(t, a.Contains(1001))
	assert.EqualValues(t, 1000, a.GetCardinality())
	assert.EqualValues(t, 1000, aClone.GetCardinality())
	b := NewBitmap()
	b.Add(1001)
	assert.False(t, a.Contains(1001))
	assert.True(t, b.Contains(1001))
	assert.EqualValues(t, 1000, a.GetCardinality())
	assert.EqualValues(t, 1000, aClone.GetCardinality())
	c := NewBitmap()
	c.Or(aClone)
	assert.EqualValues(t, 1000, c.GetCardinality())
	assert.EqualValues(t, 1000, a.GetCardinality())
	assert.EqualValues(t, 1000, aClone.GetCardinality())
	c.Or(b)
	assert.EqualValues(t, 1001, c.GetCardinality())
	assert.True(t, c.Contains(1001))
	assert.False(t, a.Contains(1001))
	assert.EqualValues(t, 1000, a.GetCardinality())
	assert.EqualValues(t, 1000, aClone.GetCardinality())
}

func TestCloneOfCOW(t *testing.T) {
	rb1 := NewBitmap()
	rb1.SetCopyOnWrite(true)
	rb1.Add(uint64(10))
	rb1.Add(uint64(12))
	rb1.Remove(uint64(12))

	rb2 := rb1.Clone()

	rb3 := rb1.Clone()

	rb2.Remove(uint64(10))

	for i := uint64(100); i < 200; i++ {
		rb3.Add(i)
	}

	assert.True(t, rb2.IsEmpty())
	assert.False(t, rb1.IsEmpty())
	assert.EqualValues(t, 100+1, rb3.GetCardinality())
	assert.True(t, rb1.Contains(uint64(10)))
	assert.EqualValues(t, 1, rb1.GetCardinality())
}

func TestCloneOfCOWRange(t *testing.T) {
	rb1 := NewBitmap()
	rb1.SetCopyOnWrite(true)
	rb1.Add(uint64(10))
	rb1.Add(uint64(12))
	rb1.Remove(uint64(12))

	rb2 := rb1.Clone()

	rb3 := rb1.Clone()

	rb2.Remove(uint64(10))

	rb3.AddRange(uint64(100), uint64(200))

	assert.True(t, rb2.IsEmpty())
	assert.False(t, rb1.IsEmpty())
	assert.EqualValues(t, 100+1, rb3.GetCardinality())
	assert.True(t, rb1.Contains(uint64(10)))
	assert.EqualValues(t, 1, rb1.GetCardinality())
}

func TestRoaringBitmapBitmapOfCOW(t *testing.T) {
	array := []uint64{5580, 33722, 44031, 57276, 83097, 234294967296, 195839473298, 14000000000000000100}
	bmp := BitmapOf(array...)
	bmp.SetCopyOnWrite(true)

	assert.EqualValues(t, len(array), bmp.GetCardinality())
}

func TestRoaringBitmapAddCOW(t *testing.T) {
	array := []uint64{5580, 33722, 44031, 57276, 83097, 234294967296, 195839473298, 14000000000000000100}
	bmp := New()
	bmp.SetCopyOnWrite(true)
	for _, v := range array {
		bmp.Add(v)
	}

	assert.EqualValues(t, len(array), bmp.GetCardinality())
}

func TestRoaringBitmapAddManyCOW(t *testing.T) {
	array := []uint64{5580, 33722, 44031, 57276, 83097}
	bmp := NewBitmap()
	bmp.SetCopyOnWrite(true)

	bmp.AddMany(array)

	assert.EqualValues(t, len(array), bmp.GetCardinality())
}

// https://github.com/RoaringBitmap/roaring/issues/64
func TestFlip64COW(t *testing.T) {
	bm := New()
	bm.SetCopyOnWrite(true)

	bm.AddInt(0)
	bm.Flip(uint64(1), uint64(2))
	i := bm.Iterator()

	assert.False(t, i.Next() != 0 || i.Next() != 1 || i.HasNext())
}

// https://github.com/RoaringBitmap/roaring/issues/64
func TestFlip64OffCOW(t *testing.T) {
	bm := New()
	bm.SetCopyOnWrite(true)

	bm.AddInt(10)
	bm.Flip(uint64(11), uint64(12))
	i := bm.Iterator()

	assert.False(t, i.Next() != 10 || i.Next() != 11 || i.HasNext())
}

func TestStringerCOW(t *testing.T) {
	v := NewBitmap()
	v.SetCopyOnWrite(true)
	for i := uint64(0); i < 10; i++ {
		v.Add(i)
	}

	assert.Equal(t, "{0,1,2,3,4,5,6,7,8,9}", v.String())

	v.RunOptimize()

	assert.Equal(t, "{0,1,2,3,4,5,6,7,8,9}", v.String())
}

func TestFastCardCOW(t *testing.T) {
	bm := NewBitmap()
	bm.SetCopyOnWrite(true)
	bm.Add(uint64(1))
	bm.AddRange(uint64(21), uint64(260000))

	bm2 := NewBitmap()
	bm2.SetCopyOnWrite(true)
	bm2.Add(uint64(25))

	assert.EqualValues(t, 1, bm2.AndCardinality(bm))
	assert.Equal(t, bm.GetCardinality(), bm2.OrCardinality(bm))
	assert.EqualValues(t, 1, bm.AndCardinality(bm2))
	assert.Equal(t, bm.GetCardinality(), bm.OrCardinality(bm2))
	assert.EqualValues(t, 1, bm2.AndCardinality(bm))
	assert.Equal(t, bm.GetCardinality(), bm2.OrCardinality(bm))

	bm.RunOptimize()

	assert.EqualValues(t, 1, bm2.AndCardinality(bm))
	assert.Equal(t, bm.GetCardinality(), bm2.OrCardinality(bm))
	assert.EqualValues(t, 1, bm.AndCardinality(bm2))
	assert.Equal(t, bm.GetCardinality(), bm.OrCardinality(bm2))
	assert.EqualValues(t, 1, bm2.AndCardinality(bm))
	assert.Equal(t, bm.GetCardinality(), bm2.OrCardinality(bm))
}

func TestIntersects1COW(t *testing.T) {
	bm := NewBitmap()
	bm.SetCopyOnWrite(true)
	bm.Add(uint64(1))
	bm.AddRange(uint64(21), uint64(26))

	bm2 := NewBitmap()
	bm2.SetCopyOnWrite(true)
	bm2.Add(uint64(25))

	assert.True(t, bm2.Intersects(bm))

	bm.Remove(uint64(25))
	assert.False(t, bm2.Intersects(bm))

	bm.AddRange(uint64(1), uint64(100000))
	assert.True(t, bm2.Intersects(bm))
}

func TestRangePanicCOW(t *testing.T) {
	bm := NewBitmap()
	bm.SetCopyOnWrite(true)
	bm.Add(uint64(1))
	bm.AddRange(uint64(21), uint64(26))
	bm.AddRange(uint64(9), uint64(14))
	bm.AddRange(uint64(11), uint64(16))
}

func TestRangeRemovalCOW(t *testing.T) {
	bm := NewBitmap()
	bm.SetCopyOnWrite(true)
	bm.Add(uint64(1))
	bm.AddRange(uint64(21), uint64(26))
	bm.AddRange(uint64(9), uint64(14))
	bm.RemoveRange(uint64(11), uint64(16))
	bm.RemoveRange(uint64(1), uint64(26))

	assert.EqualValues(t, 0, bm.GetCardinality())

	bm.AddRange(uint64(1), uint64(10000))
	assert.EqualValues(t, 10000-1, bm.GetCardinality())

	bm.RemoveRange(uint64(1), uint64(10000))
	assert.EqualValues(t, 0, bm.GetCardinality())
}

func TestRangeRemovalFromContentCOW(t *testing.T) {
	bm := NewBitmap()
	bm.SetCopyOnWrite(true)
	for i := 100; i < 10000; i++ {
		bm.AddInt(i * 3)
	}
	bm.AddRange(uint64(21), uint64(26))
	bm.AddRange(uint64(9), uint64(14))
	bm.RemoveRange(uint64(11), uint64(16))
	bm.RemoveRange(uint64(0), uint64(30000))

	assert.EqualValues(t, 0, bm.GetCardinality())
}

func TestFlipOnEmptyCOW(t *testing.T) {
	t.Run("TestFlipOnEmpty in-place", func(t *testing.T) {
		bm := NewBitmap()
		bm.SetCopyOnWrite(true)
		bm.Flip(uint64(0), uint64(10))
		c := bm.GetCardinality()

		assert.EqualValues(t, 10, c)
	})

	t.Run("TestFlipOnEmpty, generating new result", func(t *testing.T) {
		bm := NewBitmap()
		bm.SetCopyOnWrite(true)
		bm = Flip(bm, 0, 10)
		c := bm.GetCardinality()

		assert.EqualValues(t, 10, c)
	})
}

func TestBitmapRankCOW(t *testing.T) {
	for N := uint64(1); N <= 1048576; N *= 2 {
		t.Run("rank tests"+strconv.Itoa(int(N)), func(t *testing.T) {
			for gap := uint64(1); gap <= 65536; gap *= 2 {
				rb1 := NewBitmap()
				rb1.SetCopyOnWrite(true)
				for x := uint64(0); x <= N; x += gap {
					rb1.Add(x)
				}
				for y := uint64(0); y <= N; y++ {
					if rb1.Rank(y) != (y+1+gap-1)/gap {
						assert.Equal(t, (y+1+gap-1)/gap, rb1.Rank(y))
					}
				}
			}
		})
	}
}

func TestBitmapSelectCOW(t *testing.T) {
	for N := uint64(1); N <= 1048576; N *= 2 {
		t.Run("rank tests"+strconv.Itoa(int(N)), func(t *testing.T) {
			for gap := uint64(1); gap <= 65536; gap *= 2 {
				rb1 := NewBitmap()
				rb1.SetCopyOnWrite(true)
				for x := uint64(0); x <= N; x += gap {
					rb1.Add(x)
				}
				for y := uint64(0); y <= N/gap; y++ {
					expectedInt := y * gap
					i, err := rb1.Select(y)
					if err != nil {
						t.Fatal(err)
					}

					if i != expectedInt {
						assert.Equal(t, expectedInt, i)
					}
				}
			}
		})
	}
}

// some extra tests
func TestBitmapExtraCOW(t *testing.T) {
	for N := uint64(1); N <= 65536; N *= 2 {
		t.Run("extra tests"+strconv.Itoa(int(N)), func(t *testing.T) {
			for gap := uint64(1); gap <= 65536; gap *= 2 {
				bs1 := bitset.New(0)
				rb1 := NewBitmap()
				rb1.SetCopyOnWrite(true)

				for x := uint64(0); x <= N; x += gap {
					bs1.Set(uint(x))
					rb1.Add(x)
				}

				assert.EqualValues(t, rb1.GetCardinality(), bs1.Count())
				assert.True(t, equalsBitSet(bs1, rb1))

				for offset := uint64(1); offset <= gap; offset *= 2 {
					bs2 := bitset.New(0)
					rb2 := NewBitmap()
					rb2.SetCopyOnWrite(true)

					for x := uint64(0); x <= N; x += gap {
						bs2.Set(uint(x + offset))
						rb2.Add(x + offset)
					}

					assert.EqualValues(t, rb2.GetCardinality(), bs2.Count())
					assert.True(t, equalsBitSet(bs2, rb2))

					clonebs1 := bs1.Clone()
					clonebs1.InPlaceIntersection(bs2)
					if !equalsBitSet(clonebs1, And(rb1, rb2)) {
						v := rb1.Clone()
						v.And(rb2)

						assert.True(t, equalsBitSet(clonebs1, v))
					}

					// testing OR
					clonebs1 = bs1.Clone()
					clonebs1.InPlaceUnion(bs2)

					assert.True(t, equalsBitSet(clonebs1, Or(rb1, rb2)))

					// testing XOR
					clonebs1 = bs1.Clone()
					clonebs1.InPlaceSymmetricDifference(bs2)

					assert.True(t, equalsBitSet(clonebs1, Xor(rb1, rb2)))

					//testing NOTAND
					clonebs1 = bs1.Clone()
					clonebs1.InPlaceDifference(bs2)

					assert.True(t, equalsBitSet(clonebs1, AndNot(rb1, rb2)))
				}
			}
		})
	}
}

func TestBitmapCOW(t *testing.T) {
	t.Run("Test Contains", func(t *testing.T) {
		rbm1 := NewBitmap()
		rbm1.SetCopyOnWrite(true)
		for k := 0; k < 1000; k++ {
			rbm1.AddInt(17 * k)
		}
		for k := 0; k < 17*1000; k++ {
			assert.Equal(t, k/17*17 == k, rbm1.ContainsInt(k))
		}
	})

	t.Run("Test Clone", func(t *testing.T) {
		rb1 := NewBitmap()
		rb1.SetCopyOnWrite(true)
		rb1.Add(uint64(10))

		rb2 := rb1.Clone()
		rb2.Remove(uint64(10))

		assert.True(t, rb1.Contains(uint64(10)))
	})

	t.Run("Test ANDNOT4", func(t *testing.T) {
		rb := NewBitmap()
		rb.SetCopyOnWrite(true)
		rb2 := NewBitmap()
		rb2.SetCopyOnWrite(true)

		for i := 0; i < 200000; i += 4 {
			rb2.AddInt(i)
		}
		for i := 200000; i < 400000; i += 14 {
			rb2.AddInt(i)
		}

		off := AndNot(rb2, rb)
		andNotresult := AndNot(rb, rb2)

		assert.True(t, rb.Equals(andNotresult))
		assert.True(t, rb2.Equals(off))

		rb2.AndNot(rb)
		assert.True(t, rb2.Equals(off))
	})

	t.Run("Test AND", func(t *testing.T) {
		rr := NewBitmap()
		rr.SetCopyOnWrite(true)
		for k := 0; k < 4000; k++ {
			rr.AddInt(k)
		}
		rr.Add(uint64(100000))
		rr.Add(uint64(110000))
		rr2 := NewBitmap()
		rr2.SetCopyOnWrite(true)
		rr2.Add(uint64(13))
		rrand := And(rr, rr2)
		array := rrand.ToArray()

		assert.Equal(t, 1, len(array))
		assert.EqualValues(t, 13, array[0])

		rr.And(rr2)
		array = rr.ToArray()

		assert.Equal(t, 1, len(array))
		assert.EqualValues(t, 13, array[0])
	})

	t.Run("Test AND 2", func(t *testing.T) {
		rr := NewBitmap()
		rr.SetCopyOnWrite(true)
		for k := 4000; k < 4256; k++ {
			rr.AddInt(k)
		}
		for k := 65536; k < 65536+4000; k++ {
			rr.AddInt(k)
		}
		for k := 3 * 65536; k < 3*65536+9000; k++ {
			rr.AddInt(k)
		}
		for k := 4 * 65535; k < 4*65535+7000; k++ {
			rr.AddInt(k)
		}
		for k := 6 * 65535; k < 6*65535+10000; k++ {
			rr.AddInt(k)
		}
		for k := 8 * 65535; k < 8*65535+1000; k++ {
			rr.AddInt(k)
		}
		for k := 9 * 65535; k < 9*65535+30000; k++ {
			rr.AddInt(k)
		}

		rr2 := NewBitmap()
		rr2.SetCopyOnWrite(true)
		for k := 4000; k < 4256; k++ {
			rr2.AddInt(k)
		}
		for k := 65536; k < 65536+4000; k++ {
			rr2.AddInt(k)
		}
		for k := 3*65536 + 2000; k < 3*65536+6000; k++ {
			rr2.AddInt(k)
		}
		for k := 6 * 65535; k < 6*65535+1000; k++ {
			rr2.AddInt(k)
		}
		for k := 7 * 65535; k < 7*65535+1000; k++ {
			rr2.AddInt(k)
		}
		for k := 10 * 65535; k < 10*65535+5000; k++ {
			rr2.AddInt(k)
		}
		correct := And(rr, rr2)
		rr.And(rr2)

		assert.True(t, correct.Equals(rr))
	})

	t.Run("Test AND 2", func(t *testing.T) {
		rr := NewBitmap()
		rr.SetCopyOnWrite(true)
		for k := 0; k < 4000; k++ {
			rr.AddInt(k)
		}
		rr.AddInt(100000)
		rr.AddInt(110000)
		rr2 := NewBitmap()
		rr2.SetCopyOnWrite(true)
		rr2.AddInt(13)

		rrand := And(rr, rr2)
		array := rrand.ToArray()

		assert.Equal(t, 1, len(array))
		assert.EqualValues(t, 13, array[0])
	})

	t.Run("Test AND 3a", func(t *testing.T) {
		rr := NewBitmap()
		rr.SetCopyOnWrite(true)
		rr2 := NewBitmap()
		rr2.SetCopyOnWrite(true)
		for k := 6 * 65536; k < 6*65536+10000; k++ {
			rr.AddInt(k)
		}
		for k := 6 * 65536; k < 6*65536+1000; k++ {
			rr2.AddInt(k)
		}
		result := And(rr, rr2)

		assert.EqualValues(t, 1000, result.GetCardinality())
	})

	t.Run("Test AND 3", func(t *testing.T) {
		var arrayand [11256]uint64
		//393,216
		pos := 0
		rr := NewBitmap()
		rr.SetCopyOnWrite(true)
		for k := 4000; k < 4256; k++ {
			rr.AddInt(k)
		}
		for k := 65536; k < 65536+4000; k++ {
			rr.AddInt(k)
		}
		for k := 3 * 65536; k < 3*65536+1000; k++ {
			rr.AddInt(k)
		}
		for k := 3*65536 + 1000; k < 3*65536+7000; k++ {
			rr.AddInt(k)
		}
		for k := 3*65536 + 7000; k < 3*65536+9000; k++ {
			rr.AddInt(k)
		}
		for k := 4 * 65536; k < 4*65536+7000; k++ {
			rr.AddInt(k)
		}
		for k := 8 * 65536; k < 8*65536+1000; k++ {
			rr.AddInt(k)
		}
		for k := 9 * 65536; k < 9*65536+30000; k++ {
			rr.AddInt(k)
		}

		rr2 := NewBitmap()
		rr2.SetCopyOnWrite(true)
		for k := 4000; k < 4256; k++ {
			rr2.AddInt(k)
			arrayand[pos] = uint64(k)
			pos++
		}
		for k := 65536; k < 65536+4000; k++ {
			rr2.AddInt(k)
			arrayand[pos] = uint64(k)
			pos++
		}
		for k := 3*65536 + 1000; k < 3*65536+7000; k++ {
			rr2.AddInt(k)
			arrayand[pos] = uint64(k)
			pos++
		}
		for k := 6 * 65536; k < 6*65536+10000; k++ {
			rr.AddInt(k)
		}
		for k := 6 * 65536; k < 6*65536+1000; k++ {
			rr2.AddInt(k)
			arrayand[pos] = uint64(k)
			pos++
		}

		for k := 7 * 65536; k < 7*65536+1000; k++ {
			rr2.AddInt(k)
		}
		for k := 10 * 65536; k < 10*65536+5000; k++ {
			rr2.AddInt(k)
		}
		rrand := And(rr, rr2)

		arrayres := rrand.ToArray()
		ok := true
		for i := range arrayres {
			if i < len(arrayand) {
				if arrayres[i] != arrayand[i] {
					log.Println(i, arrayres[i], arrayand[i])
					ok = false
				}
			} else {
				log.Println('x', arrayres[i])
				ok = false
			}
		}

		assert.Equal(t, len(arrayres), len(arrayand))
		assert.True(t, ok)
	})

	t.Run("Test AND 4", func(t *testing.T) {
		rb := NewBitmap()
		rb.SetCopyOnWrite(true)
		rb2 := NewBitmap()
		rb2.SetCopyOnWrite(true)

		for i := 0; i < 200000; i += 4 {
			rb2.AddInt(i)
		}
		for i := 200000; i < 400000; i += 14 {
			rb2.AddInt(i)
		}
		//TODO: Bitmap.And(bm,bm2)
		andresult := And(rb, rb2)
		off := And(rb2, rb)

		assert.True(t, andresult.Equals(off))
		assert.EqualValues(t, 0, andresult.GetCardinality())

		for i := 500000; i < 600000; i += 14 {
			rb.AddInt(i)
		}
		for i := 200000; i < 400000; i += 3 {
			rb2.AddInt(i)
		}
		andresult2 := And(rb, rb2)

		assert.EqualValues(t, 0, andresult.GetCardinality())
		assert.EqualValues(t, 0, andresult2.GetCardinality())

		for i := 0; i < 200000; i += 4 {
			rb.AddInt(i)
		}
		for i := 200000; i < 400000; i += 14 {
			rb.AddInt(i)
		}

		assert.EqualValues(t, 0, andresult.GetCardinality())

		rc := And(rb, rb2)
		rb.And(rb2)

		assert.Equal(t, rb.GetCardinality(), rc.GetCardinality())
	})

	t.Run("or test", func(t *testing.T) {
		rr := NewBitmap()
		rr.SetCopyOnWrite(true)
		for k := 0; k < 4000; k++ {
			rr.AddInt(k)
		}
		rr2 := NewBitmap()
		rr2.SetCopyOnWrite(true)
		for k := 4000; k < 8000; k++ {
			rr2.AddInt(k)
		}
		result := Or(rr, rr2)
		assert.Equal(t, rr.GetCardinality()+rr2.GetCardinality(), result.GetCardinality())
	})

	t.Run("basic test", func(t *testing.T) {
		rr := NewBitmap()
		rr.SetCopyOnWrite(true)
		var a [4002]uint64
		pos := 0
		for k := 0; k < 4000; k++ {
			rr.AddInt(k)
			a[pos] = uint64(k)
			pos++
		}
		rr.AddInt(100000)
		a[pos] = 100000
		pos++
		rr.AddInt(110000)
		a[pos] = 110000
		pos++
		array := rr.ToArray()
		ok := true
		for i := range a {
			if array[i] != a[i] {
				log.Println("rr : ", array[i], " a : ", a[i])
				ok = false
			}
		}

		assert.Equal(t, len(a), len(array))
		assert.True(t, ok)
	})

	t.Run("cardinality test", func(t *testing.T) {
		N := 1024
		for gap := 7; gap < 100000; gap *= 10 {
			for offset := 2; offset <= 1024; offset *= 2 {
				rb := NewBitmap()
				rb.SetCopyOnWrite(true)
				for k := 0; k < N; k++ {
					rb.AddInt(k * gap)
					assert.EqualValues(t, k+1, rb.GetCardinality())
				}

				assert.EqualValues(t, N, rb.GetCardinality())

				// check the add of existing values
				for k := 0; k < N; k++ {
					rb.AddInt(k * gap)
					assert.EqualValues(t, N, rb.GetCardinality())
				}

				rb2 := NewBitmap()
				rb2.SetCopyOnWrite(true)

				for k := 0; k < N; k++ {
					rb2.AddInt(k * gap * offset)
					assert.EqualValues(t, k+1, rb2.GetCardinality())
				}

				assert.EqualValues(t, N, rb2.GetCardinality())

				for k := 0; k < N; k++ {
					rb2.AddInt(k * gap * offset)
					assert.EqualValues(t, N, rb2.GetCardinality())
				}
				assert.EqualValues(t, N/offset, And(rb, rb2).GetCardinality())
				assert.EqualValues(t, 2*N-2*N/offset, Xor(rb, rb2).GetCardinality())
				assert.EqualValues(t, 2*N-N/offset, Or(rb, rb2).GetCardinality())
			}
		}
	})

	t.Run("clear test", func(t *testing.T) {
		rb := NewBitmap()
		rb.SetCopyOnWrite(true)
		for i := 0; i < 200000; i += 7 {
			// dense
			rb.AddInt(i)
		}
		for i := 200000; i < 400000; i += 177 {
			// sparse
			rb.AddInt(i)
		}

		rb2 := NewBitmap()
		rb2.SetCopyOnWrite(true)
		rb3 := NewBitmap()
		rb3.SetCopyOnWrite(true)
		for i := 0; i < 200000; i += 4 {
			rb2.AddInt(i)
		}
		for i := 200000; i < 400000; i += 14 {
			rb2.AddInt(i)
		}

		rb.Clear()

		assert.EqualValues(t, 0, rb.GetCardinality())
		assert.NotEqual(t, 0, rb2.GetCardinality())

		rb.AddInt(4)
		rb3.AddInt(4)
		andresult := And(rb, rb2)
		orresult := Or(rb, rb2)

		assert.EqualValues(t, 1, andresult.GetCardinality())
		assert.Equal(t, rb2.GetCardinality(), orresult.GetCardinality())

		for i := 0; i < 200000; i += 4 {
			rb.AddInt(i)
			rb3.AddInt(i)
		}
		for i := 200000; i < 400000; i += 114 {
			rb.AddInt(i)
			rb3.AddInt(i)
		}

		arrayrr := rb.ToArray()
		arrayrr3 := rb3.ToArray()
		ok := true
		for i := range arrayrr {
			if arrayrr[i] != arrayrr3[i] {
				ok = false
			}
		}

		assert.Equal(t, len(arrayrr3), len(arrayrr))
		assert.True(t, ok)
	})

	t.Run("flipTest1 ", func(t *testing.T) {
		rb := NewBitmap()
		rb.SetCopyOnWrite(true)
		rb.Flip(uint64(100000), uint64(200000)) // in-place on empty bitmap
		rbcard := rb.GetCardinality()

		assert.EqualValues(t, rbcard, 100000)

		bs := bitset.New(20000 - 10000)
		for i := uint(100000); i < 200000; i++ {
			bs.Set(i)
		}

		assert.True(t, equalsBitSet(bs, rb))
	})

	t.Run("flipTest1A", func(t *testing.T) {
		rb := NewBitmap()
		rb.SetCopyOnWrite(true)
		rb1 := Flip(rb, 100000, 200000)
		rbcard := rb1.GetCardinality()

		assert.EqualValues(t, rbcard, 100000)
		assert.EqualValues(t, rb.GetCardinality(), 0)

		bs := bitset.New(0)
		assert.True(t, equalsBitSet(bs, rb))

		for i := uint(100000); i < 200000; i++ {
			bs.Set(i)
		}

		assert.True(t, equalsBitSet(bs, rb1))
	})

	t.Run("flipTest2", func(t *testing.T) {
		rb := NewBitmap()
		rb.SetCopyOnWrite(true)
		rb.Flip(uint64(100000), uint64(100000))
		rbcard := rb.GetCardinality()

		assert.EqualValues(t, rbcard, 0)

		bs := bitset.New(0)
		assert.True(t, equalsBitSet(bs, rb))
	})

	t.Run("flipTest2A", func(t *testing.T) {
		rb := NewBitmap()
		rb.SetCopyOnWrite(true)
		rb1 := Flip(rb, 100000, 100000)

		rb.AddInt(1)
		rbcard := rb1.GetCardinality()

		assert.EqualValues(t, 0, rbcard)
		assert.EqualValues(t, rb.GetCardinality(), 1)

		bs := bitset.New(0)
		assert.True(t, equalsBitSet(bs, rb1))

		bs.Set(1)
		assert.True(t, equalsBitSet(bs, rb))
	})

	t.Run("flipTest3A", func(t *testing.T) {
		rb := NewBitmap()
		rb.SetCopyOnWrite(true)
		rb.Flip(uint64(100000), uint64(200000)) // got 100k-199999
		rb.Flip(uint64(100000), uint64(199991)) // give back 100k-199990
		rbcard := rb.GetCardinality()

		assert.EqualValues(t, 9, rbcard)

		bs := bitset.New(0)
		for i := uint(199991); i < 200000; i++ {
			bs.Set(i)
		}

		assert.True(t, equalsBitSet(bs, rb))
	})

	t.Run("flipTest4A", func(t *testing.T) {
		// fits evenly on both ends
		rb := NewBitmap()
		rb.SetCopyOnWrite(true)
		rb.Flip(uint64(100000), uint64(200000)) // got 100k-199999
		rb.Flip(uint64(65536), uint64(4*65536))
		rbcard := rb.GetCardinality()

		// 65536 to 99999 are 1s
		// 200000 to 262143 are 1s: total card

		assert.EqualValues(t, 96608, rbcard)

		bs := bitset.New(0)
		for i := uint(65536); i < 100000; i++ {
			bs.Set(i)
		}
		for i := uint(200000); i < 262144; i++ {
			bs.Set(i)
		}

		assert.True(t, equalsBitSet(bs, rb))
	})

	t.Run("flipTest5", func(t *testing.T) {
		// fits evenly on small end, multiple
		// containers
		rb := NewBitmap()
		rb.SetCopyOnWrite(true)
		rb.Flip(uint64(100000), uint64(132000))
		rb.Flip(uint64(65536), uint64(120000))
		rbcard := rb.GetCardinality()

		// 65536 to 99999 are 1s
		// 120000 to 131999

		assert.EqualValues(t, 46464, rbcard)

		bs := bitset.New(0)
		for i := uint(65536); i < 100000; i++ {
			bs.Set(i)
		}
		for i := uint(120000); i < 132000; i++ {
			bs.Set(i)
		}

		assert.True(t, equalsBitSet(bs, rb))
	})

	t.Run("flipTest6", func(t *testing.T) {
		rb := NewBitmap()
		rb.SetCopyOnWrite(true)
		rb1 := Flip(rb, 100000, 132000)
		rb2 := Flip(rb1, 65536, 120000)
		//rbcard := rb2.GetCardinality()

		bs := bitset.New(0)
		for i := uint(65536); i < 100000; i++ {
			bs.Set(i)
		}
		for i := uint(120000); i < 132000; i++ {
			bs.Set(i)
		}

		assert.True(t, equalsBitSet(bs, rb2))
	})

	t.Run("flipTest6A", func(t *testing.T) {
		rb := NewBitmap()
		rb.SetCopyOnWrite(true)
		rb1 := Flip(rb, 100000, 132000)
		rb2 := Flip(rb1, 99000, 2*65536)
		rbcard := rb2.GetCardinality()

		assert.EqualValues(t, 1928, rbcard)

		bs := bitset.New(0)
		for i := uint(99000); i < 100000; i++ {
			bs.Set(i)
		}
		for i := uint(2 * 65536); i < 132000; i++ {
			bs.Set(i)
		}

		assert.True(t, equalsBitSet(bs, rb2))
	})

	t.Run("flipTest7", func(t *testing.T) {
		// within 1 word, first container
		rb := NewBitmap()
		rb.SetCopyOnWrite(true)
		rb.Flip(uint64(650), uint64(132000))
		rb.Flip(uint64(648), uint64(651))
		rbcard := rb.GetCardinality()

		// 648, 649, 651-131999
		assert.EqualValues(t, 132000-651+2, rbcard)

		bs := bitset.New(0)
		bs.Set(648)
		bs.Set(649)
		for i := uint(651); i < 132000; i++ {
			bs.Set(i)
		}

		assert.True(t, equalsBitSet(bs, rb))
	})

	t.Run("flipTestBig", func(t *testing.T) {
		numCases := 1000
		rb := NewBitmap()
		rb.SetCopyOnWrite(true)
		bs := bitset.New(0)
		//Random r = new Random(3333);
		checkTime := 2.0

		for i := 0; i < numCases; i++ {
			start := rand.Intn(65536 * 20)
			end := rand.Intn(65536 * 20)
			if rand.Float64() < float64(0.1) {
				end = start + rand.Intn(100)
			}
			rb.Flip(uint64(start), uint64(end))
			if start < end {
				FlipRange(start, end, bs) // throws exception
			}
			// otherwise
			// insert some more ANDs to keep things sparser
			if rand.Float64() < 0.2 {
				mask := NewBitmap()
				mask.SetCopyOnWrite(true)
				mask1 := bitset.New(0)
				startM := rand.Intn(65536 * 20)
				endM := startM + 100000
				mask.Flip(uint64(startM), uint64(endM))
				FlipRange(startM, endM, mask1)
				mask.Flip(uint64(0), uint64(65536*20+100000))
				FlipRange(0, 65536*20+100000, mask1)
				rb.And(mask)
				bs.InPlaceIntersection(mask1)
			}
			// see if we can detect incorrectly shared containers
			if rand.Float64() < 0.1 {
				irrelevant := Flip(rb, 10, 100000)
				irrelevant.Flip(uint64(5), uint64(200000))
				irrelevant.Flip(uint64(190000), uint64(260000))
			}
			if float64(i) > checkTime {
				assert.True(t, equalsBitSet(bs, rb))
				checkTime *= 1.5
			}
		}
	})

	t.Run("ortest", func(t *testing.T) {
		rr := NewBitmap()
		rr.SetCopyOnWrite(true)
		for k := 0; k < 4000; k++ {
			rr.AddInt(k)
		}
		rr.AddInt(100000)
		rr.AddInt(110000)
		rr2 := NewBitmap()
		rr2.SetCopyOnWrite(true)
		for k := 0; k < 4000; k++ {
			rr2.AddInt(k)
		}

		rror := Or(rr, rr2)

		array := rror.ToArray()

		rr.Or(rr2)
		arrayirr := rr.ToArray()

		assert.True(t, IntsEquals(array, arrayirr))
	})

	t.Run("ORtest", func(t *testing.T) {
		rr := NewBitmap()
		rr.SetCopyOnWrite(true)
		for k := 4000; k < 4256; k++ {
			rr.AddInt(k)
		}
		for k := 65536; k < 65536+4000; k++ {
			rr.AddInt(k)
		}
		for k := 3 * 65536; k < 3*65536+9000; k++ {
			rr.AddInt(k)
		}
		for k := 4 * 65535; k < 4*65535+7000; k++ {
			rr.AddInt(k)
		}
		for k := 6 * 65535; k < 6*65535+10000; k++ {
			rr.AddInt(k)
		}
		for k := 8 * 65535; k < 8*65535+1000; k++ {
			rr.AddInt(k)
		}
		for k := 9 * 65535; k < 9*65535+30000; k++ {
			rr.AddInt(k)
		}

		rr2 := NewBitmap()
		rr2.SetCopyOnWrite(true)
		for k := 4000; k < 4256; k++ {
			rr2.AddInt(k)
		}
		for k := 65536; k < 65536+4000; k++ {
			rr2.AddInt(k)
		}
		for k := 3*65536 + 2000; k < 3*65536+6000; k++ {
			rr2.AddInt(k)
		}
		for k := 6 * 65535; k < 6*65535+1000; k++ {
			rr2.AddInt(k)
		}
		for k := 7 * 65535; k < 7*65535+1000; k++ {
			rr2.AddInt(k)
		}
		for k := 10 * 65535; k < 10*65535+5000; k++ {
			rr2.AddInt(k)
		}

		correct := Or(rr, rr2)
		rr.Or(rr2)

		assert.True(t, correct.Equals(rr))
	})

	t.Run("ortest2", func(t *testing.T) {
		arrayrr := make([]uint64, 4000+4000+2)
		pos := 0
		rr := NewBitmap()
		rr.SetCopyOnWrite(true)
		for k := 0; k < 4000; k++ {
			rr.AddInt(k)
			arrayrr[pos] = uint64(k)
			pos++
		}
		rr.AddInt(100000)
		rr.AddInt(110000)
		rr2 := NewBitmap()
		rr2.SetCopyOnWrite(true)
		for k := 4000; k < 8000; k++ {
			rr2.AddInt(k)
			arrayrr[pos] = uint64(k)
			pos++
		}

		arrayrr[pos] = 100000
		pos++
		arrayrr[pos] = 110000
		pos++

		rror := Or(rr, rr2)
		arrayor := rror.ToArray()

		assert.True(t, IntsEquals(arrayor, arrayrr))
	})

	t.Run("ortest3", func(t *testing.T) {
		V1 := make(map[int]bool)
		V2 := make(map[int]bool)

		rr := NewBitmap()
		rr.SetCopyOnWrite(true)
		rr2 := NewBitmap()
		rr2.SetCopyOnWrite(true)
		for k := 0; k < 4000; k++ {
			rr2.AddInt(k)
			V1[k] = true
		}
		for k := 3500; k < 4500; k++ {
			rr.AddInt(k)
			V1[k] = true
		}
		for k := 4000; k < 65000; k++ {
			rr2.AddInt(k)
			V1[k] = true
		}

		// In the second node of each roaring bitmap, we have two bitmap
		// containers.
		// So, we will check the union between two BitmapContainers
		for k := 65536; k < 65536+10000; k++ {
			rr.AddInt(k)
			V1[k] = true
		}

		for k := 65536; k < 65536+14000; k++ {
			rr2.AddInt(k)
			V1[k] = true
		}

		// In the 3rd node of each Roaring Bitmap, we have an
		// ArrayContainer, so, we will try the union between two
		// ArrayContainers.
		for k := 4 * 65535; k < 4*65535+1000; k++ {
			rr.AddInt(k)
			V1[k] = true
		}

		for k := 4 * 65535; k < 4*65535+800; k++ {
			rr2.AddInt(k)
			V1[k] = true
		}

		// For the rest, we will check if the union will take them in
		// the result
		for k := 6 * 65535; k < 6*65535+1000; k++ {
			rr.AddInt(k)
			V1[k] = true
		}

		for k := 7 * 65535; k < 7*65535+2000; k++ {
			rr2.AddInt(k)
			V1[k] = true
		}

		rror := Or(rr, rr2)
		valide := true

		for _, k := range rror.ToArray() {
			_, found := V1[int(k)]
			if !found {
				valide = false
			}
			V2[int(k)] = true
		}

		for k := range V1 {
			_, found := V2[k]
			if !found {
				valide = false
			}
		}

		assert.True(t, valide)
	})

	t.Run("ortest4", func(t *testing.T) {
		rb := NewBitmap()
		rb.SetCopyOnWrite(true)
		rb2 := NewBitmap()
		rb2.SetCopyOnWrite(true)

		for i := 0; i < 200000; i += 4 {
			rb2.AddInt(i)
		}
		for i := 200000; i < 400000; i += 14 {
			rb2.AddInt(i)
		}
		rb2card := rb2.GetCardinality()

		// check or against an empty bitmap
		orresult := Or(rb, rb2)
		off := Or(rb2, rb)

		assert.True(t, orresult.Equals(off))
		assert.Equal(t, orresult.GetCardinality(), rb2card)

		for i := 500000; i < 600000; i += 14 {
			rb.AddInt(i)
		}
		for i := 200000; i < 400000; i += 3 {
			rb2.AddInt(i)
		}
		// check or against an empty bitmap
		orresult2 := Or(rb, rb2)

		assert.Equal(t, orresult.GetCardinality(), rb2card)
		assert.Equal(t, rb2.GetCardinality()+rb.GetCardinality(), orresult2.GetCardinality())

		rb.Or(rb2)
		assert.True(t, rb.Equals(orresult2))
	})

	t.Run("randomTest", func(t *testing.T) {
		rTestCOW(t, 15)
		rTestCOW(t, 1024)
		rTestCOW(t, 4096)
		rTestCOW(t, 65536)
		rTestCOW(t, 65536*16)
	})

	t.Run("SimpleCardinality", func(t *testing.T) {
		N := 512
		gap := 70

		rb := NewBitmap()
		rb.SetCopyOnWrite(true)
		for k := 0; k < N; k++ {
			rb.AddInt(k * gap)
			assert.EqualValues(t, k+1, rb.GetCardinality())
		}

		assert.EqualValues(t, N, rb.GetCardinality())

		for k := 0; k < N; k++ {
			rb.AddInt(k * gap)
			assert.EqualValues(t, N, rb.GetCardinality())
		}
	})

	t.Run("XORtest", func(t *testing.T) {
		rr := NewBitmap()
		rr.SetCopyOnWrite(true)
		for k := 4000; k < 4256; k++ {
			rr.AddInt(k)
		}
		for k := 65536; k < 65536+4000; k++ {
			rr.AddInt(k)
		}
		for k := 3 * 65536; k < 3*65536+9000; k++ {
			rr.AddInt(k)
		}
		for k := 4 * 65535; k < 4*65535+7000; k++ {
			rr.AddInt(k)
		}
		for k := 6 * 65535; k < 6*65535+10000; k++ {
			rr.AddInt(k)
		}
		for k := 8 * 65535; k < 8*65535+1000; k++ {
			rr.AddInt(k)
		}
		for k := 9 * 65535; k < 9*65535+30000; k++ {
			rr.AddInt(k)
		}

		rr2 := NewBitmap()
		rr2.SetCopyOnWrite(true)
		for k := 4000; k < 4256; k++ {
			rr2.AddInt(k)
		}
		for k := 65536; k < 65536+4000; k++ {
			rr2.AddInt(k)
		}
		for k := 3*65536 + 2000; k < 3*65536+6000; k++ {
			rr2.AddInt(k)
		}
		for k := 6 * 65535; k < 6*65535+1000; k++ {
			rr2.AddInt(k)
		}
		for k := 7 * 65535; k < 7*65535+1000; k++ {
			rr2.AddInt(k)
		}
		for k := 10 * 65535; k < 10*65535+5000; k++ {
			rr2.AddInt(k)
		}
		correct := Xor(rr, rr2)
		rr.Xor(rr2)

		assert.True(t, correct.Equals(rr))
	})

	t.Run("xortest1", func(t *testing.T) {
		V1 := make(map[int]bool)
		V2 := make(map[int]bool)

		rr := NewBitmap()
		rr.SetCopyOnWrite(true)
		rr2 := NewBitmap()
		rr2.SetCopyOnWrite(true)
		// For the first 65536: rr2 has a bitmap container, and rr has
		// an array container.
		// We will check the union between a BitmapCintainer and an
		// arrayContainer
		for k := 0; k < 4000; k++ {
			rr2.AddInt(k)
			if k < 3500 {
				V1[k] = true
			}
		}
		for k := 3500; k < 4500; k++ {
			rr.AddInt(k)
		}
		for k := 4000; k < 65000; k++ {
			rr2.AddInt(k)
			if k >= 4500 {
				V1[k] = true
			}
		}

		for k := 65536; k < 65536+30000; k++ {
			rr.AddInt(k)
		}

		for k := 65536; k < 65536+50000; k++ {
			rr2.AddInt(k)
			if k >= 65536+30000 {
				V1[k] = true
			}
		}

		// In the 3rd node of each Roaring Bitmap, we have an
		// ArrayContainer. So, we will try the union between two
		// ArrayContainers.
		for k := 4 * 65535; k < 4*65535+1000; k++ {
			rr.AddInt(k)
			if k >= (4*65535 + 800) {
				V1[k] = true
			}
		}

		for k := 4 * 65535; k < 4*65535+800; k++ {
			rr2.AddInt(k)
		}

		for k := 6 * 65535; k < 6*65535+1000; k++ {
			rr.AddInt(k)
			V1[k] = true
		}

		for k := 7 * 65535; k < 7*65535+2000; k++ {
			rr2.AddInt(k)
			V1[k] = true
		}

		rrxor := Xor(rr, rr2)
		valide := true

		for _, i := range rrxor.ToArray() {
			_, found := V1[int(i)]
			if !found {
				valide = false
			}
			V2[int(i)] = true
		}
		for k := range V1 {
			_, found := V2[k]
			if !found {
				valide = false
			}
		}

		assert.True(t, valide)
	})
}

func TestXORtest4COW(t *testing.T) {
	rb := NewBitmap()
	rb.SetCopyOnWrite(true)
	rb2 := NewBitmap()
	rb2.SetCopyOnWrite(true)
	counter := 0

	for i := 0; i < 200000; i += 4 {
		rb2.AddInt(i)
		counter++
	}

	assert.EqualValues(t, counter, rb2.GetCardinality())

	for i := 200000; i < 400000; i += 14 {
		rb2.AddInt(i)
		counter++
	}

	assert.EqualValues(t, counter, rb2.GetCardinality())

	rb2card := rb2.GetCardinality()
	assert.EqualValues(t, counter, rb2card)

	// check or against an empty bitmap
	xorresult := Xor(rb, rb2)
	assert.EqualValues(t, counter, xorresult.GetCardinality())

	off := Or(rb2, rb)

	assert.EqualValues(t, counter, off.GetCardinality())
	assert.True(t, xorresult.Equals(off))

	assert.Equal(t, xorresult.GetCardinality(), rb2card)
	for i := 500000; i < 600000; i += 14 {
		rb.AddInt(i)
	}
	for i := 200000; i < 400000; i += 3 {
		rb2.AddInt(i)
	}
	// check or against an empty bitmap
	xorresult2 := Xor(rb, rb2)

	assert.Equal(t, xorresult.GetCardinality(), rb2card)
	assert.Equal(t, xorresult2.GetCardinality(), rb2.GetCardinality()+rb.GetCardinality())

	rb.Xor(rb2)
	assert.True(t, xorresult2.Equals(rb))
	//need to add the massives
}

func TestBigRandomCOW(t *testing.T) {
	t.Run("randomTest", func(t *testing.T) {
		rTestCOW(t, 15)
		rTestCOW(t, 100)
		rTestCOW(t, 512)
		rTestCOW(t, 1023)
		rTestCOW(t, 1025)
		rTestCOW(t, 4095)
		rTestCOW(t, 4096)
		rTestCOW(t, 4097)
		rTestCOW(t, 65536)
		rTestCOW(t, 65536*16)
	})
}

func rTestCOW(t *testing.T, N int) {
	for gap := 1; gap <= 65536; gap *= 2 {
		bs1 := bitset.New(0)
		rb1 := NewBitmap()
		rb1.SetCopyOnWrite(true)
		for x := 0; x <= N; x += gap {
			bs1.Set(uint(x))
			rb1.AddInt(x)
		}

		assert.EqualValues(t, rb1.GetCardinality(), bs1.Count())
		assert.True(t, equalsBitSet(bs1, rb1))

		for offset := 1; offset <= gap; offset *= 2 {
			bs2 := bitset.New(0)
			rb2 := NewBitmap()
			rb2.SetCopyOnWrite(true)
			for x := 0; x <= N; x += gap {
				bs2.Set(uint(x + offset))
				rb2.AddInt(x + offset)
			}

			assert.EqualValues(t, rb2.GetCardinality(), bs2.Count())
			assert.True(t, equalsBitSet(bs2, rb2))

			clonebs1 := bs1.Clone()
			clonebs1.InPlaceIntersection(bs2)
			if !equalsBitSet(clonebs1, And(rb1, rb2)) {
				v := rb1.Clone()
				v.And(rb2)
				assert.True(t, equalsBitSet(clonebs1, v))
			}

			// testing OR
			clonebs1 = bs1.Clone()
			clonebs1.InPlaceUnion(bs2)

			assert.True(t, equalsBitSet(clonebs1, Or(rb1, rb2)))

			// testing XOR
			clonebs1 = bs1.Clone()
			clonebs1.InPlaceSymmetricDifference(bs2)

			assert.True(t, equalsBitSet(clonebs1, Xor(rb1, rb2)))

			//testing NOTAND
			clonebs1 = bs1.Clone()
			clonebs1.InPlaceDifference(bs2)

			assert.True(t, equalsBitSet(clonebs1, AndNot(rb1, rb2)))
		}
	}
}

func TestFlipBigACOW(t *testing.T) {
	numCases := 1000
	bs := bitset.New(0)
	checkTime := 2.0
	rb1 := NewBitmap()
	rb1.SetCopyOnWrite(true)
	rb2 := NewBitmap()
	rb2.SetCopyOnWrite(true)

	for i := 0; i < numCases; i++ {
		start := rand.Intn(65536 * 20)
		end := rand.Intn(65536 * 20)
		if rand.Float64() < 0.1 {
			end = start + rand.Intn(100)
		}

		if (i & 1) == 0 {
			rb2 = FlipInt(rb1, start, end)
			// tweak the other, catch bad sharing
			rb1.FlipInt(rand.Intn(65536*20), rand.Intn(65536*20))
		} else {
			rb1 = FlipInt(rb2, start, end)
			rb2.FlipInt(rand.Intn(65536*20), rand.Intn(65536*20))
		}

		if start < end {
			FlipRange(start, end, bs) // throws exception
		}
		// otherwise
		// insert some more ANDs to keep things sparser
		if (rand.Float64() < 0.2) && (i&1) == 0 {
			mask := NewBitmap()
			mask.SetCopyOnWrite(true)
			mask1 := bitset.New(0)
			startM := rand.Intn(65536 * 20)
			endM := startM + 100000
			mask.FlipInt(startM, endM)
			FlipRange(startM, endM, mask1)
			mask.FlipInt(0, 65536*20+100000)
			FlipRange(0, 65536*20+100000, mask1)
			rb2.And(mask)
			bs.InPlaceIntersection(mask1)
		}

		if float64(i) > checkTime {
			var rb *Bitmap

			if (i & 1) == 0 {
				rb = rb2
			} else {
				rb = rb1
			}
			assert.True(t, equalsBitSet(bs, rb))
			checkTime *= 1.5
		}
	}
}

func TestDoubleAddCOW(t *testing.T) {
	t.Run("doubleadd ", func(t *testing.T) {
		rb := NewBitmap()
		rb.SetCopyOnWrite(true)
		rb.AddRange(uint64(65533), uint64(65536))
		rb.AddRange(uint64(65530), uint64(65536))
		rb2 := NewBitmap()
		rb2.SetCopyOnWrite(true)
		rb2.AddRange(uint64(65530), uint64(65536))

		assert.True(t, rb.Equals(rb2))

		rb2.RemoveRange(uint64(65530), uint64(65536))
		assert.EqualValues(t, 0, rb2.GetCardinality())
	})

	t.Run("doubleadd2 ", func(t *testing.T) {
		rb := NewBitmap()
		rb.SetCopyOnWrite(true)
		rb.AddRange(uint64(65533), uint64(65536*20))
		rb.AddRange(uint64(65530), uint64(65536*20))
		rb2 := NewBitmap()
		rb2.SetCopyOnWrite(true)
		rb2.AddRange(uint64(65530), uint64(65536*20))

		assert.True(t, rb.Equals(rb2))

		rb2.RemoveRange(uint64(65530), uint64(65536*20))
		assert.EqualValues(t, 0, rb2.GetCardinality())
	})

	t.Run("doubleadd3 ", func(t *testing.T) {
		rb := NewBitmap()
		rb.SetCopyOnWrite(true)
		rb.AddRange(uint64(65533), uint64(65536*20+10))
		rb.AddRange(uint64(65530), uint64(65536*20+10))

		rb2 := NewBitmap()
		rb2.SetCopyOnWrite(true)
		rb2.AddRange(uint64(65530), uint64(65536*20+10))
		assert.True(t, rb.Equals(rb2))
		rb2.RemoveRange(uint64(65530), uint64(65536*20+1))

		assert.EqualValues(t, 9, rb2.GetCardinality())
	})

	t.Run("doubleadd4 ", func(t *testing.T) {
		rb := NewBitmap()
		rb.SetCopyOnWrite(true)
		rb.AddRange(uint64(65533), uint64(65536*20))
		rb.RemoveRange(uint64(65533+5), uint64(65536*20))

		assert.EqualValues(t, 5, rb.GetCardinality())
	})

	t.Run("doubleadd5 ", func(t *testing.T) {
		rb := NewBitmap()
		rb.SetCopyOnWrite(true)
		rb.AddRange(uint64(65533), uint64(65536*20))
		rb.RemoveRange(uint64(65533+5), uint64(65536*20-5))

		assert.EqualValues(t, 10, rb.GetCardinality())
	})

	t.Run("doubleadd6 ", func(t *testing.T) {
		rb := NewBitmap()
		rb.SetCopyOnWrite(true)
		rb.AddRange(uint64(65533), uint64(65536*20-5))
		rb.RemoveRange(uint64(65533+5), uint64(65536*20-10))

		assert.EqualValues(t, 10, rb.GetCardinality())
	})

	t.Run("doubleadd7 ", func(t *testing.T) {
		rb := NewBitmap()
		rb.SetCopyOnWrite(true)
		rb.AddRange(uint64(65533), uint64(65536*20+1))
		rb.RemoveRange(uint64(65533+1), uint64(65536*20))

		assert.EqualValues(t, 2, rb.GetCardinality())
	})

	t.Run("AndNotBug01 ", func(t *testing.T) {
		rb1 := NewBitmap()
		rb1.SetCopyOnWrite(true)
		rb1.AddRange(uint64(0), uint64(60000))
		rb2 := NewBitmap()
		rb2.SetCopyOnWrite(true)
		rb2.AddRange(uint64(60000-10), uint64(60000+10))
		rb2.AndNot(rb1)
		rb3 := NewBitmap()
		rb3.SetCopyOnWrite(true)
		rb3.AddRange(uint64(60000), uint64(60000+10))

		assert.True(t, rb2.Equals(rb3))
	})
}

func TestAndNotCOW(t *testing.T) {
	rr := NewBitmap()
	rr.SetCopyOnWrite(true)
	for k := 4000; k < 4256; k++ {
		rr.AddInt(k)
	}
	for k := 65536; k < 65536+4000; k++ {
		rr.AddInt(k)
	}
	for k := 3 * 65536; k < 3*65536+9000; k++ {
		rr.AddInt(k)
	}
	for k := 4 * 65535; k < 4*65535+7000; k++ {
		rr.AddInt(k)
	}
	for k := 6 * 65535; k < 6*65535+10000; k++ {
		rr.AddInt(k)
	}
	for k := 8 * 65535; k < 8*65535+1000; k++ {
		rr.AddInt(k)
	}
	for k := 9 * 65535; k < 9*65535+30000; k++ {
		rr.AddInt(k)
	}

	rr2 := NewBitmap()
	rr2.SetCopyOnWrite(true)
	for k := 4000; k < 4256; k++ {
		rr2.AddInt(k)
	}
	for k := 65536; k < 65536+4000; k++ {
		rr2.AddInt(k)
	}
	for k := 3*65536 + 2000; k < 3*65536+6000; k++ {
		rr2.AddInt(k)
	}
	for k := 6 * 65535; k < 6*65535+1000; k++ {
		rr2.AddInt(k)
	}
	for k := 7 * 65535; k < 7*65535+1000; k++ {
		rr2.AddInt(k)
	}
	for k := 10 * 65535; k < 10*65535+5000; k++ {
		rr2.AddInt(k)
	}
	correct := AndNot(rr, rr2)
	rr.AndNot(rr2)

	assert.True(t, correct.Equals(rr))
}

func TestFlipVerySmallCOW(t *testing.T) {
	rb := NewBitmap()
	rb.SetCopyOnWrite(true)
	rb.Flip(uint64(0), uint64(10)) // got [0,9], card is 10
	rb.Flip(uint64(0), uint64(1))  // give back the number 0, card goes to 9
	rbcard := rb.GetCardinality()

	assert.EqualValues(t, 9, rbcard)
}

func TestCloneCOWContainers(t *testing.T) {
	src := roaring.BitmapOf(1, 7, 65535) // array container
	for i := uint32(0); i < 10000; i += 2 {
		src.Add(1<<16 | i) // bitmap container
	}
	src.AddRange(2<<16, 2<<16+1000) // run container
	src.RunOptimize()

	for _, route := range []string{"FromUnsafeBytes", "FromBuffer32", "FromUnsafeBytes32"} {
		t.Run(route+"/shared=false", func(t *testing.T) {
			want := Roaring32AsRoaring64(src.Clone())
			var rb *Bitmap
			var data []byte
			var err error
			if route == "FromUnsafeBytes" {
				want.Or(roaring32AsRoaring64(src.Clone(), 1))
				want.Or(roaring32AsRoaring64(src.Clone(), maxUint32))
				data, err = want.ToBytes()
				require.NoError(t, err)
				rb = New()
				_, err = rb.FromUnsafeBytes(data)
			} else {
				data, err = src.ToBytes()
				require.NoError(t, err)
				inner := roaring.New()
				if route == "FromBuffer32" {
					_, err = inner.FromBuffer(data)
				} else {
					_, err = inner.FromUnsafeBytes(data)
				}
				rb = Roaring32AsRoaring64(inner)
			}
			require.NoError(t, err)
			require.NoError(t, rb.Validate())
			original := append([]byte(nil), data...)

			// A new inner chunk does not detach the untouched chunks.
			rb.Add(3<<16 | 1)
			want.Add(3<<16 | 1)
			sibling := rb.Clone()
			sibling.CloneCopyOnWriteContainers()
			rb.CloneCopyOnWriteContainers()
			require.Equal(t, original, data, "detaching or modifying a bitmap changed its backing buffer")

			for i := range data {
				data[i] = 0xff
			}
			require.NoError(t, rb.Validate())
			require.True(t, rb.Equals(want), "detached bitmap changed after overwriting its backing buffer")
			require.NoError(t, sibling.Validate())
			require.True(t, sibling.Equals(want), "detached sibling changed after overwriting its backing buffer")
			require.False(t, rb.GetCopyOnWrite())
			rb.Remove(7)
			require.True(t, sibling.Contains(7), "detaching a bitmap broke copy-on-write isolation")
		})
	}
}

// TestOrCOWSharedContainer verifies that in-place Or on a CoW-cloned bitmap
// does not mutate containers shared with the clone source.
func TestOrCOWSharedContainer(t *testing.T) {
	rb1 := NewBitmap()
	rb1.SetCopyOnWrite(true)
	// Populate a single high-key container with values in [0, 1000).
	for i := uint64(0); i < 1000; i++ {
		rb1.Add(i)
	}

	// Clone: rb2 shares rb1's container, with needCopyOnWrite set on both sides.
	rb2 := rb1.Clone()

	// x has values in the same high-key container that are not already in rb1/rb2.
	x := NewBitmap()
	for i := uint64(1000); i < 2000; i++ {
		x.Add(i)
	}

	// In-place Or into rb1. Must NOT mutate the container shared with rb2.
	rb1.Or(x)

	assert.EqualValues(t, 2000, rb1.GetCardinality())
	assert.EqualValues(t, 1000, rb2.GetCardinality(),
		"rb2 was corrupted: Or on rb1 mutated a CoW-shared container")
	assert.False(t, rb2.Contains(1500),
		"rb2 was corrupted: contains a value that was only added to rb1")
}

// Clear resets the bitmap to a new one, so copy-on-write is turned off.
func TestClearResetsCopyOnWrite64(t *testing.T) {
	rb := BitmapOf(1, 2, 3, 1<<40)
	rb.SetCopyOnWrite(true)
	rb.Clear()
	assert.False(t, rb.GetCopyOnWrite())
	rb.Add(4)
	assert.NoError(t, rb.Validate())

	for _, op := range []func(*Bitmap){
		func(b *Bitmap) { b.Xor(b) },
		func(b *Bitmap) { b.AndNot(b) },
	} {
		b := BitmapOf(1, 2, 3, 1<<40)
		b.SetCopyOnWrite(true)
		op(b)
		assert.True(t, b.IsEmpty())
		assert.True(t, b.GetCopyOnWrite())
	}
}

// Separate copy-on-write clones may be used from different goroutines. The 32-bit
// bitmaps that they share must then not be modified, not even their copy-on-write
// flags. Run with -race to check it.
func TestClonesOfWrappedCOWBitmapAreIndependent(t *testing.T) {
	newWrapped := func() *Bitmap {
		b := roaring.NewBitmap()
		b.SetCopyOnWrite(true)
		b.AddRange(0, 1000)
		b.AddRange(1<<20, 1<<20+100000)
		rb := Roaring32AsRoaring64(b)
		rb.SetCopyOnWrite(true)
		return rb
	}
	newReceiver := func(cow bool, keys ...uint64) *Bitmap {
		rb := NewBitmap()
		for _, key := range keys {
			b := roaring.BitmapOf(5)
			b.SetCopyOnWrite(cow)
			rb.highlowcontainer.appendContainer(uint32(key), b, false)
		}
		rb.SetCopyOnWrite(cow)
		return rb
	}
	for _, test := range []struct {
		name string
		op   func(rb *Bitmap)
	}{
		{"Add", func(rb *Bitmap) { rb.Add(5000) }},
		{"Remove", func(rb *Bitmap) { rb.Remove(5) }},
		{"AddRange", func(rb *Bitmap) { rb.AddRange(500, 2000) }},
		{"Or", func(rb *Bitmap) { rb.Or(BitmapOf(5000)) }},
		{"And", func(rb *Bitmap) { rb.And(BitmapOf(5, 5000)) }},
		{"AndNot", func(rb *Bitmap) { rb.AndNot(BitmapOf(5, 5000)) }},
		{"Xor", func(rb *Bitmap) { rb.Xor(BitmapOf(5, 5000)) }},
		{"Clone", func(rb *Bitmap) { rb.Clone().Add(5000) }},
		{"CloneWithoutCOW", func(rb *Bitmap) { rb.SetCopyOnWrite(false); rb.Clone().Add(5000) }},
		{"CloneCopyOnWriteContainers", func(rb *Bitmap) { rb.CloneCopyOnWriteContainers(); rb.Add(5000) }},
		{"SourceOfOr", func(rb *Bitmap) { newReceiver(true, 0).Or(rb) }},
		{"SourceOfOrInsert", func(rb *Bitmap) { newReceiver(true, 1).Or(rb) }},
		{"SourceOfOrAppend", func(rb *Bitmap) { newReceiver(true).Or(rb) }},
		{"SourceOfOrAppendWithoutCOW", func(rb *Bitmap) { newReceiver(false).Or(rb) }},
		{"SourceOfOrMerge", func(rb *Bitmap) {
			x := newReceiver(true, 0, 2)
			y := rb.Clone()
			y.highlowcontainer.insertNewKeyValueAt(0, 0, roaring.BitmapOf(1))
			y.highlowcontainer.keys[1] = 1
			x.Or(y)
			x = newReceiver(true, 1, 2)
			x.Or(y)
		}},
		{"SourceOfXorAppend", func(rb *Bitmap) { newReceiver(true).Xor(rb) }},
		{"SourceOfXorInsert", func(rb *Bitmap) { newReceiver(true, 1).Xor(rb) }},
		{"SourceOfUnion", func(rb *Bitmap) { Or(rb, BitmapOf(1<<40)) }},
		{"SourceOfParOr", func(rb *Bitmap) { ParOr(2, rb, BitmapOf(1<<40), newReceiver(true, 0)) }},
		{"SourceOfParOrSingleKey", func(rb *Bitmap) { ParOr(2, rb, NewBitmap()) }},
		{"SourceOfFastOr", func(rb *Bitmap) { FastOr(newReceiver(true, 0), rb) }},
		{"Flip", func(rb *Bitmap) { rb.Flip(0, 10) }},
		{"RunOptimize", func(rb *Bitmap) { rb.RunOptimize(); rb.Add(5000) }},
	} {
		t.Run(test.name, func(t *testing.T) {
			rb := newWrapped()
			want := newWrapped()
			clones := []*Bitmap{rb.Clone(), rb.Clone(), rb.Clone(), rb.Clone()}
			var wg sync.WaitGroup
			for _, clone := range clones {
				wg.Add(1)
				go func(clone *Bitmap) {
					defer wg.Done()
					test.op(clone)
				}(clone)
			}
			wg.Wait()
			require.True(t, rb.Equals(want))
			for _, clone := range clones {
				require.NoError(t, clone.Validate())
				require.True(t, clone.Equals(clones[0]))
			}
		})
	}
}

// If a 32-bit bitmap also uses copy-on-write, a write to a clone copies only the
// container that it modifies.
func TestCloneOfWrappedCOWBitmapCopiesLazily(t *testing.T) {
	const containers = 64
	b := roaring.NewBitmap()
	for i := uint32(0); i < containers*8192; i++ {
		b.Add(8*i + i%7)
	}
	b.SetCopyOnWrite(true)
	rb := Roaring32AsRoaring64(b)
	rb.SetCopyOnWrite(true)
	want := rb.GetCardinality()

	// A full copy needs at least one allocation per container.
	assert.Less(t, testing.AllocsPerRun(10, func() { rb.Clone().Add(7) }), float64(containers))
	source := rb.Clone()
	assert.Less(t, testing.AllocsPerRun(10, func() {
		x := roaring.BitmapOf(7)
		x.SetCopyOnWrite(true)
		Roaring32AsRoaring64(x).Or(source)
	}), float64(containers))
	// The number of allocations does not depend on the number of containers.
	assert.LessOrEqual(t, testing.AllocsPerRun(10, func() { rb.Clone().Add(7) }), 15.0)
	assert.Equal(t, want, rb.GetCardinality())
	assert.False(t, rb.Contains(7))
}

// RunOptimize on a copy-on-write clone must not modify the 32-bit bitmaps that it
// shares with other clones, which may be in use in other goroutines. Run with -race.
func TestRunOptimizeOfCOWClones(t *testing.T) {
	for _, innerCOW := range []bool{false, true} {
		t.Run(fmt.Sprintf("innerCOW=%v", innerCOW), func(t *testing.T) {
			newSource := func() *Bitmap {
				rb := NewBitmap()
				for key := uint64(0); key < 3; key++ {
					b := roaring.NewBitmap()
					b.SetCopyOnWrite(innerCOW)
					for v := uint32(0); v < 65536; v += 2 { // a bitmap container that stays as it is
						b.Add(v)
					}
					for v := uint32(1 << 16); v < 1<<16+60000; v++ { // becomes a run container
						b.Add(v)
					}
					for v := uint32(2 << 16); v < 2<<16+5000; v += 5 { // an array container that stays as it is
						b.Add(v)
					}
					rb.highlowcontainer.appendContainer(uint32(key), b, false)
				}
				rb.SetCopyOnWrite(true)
				return rb
			}
			source := newSource()
			want := newSource()
			require.False(t, source.HasRunCompression())
			clones := []*Bitmap{source.Clone(), source.Clone(), source.Clone(), source.Clone()}
			var wg sync.WaitGroup
			for i, clone := range clones {
				wg.Add(1)
				go func(i int, clone *Bitmap) {
					defer wg.Done()
					if i%2 == 0 {
						clone.RunOptimize()
					}
					// A write to each container, including those that did not change.
					for key := uint64(0); key < 3; key++ {
						for _, low := range []uint64{1, 1<<16 + 60001, 2<<16 + 1} {
							clone.Add(key<<32 | low)
						}
					}
				}(i, clone)
			}
			wg.Wait()

			require.NoError(t, source.Validate())
			require.True(t, source.Equals(want))
			require.False(t, source.HasRunCompression())
			for i, clone := range clones {
				require.NoError(t, clone.Validate())
				require.Equal(t, want.GetCardinality()+9, clone.GetCardinality())
				require.True(t, clone.Equals(clones[0]))
				require.Equal(t, i%2 == 0, clone.HasRunCompression())
			}

			// The result is the same as without copy-on-write.
			clone := source.Clone()
			clone.RunOptimize()
			want.RunOptimize()
			got, err := clone.ToBytes()
			require.NoError(t, err)
			expected, err := want.ToBytes()
			require.NoError(t, err)
			require.Equal(t, expected, got)

			// If there is nothing to optimize, the containers remain shared.
			again := clone.Clone()
			assert.Zero(t, testing.AllocsPerRun(10, again.RunOptimize))
			for i := range again.highlowcontainer.containers {
				require.Same(t, clone.highlowcontainer.containers[i], again.highlowcontainer.containers[i])
				require.True(t, again.highlowcontainer.needCopyOnWrite[i])
			}
		})
	}
}

// The caller can modify the 32-bit bitmap given to Roaring32AsRoaring64. The optimized
// copy must not depend on it.
func TestRunOptimizeOfCOWCloneOfBorrowedBitmap(t *testing.T) {
	b := roaring.NewBitmap()
	for v := uint32(0); v < 65536; v += 2 { // a bitmap container that stays as it is
		b.Add(v)
	}
	for v := uint32(1 << 16); v < 1<<16+60000; v++ { // becomes a run container
		b.Add(v)
	}
	rb := Roaring32AsRoaring64(b)
	const containers = 64
	for c := uint64(0); c < containers; c++ { // bitmap containers that stay as they are
		for v := uint64(0); v < 65536; v += 2 {
			rb.Add(1<<32 | c<<16 | v)
		}
	}
	for v := uint64(0); v < 60000; v++ { // becomes a run container
		rb.Add(1<<32 | containers<<16 | v)
	}
	rb.SetCopyOnWrite(true)
	clone := rb.Clone()
	want := rb.GetCardinality()
	// Only the 32-bit bitmap with key 0 is borrowed: the containers of the other one
	// are shared if they do not change.
	assert.Less(t, testing.AllocsPerRun(5, func() { rb.Clone().RunOptimize() }), float64(containers))
	clone.RunOptimize()
	require.True(t, clone.HasRunCompression())
	require.False(t, b.HasRunCompression())
	b.Add(1)
	b.Add(1<<16 + 60001)
	require.Equal(t, want, clone.GetCardinality())
	clone.Add(3)
	require.False(t, b.Contains(3))
	require.NoError(t, clone.Validate())
}

// Once a write has replaced the borrowed bitmap with a copy, the clones of the result
// share the containers that RunOptimize does not change.
func TestRunOptimizeAfterCopyOfBorrowedBitmap(t *testing.T) {
	const containers = 64
	for name, detach := range map[string]func(rb *Bitmap){
		"Add":                        func(rb *Bitmap) { rb.Add(1) },
		"CloneCopyOnWriteContainers": func(rb *Bitmap) { rb.CloneCopyOnWriteContainers() },
		"RunOptimize":                func(rb *Bitmap) { rb.RunOptimize() },
	} {
		t.Run(name, func(t *testing.T) {
			b := roaring.NewBitmap()
			for v := uint32(0); v < containers<<16; v += 2 { // bitmap containers that stay as they are
				b.Add(v)
			}
			for v := uint32(containers << 16); v < containers<<16+60000; v++ { // becomes a run container
				b.Add(v)
			}
			rb := Roaring32AsRoaring64(b)
			rb.SetCopyOnWrite(true)
			clone := rb.Clone()
			detach(clone)
			clone.AddRange((containers+1)<<16, (containers+1)<<16+10)
			for v := uint64(0); v < 5000; v++ { // becomes a run container
				clone.Add((containers+2)<<16 | v)
			}
			want := clone.GetCardinality()
			assert.Less(t, testing.AllocsPerRun(5, func() { clone.Clone().RunOptimize() }), float64(containers))

			// rb still holds b, so its clones do not share the containers of b.
			other := rb.Clone()
			other.RunOptimize()
			cardinality := rb.GetCardinality()
			b.Add(3)
			b.Add(containers<<16 + 60001)
			require.Equal(t, cardinality, other.GetCardinality())
			require.Equal(t, want, clone.GetCardinality())
			require.NoError(t, clone.Validate())
			require.NoError(t, other.Validate())
		})
	}
}

// Once a wrapper has been emptied, it no longer holds the borrowed bitmap: the clones of
// what it holds next share the containers that RunOptimize does not change.
func TestRunOptimizeAfterEmptyingBorrowedBitmap(t *testing.T) {
	const containers = 64
	source := NewBitmap()
	for v := uint64(0); v < containers<<16; v += 2 { // bitmap containers that stay as they are
		source.Add(v)
	}
	for v := uint64(containers << 16); v < containers<<16+5000; v++ { // becomes a run container
		source.Add(v)
	}
	serialized, err := source.ToBytes()
	require.NoError(t, err)
	for name, refill := range map[string]func(rb *Bitmap) error{
		"Clear": func(rb *Bitmap) error {
			rb.Clear()
			rb.Or(source)
			return nil
		},
		"And": func(rb *Bitmap) error {
			rb.And(NewBitmap())
			rb.Or(source)
			return nil
		},
		"ReadFrom": func(rb *Bitmap) error {
			_, err := rb.ReadFrom(bytes.NewReader(serialized))
			return err
		},
		"UnmarshalBinary": func(rb *Bitmap) error { return rb.UnmarshalBinary(serialized) },
	} {
		t.Run(name, func(t *testing.T) {
			b := roaring.BitmapOf(1, 2, 3)
			rb := Roaring32AsRoaring64(b)
			require.NoError(t, refill(rb))
			rb.SetCopyOnWrite(true)
			assert.Less(t, testing.AllocsPerRun(5, func() { rb.Clone().RunOptimize() }), float64(containers))
			clone := rb.Clone()
			clone.RunOptimize()
			clone.Add(1)
			require.True(t, rb.Equals(source))
			require.Equal(t, source.GetCardinality()+1, clone.GetCardinality())
			require.NoError(t, clone.Validate())
			require.True(t, b.Equals(roaring.BitmapOf(1, 2, 3)))
		})
	}
}
