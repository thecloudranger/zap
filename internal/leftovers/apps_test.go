package leftovers

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAppFiles(t *testing.T) {
	home, _ := filepath.EvalSymlinks(t.TempDir())
	now := time.Now()
	vm := filepath.Join(home, "Library", "Application Support", "Claude", "vm_bundles")
	write(t, filepath.Join(vm, "claudevm.bundle", "rootfs.img"), 400_000, now)
	write(t, filepath.Join(vm, "warm", "37817e", "rootfs.img.zst.partial"), 90_000, now)
	vers := filepath.Join(home, ".local", "share", "claude", "versions")
	for _, v := range []string{"2.1.9", "2.1.10", "2.1.8", "notes.txt"} {
		write(t, filepath.Join(vers, v), 50_000, now)
	}
	running := func(_ context.Context, files []string) (map[string]bool, bool) {
		return map[string]bool{filepath.Join(vers, "2.1.9"): true}, true
	}

	gs, err := Find(t.Context(), Options{Home: home, TmpRoot: t.TempDir(), Apps: true, GOOS: "darwin", InUse: running})
	require.NoError(t, err)
	require.Len(t, gs, 2)

	v := gs[0]
	assert.Equal(t, AppFiles, v.Kind)
	assert.Equal(t, "Claude desktop VM", v.Name)
	require.Len(t, v.Items, 2)
	assert.Equal(t, "claudevm.bundle", v.Items[0].Label)
	assert.False(t, v.Items[0].Safe, "the VM is needed for Cowork")
	assert.Equal(t, "stalled download", v.Items[1].Label)
	assert.True(t, v.Items[1].Safe)
	assert.Equal(t, v.Items[1].Bytes, v.Safe)

	b := gs[1]
	assert.Equal(t, "Claude Code builds", b.Name)
	notes := map[string]Item{}
	for _, it := range b.Items {
		notes[it.Label] = it
	}
	require.Len(t, notes, 3, "files that are not versions are left out")
	assert.Equal(t, "newest: keep", notes["2.1.10"].Note, "2.1.10 is newer than 2.1.9")
	assert.False(t, notes["2.1.10"].Safe)
	assert.False(t, notes["2.1.9"].Safe, "a running session uses it")
	assert.True(t, notes["2.1.8"].Safe)
	assert.Equal(t, notes["2.1.8"].Bytes, b.Safe)

	// Without the check working, no build is called safe.
	unknown := func(context.Context, []string) (map[string]bool, bool) { return nil, false }
	gs, err = Find(t.Context(), Options{Home: home, TmpRoot: t.TempDir(), Apps: true, GOOS: "linux", InUse: unknown})
	require.NoError(t, err)
	require.Len(t, gs, 1, "no desktop VM location off macOS")
	assert.Zero(t, gs[0].Safe)

	gs, err = Find(t.Context(), Options{Home: home, TmpRoot: t.TempDir()})
	require.NoError(t, err)
	assert.Empty(t, gs, "app files only when asked for")
}
