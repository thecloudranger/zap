# Changelog

All notable changes to zap are documented here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and zap uses
[Semantic Versioning](https://semver.org/).

## [Unreleased]

## [0.2.7]

### Added

- `--unlock-finished`, and `u` in the picker, release the lock Claude Code keeps on a
  subagent's worktree after the agent finished (a helper process can hold it for hours). zap
  releases it only when the lock names that agent and Claude Code's record says it finished,
  and reads the record again just before removing anything. `zap scan` now points to it.
- The picker's details (`e`) show the Claude Code session that made a worktree, its task, and
  the `claude --resume` command for it.

### Fixed

- `zap map` showed newer Claude Code temp files as one project called `s`. Claude Code now
  keeps each session's scratchpad in `/tmp/claude-<uid>/s/<id>`, and zap lists each folder
  under the title and project of the session that used it, such as "Record the launch video
  30 MB in ~/dev/web". A session that wrote files there wins over one that only mentions the
  folder. `map` now measures agent files while it scans repositories, so the lookup adds
  little time.
- Tests no longer read the machine's own `/tmp/claude-<uid>`.

## [0.2.6]

### Added

- `zap scan` says which Claude Code session made each Claude worktree: the session's title,
  the agent's task and whether the agent finished, read from Claude Code's own files. A
  subagent's worktree such as `.claude/worktrees/agent-a0497…` was impossible to place before.
  `scan --json` adds `origin` (`task`, `session`, `sessionId`, `finished`).
- When worktrees are locked but Claude Code says their agents finished, `zap scan` says so and
  gives the `git worktree unlock` command to use once the work is done.
- `zap scan --all`, `zap clean --all` and the picker show live progress on a terminal: a
  spinner with a folder count while they find repositories, then a bar that fills as they
  inspect them.

### Changed

- `zap scan` output is easier to read:
  - It fits the terminal's width. Columns that matter least (AGE, DEPS, COMMIT, AGENT) drop out
    before paths get shortened, and a column that is empty in every row is left out.
  - Worktrees that all live in one folder outside the repository show that folder once.
  - A branch that only repeats the folder name shows as "= folder".
  - Statuses are coloured: merged and empty in yellow, idle in orange, gone and missing in red,
    active dimmed. NOTES show locked and dirty in red.
  - With `--all`, a repository whose worktrees are all in use takes one line, with the command
    that lists them.
  - Totals are aligned rows (Scanned, Worktrees, Agents, Disk), the reasons nothing can be
    deleted are a bulleted list, and unreadable folders are listed last, one short line each.

### Fixed

- `zap scan` inside a repository without linked worktrees printed an empty "target" and
  nothing else. It now says the repository has none and that `zap scan --all` scans every
  repository.

## [0.2.5]

### Added

- `zap map` shows the agent apps' own files: the Claude desktop app's VM for Cowork (often over
  10 GB) and old Claude Code builds (about 400 MB each). It says what removing each one means and
  marks the ones safe to delete by hand, such as a stalled VM download or a build that no open
  session runs. zap deletes none of them. `--tree` draws them too, and `map --json` lists them
  with `safe` and `safeBytes`.
- `zap scan` ends with what would happen to the merged and empty worktrees: how many can go,
  and why the others would stay, such as "2 are locked by an agent" or "~/dev/app has no .zap
  file (run `zap init` in it to allow cleaning)". Before, a scan listed them and stopped.

### Fixed

- `zap` (the picker) and `zap clean --all` took about 30 s to start on a Mac with 260
  repositories; they now take about 4 s. zap listed running processes once per repository,
  and on macOS each listing costs about half a second. It now lists them once, and only when a
  repository has worktrees to check.

## [0.2.4]

### Added

- `zap scan` has a COMMIT column: when each worktree's branch last got a commit. The picker's
  details (`e`) show the date too.
- `zap clean` and the picker's review screen end with one line that counts why the other
  worktrees stay, such as "Why the other 5 stay: 3 have unmerged work, 2 have uncommitted
  changes." `clean --json` adds `keptByReason`.
- The first-run disclaimer says how to preview a clean: `zap clean --dry-run`.

### Changed

- `zap scan --all` is about twice as fast: 10.1 s down to 5.1 s on a Mac with 248 repositories
  (mean of 6 runs; 8.8 s to 5.0 s comparing the fastest runs). Two changes:
  - `zap scan --all` and `zap check` measure agent temp sessions and transcripts while they
    scan repositories instead of afterwards.
  - On macOS, zap runs the real git binary instead of going through the `/usr/bin/git`
    launcher, which spent about 9 ms on every git call. A Homebrew or other git earlier on
    your PATH is still the one zap uses.

### Fixed

- The README, wiki and website said zap notices an open editor. It notices processes working
  inside a worktree (a shell, a terminal editor, an agent), not a GUI editor such as VS Code
  that only has the folder open; close it before you clean.

## [0.2.3]

### Changed

- `zap check` and `zap map` end with plainer advice: "Run zap to see which ones it can
  delete." `zap map` says "zap leaves temp sessions and transcripts on disk."
- The README links to the website, [getzap.dev](https://getzap.dev), and explains each
  command in plain words.
- Bug reports use a short form (what happened, the output, version and OS), and
  `SECURITY.md` explains how to report it privately when zap deletes something it should
  have kept.

## [0.2.2]

### Fixed

- The release publishes the Homebrew cask (0.2.0 and 0.2.1 shipped binaries only).

## [0.2.1]

### Fixed

- The release now publishes the Homebrew cask, so `brew install thecloudranger/tap/zap`
  works. 0.2.0 shipped its binaries but not the cask.

## [0.2.0]

### Added

- `zap check`: one line on merged or empty worktrees and free disk space. Exits 3 when
  they use at least `--min-stale` (default 1 GB) or free space is under `--min-free`
  (default 10 GB), for cron, CI or a shell prompt. `--notify` adds a desktop notification.
- `zap schedule on|off|status`: run `zap check --notify` every day (`--every` to change)
  with a launchd agent on macOS or a systemd user timer on Linux; prints a cron line on
  Termux. It never deletes anything.
- `zap map`: what coding agents keep on the disk, to scale: worktrees per agent, Claude
  Code temp sessions in `/tmp/claude-<uid>`, and Claude Code and Codex transcripts. Temp
  sessions and transcripts are reported only, never deleted. `--tree` (experimental) draws
  nested blocks sized by disk use.
- `scan --all` and `clean` show the disk's free space and total.
- Install with Homebrew: `brew install thecloudranger/tap/zap`.

### Fixed

- A worktree created from someone else's unmerged commits
  (`git worktree add -b x origin/feature`) was reported `empty` and offered for removal.
  `empty` now also requires the tip to be in the target branch.
- After `zap undo`, a restored merged worktree was reported `empty` instead of `merged`.
- With a home folder reached through a symlink, paths were shown in full instead of as
  `~/...`.

## [0.1.0]

First release.

### Added

- `zap scan`: list a repository's worktrees, or every repository's with `--all`, with
  status (merged, empty, gone, missing, active), agent, size, dependencies, age and
  last activity. `--json` for scripts and agents.
- Merge detection for fast-forward, merge-commit, squash and rebase merges, deleted
  upstreams, and, with `--gh`, pull requests merged on GitHub at the branch tip.
- `zap explain PATH`: every check and safety gate behind a worktree's status.
- `zap init`, `zap clean`: remove merged, empty and missing worktrees of repositories
  that opted in with a `.zap` file, after a one-time disclaimer and a confirmation.
  `--dry-run`, `--yes`, `--all`, `--fetch`, `--unlock-stale`.
- Safety gates: main and protected branches, locks, uncommitted or hidden changes,
  ignored secrets (`keep_ignored`), `min_age`, processes working in the worktree, and
  the current directory. Everything is re-checked right before removal.
- Backups of every deleted branch under `refs/zap/backup/`, `zap history` and
  `zap undo`.
- `zap` with no command: an interactive picker.
- Opt-in `idle` rule, offered in the picker only.
- `zap roots` to choose where `--all` looks.
