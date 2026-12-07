package origin

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func put(t *testing.T, path, body string) {
	t.Helper()
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
	require.NoError(t, os.WriteFile(path, []byte(body), 0o644))
}

func TestClaude(t *testing.T) {
	home := t.TempDir()
	root := "/Users/me/dev/my.app"
	wt := root + "/.claude/worktrees/agent-a1b2"
	proj := filepath.Join(home, ".claude", "projects", "-Users-me-dev-my-app")
	put(t, filepath.Join(proj, "s1", "subagents", "agent-a1b2.meta.json"),
		`{"description":"Fix the login page","worktreePath":"`+wt+`","finished":true}`)
	put(t, filepath.Join(proj, "s1.jsonl"), `{"type":"user"}
{"type":"ai-title","aiTitle":"Old name"}
{"type":"ai-title","aiTitle":"Login work"}
`)
	o := Claude(home, root, wt)
	require.NotNil(t, o)
	assert.Equal(t, "Fix the login page", o.Task)
	assert.Equal(t, "Login work", o.Session, "the latest title")
	assert.Equal(t, "s1", o.SessionID)
	require.NotNil(t, o.Finished)
	assert.True(t, *o.Finished)

	put(t, filepath.Join(proj, "s1.jsonl"), `{"type":"ai-title","aiTitle":"Login work"}
{"type":"custom-title","customTitle":"My name for it"}
`)
	assert.Equal(t, "My name for it", Claude(home, root, wt).Session, "a title the user gave wins")

	assert.Nil(t, Claude(home, root, root+"/.claude/worktrees/agent-zzzz"), "unknown agent")

	named := root + "/.claude/worktrees/search"
	put(t, filepath.Join(home, ".claude", "projects", slug(named), "s9.jsonl"), `{"type":"ai-title","aiTitle":"Search box"}`+"\n")
	o = Claude(home, root, named)
	require.NotNil(t, o)
	assert.Equal(t, "Search box", o.Session, "a session started inside the worktree")
	assert.Equal(t, "s9", o.SessionID)
}
