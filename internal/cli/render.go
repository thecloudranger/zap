package cli

import (
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/thecloudranger/zap/internal/model"
)

// usage sums measured linked-worktree sizes: all of them, and the merged or empty ones.
func usage(reps []model.RepoReport) (total, done int64, measured bool) {
	for _, rep := range reps {
		for _, a := range rep.Worktrees {
			if a.Main || a.Facts.Size == nil {
				continue
			}
			measured = true
			total += a.Facts.Size.Total
			if a.Verdict.Status == model.StatusMerged || a.Verdict.Status == model.StatusEmpty {
				done += a.Facts.Size.Total
			}
		}
	}
	return total, done, measured
}

func pluralY(n int) string {
	if n == 1 {
		return "y"
	}
	return "ies"
}

func linkedOf(rep model.RepoReport) []model.Assessment {
	out := make([]model.Assessment, 0, len(rep.Worktrees))
	for _, a := range rep.Worktrees {
		if !a.Main {
			out = append(out, a)
		}
	}
	return out
}

func summaryLine(as []model.Assessment) string {
	counts := map[model.Status]int{}
	for _, a := range as {
		counts[a.Verdict.Status]++
	}
	var parts []string
	for _, s := range []model.Status{model.StatusMerged, model.StatusEmpty, model.StatusGone, model.StatusMissing, model.StatusActive} {
		if counts[s] > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", counts[s], s))
		}
	}
	return strings.Join(parts, " · ")
}

func notes(a model.Assessment) string {
	var s []string
	if a.Locked {
		s = append(s, "locked")
	}
	if a.Facts.Dirty {
		s = append(s, fmt.Sprintf("dirty(%d)", a.Facts.Changes))
	}
	if a.Detached {
		s = append(s, "detached")
	}
	if len(a.Errors) > 0 {
		s = append(s, "errors")
	}
	if len(s) == 0 {
		return "-"
	}
	return strings.Join(s, ",")
}

func branchLabel(wt model.Worktree) string {
	switch {
	case wt.Branch != "":
		return wt.Branch
	case wt.Detached:
		return short(wt.Head)
	default:
		return "-"
	}
}

// ago renders a coarse, human age; zero times render as "-".
func ago(now, t time.Time) string {
	if t.IsZero() {
		return "-"
	}
	d := now.Sub(t)
	switch {
	case d < time.Minute:
		return "now"
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%dh", int(d.Hours()))
	case d < 14*24*time.Hour:
		return fmt.Sprintf("%dd", int(d.Hours()/24))
	case d < 10*7*24*time.Hour:
		return fmt.Sprintf("%dw", int(d.Hours()/(24*7)))
	default:
		return fmt.Sprintf("%dmo", int(d.Hours()/(24*30)))
	}
}

func short(sha string) string {
	if len(sha) > 7 {
		return sha[:7]
	}
	return sha
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}

// relTo shows worktrees inside the repo relative to it, others with ~ for home.
func relTo(p, root, home string) string {
	if rel, err := filepath.Rel(root, p); err == nil && !strings.HasPrefix(rel, "..") {
		return rel
	}
	return tildify(p, home)
}

// tildify shows p as ~/... when it is under home. git reports resolved paths, so a
// home reached through a symlink (macOS /tmp is /private/tmp) is matched both ways.
func tildify(p, home string) string {
	if home == "" {
		return p
	}
	for _, h := range homeForms(home) {
		if p == h {
			return "~"
		}
		if rest, ok := strings.CutPrefix(p, h+string(filepath.Separator)); ok {
			return filepath.Join("~", rest)
		}
	}
	return p
}

var resolvedHomes sync.Map // home -> its path with symlinks resolved

func homeForms(home string) []string {
	r, ok := resolvedHomes.Load(home)
	if !ok {
		real, err := filepath.EvalSymlinks(home)
		if err != nil {
			real = home
		}
		r, _ = resolvedHomes.LoadOrStore(home, real)
	}
	if real := r.(string); real != home {
		return []string{home, real}
	}
	return []string{home}
}
