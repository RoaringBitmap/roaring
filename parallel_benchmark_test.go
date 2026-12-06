package roaring

import (
	"math/rand"
	"testing"
)

func BenchmarkIntersectionLargeParallel(b *testing.B) {
	b.StopTimer()

	initsize := 650000
	r := rand.New(rand.NewSource(0))

	s1 := NewBitmap()
	sz := 150 * 1000 * 1000
	for i := 0; i < initsize; i++ {
		s1.Add(uint32(r.Int31n(int32(sz))))
	}

	s2 := NewBitmap()
	sz = 100 * 1000 * 1000
	for i := 0; i < initsize; i++ {
		s2.Add(uint32(r.Int31n(int32(sz))))
	}

	b.StartTimer()
	card := uint64(0)
	for j := 0; j < b.N; j++ {
		s3 := ParAnd(0, s1, s2)
		card = card + s3.GetCardinality()
	}
}

func BenchmarkIntersectionLargeRoaring(b *testing.B) {
	b.StopTimer()
	initsize := 650000
	r := rand.New(rand.NewSource(0))

	s1 := NewBitmap()
	sz := 150 * 1000 * 1000
	for i := 0; i < initsize; i++ {
		s1.Add(uint32(r.Int31n(int32(sz))))
	}

	s2 := NewBitmap()
	sz = 100 * 1000 * 1000
	for i := 0; i < initsize; i++ {
		s2.Add(uint32(r.Int31n(int32(sz))))
	}

	b.StartTimer()
	card := uint64(0)
	for j := 0; j < b.N; j++ {
		s3 := And(s1, s2)
		card = card + s3.GetCardinality()
	}
}

// disjointDenseBitmaps returns count bitmaps that share no key, each holding
// containersPerBitmap dense bitmap containers. The keys of the inputs are
// interleaved, so every chunk of the union holds containers from every input
// and none of them can be merged.
func disjointDenseBitmaps(count, containersPerBitmap int) []*Bitmap {
	const valuesPerContainer = 8192 // above arrayDefaultMaxSize: a bitmap container
	values := make([]uint32, valuesPerContainer)
	bitmaps := make([]*Bitmap, count)
	for i := range bitmaps {
		bm := NewBitmap()
		for c := 0; c < containersPerBitmap; c++ {
			key := uint32(c*count + i)
			for j := range values {
				values[j] = key<<16 | uint32(j)
			}
			bm.AddMany(values)
		}
		bitmaps[i] = bm
	}
	return bitmaps
}

func BenchmarkParOrDisjointContainers(b *testing.B) {
	bitmaps := disjointDenseBitmaps(8, 512)
	b.ResetTimer()
	card := uint64(0)
	for i := 0; i < b.N; i++ {
		card += ParOr(0, bitmaps...).GetCardinality()
	}
}

func BenchmarkParHeapOrDisjointContainers(b *testing.B) {
	bitmaps := disjointDenseBitmaps(8, 512)
	b.ResetTimer()
	card := uint64(0)
	for i := 0; i < b.N; i++ {
		card += ParHeapOr(0, bitmaps...).GetCardinality()
	}
}

func BenchmarkFastOrDisjointContainers(b *testing.B) {
	bitmaps := disjointDenseBitmaps(8, 512)
	b.ResetTimer()
	card := uint64(0)
	for i := 0; i < b.N; i++ {
		card += FastOr(bitmaps...).GetCardinality()
	}
}
