<div align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="assets/logo/lockup-dark.svg">
    <img src="assets/logo/lockup-light.svg" width="250" alt="zap">
  </picture>
  <p><b>Clean up after your coding agents.</b></p>
  <p>zap deletes the git worktrees your coding agents leave behind once you’ve merged their work. You can undo it.</p>
  <p><a href="https://getzap.dev">getzap.dev</a></p>
  <a href="https://github.com/thecloudranger/zap/actions/workflows/ci.yml"><img src="https://img.shields.io/github/actions/workflow/status/thecloudranger/zap/ci.yml?branch=main&style=flat-square&label=ci" alt="CI"></a>
  <a href="https://github.com/thecloudranger/zap/releases/latest"><img src="https://img.shields.io/github/v/release/thecloudranger/zap?style=flat-square" alt="Release"></a>
  <a href="go.mod"><img src="https://img.shields.io/github/go-mod/go-version/thecloudranger/zap?style=flat-square" alt="Go"></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-MIT-blue.svg?style=flat-square" alt="License"></a>
</div>

<p align="center">
  <img src="assets/demo/zap.gif" alt="zap on a demo machine: scan --all lists five worktrees, map draws what agents keep on disk, check reports free space, explain shows why a squash-merged worktree counts as merged, the picker zaps three worktrees after showing their safety checks, and undo brings them back" width="900">
</p>

> [!IMPORTANT]
> **zap asks before it deletes.** Only `zap clean` and the picker delete worktrees, and only in
> repos that have a `.zap` file. zap backs up each branch first, and `zap undo` brings it back.
> The other commands only read, and zap leaves agent temp sessions and transcripts on disk.

## Install

zap is a single static binary for macOS and Linux (amd64 and arm64).

```bash
brew install thecloudranger/tap/zap
```

Or download the archive for your system from the
[latest release](https://github.com/thecloudranger/zap/releases/latest), check it against
`checksums.txt`, and put `zap` on your `PATH`. The binary is not notarized: if macOS refuses to
open a copy downloaded with a browser, run `xattr -d com.apple.quarantine ~/.local/bin/zap`.
With Go 1.27+: `go install github.com/thecloudranger/zap/cmd/zap@latest`.

## Use

```bash
zap                      # Interactive picker: choose, review, zap
zap scan                 # List worktrees of the repo you're in
zap scan --all           # …or of every repo under your scan roots
zap explain <path>       # Why a worktree got its status: every check, pass/fail
zap map                  # What coding agents keep on this disk
zap check                # One line on merged or empty worktrees and free disk space

zap init                 # Opt this repo in to cleaning (writes .zap)
zap clean --dry-run      # Show what zap would remove and why it keeps the rest
zap clean                # Remove them, after a confirmation (--all: every opted-in repo)
zap history              # What zap removed, with backup refs
zap undo                 # Bring back what the last clean removed
zap schedule on          # Run `zap check --notify` every day (read-only)
zap roots                # Show or change where --all looks (zap roots add|remove|reset)
```

Add `--json` to `scan`, `explain`, `clean`, `check` or `map` for scripts and agents, and
`--no-size` to `scan` to skip measuring disk use.

<details>
<summary>Example: <code>zap scan --all</code></summary>

```text
$ zap scan --all
~/dev/api  1 linked worktree · target main
  WORKTREE                      BRANCH             AGENT   STATUS    SIZE    DEPS  COMMIT  ACTIVE
  ~/.cursor/worktrees/api/k2p9  cursor-rate-limit  cursor  merged  176 MB  176 MB  4d      4d
  1 merged  ·  176 MB, 176 MB merged or empty

~/dev/my-app  4 linked worktrees · target main
  WORKTREE                        BRANCH    AGENT   STATUS    SIZE    DEPS  COMMIT  ACTIVE  NOTES
  ~/.codex/worktrees/a1f3/my-app  1df8efb   codex   empty   256 MB  256 MB  8d      2d      detached
  .claude/worktrees/auth          = folder  claude  merged  512 MB  512 MB  9d      8d      -
  .claude/worktrees/fix-login     = folder  claude  merged  384 MB  384 MB  3d      3d      -
    Claude Code session "Fix login trimming"
  .worktrees/search               = folder  -       active  208 MB  208 MB  1h      1m      dirty(1)
  2 merged · 1 empty · 1 active  ·  1.4 GB, 1.2 GB merged or empty

Scanned    2 repositories in 200ms, 2 with linked worktrees (zap roots)
Worktrees  1.5 GB, 1.3 GB of it merged or empty
Agents     251 MB more in temp files and transcripts (zap map)
Disk       16 GB free of 494 GB

4 can go if they pass the safety checks: run zap to choose, or zap clean --all --dry-run to preview.
```

</details>

## How zap decides

| Status | Meaning |
|---|---|
| `merged` | Its work is already in the target branch: fast-forward, merge commit, squash or rebase merge |
| `empty` | It never got a commit of its own |
| `gone` | Its remote branch was deleted (often after a pull request is merged) |
| `idle` | Unmerged and untouched for `idle_after` (only with `"idle"` in `.zap` rules) |
| `missing` | Git still lists it, but its folder is gone |
| `active` | Anything else |

zap measures merges against `origin/HEAD`, then `main`, then `master`; `--target` picks another
branch. zap guesses AGENT from the folder a worktree lives in (`.claude/worktrees`, `~/.codex/worktrees`,
`~/.cursor/worktrees`, `conductor/workspaces`, `.t3/worktrees`). `zap scan --all` searches `~/dev`,
`~/code`, `~/src`, `~/projects`, and the agent folders that sit outside repositories
(`~/.codex/worktrees`, `~/.cursor/worktrees`, `~/conductor/workspaces`, `~/.t3/worktrees`).
Add `--fetch` to see pull requests merged
on the remote, and `--gh` to also ask GitHub through the `gh` CLI; a pull request counts when its
head commit matches the branch tip.

## Removing

`zap clean` only acts in repositories that contain a `.zap` file at their root. Everywhere else
it shows what it would do and changes nothing. Commit `.zap` so everyone on the repo shares the
same rules:

```toml
# .zap (every key is optional; these are the defaults)
# target = "main"                       # default: origin/HEAD, then main, then master
rules         = ["merged", "empty", "missing"]   # "gone" and "idle" can be added
min_age       = "1d"                    # skip anything active more recently (m, h, d, w)
idle_after    = "30d"                   # when an unmerged worktree counts as idle
delete_branch = true
protect       = ["main", "master"]      # branch globs zap never removes
keep_ignored  = [".env", ".env.*", ".envrc", "*.pem", "*.key", "*.p12", "*.pfx", "*.tfstate"]
```

zap removes a worktree only when it passes every check:

- not the main worktree, and not on a protected or target branch
- not locked with `git worktree lock` (a lock naming a process that is no longer running is
  reported as stale; `--unlock-stale` releases it. A lock Claude Code keeps on a subagent's
  worktree after the agent finished is released by `--unlock-finished`, or `u` in the picker)
- no uncommitted or untracked changes, and no files whose changes git status is told to hide
  (`assume-unchanged`, or `skip-worktree` outside a sparse checkout)
- no ignored files matching `keep_ignored`, such as `.env` or keys, which are not in git
- no activity within `min_age`
- no other process working inside it, such as a shell, a terminal editor or an agent started
  there, and not the directory you run zap from. zap can't yet tell when a GUI editor like
  VS Code has the folder open, so close it before you clean

If a check can't run, zap keeps the worktree, and it checks each one again right before removing
it. `zap clean` and the picker end with a line that counts why the rest stay, for example
"Why the other 5 stay: 3 have unmerged work, 2 have uncommitted changes." zap deletes a branch only when the target already holds its work, or it has no commits. A
`gone` or `missing` worktree with unmerged commits keeps its branch. `zap clean` leaves idle
worktrees alone; the picker shows them unselected, and removing one keeps its branch.

> [!NOTE]
> Before deleting a branch, zap saves its tip under `refs/zap/backup/`. `zap undo` recreates the
> branches and re-adds the worktrees at their old paths (`zap history` lists runs, `zap undo <RUN>`
> picks one). You lose the files git ignores inside a removed worktree, such as `node_modules` and
> build output.

The first time you clean, zap shows a short disclaimer and asks you to type `zap`. In scripts,
`zap clean --yes` skips the confirmation once you have accepted the disclaimer.

### The picker

`zap` with no command opens a picker. Worktrees zap would remove start selected; kept ones show
why.

| Key | Does |
|---|---|
| `↑` `↓` | Move |
| `space` | Select or unselect a worktree |
| `a` | Select or unselect a whole repository; `[` `]` jump between repositories |
| `e` | Show every safety check for a worktree |
| `i` | Opt the repository in (writes `.zap`) |
| `enter` | Review the selection; then `y` zaps, `n` goes back |
| `q` | Quit without changing anything |

## Before the disk fills

`zap check` scans every repository under your scan roots and prints one line; it exits `3` when merged or empty worktrees
use at least `--min-stale` (default 1 GB) or free space drops under `--min-free` (default 10 GB),
so you can call it from cron or a shell prompt. `zap schedule on` runs `zap check --notify` every day
(`--every 6h` for more often) with a desktop notification: a launchd agent on macOS, a systemd
user timer on Linux, a cron line to add yourself on Termux. `zap schedule off` removes it.

```text
$ zap check
4 merged or empty worktrees use 1.4 GB. The disk has 14 GB free of 494 GB.
Agent temp files and transcripts use 23 MB more; see zap map.
Run zap to see which ones it can delete.
```

`zap map` draws everything agents keep on disk to scale: worktrees per agent, Claude Code's temp
sessions in `/tmp/claude-<uid>`, the transcripts Claude Code and Codex need to resume a session,
and the agent apps' own files: the Claude desktop app's VM for Cowork and old Claude Code builds.
zap doesn't delete any of those. For each app file it says what removing it means, and marks the
ones that are safe to delete by hand, such as a stalled VM download or a build no session runs.

<details>
<summary>Example: <code>zap map</code></summary>

```text
$ zap map
Coding agents keep 1.6 GB on this disk. It has 14 GB free of 494 GB.

  ▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒█████████▓░
  ▒ merged or empty worktrees 1.4 GB   █ worktrees in use 218 MB   ▓ temp sessions 19 MB   ░ transcripts 3.8 MB

  Worktrees                    1.6 GB  ▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒████  1.4 GB merged or empty
    Claude Code                940 MB  ▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒               2 worktrees, 940 MB merged or empty
    Codex                      268 MB  ▒▒▒▒▒                           1 worktree, 268 MB merged or empty
    other                      218 MB  ████                            1 worktree
    Cursor                     185 MB  ▒▒▒                             1 worktree, 185 MB merged or empty

  Claude Code temp sessions     19 MB  ▓                               6 sessions in /tmp/claude-501
    ~/dev/my-app                11 MB  ▓                               3 sessions
    ~/dev/api                  8.2 MB  ▓                               3 sessions

  Claude Code transcripts      3.0 MB  ░                               1 session, needed to resume them
    ~/dev/my-app               3.0 MB  ░                               1 session

  Codex transcripts            803 KB  ░                               1 session, needed to resume them
```

</details>

## What it measures

- **SIZE** is what removing a worktree would free, measured like `du`: allocated blocks, not
  file lengths. **DEPS** is the part of it in dependency and build folders such as
  `node_modules`, `.venv` and `target`.
- **Hard-linked files** (a pnpm store, for example) are not counted, because removing one link
  frees nothing; `zap explain` reports them as shared.
- **COMMIT** is when the worktree's branch last got a commit, **AGE** is when the worktree was
  created, and **ACTIVE** is the latest of those two and its newest file change.
- **Free space** is what `df` reports for the disk holding your home folder.
- **"Merged or empty"** describes the work in a worktree. A safety check (an ignored `.env`, a
  shell open inside it) can still keep the worktree when you clean.

## With a coding agent

[`skills/zap/SKILL.md`](skills/zap/SKILL.md) tells an agent to look first, with `--json` and
`--dry-run`, and delete only after you agree. For Claude Code:

```bash
mkdir -p ~/.claude/skills/zap
curl -fsSL https://raw.githubusercontent.com/thecloudranger/zap/main/skills/zap/SKILL.md \
  -o ~/.claude/skills/zap/SKILL.md
```

## Development

```bash
make build      # ./zap
make test       # unit + end-to-end tests
make check      # everything CI runs
assets/demo/record.sh   # re-record the demo GIF against a made-up HOME (needs vhs)
```

## License

[MIT](LICENSE)
