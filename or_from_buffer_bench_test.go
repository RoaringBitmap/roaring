package roaring

import (
	"bytes"
	"math/rand"
	"testing"
)

func makeDense10kSerialized(n int) [][]byte {
	rng := rand.New(rand.NewSource(1001))
	out := make([][]byte, n)
	for i := 0; i < n; i++ {
		rb := New()
		nRuns := 4 + rng.Intn(12)
		for r := 0; r < nRuns; r++ {
			start := uint64(rng.Intn(9500))
			rb.AddRange(start, start+uint64(20+rng.Intn(300)))
		}
		for k := 0; k < 50; k++ {
			rb.Add(uint32(rng.Intn(10000)))
		}
		rb.RunOptimize()
		b, err := rb.ToBytes()
		if err != nil {
			panic(err)
		}
		out[i] = b
	}
	return out
}

func makeSparse50MSerialized(n int) [][]byte {
	rng := rand.New(rand.NewSource(2002))
	out := make([][]byte, n)
	for i := 0; i < n; i++ {
		rb := New()
		cnt := 16 + rng.Intn(48)
		for k := 0; k < cnt; k++ {
			rb.Add(uint32(rng.Intn(50_000_000)))
		}
		b, err := rb.ToBytes()
		if err != nil {
			panic(err)
		}
		out[i] = b
	}
	return out
}

func makeMixedContainersSerialized(n int) [][]byte {
	rng := rand.New(rand.NewSource(3003))
	out := make([][]byte, n)
	for i := 0; i < n; i++ {
		rb := New()
		for k := 0; k < 100; k++ {
			rb.Add(uint32(rng.Intn(maxCapacity)))
		}
		for k := 0; k < 5000; k++ {
			rb.Add((1 << 16) + uint32(rng.Intn(maxCapacity)))
		}
		start := uint64(rng.Intn(50000))
		rb.AddRange((2<<16)+start, (2<<16)+start+2000)
		rb.RunOptimize()
		b, err := rb.ToBytes()
		if err != nil {
			panic(err)
		}
		out[i] = b
	}
	return out
}

func runOrBenchSuite(b *testing.B, serialized [][]byte) {
	b.Run("impl=ReadFrom+Or", func(b *testing.B) {
		b.ReportAllocs()
		var sink uint64
		var r bytes.Reader
		for i := 0; i < b.N; i++ {
			acc := New()
			var tmp Bitmap
			for _, raw := range serialized {
				r.Reset(raw)
				if _, err := tmp.ReadFrom(&r); err != nil {
					b.Fatal(err)
				}
				acc.Or(&tmp)
			}
			sink = acc.GetCardinality()
		}
		_ = sink
	})

	b.Run("impl=FromBuffer+Or", func(b *testing.B) {
		b.ReportAllocs()
		var sink uint64
		for i := 0; i < b.N; i++ {
			acc := New()
			var tmp Bitmap
			for _, raw := range serialized {
				if _, err := tmp.FromBuffer(raw); err != nil {
					b.Fatal(err)
				}
				acc.Or(&tmp)
			}
			acc.CloneCopyOnWriteContainers()
			sink = acc.GetCardinality()
		}
		_ = sink
	})

	b.Run("impl=FromBuffer+Validate+Or", func(b *testing.B) {
		b.ReportAllocs()
		var sink uint64
		for i := 0; i < b.N; i++ {
			acc := New()
			var tmp Bitmap
			for _, raw := range serialized {
				if _, err := tmp.FromBuffer(raw); err != nil {
					b.Fatal(err)
				}
				if err := tmp.Validate(); err != nil {
					b.Fatal(err)
				}
				acc.Or(&tmp)
			}
			acc.CloneCopyOnWriteContainers()
			sink = acc.GetCardinality()
		}
		_ = sink
	})

	b.Run("impl=OrFromBuffer", func(b *testing.B) {
		b.ReportAllocs()
		var sink uint64
		for i := 0; i < b.N; i++ {
			acc := New()
			for _, raw := range serialized {
				if _, err := acc.OrFromBuffer(raw); err != nil {
					b.Fatal(err)
				}
			}
			sink = acc.GetCardinality()
		}
		_ = sink
	})
}

func BenchmarkOrFromBuffer_Dense10k(b *testing.B) {
	runOrBenchSuite(b, makeDense10kSerialized(1800))
}

func BenchmarkOrFromBuffer_Sparse50M(b *testing.B) {
	runOrBenchSuite(b, makeSparse50MSerialized(1800))
}

func BenchmarkOrFromBuffer_MixedContainers(b *testing.B) {
	runOrBenchSuite(b, makeMixedContainersSerialized(500))
}

// Large arrays, where checking the order of the values matters the most.
func BenchmarkOrFromBuffer_LargeArrays(b *testing.B) {
	rng := rand.New(rand.NewSource(4004))
	out := make([][]byte, 50)
	for i := range out {
		rb := New()
		for k := 0; k < 100_000; k++ {
			rb.Add(uint32(rng.Intn(50 * maxCapacity)))
		}
		var err error
		if out[i], err = rb.ToBytes(); err != nil {
			b.Fatal(err)
		}
	}
	runOrBenchSuite(b, out)
}
