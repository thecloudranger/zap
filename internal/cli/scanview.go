package cli

import (
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/thecloudranger/zap/internal/model"
	"github.com/thecloudranger/zap/internal/policy"
	"github.com/thecloudranger/zap/internal/safety"
	"github.com/thecloudranger/zap/internal/sizer"
)

// Colours for scan output; the words carry the meaning, so it reads the same without them.
const (
	colDone  = "#FFD21F" // merged, empty: work that already landed
	colWarn  = "#F38BA8" // gone, missing, locked, dirty
	colIdle  = "#FAB387"
	colFaint = "#7F849C"
)

func (p palette) tint(hex, s string) string {
	if !p.on || s == "" {
		return s
	}
	return lipgloss.NewStyle().Foreground(lipgloss.Color(hex)).Render(s)
}

// renderScan prints scan results fitted to cols: per repository a heading and a table of
// its worktrees (a single line when every one is in use, on a machine-wide scan), then
// the totals and what zap would do next.
func renderScan(w io.Writer, res ScanResult, home string, now time.Time, p palette, cols int) error {
	shown := 0
	for _, rep := range res.Repos {
		linked := linkedOf(rep)
		if len(linked) == 0 {
			if !res.All { // a single repository: say so and where the rest are
				_, _ = fmt.Fprintf(w, "%s has no linked worktrees.\n%s\n", tildify(rep.Root, home),
					p.faint("`zap scan --all` scans every repository under the scan roots (see `zap roots`)."))
			}
			continue
		}
		shown++
		renderRepo(w, rep, linked, res.All, home, now, p, cols)
	}
	if res.All {
		renderTotals(w, res, shown, p)
	}
	renderNextStep(w, res, home, p, cols)
	renderWarnings(w, res, home, p, cols)
	return nil
}

func renderRepo(w io.Writer, rep model.RepoReport, linked []model.Assessment, all bool, home string, now time.Time, p palette, cols int) {
	_, _ = fmt.Fprintf(w, "%s  %s\n", p.strong(tildify(rep.Root, home)),
		p.faint(fmt.Sprintf("%d linked worktree%s · target %s", len(linked), plural(len(linked)), rep.Target.Name)))
	base := sharedParent(linked, rep.Root, home)
	total, done, measured := usage([]model.RepoReport{rep})
	size := ""
	if measured {
		size = sizer.Human(total)
	}

	inUse := true
	for _, a := range linked {
		if a.Verdict.Status != model.StatusActive {
			inUse = false
		}
	}
	if all && inUse { // nothing to decide here: one line instead of a table
		line := fmt.Sprintf("  All %d in use", len(linked))
		if size != "" {
			line += ", " + size
		}
		_, _ = fmt.Fprintln(w, p.faint(line+". List them: zap scan "+tildify(rep.Root, home)))
		_, _ = fmt.Fprintln(w)
		return
	}

	if base != "" {
		_, _ = fmt.Fprintln(w, p.faint("  in "+tildify(base, home)))
	}
	t := scanTable(linked, rep.Root, base, home, now)
	t.fit(cols - 2)
	t.write(w, "  ", p, cols-2)
	line := summaryLine(linked)
	if size != "" {
		line += fmt.Sprintf("  ·  %s, %s merged or empty", size, sizer.Human(done))
	}
	_, _ = fmt.Fprintln(w, p.faint("  "+line))
	_, _ = fmt.Fprintln(w)
}

func renderTotals(w io.Writer, res ScanResult, shown int, p palette) {
	type kv struct{ k, v string }
	rows := []kv{{"Scanned", fmt.Sprintf("%d repositor%s in %s, %d with linked worktrees (zap roots)",
		res.Scanned, pluralY(res.Scanned), res.Elapsed.Round(100*time.Millisecond), shown)}}
	if total, done, measured := usage(res.Repos); measured {
		rows = append(rows, kv{"Worktrees", fmt.Sprintf("%s, %s of it merged or empty", sizer.Human(total), sizer.Human(done))})
	}
	if res.Leftovers > 0 {
		rows = append(rows, kv{"Agents", sizer.Human(res.Leftovers) + " more in temp files and transcripts (zap map)"})
	}
	if res.Total > 0 {
		rows = append(rows, kv{"Disk", fmt.Sprintf("%s free of %s", sizer.Human(int64(res.Free)), sizer.Human(int64(res.Total)))})
	}
	for _, r := range rows {
		_, _ = fmt.Fprintf(w, "%s  %s\n", p.faint(fmt.Sprintf("%-9s", r.k)), r.v)
	}
}

// renderNextStep ends a scan with what would happen to the worktrees zap could remove:
// how many may go, and why the others would stay (no .zap file, a lock).
func renderNextStep(w io.Writer, res ScanResult, home string, p palette, cols int) {
	var ready, locked, finished int
	var notIn []string
	for _, rep := range res.Repos {
		in := res.OptedIn[rep.Root]
		pol := policy.Defaults()
		if in {
			if got, _, err := policy.LoadRepo(rep.Root); err == nil {
				pol = got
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
				if safety.FinishedAgentLock(a) {
					finished++
				}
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
	if res.All {
		_, _ = fmt.Fprintln(w)
	}
	all := ""
	if res.All {
		all = " --all"
	}
	if ready > 0 {
		_, _ = fmt.Fprintf(w, "%s can go if they pass the safety checks: run %s to choose, or %s to preview.\n",
			p.tint(colDone, fmt.Sprintf("%d", ready)), p.strong("zap"), p.strong("zap clean"+all+" --dry-run"))
	}
	var why []string
	switch {
	case locked > 0 && finished == locked:
		why = append(why, fmt.Sprintf("%d %s locked, though Claude Code says %s agent%s finished; press u in %s, or add %s to %s, to release %s",
			locked, isAre(locked), theirIts(locked), plural(locked), p.strong("zap"), p.strong("--unlock-finished"), p.strong("zap clean"), itThem(locked)))
	case locked > 0:
		why = append(why, fmt.Sprintf("%d %s locked by an agent; zap leaves a lock alone while its process runs", locked, isAre(locked)))
	}
	switch {
	case len(notIn) == 1:
		why = append(why, fmt.Sprintf("%s has no .zap file; run %s in it to allow cleaning", notIn[0], p.strong("zap init")))
	case len(notIn) > 1:
		why = append(why, fmt.Sprintf("%d repositories have no .zap file; run %s in each to allow cleaning", len(notIn), p.strong("zap init")))
	}
	if len(why) == 0 {
		return
	}
	lead := "Nothing can be deleted yet:"
	if ready > 0 {
		lead = "The rest stay for now:"
	}
	_, _ = fmt.Fprintln(w, lead)
	for _, s := range why {
		for i, line := range wrap(s, max(30, cols-4)) {
			mark := "  " + p.faint("•") + " "
			if i > 0 {
				mark = "    "
			}
			_, _ = fmt.Fprintln(w, mark+line)
		}
	}
}

// renderWarnings lists what could not be read, last and quietly, each on one line.
func renderWarnings(w io.Writer, res ScanResult, home string, p palette, cols int) {
	var ws []string
	ws = append(ws, res.Warnings...)
	for _, rep := range res.Repos {
		for _, x := range rep.Warnings {
			ws = append(ws, tildify(rep.Root, home)+": "+x)
		}
	}
	if len(ws) == 0 {
		return
	}
	_, _ = fmt.Fprintln(w)
	for _, x := range ws {
		_, _ = fmt.Fprintln(w, p.faint(shorten("warning: "+compactWarning(x, home), max(40, cols))))
	}
}

// compactWarning drops the repeated path from "P: open P: reason" errors.
func compactWarning(s, home string) string {
	if path, rest, ok := strings.Cut(s, ": "); ok {
		for _, op := range []string{"open ", "lstat ", "stat ", "readdir "} {
			if reason, ok := strings.CutPrefix(rest, op+path+": "); ok {
				return "can't read " + tildify(path, home) + " (" + reason + ")"
			}
		}
		return tildify(path, home) + ": " + rest
	}
	return s
}

func itThem(n int) string {
	if n == 1 {
		return "it"
	}
	return "them"
}

func theirIts(n int) string {
	if n == 1 {
		return "its"
	}
	return "their"
}

func isAre(n int) string {
	if n == 1 {
		return "is"
	}
	return "are"
}

// table is a grid of cells with per-column alignment and a style per cell, fitted to a
// width by shortening the path and branch columns, then dropping the least useful ones.
type table struct {
	cols  []column
	style [][]string // colour per cell, "" for none
	sub   []string   // a quieter line under each row, "" for none
}

type column struct {
	head  string
	cells []string
	right bool // align right (sizes)
	fit   func(s string, n int) string
	min   int // narrowest a shortened column gets
	drop  int // dropped in this order when shortening is not enough; 0 never
}

func scanTable(linked []model.Assessment, root, base, home string, now time.Time) *table {
	cols := []column{
		{head: "WORKTREE", fit: fitName, min: 18},
		{head: "BRANCH", fit: func(s string, n int) string { return fit(s, n, true) }, min: 12},
		{head: "AGENT", drop: 4},
		{head: "STATUS"},
		{head: "SIZE", right: true},
		{head: "DEPS", right: true, drop: 2},
		{head: "COMMIT", drop: 3},
		{head: "AGE", drop: 1},
		{head: "ACTIVE"},
		{head: "NOTES"},
	}
	t := &table{}
	for _, a := range linked {
		size, deps := "-", "-"
		if u := a.Facts.Size; u != nil {
			size, deps = sizer.Human(u.Total), sizer.Human(u.Deps)
		}
		where := relTo(a.Path, root, home)
		if base != "" {
			where = relTo(a.Path, base, home)
		}
		branch := branchLabel(a.Worktree)
		if sameAsFolder(a.Branch, a.Path) {
			branch = "= folder"
		}
		vals := []string{where, branch, dash(a.Agent), string(a.Verdict.Status),
			size, deps, ago(now, a.Facts.LastCommit), ago(now, a.Facts.Created), ago(now, a.Facts.LastActivity), notes(a)}
		for i := range cols {
			cols[i].cells = append(cols[i].cells, vals[i])
		}
		st := make([]string, len(cols))
		switch a.Verdict.Status {
		case model.StatusMerged, model.StatusEmpty:
			st[3], st[4] = colDone, colDone
		case model.StatusGone, model.StatusMissing:
			st[3] = colWarn
		case model.StatusIdle:
			st[3] = colIdle
		case model.StatusActive:
			st[3] = colFaint
		}
		if a.Locked || a.Facts.Dirty { // reasons a clean would keep it
			st[9] = colWarn
		}
		if branch == "= folder" {
			st[1] = colFaint
		}
		t.style = append(t.style, st)
		t.sub = append(t.sub, originLine(a.Origin))
	}
	t.cols = cols
	t.dropEmpty("AGENT", "NOTES")
	return t
}

// dropEmpty removes the named columns when no row has anything in them.
func (t *table) dropEmpty(heads ...string) {
	for _, h := range heads {
		for j, c := range t.cols {
			if c.head != h || slices.ContainsFunc(c.cells, func(s string) bool { return s != "-" }) {
				continue
			}
			t.cols = append(t.cols[:j], t.cols[j+1:]...)
			for r := range t.style {
				t.style[r] = append(t.style[r][:j], t.style[r][j+1:]...)
			}
			break
		}
	}
}

func (c column) width() int {
	n := len([]rune(c.head))
	for _, s := range c.cells {
		n = max(n, len([]rune(s)))
	}
	return n
}

// fit makes a row at most room wide: it shortens the branch, drops the columns that
// matter least, shortens the path, and drops more, in that order, stopping once it fits.
func (t *table) fit(room int) {
	over := func() int {
		n := -2
		for _, c := range t.cols {
			n += c.width() + 2
		}
		return n - room
	}
	shrink := func(head string) {
		for j := range t.cols {
			c := &t.cols[j]
			if c.head != head || over() <= 0 {
				continue
			}
			target := max(c.min, c.width()-over())
			for k, s := range c.cells {
				c.cells[k] = c.fit(s, target)
			}
		}
	}
	drop := func(order int) {
		for j := range t.cols {
			if t.cols[j].drop == order && over() > 0 {
				t.cols = append(t.cols[:j], t.cols[j+1:]...)
				for r := range t.style {
					t.style[r] = append(t.style[r][:j], t.style[r][j+1:]...)
				}
				return
			}
		}
	}
	drop(1)
	drop(2)
	shrink("BRANCH")
	drop(3)
	shrink("WORKTREE")
	drop(4)
}

func (t *table) write(w io.Writer, indent string, p palette, room int) {
	widths := make([]int, len(t.cols))
	for i, c := range t.cols {
		widths[i] = c.width()
	}
	cell := func(s string, i int) string {
		pad := strings.Repeat(" ", widths[i]-len([]rune(s)))
		if i == len(t.cols)-1 && !t.cols[i].right {
			return s // nothing follows the last column
		}
		if t.cols[i].right {
			return pad + s
		}
		return s + pad
	}
	var b strings.Builder
	for i, c := range t.cols {
		if i > 0 {
			b.WriteString("  ")
		}
		b.WriteString(cell(c.head, i))
	}
	_, _ = fmt.Fprintln(w, indent+p.faint(b.String()))
	for r := range t.style {
		var line []string
		for i, c := range t.cols {
			line = append(line, p.tint(t.style[r][i], cell(c.cells[r], i)))
		}
		_, _ = fmt.Fprintln(w, indent+strings.Join(line, "  "))
		if r < len(t.sub) && t.sub[r] != "" {
			_, _ = fmt.Fprintln(w, indent+"  "+p.faint(fit(t.sub[r], max(20, room-2), true)))
		}
	}
}

// sharedParent is the deepest folder holding every linked worktree when they all live
// outside the repository (~/work/.fidelity/*), so rows can show paths below it. It is
// never home itself or anything above it.
func sharedParent(linked []model.Assessment, root, home string) string {
	if len(linked) < 2 {
		return ""
	}
	var parent string
	for _, a := range linked {
		if rel, err := filepath.Rel(root, a.Path); err == nil && !strings.HasPrefix(rel, "..") {
			return "" // inside the repository: already short
		}
		d := filepath.Dir(a.Path)
		if parent == "" {
			parent = d
			continue
		}
		for parent != d && !strings.HasPrefix(d, parent+string(filepath.Separator)) {
			next := filepath.Dir(parent)
			if next == parent {
				return ""
			}
			parent = next
		}
	}
	for _, h := range homeForms(home) {
		if home != "" && (parent == h || strings.HasPrefix(h, parent+string(filepath.Separator))) {
			return ""
		}
	}
	if parent == string(filepath.Separator) {
		return ""
	}
	return parent
}

// sameAsFolder reports whether a branch only repeats its worktree's folder name, as in
// fix/login checked out at .../fix-login, or Claude Code's worktree-auth at .../auth.
func sameAsFolder(branch, path string) bool {
	if branch == "" {
		return false
	}
	name := filepath.Base(path)
	b := strings.ReplaceAll(branch, "/", "-")
	return b == name || b == "worktree-"+name
}

// fitName shortens a path to its last folders, or a single name in the middle.
func fitName(s string, n int) string {
	if strings.Contains(s, "/") {
		return fitPath(s, n)
	}
	return shorten(s, n)
}

// originLine says which agent session made a worktree: its task, the session's title and
// whether the agent finished.
func originLine(o *model.Origin) string {
	if o == nil || (o.Task == "" && o.Session == "") {
		return ""
	}
	var parts []string
	if o.Session != "" {
		parts = append(parts, fmt.Sprintf("session %q", o.Session))
	}
	if o.Finished != nil && *o.Finished {
		parts = append(parts, "agent finished")
	}
	if o.Task != "" {
		parts = append(parts, "task: "+o.Task)
	}
	return agentNames[o.Agent] + " " + strings.Join(parts, " · ")
}

// wrap breaks s into lines of at most n visible characters at spaces. Styling escapes
// do not count toward the width.
func wrap(s string, n int) []string {
	var lines []string
	var cur string
	for _, word := range strings.Fields(s) {
		switch {
		case cur == "":
			cur = word
		case ansi.StringWidth(cur)+1+ansi.StringWidth(word) <= n:
			cur += " " + word
		default:
			lines = append(lines, cur)
			cur = word
		}
	}
	if cur != "" {
		lines = append(lines, cur)
	}
	return lines
}
