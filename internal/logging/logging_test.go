package logging

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestRotatorRotatesAndPrunes(t *testing.T) {
	dir := t.TempDir()
	r, err := NewRotator(dir, "xlen.log")
	require.NoError(t, err)
	r.MaxBytes = 200
	r.Keep = 2

	line := strings.Repeat("a", 60) + "\n"
	for i := 0; i < 12; i++ {
		_, err = r.Write([]byte(line))
		require.NoError(t, err)
	}
	require.NoError(t, r.Close())

	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	// active file + at most Keep archived segments
	total := 0
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), "xlen.log") {
			total++
		}
	}
	require.LessOrEqual(t, total, 3, "active + keep=2, got %d", total)
	require.GreaterOrEqual(t, total, 2, "rotation must have happened")

	// active file must still be appendable after rotations
	r2, err := NewRotator(dir, "xlen.log")
	require.NoError(t, err)
	_, err = r2.Write([]byte("tail\n"))
	require.NoError(t, err)
	require.NoError(t, r2.Close())

	content, err := os.ReadFile(filepath.Join(dir, "xlen.log"))
	require.NoError(t, err)
	require.True(t, strings.HasSuffix(string(content), "tail\n"))
}

func TestDualWriter(t *testing.T) {
	dir := t.TempDir()
	r, err := NewRotator(dir, "x.log")
	require.NoError(t, err)
	w := DualWriter(&strings.Builder{}, r)
	_, err = w.Write([]byte("hello"))
	require.NoError(t, err)
	require.NoError(t, r.Close())
	content, err := os.ReadFile(filepath.Join(dir, "x.log"))
	require.NoError(t, err)
	require.Equal(t, "hello", string(content))
}

func TestRotatorFailureIsReturnedAndRecoverable(t *testing.T) {
	dir := t.TempDir()
	r, err := NewRotator(dir, "x.log")
	require.NoError(t, err)
	r.MaxBytes = 1
	_, err = r.Write([]byte("first"))
	require.NoError(t, err)

	r.dir = filepath.Join(dir, "missing")
	n, err := r.Write([]byte("second"))
	require.Error(t, err)
	require.Zero(t, n, "a failed rotation must not claim a successful write")
	require.Nil(t, r.f, "closed handles must not be reused")

	r.dir = dir
	n, err = r.Write([]byte("third"))
	require.NoError(t, err)
	require.Equal(t, len("third"), n)
	require.NoError(t, r.Close())
	content, err := os.ReadFile(filepath.Join(dir, "x.log"))
	require.NoError(t, err)
	require.Contains(t, string(content), "third")
}
