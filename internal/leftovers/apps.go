package leftovers

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"
)

// appFiles finds the large files agent apps keep for themselves. Each item says whether
// it can go by hand; zap deletes none of them.
func appFiles(ctx context.Context, opt Options) ([]Group, error) {
	if opt.GOOS == "" {
		opt.GOOS = runtime.GOOS
	}
	if opt.InUse == nil {
		opt.InUse = inUse
	}
	var out []Group
	if opt.GOOS == "darwin" {
		g, err := claudeVM(ctx, filepath.Join(opt.Home, "Library", "Application Support", "Claude", "vm_bundles"))
		if err != nil {
			return nil, err
		}
		if g.Bytes > 0 {
			out = append(out, g)
		}
	}
	g, err := claudeBuilds(ctx, filepath.Join(opt.Home, ".local", "share", "claude", "versions"), opt.InUse)
	if err != nil {
		return nil, err
	}
	if g.Bytes > 0 {
		out = append(out, g)
	}
	return out, nil
}

// claudeVM measures Claude desktop's virtual machine for Cowork: the VM's disk, and any
// newer image whose download stopped part way (a *.partial file nothing will finish).
func claudeVM(ctx context.Context, root string) (Group, error) {
	g := Group{Agent: "claude", Kind: AppFiles, Name: "Claude desktop VM", Path: root,
		Note: "the Linux VM behind Cowork; with the Claude app quit, delete the folder if you don't use Cowork (it downloads again, about 1.2 GB, when you next do)"}
	entries, err := os.ReadDir(root)
	if err != nil {
		return g, nil // no desktop app, or no Cowork
	}
	for _, e := range entries {
		p := filepath.Join(root, e.Name())
		if e.Name() == "warm" {
			partials, _ := filepath.Glob(filepath.Join(p, "*", "*.partial"))
			for _, f := range partials {
				it, err := measure(ctx, f, AppFiles)
				if err != nil {
					return Group{}, err
				}
				it.Label, it.Note, it.Safe = "stalled download", "an image download that stopped; safe to delete", true
				g.add(it)
			}
			continue
		}
		if !e.IsDir() {
			continue
		}
		it, err := measure(ctx, p, AppFiles)
		if err != nil {
			return Group{}, err
		}
		it.Label, it.Note = e.Name(), "the VM itself; comes back on the next Cowork session"
		g.add(it)
	}
	g.finish()
	return g, nil
}

// claudeBuilds lists the Claude Code builds the installer keeps. Only the newest is
// needed; an older one still running a session frees its space when that session ends.
func claudeBuilds(ctx context.Context, root string, used func(context.Context, []string) (map[string]bool, bool)) (Group, error) {
	g := Group{Agent: "claude", Kind: AppFiles, Name: "Claude Code builds", Path: root,
		Note: "only the newest is needed; an older one frees its space once no session runs it"}
	if real, err := filepath.EvalSymlinks(root); err == nil {
		root, g.Path = real, real // lsof reports resolved paths
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		return g, nil
	}
	var files []string
	for _, e := range entries {
		if e.Type().IsRegular() && versionKey(e.Name()) != nil {
			files = append(files, filepath.Join(root, e.Name()))
		}
	}
	if len(files) == 0 {
		return g, nil
	}
	sort.Slice(files, func(i, j int) bool {
		return lessVersion(versionKey(filepath.Base(files[j])), versionKey(filepath.Base(files[i])))
	})
	running, checked := used(ctx, files)
	for i, f := range files {
		it, err := measure(ctx, f, AppFiles)
		if err != nil {
			return Group{}, err
		}
		it.Label = filepath.Base(f)
		switch {
		case i == 0:
			it.Note = "newest: keep"
		case running[f]:
			it.Note = "an open session runs it: delete after it ends"
		case !checked:
			it.Note = "couldn't check whether a session runs it"
		default:
			it.Note, it.Safe = "not in use; safe to delete", true
		}
		g.add(it)
	}
	g.finish()
	return g, nil
}

func (g *Group) finish() {
	for _, it := range g.Items {
		if it.Safe {
			g.Safe += it.Bytes
		}
	}
	sort.SliceStable(g.Items, func(i, j int) bool { return g.Items[i].Bytes > g.Items[j].Bytes })
}

// versionKey parses "2.1.337" into its numbers, or nil if name is not a version.
func versionKey(name string) []int {
	parts := strings.Split(name, ".")
	if len(parts) < 2 {
		return nil
	}
	key := make([]int, len(parts))
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil {
			return nil
		}
		key[i] = n
	}
	return key
}

func lessVersion(a, b []int) bool {
	for i := range min(len(a), len(b)) {
		if a[i] != b[i] {
			return a[i] < b[i]
		}
	}
	return len(a) < len(b)
}

// inUse reports which files a running process has open as its program: lsof on macOS,
// /proc/<pid>/exe on Linux. ok is false when that could not be checked, so no build is
// called safe on a guess.
func inUse(ctx context.Context, files []string) (map[string]bool, bool) {
	out := map[string]bool{}
	if runtime.GOOS == "linux" {
		want := map[string]bool{}
		for _, f := range files {
			want[f] = true
		}
		entries, err := os.ReadDir("/proc")
		if err != nil {
			return nil, false
		}
		for _, e := range entries {
			if exe, err := os.Readlink(filepath.Join("/proc", e.Name(), "exe")); err == nil && want[exe] {
				out[exe] = true
			}
		}
		return out, true
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "lsof", append([]string{"-Fn", "--"}, files...)...)
	var stdout bytes.Buffer
	cmd.Stdout = &stdout
	err := cmd.Run()
	// lsof exits 1 when no process has a file open; anything else means it didn't run.
	if err != nil {
		var ee *exec.ExitError
		if !errors.As(err, &ee) || ee.ExitCode() != 1 {
			return nil, false
		}
	}
	sc := bufio.NewScanner(&stdout)
	for sc.Scan() {
		if line := sc.Text(); strings.HasPrefix(line, "n") {
			out[line[1:]] = true
		}
	}
	return out, true
}
