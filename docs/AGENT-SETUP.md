# Install the Buddy System — a recipe for an agent

You are a coding agent, and a user has pointed you here with words like
"install the buddy system for me". This page is written for you. Work through
it top to bottom. Every step has a checkpoint; do not go past a checkpoint that
fails. Every command on this page exists in this repository or in `buddy --help`.

**Do not, without the user saying yes to that specific step:** edit
`~/.claude/settings.json` or any other settings file; install packages (Go,
`ergo`, anything via a package manager); change a permission mode; use `sudo`;
push to any repository. The install script edits no settings unless it is run
with `--wire-hooks` (step 3) or `--set`, and neither should you until step 3 asks.

## 0. Requirements

```sh
go version          # Go 1.26 or newer (go.mod pins the toolchain; `GOTOOLCHAIN=auto` fetches it)
git --version
```

If `go` is missing, stop and tell the user: installing it is their decision.
Developed and used on macOS. Linux runs the hermetic test suite in CI; the chat
daemon's supervision differs there and this page does not cover it.

## 1. Decide the mode, then clone and install

Claims-only unless the user asked for chat. The claims half (`buddy`: the
gate, the ledger, messages, the roster) needs no server. The chat half
(`buddylist`: an IRC concierge daemon, MCP tools, a launchd agent) is optional
and needs an IRC server the user runs; the README's "Presence" section has
that recipe when they want it. Keep the mode you pick through every later
step: the re-run in step 3 and the check in step 5 use the same command.

```sh
git clone https://github.com/JsizzleR/buddy-system
cd buddy-system
BUDDY_CHAT=off sh scripts/install.sh    # claims-only: no server of any kind
# sh scripts/install.sh                 # claims + chat, only if the user asked for chat
```

The script builds the binaries into `~/bin` (`BUDDY_BIN_DIR` overrides), runs
each once to prove it starts, installs every skill under `skills/` to
`~/.claude/skills/` (`buddy`, `buddy-fleet`, `buddy-lead`, `model-router`),
wires this checkout's own git hooks and ledger, and ends by REPORTING which
Claude Code hook entries `~/.claude/settings.json` holds. Without
`--wire-hooks` or `--set` it never edits that file, and it cannot tell whether Claude Code loads it (D-184). Under `BUDDY_CHAT=off` it builds and checks only the claims half and
reports any chat remnants it found and left alone.

**Checkpoint.** The output ends in `install: done` (or `install: done, but
ACTION NEEDED (N below)`, the lines after it naming each thing to do: read them
to the user), and:

```sh
"$HOME/bin/buddy" help | head -1       # buddy — the Buddy System: ...
ls ~/.claude/skills/buddy/SKILL.md ~/.claude/skills/buddy-fleet/SKILL.md ~/.claude/skills/buddy-lead/SKILL.md
```

On a first install the report's `hooks:` line says `NOT wired in …` (or, with
no settings file at all, `no … — none are wired`). That is expected; step 3
fixes it.

## 2. Put `~/bin` on the PATH

The hook lines in step 3 spell out `$HOME/bin/buddy`, so hooks work either
way. The agent inside a session runs `buddy claim …` from its shell, so the
user's shell needs `~/bin` on `PATH`:

```sh
command -v buddy || echo 'export PATH="$HOME/bin:$PATH"' >> ~/.zprofile
```

Ask before appending to a shell profile. **Checkpoint:** a new shell answers
`command -v buddy` with `$HOME/bin/buddy` (or the `BUDDY_BIN_DIR` path).

## 3. Wire the hooks — with the user's approval, as a merge

Show the user the "Hook wiring" JSON block from the README (the exact spelling
matters: the install script's report looks for those lines) and ask to add it
to `~/.claude/settings.json`. The user may instead run the install command from
step 1 with `--wire-hooks` added: it appends only the buddy lines its report
names missing, each in an entry of its own, spelled as the README spells them,
changes nothing else, and refuses beside a `BUDDY_BIN_DIR` other than `~/bin`
(D-135); it does not replace an old gate line (below). By hand, merge, never
overwrite:

- If the file does not exist, write it with that block as its content.
- If it exists and has no `hooks` key, add the block's `hooks` object beside the
  existing keys.
- If it has `hooks`, append our entries to each event's array (`SessionStart`,
  `PreToolUse`, `PostToolUse`, `Stop`, `UserPromptSubmit`, `SessionEnd`),
  keeping every entry already there. Do not drop or reorder what the user has.
- One exception, on an upgrade: a `PreToolUse` hook whose command is the old
  `[ -x "$HOME/bin/buddy" ] && "$HOME/bin/buddy" gate; exit 0` is REPLACED by
  the README's gate entry, not kept beside it. On its own that line lets the
  tool call through when `buddy` crashes or is killed (D-107); beside the new
  entry it decides nothing then, and runs the gate a second time on every
  call. Show the user this replacement in the diff like any other change.
- Claims-only: leave out the two `buddylist` lines (`alert`, `presence --gone`).
  The `buddy` a claims-only install builds records it, and `hello` reads that,
  so every session's SessionStart digest stays free of chat hints (D-127); add
  `"env": {"BUDDY_CHAT": "off"}` at the top level only for a `buddy` that
  records no choice: one built by hand, or by an install.sh before D-124.

Show the user the diff before saving. **Checkpoint:** the file is still valid
JSON (`python3 -m json.tool ~/.claude/settings.json >/dev/null`), and
re-running the install command from step 1, in the same mode, now reports every
hook's token found by a text search (`all six` claims-only, `all eight` with
chat), and its `gate:` line reads `README's fail-closed gate entry in …`. A
`LEGACY` or `custom` gate line means the gate entry is not the README's yet (a
dropped `onFailure` or `timeout` counts): fix it before going on. Neither line
says Claude Code loads the file: a schema error in any other key (`"model": 5`)
unloads it whole, hooks included, and both lines read the same (D-184). Never
run `claude doctor` yourself: ask the user to run it in their own terminal,
where it names a settings file that did not load. Step 5's fresh session showing
its `BUDDY:` lines is the proof that the file loaded.

## 4. Turn it on in each repository

The buddy-system checkout is already wired by step 1. For every OTHER
repository whose sessions should coordinate:

```sh
cd /path/to/the/repo
buddy init
```

This creates `buddy.db` in the repo's git common directory, shared by all of
its worktrees and invisible to git, and prints one line per main language
saying whether a language-server plugin is configured for it (advisory only).
A repository without a ledger is untouched: every hook is a silent no-op there
while `buddy` runs (an installed one that cannot run refuses every gated call,
README "Hook wiring").
Re-running `buddy init` is safe.

Optional, per repository: the commit-time gate, a symlink to
`.githooks/pre-commit`. The README's "commit gate" section has the three lines.

## 5. Verify in a fresh session

Hooks are read when a session starts, so the one you are in now does not have
them. Ask the user to open a new Claude Code session in a repository from step
4. Its context should begin with lines like:

```text
BUDDY: you are session <label> (<session id>). Claim before taking a bundle: buddy claim <slug> --desc ... --scope <path>
```

In that session:

```sh
buddy status                                                # the ledger's view of this session: claims, inbox, EXIT line
buddy claim demo --dry-run --desc x --scope README.md       # would claim: README.md / dry run: no conflicts; nothing was taken
```

`/buddy` loads the skill, which teaches how the verbs fit together (a session
that coordinates others also loads `/buddy-fleet`; a user not yet sure what
they want from buddy is led by `/buddy-lead`, which asks first). If
`buddy status` says the session `has not said hello in this repo's ledger`, the
SessionStart hook did not run: re-check step 3's spelling and that the session
was started after the file was saved, and ask the user to run `claude doctor`,
since a schema error in any other key unloads the whole file (D-184).

## 6. Report

Tell the user, in a few lines: where the binaries are, that the skill is
installed, which hook entries the install report found (quote its `hooks:` and
`gate:` lines) and whether step 5's session showed the `BUDDY:` lines,
which repositories were `buddy init`-ed, and whether chat was set up or
skipped. Point them at `buddy --help` and the README for everyday use.
