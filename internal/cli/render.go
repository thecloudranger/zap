package cli

import (
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"sync"
	"text/tabwriter"
	"time"

	"github.com/thecloudranger/zap/internal/model"
	"github.com/thecloudranger/zap/internal/policy"
	"github.com/thecloudranger/zap/internal/sizer"
)

func renderScan(w io.Writer, res ScanResult, home string, now time.Time) error {
	for _, warn := range res.Warnings {
		_, _ = fmt.Fprintf(w, "warning: %s\n", warn)
	}
	if len(res.Warnings) > 0 {
		_, _ = fmt.Fprintln(w)
	}
	shown := 0
	for _, rep := range res.Repos {
		linked := linkedOf(rep)
		if res.All && len(linked) == 0 {
			continue // machine-wide: only repositories that have worktrees
		}
		shown++
		for _, warn := range rep.Warnings {
			_, _ = fmt.Fprintf(w, "warning: %s\n", warn)
		}
		_, _ = fmt.Fprintf(w, "%s  ·  %d linked worktree%s  ·  target %s\n\n",
			tildify(rep.Root, home), len(linked), plural(len(linked)), rep.Target.Name)
		if len(linked) == 0 {
			continue
		}
		tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
		_, _ = fmt.Fprintln(tw, "  WORKTREE\tBRANCH\tAGENT\tSTATUS\tSIZE\tDEPS\tCOMMIT\tAGE\tACTIVE\tNOTES")
		for _, a := range linked {
			size, deps := "-", "-"
			if u := a.Facts.Size; u != nil {
				size, deps = sizer.Human(u.Total), sizer.Human(u.Deps)
			}
			_, _ = fmt.Fprintf(tw, "  %s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n",
				relTo(a.Path, rep.Root, home), branchLabel(a.Worktree), dash(a.Agent), a.Verdict.Status,
				size, deps, ago(now, a.Facts.LastCommit), ago(now, a.Facts.Created), ago(now, a.Facts.LastActivity), notes(a))
		}
		if err := tw.Flush(); err != nil {
			return err
		}
		line := summaryLine(linked)
		if total, done, ok := usage([]model.RepoReport{rep}); ok {
			line += fmt.Sprintf("  ·  %s, %s merged or empty", sizer.Human(total), sizer.Human(done))
		}
		_, _ = fmt.Fprintln(w, "\n"+line+"\n")
	}
	if res.All {
		_, _ = fmt.Fprintf(w, "Scanned %d repositor%s in %s; %d with linked worktrees. Roots: zap roots\n",
			res.Scanned, pluralY(res.Scanned), res.Elapsed.Round(100*time.Millisecond), shown)
		if total, done, measured := usage(res.Repos); measured {
			_, _ = fmt.Fprintf(w, "Linked worktrees use about %s; %s of that is in merged or empty ones.\n",
				sizer.Human(total), sizer.Human(done))
		}
		if res.Leftovers > 0 {
			_, _ = fmt.Fprintf(w, "Agent temp files and transcripts use %s more; see zap map.\n", sizer.Human(res.Leftovers))
		}
		if res.Total > 0 {
			_, _ = fmt.Fprintf(w, "The disk has %s free of %s.\n", sizer.Human(int64(res.Free)), sizer.Human(int64(res.Total)))
		}
	}
	renderNextStep(w, res, home)
	return nil
}

// renderNextStep ends a scan with what would happen to the worktrees zap could remove:
// how many may go now, and why the others would stay (no .zap file, a lock).
func renderNextStep(w io.Writer, res ScanResult, home string) {
	var ready, locked int
	var notIn []string
	for _, rep := range res.Repos {
		in := res.OptedIn[rep.Root]
		pol := policy.Defaults()
		if in {
			if p, _, err := policy.LoadRepo(rep.Root); err == nil {
				pol = p
			}
		}
		n := 0
		for _, a := range linkedOf(rep) {
			if !pol.Allows(a.Verdict.Status) {
				continue
			}
			n++
			switch {
			case a.Locked:
				locked++
			case in:
				ready++
			}
		}
		if n > 0 && !in {
			notIn = append(notIn, tildify(rep.Root, home))
		}
	}
	if ready == 0 && locked == 0 && len(notIn) == 0 {
		return
	}
	all := ""
	if res.All {
		all = " --all"
	}
	if res.All {
		_, _ = fmt.Fprintln(w)
	}
	if ready > 0 {
		_, _ = fmt.Fprintf(w, "%d can go if they pass the safety checks: run `zap` to choose, or `zap clean%s --dry-run` to preview.\n", ready, all)
	}
	var why []string
	if locked > 0 {
		why = append(why, fmt.Sprintf("%d %s locked by an agent (zap leaves a lock alone while its process runs)", locked, isAre(locked)))
	}
	switch {
	case len(notIn) == 1:
		why = append(why, fmt.Sprintf("%s has no .zap file (run `zap init` in it to allow cleaning)", notIn[0]))
	case len(notIn) > 1:
		why = append(why, fmt.Sprintf("%d repositories have no .zap file (run `zap init` in each to allow cleaning)", len(notIn)))
	}
	if len(why) > 0 {
		lead := "Nothing can be deleted yet: "
		if ready > 0 {
			lead = "The rest stay for now: "
		}
		_, _ = fmt.Fprintln(w, lead+strings.Join(why, "; ")+".")
	}
}

func isAre(n int) string {
	if n == 1 {
		return "is"
	}
	return "are"
}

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
