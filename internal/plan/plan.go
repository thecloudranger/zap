// Package plan decides what `zap clean` will do (Build) and does it (Apply).
// The same Plan drives --dry-run, --json and the real run, so a preview cannot
// drift from what actually happens.
package plan

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/thecloudranger/zap/internal/gitx"
	"github.com/thecloudranger/zap/internal/inspect"
	"github.com/thecloudranger/zap/internal/model"
	"github.com/thecloudranger/zap/internal/origin"
	"github.com/thecloudranger/zap/internal/policy"
	"github.com/thecloudranger/zap/internal/procs"
	"github.com/thecloudranger/zap/internal/safety"
	"github.com/thecloudranger/zap/internal/sizer"
	"github.com/thecloudranger/zap/internal/verdict"
)

// Action is what happens to one candidate.
type Action string

// Actions.
const (
	Remove Action = "remove" // git worktree remove
	Prune  Action = "prune"  // folder already gone: unregister only
	Keep   Action = "keep"   // refused by a gate or not opted in
)

// Item is one candidate worktree: its status is listed in the repo's rules.
type Item struct {
	Path         string              `json:"path"`
	Branch       string              `json:"branch,omitempty"`
	Head         string              `json:"head"`
	Status       model.Status        `json:"status"`
	Reason       string              `json:"reason"`
	Action       Action              `json:"action"`
	DeleteBranch bool                `json:"deleteBranch"`
	BranchNote   string              `json:"branchNote,omitempty"`
	Refusal      string              `json:"refusal,omitempty"` // why it is kept
	KeptBy       string              `json:"keptBy,omitempty"`  // gate name, KeptNotOptedIn or KeptIdle
	Eligible     bool                `json:"eligible"`          // passed every safety gate
	Gates        []model.CheckResult `json:"gates"`
	Size         *model.Usage        `json:"size,omitempty"`
	LastCommit   time.Time           `json:"lastCommit,omitzero"`
	Unlock       bool                `json:"unlock,omitempty"` // release a stale lock first
	Origin       *model.Origin       `json:"origin,omitempty"` // the agent session that made it, when known
	// Optional items (idle) are kept unless a person selects them in the picker.
	Optional bool `json:"optional,omitempty"`
}

// Plan is everything clean would do in one repository.
type Plan struct {
	Repo        string       `json:"repo"`
	CommonDir   string       `json:"-"`
	Target      model.Target `json:"target"`
	OptedIn     bool         `json:"optedIn"`
	Policy      policy.Repo  `json:"policy"`
	Items       []Item       `json:"items"`
	ActiveCount int          `json:"activeCount"` // worktrees that are not candidates at all
	Warnings    []string     `json:"warnings,omitempty"`
	UnlockStale bool         `json:"unlockStale,omitempty"`
	// UnlockFinished releases locks held for Claude Code agents that reported finished.
	UnlockFinished bool   `json:"unlockFinished,omitempty"`
	Home           string `json:"-"` // where agents keep their session files
}

// Options control Build.
type Options struct {
	Target string // overrides .zap target
	Fetch  bool   // fetch remotes before deciding
	Sizer  *sizer.Counter
	Now    time.Time
	Cwd    string
	Gates  []safety.Gate // nil means safety.Default()
	// Procs lists running processes; nil means procs.List.
	Procs func(context.Context) ([]procs.Proc, error)
	// UnlockStale releases locks whose recorded pid is no longer running.
	UnlockStale bool
	// UnlockFinished releases locks held for Claude Code agents that reported finished.
	UnlockFinished bool
	// Home is the user's home folder, where agents keep their session files; empty skips
	// looking up which session made each worktree.
	Home string
	GH   gitx.Runner // the gh CLI for the pull request check; nil skips it
}

// Build inspects the repository containing dir and plans its cleanup.
func Build(ctx context.Context, git gitx.Runner, dir string, opt Options) (Plan, error) {
	repo, err := gitx.ListRepo(ctx, git, dir)
	if err != nil {
		return Plan{}, err
	}
	pol, found, err := policy.LoadRepo(repo.Root)
	if err != nil {
		return Plan{}, err
	}
	if !found {
		pol = policy.Defaults()
	}
	target := opt.Target
	if target == "" {
		target = pol.Target
	}
	rep, err := inspect.Repo(ctx, git, repo.Root, inspect.Options{Target: target, Fetch: opt.Fetch, Sizer: opt.Sizer, GH: opt.GH})
	if err != nil {
		return Plan{}, err
	}
	gates := opt.Gates
	if gates == nil {
		gates = safety.Default()
	}
	p := Plan{Repo: rep.Root, CommonDir: rep.CommonDir, Target: rep.Target, OptedIn: found, Policy: pol, Warnings: rep.Warnings, UnlockStale: opt.UnlockStale,
		UnlockFinished: opt.UnlockFinished, Home: opt.Home}
	// Processes are listed only when a worktree is a candidate: most repositories have
	// none, and listing them (lsof on macOS) costs about half a second. zap's own git
	// processes are excluded by List, so listing after the inspection is safe.
	var running *safety.Procs
	for _, a := range rep.Worktrees {
		if a.Main {
			continue
		}
		markIdle(&a, pol, opt.Now)
		addOrigin(&a, opt.Home, rep.Root)
		if !pol.Allows(a.Verdict.Status) {
			p.ActiveCount++
			continue
		}
		if running == nil {
			running = snapshot(ctx, opt.Procs)
		}
		p.Items = append(p.Items, planItem(ctx, git, rep, a, pol, gates, found, opt, running))
	}
	return p, nil
}

// markIdle relabels an active worktree as idle when the repository's rules include
// "idle" and it has been untouched for longer than idle_after.
func markIdle(a *model.Assessment, pol policy.Repo, now time.Time) {
	last := a.Facts.LastActivity
	if a.Verdict.Status != model.StatusActive || !pol.Allows(model.StatusIdle) || last.IsZero() {
		return
	}
	after := time.Duration(pol.IdleAfter)
	if age := now.Sub(last); age >= after {
		a.Verdict.Status = model.StatusIdle
		a.Verdict.Reason = fmt.Sprintf("unmerged, untouched for %s (idle_after %s)",
			policy.FormatDuration(age.Truncate(time.Hour)), policy.FormatDuration(after))
	}
}

// addOrigin names the Claude Code session behind a Claude worktree, when home is known.
func addOrigin(a *model.Assessment, home, root string) {
	if home != "" && a.Agent == "claude" {
		a.Origin = origin.Claude(home, root, a.Path)
	}
}

// SharedProcs returns a process lister that runs once and hands every caller the same
// list, for planning many repositories in one run. Apply still lists processes afresh.
func SharedProcs() func(context.Context) ([]procs.Proc, error) {
	var (
		once sync.Once
		ps   []procs.Proc
		err  error
	)
	return func(ctx context.Context) ([]procs.Proc, error) {
		once.Do(func() { ps, err = procs.List(ctx) })
		return ps, err
	}
}

// snapshot lists running processes once for a whole plan.
func snapshot(ctx context.Context, list func(context.Context) ([]procs.Proc, error)) *safety.Procs {
	if list == nil {
		list = procs.List
	}
	ps, err := list(ctx)
	return &safety.Procs{List: ps, Err: err}
}

func planItem(ctx context.Context, git gitx.Runner, rep model.RepoReport, a model.Assessment, pol policy.Repo, gates []safety.Gate, optedIn bool, opt Options, running *safety.Procs) Item {
	it := Item{Path: a.Path, Branch: a.Branch, Head: a.Head, Status: a.Verdict.Status, Reason: a.Verdict.Reason, Size: a.Facts.Size, LastCommit: a.Facts.LastCommit, Origin: a.Origin}
	results, ok := safety.Evaluate(&safety.Subject{A: a, Target: rep.Target, Policy: pol, Now: opt.Now, Cwd: opt.Cwd,
		Procs: running, UnlockStale: opt.UnlockStale, UnlockFinished: opt.UnlockFinished}, gates)
	it.Gates, it.Eligible = results, ok
	switch {
	case !ok:
		it.Action = Keep
		it.KeptBy, it.Refusal = firstFailure(results)
	case !optedIn:
		it.Action, it.KeptBy = Keep, KeptNotOptedIn
		it.Refusal = "no " + policy.FileName + " in this repo (run `zap init` to opt in)"
	case a.Verdict.Status == model.StatusIdle:
		it.Action, it.Optional, it.KeptBy = Keep, true, KeptIdle
		it.Refusal = "idle: unmerged work is only removed when picked in `zap`"
	case a.Prunable:
		it.Action = Prune
	default:
		it.Action = Remove
	}
	it.Unlock = it.Action != Keep && a.Locked
	it.DeleteBranch, it.BranchNote = branchDecision(ctx, git, opt.GH, rep, a, pol)
	return it
}

// firstFailure names the first gate that refused, and its detail.
func firstFailure(rs []model.CheckResult) (gate, detail string) {
	for _, r := range rs {
		if r.Outcome != model.Pass && r.Outcome != model.Skipped {
			return r.Check, r.Detail
		}
	}
	return "", "refused"
}

// branchDecision deletes a branch only when its work is provably safe: the status
// already says so (merged, empty), or, for a missing worktree, a merge check matches.
func branchDecision(ctx context.Context, git, gh gitx.Runner, rep model.RepoReport, a model.Assessment, pol policy.Repo) (bool, string) {
	switch {
	case a.Branch == "":
		return false, ""
	case pol.DeleteBranch == nil || !*pol.DeleteBranch:
		return false, "kept: delete_branch = false"
	case a.Verdict.Status == model.StatusMerged || a.Verdict.Status == model.StatusEmpty:
		return true, ""
	}
	s := &verdict.Subject{Git: git, GH: gh, Repo: model.Repo{Root: rep.Root}, WT: a.Worktree, Target: rep.Target}
	s.WT.Prunable = false // judge the branch, not the folder
	v := verdict.Evaluate(ctx, s, verdict.MergeRules(), false)
	if v.Status == model.StatusMerged || v.Status == model.StatusEmpty {
		return true, ""
	}
	return false, fmt.Sprintf("kept: branch has commits not in %s", rep.Target.Name)
}

// Reclaimable is the measured disk use of the worktrees the plan would remove.
func (p Plan) Reclaimable() int64 {
	var n int64
	for _, it := range p.Items {
		if it.Action != Keep && it.Size != nil {
			n += it.Size.Total
		}
	}
	return n
}

// Counts summarizes a plan.
func (p Plan) Counts() (zap, keep int) {
	for _, it := range p.Items {
		if it.Action == Keep {
			keep++
		} else {
			zap++
		}
	}
	return zap, keep
}

// Describe says what removing the item does, e.g. "remove worktree, delete branch".
func (it Item) Describe() string {
	s := "remove worktree"
	if it.Action == Prune {
		s = "unregister (folder already gone)"
	}
	if it.Unlock {
		s = "release lock, " + s
	}
	switch {
	case it.DeleteBranch:
		s += ", delete branch"
	case it.BranchNote != "":
		s += ", branch " + it.BranchNote
	}
	return s
}
