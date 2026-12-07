package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/thecloudranger/zap/internal/model"
)

func TestRenderNextStep(t *testing.T) {
	in, out := t.TempDir(), t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(in, ".zap"), nil, 0o644))
	wt := func(path string, st model.Status, locked bool) model.Assessment {
		return model.Assessment{Worktree: model.Worktree{Path: path, Locked: locked}, Verdict: model.Verdict{Status: st}}
	}
	reps := []model.RepoReport{
		{Root: in, Worktrees: []model.Assessment{wt(in+"/a", model.StatusMerged, false), wt(in+"/b", model.StatusEmpty, true), wt(in+"/c", model.StatusActive, false)}},
		{Root: out, Worktrees: []model.Assessment{wt(out+"/d", model.StatusMerged, true)}},
	}
	render := func(res ScanResult) string {
		res.OptedIn = optedIn(res.Repos)
		var b bytes.Buffer
		renderNextStep(&b, res, "/nowhere")
		return b.String()
	}

	got := render(ScanResult{All: true, Repos: reps})
	assert.Contains(t, got, "1 can go if they pass the safety checks: run `zap` to choose, or `zap clean --all --dry-run` to preview.")
	assert.Contains(t, got, "The rest stay for now: 2 are locked by an agent")
	assert.Contains(t, got, out+" has no .zap file (run `zap init` in it")

	got = render(ScanResult{Repos: reps[1:]})
	assert.Contains(t, got, "Nothing can be deleted yet: 1 is locked by an agent")
	assert.NotContains(t, got, "can go")

	assert.Empty(t, render(ScanResult{Repos: []model.RepoReport{{Root: in, Worktrees: []model.Assessment{wt(in+"/c", model.StatusActive, false)}}}}),
		"nothing to say when every worktree is in use")
}
