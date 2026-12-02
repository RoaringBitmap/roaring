package roaring

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// runsEvery returns n runs of runLen values, one starting every stride values.
func runsEvery(n, stride, runLen int) []interval16 {
	iv := make([]interval16, n)
	for i := range iv {
		iv[i] = interval16{start: uint16(i * stride), length: uint16(runLen - 1)}
	}
	return iv
}

// assertRunLimit fails if any run container of rb holds more than
// maxRunsInRunContainer runs.
func assertRunLimit(t *testing.T, rb *Bitmap) {
	t.Helper()
	for i, c := range rb.highlowcontainer.containers {
		if rc, ok := c.(*runContainer16); ok {
			assert.LessOrEqual(t, len(rc.iv), maxRunsInRunContainer,
				"run container at index %d has too many runs", i)
		}
	}
}

// assertNotOverfullRun fails if c is a run container with more than
// maxRunsInRunContainer runs.
func assertNotOverfullRun(t *testing.T, c container) {
	t.Helper()
	if rc, ok := c.(*runContainer16); ok {
		assert.LessOrEqual(t, len(rc.iv), maxRunsInRunContainer)
	}
}

// fullRunContainer returns a run container holding maxRunsInRunContainer
// runs of three values, one every 32 values: the largest run container that
// is still smaller than a bitmap container.
func fullRunContainer() *runContainer16 {
	return newRunContainer16TakeOwnership(runsEvery(maxRunsInRunContainer, 32, 3))
}

func TestRunContainerMaxRunsSize(t *testing.T) {
	// A run container at the limit is smaller than a bitmap container; one
	// more run would make it larger.
	const bitmapBytes = (1 << 16) / 8
	assert.Less(t, runContainer16SerializedSizeInBytes(maxRunsInRunContainer), bitmapBytes)
	assert.Greater(t, runContainer16SerializedSizeInBytes(maxRunsInRunContainer+1), bitmapBytes)
	assert.IsType(t, &runContainer16{}, fullRunContainer().toEfficientContainer())

	// Containers with one run more than the limit, in each type, must not
	// become run containers.
	over := newRunContainer16TakeOwnership(runsEvery(maxRunsInRunContainer+1, 32, 3))
	assert.IsType(t, &bitmapContainer{}, over.toEfficientContainer())
	assert.IsType(t, &bitmapContainer{}, over.toEfficientContainerFromCardinality(over.getCardinality()))
	assert.IsType(t, &bitmapContainer{}, over.toBitmapContainer().toEfficientContainer())
	// An oversized array container (more than arrayDefaultMaxSize values) is
	// compared against a bitmap container too.
	assert.IsType(t, &bitmapContainer{}, over.toArrayContainer().toEfficientContainer())
}

func TestRunContainerMaxRunsLimitRuns(t *testing.T) {
	rc := fullRunContainer()
	assert.Same(t, rc, rc.limitRuns())

	// 2048 runs of three values: too many values for an array container.
	big := newRunContainer16TakeOwnership(runsEvery(maxRunsInRunContainer+1, 32, 3))
	c := big.limitRuns()
	require.IsType(t, &bitmapContainer{}, c)
	assert.True(t, c.equals(big))

	// 2048 runs of one value: few enough values for an array container.
	small := newRunContainer16TakeOwnership(runsEvery(maxRunsInRunContainer+1, 2, 1))
	c = small.limitRuns()
	require.IsType(t, &arrayContainer{}, c)
	assert.True(t, c.equals(small))
}

func TestRunContainerMaxRunsOps(t *testing.T) {
	extra := newRunContainer16Range(65520, 65522)

	t.Run("or", func(t *testing.T) {
		rc := fullRunContainer()
		c := rc.or(extra)
		assertNotOverfullRun(t, c)
		assert.Equal(t, rc.getCardinality()+3, c.getCardinality())
		assert.True(t, c.contains(65521))
	})

	t.Run("ior", func(t *testing.T) {
		rc := fullRunContainer()
		want := rc.getCardinality() + 3
		c := rc.ior(extra)
		assertNotOverfullRun(t, c)
		assert.Equal(t, want, c.getCardinality())
	})

	t.Run("lazyOR", func(t *testing.T) {
		rc := fullRunContainer()
		c := rc.lazyOR(extra)
		assertNotOverfullRun(t, c)
		assert.Equal(t, rc.getCardinality()+3, c.getCardinality())
	})

	t.Run("iaddRange", func(t *testing.T) {
		rc := fullRunContainer()
		want := rc.getCardinality() + 3
		c := rc.iaddRange(65520, 65523)
		assertNotOverfullRun(t, c)
		assert.Equal(t, want, c.getCardinality())
	})

	t.Run("iadd", func(t *testing.T) {
		rc := fullRunContainer()
		want := rc.getCardinality() + 1
		c := rc.iaddReturnMinimized(65520)
		assertNotOverfullRun(t, c)
		assert.Equal(t, want, c.getCardinality())
	})

	t.Run("iremoveRange", func(t *testing.T) {
		// 2046 short runs and one long run at the end: removing from the
		// middle of the long run splits it into two.
		iv := runsEvery(maxRunsInRunContainer-1, 16, 3)
		iv = append(iv, interval16{start: 40000, length: 10000})
		rc := newRunContainer16TakeOwnership(iv)
		want := rc.getCardinality() - 10
		c := rc.iremoveRange(45000, 45010)
		assertNotOverfullRun(t, c)
		assert.Equal(t, want, c.getCardinality())
		assert.False(t, c.contains(45005))
		assert.True(t, c.contains(45010))
	})

	t.Run("iremove", func(t *testing.T) {
		iv := runsEvery(maxRunsInRunContainer-1, 16, 3)
		iv = append(iv, interval16{start: 40000, length: 10000})
		rc := newRunContainer16TakeOwnership(iv)
		want := rc.getCardinality() - 1
		c := rc.iremoveReturnMinimized(45000)
		assertNotOverfullRun(t, c)
		assert.Equal(t, want, c.getCardinality())
	})

	t.Run("not", func(t *testing.T) {
		// Flipping [0, 65536) of the full container yields 2048 runs.
		rc := fullRunContainer()
		want := 65536 - rc.getCardinality()
		c := rc.not(0, 65536)
		assertNotOverfullRun(t, c)
		assert.Equal(t, want, c.getCardinality())
		assert.False(t, c.contains(0))
		assert.True(t, c.contains(3))
	})

	t.Run("inot", func(t *testing.T) {
		rc := fullRunContainer()
		want := 65536 - rc.getCardinality()
		c := rc.inot(0, 65536)
		assertNotOverfullRun(t, c)
		assert.Equal(t, want, c.getCardinality())
	})

	t.Run("andNot", func(t *testing.T) {
		// Punching a hole in each long run doubles the number of runs.
		long := newRunContainer16TakeOwnership(runsEvery(1500, 40, 20))
		holes := newRunContainer16TakeOwnership(runsEvery(1500, 40, 1))
		for i := range holes.iv {
			holes.iv[i].start += 10
		}
		want := long.getCardinality() - 1500
		c := long.andNot(holes)
		assertNotOverfullRun(t, c)
		assert.Equal(t, want, c.getCardinality())

		c = long.iandNot(holes)
		assertNotOverfullRun(t, c)
		assert.Equal(t, want, c.getCardinality())
	})
}

func TestBitmapMaxRuns(t *testing.T) {
	// base has a single container holding maxRunsInRunContainer runs.
	base := func() *Bitmap {
		rb := NewBitmap()
		for i := 0; i < maxRunsInRunContainer; i++ {
			rb.AddRange(uint64(i*32), uint64(i*32+3))
		}
		rb.RunOptimize()
		require.IsType(t, &runContainer16{}, rb.highlowcontainer.containers[0])
		return rb
	}
	extra := func() *Bitmap {
		rb := NewBitmap()
		rb.AddRange(65520, 65523)
		return rb
	}

	t.Run("OrRun", func(t *testing.T) {
		other := extra()
		other.AddRange(65530, 65536)
		other.RunOptimize()
		require.IsType(t, &runContainer16{}, other.highlowcontainer.containers[0])
		rb := Or(base(), other)
		assertRunLimit(t, rb)
		assert.Equal(t, uint64(maxRunsInRunContainer*3+9), rb.GetCardinality())
	})

	t.Run("Or", func(t *testing.T) {
		rb := Or(base(), extra())
		assertRunLimit(t, rb)
		assert.Equal(t, uint64(maxRunsInRunContainer*3+3), rb.GetCardinality())
	})

	t.Run("InPlaceOr", func(t *testing.T) {
		rb := base()
		rb.Or(extra())
		assertRunLimit(t, rb)
		assert.Equal(t, uint64(maxRunsInRunContainer*3+3), rb.GetCardinality())
	})

	t.Run("FastOr", func(t *testing.T) {
		rb := FastOr(base(), extra())
		assertRunLimit(t, rb)
		assert.Equal(t, uint64(maxRunsInRunContainer*3+3), rb.GetCardinality())
	})

	t.Run("AddRange", func(t *testing.T) {
		rb := base()
		rb.AddRange(65520, 65523)
		assertRunLimit(t, rb)
		assert.Equal(t, uint64(maxRunsInRunContainer*3+3), rb.GetCardinality())
	})

	t.Run("Add", func(t *testing.T) {
		rb := base()
		rb.Add(65520)
		assertRunLimit(t, rb)
		assert.Equal(t, uint64(maxRunsInRunContainer*3+1), rb.GetCardinality())
	})

	t.Run("Flip", func(t *testing.T) {
		rb := base()
		rb.Flip(0, 65536)
		assertRunLimit(t, rb)
		assert.Equal(t, uint64(65536-maxRunsInRunContainer*3), rb.GetCardinality())

		rb = Flip(base(), 0, 65536)
		assertRunLimit(t, rb)
		assert.Equal(t, uint64(65536-maxRunsInRunContainer*3), rb.GetCardinality())
	})

	t.Run("RemoveRange", func(t *testing.T) {
		rb := NewBitmap()
		for i := 0; i < maxRunsInRunContainer-1; i++ {
			rb.AddRange(uint64(i*16), uint64(i*16+3))
		}
		rb.AddRange(40000, 50001)
		rb.RunOptimize()
		require.IsType(t, &runContainer16{}, rb.highlowcontainer.containers[0])
		want := rb.GetCardinality() - 10
		rb.RemoveRange(45000, 45010)
		assertRunLimit(t, rb)
		assert.Equal(t, want, rb.GetCardinality())
	})
}
