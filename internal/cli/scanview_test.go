package cli

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/thecloudranger/zap/internal/model"
)

func linkedAt(path, branch string, st model.Status) model.Assessment {
	return model.Assessment{Worktree: model.Worktree{Path: path, Branch: branch}, Verdict: model.Verdict{Status: st},
		Facts: model.Facts{Size: &model.Usage{Total: 10e6}}}
}

func TestRenderScanFitsAndCollapses(t *testing.T) {
	work := "/home/me/dev/x/.fidelity/work/"
	busy := model.RepoReport{Root: "/home/me/dev/x/emu", Target: model.Target{Name: "main"}}
	for _, n := range []string{"fix-dynamodb-missing-batchexecutestatement", "fix-sqs-error-setqueueattributes-invalidattributename"} {
		busy.Worktrees = append(busy.Worktrees, linkedAt(work+n, strings.Replace(n, "fix-", "fix/", 1), model.StatusActive))
	}
	done := model.RepoReport{Root: "/home/me/dev/api", Target: model.Target{Name: "main"},
		Worktrees: []model.Assessment{linkedAt("/home/me/dev/api/.claude/worktrees/auth", "worktree-auth", model.StatusMerged)}}

	var b bytes.Buffer
	res := ScanResult{All: true, Repos: []model.RepoReport{done, busy}, Scanned: 2, Warnings: []string{"/home/me/k: open /home/me/k: permission denied"}}
	require.NoError(t, renderScan(&b, res, "/home/me", time.Now(), palette{}, 80))
	out := b.String()
	for _, l := range strings.Split(out, "\n") {
		assert.LessOrEqual(t, len([]rune(l)), 80, "fits the terminal: %q", l)
	}
	assert.Contains(t, out, "All 2 in use, 20 MB. List them: zap scan ~/dev/x/emu", "a repository with nothing to decide is one line")
	assert.Contains(t, out, ".claude/worktrees/auth")
	assert.Contains(t, out, "Scanned    2 repositories")
	assert.Contains(t, out, "warning: can't read ~/k (permission denied)")
	assert.NotContains(t, out, "AGENT", "a column empty in every row is left out")

	b.Reset()
	require.NoError(t, renderScan(&b, ScanResult{Repos: []model.RepoReport{busy}}, "/home/me", time.Now(), palette{}, 80))
	out = b.String()
	assert.Contains(t, out, "in ~/dev/x/.fidelity/work", "the shared folder is said once")
	assert.Contains(t, out, "= folder", "a branch that repeats the folder name")
	assert.NotContains(t, out, "/home/me")
}

func TestSharedParent(t *testing.T) {
	a := func(p string) model.Assessment { return linkedAt(p, "", model.StatusActive) }
	assert.Equal(t, "/home/me/w", sharedParent([]model.Assessment{a("/home/me/w/.f/one"), a("/home/me/w/two")}, "/home/me/w/repo", "/home/me"))
	assert.Empty(t, sharedParent([]model.Assessment{a("/home/me/a/one"), a("/home/me/b/two")}, "/home/me/r", "/home/me"), "never home itself")
	assert.Empty(t, sharedParent([]model.Assessment{a("/home/me/r/.wt/one"), a("/home/me/w/two")}, "/home/me/r", "/home/me"), "not when some are inside the repository")
	assert.True(t, sameAsFolder("fix/login", "/w/fix-login"))
	assert.True(t, sameAsFolder("worktree-auth", "/r/.claude/worktrees/auth"), "Claude Code's naming")
	assert.False(t, sameAsFolder("main", "/w/fix-login"))
}

func TestProgressPieces(t *testing.T) {
	assert.Equal(t, "12,200", thousands(12200))
	assert.Equal(t, "999", thousands(999))
	p := &progress{repos: 1, total: 4}
	assert.Equal(t, "━━╸━━━━━━━", p.bar(10), "a quarter done: two full cells and a half one")
	assert.Equal(t, 10, len([]rune(p.bar(10))))
	finished := true
	assert.Equal(t, `Claude Code session "Trackers" · agent finished · task: Publish reports`,
		originLine(&model.Origin{Agent: "claude", Session: "Trackers", Task: "Publish reports", Finished: &finished}))
	assert.Empty(t, originLine(&model.Origin{Agent: "claude"}))
}
