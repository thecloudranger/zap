package leftovers

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/errgroup"
)

// shortSessions measures Claude Code's newer temp layout, one folder per session under
// s/<id>, and names each by the session whose transcript mentions its path most. Empty
// folders are left out.
func shortSessions(ctx context.Context, dir string, opt Options) ([]Item, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, nil
	}
	var items []Item
	var oldest time.Time
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		it, err := measure(ctx, filepath.Join(dir, e.Name()), Temp)
		if err != nil {
			return nil, err
		}
		if it.Bytes <= 4096 { // an empty folder
			continue
		}
		it.Sessions = 1
		it.Label = "session " + e.Name()
		if fi, err := e.Info(); err == nil && (oldest.IsZero() || fi.ModTime().Before(oldest)) {
			oldest = fi.ModTime()
		}
		items = append(items, it)
	}
	if len(items) == 0 || opt.NoLabels {
		return items, nil
	}
	nameSessions(ctx, items, filepath.Join(opt.Home, ".claude", "projects"), oldest.Add(-time.Hour), opt.Home)
	return items, nil
}

// nameSessions finds, for each temp folder, the transcript that mentions its path most
// often and labels the folder with that session's title and project. It reads only
// transcripts written since the oldest folder appeared, each once, several at a time.
func nameSessions(ctx context.Context, items []Item, projects string, since time.Time, home string) {
	want := map[string]int{} // folder id -> index in items
	for i, it := range items {
		want[filepath.Base(it.Path)] = i
	}
	transcripts, _ := filepath.Glob(filepath.Join(projects, "*", "*.jsonl"))
	var mu sync.Mutex
	best := make([]int, len(items))
	owner := make([]string, len(items))
	g, ctx := errgroup.WithContext(ctx)
	g.SetLimit(4)
	for _, t := range transcripts {
		if fi, err := os.Stat(t); err != nil || fi.ModTime().Before(since) {
			continue
		}
		g.Go(func() error {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			counts := mentions(t, want)
			mu.Lock()
			defer mu.Unlock()
			for i, c := range counts {
				if c > best[i] {
					best[i], owner[i] = c, t
				}
			}
			return nil
		})
	}
	_ = g.Wait()
	for i := range items {
		if owner[i] == "" {
			continue
		}
		if title := lastTitle(owner[i]); title != "" {
			items[i].Session = title
			items[i].Label = title
		}
		items[i].Note = projectLabel(filepath.Base(filepath.Dir(owner[i])), home)
	}
}

// mentions scores, in one pass over a transcript, how much it uses each wanted s/<id>/
// folder: a file the session wrote there (a tool's "file_path") counts ten, any other
// mention one, so a session that only talks about another's folder does not win it.
func mentions(transcript string, want map[string]int) map[int]int {
	data, err := os.ReadFile(transcript)
	if err != nil {
		return nil
	}
	out := map[int]int{}
	marker := []byte("/s/")
	seen := data
	for {
		k := bytes.Index(data, marker)
		if k < 0 {
			return out
		}
		data = data[k+len(marker):]
		end := 0
		for end < len(data) && end < 24 && data[end] >= '0' && data[end] <= '9' {
			end++
		}
		if end > 0 && end < len(data) && data[end] == '/' {
			if i, ok := want[string(data[:end])]; ok {
				out[i] += weight(seen[:len(seen)-len(data)-len(marker)])
			}
		}
	}
}

// lastTitle is a transcript's latest session title: one the user gave, else Claude's.
func lastTitle(transcript string) string {
	data, err := os.ReadFile(transcript)
	if err != nil {
		return ""
	}
	var custom, ai string
	for _, line := range bytes.Split(data, []byte("\n")) {
		if !bytes.Contains(line, []byte(`-title"`)) {
			continue
		}
		var r struct {
			Type        string `json:"type"`
			CustomTitle string `json:"customTitle"`
			AITitle     string `json:"aiTitle"`
		}
		if json.Unmarshal(line, &r) != nil {
			continue
		}
		switch {
		case r.Type == "custom-title" && r.CustomTitle != "":
			custom = r.CustomTitle
		case r.Type == "ai-title" && r.AITitle != "":
			ai = r.AITitle
		}
	}
	if custom != "" {
		return custom
	}
	return strings.TrimSpace(ai)
}

// weight scores one mention by what precedes it: inside a tool's "file_path" value it is
// the session's own file.
func weight(before []byte) int {
	tail := before[max(0, len(before)-120):]
	k := bytes.LastIndex(tail, []byte(`"file_path":"`))
	if k >= 0 && !bytes.ContainsAny(tail[k+len(`"file_path":"`):], `"`) {
		return 10
	}
	return 1
}
