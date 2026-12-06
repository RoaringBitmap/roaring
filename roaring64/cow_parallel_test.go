package roaring64

// Copy-on-write and zero-copy aliasing of ParOr. roaring64 has no FromBuffer
// or FrozenView; FromUnsafeBytes is its zero-copy entry point.

import (
	"bytes"
	"fmt"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
)

type cow64InputKind struct {
	name  string
	build func(t *testing.T, src *Bitmap) (*Bitmap, func(*testing.T))
}

func cow64InputKinds() []cow64InputKind {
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
	return []cow64InputKind{
		{"Plain", clone},
		{"FromUnsafeBytes", unsafeBytes},
		{"COWClone", cow},
	}
}

// fullRunInputs64 puts a full 65,536-value run container in the first input and
// gives the third and later inputs the same key, so their union merges the run
// container again. The high key gives the chunk room for two keys.
func fullRunInputs64(n int) []*Bitmap {
	inputs := make([]*Bitmap, n)
	for i := range inputs {
		inputs[i] = New()
	}
	inputs[0].AddRange(0, 1<<16)
	inputs[0].Add(4 << 32)
	inputs[0].Add(4<<32 + 1)
	if n > 1 {
		inputs[1].Add(1 << 32)
		inputs[1].Add(1<<32 + 1)
	}
	for i := 2; i < n; i++ {
		inputs[i].Add(uint64(9 + 2*(i-2)))
		inputs[i].Add(uint64(10 + 2*(i-2)))
	}
	for _, b := range inputs {
		b.RunOptimize()
	}
	return inputs
}

// interiorKeyInputs64 gives the third and later inputs a key below one the first
// two inputs already merged, so the in-place union inserts it inside the
// receiver's key list. The high key widens the key range so a run with several
// workers still merges more than one key per chunk.
func interiorKeyInputs64(n int) []*Bitmap {
	inputs := make([]*Bitmap, n)
	for i := range inputs {
		inputs[i] = New()
	}
	inputs[0].Add(1 << 32)
	inputs[0].Add(1<<32 + 1)
	inputs[0].Add(8 << 32)
	inputs[0].Add(8<<32 + 1)
	if n > 1 {
		inputs[1].Add(1<<32 + 2)
		inputs[1].Add(1<<32 + 3)
	}
	for i := 2; i < n; i++ {
		key := uint64(0)
		if i > 2 {
			key = 2 << 32 // a later chunk, so the inserted container is not merged away
		}
		inputs[i].Add(key + uint64(9+2*(i-2)))
		inputs[i].Add(key + uint64(10+2*(i-2)))
	}
	return inputs
}

func TestParOrDoesNotShareCopyOnWriteContainers(t *testing.T) {
	layouts := []struct {
		name  string
		build func(int) []*Bitmap
	}{
		{"FullRun", fullRunInputs64},
		{"InteriorKey", interiorKeyInputs64},
	}
	for _, parallelism := range []int{1, 2} {
		for _, layout := range layouts {
			for n := 1; n <= 4; n++ {
				for _, kind := range cow64InputKinds() {
					t.Run(fmt.Sprintf("%d/%s/%d/%s", parallelism, layout.name, n, kind.name), func(t *testing.T) {
						checkParOrIsolation(t, parallelism, layout.build(n), kind)
					})
				}
			}
		}
	}
}

func checkParOrIsolation(t *testing.T, parallelism int, templates []*Bitmap, kind cow64InputKind) {
	t.Helper()
	inputs := make([]*Bitmap, len(templates))
	intact := make([]func(*testing.T), len(templates))
	for i, tmpl := range templates {
		inputs[i], intact[i] = kind.build(t, tmpl)
	}
	inputValues := make([][]uint64, len(inputs))
	keyValues := make([][]uint64, len(inputs))
	for i := range inputs {
		inputValues[i] = inputs[i].ToArray()
		keyValues[i] = onePerHighKey(inputValues[i])
	}
	expected := templates[0].Clone()
	for _, tmpl := range templates[1:] {
		expected = Or(expected, tmpl)
	}

	// Mutating the result must not change an input.
	mutateResult := func(res *Bitmap) {
		require.True(t, res.Equals(expected), "wrong result")
		require.NoError(t, res.Validate())
		want := templates[0].Clone()
		for _, tmpl := range templates[1:] {
			want = Or(want, tmpl)
		}
		for i := range inputs {
			for _, v := range keyValues[i] {
				res.Remove(v)
				want.Remove(v)
				for j := range inputs {
					require.Equal(t, inputValues[j], inputs[j].ToArray(),
						"input %d changed after removing %d from the result", j, v)
				}
				require64Intact(t, intact)
			}
		}
		require.True(t, res.Equals(want), "wrong result after mutating it")
		require.NoError(t, res.Validate())
	}
	mutateResult(ParOr(parallelism, inputs...))

	// Detaching the result's shared containers and then mutating it must not
	// change an input or its backing buffer.
	res := ParOr(parallelism, inputs...)
	res.CloneCopyOnWriteContainers()
	mutateResult(res)

	// Mutating an input must not change the result.
	res = ParOr(parallelism, inputs...)
	require.True(t, res.Equals(expected), "wrong result on a fresh run")
	resValues := res.ToArray()
	for i := range inputs {
		for _, v := range keyValues[i] {
			inputs[i].Remove(v)
			require.Equal(t, resValues, res.ToArray(), "result changed after mutating input %d", i)
			require64Intact(t, intact)
		}
	}
}

// TestParOrDoesNotWriteInputsConcurrently runs ParOr from several goroutines on
// shared inputs with default settings: it may not write to an input, which under
// -race also shows up as a data race.
func TestParOrDoesNotWriteInputsConcurrently(t *testing.T) {
	const workers = 8
	layouts := []struct {
		name  string
		build func(int) []*Bitmap
	}{
		{"FullRun", fullRunInputs64},
		{"InteriorKey", interiorKeyInputs64},
	}
	for _, layout := range layouts {
		t.Run(layout.name, func(t *testing.T) {
			inputs := layout.build(4)
			expected := inputs[0].Clone()
			for _, b := range inputs[1:] {
				expected = Or(expected, b)
			}
			wantValues := expected.ToArray()
			before := make([][]uint64, len(inputs))
			for i := range inputs {
				before[i] = inputs[i].ToArray()
			}

			got := make([][]uint64, workers)
			var wg sync.WaitGroup
			for w := 0; w < workers; w++ {
				wg.Add(1)
				go func(w int) {
					defer wg.Done()
					// ParOr narrows the caller's argument slice, so every
					// goroutine gets its own.
					args := append([]*Bitmap(nil), inputs...)
					got[w] = ParOr(2, args...).ToArray()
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

// onePerHighKey returns the first value of every 32-bit key in the sorted values.
func onePerHighKey(values []uint64) []uint64 {
	var out []uint64
	for i, v := range values {
		if i == 0 || v>>32 != values[i-1]>>32 {
			out = append(out, v)
		}
	}
	return out
}

func require64Intact(t *testing.T, intact []func(*testing.T)) {
	t.Helper()
	for _, check := range intact {
		if check != nil {
			check(t)
		}
	}
}
