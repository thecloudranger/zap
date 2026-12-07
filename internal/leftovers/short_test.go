package leftovers

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestShortSessionFolders(t *testing.T) {
	home, _ := filepath.EvalSymlinks(t.TempDir())
	tmp, _ := filepath.EvalSymlinks(t.TempDir())
	proj := filepath.Join(home, "dev", "site")
	require.NoError(t, os.MkdirAll(proj, 0o755))
	now := time.Now()
	s := filepath.Join(tmp, "claude-501", "s")
	write(t, filepath.Join(s, "111", "scratchpad", "video.mp4"), 200_000, now)
	write(t, filepath.Join(s, "222", "scratchpad", "notes.txt"), 30_000, now)
	require.NoError(t, os.MkdirAll(filepath.Join(s, "333"), 0o755)) // empty: left out

	projects := filepath.Join(home, ".claude", "projects")
	owner := filepath.Join(projects, slug(proj), "a.jsonl")
	write(t, owner, 0, now)
	require.NoError(t, os.WriteFile(owner, []byte(
		`{"type":"assistant","input":{"file_path":"`+s+`/111/scratchpad/video.mp4"}}`+"\n"+
			`{"type":"ai-title","aiTitle":"Launch video"}`+"\n"), 0o644))
	other := filepath.Join(projects, "-elsewhere", "b.jsonl")
	write(t, other, 0, now)
	talk := `{"x":"what is in ` + s + `/111/ and ` + s + `/111/ and ` + s + `/111/ ?"}` + "\n"
	require.NoError(t, os.WriteFile(other, []byte(talk+`{"type":"ai-title","aiTitle":"Disk cleanup chat"}`+"\n"), 0o644))

	gs, err := Find(t.Context(), Options{Home: home, TmpRoot: tmp, UID: 501})
	require.NoError(t, err)
	require.NotEmpty(t, gs)
	temp := gs[0]
	require.Equal(t, Temp, temp.Kind)
	require.Len(t, temp.Items, 2, "one item per non-empty session folder, not one called s")
	assert.Equal(t, "Launch video", temp.Items[0].Label, "the session that wrote there beats one that only mentions it more often")
	assert.Equal(t, "Launch video", temp.Items[0].Session)
	assert.Equal(t, "~/dev/site", temp.Items[0].Note)
	assert.Equal(t, "session 222", temp.Items[1].Label, "no transcript mentions it")

	gs, err = Find(t.Context(), Options{Home: home, TmpRoot: tmp, UID: 501, NoLabels: true})
	require.NoError(t, err)
	assert.Equal(t, "session 111", gs[0].Items[0].Label, "totals-only callers skip the transcript search")
}
