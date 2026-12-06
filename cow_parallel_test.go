package roaring

// Copy-on-write and zero-copy aliasing of the parallel and heap aggregations.

import (
	"bytes"
	"fmt"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
)

// cowInputKind builds an independent bitmap holding src's values through one of
// the entry points that may share containers with the caller or another bitmap.
type cowInputKind struct {
	name string
	// readOnly marks a bitmap the library documents as immutable: the test must
	// not write to it.
	readOnly bool
	build    func(t *testing.T, src *Bitmap) (*Bitmap, func(*testing.T))
}

func cowInputKinds() []cowInputKind {
	byteBacked := func(t *testing.T, src *Bitmap) (*Bitmap, func(*testing.T)) {
		buf, err := src.ToBytes()
		require.NoError(t, err)
		orig := bytes.Clone(buf)
		rb := New()
		_, err = rb.FromBuffer(buf)
		require.NoError(t, err)
		return rb, func(t *testing.T) {
			require.True(t, bytes.Equal(orig, buf), "backing buffer modified")
		}
	}
	unsafeBytes := func(t *testing.T, src *Bitmap) (*Bitmap, func(*testing.T)) {
		buf, err := src.ToBytes()
		require.NoError(t, err)
		orig := bytes.Clone(buf)
		rb := New()
		_, err = rb.FromUnsafeBytes(buf)
		require.NoError(t, err)
		return rb, func(t *testing.T) {
			require.True(t, bytes.Equal(orig, buf), "backing buffer modified")
		}
	}
	clone := func(t *testing.T, src *Bitmap) (*Bitmap, func(*testing.T)) {
		return src.Clone(), nil
	}
	cow := func(t *testing.T, src *Bitmap) (*Bitmap, func(*testing.T)) {
		base := src.Clone()
		base.SetCopyOnWrite(true)
		return base.Clone(), nil
	}
	return []cowInputKind{
		{"Plain", false, clone},
		{"FromBuffer", false, byteBacked},
		{"FromUnsafeBytes", false, unsafeBytes},
		{"COWClone", false, cow},
	}
}

// fullRunInputs puts a full 65,536-value run container in the first input and
// gives the third and later inputs the same key, so their union merges the run
// container again. The high key gives the chunk room for two keys.
func fullRunInputs(n int) []*Bitmap {
	inputs := make([]*Bitmap, n)
	for i := range inputs {
		inputs[i] = New()
	}
	inputs[0].AddRange(0, 1<<16)
	inputs[0].Add(4 << 16)
	inputs[0].Add(4<<16 + 1)
	if n > 1 {
		inputs[1].Add(1 << 16)
		inputs[1].Add(1<<16 + 1)
	}
	for i := 2; i < n; i++ {
		inputs[i].Add(uint32(9 + 2*(i-2)))
		inputs[i].Add(uint32(10 + 2*(i-2)))
	}
	for _, b := range inputs {
		b.RunOptimize()
	}
	return inputs
}

// interiorKeyInputs gives the third and later inputs a key below one the first
// two inputs already merged, so the in-place union inserts it inside the
// receiver's key list. The high key widens the key range so a run with several
// workers still merges more than one key per chunk.
func interiorKeyInputs(n int) []*Bitmap {
	inputs := make([]*Bitmap, n)
	for i := range inputs {
		inputs[i] = New()
	}
	inputs[0].Add(1 << 16)
	inputs[0].Add(1<<16 + 1)
	inputs[0].Add(8 << 16)
	inputs[0].Add(8<<16 + 1)
	if n > 1 {
		inputs[1].Add(1<<16 + 2)
		inputs[1].Add(1<<16 + 3)
	}
	for i := 2; i < n; i++ {
		key := uint32(0)
		if i > 2 {
			key = 2 << 16 // a later chunk, so the inserted container is not merged away
		}
		inputs[i].Add(key + uint32(9+2*(i-2)))
		inputs[i].Add(key + uint32(10+2*(i-2)))
	}
	return inputs
}

type aggregation struct {
	name    string
	run     func(...*Bitmap) *Bitmap
	combine func(a, b *Bitmap) *Bitmap
}

func aggregations() []aggregation {
	return []aggregation{
		{"ParOr", func(bms ...*Bitmap) *Bitmap { return ParOr(1, bms...) }, Or},
		{"ParOrTwoWorkers", func(bms ...*Bitmap) *Bitmap { return ParOr(2, bms...) }, Or},
		{"ParHeapOr", func(bms ...*Bitmap) *Bitmap { return ParHeapOr(1, bms...) }, Or},
		{"ParHeapOrTwoWorkers", func(bms ...*Bitmap) *Bitmap { return ParHeapOr(2, bms...) }, Or},
		{"HeapOr", HeapOr, Or},
		{"HeapXor", HeapXor, Xor},
	}
}

func TestAggregationsDoNotShareCopyOnWriteContainers(t *testing.T) {
	testAggregationIsolation(t, cowInputKinds())
}

// testAggregationIsolation checks every aggregation and input layout against the
// given input kinds.
func testAggregationIsolation(t *testing.T, kinds []cowInputKind) {
	layouts := []struct {
		name  string
		build func(int) []*Bitmap
	}{
		{"FullRun", fullRunInputs},
		{"InteriorKey", interiorKeyInputs},
	}
	for _, agg := range aggregations() {
		for _, layout := range layouts {
			for n := 1; n <= 4; n++ {
				for _, kind := range kinds {
					t.Run(fmt.Sprintf("%s/%s/%d/%s", agg.name, layout.name, n, kind.name), func(t *testing.T) {
						checkAggregationIsolation(t, agg, layout.build(n), kind)
					})
				}
			}
		}
	}
}

func checkAggregationIsolation(t *testing.T, agg aggregation, templates []*Bitmap, kind cowInputKind) {
	t.Helper()
	inputs := make([]*Bitmap, len(templates))
	intact := make([]func(*testing.T), len(templates))
	for i, tmpl := range templates {
		inputs[i], intact[i] = kind.build(t, tmpl)
	}
	inputValues := make([][]uint32, len(inputs))
	keyValues := make([][]uint32, len(inputs))
	for i := range inputs {
		inputValues[i] = inputs[i].ToArray()
		keyValues[i] = onePerKey(inputValues[i])
	}
	expected := templates[0].Clone()
	for _, tmpl := range templates[1:] {
		expected = agg.combine(expected, tmpl)
	}

	// Mutating the result must not change an input.
	mutateResult := func(res *Bitmap) {
		require.True(t, res.Equals(expected), "wrong result")
		require.NoError(t, res.Validate())
		want := templates[0].Clone()
		for _, tmpl := range templates[1:] {
			want = agg.combine(want, tmpl)
		}
		for i := range inputs {
			for _, v := range keyValues[i] {
				res.Remove(v)
				want.Remove(v)
				for j := range inputs {
					require.Equal(t, inputValues[j], inputs[j].ToArray(),
						"input %d changed after removing %d from the result", j, v)
				}
				requireIntact(t, intact)
			}
		}
		require.True(t, res.Equals(want), "wrong result after mutating it")
		require.NoError(t, res.Validate())
	}
	mutateResult(agg.run(inputs...))

	// Detaching the result's shared containers and then mutating it must not
	// change an input or its backing buffer.
	res := agg.run(inputs...)
	res.CloneCopyOnWriteContainers()
	mutateResult(res)

	if kind.readOnly {
		// The library documents this bitmap as immutable, so only the result
		// may be written.
		return
	}

	// Mutating an input must not change the result.
	res = agg.run(inputs...)
	require.True(t, res.Equals(expected), "wrong result on a fresh run")
	resValues := res.ToArray()
	for i := range inputs {
		for _, v := range keyValues[i] {
			inputs[i].Remove(v)
			require.Equal(t, resValues, res.ToArray(), "result changed after mutating input %d", i)
			requireIntact(t, intact)
		}
	}
}

// TestConcurrentAggregationsDoNotWriteInputs runs every aggregation from several
// goroutines on shared inputs with default settings: none of them may write to
// an input, which under -race also shows up as a data race.
func TestConcurrentAggregationsDoNotWriteInputs(t *testing.T) {
	const workers = 8
	layouts := []struct {
		name  string
		build func(int) []*Bitmap
	}{
		{"FullRun", fullRunInputs},
		{"InteriorKey", interiorKeyInputs},
	}
	for _, agg := range aggregations() {
		for _, layout := range layouts {
			t.Run(agg.name+"/"+layout.name, func(t *testing.T) {
				inputs := layout.build(4)
				expected := inputs[0].Clone()
				for _, b := range inputs[1:] {
					expected = agg.combine(expected, b)
				}
				wantValues := expected.ToArray()
				before := make([][]uint32, len(inputs))
				for i := range inputs {
					before[i] = inputs[i].ToArray()
				}

				got := make([][]uint32, workers)
				var wg sync.WaitGroup
				for w := 0; w < workers; w++ {
					wg.Add(1)
					go func(w int) {
						defer wg.Done()
						// ParOr narrows the caller's argument slice, so every
						// goroutine gets its own.
						args := append([]*Bitmap(nil), inputs...)
						got[w] = agg.run(args...).ToArray()
					}(w)
				}
				wg.Wait()

				for w := range got {
					require.Equal(t, wantValues, got[w], "worker %d computed the wrong union", w)
				}
				for i := range inputs {
					require.Equal(t, before[i], inputs[i].ToArray(), "input %d changed", i)
				}
			})
		}
	}
}

// onePerKey returns the first value of every 16-bit key in the sorted values.
func onePerKey(values []uint32) []uint32 {
	var out []uint32
	for i, v := range values {
		if i == 0 || v>>16 != values[i-1]>>16 {
			out = append(out, v)
		}
	}
	return out
}

func requireIntact(t *testing.T, intact []func(*testing.T)) {
	t.Helper()
	for _, check := range intact {
		if check != nil {
			check(t)
		}
	}
}
