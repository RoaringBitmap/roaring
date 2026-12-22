package roaring64

import (
	"slices"
	"testing"
)

func BenchmarkAddManyContainerGroups(b *testing.B) {
	const count = 1024
	for _, tc := range []struct {
		name      string
		groupSize int
	}{
		{"singletons", 1}, {"small-groups", 16}, {"one-container", count},
	} {
		b.Run(tc.name, func(b *testing.B) {
			values := make([]uint64, count)
			for i := range values {
				values[i] = uint64(i/tc.groupSize)<<32 | uint64(i%tc.groupSize)
			}
			bitmap := BitmapOf(values...)
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				bitmap.AddMany(values)
			}
		})
	}
}

func TestAddManyMixedContainerGroups(t *testing.T) {
	var values []uint64
	for _, group := range []struct {
		high uint64
		size int
	}{
		{5, 3}, {2, 100}, {5, 2}, {1, 128}, {0, 1},
	} {
		for i := 0; i < group.size; i++ {
			values = append(values, group.high<<32|uint64(i))
		}
	}
	original := slices.Clone(values)
	want := NewBitmap()
	for _, value := range values {
		want.Add(value)
	}
	got := NewBitmap()
	got.AddMany(values)
	if !got.Equals(want) {
		t.Fatalf("AddMany = %v; want %v", got, want)
	}
	if !slices.Equal(values, original) {
		t.Fatal("AddMany modified its input")
	}
}
