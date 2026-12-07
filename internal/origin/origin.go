// Package origin finds which coding agent session made a worktree, from the files the
// agent keeps about its own sessions. Today that is Claude Code: a subagent's worktree
// (.claude/worktrees/agent-<id>) has a metadata file naming its task, and every session
// has a title. It only reads; a missing or unreadable file means "unknown".
package origin

import (
	"bufio"
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/thecloudranger/zap/internal/model"
)

var unsafe = regexp.MustCompile(`[^A-Za-z0-9-]`)

// slug is the folder name Claude Code gives a project: its path with every character
// other than letters, digits and "-" replaced by "-".
func slug(path string) string { return unsafe.ReplaceAllString(path, "-") }

// Claude finds the Claude Code session behind the worktree at path of the repository at
// root, or nil. home is the user's home folder.
func Claude(home, root, path string) *model.Origin {
	projects := filepath.Join(home, ".claude", "projects")
	name := filepath.Base(path)
	if strings.HasPrefix(name, "agent-") { // a subagent's worktree
		pattern := filepath.Join(projects, slug(root), "*", "subagents", name+".meta.json")
		found, _ := filepath.Glob(pattern)
		if len(found) == 0 { // the repository may have moved since
			found, _ = filepath.Glob(filepath.Join(projects, "*", "*", "subagents", name+".meta.json"))
		}
		for _, meta := range found {
			if o := fromMeta(meta, path); o != nil {
				return o
			}
		}
	}
	// A session started inside the worktree (claude --worktree NAME) keeps its own project.
	sessions, _ := filepath.Glob(filepath.Join(projects, slug(path), "*.jsonl"))
	if len(sessions) == 0 {
		return nil
	}
	sort.Slice(sessions, func(i, j int) bool { return modTime(sessions[i]) > modTime(sessions[j]) })
	return &model.Origin{Agent: "claude", Session: title(sessions[0]), SessionID: strings.TrimSuffix(filepath.Base(sessions[0]), ".jsonl")}
}

func fromMeta(meta, path string) *model.Origin {
	data, err := os.ReadFile(meta)
	if err != nil {
		return nil
	}
	var m struct {
		Description  string `json:"description"`
		WorktreePath string `json:"worktreePath"`
		Finished     *bool  `json:"finished"`
	}
	if json.Unmarshal(data, &m) != nil {
		return nil
	}
	if m.WorktreePath != "" && filepath.Clean(m.WorktreePath) != filepath.Clean(path) {
		return nil // same agent id, another worktree
	}
	sessionDir := filepath.Dir(filepath.Dir(meta)) // <project>/<session>/subagents/x.meta.json
	o := &model.Origin{Agent: "claude", Task: m.Description, Finished: m.Finished, SessionID: filepath.Base(sessionDir)}
	o.Session = title(sessionDir + ".jsonl")
	return o
}

// title is a session's latest name: one the user gave it, else the one Claude Code made.
func title(transcript string) string {
	f, err := os.Open(transcript)
	if err != nil {
		return ""
	}
	defer func() { _ = f.Close() }()
	var custom, ai string
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 1<<16), 64<<20) // tool results make long lines
	for sc.Scan() {
		line := sc.Bytes()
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
	return ai
}

func modTime(p string) int64 {
	if fi, err := os.Stat(p); err == nil {
		return fi.ModTime().UnixNano()
	}
	return 0
}
