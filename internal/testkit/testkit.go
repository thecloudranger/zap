// Package testkit builds real git fixture repositories for tests. Every helper runs git
// with an isolated, fixed environment so results never depend on the developer's config.
package testkit

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Env is the hermetic git environment used by fixtures and by e2e runs of the binary.
func Env(home string) []string {
	keep := []string{}
	for _, kv := range os.Environ() {
		k, _, _ := strings.Cut(kv, "=")
		if k == "PATH" || k == "TMPDIR" {
			keep = append(keep, kv)
		}
	}
	return append(keep,
		"HOME="+home,
		"ZAP_AGENT_TMP="+filepath.Join(home, "tmp"), // never the machine's own /tmp agent files
		"XDG_CONFIG_HOME="+filepath.Join(home, ".config"),
		"XDG_STATE_HOME="+filepath.Join(home, ".local", "state"),
		"GIT_CONFIG_GLOBAL=/dev/null",
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_AUTHOR_NAME=zap-test", "GIT_AUTHOR_EMAIL=zap@test.invalid",
		"GIT_COMMITTER_NAME=zap-test", "GIT_COMMITTER_EMAIL=zap@test.invalid",
		"GIT_AUTHOR_DATE=2026-01-01T00:00:00Z", "GIT_COMMITTER_DATE=2026-01-01T00:00:00Z",
	)
}

// TempDir returns t.TempDir with symlinks resolved, because git reports real paths
// (on macOS /var is a symlink to /private/var).
func TempDir(t testing.TB) string {
	t.Helper()
	d, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// Git runs git in dir and returns trimmed stdout, failing the test on error.
func Git(t testing.TB, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = Env(dir)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return strings.TrimSpace(string(out))
}

// NewRepo creates a repository on branch main with one commit and returns its path.
func NewRepo(t testing.TB) string {
	t.Helper()
	dir := filepath.Join(TempDir(t), "repo")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	Git(t, dir, "init", "-q", "-b", "main")
	Commit(t, dir, "README.md", "fixture\n", "initial")
	return dir
}

// Commit writes file with content in dir and commits it.
func Commit(t testing.TB, dir, file, content, msg string) {
	t.Helper()
	p := filepath.Join(dir, file)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	Git(t, dir, "add", "--", file)
	Git(t, dir, "commit", "-q", "-m", msg)
}

// AddWorktree creates branch at repo/<rel> as a linked worktree and returns its path.
// Use rel like ".claude/worktrees/x" to mimic an agent layout.
func AddWorktree(t testing.TB, repo, rel, branch string) string {
	t.Helper()
	p := filepath.Join(repo, rel)
	Git(t, repo, "worktree", "add", "-q", "-b", branch, p)
	return p
}

// MergeFF fast-forwards main in repo to branch.
func MergeFF(t testing.TB, repo, branch string) {
	t.Helper()
	Git(t, repo, "merge", "-q", "--ff-only", branch)
}

// MergeCommit merges branch into main in repo with a merge commit.
func MergeCommit(t testing.TB, repo, branch string) {
	t.Helper()
	Git(t, repo, "merge", "-q", "--no-ff", "-m", "Merge "+branch, branch)
}

// Dirty adds an untracked file to the worktree.
func Dirty(t testing.TB, wt string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(wt, "scratch.txt"), []byte("wip\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

// AddOrigin creates a bare "remote" next to repo, pushes main and sets origin/HEAD,
// so the repo looks like a GitHub clone. It returns the bare repo path.
func AddOrigin(t testing.TB, repo string) string {
	t.Helper()
	bare := filepath.Join(filepath.Dir(repo), "origin.git")
	Git(t, filepath.Dir(repo), "init", "-q", "--bare", "-b", "main", bare)
	Git(t, repo, "remote", "add", "origin", bare)
	Git(t, repo, "push", "-q", "-u", "origin", "main")
	Git(t, repo, "remote", "set-head", "origin", "main")
	return bare
}

// MergeOnRemote fast-forwards origin's main to branch (like merging a PR on GitHub)
// and fetches, leaving the local main behind.
func MergeOnRemote(t testing.TB, repo, branch string) {
	t.Helper()
	Git(t, repo, "push", "-q", "origin", branch+":main")
	Git(t, repo, "fetch", "-q", "origin")
}

// SquashMerge lands branch on main as one new commit, the way GitHub's
// "Squash and merge" does.
func SquashMerge(t testing.TB, repo, branch string) {
	t.Helper()
	Git(t, repo, "merge", "-q", "--squash", branch)
	Git(t, repo, "commit", "-q", "-m", "Squashed "+branch)
}

// RebaseMerge replays branch's commits onto main as new commits, the way GitHub's
// "Rebase and merge" does when main has moved on.
func RebaseMerge(t testing.TB, repo, branch string) {
	t.Helper()
	Git(t, repo, "cherry-pick", "--allow-empty", "main.."+branch)
}

// PushTracking pushes branch from repo to origin and sets it as upstream.
func PushTracking(t testing.TB, repo, branch string) {
	t.Helper()
	Git(t, repo, "push", "-q", "-u", "origin", branch)
}

// DeleteRemoteBranch deletes branch on origin, as GitHub does after a merge.
func DeleteRemoteBranch(t testing.TB, repo, branch string) {
	t.Helper()
	Git(t, repo, "push", "-q", "origin", "--delete", branch)
}
