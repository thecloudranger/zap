package plan

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/thecloudranger/zap/internal/gitx"
	"github.com/thecloudranger/zap/internal/model"
	"github.com/thecloudranger/zap/internal/oplog"
	"github.com/thecloudranger/zap/internal/procs"
	"github.com/thecloudranger/zap/internal/testkit"
)

type fixture struct {
	repo                                                    string
	merged, empty, dirty, locked, goneMerged, goneOpen, wip string
}

// newFixture builds a repo with one worktree per planning case.
func newFixture(t *testing.T) fixture {
	t.Helper()
	f := fixture{repo: testkit.NewRepo(t)}
	r := f.repo
	f.merged = mergedWT(t, r, ".claude/worktrees/merged", "worktree-merged")
	f.empty = testkit.AddWorktree(t, r, ".claude/worktrees/empty", "worktree-empty")
	f.dirty = mergedWT(t, r, ".worktrees/dirty", "dirty")
	testkit.Dirty(t, f.dirty)
	f.locked = mergedWT(t, r, ".worktrees/locked", "locked")
	testkit.Git(t, r, "worktree", "lock", "--reason", "claude agent running", f.locked)
	f.goneMerged = mergedWT(t, r, ".worktrees/gone-merged", "gone-merged")
	require.NoError(t, os.RemoveAll(f.goneMerged))
	f.goneOpen = testkit.AddWorktree(t, r, ".worktrees/gone-open", "gone-open")
	testkit.Commit(t, f.goneOpen, "o.txt", "o\n", "unmerged")
	require.NoError(t, os.RemoveAll(f.goneOpen))
	f.wip = testkit.AddWorktree(t, r, ".worktrees/wip", "wip")
	testkit.Commit(t, f.wip, "w.txt", "w\n", "wip")
	return f
}

func mergedWT(t *testing.T, repo, rel, branch string) string {
	t.Helper()
	wt := testkit.AddWorktree(t, repo, rel, branch)
	testkit.Commit(t, wt, branch+".txt", branch+"\n", branch)
	testkit.MergeFF(t, repo, branch)
	return wt
}

func optIn(t *testing.T, repo, content string) {
	t.Helper()
	require.NoError(t, os.WriteFile(filepath.Join(repo, ".zap"), []byte(content), 0o644))
}

func byPath(p Plan) map[string]Item {
	m := map[string]Item{}
	for _, it := range p.Items {
		m[it.Path] = it
	}
	return m
}

func TestBuildNotOptedIn(t *testing.T) {
	f := newFixture(t)
	p, err := Build(t.Context(), gitx.Exec{}, f.repo, Options{Now: time.Now()})
	require.NoError(t, err)
	assert.False(t, p.OptedIn)
	require.NotEmpty(t, p.Items)
	for _, it := range p.Items {
		assert.Equal(t, Keep, it.Action, it.Path)
		assert.NotEmpty(t, it.Refusal, it.Path)
	}
	optIn(t, f.repo, "") // would-be candidates name the missing file once gates pass
	require.NoError(t, os.Remove(filepath.Join(f.repo, ".zap")))
	p, err = Build(t.Context(), gitx.Exec{}, f.repo, Options{Now: time.Now().Add(48 * time.Hour)})
	require.NoError(t, err)
	assert.Contains(t, byPath(p)[f.merged].Refusal, "zap init")
	_, err = Apply(t.Context(), gitx.Exec{}, p, ApplyOptions{Now: time.Now, Log: oplog.Log{Dir: t.TempDir()}})
	assert.Error(t, err, "apply refuses a repo without .zap")
}

func TestBuildAndApply(t *testing.T) {
	f := newFixture(t)
	optIn(t, f.repo, `min_age = "0"`)

	p, err := Build(t.Context(), gitx.Exec{}, f.repo, Options{Now: time.Now(), Cwd: f.repo})
	require.NoError(t, err)
	assert.True(t, p.OptedIn)
	assert.Equal(t, 1, p.ActiveCount, "wip is not a candidate")

	items := byPath(p)
	want := map[string]struct {
		action       Action
		deleteBranch bool
	}{
		f.merged:     {Remove, true},
		f.empty:      {Remove, true},
		f.dirty:      {Keep, true},
		f.locked:     {Keep, true},
		f.goneMerged: {Prune, true},
		f.goneOpen:   {Prune, false},
	}
	require.Len(t, items, len(want))
	for path, w := range want {
		it := items[path]
		assert.Equal(t, w.action, it.Action, "%s: %s", path, it.Refusal)
		assert.Equal(t, w.deleteBranch, it.DeleteBranch, "%s: %s", path, it.BranchNote)
	}
	assert.Contains(t, items[f.dirty].Refusal, "uncommitted")
	assert.Contains(t, items[f.locked].Refusal, "claude agent running")
	assert.Contains(t, items[f.goneOpen].BranchNote, "commits not in main")

	logDir := t.TempDir()
	results, err := Apply(t.Context(), gitx.Exec{}, p, ApplyOptions{Now: time.Now, Cwd: f.repo, Log: oplog.Log{Dir: logDir}})
	require.NoError(t, err)
	require.Len(t, results, 4)
	for _, r := range results {
		assert.Equal(t, Zapped, r.Outcome, "%s: %s", r.Path, r.Detail)
		assert.NotEmpty(t, r.BackupRef)
	}

	rep, err := gitx.ListRepo(t.Context(), gitx.Exec{}, f.repo)
	require.NoError(t, err)
	left := map[string]bool{}
	for _, w := range rep.Worktrees {
		left[w.Path] = true
	}
	for _, gone := range []string{f.merged, f.empty, f.goneMerged, f.goneOpen} {
		assert.False(t, left[gone], "%s should be unregistered", gone)
		assert.NoDirExists(t, gone)
	}
	for _, kept := range []string{f.dirty, f.locked, f.wip} {
		assert.True(t, left[kept], "%s must be kept", kept)
		assert.DirExists(t, kept)
	}

	branches := testkit.Git(t, f.repo, "branch", "--format=%(refname:short)")
	assert.NotContains(t, branches, "worktree-merged")
	assert.NotContains(t, branches, "gone-merged")
	assert.Contains(t, branches, "gone-open", "unmerged branch of a missing worktree is kept")

	backups := testkit.Git(t, f.repo, "for-each-ref", "--format=%(refname) %(objectname)", BackupPrefix)
	assert.Contains(t, backups, "/worktree-merged "+items[f.merged].Head)
	assert.Contains(t, backups, "/gone-open "+items[f.goneOpen].Head)

	entries, _, err := oplog.Log{Dir: logDir}.Read()
	require.NoError(t, err)
	assert.Len(t, entries, 4)
}

func TestApplySkipsWhatChanged(t *testing.T) {
	f := newFixture(t)
	optIn(t, f.repo, `min_age = "0"`)
	p, err := Build(t.Context(), gitx.Exec{}, f.repo, Options{Now: time.Now()})
	require.NoError(t, err)

	// An agent commits in the empty worktree after the plan was made.
	testkit.Commit(t, f.empty, "late.txt", "late\n", "late work")
	// Someone starts editing the merged one.
	testkit.Dirty(t, f.merged)

	results, err := Apply(t.Context(), gitx.Exec{}, p, ApplyOptions{Now: time.Now, Log: oplog.Log{Dir: t.TempDir()}})
	require.NoError(t, err)
	got := map[string]Result{}
	for _, r := range results {
		got[r.Path] = r
	}
	assert.Equal(t, Skipped, got[f.empty].Outcome)
	assert.Contains(t, got[f.empty].Detail, "HEAD moved")
	assert.Equal(t, Skipped, got[f.merged].Outcome)
	assert.DirExists(t, f.empty)
	assert.DirExists(t, f.merged)
	assert.Contains(t, testkit.Git(t, f.repo, "branch"), "worktree-empty")
}

func TestDefaultMinAgeKeepsFreshWorktrees(t *testing.T) {
	f := newFixture(t)
	optIn(t, f.repo, "")
	p, err := Build(t.Context(), gitx.Exec{}, f.repo, Options{Now: time.Now()})
	require.NoError(t, err)
	for _, it := range p.Items {
		assert.Equal(t, Keep, it.Action, it.Path)
		if it.Status != model.StatusMissing && it.Path != f.dirty && it.Path != f.locked {
			assert.Contains(t, it.Refusal, "min_age is 1d", it.Path)
		}
	}
	zap, keep := p.Counts()
	assert.Zero(t, zap)
	assert.Equal(t, len(p.Items), keep)
}

func TestWorktreeInUseIsKept(t *testing.T) {
	f := newFixture(t)
	optIn(t, f.repo, `min_age = "0"`)
	// Something else (not zap) is working inside the merged worktree.
	pid := testkit.Git(t, f.merged, "-c", "alias.bg=!sleep 30 >/dev/null 2>&1 & echo $!", "bg")
	t.Cleanup(func() { _ = exec.Command("kill", pid).Run() })

	p, err := Build(t.Context(), gitx.Exec{}, f.repo, Options{Now: time.Now()})
	require.NoError(t, err)
	it := byPath(p)[f.merged]
	assert.Equal(t, Keep, it.Action)
	assert.Contains(t, it.Refusal, "in use by sleep (pid "+pid+")")
	assert.Equal(t, Remove, byPath(p)[f.empty].Action, "other worktrees are unaffected")
}

func TestIgnoredSecretsAndHiddenChangesKeepWorktrees(t *testing.T) {
	repo := testkit.NewRepo(t)
	testkit.Commit(t, repo, ".gitignore", ".env\nnode_modules/\n", "ignore")
	secret := mergedWT(t, repo, ".worktrees/secret", "secret")
	deps := mergedWT(t, repo, ".worktrees/deps", "deps")
	hidden := mergedWT(t, repo, ".worktrees/hidden", "hidden")
	require.NoError(t, os.WriteFile(filepath.Join(secret, ".env"), []byte("TOKEN=x\n"), 0o600))
	require.NoError(t, os.MkdirAll(filepath.Join(deps, "node_modules", "pkg"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(deps, "node_modules", "pkg", "i.js"), []byte("x"), 0o644))
	testkit.Git(t, hidden, "update-index", "--assume-unchanged", "hidden.txt")
	require.NoError(t, os.WriteFile(filepath.Join(hidden, "hidden.txt"), []byte("edited but invisible\n"), 0o644))
	optIn(t, repo, `min_age = "0"`)

	p, err := Build(t.Context(), gitx.Exec{}, repo, Options{Now: time.Now()})
	require.NoError(t, err)
	items := byPath(p)
	assert.Equal(t, Keep, items[secret].Action)
	assert.Contains(t, items[secret].Refusal, "holds ignored .env")
	assert.Equal(t, Remove, items[deps].Action, "rebuildable dependencies do not block removal: %s", items[deps].Refusal)
	assert.Equal(t, Keep, items[hidden].Action, "status looks clean, but a change is hidden")
	assert.Contains(t, items[hidden].Refusal, "assume-unchanged")
}

func TestStaleLockReleasedOnlyWhenAsked(t *testing.T) {
	repo := testkit.NewRepo(t)
	wt := mergedWT(t, repo, ".claude/worktrees/crashed", "worktree-crashed")
	gone := exec.Command("true")
	require.NoError(t, gone.Run())
	reason := fmt.Sprintf("claude agent agent-1 (pid %d)", gone.Process.Pid)
	testkit.Git(t, repo, "worktree", "lock", "--reason", reason, wt)
	optIn(t, repo, `min_age = "0"`)

	p, err := Build(t.Context(), gitx.Exec{}, repo, Options{Now: time.Now()})
	require.NoError(t, err)
	assert.Equal(t, Keep, byPath(p)[wt].Action)
	assert.Contains(t, byPath(p)[wt].Refusal, "--unlock-stale")

	p, err = Build(t.Context(), gitx.Exec{}, repo, Options{Now: time.Now(), UnlockStale: true})
	require.NoError(t, err)
	it := byPath(p)[wt]
	require.Equal(t, Remove, it.Action, it.Refusal)
	assert.Equal(t, "release lock, remove worktree, delete branch", it.Describe())

	res, err := Apply(t.Context(), gitx.Exec{}, p, ApplyOptions{Now: time.Now, Log: oplog.Log{Dir: t.TempDir()}})
	require.NoError(t, err)
	require.Len(t, res, 1)
	assert.Equal(t, Zapped, res[0].Outcome, res[0].Detail)
	assert.NoDirExists(t, wt)
}

func TestIdleIsOptionalAndKeepsItsBranch(t *testing.T) {
	repo := testkit.NewRepo(t)
	wip := testkit.AddWorktree(t, repo, ".worktrees/wip", "wip")
	testkit.Commit(t, wip, "w.txt", "w\n", "unmerged work")
	optIn(t, repo, "rules = [\"merged\", \"idle\"]\nmin_age = \"0\"\nidle_after = \"30d\"\n")
	later := time.Now().Add(40 * 24 * time.Hour)

	p, err := Build(t.Context(), gitx.Exec{}, repo, Options{Now: time.Now()})
	require.NoError(t, err)
	assert.Empty(t, p.Items, "not idle yet")

	p, err = Build(t.Context(), gitx.Exec{}, repo, Options{Now: later})
	require.NoError(t, err)
	it := byPath(p)[wip]
	assert.Equal(t, model.StatusIdle, it.Status)
	assert.Equal(t, Keep, it.Action, "clean never removes idle work on its own")
	assert.True(t, it.Optional)
	assert.True(t, it.Eligible)
	assert.False(t, it.DeleteBranch, "unmerged commits stay on the branch")

	// As if picked by hand in the picker.
	p.Items[0].Action = Remove
	res, err := Apply(t.Context(), gitx.Exec{}, p, ApplyOptions{Now: func() time.Time { return later }, Log: oplog.Log{Dir: t.TempDir()}})
	require.NoError(t, err)
	require.Equal(t, Zapped, res[0].Outcome, res[0].Detail)
	assert.NoDirExists(t, wip)
	assert.Contains(t, testkit.Git(t, repo, "branch"), "wip")
}

func TestProcessesListedOnlyForCandidates(t *testing.T) {
	calls := 0
	list := func(context.Context) ([]procs.Proc, error) { calls++; return nil, nil }

	quiet := testkit.NewRepo(t) // no linked worktrees
	_, err := Build(t.Context(), gitx.Exec{}, quiet, Options{Now: time.Now(), Procs: list})
	require.NoError(t, err)
	assert.Zero(t, calls, "no candidates, no process listing")

	f := newFixture(t)
	_, err = Build(t.Context(), gitx.Exec{}, f.repo, Options{Now: time.Now(), Procs: list})
	require.NoError(t, err)
	assert.Equal(t, 1, calls, "one listing for the whole repository")
}

func TestSharedProcsListsOnce(t *testing.T) {
	shared := SharedProcs()
	a, errA := shared(t.Context())
	b, errB := shared(t.Context())
	assert.Equal(t, errA, errB)
	assert.Equal(t, len(a), len(b))
}

func TestFinishedAgentLockReleasedOnlyWhenAsked(t *testing.T) {
	repo := testkit.NewRepo(t)
	wt := mergedWT(t, repo, ".claude/worktrees/agent-a1b2", "worktree-agent-a1b2")
	// The lock's pid is alive (this test), as with Claude Code's helper process.
	testkit.Git(t, repo, "worktree", "lock", "--reason", fmt.Sprintf("claude agent agent-a1b2 (pid %d)", os.Getpid()), wt)
	optIn(t, repo, `min_age = "0"`)
	home := t.TempDir()
	meta := filepath.Join(home, ".claude", "projects", "x", "s1", "subagents", "agent-a1b2.meta.json")
	require.NoError(t, os.MkdirAll(filepath.Dir(meta), 0o755))
	write := func(finished bool) {
		body := fmt.Sprintf(`{"description":"Build the thing","worktreePath":%q,"finished":%t}`, wt, finished)
		require.NoError(t, os.WriteFile(meta, []byte(body), 0o644))
	}

	write(false)
	p, err := Build(t.Context(), gitx.Exec{}, repo, Options{Now: time.Now(), Home: home, UnlockFinished: true})
	require.NoError(t, err)
	assert.Equal(t, Keep, byPath(p)[wt].Action, "an agent that has not finished keeps its lock")
	assert.NotContains(t, byPath(p)[wt].Refusal, "--unlock-finished")

	write(true)
	p, err = Build(t.Context(), gitx.Exec{}, repo, Options{Now: time.Now(), Home: home})
	require.NoError(t, err)
	assert.Equal(t, Keep, byPath(p)[wt].Action, "never without being asked")
	assert.Contains(t, byPath(p)[wt].Refusal, "--unlock-finished")
	require.NotNil(t, byPath(p)[wt].Origin)
	assert.Equal(t, "Build the thing", byPath(p)[wt].Origin.Task)

	p, err = Build(t.Context(), gitx.Exec{}, repo, Options{Now: time.Now(), Home: home, UnlockFinished: true})
	require.NoError(t, err)
	it := byPath(p)[wt]
	require.Equal(t, Remove, it.Action, it.Refusal)
	assert.True(t, it.Unlock)

	write(false) // the agent's record changed after the plan: apply checks it again
	res, err := Apply(t.Context(), gitx.Exec{}, p, ApplyOptions{Now: time.Now, Log: oplog.Log{Dir: t.TempDir()}})
	require.NoError(t, err)
	require.Len(t, res, 1)
	assert.Equal(t, Skipped, res[0].Outcome)
	assert.DirExists(t, wt)

	write(true)
	res, err = Apply(t.Context(), gitx.Exec{}, p, ApplyOptions{Now: time.Now, Log: oplog.Log{Dir: t.TempDir()}})
	require.NoError(t, err)
	assert.Equal(t, Zapped, res[0].Outcome, res[0].Detail)
	assert.NoDirExists(t, wt)
}
