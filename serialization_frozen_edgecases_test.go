//go:build (386 && !appengine) || (amd64 && !appengine) || (arm && !appengine) || (arm64 && !appengine) || (ppc64le && !appengine) || (mipsle && !appengine) || (mips64le && !appengine) || (mips64p32le && !appengine) || (wasm && !appengine)

package roaring

// Edge cases of the frozen format, ported from CRoaring.

import (
	"bytes"
	"encoding/binary"
	"os"
	"runtime"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Gap 26: the frozen form of an empty bitmap (CRoaring #933).
func TestFrozenEmptyBitmap(t *testing.T) {
	rb := New()
	assert.EqualValues(t, 4, rb.GetFrozenSizeInBytes())
	buf, err := rb.Freeze()
	require.NoError(t, err)
	assert.Equal(t, []byte{0xc6, 0x35, 0, 0}, buf)
	var w bytes.Buffer
	n, err := rb.WriteFrozenTo(&w)
	require.NoError(t, err)
	assert.Equal(t, 4, n)
	assert.Equal(t, buf, w.Bytes())
	view := BitmapOf(1, 2, 3)
	require.NoError(t, view.FrozenView(buf))
	assert.True(t, view.IsEmpty())
	assert.NoError(t, view.Validate())
}

// Gap 27: the maximal number of containers (65536) needs 17 bits in the header.
func TestFrozenMaxContainers(t *testing.T) {
	rb := New()
	for i := uint32(0); i < 1<<16; i++ {
		rb.Add(i << 16)
	}
	assert.EqualValues(t, (1<<16)*7+4, rb.GetFrozenSizeInBytes())
	buf, err := rb.Freeze()
	require.NoError(t, err)
	assert.Equal(t, uint32(frozenCookie|(1<<16)<<15), binary.LittleEndian.Uint32(buf[len(buf)-4:]))
	view := New()
	require.NoError(t, view.FrozenView(buf))
	assert.True(t, view.Equals(rb))
	assert.NoError(t, view.Validate())
}

// Gap 28: a frozen buffer that claims 65537 containers is rejected.
func TestFrozenTooManyContainers(t *testing.T) {
	const n = 1<<16 + 1
	buf := make([]byte, 7*n+4)
	keys := buf[2*n : 4*n]
	for i := 0; i < n; i++ {
		binary.LittleEndian.PutUint16(keys[2*i:], uint16(i))
		buf[6*n+i] = 2 // array typecode
	}
	binary.LittleEndian.PutUint32(buf[7*n:], frozenCookie|uint32(n)<<15)
	rb := New()
	assert.ErrorIs(t, rb.FrozenView(buf), ErrFrozenBitmapOverpopulated)
	assert.True(t, rb.IsEmpty())
}

// Gap 29: freezing copy-on-write bitmaps and bitmaps read with FromBuffer (CRoaring #928).
func TestFrozenCopyOnWrite(t *testing.T) {
	rb := BitmapOf(1)
	rb.AddRange(65536, 65636)
	for i := uint32(131072); i < 196608; i += 2 {
		rb.Add(i)
	}
	rb.RunOptimize()
	want, err := rb.Freeze()
	require.NoError(t, err)

	rb.SetCopyOnWrite(true)
	c := rb.Clone()
	assert.Equal(t, rb.GetFrozenSizeInBytes(), c.GetFrozenSizeInBytes())
	got, err := rb.Freeze()
	require.NoError(t, err)
	assert.Equal(t, want, got)
	got, err = c.Freeze()
	require.NoError(t, err)
	assert.Equal(t, want, got)

	portable, err := rb.ToBytes()
	require.NoError(t, err)
	fb := New()
	_, err = fb.FromBuffer(portable)
	require.NoError(t, err)
	got, err = fb.Freeze()
	require.NoError(t, err)
	assert.Equal(t, want, got)

	view := New()
	require.NoError(t, view.FrozenView(got))
	assert.True(t, view.Equals(rb))
	assert.NoError(t, view.Validate())
}

// Gap 30: malformed frozen buffers.
func TestFrozenMalformed(t *testing.T) {
	rb := BitmapOf(1, 2, 3, 100000)
	rb.AddRange(200000, 300000)
	for i := uint32(400000); i < 460000; i += 3 {
		rb.Add(i)
	}
	rb.RunOptimize()
	buf, err := rb.Freeze()
	require.NoError(t, err)

	check := func(name string, data []byte, want error) {
		t.Helper()
		view := New()
		err := view.FrozenView(data)
		if want == nil {
			assert.Error(t, err, name)
		} else {
			assert.ErrorIs(t, err, want, name)
		}
	}
	check("truncated at the end", buf[:len(buf)-1], nil)
	check("truncated at the start", buf[1:], nil)
	check("trailing byte", []byte{1, 0xc6, 0x35, 0, 0}, ErrFrozenBitmapUnexpectedData)
	check("3 bytes", []byte{0xc6, 0x35, 0}, ErrFrozenBitmapIncomplete)
	check("big endian", []byte{0, 0, 0x35, 0xc6}, ErrFrozenBitmapBigEndian)
	check("portable bytes", []byte{0x3a, 0x30, 0, 0, 0, 0, 0, 0}, ErrFrozenBitmapInvalidCookie)
	check("pyroaring 124 portable", mustDecodeHex(t, "3a300000 01000000 0000 0900 10000000 3200 3300 3400 3500 3600 3700 3800 3a00 3b00 3c00"), ErrFrozenBitmapInvalidCookie)
	one, err := BitmapOf(7).Freeze()
	require.NoError(t, err)
	for _, typecode := range []byte{0, 4} {
		bad := bytes.Clone(one)
		bad[len(bad)-5] = typecode
		check("bad typecode", bad, ErrFrozenBitmapInvalidTypecode)
	}

	_, err = rb.FreezeTo(make([]byte, rb.GetFrozenSizeInBytes()-1))
	assert.ErrorIs(t, err, ErrFrozenBitmapBufferTooSmall)
}

// Gap 23: frozen views of a buffer at every alignment.
func TestFrozenViewUnaligned(t *testing.T) {
	data, err := os.ReadFile("testfrozendata/mixed.frozen")
	require.NoError(t, err)
	portable, err := os.ReadFile("testfrozendata/mixed.portable")
	require.NoError(t, err)
	want := New()
	_, err = want.FromBuffer(portable)
	require.NoError(t, err)
	storage := make([]byte, len(data)+8)
	for off := 0; off < 8; off++ {
		copy(storage[off:], data)
		view := New()
		require.NoError(t, view.FrozenView(storage[off:off+len(data)]))
		assert.True(t, view.Equals(want), off)
	}
}

// A frozen view is read-only; Clone gives a modifiable bitmap that never
// writes into the frozen buffer and survives the buffer going away once
// CloneCopyOnWriteContainers has been called on it.
func TestFrozenViewCloneIsModifiable(t *testing.T) {
	src := New()
	for k := uint64(0); k < 64; k++ {
		src.AddRange(k<<16, k<<16+5000) // run containers
	}
	src.Add(70<<16 | 1)               // array container
	src.AddRange(71<<16, 71<<16+4096) // bitmap container after Freeze
	for i := uint32(0); i < 4096; i += 2 {
		src.Remove(71<<16 + i)
	}
	buf, err := src.Freeze()
	require.NoError(t, err)
	orig := append([]byte(nil), buf...)

	view := New()
	require.NoError(t, view.FrozenView(buf))
	clone := view.Clone()

	// Modify every container, and remove whole containers.
	for k := uint32(0); k < 64; k++ {
		clone.Add(k<<16 + 60000)
	}
	clone.Remove(70<<16 | 1)
	clone.RemoveRange(71<<16, 72<<16)
	clone.Add(100 << 16)
	assert.Equal(t, orig, buf, "modifying a clone of a frozen view wrote into the buffer")
	assert.True(t, view.Equals(src), "modifying a clone of a frozen view changed the view")

	want := src.Clone()
	for k := uint32(0); k < 64; k++ {
		want.Add(k<<16 + 60000)
	}
	want.Remove(70<<16 | 1)
	want.RemoveRange(71<<16, 72<<16)
	want.Add(100 << 16)

	// Release the buffer: the clone must not depend on it anymore.
	clone.CloneCopyOnWriteContainers()
	for i := range buf {
		buf[i] = 0xff
	}
	for i := 0; i < 5; i++ {
		runtime.GC()
	}
	assert.True(t, clone.Equals(want))
	assert.NoError(t, clone.Validate())
}

// A frozen view and bitmaps derived from it must keep their container structs
// and the backing frozen buffer reachable to the garbage collector.
func TestFrozenViewCloneKeepsBufferAlive(t *testing.T) {
	for _, name := range []string{"arrays_only", "bitmaps_only", "runs_only", "mixed"} {
		t.Run(name, func(t *testing.T) {
			want := loadPortableFixture(t, name)

			// A strictly read-only view relies on its own containers slice to
			// keep its concrete container structs alive across GC.
			view, viewBufCollected := frozenDerivedWithFinalizer(t, name, func(v *Bitmap) *Bitmap {
				return v
			})
			forceGCAndChurn(t)
			select {
			case <-viewBufCollected:
				t.Fatal("frozen buffer collected while view is still live")
			default:
			}
			assert.NoError(t, view.Validate())
			assert.True(t, view.Equals(want))
			runtime.KeepAlive(view)

			// A clone allocates its own keys slice, so only its shared
			// containers keep the backing frozen buffer alive.
			clone, collected := frozenDerivedWithFinalizer(t, name, (*Bitmap).Clone)
			forceGCAndChurn(t)
			select {
			case <-collected:
				t.Fatal("frozen buffer collected while clone is still live")
			default:
			}
			assert.NoError(t, clone.Validate())
			assert.True(t, clone.Equals(want))
			runtime.KeepAlive(clone)
		})
	}
}

// Derived bitmaps that keep shared containers from a frozen view through
// copy-on-write operations must keep both the backing buffer and any
// copy-on-write replacement containers alive across GC.
func TestFrozenViewDerivedOperationsKeepBufferAlive(t *testing.T) {
	want := loadPortableFixture(t, "mixed")

	// Static Or copies shared containers from the frozen view into a fresh bitmap.
	other := BitmapOf(1 << 30)
	merged, collected := frozenDerivedWithFinalizer(t, "mixed", func(v *Bitmap) *Bitmap {
		return Or(v, other)
	})
	forceGCAndChurn(t)
	select {
	case <-collected:
		t.Fatal("frozen buffer collected while Or result is still live")
	default:
	}
	expected := Or(want, other)
	assert.NoError(t, merged.Validate())
	assert.True(t, merged.Equals(expected))

	// Mutate one container of each kind (run: key 0, array: key 1, bitmap: key 2)
	// while leaving the remaining frozen containers (keys 3..5) shared.
	mutatedKeys := []uint16{0, 1, 2}
	for _, key := range mutatedKeys {
		x := uint32(key)<<16 | 65530
		merged.Add(x)
		expected.Add(x)
	}
	replacementCollected := make([]<-chan struct{}, 0, len(mutatedKeys))
	for _, key := range mutatedKeys {
		c := merged.highlowcontainer.getContainer(key)
		require.NotNil(t, c)
		done := make(chan struct{})
		runtime.SetFinalizer(c, func(any) { close(done) })
		replacementCollected = append(replacementCollected, done)
	}
	forceGCAndChurn(t)
	select {
	case <-collected:
		t.Fatal("frozen buffer collected while partially mutated bitmap is still live")
	default:
	}
	for _, done := range replacementCollected {
		select {
		case <-done:
			t.Fatal("copy-on-write replacement container collected while bitmap is still live")
		default:
		}
	}
	assert.NoError(t, merged.Validate())
	assert.True(t, merged.Equals(expected))
	runtime.KeepAlive(merged)
}

func loadPortableFixture(t *testing.T, name string) *Bitmap {
	t.Helper()
	want := New()
	portable, err := os.ReadFile("testfrozendata/" + name + ".portable")
	require.NoError(t, err)
	_, err = want.FromBuffer(portable)
	require.NoError(t, err)
	return want
}

//go:noinline
func frozenDerivedWithFinalizer(t *testing.T, name string, derive func(*Bitmap) *Bitmap) (*Bitmap, <-chan struct{}) {
	t.Helper()
	buf, err := os.ReadFile("testfrozendata/" + name + ".frozen")
	require.NoError(t, err)
	view := New()
	require.NoError(t, view.MustFrozenView(buf))
	collected := make(chan struct{})
	runtime.SetFinalizer(&buf[0], func(*byte) { close(collected) })
	return derive(view), collected
}

//go:noinline
func frozenGCBarrier() <-chan struct{} {
	done := make(chan struct{})
	p := new([32]byte)
	runtime.SetFinalizer(p, func(*[32]byte) { close(done) })
	return done
}

func forceGCAndChurn(t *testing.T) {
	t.Helper()
	for i := 0; i < 3; i++ {
		done := frozenGCBarrier()
		runtime.GC()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Fatal("timed out waiting for GC finalizer")
		}
		// Allocate pointer-bearing container slices across the same scan size
		// classes so prematurely reclaimed container struct backing arrays are
		// reused and overwritten even without GODEBUG=clobberfree=1.
		dummyArr := []uint16{1}
		dummyBmp := make([]uint64, 1)
		dummyRun := []interval16{{start: 1, length: 1}}
		var churn []any
		for n := 1; n <= 4; n++ {
			for j := 0; j < 256; j++ {
				a := make([]arrayContainer, n)
				for k := range a {
					a[k].content = dummyArr
				}
				b := make([]bitmapContainer, n)
				for k := range b {
					b[k].bitmap = dummyBmp
					b[k].cardinality = 1
				}
				r := make([]runContainer16, n)
				for k := range r {
					r[k].iv = dummyRun
				}
				churn = append(churn, a, b, r)
			}
		}
		runtime.KeepAlive(churn)
	}
}
