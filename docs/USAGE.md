# Using the Buddy System

The [README](../README.md) gets you installed and wired. This page is the
reference behind it: what each feature does, the failure that motivated it, and
what it deliberately does **not** do. `buddy --help` and `buddy <verb> --help`
are always current for exact syntax. A value flag whose value is missing
refuses rather than swallowing the next flag: `claim x --scope --dry-run` (an
empty `$S` in zsh) is `refused: --scope needs a value, and the next argument
was the flag --dry-run`, for each verb's own flags, `-h` and `--help`; a value
written `--desc=--x` stays a value (D-210).

A reference like **(D-037)** names an entry in the [decision record](decisions.md),
which holds the measurement and the rejected alternatives behind each rule. A
**#NN** is a [GitHub issue](https://github.com/JsizzleR/buddy-system/issues).
The [field notes](wishlist.md) are the problem reports many of these features
answer.

## Contents

- [Hooks in detail](#hooks-in-detail)
- [Codex participation](#codex-participation)
- [Upgrading and the ledger's schema](#upgrading-and-the-ledgers-schema)
- [Claims in depth](#claims-in-depth)
- [The operator's brake — `pause`, `resume`, `sweep`](#the-operators-brake--pause-resume-sweep)
- [Whose is this uncommitted change? — `buddy whose`](#whose-is-this-uncommitted-change--buddy-whose)
- [Messages — `buddy msg`](#messages--buddy-msg)
- [One session, every register — `status` and `who`](#one-session-every-register--status-and-who)
- [The roster — `buddy sessions`](#the-roster--buddy-sessions)
- [Authority files — `buddy authority`](#authority-files--buddy-authority)
- [Waiting without going cold — `buddy wait`](#waiting-without-going-cold--buddy-wait)
- [Resource slots — a claim on `.buddy/slot/<name>`](#resource-slots--a-claim-on-buddyslotname)
- [What finished sessions leave behind — `buddy tidy`](#what-finished-sessions-leave-behind--buddy-tidy)
- [One long run closes out several sessions](#one-long-run-closes-out-several-sessions)
- [Landing through an orchestrator](#landing-through-an-orchestrator)
- [The coordination record — `buddy decide`, `buddy calls`](#the-coordination-record--buddy-decide-buddy-calls)
- [Outside git — a fleet ledger](#outside-git--a-fleet-ledger)
- [The identifier register — `buddy ids`](#the-identifier-register--buddy-ids)
- [The commit gate in detail](#the-commit-gate-in-detail)
- [Chat internals](#chat-internals)
- [Language servers — what `buddy init` reports](#language-servers--what-buddy-init-reports)
- [GitHub issues — the reader and the issue-author hook](#github-issues--the-reader-and-the-issue-author-hook)
- [Measuring context cost](#measuring-context-cost)
- [Model routing — the `model-router` skill](#model-routing--the-model-router-skill)
- [Structured adapters (experimental)](#structured-adapters-experimental)
- [Offline compatibility diagnostic](#offline-compatibility-diagnostic)

## Hooks in detail

The wiring itself is in the [README](../README.md#3-hook-wiring). What each
line is for, and why it behaves as it does.

**Installation is the opt-in.** The `[ -x ]` guard means a machine without the
binary simply doesn't have the feature; but once a repo is `buddy init`-ed, the
gate fails **closed**: an unreadable or corrupt ledger denies mutating tools
rather than shrugging. And enforcement is **cooperative**. The gate adjudicates
the paths tools declare (including cross-repo targets, against the *target*
repo's ledger), but it cannot bind processes that bypass the harness. It is a
seatbelt for agents, not a sandbox against them. A `Monitor` call's `command` is a shell
script, judged as a `Bash` one is (D-245); README's matcher does not send a `PowerShell` one. A gate
matcher missing a tool README's names (`Monitor`, wired before it was named: a command one
reached the gate only as Claude Code's rewrite of it into `Bash`, a `ws` one never) is an
`install: ACTION NEEDED: gate: ...` record, its fix the operator's edit.

**An edit no claim of yours covers is caught (D-228).** A path a tool call
declares (Edit, Write, NotebookEdit, a `file_path`, every side of a patch) that
no open claim of the CALLING session covers, in any mode (exclusive,
`--shared`, `--based-on`, a rider parked to you, one handed to you), draws one
line in the model's context, `BUDDY UNCLAIMED: ...`, and the call proceeds:
PreToolUse `additionalContext` with no `permissionDecision`, since `allow`
would skip the permission prompt for every such edit and tell the model
nothing. Claude Code 2.1.327 was measured delivering it to the model, in a
session and in a subagent, with the permission flow unchanged (D-229); in Code
Mode a line repeating one already sent from the same script is left out,
while distinct paths each get theirs (D-236, D-237). `BUDDY_OWN_CLAIM=deny` refuses instead, `off` turns it off, and any other
value refuses, naming it: a typo of `deny` must not pass for enforcement.
`hello`'s digest says a value that is not the default. It speaks only while
ANOTHER session not positively ended holds an open claim in that ledger (a
slot counts, so `orc-<project>` arms a fleet; one session alone is never told
about every file it touches), never for a path with a `.git` component (git
tracks none), and after every holder check: a peer's hold is refused as before
and gets the only document. A ledger judges a session it has a row for; the
cwd's own ledger also judges one it has none for, whose line says `buddy hello
</dev/null` first. Its remedy names a NEW slug: re-claiming a slug you hold
replaces that claim's scopes, which frees the files it held. Under Codex there
is no line, only `deny`: D-228 chose silence where the field was expected to
fail the hook run; Codex's 0.170.0 app-server was later measured delivering it
under 0.165.0 and 0.169.0 clients, and no admitted build's own hook engine has
been measured (D-236, D-237). A `buddy-adapter` worker gets its posture only from
its launch file's `own_claim` field, absent meaning `off` (D-235; "Structured
adapters" below). A Bash write declares no path
and is not seen here: the commit gate's second section is where it shows. Not
a lock, in D-005's words: cooperative.

**An installed binary that cannot run is not a missing one (D-107).** README's
gate line turns a `buddy` that crashes, is killed or is corrupt into a refusal
(exit 2) of every gated call in every session, in repositories never `buddy
init`-ed and outside any repository too: a binary that cannot run cannot tell
them apart. Its other lines end in `exit 0`, so for them a dead binary is a
silent one. Reinstall from a terminal; `chmod -x ~/bin/buddy` turns the
feature off (the `[ -x ]` guard) until the checkout builds again.

**A cwd that was removed under a live session** (a lane that removed its own
worktree) is discovered from its deepest existing ancestor, a dangling symlink
on the way followed: the verdict is what an empty directory at that path would
get, with every symlink and `..` on the way resolved as the kernel would
(D-102). A lane whose worktree sat inside the checkout keeps that
checkout's ledger, so it can still report, and `buddy pause` still stops it; a
worktree that sat beside the checkout is feature-off, as before. A RELATIVE
tool path from the vanished cwd is refused wherever a ledger governs it, since
it can no longer be placed, and a deny names the vanished cwd and says to close
the pane. Only "no such file or directory" takes this path: a cwd behind an
unsearchable directory keeps the verdict it had, and so does every cwd while
`GIT_DISCOVERY_ACROSS_FILESYSTEM` is set in the hook's environment (a ledger
above denies). `buddy init` never does it.

The hook verbs (`hello`, `bye`, `beat`, `idle`, `busy`, `gate`, `lifecycle`)
discover repositories from the filesystem, not from an inherited git
environment: they unset git's local variables (`git rev-parse
--local-env-vars`: `GIT_DIR`, `GIT_WORK_TREE`, `GIT_COMMON_DIR`,
`GIT_INDEX_FILE`, ...) and `GIT_CEILING_DIRECTORIES` at their entry, so a
session whose shell exports `GIT_DIR` for a dotfiles repository is still
governed by the repository it works in (D-137); a `buddy-adapter` worker's
hook, whose identity check runs a typed verb, is refused there instead. `commit-gate` keeps git's
environment, which is how a pre-commit hook says what is being committed, and
so does every verb you type, except that with `BUDDY_FLEET` set the fleet
plan's typed verbs unset it at entry as the hook verbs do (D-191).

`SessionStart` (`hello`) ends its digest with a chat hint unless chat is
declared off: `BUDDY_CHAT` `off` or `on` (trimmed, then folded by the repo's
one rule) decides; any other value, unset included, leaves it to the posture
`install.sh` stamped into this `buddy` (D-124), and a `buddy` with no stamp
prints the hint (D-127). So a claims-only install needs no settings line; the
variable outranks the stamp both ways, as it does for `install.sh`. Both are
**configuration, not a readiness probe**. Autodetection was rejected because
every signal lies both ways: the daemon's socket file is stale after a crash
and absent mid-restart at SessionStart (launchd supervises the daemon), and a
`buddylist` beside `buddy` or an MCP registration is invisible from a different
`HOME` or a linked worktree. Off prints no chat line at all, not a replacement
(the knob cannot prove "no chat here"); on prints the hint conditioned on the
tools being "in your tool list", because presence was never guaranteed. The install recipe
is the README's [claims-only subsection](../README.md#claims-only-no-chat-stack).
Only `hello` reads settings: `install.sh` keeps its own posture in the `buddy`
it builds (D-124; `buddy update` below), since an operator who muted the hint
would otherwise lose the chat daemon's rebuild. `hello` reads its own stamp,
which is the installed file's, as the hook runs that file (a hand-run copy
answers for itself).

`SessionEnd` (`bye`) is fenced by the **process**, not by the payload: the hook
JSON names a session id and no incarnation, and `claude --resume` keeps the id,
so a late `bye` from a dead incarnation would end the live one and orphan its
claims mid-edit. `hello` and a completed call's `beat` register the `claude`
process the hook was spawned by, and `bye` ends the session only when no
registered process is still alive. Where it can also confirm the exit, it frees the
session's claims and closes its waits in the same step (D-301): the payload's `reason`
says the process is exiting (`prompt_input_exit`), and that process is registered with
the same start time. `/clear` and a switch by `/resume` keep the process, and `logout`,
`other` or an unknown reason is not known to end it: those leave the claims open, as
does every end off macOS, where no process is registered, and one beside a fleet ledger
(`BUDDY_FLEET`) that names another live process or cannot be read. A hand-run `buddy bye <id>` is refused by a live registration and
names the process; `--force` is the operator's act. A typed `bye <id>` reads no stdin (D-234),
so a stdin left open (a harness's socket for a Bash call with a heredoc or `<`) costs it nothing,
and an id with no row in this directory's ledger (a label, a typo) refuses, exit 1; an ended one
is exit 0. Where a hook line could be the caller, `bye` reads a payload first (D-069): no id,
`--force`, `$BUDDY_HARNESS` or `$CODEX_THREAD_ID` set, or the caller's own id. There an open
stdin refuses after 2 s, and `echo |` as unparseable JSON, each naming `buddy bye <id> </dev/null`
(D-218); a payload naming another session than the id refuses.

`Stop` marks the session idle at its prompt so the roster can tell "waiting for
a human" from "hard at work"; without it nothing ever prints `idle`, and
nothing else changes. `busy` retracts that mark when a new turn starts, which
matters only for a turn that runs **no tool at all** (any other turn's first
heartbeat retracts it). `busy` also drains the inbox into
the prompt that opens the turn (D-040), so mail queued to a session waiting at
its prompt arrives with whatever is typed into it next, and not only on the
turn's first tool call. Wire `Stop` and skip `busy` if you want one line
instead of two. The cost: a text-only answer reads as `idle` while it is being
written, never sees mail queued while the session was at rest, and never hears
that it has grown past a declared handoff size (`BUDDY_HANDOFF_AT`, below).

## Codex participation

The first participation increment supports Codex patch gates and native thread
identity. The shared orchestration workflow is in
[the Buddy skill](../skills/buddy/SKILL.md#harness-boundaries); repository driver,
worker and constrained-review roles are in [AGENTS.md](../AGENTS.md).

**Identity.** Shell commands can use `CODEX_THREAD_ID`; this was observed in the
implementation session with installed `codex-cli 0.160.0` on 2026-10-04, not
qualified across all Codex deployments. Keep it identical to hook `session_id`.
Ordinary CLI precedence remains explicit `--session`, then `BUDDY_SESSION`,
then the native harness identity. A native identity that is unknown or ended
does not fall back to another session in the directory. `wait check` requires
the native identity and refuses a conflicting override. Do not set Claude's
environment variable for Codex. If both harnesses export different native IDs,
every verb that resolves the caller refuses and names the fix: under Codex
`env -u CLAUDE_CODE_SESSION_ID buddy <verb>`, under Claude Code
`env -u CODEX_THREAD_ID buddy <verb>` (D-085). Measured 2026-10-14: a herdr tab
takes the herdr server's environment rather than its launcher's, so it inherits
neither id; a harness started as a child of another harness's shell inherits
the parent's.

**Seen.** A Codex session runs no buddy heartbeat, so its roster `seen` moves
when it runs a non-hook verb under its native identity (D-086): `claim`,
`status`, `inbox` and the rest record it as heard from, before the verb runs.
`--session` and `BUDDY_SESSION` do not count, and an ended session stays ended.

**Sandbox.** The ledger is in the git common directory, which Codex's
workspace-write sandbox keeps read-only, and every verb writes it, reads
included. A sandboxed call fails with `unable to open database file (14)` (or
`attempt to write a readonly database (8)` while a peer holds the ledger open),
and buddy then adds a `cause:` and a `fix:` line: request escalation for every
buddy command up front (D-084). The gate is unaffected and still denies over a
ledger it cannot open.

**Gate.** Canonical `apply_patch` carries patch text in `tool_input.command`.
Buddy checks every add, update, delete and both sides of a move, using each
target repository's claims and the existing path normalization. Any conflict
denies the whole call. Parsing is capped at 128 distinct path spellings per
patch; split larger calls. Malformed patches and remote environment routing
are refused rather than treated as pathless edits. A valid call with no governed target and no home ledger remains
feature-off. See the official
[Codex hooks contract](https://learn.chatgpt.com/docs/hooks).

Every spelling a write can land on is checked (D-073). That is the lexical
spelling (Codex resolves `..` lexically) and the physical one (the kernel
resolves `..` after a symlink), each with the final link followed and as the link
entry itself (a delete or a move's source unlinks the entry), plus a dangling
link's would-be target. Any one held refuses. A home claim covering a path
inside a nested repository still refuses; the nested repository's own ledger is
consulted as well. A nested repository with NO ledger (a `git init`ed or
vendored clone, a submodule, a stale `.git` file) is governed by the first
ledger above it, from every cwd: its claims and its brake apply to a file tool,
a patch and a `cd` into it, and a session whose cwd is inside it takes that
ledger as its home, so its refusal names that repository's root, where its
claims are made (D-212). A nested repository WITH its own ledger is governed by
it and by every distinct ledger above it, claims and brake, from every cwd
(D-226). A registered linked worktree of a repository, inside that repository
(Claude Code's `.claude/worktrees/<lane>`), is placed against its own root only;
a copy of one, a hand-written `gitdir:` or a `.git` link to the repository's
own is placed against both roots (D-226 names one cwd where it is not).
A `.git` whose ledger this user may not look for (permission denied on the way
to its `buddy.db`: a mode-000 `.git`, worktree admin directory or link target,
whoever owns it) denies every call below it, naming the path and its owner, as
does a `.git` or bare git directory git passes or will not open while a
`buddy.db` is in it; a dangling `.git` link or a stale pointer stays
feature-off, and an unparsable `.git` file denies as it always did (#146,
D-231). A discovery git that refuses or is killed at its 2 s budget is
feature-off only where the nearest `.git` holds no ledger and no bare git
directory at or above the path holds one (#147).

**Shell-routed patches are refused, not checked.** Codex also applies
`apply_patch <<'EOF' … EOF`, `applypatch`, and `cd <dir> && apply_patch …` from
its SHELL tool, in-process, while the hook reports `tool_name: "Bash"`. A
patch path judged in the wrong directory is a wrong verdict, so the gate judges
only the tool's paths. Wherever a ledger governs the call, it refuses a shell
command that runs `apply_patch`/`applypatch`, or (for a Codex call only) that it
cannot rule out, and says to use the tool. A Claude Code Bash call has neither
the in-process engine nor the tool, so there only the literal word at a command
position refuses, and so does a command too large for the gate to finish
reading; `eval "$x"`, `sh -c "$c"`, a pipe into a shell, and zsh syntax the
bash-mode parser rejects pass (D-087). From a cwd with no ledger, it refuses only when a literal
directory change (`cd`, `pushd`, zsh `chdir` and `cd old new`, `env -C`,
`sudo -D`, `git -C`, with an unquoted `~` read against every `HOME` the command
could run with), or a path in a parseable embedded patch, lies in a governed
repo.

The gate parses the command (bash syntax; nothing is executed or expanded)
and reads it this way (D-073, audit A-01):

- Every command position counts, including those inside substitutions,
  functions, `if`/`for`/`case`, `coproc`, and each `find -exec` action. Quoting,
  escapes, line continuation, brace expansion (`{apply_patch,}`) and zsh's
  `=apply_patch` are decoded.
- An UNKNOWN program's operands are all treated as command positions. This is how
  `nice`, `timeout 60`, `caffeinate -i`, `script -q f`, `noglob` and `repeat 1`
  are caught without a list. Known wrappers (`env`, `sudo`, `xargs`, `nice`,
  `timeout`, `stdbuf`, `exec`, `command`, …) are read by their option grammar,
  so `xargs -n 1 grep apply_patch` lands on `grep`.
- A data program at a command position (`echo`, `printf`, `grep`, `rg`, `cat`,
  `which`, `make`, `tee`, …) passes with its operands, so `grep apply_patch`,
  `git commit -m "apply_patch fix"` and `command -v apply_patch` pass. `git`
  passes too, except `bisect run`, `submodule foreach` and `rebase --exec`;
  `rg` passes except its `--pre` program. A function the command itself
  defines shadows every name.
- Script text a shell will run is read in turn: a `-c` operand (any option
  cluster, either sign: `bash -c --`, `bash +x -c`, csh, tcsh and fish
  included, and fish's `-C`), `eval`'s and `trap`'s text, `env -S` (including a
  `-C` directory change inside a `-S` string that carries a `#` comment, and
  the options after a dynamic `-S` value), and a here-document, here-string or
  duplicated descriptor that reaches a shell's stdin, including `sudo -s`,
  `script` with a transcript file and no command, `source` with no file or
  `-` (fish reads stdin there), and a function wrapping `bash -s`. A here-document fed to `cat` is data. A nested script inherits its
  command's descriptors. An over-budget brace word placed where an option's
  value goes is refused, since a shell expands it into more options and a
  command.
- **Uncertain text refuses where a ledger governs, and only there.** That
  covers script text produced at run time (`… | bash`, `bash -c "$(…)"`,
  `bash <(…)`, `eval "$x"`), a command that does not parse as bash (zsh's
  anonymous functions, for example), and a command beyond the analysis budget.
  Measured on one machine's transcripts (2026-10-07): 31 of 109,729 unique
  agent commands did not parse, and 50 fed a shell or `eval` produced text.

The cooperative boundary is: dynamic command names (`$x`, `${U:-apply_patch}`),
script files (`bash file.sh`, `source file`, `bash < file`), aliases and
functions defined outside the command, programs that run text in another
language (`awk` `system()`, `sed e`, `python -c`, make recipes, git aliases and
config), command names read from stdin (`xargs` with no command), `CDPATH`,
`OLDPWD`, the `pushd` stack, `~user`, a persistent `exec <<…` redirection
a later statement's shell reads, and a workdir passed outside the command that
the hook's `cwd` does not name.
Other shell side effects and specialized tool paths keep that same boundary.

**gh stack's rewriting subcommands need the gh-stack slot (D-108).** A Bash
command that runs `gh stack rebase|sync|push|submit|merge|link|unstack|delete|init|add|modify|checkout|alias`
(also `gh extension exec stack <sub>`, the extension binary `gh-stack <sub>`
by any path, and `gh` as the bare operand of an unknown program such as
`sandbox-exec`, through every wrapper, shell and compound command the patch
recognizer reads) is refused, wherever a ledger governs it, unless the calling
session holds an OPEN claim covering `.buddy/slot/gh-stack` (a claim on
`.buddy/slot` or `.buddy` covers it too) in EVERY governed repo the command
reaches: the cwd's and each literal `cd`/`pushd`/`env -C`/`sudo -D`/`git -C`
it names. The deny names the holder (ended, gone, silent or live, with the move
each needs) or says nobody holds it, and gives the `buddy claim gh-stack …
--scope .buddy/slot/gh-stack` line. `gh stack view`, `up`/`down`/`top`/
`bottom`/`trunk`/`switch`, `feedback`, `help`, a lone `-h`/`--help`/`-v`, and
every other `gh` command pass; so does help as the only word after a gated
subcommand (`gh stack rebase --help`), while `gh stack rebase -h x`,
`rebase --no-trunk --help`, `gh stack --base rebase` and `gh --x stack rebase`
are refused (the extension binary runs rebase for `--help --help=false`,
`--help=false rebase` and `gh --help=false stack rebase`, and runs init for
`gh stack --base main init a b`, so the gate skips leading dash words before
gh's command, reads the word after a value-shaped flag after `stack` as the
subcommand and then as the value, skips an empty word `''` wherever it reads a
command, and does not model pflag).
No flag is modelled: `unstack --local` and `rebase --abort` need the
slot too. A dynamic word (`gh stack "$op"`) passes under every harness; text a
pipeline produces keeps D-087's split. An unknown program's quoted operand is
never read for gh, so `sed -i '' 's/gh stack rebase /…/'`, `awk '/gh stack
rebase /'` and `claude -p "take the slot; gh stack rebase"` pass, and `watch
'gh stack rebase'`, `flock -c '…'` and `gs` (the wrapper `gh stack alias`
installs) are recorded open. The gate adds about 0.1 ms to a gated call and
nothing to other Bash calls.

**An identity conflict refuses only where a ledger governs.** The gate checks
identity when the hook carries a harness marker (`BUDDY_HARNESS`, or the
payload's `buddy_harness`) or `CODEX_THREAD_ID` is set. It then refuses the call,
where a home or target ledger governs it, if `session_id` disagrees with the
harness's own variable (`CODEX_THREAD_ID` for Codex, `CLAUDE_CODE_SESSION_ID`
for Claude) or with `BUDDY_SESSION`, or if the marker names an unsupported
harness. Elsewhere it stays silent, like every other feature-off path.
Read-only tools pass. A plain Claude hook, with no marker and no
`CODEX_THREAD_ID`, is not compared: its `session_id` is the identity. A Claude
session launched from a Codex shell inherits `CODEX_THREAD_ID`; clear it in the
launcher.

**Opt-in wiring.** After building the intended Buddy binary, use its absolute
path in a Codex hook definition. This example deliberately wires only the gate;
replace `/absolute/path/to/buddy` before installing it in a `hooks.json` layer
(which one decides when it loads; see "Which layer" below):

```json
{
  "hooks": {
    "PreToolUse": [{
      "matcher": "^(apply_patch|Bash)$",
      "hooks": [{
        "type": "command",
        "command": "{ BUDDY_HARNESS=codex /absolute/path/to/buddy gate; } 2>/dev/null || { echo \"buddy gate failed (status $?); refusing the tool call (the gate fails closed). Operator: rebuild the binary this hook names\" >&2; exit 2; }",
        "onFailure": "block"
      }]
    }]
  }
}
```

The wrapper is README's fail-closed gate line for Codex (D-107): a `buddy` that
dies before it decides (a panic, SIGKILL, a corrupt binary) exits 2, which Codex
reads as a block with stderr as the reason, and the redirect keeps a crash's own
multi-line text out of that reason. There is no `[ -x ]` guard, because wiring an
absolute path is the opt-in here, so a binary missing from that path refuses
too. The wrapper cannot block a gate that times out or whose shell never
starts: that is a failed hook, and the call goes ahead. `"onFailure": "block"`
closes it on Codex 0.173.0 and later (a timeout, a failed start, a non-zero
exit or invalid output then blocks; read in Codex's source at 0.178.0, not measured
here, nor what an older build makes of the key). Keep the wrapper too: it
covers older builds, and its reason is clearer. Adding the key to a wired gate
changes its trust hash, so Codex skips the gate until it is trusted again in
`/hooks`; the codex row below WARNs on a gate without it.

The explicit `BUDDY_HARNESS=codex` marker identifies a Codex hook even if the
hook process lacks the shell's native thread variable. It does not grant
permissions. It does make the session's root brake it: the payload's `cwd` is a
shell call's workdir (since 0.166.0), and the gate also applies the brake of
every ledger governing its own process directory, which Codex sets to the
session's root (`-C`; codex-rs 0.162.1 to 0.172.0 read, 0.172.0's `-c` layer
measured), so a paused root stops a call whose workdir lies elsewhere. Claims
stay judged by path; `CODEX_THREAD_ID` alone does not turn it on. Codex runs
each hook as `$SHELL -lc`, so a login profile that changes directory moves the
gate there, and that directory's brake, or its unreadable ledger, then refuses
every Codex call, or, from a plain one, stops none whose workdir leaves the root: keep `cd` out of login profiles; `sh scripts/env-check.sh` flags one (`login-profile-cd`, D-268). `buddy diagnose --codex-hooks <absolute hooks.json>` lists any
buddy command in a layer that lacks it (see "Offline compatibility diagnostic"). Review the exact definition through Codex `/hooks`: new or changed
untrusted hooks are skipped, so an edited gate line fails open until it is
trusted again. Configuration, trust and observed enforcement are
separate facts. The repository installer does not change Codex permissions or
hook trust. Where `${CODEX_HOME:-~/.codex}` exists, `install.sh`'s report and
`scripts/env-check.sh` each print one Codex row from that diagnosis of its
`hooks.json`: wired, wired without onFailure (a gate hook lacks the key, read
through `scripts/gate-hook.py`), NOT WIRED (no file, no gate, or a gate with
findings) or CANNOT ASSESS (unreadable, refused, the key unread, or no file
beside a hooks table in `config.toml`, which is scanned, not parsed); neither
writes there. After opting in, run an actual Codex patch against a peer-held
scope and a non-conflicting control, and confirm the former wrote nothing.
A direct `buddy gate` fixture is not proof the installed harness invoked it.

**Which layer, and trust.** Codex reads `hooks.json` (and a `[hooks]` table in
the same folder's `config.toml`) from each config layer's folder: the user layer
`${CODEX_HOME:-~/.codex}/`, the system layer `/etc/codex/`, and a project layer,
every `.codex/` from the working directory up to its project root. The user and
system layers need no project trust. A project layer loads only when the user
`config.toml` trusts that project (`[projects."<dir>"] trust_level = "trusted"`,
matched exactly on the directory holding `.codex/`, its project root, or a
linked worktree's main checkout: a trusted parent directory does not cover a
repository under it). In an untrusted directory Codex loads the layer disabled
and its hooks are simply absent, so a gate wired only there fails open with no
hook failure to see (codex-rs 0.169.0 source, D-185). Codex 0.169.0 widened
this: `codex exec --sandbox workspace-write` no longer trusts its directory
implicitly; it prints `warning: Untrusted project-local configuration is
disabled` on stderr and runs without the layer (measured once on 0.169.0).
`codex exec --trust` (or `codex review --trust`) saves the trust entry to the
user config, and refuses a project marked untrusted. In a linked worktree Codex
takes a project layer's hook declarations from the main checkout's matching
`.codex/` folder. Trust is the project's and changes what else that layer may
configure, so it is the operator's to grant, never a lane's or a script's; the
user layer, which `install.sh` and `env-check.sh` read, needs none. Project
trust and the per-hook `/hooks` trust above are two gates: a project gate runs
only past both. `buddy diagnose --codex-hooks` names the layer a file sits in
and, for a project layer, says trust decides; it does not read whether the
project is trusted.

Manual participation can still register an independent top-level worker with
`buddy hello` from its own shell before claiming. That is an explicit local
registration, not an automatic lifecycle adapter. Codex hooks remain unbound to
a harness process: a shared app-server process cannot identify one logical
thread, and a Claude ancestor must not become its process anchor. **Do not wire
Codex lifecycle events to the unfenced `hello`, `beat`, `busy`, `idle` or `bye`
hook verbs.** They refuse marked Codex hook input, including `hello --session`.
An explicit session flag does not make supplied hook input a manual registration;
manual registration requires no hook input. Run it with an empty stdin,
`buddy hello --session <id> </dev/null`: any bytes on a non-terminal stdin are
read as a hook's and refused when they are not one (D-069, D-076), and a pipe
that stays open — the stdin a tool shell or a script loop hands down — is
refused after 2 s with the same recipe rather than waited on (audit A-10). The
bound is never charged to a hook: its payload arrives and closes at spawn.

**Captured lifecycle identity.** An adapter which owns a native worker first
calls `buddy lifecycle begin --session <native-id> [--label <label>]`. It must
durably capture the returned JSON before delivering events:

```json
{"schema":"buddy.lifecycle.v1","harness":"codex","session_id":"native-id","incarnation":"captured-token","event":"begin","state":"live"}
```

The token identifies one logical registration, not a process or one turn.
`state` describes the committed lifecycle operation, not worker availability or
validation success. A failed output write can leave registration committed
without a captured receipt; stop and reconcile that uncertainty. Do not retry
begin by guessing or looking up a current token.

| Operation | Required input and meaning |
| --- | --- |
| `lifecycle begin` | Explicit `--session`; optional `--label` and `--harness codex\|claude` (default `codex`); a never-seen id needs no predecessor. An ended id requires its exact `--previous` token. A live id always refuses. |
| `lifecycle refresh` | `--session` and `--incarnation`; refreshes that live registration without reviving it or clearing idle. |
| `lifecycle beat` | Same identity; optional, repeatable `--path`, each one normalized repo-relative path (a single string flag used to keep only the last, F-26). Refreshes seen, clears idle and renews only covering claims of this incarnation. |
| `lifecycle renew` | Same identity; one to 128 `--path` flags, each a NATIVE spelling (absolute, or relative to the cwd). Renews only this incarnation's open claims covering any spelling the gate would adjudicate for that path (lexical and physical, a link's entry and its target, D-073); a path outside the repo renews nothing. Changes nothing else: not seen, not idle, no lifecycle state (D-078). An empty `--path` refuses. The receipt adds `renewed_claims`, the fenced `placed_paths`, and `unresolved_paths` for any path one of whose spellings could not be resolved. `buddy-adapter` sends it; it is not a hook. |
| `lifecycle busy` | Same identity; records prompt activity and clears idle without renewing claims. |
| `lifecycle idle` | Same identity; records an idle observation dated when Buddy received it, without reading Claude transcripts. |
| `lifecycle end` | Same identity; marks only that incarnation ended. Repeating the same end is idempotent. Claims remain for existing cleanup paths. |

Each direct command returns the same versioned receipt with its operation in
`event`. These explicit adapter commands may name a worker from a coordinator's
shell; they do not infer the caller from the directory or native environment.
They are local operator/adapter acts, never authority derived from peer text.

For native hooks, `buddy lifecycle hook --incarnation <captured-token>` reads
native JSON and maps SessionStart to refresh, UserPromptSubmit to busy,
PostToolUse to beat, Stop to idle, and SessionEnd to end. It returns `{}` on
success, including feature-off, so Stop gets valid JSON without an instruction
to continue. Missing tokens, unknown events, mismatched harness identities and
subagent identities refuse. An unreadable ledger remains an error. Keep the
original capture attached to every callback; do not load a mutable "current"
receipt by thread id when an old event arrives. Register before enabling these
callbacks: the hook mapper never begins or revives a registration on its own.

The adapter must serialize callbacks within one incarnation and distinguish
turn completion, disconnect, logical session end and process exit. The token
fences old incarnations; it does not order delayed turns within a live one.
The hook mapper does not drain inboxes. A PostToolUse renews only the claims
covering the paths its tool input names, read with the gate's bounded parser
(D-076); an event whose paths cannot be read still records the beat and renews
nothing, and busy/idle events renew nothing. Workers launched by
`buddy-adapter` install only the PreToolUse gate, so their claims are not
renewed this way: the adapter renews them from completed native writes with
`lifecycle renew` (D-078, "Claim renewal" under Structured adapters). Use
deliberate inbox retrieval and own-thread wait checks. It neither records
Claude usage nor supplies a Codex scheduler. Production worker launch/resume,
automatic wake and independently claiming subagents remain unqualified.

The opt-in native qualification command is:

```sh
python3 scripts/qualify-codex.py --lifecycle --app-server --edge-cases --shell-patch \
    --codex /absolute/path/to/codex-0.160.0
```

`--shell-patch` is the V-01 case (a held-path patch routed through the native
shell); without it the shell route goes unexercised. Each call goes by the one
route the build offers its model, its own tools or a script inside Code Mode's
`exec` (D-279); the result names it as `route`, and a build offering neither or
both fails. `--codex` must name a
build an admission record names (see "Admission records" below): the default is
whichever `codex` is first on PATH, and the runner records that version in its
result but does not refuse a newer one.
`--adapter /absolute/path/to/buddy-adapter` (with `--buddy`, and none of the
other mode flags) is the claim-renewal case (D-078). The real adapter drives
the worker, and the run checks the ledger itself. The claims covering the
written file and both ends of a move must move. The held claim behind the
denied patch and a never-named control claim must not. The journal must hold
the renewal after the wake and before idle, with the native path spellings it
observed.
It requires that Codex binary, Python, Go and loopback access. It builds
Buddy into a fresh temporary directory, creates disposable repositories and
temporary Codex configuration, trusts only its exact fixture hooks, and drives
native tools with deterministic local Responses events. It does not use real
provider inference, credentials or global hook settings. `--prepare-only`
builds and inspects the fixture without trusting or executing its hooks. The
result and event logs stay under the printed temporary root. This manual
exercise is separate from `check.sh hermetic`; its recorded result is in the
[orchestrator plan](CODEX-ORCHESTRATOR-PLAN.md#lifecycle-continuation-receipt-2026-10-04).

To install the shared skill for Codex when requested, the existing installer
accepts a destination; its backup and locking behavior applies unchanged:

```sh
BUDDY_SKILL_DIR="$HOME/.agents/skills/buddy" sh scripts/install-skill.sh
```

The fleet skill goes beside it, in `buddy-fleet` (`BUDDY_FLEET_SKILL_DIR`
overrides that). Each destination is judged before anything is written there
(D-181): the checkout's own `skills/<n>` (a live-edit link) is skipped, a
symlink elsewhere or another buddy checkout's `skills/<n>` is left and named
and the run goes on, and one elsewhere in this checkout, `/`, or a knob with a
`.` or `..` component is refused.

That user skill directory follows the current
[Codex skill discovery guide](https://learn.chatgpt.com/docs/build-skills).
Default installation still targets Claude. Installing a skill does not install
or trust a hook, start a worker, or qualify a mixed fleet.

## Upgrading and the ledger's schema

The ledger carries its schema version. A `buddy` older than the one that last
migrated it refuses to open it, naming both versions, and so the gate DENIES
mutating tools until the binary is rebuilt (D-037). The version never moves
down: rebuild the stale binary, and check that every hook line points at the
same one.

**Upgrading on macOS: delete the old binary, do not copy over it.** `cp` onto
an existing Mach-O invalidates its ad-hoc code signature and the kernel
SIGKILLs the result — measured, exit 137 on the very next run.
`go build -o ~/bin/buddy ./cmd/buddy` replaces the file, and is what
`install.sh` does, building beside the target and renaming it in only after it
runs (D-107); `cp new ~/bin/buddylist` is not safe. A killed binary
is silent on the `exit 0` hook lines and refuses every gated call (above, D-107).

### Who migrates a ledger, and the backup (D-136)

The ledger is shared by every worktree, so a newer build that migrated it
would leave every hook's older binary refusing it. An EXISTING older ledger is
therefore migrated only by the binary the hook lines run, `$HOME/bin/buddy`
(the same file, symlinks followed), or with `BUDDY_MIGRATE=1` (exactly `1`). Any
other build (`go run ./cmd/buddy`, a `go build` elsewhere, `buddylist`, whose
identity lookups then stay silent) refuses with `refusing to migrate a shared
ledger`, naming the fix, and changes nothing in it: on a
schema-bump branch, try it on a fixture repo with its own `buddy init`. After an
install, the new `~/bin/buddy` migrates each repository's older ledger on its
first open there. A fresh ledger (`buddy init` in a new repo) is created by any
build.

Every migration of an existing ledger first writes a verified copy beside it,
`buddy.db.pre-schema<N>.bak` (`N` the version migrated to; `.2.bak` up to
`.20.bak` if that name is taken: nothing is overwritten, and with all twenty
taken the migration is refused until old copies are moved aside). No backup,
no migration. `BUDDY_MIGRATE=1` is for hooks wired to another path (a Codex
hook naming one, `buddy-adapter --buddy <path>`, a non-default
`BUDDY_BIN_DIR`); it makes no older hook read the migrated ledger. An install
with a non-default `BUDDY_BIN_DIR` stops at its setup-clone step on an older
ledger in its own checkout: `BUDDY_MIGRATE=1 sh scripts/install.sh` when the
hooks run that bin dir.

### `buddy update` — reinstall from the checkout you installed from (D-110)

`install.sh` stamps its checkout's absolute path into every `buddy` it builds.
`buddy update`, run from anywhere, follows that stamp: it prints where things
stand, then runs `sh <checkout>/scripts/install.sh` from the checkout, with the
script's output passed through and its exit status as its own.
`buddy update --dry-run` prints the same report and installs nothing.

```text
buddy update: from the checkout this buddy was installed from, /Users/me/src/buddy-system (read locally; nothing fetched)
  installed  /Users/me/bin/buddy: built from 579784f2
  chat       off (kept: the installed buddy was installed with chat off; BUDDY_CHAT=on on a run changes it)
  checkout   HEAD 567a38e2, on branch main; clean
  main       HEAD is even with local main
  origin     HEAD is 0 ahead, 2 behind origin/main, as of the last fetch, 3h ago; it may have moved since
  install    brings 1 commit(s) the installed build does not have
commands you may want first:
  2 commit(s) on origin/main are not in HEAD: git -C /Users/me/src/buddy-system pull --ff-only, then buddy update again
  to see whether origin has moved since: git -C /Users/me/src/buddy-system fetch, then buddy update --dry-run
running: sh /Users/me/src/buddy-system/scripts/install.sh (from /Users/me/src/buddy-system)
```

- **It never pulls or fetches.** `buddy` makes no network call; every line is
  a local git read, and none runs a filter, hook or submodule the checkout
  configures. origin/main is what the last fetch recorded: dated by
  `FETCH_HEAD` only when that file records origin's main (a later fetch of
  anything else rewrites it), else by when the ref last changed here, and the
  report says it may have moved since. (`install.sh`'s own `go build` may
  still download a toolchain or a module it has not cached.)
- **It tells, and installs anyway,** when the tree has uncommitted changes
  (they are built in, as `install.sh` says) or is on a branch other than main
  (that branch is what gets built), naming the command that changes it.
- **`--wire-hooks`** passes install.sh's flag (D-135: append the buddy hook lines its report
  names missing to `BUDDY_SETTINGS`, default `~/.claude/settings.json`, and nothing else). It
  refuses, running nothing, a checkout whose `scripts/install.sh` lacks the line
  `# buddy-install-accepts: --wire-hooks`: an older one ignores its argument.
- **`--refresh-hooks`** passes install.sh's flag (D-232), under its own marker line
  (`# buddy-install-accepts: --refresh-hooks`), refused the same way without it. For each
  hand-installed hook copy in the bin dir (`agent-model-gate.py`, `issue-author-gate.py`, and
  `issue-read.py` beside the latter while it is wired) that EXISTS, DIFFERS from the
  checkout's and a wired entry runs (the report's decoded verdict, that very directory entry),
  install.sh writes the checkout's bytes to a fresh temp beside it, old mode, runs
  its `--self-test` under each wired entry's interpreter and flags, keeps the old bytes as
  `<copy>.before-refresh.XXXXXX` and renames it over the copy only if every run
  passes. Each gets a `refresh:` line: `refreshed`, `current`, `skipped (<why>)` (missing:
  never installed; not wired), `REFUSED (<why>)` (a symlink, never followed; not a regular
  file; another user's; wiring it could not read) or `FAILED (<why>)`, the copy unchanged.
  REFUSED and FAILED fail the install at the end (`install: FAILED — ... --refresh-hooks did
  not complete`), as a `--wire-hooks` refusal does. It installs no copy, edits no settings.
- **`--set NAME=VALUE`** passes install.sh's flag (D-271), under its own marker line
  (`# buddy-install-accepts: --set`), refused the same way without it; repeatable. It writes a
  size into the `env` block of `BUDDY_SETTINGS` (default `~/.claude/settings.json`), so nobody
  edits that JSON by hand: `buddy update --set BUDDY_HANDOFF_MAX=500k`. NAME is one of
  `BUDDY_HANDOFF_AT`, `BUDDY_HANDOFF_MAX` and `BUDDY_CONTEXT_WINDOW`, and VALUE digits, with a
  `k` or `m` if you like. Anything else is refused before anything is installed, and so is a
  file `--wire-hooks` would not write. A different value already there is REPLACED, and the line
  says both; the same one writes nothing. The previous file is kept beside it
  (`settings.json.buddy-backup-<time>`). A session already running may not read the new value
  until it restarts (not measured), and a project's own settings or a command's own environment
  may say otherwise. With `BUDDY_HANDOFF_AT` set and `BUDDY_HANDOFF_MAX` not, the install's
  `handoff:` lines name the command; that is advice, since unset is a valid choice.
- **The closing lines.** What still differs (a copy, a link to other bytes or to nothing, no
  regular file, the reader), and a missing copy a wired entry runs (it blocks every call its
  matcher selects), is named again LAST: `install: done, but ACTION NEEDED (N below)` (after a
  failure, `install: FAILED (above), and ...`), then one `install: ACTION
  NEEDED: <hook> copy differs from this checkout's: <remedy>` each, the remedy `rerun with
  --refresh-hooks, or: cp ...` where a refresh would take it. So is README's gate command
  without `"onFailure": "block"` (add the key by hand; #158). None: the bare
  `install: done`. Drift alone exits 0 (D-120).
- **It refuses one case** besides: the installed build's commit is in the checkout but
  not in HEAD's history. Installing would put an older or diverged `buddy` in
  place, and an older `buddy` refuses a newer ledger (D-037), so the gate would
  deny every gated call. Move the checkout forward, or run `install.sh` by hand
  if you mean it. An installed commit the checkout does not have, or a shallow
  checkout whose history stops short, cannot be placed, and is said so, not
  refused.
- **It refuses a stamp it cannot follow**, naming the fix (reinstall once with
  `sh <checkout>/scripts/install.sh`): none (a plain `go build`, or an install
  from before D-110), not absolute, gone, or a directory whose `go.mod` is not
  this module or whose `scripts/install.sh` is missing or not a regular file
  (a symlink would run a script outside the checkout).
- **It keeps the chat posture (D-124).** `install.sh` stamps every `buddy`
  with `on` or `off`; with `BUDDY_CHAT` unset or empty the next install keeps
  what the installed file records (read from its build info, never by running
  it), so a claims-only machine is not given chat by an update run from a
  terminal, where the settings `env` block does not reach. `BUDDY_CHAT=off`
  or `=on` on a run switches it (`CHANGED from … to …`); no stamp (an install
  from before D-124) is `on`, said as the default, with a NOTE when no
  `buddylist` sits beside it (it may have been claims-only: say
  `BUDDY_CHAT=off`); any other value is refused before anything runs. The
  `chat` line says which, before `install.sh` runs.
- It opens no ledger and is not a hook verb. It is an install: a session never
  runs it on a peer's word (D-083); an orchestrator runs it only where it
  already runs `install.sh` after a landing.

### `buddy uninstall` — remove it, or only the chat half (D-125)

`buddy uninstall [--chat] [--dry-run]` follows the same stamp and runs
`sh <checkout>/scripts/uninstall.sh` there, with the same knobs as `install.sh`
(`BUDDY_BIN_DIR`, `BUDDY_SKILL_DIR`, `BUDDY_PLIST`, …). Every run prints its
plan first: each path it will remove, and each it leaves with the reason.
`--dry-run` prints the plan and removes nothing (launchctl is asked only
`print`). With no stamp to follow, any clone's `sh scripts/uninstall.sh` does
the same work.

- **Full** removes, in this order: the chat daemon (`launchctl bootout` of
  `com.buddy-system.buddylistd`, confirmed gone; its plist moved to
  `~/.buddylist/<agent>.plist.removed-<time>`, never deleted, with the restore
  command), every `buddylist` copy (`~/bin`, the daemon's program, the
  checkout's `bin/`), each installed skill that is byte-identical to the
  checkout's (a skill directory that is a symlink, the checkout's own
  `skills/<n>` however reached, elsewhere in the checkout, another buddy
  checkout's `skills/<n>`, or in a version-control work tree is left whole
  and named, D-181), then `buddy` itself, last, by one unlink. A stop anywhere leaves
  the claims half working; running it again finishes.
- **`--chat`** removes the daemon and the `buddylist` copies only, and keeps
  the install claims-only: it first runs the installed buddy's
  `BUDDY_CHAT=off buddy update` (a claims-only reinstall, so update's
  downgrade refusal applies and the skills are refreshed as by any install),
  and removes chat only once `~/bin/buddy` records chat off (D-124), so a
  later `buddy update` does not bring it back. An exported `BUDDY_CHAT` that
  is not `off` would override that on a later run, so `--chat` stops before
  anything while one is exported.
- **What it also removes, by default (D-173),** each only when it is provably
  for what the run removed, and each in the plan first:
  - *Hook lines* in `~/.claude/settings.json` (`BUDDY_SETTINGS`): the two
    `buddylist` lines on `--chat`, every buddy line on a full run, once the
    `$HOME/bin` binary the line runs is gone (so the bin dir must be `~/bin`).
    A hook is buddy's when its command is README's, exactly (gate-hook.py's
    table; `timeout`, `statusMessage` and `onFailure` beside it are fine).
    README's shared entries lose only the hook going (`--chat` keeps `beat`
    and `bye` in theirs); an entry holding a buddy hook beside a hook of yours
    is left whole and named, and so is a line in any other spelling. The edit
    is `--wire-hooks`' in reverse: a text splice verified to decode to the old
    file minus exactly those hooks, a `0600` backup beside it, a temp renamed
    over it, and the same refusals (a symlink, a hard link, a duplicate key, a
    file changed since the plan read it, …). It is the run's LAST step, after
    buddy's unlink, so a stop anywhere leaves buddy installed and its gate
    wired; a refused edit is named and the run goes on, since README's lines
    are guarded and run nothing once their binary is gone. The Agent-model
    hook's line is never touched (D-120).
  - *MCP registrations*: each `buddylist` one in `~/.claude.json` whose
    command is a `buddylist` this run removes (or one already gone), by
    `claude mcp remove buddylist --scope local` run inside that project
    (only where its path is the directory's physical one, which is what claude
    keys it by, and only when the file read is the one claude writes,
    `${CLAUDE_CONFIG_DIR:-$HOME}/.claude.json`) and `--scope user` for a
    user-wide one, each checked again just before and read back after.
    `~/.claude.json` is never written by uninstall itself. One running another
    program is left and named; with no `claude` (`BUDDY_CLAUDE`) to run, each
    command is named for you. Each `claude mcp remove` gets
    `BUDDY_MCP_TIMEOUT` seconds (default 30, D-176); past it, its process
    group is sent TERM, then KILL 3 s later, and the registration is named
    left with its command (or removed, when the read-back finds it gone), and
    the run goes on.
  - *The chat servers' agents*, `com.buddy-system.oscar` (AIM) and
    `com.buddy-system.ergo` (IRC, D-176), each when its loaded job's program
    and its plist's are both the server the checkout's script builds:
    `scripts/get-oscar.sh` (bytes carrying open-oscar-server's `cmd/server`
    path) or `scripts/get-ergo.sh` (`github.com/ergochat/ergo`), with that
    script's pinned `vcs.revision`. Booted out as the daemon is and its plist
    moved to `~/.buddylist`, with the restore command. Anything less is left
    and named, with the rebuild that would make it provable, and never stops
    the run. A Label and a program under `~/.buddylist/` prove nothing.
    **An ergo you built another way** (`go build` of a file, whose build info
    says `command-line-arguments`; `go version -m <program>` shows it) is left
    until you rebuild it: `sh scripts/get-ergo.sh` (ergo v2.19.1 at its pinned
    commit, into `.cache/ergo-server`; it refuses a moved tag or a dirty
    tree), then point the agent at it, either by replacing the program the
    plist names, `rm ~/.buddylist/ergo-bin && cp .cache/ergo-server
    ~/.buddylist/ergo-bin` (`rm` first: a `cp` over a running Mach-O gets it
    SIGKILLed, D-107), then `launchctl kickstart -k
    gui/$UID/com.buddy-system.ergo`; or by setting the plist's program (its
    `Program` when it sets one, else its first `ProgramArguments` string) to
    `<checkout>/.cache/ergo-server` and reloading it, since a kickstart reruns
    the loaded definition: `launchctl bootout gui/$UID/com.buddy-system.ergo &&
    launchctl bootstrap gui/$UID
    ~/Library/LaunchAgents/com.buddy-system.ergo.plist`. `buddy uninstall
    --chat --dry-run` then says `would remove the launchd job
    com.buddy-system.ergo`.
  - *The model router's state* (D-179), on a full run once the
    `model-router` skill's `SKILL.md` is gone (`--chat` keeps the skill, and
    so its data): the directory router.py's `state_dir()` resolves,
    `$XDG_STATE_HOME/model-router` when that is absolute, else
    `~/.local/state/model-router`. Only router.py's own files go, by name:
    `table.tsv` when it opens with the table's header and `refused.txt` when
    it has the shape of its percent-encoded paths (lines of printable ASCII,
    no space, none empty), each a regular file you own;
    then the directory, once empty. Anything else leaves it whole, named with
    the reason and its `rm -rf` (a path holding a newline is never
    printed, so it gets neither), and the run goes on: a directory that is a
    symlink, another user's, writable by group or others, unreadable, or in a
    version-control work tree (router.py never writes there); a parent another
    user owns, others can rename entries in (not sticky), or you cannot read,
    write and search; a path that is relative or holds a newline; any other
    file, subdirectory or link in it; a scan's temporary file (router.py takes
    no lock, so a scan may be writing). Only a write, or a file that cannot be
    removed (an immutable flag), met during the removal itself leaves it
    part-emptied, and its line says so.
- **What it never touches, and names:** other settings (`BUDDY_CHAT` in `env`
  included), the checkout's `.mcp.json`, Codex's `hooks.json` (Codex's file,
  trusted by its contents in Codex's `/hooks`; its gate line has no `[ -x ]`
  guard, so it refuses once buddy is gone), a pre-commit you added README's
  `commit-gate` line to (any repo's), every ledger and the chat journal, the
  model router's state when it is left (above), `core.hooksPath`, `SKILL.md.bak` and any edited skill, the Agent-model hook's
  copy, any other `com.buddy-system.*` agent or one it cannot prove is
  buddy's (above), and every `buddylist`
  process (never signalled, D-122: after the bootout they are live sessions'
  MCP servers, and end with them).
- **What is ours** is read from the file's bytes (Go's build-info `path`
  line), never by running it. A file that is not ours is left, with the `rm`
  that removes it; a full run that leaves an executable at `~/bin/buddy` ends
  `INCOMPLETE` and exits 1, because README's gate line still runs it.
- **It stops before removing anything** when launchd cannot say whether the
  daemon is loaded, when `bootout` fails, while an install is in flight (an
  `.install-skill.lock`, or a `<target>.new-<pid>` whose pid is alive), or
  when `--chat`'s update fails or leaves no off stamp (a failed update that
  already rebuilt buddy claims-only says so: chat is then still running).
- During the final unlink, one hook that checked `[ -x ~/bin/buddy ]` just
  before may find it gone and refuse that one call; after it, no buddy means
  every hook line is silent and the gate is off. Claims stay in the ledger.
- **One lock with `install.sh` (D-126).** Both hold
  `$BUDDY_BIN_DIR/.buddy-install.lock` (a symlink naming the holder's script,
  pid, start time and checkout) for their whole run, so while one runs the
  other stops before it changes anything, exits 1 and names the holder
  (`buddy update` then says `install.sh exited 1`). A lock whose pid is gone,
  or now belongs to a process started at another time, is taken over and said
  (`lock: TOOK OVER`). A dry run takes none and says when one is held.
  `--chat`'s own `buddy update` runs inside the uninstall's lock
  (`BUDDY_INSTALL_LOCK_HELD`, set by uninstall.sh on that one command, never
  by hand), and if the uninstall ends first the lock passes to that install. Uninstall is the operator's act from a terminal, never a lane's
  (D-083).

## Claims in depth

```sh
buddy claim api-refactor --desc "reworking the handler layer" --scope internal/api
buddy ls                          # the board: who holds what, STALE where a holder has gone quiet
buddy ls api-refactor             # those claims' rows alone (exact slugs); exit 1 names each with no row (D-218)
buddy ls --all                    # open claims and the newest 25 closed; a last line counts the rest (D-244)
buddy ls --all=every              # every claim ever recorded, uncut
buddy release api-refactor
buddy release api-refactor api-refactor-shared   # several: ONE transaction, all or nothing (D-093)
buddy who api-refactor            # every scope of the claim, one per line, uncut (D-094)
```

One `--scope` per path. A comma list is refused, and nothing is written: `a,b`
would be one literal path covering neither `a` nor `b` (D-066). The refusal prints the repeated-flag form when that can be pasted back
as typed:

```
buddy: scope "pkg/a.go,pkg/b.go" holds a comma, and --scope takes ONE path; nothing was claimed. Repeat the flag: --scope pkg/a.go --scope pkg/b.go
```

Every listing prints a claim's scopes the same way: joined by `, `, each one
token, with a space inside a scope shown as `␣`. So a scope that holds a comma
(a row from before the refusal) reads `pkg/a.go,pkg/b.go`, and a claim on both
files reads `pkg/a.go, pkg/b.go`.

A claim is granted whole or refused whole, and a refusal names **every**
collision, not the first. To see the conflict set before taking anything:

```sh
buddy claim api-refactor --dry-run --desc "…" --scope internal/api --scope docs --scope cmd
# REFUSED: docs  (overlaps "docs" held by repo/s-82bacdd8, claim "docs-pass")
# would claim: internal/api, cmd
# dry run: 1 conflict(s); nothing was taken          (exit 4)
```

It writes nothing and exits non-zero on any conflict, so a scripted caller
cannot read "some of it was free" as "go ahead". A claim a holder refuses, and a
dry run that forecasts one, exits **4**; every other failure (not a repository,
no ledger here, a flag it does not know) exits 1, and a bare `buddy` exits 2, so
a script can tell "held: wait or ask" from "wrong place" (D-088). The slug comes
first: `buddy claim --dry-run x …` is refused naming that order. The "not a git
repository" and "no ledger at" errors name the directory buddy looked from; run
buddy from inside the repository, or a worktree of it, whose ledger your peers
use. A second clone's `buddy init` would make a ledger that coordinates with
nobody. An **unrenewed** claim still
refuses — staleness marks, it never reaps — and both the refusal and the dry run
say so, keyed on what the ledger knows about the HOLDER (D-090), because
"somebody is working on this" and "somebody left" need different next moves and
only one of them is `buddy claim` again:

```
# REFUSED: docs  (overlaps "docs" held by repo/s-82bacdd8, claim "docs-pass")
#            — claim unrenewed 34m; holder seen 5s ago; it still refuses, so ask the holder: buddy msg docs-pass
# REFUSED: api  (overlaps "api" held by repo/s-16c16a94, claim "api-work")
#            — STALE: claim unrenewed 3h, holder not seen 3h; it still refuses, so ask the operator
```

A claim renews only when a tool call names a path it covers, so a working
holder's claim goes unrenewed whenever it is parked or editing elsewhere; that
is the first line, and the holder is the one to ask. STALE means the holder
itself has gone quiet: not seen for 30 minutes, or every registered process
`GONE`. A holder that ENDED is said to have at any age (`open ENDED` in `ls`),
with what frees its claim. A `.buddy/slot/` claim names a resource no tool call can
renew, so a live holder's slot carries no mark at all. `ls`, `who`, `whose`, the
hello digest and the commit gate use the same judgement.

A scope is freed by `buddy release`, by orphaning of a holder that has **said
`bye`** — which runs in the `bye` itself when that confirms the exit (D-301),
and otherwise at any session's `hello`, at a plain `buddy sweep`, and first
inside every `buddy claim` — or, for a holder that went silent without
saying so, by the operator: a holder whose every registered process is `GONE`
(a crashed pane) with a plain `buddy bye <id>`, which refuses while any of them
runs, and then `buddy sweep`; any other with `buddy release <slug> --session
<id>`, or `buddy sweep --force` once it has been silent 24h. The refusal, `who`,
`whose`, the gate's deny and the commit gate name the bye on the GONE arm only,
first saying the holder may be a `--bg` lane an idle hour stopped, resumable
with `claude attach <8hex>` if `claude agents` lists it (D-261), and one more state: a holder whose session row is MISSING (only a hand-edited
ledger gets there) still refuses at every door, is shown as MISSING, and is
freed only by `buddy hello --session <id> </dev/null`, then `buddy bye <id>`,
then a plain `buddy sweep`, the recipe each of them prints (D-211); a `bye`
refused because a registered process still runs means the holder is alive: ask
it to release, or end it with `buddy bye <id> --force`. After a `bye` that did
not confirm an exit (`/clear`, a typed one), `buddy ls` shows the claims `open
ENDED` until something orphans them, and the PreToolUse gate still denies an
unclaimed edit under them until then (the deny says which command frees them).
After a confirmed one peers may edit those files at once, uncommitted changes
and all. `release --session <ended id>` releases nothing and says, for each claim
it named, whether it is still open and what frees it. A `claim --dry-run` says what it would
displace:

```
# note: internal/api is held by ENDED session repo/s-82bacdd8 (claim "api-work", scope "internal/api"); a real claim frees it
# would claim: internal/api
```

And a holder that is finished with part of a claim hands back the named
scopes, exactly as claimed, rather than saying so in prose the gate never
reads:

```sh
buddy release api-refactor --scope docs     # still held: internal/api, cmd
```

Releasing the last scope releases the claim. Releasing `pkg/sub` from a claim
that holds `pkg` is refused: prefix scopes have no subtraction, and the only
other answer would be `pkg` still held with success reported.

**Shared claims (D-042).** A file that every lane appends to (a playbook, a
decision log) gets a claim other lanes can join instead of queueing behind:

```sh
buddy claim playbook-a --shared --desc "append the retry rule" --scope docs/playbook.md
buddy claim playbook-b --shared --desc "append the cache rule" --scope docs/playbook.md   # admitted
buddy claim rewrite --scope docs/playbook.md
# REFUSED: docs/playbook.md  (overlaps "docs/playbook.md" held SHARED by repo/s-5d6c5614, claim "playbook-a")
# SHARED: the 2 conflict(s) above are held --shared, so claiming --shared would clear them; …
```

The rules:
- Two shared claims may overlap.
- A shared claim and an exclusive one refuse each other, in both directions.
- A slug is still one holder.
- The gate still wants a claim first: an edit under someone's shared claim is
  denied until you hold a claim of your own covering the path.
- Re-claiming without `--shared` makes the claim exclusive again.
- `--shared` is refused on anything that reaches `.buddy/slot` (a slot is
  capacity 1), including `.buddy` itself.

What "shared" does **not** mean is "append-only": the gate sees a path, never
a diff. Two holders that read the same version and both write can lose one
edit, so re-read before you write. This only works if the file is claimed
`--shared` from the start. One lane holding it exclusively still blocks
every other lane, which is how two rules in the [field notes](wishlist.md) (§7) lost their home.

**Parked riders (D-133).** A lane's pane can close at READY without its paths
blocking the next lane built on the run's tree:

```sh
buddy release item --to orc-proj --in-run run-7        # the recipient must hold the open run run-7
buddy claim next --desc "…" --scope src/a.go
# REFUSED: src/a.go  (overlaps "src/a.go" held by orc, claim "item")
# PARKED: a holder above is a rider parked in run run-7, its work in that run. Only if your tree is built on that run's tree: --based-on run-7 without --shared; …
buddy claim next --desc "…" --based-on run-7 --scope src/a.go     # admitted
buddy release item --outcome pass --note <sha>         # the coordinator, at landing
buddy release item --unpark                            # or: withdraw one rider, the claim stays open
buddy release item other --in-run run-8                # or: park claims you keep, in a run you hold
```

The rules:
- A claim parked in an open run yields to an exclusive claim declaring that run,
  and to nothing else. `claim`, its dry run, `release --to` and the gate all ask the same
  question; the gate and commit gate read the caller's own open claim covering the
  path, so an edit needs that claim first.
- Only the parked side yields. A peer's active claim, a slot, a slug and a rider
  of another run still refuse a declarer, and a claim with one exempt path and one
  held path is refused whole.
- A claim parked in an open run declares nothing: its `--based-on` sleeps, and `ls`
  says `(declares nothing while parked)`, until it is unparked or that run closes.
  So two parked claims declaring each other's runs refuse each other at every door,
  until one side is unparked, re-claimed with its `--based-on` or handed on plain, or a
  run closes. A claim handed on parked goes beside a rider only to that rider's holder;
  parked in place, it reports the overlap instead.
- A shared claim declares nothing either: `--shared --based-on` over an exclusive
  rider is refused. Where D-042 admits it, it is granted with a note, and `ls` says
  `(declares nothing while shared)`. On a path any exclusive claim covers, at most
  one session passes the gate. Such a pair already standing (an older binary's grant,
  or a shared rider unparked) is revoked by nothing: the rider refuses it at `claim`,
  the gate and a transfer to a third session, until its holder narrows, releases, or
  re-claims `--based-on` without `--shared`, which a peer's shared claim still refuses.
- An exclusive rider of an open run beside an active shared claim refuses a peer both
  ways: `--shared` meets the rider, `--based-on` the shared claim. `claim`, its dry run,
  the gate (three, then a count) and a door leaving your claims so name whom to ask.
- A run is an open claim holding `.buddy/slot/<its slug>`; off it, its riders read
  closed. `--in-run` refuses a recipient not holding it, and a claim carrying a `.buddy` scope. `--based-on`
  naming a closed run declares nothing and says so; naming a slug no row has, or an
  open claim that is no run, refuses, exit 1. A sweep deleting a closed run's row
  makes it the first kind, and its riders print an empty run slug.
- A re-claim takes what it is given, as with `--shared`: without `--based-on` it
  drops the declaration, and a parked rider's re-claim withdraws it from the run
  (its dry run does not say so).
- `--in-run` with no `--to` parks claims you keep in a run you hold, all or nothing:
  a rider whose run closed, one you unparked, your own work. It refuses what a
  parking `--to` refuses. No path changes hands, so an overlap does not refuse it:
  `overlap stands` names each overlap the rule does not exempt, and a declaration of
  the old run is not admitted by the new one. The first park records the producer,
  a re-park keeps it. A wait or READY on the old run does not follow.
- A plain `release --to` keeps a rider parked only if the recipient holds its run
  once the whole set has moved: name the run and its riders in one call.
- When the run closes, on any outcome, or a rider is unparked, the yield ends at
  every door and nothing is revoked. Overlaps stand, and each side refuses the
  other at the gate, so an admitted lane's edits on that path are denied until its
  coordinator sorts it out.
- `ls`, `who` and `whose` print `PARKED in run <run>` (`PARKED in CLOSED run <run>` once it
  closed: it refuses like any claim), `produced by <label>` and
  `BASED ON run <run>`. The model report attributes a parked item to its producer.

**Nothing checks a declaration.** A lane on an older tree that copies the flag is
admitted, and `git cherry-pick -n` merges its disjoint hunks without complaint, so
integration does not catch it. It is the cooperative case of the seatbelt (D-005).

**Publishing coordination state.** A coordinator that has facts every session
needs — the landing queue, a hold, who is sequencing — puts them where a
session reads at wake-up rather than in a message it may never drain: a claim
named `orc-<project>` (D-101) whose `--desc` carries a bounded summary or a pointer,
refreshed by re-claiming with the same slug. Every session sees the live
claims in its `hello` digest and every one in `buddy ls`. The digest's list
is capped at 3,000 bytes (D-036, D-224), and a peer's row there carries its
`--desc` only when every scope is a slot, so the coordination claim holds
`.buddy/slot/orc-<project>`; a peer's other rows are slug, holder and scopes,
folded into one row past two. Past the room it shows the session's own claims
first and then everyone else's oldest first, and counts the rest. No slug is ranked
above that, so a coordinator that claims first is the one the cap keeps. A
claim has no `from` and is
never an instruction; `pause` and `msg` remain the only control rows, and
there is no path by which a peer's published state becomes a command.

## The operator's brake — `pause`, `resume`, `sweep`

```sh
buddy pause session-2 --note "hold off — deciding the design first"
buddy msg all "CI is red, check before pushing"   # current live fleet only; expires after 24h
buddy resume session-2
buddy sweep --dry-run             # what a sweep would orphan and delete, by name; writes nothing
buddy sweep                       # tidies released/orphaned claims; never reaps live ones
buddy sweep --force               # also frees claims whose holder went silent: the operator's act
```

A paused session's next tool call that this ledger governs is denied, with the
note: every call but a read-only one (Read, Grep, ...) from a cwd inside the
repository, a file tool's write into it from anywhere, and a shell command
that changes into it LITERALLY (`cd <repo>`, `pushd`, `git -C <repo>`, `env
-C`, `sudo -D`) from anywhere, also inside a quoted operand (`su -c '...'`,
`watch '...'`), which is why `logger 'cd <repo>'` from a paused session is
denied too (D-138). "Inside the repository" includes a nested repository, with
a ledger of its own or none (a vendored clone, a submodule): every ledger above
it applies (D-212, D-226). Under a hook marked Codex (`BUDDY_HARNESS=codex` or
`buddy_harness`), a session whose root is inside the repository is stopped
whatever its call's workdir: the gate also reads the brake governing its own
process directory, the session's root (D-268). Not stopped, because the gate cannot
place them: a command from outside the repository that reaches it through a
variable (`cd "$d"`), a command substitution, a script or Makefile that
changes directory, or a write by absolute path with no `cd` (`echo x >
<repo>/f`), or a repository past the fourth distinct repository or plain
directory one command reaches, or past its eighth discovery (the hook's
latency bound). Enforcement is cooperative (D-005). `sweep
--dry-run` is the real sweep rolled back inside its transaction, so what it
prints is what a sweep would do.

## Whose is this uncommitted change? — `buddy whose`

A claim is *declared intent* over a scope. It cannot answer a different and very
common question: **whose is this uncommitted change?** Without an answer, a
message about one ("whoever owns the CHANGELOG edit") is addressed to nobody and
every recipient rationally ignores it — which is what happened in one run, to
seven sessions at once. Delivery was never the missing piece; addressing was.

```sh
buddy whose CHANGELOG.md           # BOTH registers: CLAIMED BY, then DIRTY IN
# CHANGELOG.md
# CLAIMED BY   changelog-pass           repo/s-5d6c5614          held 34m
#              scopes: CHANGELOG.md
# DIRTY IN
#   repo/s-5d6c5614   live          2m  uncommitted    34m  this worktree
#   repo/s-82bacdd8   live STALE   39h  uncommitted     2h  other worktree: /path/to/wt-2
buddy msg repo/s-5d6c5614 "your 0.1.20 bullet goes stale with my change"
```

The second session to modify a file another session already has uncommitted is
also told once, at the moment it happens, in the same PostToolUse context the
inbox uses.

Three things it deliberately is **not**:

- **Not a lock.** It is an observation of the working tree, not a declaration
  over it. Nothing is blocked, nothing is reserved, and `buddy claim` stays the
  only thing that reserves a scope. Announced is not locked; observed is less.
- **Not attribution by guesswork.** Only a tool call naming a path attributes it.
  `git status` reports the *union* of every session's edits in a shared checkout
  and attributes none of it, so it is used only to *retract* paths that have
  become clean. A file written by a Bash command is reported as dirty-but-
  unattributed rather than pinned on whoever scanned last.
- **Not silent about what it cannot see.** "No session recorded it" and "the file
  is clean" are different answers, and `whose` distinguishes them.

A `.buddy/slot/` path is never a file, so `whose` of one prints its claims and
`DIRTY IN     (not applicable ...)`, and consults no git.

Holders that have gone quiet are still reported — their edit is still sitting in
the tree, so it is still a collision — but they are labelled `live STALE` or
`ended`, and no message target is offered for someone who cannot answer.

The notice never fires across worktrees: two sessions with the same relative path
dirty in different checkouts are editing different files. `whose` reports them
anyway, labelled, because it answers "who do I talk to?" rather than "am I in
conflict?".

A row whose worktree no longer exists is **hidden and counted**
(`(N row(s) recorded in a worktree that no longer exists, not shown)`), in `whose`
and in `who`'s `DIRTY PATHS`; nothing is deleted, so a directory that comes back
brings its rows back (D-218). A removed worktree is a case no scan reaches, so its
rows otherwise stay until the 30-day sweep: one ledger held 165, at most 4 in a
worktree still on disk. Gone means a stat of the row's (folded) key finds nothing
AND git's worktree list names no existing directory with that key; git unreadable
hides nothing.

## Messages — `buddy msg`

A message is signed with the sending session's **label**, which the recipient
can always answer to (`buddy msg <that label> …`); `--from <tag>` adds a tag
after it. It is signed with the label because a message once went out signed
with a claim slug whose claim had been *refused* — so it never opened, so the
reply bounced with `no such target`, at the one party trying to unblock the
sender.

A session id in the environment that this ledger does not know as a live
session (it never said hello here, or it ended) signs `unregistered s-<8hex>`,
the short form a hello under that id would mint, with `--from` a tag after it
(`unregistered s-66a24e29 (review)`); it is never signed as the operator, and
never refused (D-105). The result line says so and names the fix:

```text
queued for bravo — …; message #12; signed "unregistered s-66a24e29": your session id was not found as a live session in this ledger (never said hello here, or ended); `buddy hello --session 66a24e29-… --label <name>` registers you here
```

The stamp is a notice, not a reply address: unlike a label it resolves to no
target, so a reply waits for the label the sender registers. Only the bare
terminal, with no session id in its environment, signs as `operator`, or
`operator (<tag>)` with `--from` (D-206); a sender holding a space or a delimiter
renders quoted, `["alpha (tag)"]`.

With no text on the command line, the body is read from **stdin** — unless stdin
is a terminal, where it prints the usage line rather than waiting at a cursor:

```sh
buddy msg all <<'EOF'
gate is green on main; take the next bundle
EOF
buddy msg bravo --dry-run "would this arrive"   # resolves and measures, sends nothing
```

The body is capped at 4096 bytes **as the inbox will render it**, not as you
typed it: a line break renders as `⏎`, which is three bytes, so a body that fits
in raw bytes can still overflow. Over the cap is refused naming both numbers,
because a message shown cut is the same silent failure as one never sent.

Flags go **before** the text. A word after it that spells one of `msg`'s own
flags or a help flag (`buddy msg bravo hello --dry-run`, `... <finding>
--measured "<what>"`) is refused, never sent as text and never read as a flag:
a declaration is never guessed from the body (D-045, D-210). `buddy msg bravo
-- hello --dry-run` sends those words as text; any other dash word is text.

**Targets.** `pause`, `resume` and `msg` all take the same target: `all`, a
session id, a label, an `s-<8hex>` short form, or an **open claim slug** — slugs
included because that is how peers address each other. Matching is exact. A
full session id wins first, ended or not; then live sessions are matched (label,
short form, then an open slug a live session holds), and ended rows only when
nothing live matches (D-139), so a slug handed to a successor reaches it past
the ended lane that wore it as a label, and a label reused after a lane ended
reaches the live wearer. Two live wearers of a label refuse, and the ended rows
are not tried. `pause` and `resume` resolve the word again inside their write
and refuse, writing nothing, if it now names another session, none, or several; both echo
the session reached (`= session <id>`, and `which has ENDED` when it has; `all`
echoes as `all`). `resume`
also names each pause still braking that session (a fleet-wide one, or a row on
a name another session also wears, which it leaves on) and, when it cleared
nothing, the pauses standing on others, so a word that moved since its pause (a
slug released, a label an ended lane wore) says whom to name. It lifts rows on
the resolved id, on the word as typed, and on the resolved label only when no
other session has that name as its id or label (D-145). Anything else exits non-zero and writes nothing, rather than
queueing a row that would match nothing and reporting success. `buddy msg all` goes to the sessions
live at send time; a session created later never inherits it, and an
undelivered broadcast expires after 24 hours. `hello` takes its label from
`--label`, or else from `$BUDDY_LABEL` (D-089), so a launcher that sets
`BUDDY_LABEL=<lane>` on the lane's tab makes `buddy msg <lane>` reach it. A
supplied label is 1-64 of `a-z 0-9 . _ -`, a letter or digit at each end, not
`all`, `operator`, `you`, `agent` or `s-`-led, and not another session's id or
another live session's open, unparked slug (D-206); a derived default label and
your stored one re-asserted are never checked. A hook's `hello` with one outside
that registers you under your stored or default label and says so in the digest;
a hand-run `hello` or `lifecycle begin` refuses and writes nothing. `hello`
warns, once, when your `--label` (or `$BUDDY_LABEL`) is already worn by another live session: every `pause` or `msg` to
that label is refused as ambiguous, naming the live candidates.

**What a send reports.** `msg` reports what the ledger holds about its
recipient, never a prediction (#24, D-032). One observation
leads it, most-alarming-first — `it ENDED 2h ago; nothing reads this unless that session
id helloes again` (naming the open claims a plain `buddy claim` displaces),
`its registered harness process (pid N) is GONE`, `bravo last reported idle 2h
ago; … delivery waits for its next tool call`, `NOT SEEN FOR 2h, past the 30m
stale mark`, `registered 30s ago and not seen since`, or `last seen 4s ago` —
and then how many earlier messages to it are still undelivered, with the age
of the oldest, which is the fact that proves a channel is not draining. With no
live harness process registered to the recipient (a Codex session, which no hook
binds, or a Claude one not yet bound), the arm keeps its words and adds that the
ledger cannot say it is a Claude Code session: under Codex no tool call delivers
mail, its own `buddy inbox` does. It never says *delivered*, because delivery is
the recipient's act on its next tool call or `buddy inbox`; `buddy who <target>`
is the check afterwards, and its `INBOX` line dates the oldest undelivered row. No idle row and a recent beat is `last seen
4s ago`, never *busy*.

**Waking a session at its prompt (D-039).** A quiet recipient (an idle
report, not seen past the stale mark, or registered and not seen since) gets
the harness wake address appended to its result line when the ledger knows
exactly one live harness process for it and that process's message socket
exists. It goes on the same line (D-041) because a sender that read
`msg … | head -1` lost it when it was a second line, and an idle lane stayed
unwoken:

```sh
buddy msg bravo "take the router bundle"
# queued for bravo — bravo last reported idle 10m ago; delivery waits for its next tool call; to wake it now: SendMessage to "uds:/tmp/cc-socks/21180.sock" with the text "buddy mail #7 is queued for you (20:28:40Z): run buddy inbox" (D-039; a different permission mode holds it for its user); this copy stays queued either way
```

The same wake also goes to stderr as one line,
`buddy: message #N to bravo is queued; to wake it now: …`, because a sender
that discarded the result line as a receipt (`>/dev/null`) lost it (issue
#42). Not when stderr is the same open file as stdout (`2>&1`, a pipe of
both, one terminal): that reader already has it on the result line, and used
to get it twice (D-097). Stderr stays empty when there is no wake.

**No wake when the recipient's block exits on the message (D-249).** Where
the address would be named, but the message lands the recipient's open mail
wait (the wait's own predicate, read after the insert) and that
declaration's `wait --for-mail --block` is running, the clause is ``no wake
needed: its running `wait --for-mail --block` exits on this message (D-249)``
instead, with no address and nothing on stderr: the block's exit is the
harness's wake, and a SendMessage beside it cost the sender a request and,
where both fired, the recipient a second turn. "Running" is observed, never
inferred from the row: the block holds an flock(2) on
`~/.buddy/blocks/<declaration>.lock` while it polls, and `msg` probes it
without blocking. A mail wait declared without `--block`, a block that was
ended or killed (TaskStop, a crash), one still starting, or a sender with another `HOME`
reads as no block, and the wake is named as before. `buddy sent`'s
re-suggested wakes are unchanged.

**The recipient's prompt size (D-252).** A named wake is followed by the
recipient's last observed prompt, in the roster's words: `…; this copy stays
queued either way; its prompt was 276k (turn 13m ago)`. A wake opens a turn
that re-reads that whole prompt (a mean of about 1.06 M prompt tokens a wake
turn, four weeks), so a sender can hold or batch a wake to a large session.
It is the observation `who` reads, for the current incarnation only, one
request stale by construction; nothing observed adds nothing, and the clause
before it is byte-identical. `release --to`'s notice carries it too; `buddy
sent` and the no-wake note do not.

The wake's text names the message id and the UTC time the wake was named
(D-059, D-132), because Claude Code drops a peer message identical to the previous
one from the same sender: with one fixed text, a second wake to the same lane
was lost. It still carries no body.

`buddy` wakes nothing. It is a binary, and it cannot call the harness's
SendMessage tool or type into a pane. The sending *agent* decides whether to
use its own SendMessage, under its own permission rules. The wake carries no
content: the message stays in the ledger, fenced, and arrives when the woken
session runs `buddy inbox`. Measured on two sessions opened for the purpose:
- It wakes an idle session with no keystroke.
- It arrives marked as another session's message, with the sender's pid
  verified by the host, and never as the operator's turn.
- A body cannot forge the wrapper: the harness escapes the tag.
- It drained a queued buddy message end to end.

A recipient in a different permission mode holds the wake for its user. The
queued copy is there either way.

**Mail at the end of a turn, and from a subagent (D-099).** A message that
lands between a session's last tool call and its Stop is caught there: the
Stop hook (`buddy idle`) checks for queued mail in the same transaction as its
idle mark. If there is any, it prints a Stop
`{"decision":"block","reason":…}` whose reason is the fenced inbox block, and
the turn goes on one step with it; the session is not marked idle. A turn a
Stop hook already continued (`stop_hook_active`) is never held again, and
adapter mail never holds one. `msg` re-reads the idle mark after its insert,
so a Stop that lands between its observation and its write still gets the
wake named. A tool call made inside a subagent (its hook payload carries
`agent_id`) beats for the session but drains no mail and consumes no LANDED or
authority notice: its output reaches the subagent, not the session. The
SessionStart a subagent's compaction fires under the session's id (it carries
`agent_id` from Claude Code 2.1.323) registers, prints and drains nothing. Every
drain holds the ledger's write lock from its read to its mark, so parallel
tool calls deliver a message once.

**Owed mail at the end of a turn (D-242).** A session that holds an open
claim, has exchanged a direct message with a live peer since it started, and
has no wait open and pending (none, cleared, LANDED or past its deadline
all count as none) is told so by the same Stop: one line, "BUDDY: you hold a claim and
a live peer has exchanged mail with you this session, but no wait is
declared…", saying first that a job or subagent of its own still running needs
none (D-262), then naming `buddy wait --for-mail --block` and `buddy wait --until
2h`. With mail queued the line sits between the lead and the inbox block;
without, the idle mark is written as before and the Stop holds the turn one
step for the line alone. Never when `stop_hook_active` is true, so never twice
in a row; a pending timer or claim wait silences it, a pending mail wait only
while the Stop input's `background_tasks` lists a running shell task whose
command, word by word, holds `buddy wait` or `buddy fleet wait` and
`--for-mail` (its block): a missing or null key, a value that is not a list, or
an entry whose type, status or command is not a string silences as before,
while a valid `[]` does not (D-261 R3; `msg`, with no Stop input, judges as
before). Such a running block also silences it while the ledger still holds
the mail wait open, LANDED or EXPIRED, a coordinator's included: mail drained
in the turn lands the wait before the block's next 15 s poll, and a wait
armed over it would end that block 4, a wake for nothing; its own exit opens
the next turn (D-276). A shell at least 1 s old under
the session's own registered harness process silences it too, unless it holds a `.buddy/slot/orc-`
claim; a sample that cannot say keeps the line (D-263). Under the same exception,
a `background_tasks` entry of type `subagent` and status `running` silences it
too; another type or status, or an entry that does not read, does not, and
`msg` cannot see one, so its clause still prints (#194). The holder of that claim,
a coordinator, gets its own wording: arm ONE mail wait now, its own job running
or not, because the job's notice comes when the job ends, not when a lane's mail
does (#193). Broadcasts, operator mail, adapter
mail and a peer that said bye do not count. On a home and a fleet ledger it
counts either, and names `buddy fleet wait` when only the fleet owes. A read
error prints nothing. `msg` says it first (D-247): a send after which this
Stop would hold for the line, judged over the same ledgers, ends its result
line with "no wait declared: if this response ends your turn to rest for a
reply, run `buddy wait --for-mail --block` under run_in_background in it;
working on, arm nothing (D-247)" (`buddy fleet wait`
when only the fleet owes; "a job of yours running or not" in place of "to rest
for a reply" for a coordinator; never under Codex, whose Stop holds nothing).

**Mail under Code Mode (D-195, D-287).** Claude Code's experimental Code Mode runs
hooks on background code's output, and when that output lands after the
turn's Stop, no hook's context in the turn it opens reaches the model
(measured on 2.1.325: two messages marked delivered unread). So `busy` on a
prompt with `source: poll_event` only retracts the idle mark, and `beat` on a
call a script made (a `tool_use_id` that starts `repl_` or `toolu_cc_`, or ends
in a UUID) or on a REPL call re-reported late (`tool_response.late`) beats like
a subagent's call and drains nothing. Mail
waits for the next main-thread call, the REPL call's own PostToolUse when its
script settles in its turn, or the Stop.

**Re-reading a message (D-099).** `buddy inbox <id>` (or `#<id>`) re-prints
one message addressed to you, by id, label or a broadcast that named you,
whatever its state, fenced as a drain prints it, then one line saying whether
it was delivered (and when), is still queued, or expired. It marks nothing.
Another session's message, an unknown id and adapter mail all get the same
refusal, with no body.

**Correcting a message (D-043).** Every send prints its id (`; message #12`),
and every delivered line starts with one. A sender corrects its own earlier
message with `--supersedes`:

```sh
buddy msg all --supersedes 12 "grep -c counts LINES; use grep -o | wc -l"
# queued for all — …; message #13; corrects #12, which 4 of 9 addressed session(s) have a recorded delivery of
```

The correction goes to exactly #12's audience: the same session, or the same
broadcast snapshot. Nothing is withheld. A session that has not drained #12
yet gets both, linked, and the links sit between the id and the
peer-controlled `[sender]`, so no message text can forge them:

```
  #12 SUPERSEDED by #13 (below) — [orchestrator] count with grep -c
  #13 CORRECTS #12 (above) — [orchestrator] grep -c counts LINES; use grep -o | wc -l
```

A session that already had #12 is told `CORRECTS #12 (reached you 20m ago)`.
`buddy sent 13` lists every addressed session with its standing on #13 and on
#12: `delivery recorded 3m ago`, `queued`, or `expired undelivered`. Those are
the only words. A recorded delivery means a hook wrote the message into that
session's context, never that it was read. `buddy sent` with no id lists your
last ten sends.

A session that still has the message queued, and that `msg` would have named a
wake for (quiet, one live harness process, its socket there), gets the same
`to wake it now: …` clause after its `queued` (D-052). In the list, a direct
send carries it on its line, and a broadcast says how many of its sessions can
be woken and that `buddy sent <id>` names each address.

Only the sending session can correct a message; the operator at a bare
terminal can correct only messages sent with no session. A message whose
sender is unknown cannot be corrected by anyone. That covers every message sent
before D-043, and any send from a session id that did not resolve.

**Saying what a message is (D-045).** A send can declare what its body is, at
most one of three kinds:

```sh
buddy msg bravo --lead "maybe the socket path is too long"
buddy msg bravo --measured "failing tests, ./internal/... only" "76 / 3 / 24"
buddy msg charlie --relay bravo "tmpfs is 3x faster on the store package"
```

The recipient sees the declaration on the row itself, before the sender:

```
  #12 declared LEAD — [alpha] maybe the socket path is too long
  #13 declared MEASURED "failing tests, ./internal/... only" — [alpha] 76 / 3 / 24
  #14 declared RELAYED from "bravo", not re-measured — [alpha] tmpfs is 3x faster …
```

It is the sender's claim and never buddy's check. `--measured` requires the
scope: what was counted, and over what. A relay does not carry the relayed
figure's scope as a field, so put it in the body. With no flag, a message renders
exactly as before.

## One session, every register — `status` and `who`

```sh
buddy status                      # everything the ledger holds about YOU (a bare `buddy who` is the same)
buddy who <id|label|s-id|slug>    # the same report for any name a session answers to
buddy who <target> --exit         # its EXIT line alone: a pipe (`| grep EXIT`) returns the filter's status (D-218)
# * repo/s-16c16a94  (16c16a94-…)  live  started 3h  seen 2m  idle 2m  pid 30479  pane tmux:%3
# CLAIMS HELD  2
#   api-work                 held 2h   scopes: internal/api
#   docs-pass                held 20m  scopes: docs  unrenewed 40m (yours: still refuses peers until you release it)
# DIRTY PATHS  3 recorded to this session (observations, not locks): internal/api/x.go, …
# BASE         079dd6a7 (3 behind main, 12m ago), as of its last reported turn
# INBOX        1 undelivered
# NONE         adapter, wait, waiters, authority
# JOBS         1 shell(s) running directly under its harness process (pid 30479) when sampled: pid 81311 12m — untracked by the ledger; closing its pane may end them
# EXIT         2 claim(s) held; no wait declared; 1 shell(s) running under it (JOBS above) — ending now would free the claim(s) with no outcome, or leave them held; `buddy release <slug>` first: api-work, docs-pass
```

An unrenewed claim's note is written to its reader: "yours" when the session
asking is the holder, by session id (the environment's, or `status --session`
with none there), and "holder seen 2m ago (still refuses — ask the holder)" to
anyone else, a caller nobody named included (#195; `whose` too).

A session has four names — its id, its label, the `s-<8hex>` short form, and
whatever claim slug peers address it by. `who` resolves any of them exactly as `msg` and `pause` do
(an open slug resolves; a released one does not) and prints the whole record.
The `JOBS` line (D-065) is the one line not read from the ledger: the shells
still running as direct children of the session's registered harness process,
with pids and ages and never a command line. It is how a session that says it
"holds nothing" is caught still running a gate script or a watcher. It cannot
see a job that exec'd into another program or runs under a wrapper, and it
says "cannot say" (never "none") without a live registered process or on a
platform whose process table it does not read (only macOS is). A Codex
session always gets "cannot say": its hooks bind no harness process (D-068),
so its account of its own jobs is in its words, never on this line.
It samples what is present: a job that died leaves nothing here, so "no shell
found" never says a job finished, let alone passed. The `JOB` line is the other
half (D-131), printed only for a claim that declares a job with `claim --job
<pid>`: `alive`, `GONE` or `CANNOT SAY`, naming the pid and the claim. buddy
records the pid with the process's kernel start time and this boot's id, so a
pid reused by another process, or a reboot, reads `GONE`. `GONE` says the process
ended and nothing about how: a tier that finished GREEN prints the same line as
one that was killed, and the tier's final status line, which buddy does not read,
is the result, for the invocation declared. Output growth proves neither
completion nor progress. No reading releases a claim or refuses a call, and `who`
exits 0 as ever. `who <slug>` reads that claim's job; named any other way, it
reads every claim the session holds. `CANNOT SAY` means no identity was readable:
a platform with none prints it for every declaration (only macOS reads one, and it
is measured only there), and macOS prints it when the kernel gives no answer. Name
the tier's own process, never a wrapper's: a wrapper that outlives its tier reads
alive over a dead one. `--job` on a re-claim replaces the declaration, a re-claim
without it keeps it, `release --to` carries it. A pid not running at declaration
is granted, the claim's result line says it already reads GONE, and it reads GONE
until a re-claim names another job, saying buddy never saw it run, as a mistyped
pid reads this too; only a malformed pid refuses.
`status` alone may end with a `SIDECAR` line (D-243): the ledger it read has a
`-wal` or `-shm` this process could not open for writing (probed after its
store closed); while one refuses, every write to that ledger fails, `hello` and
`beat` with no output. It names each file, the OS's answer and what restores it (a `chmod`
where it is yours, else its owner or the operator; never delete a
`-wal`). It refuses and repairs nothing and never changes `status`'s exit
status. A ledger file that itself refuses the write gets no line (the verb's
text says so), and nor does a fleet beside it (`buddy fleet status` reads it).
A register that holds nothing prints no row of its own: it is named on ONE
`NONE` row (D-244), so an absent register still reads as "none", never as left
out (D-023). `CLAIMS HELD`, `JOBS` and `EXIT` always print; a `WAITED ON` asked
for by `who <slug>` prints even when no one waits.
Named by a claim slug, `who <slug>` reports the holder, and its `WAITED ON` line
lists only the waits on THAT claim and names it (`WAITED ON    on claim "run32" by
3 session(s), ...`); named any other way, it lists the waits on every claim the
session holds (D-092). A name with a slash that resolves to nothing suggests
`buddy whose <path>`.

The `EXIT` line answers the close test in one line (D-092): the claims held, the
wait declared (with `LANDED` or `EXPIRED` once it is over), and the jobs clause
(`no shell found running under it`, `N shell(s) running under it`, or `its
shells: cannot say` — never "none" when it cannot see), and, once one was
observed, `browser tools used 3m ago (a call observed, not that a tab is open)`
(D-134). Then the consequence for the claims.
It is a **description of what the ledger would be left holding**.
It is not permission and it is not proof that killing the session is safe:
a coordinator can report that a session is safe to release and cannot obtain
consent to end it — there is no `buddy exit`, and there will not be one,
because it would be used in good faith on a relayed instruction and the
sessions that correctly refuse would look obstructive. The operator ends a
session with the `pid` or the `pane` on the row.

## The roster — `buddy sessions`

```sh
buddy sessions                    # the roster; --by started for arrival order; --all folds nothing
# * repo/s-16c16a94  live         started 10h  seen 4s   /path/to/repo  (16c16a94-…)  idle 7m  claims 2  claude-opus-5/xhigh prompt 377k turn 7m cache 1h hot 53m
# - repo/s-299a236a  live STALE   started 15d  seen 12d  /path/to/repo  (299a236a-…)  PAUSED
# - repo/s-68a57050  ended 29d    started 36d  seen 34d  /path/to/repo  (68a57050-…)
```

Every age carries its own word, because one unlabelled column next to `live`
reads as uptime and was time-since-last-tool-call: a session ten hours old that
had just heartbeated rendered as `9s`. `started` dates *this incarnation's*
registration, `seen` the last hook that spoke for the session (or, D-086, the
last non-hook verb its harness ran as it), and the state
word carries its own age when the state is a dated event (`ended 29d`).
`--by started|seen` picks which of the two orders the rows, both newest-first,
live rows always above ended ones. The first column is a gutter: `*` is the row
you are calling from, `-` is everyone else, and every row has one so the field
count never depends on which row you are reading.

By default the roster lists the rows you can act on (D-091): live rows, and rows
ended in the last 24 hours. Rows ended earlier, and live rows whose every
registered process is `GONE` (a pane closed without its SessionEnd hook, 68 of
119 closes on one fleet), fold into one trailing line, printed only when
something folded:

```
# (+ 612 ended more than 24h ago, 147 live with every registered process GONE — not listed: buddy sessions --all)
```

`--all` lists every row. Your own row is always listed. An ended row carries no
model, prompt or cache note: those answer which live session to hand work to
(D-123). Nothing in the ledger
changes: a folded live row is still live to `who`, `msg` and the gate, and
`buddy bye <id>` or `sweep --force` stay the ways to end one.

Peer text in a column — a label, a slug — is rendered so it stays **one
whitespace-delimited token**: spaces show as `␣`, the way newlines show as `⏎`
everywhere else in this tool. A label is a minimum-width column and free text,
so without that a session could label itself `repo/s-aaaaaaaa ended 9d` and own
the state column of its own row.

The annotations after the id are what an orchestrator picks on:

- `PAUSED` — the operator's brake is on this session. Its next tool call this
  ledger governs will be **denied** (the brake section says which), and
  without this the row just says `live`.
- `idle 7m` — the session finished a turn that long ago and has run no tool
  since: it is waiting for a human, not working. This is the annotation that
  inverts the default order's meaning — `seen` ranks the session hardest at
  work FIRST, which is the opposite of "who can take the next task".

  **Absence is not evidence of busy.** `Stop` is a hook line a machine may not
  have, so a row with no `idle` has simply not reported. And the catch worth
  knowing before you route on it: an idle session is also the one that will
  not *see* a `buddy msg` until something opens its next turn: the prompt that
  opens it carries the mail in through `busy` (D-040), and failing that its
  next tool call does. It is the session that can take work and the one that
  needs a poke, which `msg` names the address for
  ([Waking a session at its prompt](#messages--buddy-msg), D-039). A session that
  has not STARTED yet is the exception:
  `hello` drains the inbox into its SessionStart digest (D-034), so work
  queued for a session before it starts, resumes or compacts arrives with its
  first prompt, bounded to fit the digest after the claims list, which comes
  first; anything that did not fit is counted and arrives on the session's
  next tool call.
- `claims N` — open claims held now. The names are in `buddy ls`; the row
  carries the count, because a slug is 128 bytes of free text and a session may
  hold several.
- `pid 30479` — the harness process this row IS: the `claude` process the
  session's hooks were spawned by, found by walking up from the hook (by exec
  path and `argv[0]`; by the kernel's `p_comm`, which cannot tell a background
  lane from a session, only where those cannot be read). It is what the
  operator kills to end the session without asking it — a coordinator can
  report that a session is safe to kill and must never be able to obtain
  permission to kill it, and a pid on the roster keeps the coordinator out of
  that loop. `pid 30479 GONE` means the process is no
  longer there (killed without `bye`): diagnostic only, nothing ends or reaps
  on it. Two pids on one row (`pid 100,200`) is a session id opened twice
  (`--resume` while the first still runs); the row ends only when the last one
  says `bye`. A row with no `pid` is **unbound** — its `hello` was hand-run or
  predates this, and its `bye` ends it as it always did. A `claude --bg` lane
  renames its own process `claude bg-spare`; that retitle is matched too, before
  the exec path (which ends in `claude` too, measured on Claude Code 2.1.354;
  D-282), so its row names the lane itself, the pid `claude agents --json`
  shows, and not the shared `claude daemon` above it, which outlives every lane (D-058).
- `pane tmux:%3` — the terminal the harness inherited its environment
  from (`TMUX_PANE`, or herdr's `HERDR_PANE_ID`, which wins when both are
  set), read at registration: which
  window on the operator's screen this row is. Buddy never acts on it. A
  `claude --bg` lane has none: its environment is that of whichever
  `claude --bg` or `claude attach` started the claude daemon, any terminal's,
  so its retitled row records none rather than a wrong one (D-058, D-261).
- `claude-opus-5/xhigh prompt 90k turn 4s` — what the session is running and
  how much context it was last seen carrying. The model and the effort are read
  from the same record as the counts and printed only when it recorded them:
  across this box's transcripts the model discriminates (six `claude-opus-5`,
  one `claude-fable-5`) and so does the effort (six `xhigh`, one `high`), and
  two sessions on the same model at different efforts are different
  instruments. `beat` reads the tail of the session's own transcript (the
  hook JSON already names the file) and stores the newest turn's token counts:
  input + cache read + cache write, because a cached token occupies the window
  exactly like a fresh one. **No message text is ever stored or printed** —
  counts, a model id and two timestamps.

  It says `prompt`, not "context left": that is the last prompt the model was
  handed, and the session has been working since. The sample is refreshed by
  every tool call and by the `Stop` hook, so a session that has gone quiet at
  its prompt still reports the size it finished on rather than freezing at its
  last tool call. The turn's own age prints
  beside it always, so a reading taken six hours ago cannot be mistaken for one
  taken this second — a peer that has compacted from 90k to 20k since is
  exactly the wrong session to pass over.

  A percentage appears **only** against a window somebody stated: the size
  Claude Code reports in its tool and Stop hook payloads (measured on 2.1.354;
  D-284), or one you declare, which wins:

  ```sh
  export BUDDY_CONTEXT_WINDOW=1M     # or 200k, or a bare token count
  # repo/s-16c16a94  live  started 10h  seen 4s  …  prompt 90k/1.0M 9%  turn 4s
  ```

  It is never inferred from the model: a session running the 1M-token variant
  writes the same model string into its transcript as the 200k one, and 90,499
  tokens is 45% of one window and 9% of the other. With neither, the row prints
  the count and no percentage. So does a request no tool or Stop hook has
  reported on yet, such as the last one of a turn read by the next prompt's hook,
  whose payload carries no size: the percentage returns with the next tool call.

  The same count can tell a session when to hand its work to a successor
  (D-055). Declare a size on the one process that should hear it — the
  orchestrator, not its lanes:

  ```sh
  BUDDY_HANDOFF_AT=500k claude      # same spellings as BUDDY_CONTEXT_WINDOW
  ```

  Or for every session, the first orchestrator included, in the `env` block of
  `~/.claude/settings.json` (`"env": {"BUDDY_HANDOFF_AT": "400k"}`): measured
  2026-09-29, a settings `env` entry reaches the `UserPromptSubmit` hook's
  environment. `install.sh` reports whether it is set there (D-064).

  With the `busy` hook wired, a prompt opening a turn of any kind carries one
  line when its last observed prompt reaches the size, and again at each
  further 25k past it (D-096):
  `BUDDY: your prompt was 507k at your last observed request (turn 3m ago), at
  or past the 500k you hand off at (BUDDY_HANDOFF_AT) — a coordinator finishes
  its round and hands off (buddy-fleet skill, "Handing off a coordinator"); a
  lane finishes the tool step in hand, writes no state note and hands its claims
  on with PAST SIZE+DONE (buddy skill, "Landing through an orchestrator" step
  5)` (D-254). It says "last observed" because the number lags one
  request. Unset, unparseable or under, it says nothing. It never rides
  `beat`, and it refuses nothing. When compaction is enough, the harness's
  own `--autocompact <size>` is the tool instead.

  `buddy claim` prints the same line after its result when the claimer, at or
  past its declared size, takes a NEW item (D-224): a slug it did not hold,
  with a scope outside `.buddy/slot/`, that neither extends a held slug
  (`<held>-…`) nor is extended by one. The claim is made either way and its
  exit code is its own; a refresh, a slot or a sibling says nothing.

  A coordinator can let a nearly finished session run past the size, up to a
  maximum you declare (D-270):

  ```sh
  buddy extend <lane> --at 400k --for "fold the last review round, then READY"
  ```

  The caller must be a coordinator: it holds the open claim `orc-<project>` (the
  main checkout's directory name) or, beside another coordinator,
  `orc-<project>-<n>` (D-294). The target is any one live session of the
  repository, the coordinator itself included. The size must be at most `BUDDY_HANDOFF_MAX`,
  declared beside `BUDDY_HANDOFF_AT` (`"BUDDY_HANDOFF_MAX": "500k"`); unset or
  not a size, nothing is granted. `--for`, 1 to 512 bytes, is recorded and
  never checked. The grant is a row in the ledger, tied to the session's
  incarnation, so `/clear` or an exit ends it; the newest one stands, and one at
  or under the declared size withdraws it. The same call queues the session's
  message, `EXTENDED to 400k …` (D-286), and its result line names the message
  id and, for a resting session, the wake, as `buddy msg` does; a coordinator
  extending itself is sent none. The message is not the grant: the row is.

  The line above then waits for the granted size and says whose grant it is:
  `… at or past the 400k you hand off at (extended by orc-1; BUDDY_HANDOFF_AT
  is 300k) — …`, and again at each 25k past the declared size. `buddy claim`'s line on a new item
  stays at the declared size, since the allowance is for finishing. The
  roster prints `prompt 320k granted 400k`, from 340k `NEAR granted 400k`,
  then `OVER handoff 400k`, and
  `buddy who` a `HANDOFF` row. Each reader counts a grant up to the maximum
  its OWN environment declares, so lowering the variable binds a grant
  already made, and a session that declares none is told at 300k as before
  (its `buddy who` says `not counted here`). It refuses and allows no tool
  call. A fleet's own ledger takes none, and `fleet-report.sh`'s count below is
  of the declared size, extended sessions included.

  Before the size, once, at 85% of it (D-274, #215), busy says `BUDDY:
  NEARING your handoff size: your prompt was 262k at your last observed
  request (turn 3m ago), past 85% of the 300k you hand off at
  (BUDDY_HANDOFF_AT) — a lane sends its coordinator ONE message beginning
  NEARING SIZE (this size, what is left, its own estimate of the tokens to
  finish) and works on; …`. A grant moves it to 85% of the granted size and
  re-arms it, unless the grant found the session already past that point. It
  is said again only after the prompt falls under 85% of the declared size,
  and not on the way back down from the size line. The session holding
  `orc-<project>` itself (a repository's ledger, a size declared; a second
  coordinator, `orc-<project>-<n>`, has only its lanes' own messages) is then
  told once
  per session: ``BUDDY: NEARING their handoff size (each told past 85% of it):
  bravo (262k, turn 3m ago) — answer each in this turn: `buddy extend
  <label> --at <size> --for "<what is left>"` (up to 500k) …``, at most 12 a
  prompt, only sessions whose own busy said the line (at their own size) and
  that have not reached the size since (its line and PAST SIZE+DONE follow).
  The roster prints `NEAR handoff 300k` from 85% of the reader's size,
  `granted 400k` wherever a counted grant stands, and `NEAR granted 400k`
  near it. Both lines refuse nothing; the lane's report is a peer's message.

  The roster says it too, to whoever reads it (D-113): a live row whose last
  observed prompt is at or past the size declared in the READER's environment
  prints `prompt 342k OVER handoff 300k turn 3m`, so an orchestrator sees
  which lanes are past it. The size is the reader's because the ledger does
  not store each session's own; a lane launched with its own `--env
  BUDDY_HANDOFF_AT` is judged against the reader's. An ended row keeps its
  prompt and gets no word. A word only: it sorts, colours and refuses nothing.
  `scripts/fleet-report.sh` counts the same sessions per ledger
  (`handoff: N not ended at or past 300k`) and lists each by its `s-<8hex>`.

- `cache 1h hot 48m` — which prompt-cache lifetime the session's last turn
  wrote (the API offers 5 minutes or 1 hour) and how much of it is left; past
  it, `cache 1h cold 3m` says how long ago it lapsed. A peer whose cache is
  warm is cheap to hand the next task to; one whose cache has lapsed rewrites
  its whole prefix on the next request. The tier comes from the same
  transcript record as the counts (`usage.cache_creation`), the clock is the
  turn's own time printed just before it, and a record that wrote both tiers
  prints `cache 1h+5m` and is judged by the shorter one. No tier recorded
  prints nothing — an older harness that wrote no such object was not on the
  5-minute tier, it was silent.
- `waiting 1h12m` — the session has **declared** a wait (`buddy wait`, below),
  dated by the declaration. It does not reset when the session's keep-alive
  pings, though `idle` does: a scheduled turn runs both the `UserPromptSubmit`
  and the `Stop` hook (measured), so `idle` is the truth about the last turn
  and `waiting` is the number to read. `waiting 1h12m LANDED` / `EXPIRED` means
  the clock and the claims say the wait is over and the session has not
  checked yet.
- `base 079dd6a7 (2 ahead, 3 behind main, 12m ago)` — the commit the
  session's tree was on when its last reported turn ended (the `Stop` hook
  reads `HEAD`), and where that commit stands against the local `main` (else
  `master`) **now**. The lag is computed when the roster is read, because
  main moves without the session doing anything. `on main`, `3 behind main`
  and `2 ahead of main` are the other shapes. Measured case (#28): a
  session three landings behind reported a shared file at 1999/2000 lines
  while main was at 1736, and it went out as a fleet emergency. `ahead`
  alone is unlanded work. `ahead` and `behind` together is a tree to rebase
  before its numbers mean anything about main. An observation with an age,
  like the rest of the row: it refuses nothing, and a session without the
  `Stop` hook wired prints none (D-038).
- `…; carries 1 commit main DROPPED: 8ace1954` — the base is built on a commit
  main once had and has since rewritten away (an amend, a reset, a rebase of
  main). Main's reflog is the evidence: a commit reachable from a former tip
  and not from the current one was dropped. A healthy worktree branch never
  prints this, because its unlanded commits were never on main. Measured case
  ([field notes](wishlist.md) §16): a peer rebased silently onto a commit main had amended
  away twice. When the reflog is off or has expired, nothing prints, so no
  tail means no drop is recorded, not that main was never rewritten (D-048).

## Authority files — `buddy authority`

```sh
buddy authority                       # CLAUDE.md and AGENTS.md (always)
buddy authority add docs/playbook.md  # at most 8; every entry is a stat per tool call
```

A session's copy of `CLAUDE.md` or `AGENTS.md` is a snapshot from session start, and a
compaction carries it forward faithfully. A coordinator nine hours into a run
quoted a sentence that had been corrected on disk seven hours earlier, and
every check it could run said current — main had moved zero commits, because
the correction was in a commit its snapshot already contained. Buddy knows
when each session started, so `beat` now says, **once per change, on the next
tool call**:

```
BUDDY: CLAUDE.md changed on disk 10m ago, AFTER this session started (2h ago) — the copy in your context may be stale; re-read it before quoting or acting on it.
```

The notice fires when the file's modification time is later than your start
AND its contents are not the copy you are last known to hold: the one `hello`
found when you started, the one your own Edit or Write of it left, or the one
the last notice announced (D-167). So a checkout or worktree that writes the
same bytes says nothing, and neither does your own edit; a merge or pull of
your own that brings in other bytes is announced, because your copy is then
stale. `buddy status` carries an `AUTHORITY` line that says only the first
half: the modification time is later than your start. Neither says you have
not re-read it since, nor, in a linked worktree, that `main` has moved, since
the file there changes only when that worktree pulls.

## Waiting without going cold — `buddy wait`

```sh
buddy wait --on api-work --until 3h --note "then: rebase, run check.sh"
# WAITING on claim "api-work" (held by repo/s-4856919d, seen 3m ago) — deadline in 3h0m; note: then: rebase, run check.sh
# the holder is not told of this wait: ask it now what it is running, how long it has left, and to release as soon as it is done — buddy msg api-work "<ask>"
# keep-alive: cache 1h tier (last written 2m ago): arm nothing if a wake is due within 50m (a job's exit, a promised message); else `/loop buddy wait check` in THIS session, no interval (it self-paces; an interval makes a cron); woken first: `buddy wait clear`, then stop the loop (ScheduleWakeup stop: true)
/loop buddy wait check               # typed in the WAITING session: its own scheduler, self-paced, NO interval
# STILL WAITING on claim "api-work" (held by …, seen 3m ago) — 1h12m so far, deadline in 1h48m; next check in 50m (3000s from now)
# last observed request 50m ago read 398k, wrote 1k (mostly read from the cache)
# … and once the holder runs `buddy release api-work`:
# LANDED: claim "api-work" released 20m ago — the wait is over after 2h1m; stop the /loop that runs this check (schedule no further check)
# note: then: rebase, run check.sh
buddy wait ls                        # every open wait, oldest first     buddy wait clear   # withdraw yours
```

The keep-alive line above is said in full on a session's first wait of its
incarnation; every later one in that incarnation is one shorter line with the
same command, skip and stop step, marked `(in full on this session's first
wait)` (D-244). A wait declared for another session (`--session`) is always in
full: its reader is the declarer.

**Ask the holder as you wait (D-130).** A wait is a ledger row; nothing sends
it to the holder, which sees it only where somebody looks (`status`, `who`,
`wait ls`) or in the waiter list its release prints. So the declaration's
second line names the message to send, one `buddy msg` per claim, pasted back
only when it reaches that holder alone (otherwise `<the holder of "slug">`).
A holder whose processes are all GONE, or that has not been seen for 30
minutes, gets `STALE: "<slug>" (<holder>); ask the operator` instead, as the
STALE views say; one that said bye was already refused by `wait --on`. No line
for a claim you hold yourself (`--session <other>`), nor for a `--ready`
rider's live integrator: its READY message is that conversation. Under
`--block` the line is read only at the exit, so send the message first. Words
only; nothing is sent.

**Blocking instead of a loop (D-095).** `buddy wait --on <slug> --block`
declares the same wait, then stays running and exits with the verdict,
printing the line `wait check` prints: 0 LANDED (released, an outcome, or
handed to you), 3 EXPIRED, 4 cleared or replaced by a newer declaration, 5 the
session ended. Run it under the harness's run_in_background and the harness's
completion notice is the wake; buddy still wakes nothing. It re-reads the
ledger every 15 s and never writes a check (the keep-alive counters stay the
loop's), so it keeps no cache warm: a park past about 50 minutes on a 1-hour
tier still arms `/loop buddy wait check`. A timer (no `--on`) with `--block`
is refused. It replaces the `until buddy ls | grep …; do sleep 60; done` loops
one fleet wrote 15+ of.

```sh
buddy wait --on api-work --until 3h --block     # run_in_background; exit 0 when api-work lands
# WAITING on claim "api-work" (…) — deadline in 3h0m
# the holder is not told of this wait: ask it now … — buddy msg api-work "<ask>"
# BLOCKING until it lands: the ledger is re-read every 15s (reads only; not a check) — exit 0 LANDED, 3 EXPIRED, 4 cleared or replaced, 5 this session ended
# LANDED: claim "api-work" released 4s ago — the wait is over after 41m; stop any /loop that runs `buddy wait check` (schedule no further check)
```

**Waiting for a message (D-208).** `buddy wait --for-mail [--until <dur>]
[--block]` lands when you have mail: a direct message to this session that is
still queued (whenever it was sent: mail the drains have not handed you yet
counts), or one sent after the declaration, delivered or not (so a message you
already read with `buddy inbox` still ends the block instead of leaving it to
its deadline). A broadcast never lands it, nor does your own send, nor adapter
mail. It names no claim: `--on` or `--ready` with it is refused, and so is a
mail wait declared for another session (`--session`, or a `$BUDDY_SESSION`
that is not the harness's): the block's completion notice reaches only the
harness that ran it. It is also refused over your own open `--ready` wait,
which it would replace, dropping your READY; `buddy wait clear` drops that
deliberately. The verdict line names the sender from the ledger (its label and
short id, or `a sender with no session`), never a sender's `--from` text, and
says how to read the message: plain `buddy inbox` while it is queued, `buddy
inbox <id>` once a delivery is recorded. `wait clear` on a mail wait whose mail
has come closes it as landed and prints the same MAIL line. The keep-alive
line's stop step differs: woken by the mail, clear nothing; woken by anything
else, leave the wait standing unless you no longer want the message.

```sh
buddy wait --for-mail --until 90m --block       # run_in_background; exit 0 when mail comes
# WAITING on mail (a direct message after #1412, or one still queued; a broadcast or its own send does not land it) — deadline in 1h30m
# BLOCKING until mail lands it (a direct message to this session; a broadcast or its own send does not): … — exit 0 LANDED, 3 EXPIRED, 4 cleared or replaced, 5 this session ended
# MAIL: #1421 from orc-3 (s-d31d610f), queued for session lane-x — read it with `buddy inbox`; the wait is over after 12m; stop any /loop that runs `buddy wait check` (schedule no further check)
```

A session parked waiting for a peer — a claim to be released, a serialized
hour-long test tier, a review slot — runs no turn, and every prompt-cache
entry here is written on the **1-hour tier**. Past the hour its next request
re-writes the whole prefix at twice the base input rate. Measured over 14
days of this box's transcripts: 187 requests after a gap over an hour re-wrote
54M tokens, 108 of them under four hours. A cache **read** costs a tenth of
base and restarts the hour, so one cheap request inside each hour is all it
takes; and because that request is a tool call, `beat` drains the parked
session's inbox as well, which nothing else was doing.

**Most parks have no claim to name** (D-054). A session waiting on its OWN
background run (the test tier it started, which on one fleet now takes 62–94
minutes), the integrator of a shared run (`wait --on` refuses your own claim),
and a lane that has handed its work in and waits for its orchestrator or the
operator are all parked on nothing buddy holds. The timer form covers them:

```sh
buddy wait --until 2h --note "own tier run, ~80 min"   # no --on: expires at the deadline, never lands
# WAITING on a timer (no claim named: it never lands, it expires) — deadline in 2h0m; note: own tier run, ~80 min
# keep-alive: cache 1h tier (…): arm nothing if a wake is due within 50m (…); else `/loop buddy wait check` in THIS session, no interval (…); woken first: …
# a timer never lands: it ends at its deadline or at `buddy wait clear`
/loop buddy wait check
# … the run's completion notice (or a message, or the operator) wakes the session first:
buddy wait clear                                        # then stop the loop: ScheduleWakeup stop: true
```

Measured over that fleet's week (129 sessions): 3 declared a wait and 1 armed
the loop, and 145 of 149 wakes after an hour came back cold, against 0 of 19
after 50–60 minutes. The one that armed it, an integrator, read the cache on
20 of 20 checks through its own tier runs. Wakes by what woke them, cold and
within four hours: the operator typing 37, a peer (the orchestrator) 29, the
session's own run finishing 26 — every own run past 60 minutes came back cold.
`hello`'s help line names the timer form; the skill says when to use it.
`scripts/wake-report.sh` re-measures all of this from the transcripts.

**The trigger is the session's own.** `buddy wait` records what the session
is waiting on (open claims of other sessions, resolved once to their claim
ids; no `--on` is a plain timer), until when, and a note to itself. The
session then arms its **own** harness scheduler with `/loop buddy wait check`.
Buddy never wakes, schedules or types into anything. The **zero-code form**
of this feature is the operator typing that same `/loop` line into a parked
pane by hand. Each check prints one verdict — `STILL WAITING` (with when the
next is due), `LANDED` (with the note), `EXPIRED`, or `NO WAIT` — and every
verdict that ends the wait says to stop the loop. `beat` also says `LANDED`
once on a Claude Code session's next tool call, so a session that never armed a
timer learns anyway (a Codex session has no beat: its `buddy wait check` says
it). A refused `claim` prints the `buddy wait --on …` line that would wait for
it; it never registers one.

**Self-paced is the form: `/loop` with NO interval (D-203).** Claude Code's
`/loop` reads a leading `30m` or a trailing `every 50m` as an interval and
makes it a cron; 50 minutes does not divide the hour, so it is rounded. The
declaration's line used to end `, every 50m`, and a coordinator obeyed it as
`17,47 * * * *`: 7 fires in a 4h30m wait instead of about 4. The line now
names the bare command in backticks, says "no interval", and its fixed words
carry no "every" (a label or path in it is not fixed, but the line's own words
always follow it, so nothing it names can end the line). It also says when to arm nothing (a wake due within 50 minutes, such
as a background job's exit or a promised message: that wake comes back warm)
and the stop for a session woken first: `buddy wait clear`, then
ScheduleWakeup with `stop: true`, the dynamic loop's cancel (a lane woken 40 s
before its 1800 s wakeup, which it left armed, paid 5 stale requests). Buddy
cannot know when the session expects its wake, so that is the session's
judgement. The check paces from itself: `next check in 50m`, or less when the
deadline is sooner. It does not pace from the ledger's cache clock, which lags
one request, because a check runs before its own `beat` records it; a formula
built on that clock pinged twice per period. Fifty minutes, not fifty-eight,
because the scheduler times the wake from the scheduling call and fires up to
58 s late (measured: it rounds up to the next minute). Scheduled firings
measured warm at up to 3,602 s after the previous request and cold at 3,633 s
and beyond. The harness's own tool text says any delay up to an hour wakes
warm; measured, 9 of 11 one-hour wakes came back cold. A fixed interval
(`/loop 30m`) still keeps the cache warm, at two checks an hour instead of
1.2; it is no longer advised.

**What a keep-alive costs,** per hour of waiting, at list rates (1h write 2×
base; reads $0.50/M on Opus 5, $0.20/M on Opus 5.5, $0.25/M on Fable 5.1), for
a 400k-token prefix. A check is ONE tool call but a turn of about THREE requests
— the check, the scheduling call, the end of the turn — each reading the whole
prefix (measured over 20 fires: median 3, mean 4.05; D-054 corrected the table,
which had priced a check as one read). No verb prints a dollar figure; pricing
is external and changes:

| | Opus 5 | Opus 5.5 | Fable 5.1 |
| --- | --- | --- | --- |
| One cold re-write | $4.00 | $3.20 | $8.00 |
| One check (3 reads) | $0.60 | $0.24 | $0.30 |
| Keep-alive per hour (1.2 checks) | $0.72 | $0.29 | $0.36 |
| Break-even wait length | ~5.5 h | ~11 h | ~22 h |
| Saved on a 65-minute wait (1 check) | 85% | 92.5% | 96% |
| Saved on a 4-hour wait (4 checks) | 40% | 70% | 85% |

The table assumes the median three reads and a wake before the next check. At
the measured mean (4.05) every cost is a third higher and break-even is about
4, 8 and 16 h. A timer that runs to its own deadline pays one more check at it.
Pinging more often than the check says costs in proportion and keeps nothing
warmer: the one session measured using the loop scheduled every 25 minutes (the
harness's own suggestion for an idle heartbeat) against the check's 50, as a
heartbeat for other work.

Hence a **required deadline**: default 3h, ceiling 12h (refused above it).
The question that matters is whether the session will be resumed at all, and
the declaration is that knowledge written down by the one party that has it.
No open wait means no ping. A session on the **5-minute tier** gets no
keep-alive: keeping a five-minute entry warm costs 1.5× base per hour against
a 1.25× re-write. The wait is still recorded, and the declaration and the
check both say why.

What it deliberately is not:

- **Not a reservation.** A wait reserves nothing and refuses nothing. No gate
  or claim reads it, and a waiter has no more standing on the scope it waits
  for than anyone else. `release` names the sessions waiting on a claim, and
  `who` shows `WAITING` for a waiter and `WAITED ON` for a holder, as
  information only.
- **Not inferred.** A refused claim, an idle report and silence are not waits.
  No row means the session has not said.
- **Not a check anyone else can run.** `wait check` speaks only for the
  session the harness names (`$CLAUDE_CODE_SESSION_ID` or `$CODEX_THREAD_ID`): it records a keep-alive and can clear a
  LANDED verdict, and neither is true of a check typed in another shell.
  `buddy who <target>` and `buddy wait ls` look from outside without touching
  anything.
- **Not durable across a restart.** The harness keeps scheduled tasks for the
  session only, not on disk. `hello` restates an open wait and asks the
  session to re-arm the loop only if it finds none scheduled. After a `bye` and
  a resume, `hello` names the earlier run's wait as ended and prints the line
  that would declare it again.

## Resource slots — a claim on `.buddy/slot/<name>`

```sh
buddy claim box --desc "check-all pid 16087 since 14:02" --scope .buddy/slot/box
# … run the suite …
buddy release box
```

```sh
# a second session, meanwhile:
buddy claim mine --desc "check-all" --scope .buddy/slot/box
# REFUSED: .buddy/slot/box  (overlaps ".buddy/slot/box" held by repo/s-4856919d, claim "box")
# SLOT: .buddy/slot/box is a shared resource, not a file — do not start the job it guards until it frees; buddy who <slug> counts who else is waiting
# to be told when it frees: buddy wait --on box
```

Claims reserve paths, and some of what sessions contend for is not a path:
the local test box (one `check-all` at a time), a serialized hour-long tier,
`main` during a land. When the protocol for those lived in chat ("ask before
you start", "tell me when you're off"), it had no state. Three sessions were
each told, correctly, that their run could overlap the tier, and the sum was
four suites against a serialized 60-minute tier with timing legs. Nobody
authorized that load, and only the coordinator could see it (#27).

A claim on a path under `.buddy/slot/` is the reservation. Nothing new was
built for it: scopes are never checked against the filesystem, so no file
exists there or needs to. The claim is exclusive and names its holder. A quiet
holder still refuses and the refusal says so (D-022). `release` frees it.
`buddy wait --on box` queues on it with a `LANDED` verdict when it frees, and
`buddy who box` prints `WAITED ON by N session(s)`, which is the queue. Every
session's SessionStart digest lists the holder, and re-claiming refreshes the
`--desc`. The reserved prefix only adds the `SLOT:` line to a refusal and a
dry run, so a refused session does not treat the refusal as a file collision
it can work around.

What to know before relying on it:

- **Hold the slot in the session that runs the job, and release it when the
  job ends.** A holder that says `bye` stops refusing (D-026). The ledger
  records sessions, not jobs, so a job still running after its session ended
  is unguarded from that moment.
- **Capacity is 1.** A counted resource (a 4-slot review API) has no verb that
  hands out a free one of N. That waits until a fleet run shows one contended.
- Scopes still contain by prefix. A claim on `.buddy` or `.buddy/slot` takes
  every slot at once. `.buddy/slots/x` is not a slot.
- Cooperative, like every claim. A session that runs the suite without
  claiming is not stopped. The claim makes the holder visible and the
  collision refusable, and that is all it does.

### The browser slot, and what `who` observes (D-134)

A session driving a browser tool whose tabs or running job live in that session
holds `.buddy/slot/browser`, its description naming what is open or running, and
releases it when the browser work is over. Closing the pane loses them, and they
pass every other part of the close test. The slot does not move: a handoff or a
lane replacement hands on every other claim, and its holder stays open until it
releases. `release --to` refuses every claim whose scope overlaps the slot.

Whether or not a session took the slot, `buddy beat` records its calls on these
MCP servers, matched by exact tool-name prefix: `mcp__claude-in-chrome__`,
`mcp__playwright__`, `mcp__plugin_playwright_playwright__`, `mcp__Claude_Browser__`,
`mcp__remote-devices__Claude_Browser__`, `mcp__chrome-devtools__`,
`mcp__plugin_chrome-devtools-mcp_chrome-devtools__` and `mcp__browser-use__`. A
repo's own server does not match, nor does a browser server under another name.
`who` and `status` print the age of the newest call on the EXIT line, with no
expiry, for the incarnation that made it. It refuses and releases nothing.

No clause means none was observed, never that none was made. `buddy beat` on
`PostToolUse` with matcher `*` (README's hook wiring) sees a completed call; a
matcher that excludes those tools records nothing and is named by `install.sh`.
Two optional entries, added by hand or, when `install.sh` names them missing, by `install.sh --wire-hooks` (D-135), see the rest (#71): `PreToolUse` sees a call
before it runs, so one in flight shows, and `PostToolUseFailure` a call that
failed. There beat records a browser call and nothing else, prints nothing, and
the line ends `exit 0`, so it cannot block a call; a busy ledger can hold it 5 s
a wait. `install.sh` says when they are missing:

```json
{"PreToolUse": [{"matcher": "mcp__.*", "hooks": [{"type": "command",
   "command": "[ -x \"$HOME/bin/buddy\" ] && \"$HOME/bin/buddy\" beat 2>/dev/null; exit 0"}]}],
 "PostToolUseFailure": [{"matcher": "mcp__.*", "hooks": [{"type": "command",
   "command": "[ -x \"$HOME/bin/buddy\" ] && \"$HOME/bin/buddy\" beat 2>/dev/null; exit 0"}]}]}
```

The age does not say whether that call is still running. The reading misses what
an earlier incarnation left open (a `--resume` after a `bye`), anything before a
`/clear` (a new session id), and every Codex session or adapter worker: their
lifecycle beat records no browser call. A call made with its cwd outside the
ledger's repository lands nowhere: beat picks the ledger from the payload's cwd. A hook delayed across a `bye` and a `hello` is credited to the new
incarnation, because the payload names none.

### The memory slot — `buddy mem` (D-238)

A machine-wide admission slot for HEAVY starts, so sessions in every repository
cannot all start a test run in the same minute (#144: twelve lanes resumed 3 s
apart froze a 24 GB laptop twice). It is OFF until the operator runs
`buddy mem init [--floor-gb <n>|auto]`; `~/.buddy/mem/config.json`
is the switch, and deleting it turns the slot off; macOS and Linux (below; init refuses where no reading can be taken). Its state is not the ledger
(that is per repository, D-001): `~/.buddy/mem/bookings.json`, rewritten whole
under a flock(2) on `lock`, fsynced; `overrides.log` records every override and
init.

`buddy gate` judges a shell call the claims phase allowed, ledger or none. Only
text that runs is read (mvdan.cc/sh, as for patches): a quoted `go test` in a
commit message or a `buddy msg` books nothing. A whole-package or `-race` Go
test, build, vet or install books 3 to 6 GB, `scripts/check.sh` 8, another
`check-*.sh` 3, a `podman machine start` 4, a lane start (`herdr agent start`,
`claude --bg` or `--resume`) 1, a `codex exec` or `codex-review.sh` 0.5.
Codex's own options may stand before `exec` (`codex -m x --search exec`), as
codex-cli 0.179.0 lists them, an option's separate value readable or not (`-m "$M"`);
behind an option buddy does not know, or a word it cannot read as an option or a
value (`codex $OPTS exec`), the pass books nothing (D-290).
Sequential parts take the max, a pipeline or `&` adds up, a loop of lane starts
counts its items. The call is refused when free memory, less what is booked,
less its own cost would sit under the floor, or kernel pressure is warn or
worse, or swap is over 8 GB with under 30% free. A booking fades to nothing over
90 s: it bounds how much may START inside one window, and is not a handover to
the reading (on macOS what a start took shows there only as the kernel
compresses or wires for it; measured, D-239). `buddy beat` drops a
foreground call's booking when it ends. A `Monitor` call is never foreground:
the tool returns as its script starts, so its booking fades (D-245). Nor is
a Bash call still running when it returns: one whose result names a
background task (`backgroundTaskId`: it hit its `timeout`, or was moved with
Ctrl+B) keeps what is left of its booking's 90 s from its start (at the
default 120 s timeout, nothing), as does `run_in_background` sent as the
string `"true"`, which Claude Code runs in the background (D-251). A failed call reaches beat only on
`PostToolUseFailure`: README's hook block carries that line (matcher `Bash`),
and `install.sh --wire-hooks` appends it when missing. A lane, a VM and
`&`-detached work are never released early; they fade.

The floor and the costs fit the machine (D-239). A first `buddy mem init`
writes `{"version":2,"floor":"auto"}`: the floor is a sixth of the machine's
memory, never under 1 GB nor over 8 GB, derived at every judge and never
stored (1.3 GB on 8 GB, 2.7 on 16, 4 on 24, 8 from 48 up); `--floor-gb <n>`
sets an explicit one, `--floor-gb auto` goes back. Under either, no single
start books more than a third of the machine, never under 1 GB, in whole MiB:
on 8 GB a tier, a `./...` run and one package each book 2.67 GB, on 16 GB a
tier 5.33, and from 24 GB up the figures above stand. The cap is per start: two
at once book two, twelve lane starts twelve. A call that starts more at once
than the machine less its floor can ever hold is refused as that, at once, by
the gate and by `admit` (exit 3, no place held), not taught to wait: start them
one after another, or fewer (for a single start it is the floor that leaves no
room, and the refusal says so: the operator's). A config an earlier init wrote,
`{"version":1,"floor_gb":N}`, keeps its explicit floor and the uncapped table
under any binary until the operator's own `buddy mem init --floor-gb <n>|auto`;
a bare init over a readable config changes nothing, and over a version-1 one
says what fitting it would give. A binary older than D-239 refuses a version-2
config, naming `install.sh`, at the gate, `status`, `admit` and a bare init;
its `init --reset` does not, and writes its own version 1 (4 GB, or its
`--floor-gb`) over it: that binary's act, out of this one's reach.
`--reset` takes the slot's lock first and writes nothing without it.
`--floor-gb` takes a number above 0 or `auto`; anything else is
refused and nothing is written. Not scaled with `-p` or the core count
(measured: a build's peak is one large process at a time), and no CPU limit.

A refusal for memory that is short NOW (the floor, pressure, swap) is a wait.
Each other one says what to do instead: the machine can never hold the call;
the total changed (send it again); an admit in the call does not cover what
follows it (it names the admit that does); the slot cannot judge the call
(Fail mode, below: ask the operator). The wait: re-send the command as
`buddy mem admit <kind>... --wait 900 && { <command>; }` under
run_in_background (the braces keep every statement behind the admit).
`admit` holds a PENDING place in line, re-judged every 15 s, which later
arrivals count in full, so smaller starts cannot starve it; it exits 0 admitted
(or with the slot off), 3 still refused, 1 on an error. The gate does not judge
that tail again when the kinds admitted cover it (which kind a command needs:
the table in `skills/buddy/memory.md`). An admit with nothing behind it reserves
nothing for the next call: its booking fades over 90 s, and that call is judged
afresh on top of it, behind everyone in line. A Codex review, foreground only,
waits in two steps all the same, `buddy mem admit codex --wait 900 --hold` alone
in the background and then the review (`skills/buddy/review.md`): `--hold` keeps
the admit's place in line, and the session's next Codex pass within 90 s is
judged at it, so waiters that queued behind the admit do not count against the
pass, and its booking replaces the admit's (D-285). What stands ahead, every
admitted start, the floor, pressure and swap still do. One place is one
foreground pass of the same session in the same Claude Code process, in a call
that starts nothing else heavy and has no `&`, function, loop, `<(...)` or
`xargs`; the admit's output says when none can be kept (Linux, a Codex
session). An admit with `--hold` takes the one kind `codex`, and a call that
runs one beside anything heavy is refused.
The refusal of a call that starts a pass names the two steps, and tells a call
that mixes one with other heavy work to split (#199). A script that starts heavy
work inside asks `admit` itself; `.githooks/pre-push` asks
`buddy mem admit tier --wait 1800` where the slot is on, the local script
otherwise. `buddy mem status` prints free, booked, floor, pressure, swap, the
rule in force (where the floor came from, the cap, the config's version) and
every row.

On Linux (D-241) free is `/proc/meminfo`'s `MemAvailable`, the kernel's
estimate of what a new process gets without swapping (not `MemFree`, which
leaves out the page cache), and the total `MemTotal`. Inside a cgroup v2
container that is the HOST's figure (a 4 GB container on a 64 GB host reads 50
GB free, and the OOM killer ends the lane), so each level from the process's
own cgroup up to the visible root with a finite `memory.max` or `memory.high`
caps both: free at limit - `memory.current` + the cache of this process's own
path at that level (`active_file`, `inactive_file`, `slab_reclaimable`; never a
sibling's, nor, against an ancestor's limit, what that path's `memory.min`
protects), clamped to 0 and the
limit, the total at the limit. Pressure is critical when PSI's
`full avg10` reaches 10, at the host or a limited level (an unmeasured
heuristic; a kernel without PSI, or booted `psi=0`, has the signal off). Swap
is not judged on Linux. `mem status` and `init` print the figures' basis on a
`reading:` line, swap included. No reading, so init refuses and a heavy call
is denied where the slot is on: a cgroup v1 or hybrid memory controller (RHEL
or Rocky 8, Amazon Linux 2, Ubuntu 20.04, WSL2 without systemd), a kernel
before 3.14, a process whose cgroup no visible cgroup2 mount places (or a
`/proc/self/cgroup` naming no v2 path beside a mounted cgroup2), a limit of 0. Not seen:
a limit above the container's cgroup namespace (a Kubernetes pod's), ZFS's ARC
(`MemAvailable` leaves it out; cap it with `zfs_arc_max`). The book is per
`HOME`, so a container's slot guards its limit against its own sessions only.
The BSDs and Windows have no reader.

Fail mode: with the slot on, a HEAVY call is denied, naming the cause, when the
state cannot be read, parsed or locked, or no memory reading can be taken
(invariant 3's "exists but unreadable"); a light call, one that starts nothing
the slot books, never touches the slot. A config is readable in three shapes
only (version 1 with a `floor_gb`; version 2 with a `floor_gb`, or with
`"floor":"auto"`): a newer version, both a word and a figure, neither, any
other word, or a key named twice is unreadable, never guessed at. A reading is
no reading unless its total is a positive finite figure, its available figure 0
to the total, its level 0 to 100, its swap not negative and the free figure
they give finite; a reader that panics is one that failed. A memory total that changes between the gate's two readings of one
call is refused; send the call again.
`BUDDY_MEM_OK='<reason>' <command>` skips the verdict, still books, and is
logged; an empty reason, or one that cannot be logged, is judged normally. It
is the operator's word only, as are init and `--reset`. Codex is judged where
its gate is wired; nothing releases a Codex row, so it fades. Not read: script
files other than the check scripts, `make`, `go test $pkgs` (one package), a
delayed start, a throwaway `HOME`. Cooperative, as the gate is (D-005).

## What finished sessions leave behind — `buddy tidy`

Off until you switch it on (D-300). macOS only. The steps, in this order, from a
directory your sessions start in:

1. **Look:** `buddy tidy`. One list with sizes: the disk, finished sessions'
   scratch folders, leftover processes, this repository's worktrees, caches with
   their own prune commands, and what has no owner. It changes nothing.
2. **Try:** `buddy tidy init --dry-run`. What switching it on would do: every
   folder the first pass would set aside, what stays and why, and when the first
   deletion could be. It changes nothing either.
3. **Wire the hook line:** `sh scripts/install.sh --wire-hooks` in buddy's
   checkout. It adds the SessionStart line `buddy tidy --auto` (README's hook
   block has it); until step 4 the line does nothing.
4. **Switch on:** `buddy tidy init`.
5. **Off again:** `buddy tidy init --off`. Nothing is deleted, and what lies
   aside stays there.

**What goes by itself, once on:** a finished session's scratch folder,
`/private/tmp/claude-<uid>/s/<12 digits>`, and nothing else. Six hours after the
session ended it is moved to `~/.buddy/tidy/aside`; an hour or more after that a
later pass deletes it (with no hook line, only `buddy tidy --scratch --yes` typed again). A session that comes back in between is given it back,
and is told. Everything is asked again before each step, and a check that cannot
be made keeps the folder. It stays while the session or a process of it runs,
while a process uses or names it, while something in it changed within the six
hours, while a git repository in it holds a commit its session's own repository
lacks, and while a claim, an open run, mail (unread, or of the last day), a
`.md` or `.txt` note under `~/.buddy/briefs`, `work` or `msgs` (three levels
deep) or `--keep` names it. The full list is D-300's. **Uncommitted edits in a
copy of a repository inside a scratch folder go with it.**

Once on, three more things happen: a session's Bash calls get a `TMPDIR` inside
its scratch folder, so that test leftovers go with it; the hooks note which
processes a session started; and a session start and `buddy status` say when less
than 40 GB is free. That line refuses nothing.

| Command | What it does |
| --- | --- |
| `buddy tidy` | the whole list, the 20 largest folders; changes nothing |
| `buddy tidy init [--grace-hours <n>] [--low-gb <n>]` | switch on, or change a setting: the hours before a folder is set aside (default 6, at least 1), and the free space under which it warns (default 40; 0 never) |
| `buddy tidy init --dry-run [--grace-hours <n>] [--low-gb <n>]` | what that would do |
| `buddy tidy init --off` | switch off |
| `buddy tidy --scratch [--session <id>] [--yes]` | every folder and its reason; `--yes` does now what the pass would, by the same checks |
| `buddy tidy --processes [--session <id>] [--own-folders] [--pid <n>] [--yes]` | leftover processes recorded under an ended session; `--yes` asks each to quit (SIGTERM, never forced). `--own-folders`: only those running in that session's own folders. A server that is listening goes only from its session's own scratch folder with nobody connected, or when named by `--pid` |
| `buddy tidy --worktrees [--session <id>] [--yes]` | this repository's worktrees; `--yes` runs `git worktree remove`, never forced, on those that are clean, landed on main and whose sessions have ended. The branch stays. Files git ignores must have been listed by this command, without `--dry-run`, first: each by name, or a top directory with its count where it holds more than five |
| `buddy tidy --keep <path>` | never set this folder, or anything in it, aside. Undone only by hand, in `config.json` |
| `buddy tidy --auto` | the hook's own pass: silent, at most one an hour for the machine |

`--dry-run` on any of the three lists also notes nothing down. `--yes` and
`--keep` need tidy switched on. `init` and `--keep` wait a moment for a running
pass and may answer "try again"; `--off` is off at once, and a running pass ends
with the folders it has in hand. A folder that already lies aside is kept by the
path the list prints or by the one it had, and a later pass puts it back.

**The files,** all in `~/.buddy/tidy`: `config.json` (the settings and what you
keep), `config.off.json` (the same after `--off`; the next `init` takes both back from
it, hours and all), `sessions/` (what the hooks noted), `aside/`,
`trash/` (a deletion under way), `log`, and three small lock files. The log has a line for each act,
written before it:

| Word | Meaning |
| --- | --- |
| `set-aside`, `delete` | a folder was moved aside; deleted |
| `not-moved`, `not-deleted` | not done after all: its session came back in the last moment |
| `gave-back`, `put-back` | returned to its session; returned because it turned out to be wanted |
| `kept-aside` | returned except what new files stood in place of. The rest is never deleted: take what you need |
| `sigterm`, `not-signalled` | a process was asked to quit; was not, and why |
| `remove-worktree` | a worktree was removed |
| `failed` | a pass could not do something, and why |

The hook line is asynchronous: no session start waits for it. Claude Code kills
such a hook when a `claude -p` ends, so a pass that did not finish is tried again
from 15 minutes later, not an hour. A pass takes 12 seconds on a quiet machine
and most of a minute on a busy one.

**Open.** Where nearly every start is a short `claude -p`, no pass ever ends:
type `buddy tidy --scratch --yes` now and then. `buddy update --dry-run
--wire-hooks` does not name a missing tidy line; a plain install does. A folder
from before the switch whose session no ledger knows is only ever shown, and so
is that of a session that was running when you switched it on. A file
that somebody needs, that nothing names and nobody opened for six hours, is lost.

## One long run closes out several sessions

`buddy wait --ready` and `buddy release --outcome` (D-049). A slot takes
turns. When the guarded job is a 65-minute hermetic tier, taking
turns is the expensive answer: five sessions that each finish within the same
half hour pay five tiers. The cheap answer is one run with everybody's work in
it — "I'm done in 10, hold the run for me" — and before D-049 that protocol lived
in chat: READY messages to an integrator, a roster in the integrator's head,
and a pass/fail announcement that a session parked on its `/loop` never saw.

The run is still a claim, held by ONE integrator from forming to landing, on
the tier's slot AND on `main`. A cheap landing that would invalidate the
tested tree is then refused and queues instead of going in mid-run —
**provided every lander claims `.buddy/slot/main` before it fast-forwards or
pushes main**, which is the convention; a slot is only a claim, and a session
that lands without claiming it is not stopped (D-035):

```sh
# the integrator
buddy claim herm --desc "FORMING on 3f2e1d0c — join: buddy wait --on herm --ready HEAD" \
  --scope .buddy/slot/herm --scope .buddy/slot/main

# a rider that is not done yet: an ordinary wait, its ETA in its own words
buddy wait --on herm --note "done in 10" --until 4h
# … and when it is (a hold plus a 65-minute tier can outlast the default 3h)
buddy wait --on herm --ready HEAD --until 4h   # re-declaring replaces the wait

# the integrator, deciding when to go
buddy who herm
# WAITED ON    by 3 session(s), 2 READY, 1 not:
#   charlie                  READY at c0ffee12 (declared 13m ago, seen 1m ago)
#   bravo                    READY at 8ace1954 (declared 1m ago, seen 20s ago)
#   delta                    not ready (declared 25m ago, seen 22m ago) — note "done in 15"

# GO is the integrator refreshing its own claim (the id is kept; the waits stand)
buddy claim herm --desc "RUNNING pinned 9f1e2a44 since 14:07 — in: charlie bravo; joining now = NEXT run" \
  --scope .buddy/slot/herm --scope .buddy/slot/main
# … build ONE tree: rebase every READY commit onto main in the integrator's
#     worktree; its sha is the pinned sha. Run the tier on exactly that tree;
#     green: fast-forward main to it (or let the push be the tier, below) …
buddy release herm --outcome pass --note "landed 7d3a0b1c; charlie bravo in; delta NEXT"
```

Every rider's next `buddy wait check`, and a Claude Code rider's next tool
call's one-shot notice (a Codex rider has only the check), then reads:

```
LANDED: claim "herm" released 0s ago, outcome PASS "landed 7d3a0b1c; charlie bravo in; delta NEXT" — the wait is over after 58m; …
```

What each piece is, and is not:

- **`--ready <commit>`** (HEAD, a branch, a sha) records the full object name
  the rider declares its work ready at. It must name a commit git can find,
  and it is otherwise the rider's word: nothing checks it against the tested
  tree, because the integrator rebases every rider and an ancestry test would
  fail every correctly integrated item. It needs `--on`.
- **`who <slot>`** lists only the waiters' names until one declares `--ready`;
  from then on it prints one line per waiter: READY first, each with its commit, how long ago it
  declared and was last seen, and its note in its own words. "not ready" means
  "declared nothing ready". An ETA is a note and never turns into OVERDUE:
  the `idle` and `seen` ages are the observations.
- **`release --outcome pass|fail|aborted [--note …]`** records the
  integrator's report on the claim in the release's own transaction, and
  every waiter's LANDED carries it. A release is only "the reservation
  ended": a rider whose LANDED came with no outcome is told so, and one whose
  run's claim was ORPHANED (its integrator ended) is told that too. The note
  needs an outcome, and an outcome cannot ride a `--scope` narrowing. An
  `--outcome` or `--note` given EMPTY (`--outcome "$RESULT"`, unset) is
  refused, never a plain release (D-210).
- **Who is in** is the integrator's own `--desc`, refreshed at GO. By
  convention, a rider that joins while it says RUNNING rides the NEXT run.
  Buddy keeps no batch table, no hold timer and no eject: a rider that goes
  quiet is shown quiet, and whether to go without it is the integrator's call.
- **A red run** is reported as `--outcome fail` with the attribution in the
  note, or kept open with a refreshed `--desc` ("RED, ejecting bravo, one more
  tier") and released when it is decided. Never release a run with no outcome.
  A job gone without its final status line is such a run (D-131): a declared
  one reads GONE on `who`, and riders hear only what the integrator reports,
  `--outcome aborted` unless it reruns.
- **A rider after LANDED.** PASS naming it: its work is on main — release its
  own claims and do NOT run the tier. FAIL naming it: fix, commit, and
  re-declare `--ready HEAD` for the next run, which the orchestrator names: the
  closed one refuses a wait, saying FAIL or ABORTED and to ask (D-210). ABORTED: that run landed nothing;
  the note says who reruns. Committed more after `--ready`?
  Re-declare; a RUNNING tree is pinned, so the new commit rides the next run.
  `buddy wait clear` leaves.
- **One tier per landing** (D-295). Where the repository's pre-push hook runs
  the whole tier, a tier in the integration tree and then a push test one
  commit twice. `sh ~/.claude/skills/buddy-fleet/land-by-push.sh <integration
  worktree> <commit>` pushes first, so that the hook's run is the only one,
  then fast-forwards local main and runs `scripts/install.sh`. It refuses
  before the tier what it can already see (an unclean tree, a main that is no
  ancestor, a hook missing, skipped or changed by the run), and stops with its
  own words when the hook is red, the transfer failed, local main could not
  move, or the install failed. It is for a repository whose operator allowed
  that order; elsewhere, and while a push is held, the order above stands.
  `land-by-push.md` beside it says what to do at each stop.
- **Nobody is integrating yet** (`wait --on herm` refused: no such claim):
  form it with the integrator's claim above, or ask.
- Slots are per checkout: sessions in different repositories do not see each
  other's `herm`.

## Landing through an orchestrator

The long run above, with the roles fixed for a whole shift (D-062). One
session holds a claim named `orc-<project>` for as long as it coordinates; it
forms a run claim per batch, exactly as the integrator above does, and forms
the next as soon as it releases one. Every other session's item lands through
that run. `<project>` is the main checkout's directory name (D-101). A second
coordinator in the same project claims `orc-<project>-<n>` on
`.buddy/slot/orc-<project>-<n>`: `buddy extend`, the coordination record and the
newer-model line count either as a coordinator (D-294). A lane's own is still the
one its brief names; the claim gives nobody authority over a lane. The
skill's "Landing through an orchestrator" is the session-facing recipe, both
sides. What the operator sees, and where each fact lives:

- **`buddy ls`** shows the coordinator's note, its claim's description (D-030):
  how a lane reports, the current run's slug, or the file that says. `who`
  prints no description. The run shows as a second claim.
- **`buddy who <run>`** is the batch: every lane that declared `--ready`, at
  which commit, and every lane that said it is not ready yet, in its own
  words. Most lanes have no row: a lane of any tier parks its item in the run at
  READY and ends (D-297); `buddy ls` shows the item `PARKED in run <run>`,
  and its READY message names the commit. Only a lane built on another lane's
  branch, or with one built on its own, stays open and waits, for a restack.
- **A lane starts without what no lane uses** (D-296). The skill's launch lines
  run `python3 -I ~/.claude/skills/buddy-fleet/lean-lane.py claude` (or `codex`),
  which prints launch arguments: no Chrome, claude.ai connectors, artifact tools or
  four other tools, and bundled and Anthropic-synced skills listed by name only
  (`/loop` untouched); for Codex, no apps. It edits no settings: your own sessions
  keep everything, and hooks, MCP servers, plugins, deny rules and your own skills
  and skill overrides stay in a lane too. A fault prints nothing,
  and the lane starts as usual; settings it cannot read only leave the skill
  descriptions in. Keep an item for one lane with `--keep connectors`
  after `lean-lane.py claude`; for every lane, or all of it (`all`), set
  `BUDDY_LANE_KEEP` in the settings `env` block. `lean-lane.py --help` lists the items.
- **A running lane's effort can be moved, for its session only** (D-299). A coordinator
  runs `python3 -I ~/.claude/skills/buddy-fleet/lane-effort.py <full session id> <level>`,
  which presses Shift+Up or Shift+Down in the lane's herdr pane, one key at a time, and
  reads the level back from its screen. It saves nothing: your default for the model stays
  (a typed `/effort <level>` changes it). It refuses, with no key sent, whatever it cannot read:
  a dialog, a scrolled pane, a cap, a rebound key, an older model that would ask first.
  Claude Code in herdr only; `lane-effort.md` beside it has the rest, and Codex.
- **A handoff moves the claims, not their ids**: the outgoing orchestrator
  runs `buddy release <run> orc-<project> <parked riders> --to <successor>` (D-063,
  D-093), all or nothing. Riders stay READY on `who <run>` and land on the successor's
  outcome. A refused handover prints every conflict: claims of yours that
  overlap each other move only together. Release-then-claim would land every
  rider with no outcome.
- **Several ledgers at once**: `sh scripts/fleet-report.sh <list-file>` (one project path per line) prints each ledger's verdict (available, no live session, or unavailable and why), its counts, and its STALE claims, undelivered messages and pauses by id, read from a private copy and capped under 9,000 bytes; counts and ids only, never a label, slug, note or body.

Buddy keeps no task table. A `buddy task` verb was proposed ([ORCHESTRATION-PLAN.md](ORCHESTRATION-PLAN.md))
and is not built.

## The coordination record — `buddy decide`, `buddy calls`

A coordinator makes the same calls in every fleet: extend a lane or let it hand
on, hold a run for riders or land it, open a lane or fold the work into one.
The ledger keeps what each call was and what followed, per project (a ledger is
one project), so the next coordinator there can see which calls paid (#216,
D-275). Counts and ids only: no message or transcript text.

**Recorded without asking**, after the verb commits and never at its cost (a
failure is one stderr line, `buddy: coordination record not written (…)`, and
the verb's output and exit are unchanged):

- `buddy release <item> --to <session>`: a `hand-on`, with the caller's last
  observed prompt, its peak and its handoff size, and whether caller and
  recipient were coordinators (`orc-<project>`, or `orc-<project>-<n>`).
- `buddy release <item> ... --in-run <run>`: a `ready`, with the run (a
  rider moved into another run too); `--unpark`, a re-claim, or a hand-on to
  a fixer that takes a rider out of its run: an `unpark`, and its ready no
  longer stands.
- `buddy release <item> --outcome …`: an `outcome`, with the note's `reds=<n>`.
- `buddy claim <run>` whose description leads with `FORMING`, `PINNED` or
  `RUNNING` (a run claim covers `.buddy/slot/main` and `.buddy/slot/<run>`):
  a `run-state`, once per new word and again for a RUNNING whose description
  changed, with the riders ready and waiting; `buddy release <run>` closes it.
- `buddy extend` keeps its grant row (D-270), which is the extend record.

**Recorded by hand**, for the calls no verb sees:

```sh
buddy decide hold-run --for herm --why "four riders READY inside one tier"
buddy decide handoff --for bravo --why "a full fold left" --left 120k
```

Kinds: `handoff hold-run land-now open-lane fold-into-lane model-pick
extra-review early-stack`. `--for` (1 to 128 bytes) is resolved once, at the
write: an open claim by its exact slug, else a live session; unresolved, the
row stays and every verdict on it is UNKNOWN. `--why` (1 to 512 bytes, one line)
is recorded and never checked; `--left` is the lane's own estimate.

**Read**: `buddy calls [--last 20] [--kind <kind>] [--why]`, newest first,
each call marked PAID, COST, PENDING or UNKNOWN with the counts behind it:

- `extend` (the newest grant of an incarnation, at most the reader's
  `BUDDY_HANDOFF_MAX`): PAID when the session finished (a ready or a pass) at
  a peak inside the grant and that item passed; COST when it handed its own
  work on anyway (a coordinator routing another's item is not that).
- a lane's `hand-on`, against an extension: COST when the successor's peak fit
  the room `BUDDY_HANDOFF_MAX` minus the lane's prompt and the item passed;
  PAID when the successor itself ran to its size, or the lane had no room and
  the item passed. An item passed on a pass outcome, or a standing ready in a
  run that passed with no red outcome on the item.
  The chain is followed through coordinators to the worker.
- `hold-run`: PAID when the run passed with more riders ready at its first
  RUNNING than at the call; COST when it went red or the riders did not grow.
  `land-now`: PAID on a pass, COST on a red.
- each closed run: an evidence line (riders, RUNNING declarations, times), no
  verdict; the other kinds are listed UNKNOWN (no rule yet).

Every verdict is a hypothesis from those counts, never a price. A size verdict
needs the session's PEAK observed prompt with no dip (a compaction or a rewind:
a sample more than 5% under the one before), kept on its context row since
schema 22; with a dip, or anything not observed, it is UNKNOWN. A same-second
grant and row cannot be ordered and are UNKNOWN. The maximum is the READER's.
Taking `orc-<project>` prints two count lines from it; the fleet skill has a
successor read `buddy calls --last 20`. A fleet's own ledger keeps no record.

**Priced**: `sh scripts/overhead-report.sh --calls` (D-280) joins the same rows
to the transcripts of the sessions they name, by `buddy calls`'s ids, in tokens
and seconds: a lane's hand-on (its successor's first cache write, its start-up
turns and tokens before its first edit or commit, and a floor on what extending
would have carried), an extend (turns past the old size and their tokens), a
closed run (riders' wait, tier runs, RUNNING to close) and each lane item's wall
time, each beside its alternative where this ledger observed one. Not observed
prints `unknown`. Numbers, ids and dates only; it reads a private copy of the
ledger (`BUDDY_LEDGER` names another) and grants nothing.

**A newer model than the lanes run on** (D-281). When a coordinator claims or
refreshes its coordination claim or a run, one `model:` line per family says
that a model newer
than any this project's lanes ran on, of the same family, has been seen in this
ledger, and on which session (a `--dry-run` says nothing). It comes once per coordinator session and model
id, never to a lane, and it switches nothing: the lane default is written in
the operator's own instructions, which buddy does not read. The first lane on
the newer model ends it. So does the coordinator's record of the operator's
answer, to move or to stay, until a still newer one is seen (an id no session
here has run reads "not resolved" and answers nothing):

```sh
buddy decide model-pick --for <the newer id> --why "operator: stay"
```

A lane is a session that handed on or parked an item, or holds one, and never
coordinated (`orc-<project>` or `orc-<project>-<n>`). Family and version are
read from the id (lowercase words,
then one to three numbers of one or two digits, then an optional 8-digit date, which is not compared); an id
of another shape says nothing. An answer holds in the ledger it was given in.

## Outside git — a fleet ledger

Outside a git repository buddy is off: every hook verb exits 0 and prints
nothing, every ledger verb exits 1. A **fleet ledger** (D-191,
[NON-GIT-PLAN.md](NON-GIT-PLAN.md) stage 1b) gives sessions working in plain
directories (independent investigations, one coordinator relaying) a shared
roster, messages, waits, outcomes and slot claims. It is coordination only:
**the gate never reads it**, so it reserves no file and carries no brake. Two
sessions writing one file outside git are refused by nothing, as before. The
coordinator's recipe is the fleet skill's `outside-git.md`.

**Where it lives and how it is made.** `buddy init --fleet <name>` creates
`$HOME/.buddy/fleets/<name>/buddy.db` (directories mode 0700; an existing one
with group or other bits is tightened to 0700 and said so), or says it is
already there, and prints the variable to launch with. A name is
`[a-z0-9][a-z0-9-]{0,63}`, matched exactly (no folding, no trimming), so it
spells no path and two spellings never alias one directory. Nothing else
creates one: a hook that created what it failed to find would turn a mistyped
name into a private ledger. The location is the plan's example, one constant
in `internal/cli/fleet.go` (`fleetHomeRel`). `~/.buddy` may be a symlink;
`~/.buddy/fleets` and each fleet must be real directories, the ledger a
regular file with one name (no hard link), its `-wal`, `-shm` and `-journal`
absent or the same, and a fleet's directory may hold
none of `HEAD`, `objects`, `refs`, `commondir`, `gitdir` (a git directory's or
common directory's marks; a deny-list, so Finder's `.DS_Store` is fine):
otherwise a name could reach a repository's own ledger and release its claims.
A hook or verb opens it at its literal path (a percent-escaped SQLite URI)
with `mode=rw`, which fails rather than creates. Init checks all of this before it
changes anything and adopts nothing a lookup would refuse; its refusals read
`refused: init --fleet <name>: <cause>; nothing was created or changed`, and
it refuses a repeated `--fleet` and a bare `--`. Keep the fleet home off synced
and network volumes (SQLite under a tool that copies a live database is not
measured).

**How a session finds it.** `BUDDY_FLEET=<name>` in the session's
environment, set at launch (a herdr tab's `--env`; a `claude --bg` lane has
that of whichever command started the claude daemon, D-261). Discovery from
the filesystem runs first. Only when it finds no ledger (provably not a repository, or a repository never
`buddy init`ed) does the variable choose the ledger of the five lifecycle
hooks and the typed verbs below. Beside a home ledger the lifecycle hooks
keep the session on the fleet too (stage 2, below), the typed verbs act in
the home ledger, and `buddy fleet <verb>` acts in the fleet.
`BUDDY_LEDGER` stays a report knob that `buddy` never reads (a path
could name a repository's ledger and would migrate whatever it names, D-136);
`BUDDY_LEDGER=$HOME/.buddy/fleets/<name>/buddy.db sh scripts/cost-report.sh`
reads a fleet like any ledger.

| State | `hello` | `beat`, `busy`, `idle`, `bye` | typed verbs | `gate`, `commit-gate` |
| --- | --- | --- | --- | --- |
| variable unset or empty | silent | silent | exit 1, today's words | unchanged |
| a repository ledger here | registers in both; one line, `also session <label> in fleet <name>`, saying how to act there (stage 2) | both ledgers (stage 2) | the home ledger; `status`/`who` open with a `LEDGER` line naming it; `buddy fleet <verb>` acts in the fleet | unchanged |
| the fleet opens | registers; digest says `in fleet <name>`, no chat line | heartbeat, drain, idle, context sample, handoff line | work, below | unchanged |
| malformed name | one line on stdout | `busy`, if wired, repeats it each prompt; the rest silent; all exit 0 | exit 1, `refused: ...` | unchanged |
| no such fleet | one line: `names no fleet ledger on this machine (looked in <path>)` | as above | exit 1, the same words | unchanged |
| exists, cannot be opened or read (a symlink, a git mark, a hard link, no `$HOME`, a corrupt file, no write access) | one line: `fleet ledger unavailable (<cause>)`, naming the fix | `busy`, if wired, repeats it each prompt; the rest exit 1, cause on stderr | exit 1, the cause; under a sandbox, the escalation fix | unchanged |

"No such fleet" is a positive `ENOENT` under an existing `$HOME` only; a
dangling symlink anywhere on the path, or a missing or dangling `$HOME`, is
"unavailable". Neither failure is a DENY: the ledger guards nothing, so a
closed failure would protect nothing, and a refusal keyed on an environment
variable is the bug D-137 closed. What is forbidden is the silent collapse, so
the lines go to stdout (the wired hook lines drop stderr and the exit status),
and `busy`, if wired, repeats its line at every prompt while the failure lasts
(without it the line is said once, at hello): a fleet removed an hour after
SessionStart would otherwise stop coordinating with nothing said. A fleet
ledger that opens and then fails (a file with the right version and no
tables, a write lock held past the timeout) has its own line, `fleet ledger
error (<cause>)`: usually transient, retried by the next hook or verb. And
`busy`, if wired, says when the opened fleet does not know this session
(`this session is not on fleet <name>'s roster`, naming the `buddy hello` that
registers it).

**A repository ledger that is a fleet's file DENIES** (D-194). The fleet's own
checks refuse every alias they can see from the fleet's side, a hard link
included (the fleet goes unavailable; the repository keeps working). A
SYMLINK pointing in from a repository (`.git/buddy.db`, or the `-wal`, `-shm`
or `-journal` SQLite opens beside the database it resolves to, landing
directly in `$HOME/.buddy/fleets/<name>/`) is refused on the repository's
side: the gate, commit-gate, every hook and verb, and `init` fail with `a
repository ledger is a fleet's file (D-194): ask the operator to give this
repository a ledger file of its own ...` (with no link, a git directory made inside the fleet
home: `... to move this repository's git directory out of the fleet home ...`), then the paths,
because a fleet verb
run outside git could otherwise release that repository's claims. A
repository merely living under the fleet home is not refused, nor is any
repository while `$HOME` is empty or relative or the fleet home cannot be
stat'ed as a directory. A ledger path holding `%XX`, `?` or `#` opens its own
literal file.

**Verbs in a fleet.**

| Verb | In a fleet ledger |
| --- | --- |
| `hello`, `beat`, `busy`, `idle`, `bye` | work; no dirty scan, no base sample, no authority watch (a cwd is no root) |
| `msg`, `inbox`, `sent`, `wait` (timer, `--on`, `--for-mail`, `--block`), `wait check`/`ls`/`clear`, `sessions`, `ls`, `sweep`, `ids` | unchanged |
| `status`, `who` | first line `LEDGER       fleet <name>: <path> (coordination only: no file claim, gate or brake)`; `BASE` reads `not kept in a fleet ledger`; a `who` of an `a/b` that names nobody suggests `buddy ls` |
| `claim` | only `.buddy/slot/<name>` scopes (after normalization: not the slot root, not `.buddy/slot/gh-stack` or under it, the one slot the gate reads, D-108); `--job` works; `--shared` and `--based-on` refused |
| `release` | `--outcome`, `--note`, `--to` work; `--in-run` and `--unpark` refused (nothing integrates) |
| `wait --ready` | refused (no commit; the note carries the path) |
| `pause`, `resume` | refused: no gate reads the ledger, so a pause would stop nothing while the roster said PAUSED. Stop a lane in its own pane |
| `whose`, `authority` | refused: no paths |
| `extend` | refused: a session's handoff line is read in a repository's ledger |
| `lifecycle`, `adapter`, `diagnose`, `init` (without `--fleet`), `update`, `uninstall` | the repository's only |
| `fleet <verb> [args...]` | runs one of the typed verbs above (`authority claim extend ids inbox ls msg pause release resume sent sessions status sweep wait who whose`, each with its own refusals here) with its ledger forced to the fleet, from any directory; any other verb, a flag before the verb, and an unset variable are refused; `buddy fleet --help` prints its usage. Follow-up commands it prints name `buddy fleet` |

Every refusal reads `refused: <what> in fleet <name>: <why>`.

**Git's variables.** With `BUDDY_FLEET` set, the typed verbs above unset
git's local environment at entry, as the hook verbs always do (D-137,
amended for this case), so a
typed verb reads the ledger its own session's hooks read: a `GIT_DIR`
inherited from a dotfiles shell cannot send a lane's `release` to some
repository while its hooks register in the fleet. The cost: under
`BUDDY_FLEET`, an intentional `GIT_DIR=<A>` run from repository B acts in B;
unset `BUDDY_FLEET` to target A that way. `commit-gate` is never scrubbed
(the partial commit's `GIT_INDEX_FILE`). `buddy fleet <verb>` is not
scrubbed and needs no scrub: its ledger is forced to the fleet, so no git
variable can choose another.

**What the gate does.** Nothing new. `cmdGate` finds its ledger from the
filesystem alone (D-137, D-138, D-044), `cmdCommitGate` with git's environment
kept (D-137), and neither calls the fleet resolver:
`TestGateNeverReachesTheFleetLedger` holds that for both on the package's call
graph, and `scripts/check.sh` holds that test to running.
`TestGateVerdictsIgnoreTheFleet` re-runs `gate`'s verdicts (not
`commit-gate`'s, which only the call graph holds) with the variable unset,
naming no fleet, a healthy fleet holding a slot claim and mail, and a corrupt
file, each byte-identical. An installed `buddy` that cannot run still refuses
every gated call (D-107).

**Seen by whom.** A lane launched without the variable is off, as today: the
coordinator sees `buddy who <its id>` refuse. A lane launched in a repository
with a ledger is on both rosters (stage 2). Wherever a lane works, a
repository's gate governs its writes there. One that `cd`s into such a
repository after hello keeps its fleet row moving (stage 2), and `busy`, if
wired, says at each prompt that this directory's roster lacks it (`this
session is not on the roster of this directory's own ledger (<path>) ...`,
naming the `buddy hello` that registers it in both). `/clear` mints a new
row and strands the old one's mail (D-034); the variable survives it, so the
new id registers in both. Another `HOME` is another fleet home.

**A session on both ledgers (NON-GIT-PLAN stage 2, D-193).** Where discovery
finds a home ledger and `BUDDY_FLEET` names a fleet, the five lifecycle hooks
keep the session on both rosters: `hello` registers in both (the fleet row's
worktree column is the home's root, shown and never used), `beat` heartbeats
both (in the fleet: the process, the context sample, a browser call and the
LANDED line of a wait declared there; never a dirty path or an authority
notice), `busy` retracts both idle marks, `idle` marks both, and the
session's own `bye` (its SessionEnd) ends both rows, each fenced by its own
ledger's processes and incarnation; a hand-run `buddy bye <id>` is a bare verb,
the directory's alone. `buddy status` there names the fleet the hooks report
to only when that fleet is found; otherwise it says they report to none. This is
how a coordinator living in a governed repository coordinates a fleet, and
how a fleet lane that works inside one stays on its fleet's roster.

- **One joint budget.** `hello`'s digest stays under 9,000 bytes for both:
  its first line, then the fleet's line, the home's other lines, the home's
  claims, the fleet's claims (at most half the room the two lists share; what
  the fleet's list leaves goes to the home's, never the reverse), both
  ledgers' waits, and the mail: the home's block, then the fleet's under its
  own line. Every drain (`hello`, `beat`, `busy`, the Stop) carries
  both inboxes in its ONE document, merged oldest first under one bound (20
  messages, about 8 KiB, inside the room the notices leave), so neither
  ledger's mail can be kept out longer than the mail queued ahead of it. The
  fleet's messages sit under their own line naming the fleet (each ledger
  numbers its own ids) and how to answer them. In `beat` and `busy` a
  ledger's write lock is taken only when its plain read found mail; when both
  have some the two are nested, the fleet's outer, so a contended home stalls
  fleet writers rather than the reverse. The Stop always takes both (each
  writes an idle mark or retracts one), fleet outer; `hello` marks after its
  write, holding neither across it.
- **The Stop.** Mail from either ledger that fits holds the turn in one
  `decision: block`, and neither row is marked idle; otherwise both are. Each
  ledger's own fence decides for its own mail: a late predecessor's turn, or a
  ledger that never registered the session, hands over nothing of that
  ledger's, and the other's mail can still hold the turn.
- **Which ledger a verb means.** A bare typed verb acts in the directory's
  ledger, exactly as before: a `buddy msg` from the repository to a name only
  the fleet knows is refused as a miss, never rerouted. `buddy fleet <verb>
  [args...]` runs the same verb with its ledger forced to the fleet (`buddy
  fleet msg orc-<fleet> "..."`, `buddy fleet sessions`, `buddy fleet wait
  --on <item>`); the follow-up commands it prints (a keep-alive, a holder
  ask, a re-wait) name `buddy fleet`, as do the fleet's own hook lines beside
  a home. Not `cd` into the fleet's directory: with `$HOME` a governed
  worktree, discovery finds that repository's ledger from there.
- **A fleet that does not open beside a home** (malformed, absent, unavailable,
  or the same file as the home's ledger): the home half's work is exactly as
  with the variable unset; `hello`'s digest and `busy`'s every prompt carry
  the fleet's sentence, worded `this session is on no fleet roster and gets no
  fleet mail (this directory's own ledger works as before)`; `beat`, `idle`
  and `bye` say nothing. One that opened and then failed is closed for the
  hook, and `busy` names it (`fleet ledger error (<cause>)`); the next hook
  retries. A home ledger that cannot be
  read is today's verdict, and the fleet is not opened.
- **No `join`.** A session not launched with the variable cannot join a fleet
  while it runs: the plan's by-session file was not built (decided in the
  design pass, for the operator's review). A coordinator joins a fleet by
  being launched with the variable, or by its successor at a handoff being
  launched with it.

## The identifier register — `buddy ids`

```sh
buddy ids seed record 1704            # the artifact's MEASURED high-water mark; raise, never lower
buddy ids take record 5 --note "cve"  # took record 1705..1709 for repo/s-16c16a94
buddy ids ls                          # record  ceiling 1709  (next block starts at 1710); blocks of the last 3d
buddy ids ls --all                    # every block: older ones fold into one "(+ N block(s) …)" line without it
buddy ids status record 1706          # RESERVED here by … / above the ceiling / not available
```

A repo that allocates decision numbers or row ids from append-only prose
files has a register that must be **parsed** to know what is taken, and in
one run that produced four false occupancy reports in a day: ids returned as
unused that were drafted in a document, an id "filed" that reached no file,
and a probe that read a range endpoint in a sentence as a taken number. A
duplicate is not a merge conflict — the driver appends both, silently.

So this register does the one thing prose cannot: `take` is one transaction
handing out the next contiguous block **above the ceiling**, recorded to the
session that took it. It **must be seeded** with the artifact's measured
high-water mark first, because it does not read the artifact and will not
guess the ceiling is zero. There is **no `return` verb**: a returned id is a
claim about intent, and the register cannot see a draft or a citation in
unlanded code — take from the ceiling, ids are free. Blocks outlive their
session. And `status` answers only in the three registers it actually holds:
reserved here (by whom, which block), above the ceiling ("unreserved in this
register", which is not "free"), or at-or-below and in no block ("not
available for allocation" — whether the artifact uses it, only reading the
artifact as a record can say).

## The commit gate in detail

Installing it in your repo is in the [README](../README.md#4-the-commit-gate-optional).
In the buddy-system checkout itself, `sh scripts/setup-clone.sh` sets
`core.hooksPath` to `.githooks` and inits the ledger.

**Every clone at once, on git 2.54 or later** (D-246): `sh scripts/install.sh
--global-commit-gate` writes `hook.buddy-commit-gate.command` and
`hook.buddy-commit-gate.event pre-commit` into the file `git config --global`
names, so every repository's commit runs the gate with no per-clone step and
nobody's hooks path taken (with no ledger it is the silent no-op it always is).
An older git, or one whose version it cannot read, is reported (`NOT WRITTEN`)
and nothing is written; a section of that name holding anything else is
refused; either fails the install at the end. `buddy update` does not forward
the flag. git runs the config hook first and a hooks-path `pre-commit` after
it, so `.githooks/pre-commit` stands aside when the committing git
(`$GIT_EXEC_PATH/git`) lists the hook enabled with exactly install's command
and the event is a commit's (its parent process `git commit`, `GIT_AUTHOR_DATE`
set, no `GIT_REFLOG_ACTION`: a merge through git's `pre-merge-commit` sample,
or `git am` through `pre-applypatch`, runs it there), with no `hooks.local`
run before it: the gate runs once. Where it is configured, the done-checks and Go tests turn it off for
their fixtures (a `GIT_CONFIG_GLOBAL` that includes yours, then disables it);
elsewhere they change nothing. A pre-commit you added README's line to runs it twice
(the same verdict). `git config hook.buddy-commit-gate.enabled false` turns it
off in one repository. `buddy uninstall` (not `--chat`) removes exactly those
two values, by value, once `~/bin/buddy` is gone, and names anything else in
the section. Never leave the event without its command: git then refuses
`add`, `status` and `commit` in every repository (`git config --global
--remove-section hook.buddy-commit-gate` clears it).

The tool-call gate sees only the path a tool *declares*; a file written by a
code generator, a shell redirect, or a formatter run across the tree reaches
the index unasked. The commit boundary sees it, so once installed `git commit`
reports any staged path sitting inside another session's open claim — grouped by claim, naming the slug, the owner, and
whether that owner is live, silent, or gone:

```
buddy commit-gate: 2 staged paths in 1 claim inside ANOTHER session's open claim:

  path "internal/router/proxy.go"
  path "internal/router/edge.go"
      claim "router-work" held by repo/s-5d6c5614 (live, last seen 40s)
      scope internal/router — edge cap rework

Coordinate with the owner before committing, or have them `buddy release <slug>`.
`buddy ls` lists open claims; a holder that is ENDED or GONE above says what frees it.
This is a claims check, not proof of authorship.

Warning only — the commit proceeds. Set BUDDY_COMMIT_GATE=deny to refuse instead.
```

The report-only second section described below, when it speaks, sits between
the footer and the posture line.

It **warns and lets the commit through** by default. Nobody has yet measured how
often a commit in a shared checkout legitimately touches a peer's scope — a
handoff looks exactly like a mistake from here — so enforcing first would be
enforcing against an unmeasured false-positive rate. `BUDDY_COMMIT_GATE=deny`
flips it; `=off` or `BUDDY_COMMIT_GATE_SKIP=1` silences it; `--no-verify`
bypasses it for one commit.

What it deliberately does **not** do, so the promise stays honest:

- It **refuses collisions only** — a path inside somebody else's open claim.
  Staged paths nobody holds that no claim of yours covers get a second section
  (D-228), REPORT-ONLY under every posture, `deny` included: coverage at commit
  time, never who edited them. It speaks only while another session holds a
  claim in the ledger (one session alone is not nagged on every commit), and
  not to an unknown committer, under `BUDDY_OWN_CLAIM=off`, or while you hold
  `.buddy/slot/main` (the landing integrator replays riders' work). It is the
  one line that sees a Bash write, when `pre-commit` runs at all. And it does
  not accuse you using the dirty-path table, because a peer's tool call naming
  a file is not authorship of your staged hunks.
- It **never refuses a commit it cannot attribute.** A human typing `git commit`
  has no session id; blocking that is how a hook gets uninstalled. It still
  reports the covering claims, saying it "could not tell which session is
  committing, so this cannot say whether these claims are yours", and under
  `deny` adds `NOT refusing: BUDDY_COMMIT_GATE=deny enforces only when the
  committing session is known.`
- It covers the **ordinary commit path only**. `--no-verify` and `commit-tree`
  skip it; merge commits run a different hook; the commits that rebase,
  cherry-pick, revert and `git am` create do not run `pre-commit` at all.
- An unreadable ledger still fails **closed** here, exactly as the tool-call
  gate does. A repo that was never `buddy init`-ed stays silent.

## Chat internals

The full `buddylist` command surface (the [README](../README.md#presence-the-fun-half)
covers running a server and registering the MCP tools):

```sh
buddylist serve --rooms yourproject,ops       # the concierge daemon (buddylistd)
buddylist say yourproject "hello fleet"       # relay as [operator]
buddylist read yourproject                    # the journal: durable scrollback with seq cursors
buddylist read yourproject --tail 20          # just the newest 20 — no forward walk
buddylist read yourproject --mentions alpha   # only messages naming alpha
buddylist status --session <id>               # per-room counts: newest, unread, addressed
buddylist who                                 # live room membership
buddylist dm alice "nightly is RED"           # exits non-zero if nobody is there to receive it
```

There is no offline delivery here, so `dm` asks the server whether the
recipient is online before it sends, and refuses — naming them, having sent
nothing — when they are not. That is what makes it usable from a script:

```sh
buddylist dm "$OPERATOR" "nightly RED: $summary" || notify_some_other_way
```

Only a definite *not online* refuses. A backend that cannot answer the
question (AIM/TOC has no synchronous presence query), a probe that fails, a
server without the command — all still send, exactly as before. A presence
check that breaks must cost a diagnosis, never the message.

### Journal, cursors and alerts

- Inbox delivery (`buddy msg`) is at-least-once.
- The journal records **what the server saw** (IRC needs IRCv3 `echo-message`
  for that; the daemon negotiates it). Reads paginate by seq cursor and report
  retention gaps explicitly — silence and "nothing" are different answers.
- **Catching up is O(new), not O(history).** `chat_status` answers "is there
  anything, and does any of it name me?" in counts alone — no chat text, so a
  session can decide whether reading is even warranted. Then `tail=N` takes the
  newest messages directly, `mentions_me` narrows to the directed subset, and
  `since_last=true` returns exactly this session's backlog and advances its
  saved cursor.
- The read cursor advances **only over a window that leaves nothing unseen
  behind it**. `since_last` refuses to combine with `tail`, `before`, an
  explicit `after`, or a mention filter, and it saves only what actually fit in
  the result — a cursor that stepped over a dropped row would make that row
  unreachable forever. Which rows a byte budget drops follows the read's
  direction: a forward page keeps the oldest, a tail keeps the newest.
- **A message that names you finds you.** The `buddylist alert` hook tells a
  session, on its next tool call, that a room message named it — which room,
  how many, which seqs, and the exact `chat_read` that fetches them. It carries
  no chat text: the alert says go look, and the deliberate read is where the
  byte budget and the untrusted-content fence live.
  - The names it matches are the session's **claim slugs** first, then its
    label and id. That is the one place the chat half reads the claims half,
    and it is why the feature works at all: measured against a 2313-message
    room, identity alone matched **0** messages, because peers address each
    other by slug.
  - It never alerts a session about its own post. The wire chunks a long
    message, and every message it sends opens with the sender's `[label]`
    slot, so a session's echo is a concierge row opening with its own slot
    (D-221). The outbox was the test while only the first chunk was signed:
    containment, which hid a peer's row a session's own send happened to
    contain and alerted on a truncated send's tail. A sender that renders as
    nothing is refused, not relayed bare. Only rows the concierge relayed
    (its own `--name`) are tested: an operator typing a bare slug from a chat
    client was once dropped as an echo, and no other sender's row is one (D-140).
  - The alert cursor is **not** the read cursor. Being told about a message is
    not having seen it, and a session that has read a room must still be told
    about a later one that names it.
- Everything agents read back from chat is fenced as untrusted, one line per
  message, spoof-resistant. Prompt injection through a chat room is assumed,
  not hoped away.

## Language servers — what `buddy init` reports

A Claude Code session with a language server looks up a definition, its
references or a file's symbols in one call. Without one it maps the code by
grep, one round trip at a time, and several sessions in parallel each pay that
again. The servers come as plugins in the official marketplace. `buddy init`
prints one line for each language that is at least 10% of the repo's tracked
source:

```
language server: go (97 files) — configured: gopls on PATH, gopls-lsp enabled in settings
language server: python (141 files) — NOT CONFIGURED: pyright-langserver not on PATH; pyright-lsp not enabled
  fix: npm install -g pyright && claude plugin install pyright-lsp@claude-plugins-official, then run /reload-plugins in open sessions
```

- **The server** is looked up on `init`'s own PATH, absolute entries only.
  Claude Code starts it by name from the PATH of the shell `claude` was
  started from, so run `init` from that shell. `go install` puts `gopls` in
  `GOBIN`, else the first `GOPATH` entry's `bin`, else `~/go/bin`. When that
  directory is not on PATH, the fix says to put it there and to start `claude`
  again: a running session never sees a new PATH.
- **The plugin** must be enabled as `<name>@claude-plugins-official` in user
  (or `$CLAUDE_CONFIG_DIR`), project or local settings, the later file winning
  per full id. Managed settings, `--settings` and `--add-dir` are not read. A
  `false` in some file gets a fix naming that file's `--scope`.
- **"Configured"** means the settings and PATH say so. Only the session can see
  whether the plugin actually loaded: the skill tells it to check its own tool
  list and, if the tool is missing, to tell you once.
- **Covered:** Go, Python, TypeScript/JavaScript, Rust, C/C++, Swift, Ruby. Any
  other language prints nothing rather than something half right.
- It never changes `init`'s exit status, never blocks, never runs in a hook,
  and never installs anything or edits your settings. Re-running `buddy init`
  in a repo that already has a ledger changes nothing else.

## GitHub issues — the reader and the issue-author hook

On a public repository anyone can open an issue or comment on one, so an agent
that runs `gh issue view` reads a stranger's words beside the operator's
(D-215). Two scripts, neither part of `buddy` (the claims binary has no
network) and neither installed by `install.sh`:

- **The reader**, `python3 -I scripts/issue-read.py <number> [--repo OWNER/REPO]`
  or `--list [--state open|closed|all]`. It asks gh who is logged in (`gh api
  user`) and keeps what that account wrote, compared by numeric account id,
  never by login. An issue someone else opened is refused by number alone
  (exit 3, no title); a pull request is refused (v1 reads issues). Otherwise
  it prints the title on one line, the body, and each of the operator's
  comments numbered with its timestamp, then `last allowed comment: K`;
  comments by anyone else are a count, with no login and no text. Any gh
  failure prints no issue text and exits 2, naming the step; the whole answer
  is assembled before anything prints, so a failed last page shows nothing.
  `--list` prints the operator's issues and a count of the rest.
- **The hook**, `scripts/hooks/issue-author-gate.py`, a PreToolUse hook on
  `Bash|WebFetch|Monitor` (Monitor's command runs in Bash's shell). It
  refuses (exit 2, one line naming the reader, nothing echoed from the call)
  `gh issue` and `gh pr` unless the next word is a write (`create`,
  `comment`, `close`, `edit`, `reopen`; `pr ready`, `merge`), so a read gh
  adds later refuses by default; `gh api` on a path naming issues,
  pull, pulls, comments, search, graphql, notifications, events,
  received_events, timeline, discussions, logs, projects, deliveries or
  milestones, or an endpoint it cannot read (a variable); every top-level gh
  command outside a short list known to read no issue text (`repo`, `release`,
  `run`, `workflow` and the like), so `search`, `status`, `discussion`,
  `project`, `agent-task`, an alias and any extension but `stack` refuse; any
  gh under `xargs` or `parallel`; and a Bash word or WebFetch url that is a
  GitHub URL to such a page (normalised as a URL parser reads it), curl's
  included, while repository files (`/blob/`, raw.githubusercontent.com)
  pass. It reads the command with its own small shell lexer: quotes,
  `$(...)` and backticks (quoted too), here-documents and here-strings,
  `sh -c`, `eval`, `trap` and `env -S` text, what is piped into a shell,
  redirections dropped from argv. A quoted mention
  passes (`grep -rn "gh issue view" skills/`); the same words unquoted are
  refused. Outside its jurisdiction (no `gh` word, no `github`) it exits 0;
  inside it, a command it cannot read refuses. A variable, a function, a
  wrapper script, another interpreter and an MCP GitHub tool all pass it: a
  seatbelt (D-005), recorded in the script's header with the over-refusals.

Allowed authors are the authenticated gh user only, the machine's operator
(invariant 6), with no configuration. **Turning it on is the operator's act**:

```sh
cp scripts/hooks/issue-author-gate.py scripts/issue-read.py ~/bin/
```

then, in `~/.claude/settings.json` under `hooks.PreToolUse`:

```json
{"matcher": "Bash|WebFetch|Monitor", "hooks": [{"type": "command", "command": "python3 -I \"$HOME/bin/issue-author-gate.py\"", "timeout": 10}]}
```

Wire it only with the copy in place: python3 exits 2 on a missing script, and
exit 2 blocks the call, so that line with no file behind it refuses **every
Bash, WebFetch and Monitor call** on the machine. `install.sh` reports both (`issue-author
hook:` lines: the copy current or DIFFERS, the wiring, and that MISSING case,
loudly) and, unflagged, changes neither; under `--refresh-hooks` it replaces
a wired copy that DIFFERS once the checkout's bytes pass `--self-test`, never
installs a missing one, and names a copy still differing in its last lines
(D-232); `uninstall.sh` names the copies it leaves and
says to remove the settings line first. Self-tests: `python3 -I -B
scripts/hooks/issue-author-gate.py --self-test` and `python3 -I -B
scripts/issue-read.py --self-test` (a fake gh), both in the hermetic tier.

## Measuring context cost

For a privacy-preserving seven-day baseline (counts and byte lengths only):

```sh
scripts/cost-report.sh
# Or point it at another Buddy repo's ledger. That ledger lives in the git
# COMMON dir, which is `.git` only in a plain checkout — in a `git worktree`
# checkout `.git` is a FILE and `.../.git/buddy.db` names nothing:
common=$(cd /path/to/repo && git rev-parse --path-format=absolute --git-common-dir)
BUDDY_LEDGER="$common/buddy.db" scripts/cost-report.sh
```

Set `BUDDY_COST_DAYS` to change the window; only transcripts modified in it,
plus a day, are read, and `transcripts seen=` counts those (D-217). Its last
three sections are the prose classes of
`docs/prose-budget.tsv` against their ceilings and the context the week's
requests were billed for (its header says how each is counted), then the
Codex review passes `codex-review.sh` recorded (D-146), aggregates only. A
transcript line that is not JSON (the end of one still being written) is
skipped and counted on a `transcript_lines_not_json` line (D-169). A table line whose ceiling is `report` prints as
`ceiling=report-only`.

For how long sessions spend before their first edit, which is the number a
language server is meant to move:

```sh
sh scripts/startup-report.sh                 # this repo, from its main checkout or any worktree
sh scripts/startup-report.sh /path/to/repo
```

One row per session, from its first typed prompt to its first Edit or Write of
a file in the repo, with its tool calls by kind and the bytes they returned.
"In the repo" means under any of its worktrees, or under a sibling directory
named `<repo>-…` or `<repo>.…` that has since been removed (a landed lane's
worktree, D-217). Sessions started inside a linked worktree are included too.
The minutes are an upper bound: they include your own turns. The `lsp`
line says whether sessions use the tool at all. It takes the same
`BUDDY_COST_DAYS` knob, and prints counts and bytes only.

`sh scripts/model-report.sh [--export <tsv>]` reads the ledger's item claims (not slots, not `orc-*`) as rates per class × tier × model: items, protected items, outcomes, closed with no outcome, fails, reworked items (the slug claimed again), reds per item and requests per item, the class and tier from a description that begins `model=<id> class=<docs|code|test|research|ops> tier=<chore|lite|full> `, the reds from a release note that begins `reds=<n> ` (`outcomes without reds=` counts the rest), the model and effort the holder's recorded ones, and `protected` from the claim's scopes (or a shared claim beside it) against the list in its header, overlap either way (D-175); it prints no pick. `--export` appends each closed item not yet in the file, so the register outlives the sweep's 24 hours (run it before each sweep); its columns are only appended (`tier`, `reds`, `effort`, `protected` after the first 14), an older file's header gains them and its rows read them as missing; every run prints its input's path, rows, created dates and sha256. It also reads the commit receipts on HEAD (#78): per tier x layer (self, panel, design, code, cross-check, reverify, other), how many layers wrote a count group (`<layer>: 3 raised, 2 fixed, 1 answered, 1 reproduced`) and each count summed over the layers that wrote it, a count not written reported as not recorded, never as zero; `--export` appends each receipt's layers once to `<tsv>.receipts`. Counts and ids only; `BUDDY_LEDGER` and `BUDDY_MODEL_FLOOR` (default 10) are its knobs.

`BUDDY_LEDGER` is a knob of `cost-report.sh` and `model-report.sh` only: `buddy`
itself never reads it and finds its ledger from the cwd's git common dir.

The other reports print counts, ids and byte lengths only, like these:
`sh scripts/wake-report.sh [project]` (idle→wake warm or cold by what woke it,
tokens re-written; its window is `BUDDY_WAKE_DAYS`, default 7, not
`BUDDY_COST_DAYS`, and its header names the knob; see "Waiting without going
cold"), `sh scripts/fleet-report.sh
<list-file>` (per listed project ledger: verdict, counts, STALE, mail and pause
ids; see "Landing through an orchestrator") and `sh scripts/subagent-report.sh
[--since D] [--until D]` (Agent calls by model parameter and word, the model each
ran on, subagent transcripts per session, orchestrators' first-launch prompt and
landing reads, buddy-verb Bash bytes; its header says what each number feeds).

`sh scripts/overhead-report.sh [--weeks N] [--repo] [--jobs N]` is the token-overhead audit's instrument (#149), so a later audit's numbers compare with its: per week, over every project's main-thread transcripts, requests and prompt tokens, coordination-only requests, carried bytes (skills, verb calls, hook text; bytes/4 x the session's later requests, an upper bound), the tail after the last edit or commit and its composition, handoff overrun past 300k, verb calls by verb (by the call's first verb, as #149 counted, and by each buddy segment, `$( )` included), hook text by marker and denials by kind; a SUMMARY table repeats #149's headline columns. Its definitions are one block of `scripts/overhead-report.py`, named as #149 names them, and its header says what each table misses; `--repo` adds the tables for this checkout and its worktrees alone. Counts, byte lengths, week labels and fixed marker names only; `--self-test` runs it over a fixture.

`sh scripts/leftover-report.sh [--all] [<repo> ...]` (darwin) lists this user's processes
that launchd adopted when their parent died (not those launchd started), each
tied to a session by the `CLAUDE_CODE_SESSION_ID` or `CODEX_THREAD_ID` in its
environment, a scratchpad cwd, or a cwd in a session's worktree, against the
ledgers named (default the cwd's): pid, age, RSS, tree, the kernel's executable
name, never argv; 50 rows unless `--all`. OWNED (an open session: tell it), STALE (every session tied
has ended), UNKNOWN (the operator's). It ends nothing; darwin withholds a
platform binary's environment (`/bin/sh`), so such a process ties by cwd or not
at all. Its header has the measurements. `buddy tidy --processes` (D-300) is what may
ask one of them to quit.

## Model routing — the `model-router` skill

`skills/model-router/` is a drop-in skill for any Claude Code user, with buddy or
without it (D-177). It installs with the other skills. Its `router.py` (Python
3.8+, stdlib only, run as `python3 -I`) has three jobs:
- scan the user's own past Claude Code and Codex sessions into a counts-only table;
- draft a `route-cap` line for the user to edit, undated, with each split it saw
  as a commented candidate;
- print a model pick for a new session, inside the line the user wrote.

It reads structure only: tool names, enum fields and counts, and tool inputs
reduced in memory to labels. It never reads message text. Every print opens with
a line saying it confers no authority. It launches, configures and edits nothing.
It writes its table and `refused.txt` to `${XDG_STATE_HOME:-~/.local/state}/model-router/`,
and refuses any target inside a work tree.

Under buddy, a coordinator passes the item's review tier as `router.py pick --tier`,
as the router's own SKILL.md teaches (the fleet skill names no pick recipe).
A full-tier item, an omitted tier, a protected path and a review all keep the
default. On a line with `tiers=`, so does an item with no `--touch`, and any touch
that is not a prose file outside the model report's protected list (D-180).
No subagent is routed in this version.

The reference is `skills/model-router/reference.md`: the grammar, each refusal,
the pick rules, the class rule, the signals and their version ranges, the table
format and the exit codes. `docs/ROUTER-SKILL-PLAN.md` holds the design and the
measurements. The hermetic tier runs `router.py --self-test`.

## Structured adapters (experimental)

Step 2 adds `buddy.adapter.v1` ledger receipts and a separate `buddy-adapter`
executable speaking newline-delimited `buddy.control.v1` JSON. It controls one
worker it launches. The claims binary neither launches processes nor sends
native input. This does not install anything; build an opt-in copy with
`go build -o /absolute/private/bin/buddy-adapter ./cmd/buddy-adapter`, alongside
the matching `buddy` binary. Schema 15 is required for adapter inbox metadata.
Older binaries refuse a migrated ledger, so qualify on disposable repositories
before an explicitly authorized installation/migration.

The adapter launches exactly the native builds its committed admission records
name (D-079, "Admission records" below), never a version range. Claude uses the
streaming wire contract inspected in installed Agent SDK 0.3.202; there is no npm
runtime dependency. The artifact and its version are checked at every launch.
Capabilities return `supported`, `experimental`, `unsupported` or `unknown`.
All provider-backed control remains experimental. Attaching to existing sessions
is unsupported. Claude resume requires an accepted wake, a journalled terminal
result (`completed` without error, `aborted_streaming`, or `aborted_tools`) and
subsequent idle for every input. Where the record grants
`compaction_observation`, a manual compaction boundary plus
its exact-input `local_compact_completed` result and idle also admits resume.
Cancellation errors stay visible; unfinished
or uncertain recovery refuses before ledger refresh or native launch. The isolated recovery fixture exercises
Codex resume after a completed turn with preserved receipt/journal artifacts;
the interrupted recovery fixture covers the bounded Codex faults described below.
Bounded Codex compaction and Claude completed-turn fixtures are described below.
Arbitrary tool-effect recovery remains unqualified. Context/cache telemetry is
unknown; no Claude cache timing is applied to Codex.

### Captured identity and ledger input

Save the exact `buddy.lifecycle.v1` begin receipt once. Direct lifecycle calls
accept `--harness codex|claude` (default Codex); pass the captured harness on
subsequent calls so their receipts stay correctly labeled. An adapter never
parses `hello`, `msg`, `who` or `sent` output and never reads a successor's token
to repair a delayed event.

```sh
buddy adapter inspect --session NATIVE_ID --incarnation CAPTURED_TOKEN
buddy adapter queue --session SENDER_ID --incarnation SENDER_TOKEN \
  --to RECIPIENT_ID --to-incarnation RECIPIENT_TOKEN --body 'Work brief; scope authorized separately by the operator'
buddy adapter inbox --session RECIPIENT_ID --incarnation RECIPIENT_TOKEN
buddy adapter inbox --session RECIPIENT_ID --incarnation RECIPIENT_TOKEN --message 42
buddy adapter delivered --session RECIPIENT_ID --incarnation RECIPIENT_TOKEN --message 42
```

The sender and recipient must both be live under their captured incarnations
when queueing. Once queued, the sender may end without losing the message.
Fetch returns at most 20 messages with fenced bodies and explicit peer
provenance; `more` means another fetch is needed after marking ingested items.
Point lookup is independent of the first page. Fetch does not mark delivery.
The recipient explicitly reports delivery after successful ingestion. Retries
of that exact delivery are idempotent. Legacy `buddy inbox`/hook drains exclude
this separate incarnation-bound channel, preventing a successor from consuming
an old assignment. Operator/legacy mail keeps its existing behavior.

The legacy views keep the two channels apart rather than hiding one (D-076).
- `who`/`status` print an `ADAPTER` line beside `INBOX`. It shows mail queued
  for the current incarnation and its oldest age, mail captured for an earlier
  incarnation, and whether a receiving endpoint is registered.
- A `buddy msg` result counts adapter mail separately. For a session the ledger
  records as an adapter recipient, the line says that its adapter never fetches
  a plain message, rather than predicting delivery at its next tool call.
- No socket wake is ever offered to an adapter recipient; its adapter wakes it.
  `buddy sent` labels an adapter message as such.
- `buddy msg --supersedes` refuses to correct an adapter message.

`inspect` returns identity, worktree, lifecycle observation, queued-message
metadata, READY SHA, run outcomes, endpoint observations and the own-claim
postures this build's gate states (`"gate":{"own_claim":[...]}`, D-235). Ledger absence of
an idle report or approval telemetry is `unknown`. No READY or outcome is a
claim of native completion. Acknowledgment and work completion are `unknown`
unless a separate consumer has evidence; this slice exposes no operation that
turns a model turn into either. Native result references are emitted separately.

### Preparing one launch

Choose an absolute receipt path in a private artifact directory. The file must
not exist on a new launch. A `.events` journal beside it records transport
intent/results and holds an exclusive lock. Keep both, private to the operator
(they hold native approval details), for reconciliation. Missing begin
receipts and uncertain sends are never retried blindly.
Before native launch, a synced `.start` intent is created. It remains if launch
or registration becomes uncertain, preventing an automatic fresh start even
when no receipt was published. Reconcile it; do not delete it to force a retry.

The gate command must exactly match the running binary and selected paths,
with each path enclosed in POSIX single quotes:

```text
'/absolute/private/bin/buddy-adapter' hook --receipt '/absolute/private/worker.json' --buddy '/absolute/private/bin/buddy'
```

For Claude, put that exact command in an explicit settings JSON file, with a
synchronous `PreToolUse` matcher naming `Edit`, `Write` and `NotebookEdit`. The
matcher must be `""`, `*`, `.*`, an exact `|`/`,` list naming all three, or
the anchored literal alternation `^(Edit|Write|NotebookEdit)$`; any other
pattern refuses (D-077). Keys are exact, case-sensitive and unique. `async` must be absent or `false`, and `timeout` must be
10-600 seconds. `onFailure` may be `"block"`, on every gate entry or none, only on a build
where a failed gate was measured to refuse with it (`claudeOnFailureVersions`,
2.1.354 alone: D-292) and whose settings reply shows it; else the launch refuses. The settings contract accepts only `hooks`, false `disableAllHooks` and
`allowManagedHooksOnly`, and an `enabledPlugins` map whose values are false.
Anything else refuses, native lifecycle handlers included: the controller owns
lifecycle translation. Claude is launched with empty user/project setting sources and explicit empty MCP config.

The hook admits a payload `cwd` physically inside the worktree but not below a
nested `.git`, git directory or mount, where the gate may judge from another
ledger or root; a refusal blocks the call (D-227).

**Claim renewal (D-078).** The controller renews the worker's claims from
COMPLETED native writes, with no hook added to the gate contract. The backend's
reader classifies each completion and hands its paths to a bounded,
non-blocking mailbox. The controller then runs `buddy lifecycle renew` under the
captured identity. The mailbox holds at most 256 paths and 64 KiB; overflow
drops renewal candidates with a coverage gap, never an approval, result, idle
or control response. A path renews at once the first time and then at most once
every 30 s. Paths are coalesced and sent with empty and `.` components
removed; `..` is kept. A turn's idle or end first applies one batch of what is
due, so the journal records that renewal before the idle. Each lock hold runs
at most one batch (128 paths, one 10 s ledger bound), so a waiting approval
waits for at most two. A path whose spellings
Buddy could not all resolve comes back in `unresolved_paths` and makes coverage
`unknown`. Each batch journals one `renewal` receipt:
the launch generation, the fenced native paths, where Buddy placed them, the
count renewed, and `coverage` `observed` or `unknown`. Renewal receipts are never
written to stdout. A renewal never clears the approval observation gap and
changes no lifecycle state. What renews:

- **Claude.** Only a non-replay, main-thread (`parent_tool_use_id: null`)
  `tool_result` whose `tool_use_id` matches an Edit, Write or NotebookEdit use
  recorded in this launch, from the assistant block or the `can_use_tool`
  request. It renews when `is_error` is explicitly `false`. On 2.1.291 and
  2.1.299 a successful Write OMITS `is_error`, as measured. There, and only for Write, it
  also renews when the frame's single `tool_use_result` is an object with
  `type` `create` or `update` and a `filePath` equal to the recorded input.
  `is_error: true`, a gate or operator denial, a use with no result, a
  subagent's or replayed result, Bash (even `sed -i`) and an unknown id renew
  nothing. A missing provenance field or an unwitnessed omission reports
  coverage `unknown`. `tool_result_meta` is read by shape, never by presence:
  an entry whose `non_execution_kind` is `permission-rule` or `user-rejected` (no decision, or
  `reject`) means the call did not run; an entry with no kind and a
  `permission_decision` of `accept` changes nothing, so the rules above decide;
  any other shape (two entries, an unknown kind or key, an id-only entry, a
  kind beside explicit `is_error:false` or beside an omitted `is_error` and
  the Write's create/update witness, an entry naming a result the frame
  does not hold) renews nothing and reports coverage `unknown`. 2.1.354's
  `refused_by` and `hook_framing`, either or both, count on a hook's refusal, and
  `write_kind` on an accepted Write whose omission is witnessed; nowhere else (D-291).
- **Codex.** Only `item/completed` for a `fileChange` with `status`
  `completed`, in the active turn, and only in a turn this launch started
  with its own `turn/start`. It renews every
  `changes[].path` and every `kind.move_path`, or none of the item if any
  change is malformed. `failed`, `declined`, `inProgress`, `item/started` and
  every `commandExecution` (even exit 0) renew nothing.

Correlations die with the backend, so nothing pairs a tool use with a result
across a resume. A completion queued under another launch generation is
discarded as lost coverage. Buddy's transaction refuses any token but the
captured live one.
After native initialization and before input, the adapter holds the `get_settings`
reply to that same contract, managed policy included: `allowManagedHooksOnly: true`
refuses even when the flag hooks still appear configured. This observes a
configuration, not that a hook ran. Claude also
requires `hooks.mods` to be the admission record's Mod profile for the declared
version, and the record's bytes to be the executable's. Before admitting input, the
adapter reloads the launched child's plugins, checks that the native inventory is
exactly the record's built-in list at their built-in paths, and checks
effective settings again. Up to 2.1.312 that list is `cc-plugin-agents-md@builtin` and
`cc-plugin-plugin-authoring@builtin`; 2.1.354 adds `privacy`, `flag-gate`, `flag` and
`verbs`, named the same way. A record can list only built-ins the code knows. Missing or
unexpected inventory and reload errors refuse. The first built-in includes a
Mod; an empty optional plugin map never meant that all Mods were absent.

Every Claude worker, started or resumed, runs with `DISABLE_AUTOUPDATER=1`,
`DISABLE_TELEMETRY=1` and `CLAUDE_CODE_EXPERIMENTAL_CODE_MODE=0`, whatever the
adapter inherited, as in the runs that qualify a build. It sends no usage
analytics and fetches no feature flags, and Claude Code documents what goes with
the flags: ultrareview, the advisor, channels and some MCP features among others,
and Remote Control where your organization requires Trusted Devices. A
signed-in 2.1.354 without the second variable loads a `telemetry` built-in that no
suite ran beside, and refuses. Your own sessions are not touched.
A start or resume refuses when the adapter inherits `CLAUDE_CODE_SAFE_MODE` or
`CLAUDE_CODE_SIMPLE` turned on, or a nonempty `CLAUDE_CODE_SHELL_PREFIX`: each can skip or
wrap the gate hook. Unset it for the adapter.
It refuses, too, while Claude Code's own global config file is empty or holds a filled top-level
`env` map, whatever it sets: by its source (2.1.312, not run) that map goes over the worker's
environment (D-293). It looks at `~/.claude.json`, `~/.claude-custom-oauth.json` and
`~/.claude/.config.json`, or at those names in `CLAUDE_CONFIG_DIR`. The refusal names file and
keys: take the map out; export what a worker needs. It is only read.
The legacy `no_mods` assertion refuses.

Each profile belongs to its record's exact build and is a startup compatibility snapshot.
Actual
Buddy hook denial needs separate native evidence under this exact profile.
The check refuses worker input, not startup code from an already loaded Mod.
Optional/managed Mods and later changes to the loaded configuration remain
outside the qualified profile; a Mod can override a user PreToolUse refusal.

For Codex, use an isolated `config.toml` with the exact gate command and a
`^(apply_patch|Bash)$` PreToolUse matcher. Shell-routed patches arrive as `Bash`,
so an `apply_patch`-only matcher is refused. The reversed literal union, an
empty matcher and `.*` are also admitted. Inspect and authorize the exact hook hash in
that temporary/native configuration before launch. Supply that `currentHash`
as `gate_hash`. The adapter calls native `hooks/list`: it requires the exact
trusted synchronous command/hash, both patch and shell coverage, and no configuration
diagnostics or other enabled hooks. It never edits hook trust. Configured and
trusted metadata do not themselves prove observed enforcement.

A launch JSON file has this shape (replace paths and supply actual evidence):

```json
{
  "worktree": "/absolute/repository/worktree",
  "permission_mode": "workspace-write",
  "harness_version": "0.160.0",
  "hook_config": "/absolute/private/codex/config.toml",
  "gate_command": "'/absolute/private/bin/buddy-adapter' hook --receipt '/absolute/private/worker.json' --buddy '/absolute/private/bin/buddy'",
  "gate_hash": "EXACT_NATIVE_HOOK_HASH",
  "hooks": {
    "configured": "observed",
    "trusted": "observed",
    "observed": "unknown"
  }
}
```

`harness_version` is the record's `version`. For Claude use its settings JSON
path, omit `gate_hash`, and add `"mods": "<the record's claude.mod_profile>"`
inside `hooks`. Start and resume refuse a different installed version or build,
including another admitted one; a captured conversation is never upgraded to
another version.
`native_session_id` may
name a fresh UUID; otherwise the Claude adapter generates one. Permission modes
are `read-only` and `workspace-write`, mapped to Codex sandbox modes and Claude
plan/manual modes. Choose only permissions already authorized for the launcher.
There is no bypass/auto-approval mode or arbitrary extra-arguments field.

`own_claim` (optional; D-235) is the worker gate's own-claim posture, D-228's
arm: `"off"` (the default when absent: no line, no refusal, as before D-235),
`"deny"` (an edit no claim of the worker covers, while another session holds a
claim in that ledger, is refused), or `"warn"` (Claude only: the `BUDDY
UNCLAIMED:` line, and the call proceeds to the operator approval as before). The
inherited `BUDDY_OWN_CLAIM` never reaches a worker's gate: the hook appends the
receipt's value last, so only this field decides. A present key must be exactly
`own_claim` holding one of the three strings (`null`, `""`, another word, a
case variant or a second key refuse the launch, and in a receipt block every
call). A Codex `"warn"` is refused at launch (its gate writes no warn, D-228
D9). A Claude `"warn"` needs a record granting `own_claim_warn` for every
artifact of that version: of the committed ones, 2.1.354's alone. The posture
is fixed at start: `--resume` reads it from the receipt. Under `"warn"` or
`"deny"` the hook blocks every call when `--buddy` does not state an own-claim
gate in `buddy adapter inspect` (a build before D-228), naming why on stderr.
`buddy diagnose` reports it as `own_claim`; confirm a launch's posture with
`buddy diagnose --receipt` after start: a `buddy-adapter` built before D-235
ignores the key, runs off, and its receipt then reads `off`.

```sh
/absolute/private/bin/buddy-adapter --harness codex \
  --executable /absolute/path/to/codex --buddy /absolute/private/bin/buddy \
  --launch /absolute/private/launch.json --receipt /absolute/private/worker.json \
  --label worker-label
```

#### Admission records

Which native builds the adapter may launch is the set of committed
`buddy.admission.v1` records under `internal/harness/admissions/<harness>/<version>-<sha8>/admission.json`,
compiled into the adapter (D-079). Each binds the exact `--version` text, OS and
architecture, the executable's sha256 and size (for Codex, every entry of the
release tree: `bin/codex`, `bin/codex-code-mode-host`, `codex-path/`,
`codex-resources/`, `codex-package.json`, the `codex` link; an undeclared entry
refuses), the code-owned adapter contract id, Claude's Mod profile and built-in
list, and the tiers its evidence earned: `start`, `resume`,
`compaction_observation`, and for Claude `own_claim_warn` (D-235: the suite
`qualify-claude-own-claim.py`, a separate warn launch whose line must reach the
model with each approval still asked). A tier is granted only with every suite the code
requires for it and an independent checker's passing verdict; omitted means
denied, and no record can grant Codex `reconcile`. Before anything runs (not even
`--version`) the adapter hashes the executable, finds the record by those bytes,
and requires its contract, platform, tier and profile; then the exact version
text; then the live checks above. A refusal names its code: `admission_missing`,
`artifact_mismatch`, `package_mismatch`, `contract_mismatch`, `platform_mismatch`,
`tier_not_granted`, `profile_mismatch`, `version_mismatch`, `global_config_env` (D-293). An unrecorded version
is refused before the `.start` intent is written; a start-only record is refused
before a resume refreshes the ledger.

`--retained` replaces `--executable` with the pinned copy for the declared version,
`~/.buddy/harness/<harness>/<version>-<sha8>/` plus the record's executable path
(`claude`; `claude.app/Contents/MacOS/claude` for a build that ships in
`claude.app`; or `bin/codex` inside a copied release tree). The interactive harness
updates itself and keeps only a few versions; a worker should run a copy kept
outside that storage. The adapter never copies or fetches a binary: put the
byte-exact copy there first (`ditto` of the file, the whole `claude.app` or the
release directory; macOS kills a bare copy of 2.1.354's executable), and it is
hashed like any other path. Workers and version probes run with
`DISABLE_AUTOUPDATER=1`.

**Qualification candidates (D-080).** A build's suites run before its record
exists, through a metadata observer, not the native file. `--qualify-candidate
<path> --qualify-sha256 <hex>` is the one route for that: the path is the candidate
artifact (Claude's Mach-O, or `bin/codex` inside its release tree, never a link),
and the operator or the runner types the digest. The adapter
hashes it when the flags are read and again at every launch, REPLACES the
committed records with one for exactly those bytes, and refuses every start and resume whose provider
is not on a loopback IP: `ANTHROPIC_BASE_URL` for Claude, the selected
`model_provider`'s `base_url` in the `config.toml` beside Codex's hook config
(a profile, a key or provider name that is not bare, a table or multi-line value, a built-in
provider's id and a `.env` beside it refuse). It also refuses an inherited, non-empty `HTTP_PROXY`, `HTTPS_PROXY` or `ALL_PROXY` (either case) and,
for Claude, any `CLAUDE_CODE_USE_*`, `ANTHROPIC_UNIX_SOCKET`, `ANTHROPIC_PROFILE` or
`ANTHROPIC_CONFIG_DIR`, `0` included; a production launch does not. `--executable` may
be an observer, hashed with the flags and required unchanged. Every control
receipt carries `qualification_candidate` (the sha256), the captured receipt
records the binding, and a resume in the other mode, or under another
candidate, refuses. Codes: `candidate_mismatch`, `candidate_outside_fixture`.
Not with `--retained`.

**Qualifying a release (D-081).** Every qualification runner binds the binary
it was given: it hashes the resolved file, reads its `--version`, and types
`--qualify-candidate`/`--qualify-sha256` onto each adapter it starts, recording
the binding in its result as `qualification_candidates`. No environment
variable is involved. Each checker reads the admissible versions from the
committed records and takes `--candidate harness:version:sha256`. It accepts a
candidate run only when the run bound exactly those bytes and the adapter's
receipts show the route was taken. The operator's entry point is

```sh
python3 scripts/qualify-release.py --harness claude --executable ~/.local/share/claude/versions/X
python3 scripts/qualify-release.py --harness codex \
    --executable ~/.codex/packages/standalone/releases/X-aarch64-apple-darwin/bin/codex \
    --claude-peer /path/to/a/recorded/claude
```

It retains the build at `~/.buddy/harness/<harness>/<version>-<sha8>/`
(staged, verified entry by entry, renamed; never overwritten). It runs every
suite the code requires from that copy, then each suite's checker. It writes
`docs/admissions/<date>-<harness>-<tag>/` and the record for the tiers that
earned it. It writes nothing without `start`, over an existing record, or
unless the tree was clean at one HEAD throughout. It commits nothing. Read the
release notes against the adapter's contract before running it. A changed
default the adapter relies on is a reason for no record, whatever the suites
say.

The first output contains the immutable lifecycle identity. Keep stdin open for
controls; EOF closes the owned transport and does not mark the logical session
ended. Supply `--resume` instead of `--launch` only with the preserved receipt
and its complete `.events` journal. A missing or empty journal, malformed journal
record, or unresolved `.start` intent refuses before native control. Recover the
original artifacts and reconcile uncertainty; deleting them is not a retry
procedure. Resume never begins a new incarnation or resumes a native ID from
peer text. The journal is local recovery state, not a tamper-evident audit log:
it cannot detect every valid-prefix truncation or deliberate same-user rewrite.

**The ownership record and what resume refuses (A-02).** Beside the receipt,
`<receipt>.proc` records who last spawned a worker for it: the adapter's pid and
start time, the worker leader's pid, kernel start time, process group and
session, and the executable's identity, bound to the `.events` journal (device
and inode) and the receipt path. Every spawn, start or resume, publishes an
intent for a fresh attempt BEFORE the child is created and the spawned record
before the adapter writes its first native byte. `--resume` is refused, with
nothing signalled and nothing written, while:

- the record is missing (a receipt from before ownership records, or a removed
  record; a free journal lock proves only that the adapter exited, never that
  its worker did);
- the record is bound to another journal or receipt, or names another identity;
- the record is intent-only: a worker may have started before its pid was
  published and nothing identifies it (a start that failed with no child
  records `not_started`, which admits: D-216). The refusal names the receipt,
  the attempt and the recording adapter. The adapter has verified nothing;
  after their own check for a stray worker, the operator's recourse is a fresh
  worker with a NEW receipt. Never delete the record or resume the same
  captured session;
- the recorded adapter, worker leader (by pid AND start time) or process group
  is still there (`kill(-pgid, 0)`; only "no such process" is absence, so an
  unreaped zombie member or a permission error also refuses). A pid that
  exists with another start time is recycled: not ours, never signalled,
  counted as gone, although its numeric group still refuses while it exists;
- an escaped descendant the record names (see below) is still running, by pid
  AND start time;
- the record's escaped-descendant section cannot vouch for what it holds: it
  dropped observations for want of room (it keeps at most 256), its last scan
  could not observe everything it needed, one it names cannot be observed now,
  or the section is malformed. The recourse is a fresh worker with a NEW
  receipt.

Only an observation that could not be made at all, or a record that cannot
vouch for itself, refuses outright. The alive verdicts clear with time:
`--wait-prior DURATION` (at most `10m`, only with `--resume`) re-runs the whole
admission every 250 ms, waiting through a prior adapter that still holds the
journal lock, and resumes once everything recorded is gone; it refuses at its
bound, at a non-waitable refusal, or at an observation error, naming the last
reason. It sends no signal and writes no ledger row while waiting, and it runs
before the 30 s start budget. No option ends a process the adapter cannot pin
(D-077, the operator's 2026-10-11 choice): end it by hand after checking, or
wait for it.

**Escaped descendants: observed, recorded, reported, never signalled.** A
descendant that left the worker's group (a `setsid` tool, a shell's job
control; measured, Claude Code runs every Bash tool shell in a session of its
own) is outside what Close signals. While the worker runs, the adapter reads the
process table every second and records, in `.proc`, each escaped descendant it
can attribute by unbroken parentage from the worker (every parent re-checked by
pid and start time after the read). Every shutdown the adapter starts turns
write admission off, finishes one last scan, and only then closes the worker's
stdin. The close report in `.proc` lists the escaped descendants captured then
as `ended` (observed gone), `survivors` (still running after the group was
ended and the leader reaped) or `unknown` (could not be observed), and the
adapter prints the same on one stderr line, naming survivors by pid. One that
left the tree before any scan saw it (a double fork, or a child started after the
last scan that left its session and whose parent then exited) cannot be
attributed, so the
report always says `unattributable: unknown` and never that the tree is empty.
If the record could not be written, the adapter says so on stderr: the file
then holds an older observation, and a resume reads that one.

**Native stderr is fenced (D-200).** A worker's and a `--version` probe's own
stderr reach the adapter's stderr through a pipe it reads, one line per native
line: `native stderr: ` and the line through `internal/fence` (escapes and
format characters dropped, at most 1,024 bytes, `…[truncated]` past it). Past
64 KiB per child the adapter says so once, keeps reading so the child never
blocks, and prints how many lines and bytes it did not show when the stream
ends. Close returns after the worker's last line, so the close report follows it.

Claude additionally requires at least one accepted wake and, for every recorded
wake, an exact native input UUID, a terminal result (`completed`, or the measured
cancellations `aborted_streaming` and `aborted_tools`, D-075) and a subsequent
idle event. Missing results, unresolved approvals, unknown wake delivery and
interrupted turns refuse before ledger refresh or native launch. Preserve the
native conversation in its original Claude state directory as well as Buddy's
artifacts. Resume uses exactly `--resume <captured-id>`, rechecks the pinned
version, permission mode, effective gate settings and built-in Mod inventory,
and never substitutes `--continue`, a new session or a fork. Native initialization
with missing conversation history refuses; receipt files cannot recreate it.

### Control and approval channels

Each stdin request supplies `schema`, a caller request `id`, `operation` and
the complete captured `identity` object. `send` takes a queued `message_id`,
never an assignment body; the native input is a bounded peer wake asking for
explicit adapter-inbox retrieval. `inspect` projects native and ledger
observations. For Codex its `state` and `detail` are `thread/read`'s thread
status (fenced, capped at 64 bytes). On a build an admission has measured to
honour `itemsView: notLoaded` (none yet), the latest turn's id and status, read
with `thread/turns/list` (one turn, items not loaded), follow in `detail` as
progress and never move the state: a turn `inProgress` or `completed` is
activity, not completed work; a server that rejects that read leaves the
`thread/read` answer. Every other build is never sent it: a reply carrying the
turn's items could pass the frame bound and end the worker (D-197). `interrupt` requires the exact native `turn_id` and reports a
request, not completion. Native events carry result references and statuses;
transport loss remains unknown, not a logical session end.
Continuously consume adapter stdout. If a stalled consumer fills the bounded
native output queue, the adapter closes native input and its owned child;
output EOF, malformed native frames and a frame past the 4 MiB bound also close
that transport, as uncertainty: pending approval becomes unknown, never absent.
So does a Codex notification that moves state (`turn/started`,
`turn/completed`, `thread/archived|deleted|closed`, an approval request) with
a field the adapter needs and cannot read: each method is read by exact key,
its own fields only, and the error starts `the adapter ended the transport:`,
naming the method, the field and its JSON kind, never the value; a
`turn/completed` whose status is not `completed`, `interrupted` or `failed`
ends it when that turn is the active one or none is tracked (idle is never
inferred). Dropped,
such a notification left the adapter busy for good (D-207).

The worker runs in its own process group, so a terminal `^C` does not reach it
directly. Close, and INT/TERM/HUP to the adapter, end that group: SIGTERM, then
SIGKILL as soon as the leader has exited or after 2 s at most, while the leader
is still unreaped. The grace is the leader's, not its tools': a leader that
exits on TERM at once, or by itself, ends the wait, so a tool still running
gets TERM and KILL back to back. A descendant that put itself in another group
escapes those signals, and stays unsignalled: it is recorded and reported as
above. An isolated Claude 2.1.291 tool fixture reproduced the escape. If the
worker exits by itself while such a descendant still holds its stdout, the
transport is released after the same 2 s by closing the adapter's own end, not
by signalling the holder. Complete descendant cleanup is not qualified; see the
[verification report](CODEX-ORCHESTRATOR-VERIFICATION-REPORT.md). SIGKILL of the adapter runs no cleanup, so a
released journal lock shows the adapter exited, not that its worker did. Treat
prior native ownership as uncertain before resuming. A wake refused before any
byte reached the native stream (busy, interrupt uncertain, closed, text bounds)
is `not_submitted` and can be retried. A write that may have happened stays
`unknown` and is never replayed. An event the ledger could not record makes
the observed state unknown, never `observed_absent`, until a recorded idle or
end. Listed approvals then represent last observations that may be stale or
incomplete; they do not establish that approval is still pending. Pending work
and approval outcomes remain unknown until reconciled, even if event reporting
is delayed by the stalled consumer.

```json
{"schema":"buddy.control.v1","id":"wake-42","operation":"send","identity":{"schema":"buddy.lifecycle.v1","harness":"codex","session_id":"NATIVE_ID","incarnation":"CAPTURED_TOKEN"},"message_id":42}
```

The receipt distinguishes `wake_delivery` from body delivery, acknowledgment,
completion and pending approval. Both adapters use a textual peer marker;
authenticated native peer identity is unsupported. The installed Claude
2.1.289 stream drops the supplied `origin` from replay and result frames.
Replay of the exact input UUID establishes native acceptance. A Claude result
matches a turn only when `user_message_uuid` and the singleton
`user_message_uuids` both name that active input and `queued_turn_count` is
explicitly zero. Missing, coalesced or contradictory evidence leaves it
unresolved and does not admit another wake. These fields were observed natively;
the cached SDK declarations do not describe them. Neither adapter can expand
operator authority.

Approval observations preserve the native request JSON ID (string or integer),
native approval ID, session and turn/item references. The ids a coordinator
copies back are KEYS and are checked where they arrive, never fenced (D-202):
a turn id or string request id is 1-128 bytes of `A-Z a-z 0-9 . _ : / -`, an
integer request id is its canonical decimal, and a Codex thread id meets the
ledger's session-id rule. An `approval` carries the request id as its decoded
value's JSON. A thread id outside the rule refuses the start or resume before
the ledger is touched; a turn id outside it ends the transport (`disconnected`,
its error naming the field, the length and the turn it ended). A request the
adapter cannot list (a request id outside the rule; a Codex request with no
turn id) is answered natively where a refusal is on offer (a Claude deny; a
Codex decline of a command or file change, by an id that is a string or a
number) and published as `approval_refused`, reason in `error`, no approval:
nothing pending changes and the worker keeps running. Where none is on offer
(Codex permissions, user input and elicitation have no supported answer even
with a good id), it is left natively pending ONLY when the adapter tracks an
active turn that is the request's own, and published as `observation_gap`
naming that turn: `pending_approval` then reads `unknown` with the reason
until the next idle or the end, and interrupting that turn is the one control
on offer (whether it releases the request is unmeasured); one naming another
turn, or a finished one, ends the transport. A request naming no turn, and a
Codex REQUEST the adapter does not handle (another method, a method it reads
only as a notification, another thread, no readable thread), is answered with
nothing and published as an `observation_gap` with no turn, which only `ended`
or `disconnected` clears; so is an unreadable `serverRequest/resolved` while
no turn is tracked (with one, that turn's gap). A request id that is absent or
`null` is a notification and is ignored. At most 64 approvals are listed at
once and 64 requests refused or left unlisted since the last idle; past either
the transport ends
(D-207). The pending list in a
receipt carries a `detail_sha256` and a fenced summary of at most 512 bytes.
Exact detail travels once, in the `native_event`, up to 16 KiB; beyond that it
is marked `detail_omitted`. Every Codex command approval measured lists
`accept`, an amendment (allow, and stop asking for such commands) and `cancel`:
an allow sends plain `accept`, never the amendment. Where a list
offers no `decline`, a deny is refused and the request stays pending; an
`interrupt` on coordinator stdin stops its turn while that is the active one
(measured on 0.160.0 alone to resolve the request). A listed request offering
any other object, as a network approval may, takes no operator answer (D-288). Coordinator stdin
cannot approve, and an operator line naming another operation is refused. An operator UI may
explicitly pass an inherited descriptor with `--operator-fd N` (N at least 3);
keep it separate from peer/model streams. The descriptor must be open READ-ONLY
(a pipe, FIFO, character device or regular file), and is checked and marked
close-on-exec before any child starts, the version probe included. An unopened
number, a write end, a socket, a directory, or a FIFO opened read-write
(`3<>fifo`, which would let the worker write approvals) refuses with no child
started (D-077). Open a FIFO read-only, `3<fifo`.
That channel accepts an `approve` request with the captured identity and
`approval: {id, native_session_id, turn_id, decision: "allow"|"deny"}`. Only a
pending matching request is eligible. No session-wide policy grants are emitted.
The response reports submission separately from native resolution; uncertain
outcomes are not retried. Without that operator channel, approvals stay pending.
A definite pre-send refusal is `not_submitted` and leaves a pending request
answerable (for example, denying a request whose allowance is unsupported).
Approval-attempt protection is reconstructed from the durable journal on resume.
Once a response is attempted, its prompt leaves the actionable `approvals` list;
its native resolution remains unknown. Re-emitting the same native request after
resume does not make it answerable again. Only `not_submitted` retains the prompt.
Disconnection removes the old connection's actionable approvals and reports
pending approval as unknown. Old prompts remain historical journal evidence;
only fresh native requests can be answered after reconnecting.

### Reconcile a lost native turn result

**Codex `reconcile` is withdrawn: its capability reports `unsupported`, and the
request refuses before touching the native stream (D-075, D-077).** The pinned
0.160.0 `thread/read` returns full history with no bound, over the live control
transport, and one reply past the 4 MiB frame bound ended the worker mid-turn.
The paged `thread/turns/list` is unqualified. The text below records the
contract as it was, for when a bounded read is qualified.

Send `reconcile` on the control channel with the original `message_id`:

```json
{"schema":"buddy.control.v1","id":"recover-42","operation":"reconcile","identity":{"schema":"buddy.lifecycle.v1","harness":"codex","session_id":"NATIVE_ID","incarnation":"CAPTURED_TOKEN"},"message_id":42}
```

The adapter derives the native turn from its durable wake journal. An optional
`turn_id` must match that record; it cannot substitute another turn. Codex reads
that exact thread/turn from native history and returns `turn_observation` with
`source: "native_thread_read"` and status `completed`, `interrupted`, `failed`,
`inProgress`, or `unknown`. The installed 0.160.0 contract uses `thread/read`
with `includeTurns`; a response exceeding the transport's 4 MiB frame limit or
unsupported full-history storage fails visibly. Missing history stays unknown.
Claude turn reconciliation is explicitly unsupported. The separately qualified
SDK history lookup can correlate input UUIDs, but its conversation messages do
not supply the native terminal result and subsequent idle required for resume.
An assistant `end_turn` is insufficient, and an early crash may leave no history
despite native acceptance. See the isolated history fixture below.

If the wake intent has no recorded turn ID, reconciliation returns unknown
from `transport_journal` without making a native query. Retain the original
artifacts for investigation; do not infer the turn from the latest thread entry.
Reconciliation never resends input, consumes mail, resolves approvals, changes
lifecycle or releases claims. Completed native history does not establish tool
effects, validation or landing. Duplicate `send` still returns the original wake
receipt. Request-scoped approval submission and native turn results remain
separate observations.

### Compaction observations

Codex `contextCompaction` item notifications are retained as `native_event`
records with kind `compaction_started` or `compaction_completed` and exact
`native_session_id`, `turn_id` and `item_id`. The captured incarnation still
must be current. These observations change no lifecycle, inbox, approval or
claim state. In particular, an item finishing does not mean the native turn
is idle or an assignment is complete. Later turn events remain separate.

Claude 2.1.290 and 2.1.291 manual `compact_boundary` frames are retained with kind
`compaction_boundary` and the native boundary UUID in `item_id`. The native
frame has no input UUID, so `turn_id` stays absent. A boundary alone neither
completes a turn nor changes an approval. Its later, exactly correlated
`local_command: compact` success result has zero native turns and no
`terminal_reason`; the adapter records `local_compact_completed` only with an
accepted input, a manual boundary observed during that input, an empty native
queue and no pending approvals. That result names the boundary in `item_id`.
Resume additionally requires the same boundary, result and subsequent idle in
the original journal. Missing evidence refuses before native launch or ledger
refresh. Compaction summaries and conversation history cannot replace it.

Cancellation during the summary response on 2.1.290 and 2.1.291 emits that same
zero-turn local-command `success` shape, but without a boundary or terminal
reason. The wake can already have timed out before the native acknowledgment
arrives. Its outcome stays unknown; neither that late acknowledgment nor the
local result repairs uncertain delivery. Interrupted and incomplete compaction
journals refuse resume before ledger refresh, native launch or journal mutation.

The `compaction_observation` capability is experimental where the launched build's
admission record grants it, and unsupported otherwise. The adapter adds
no compaction command, automatic threshold or scheduler. Preserve the receipt and journal across compaction; neither native
history rewriting nor an absent historical turn authorizes replay.
An interrupted compaction can leave only `compaction_started` in the journal.
After resume, missing completion notifications stay missing: native history and
new activity are separate observations, not permission to repeat prior work.

### Claude endpoint discovery and qualification

The receipt-bound PreToolUse hook captures the receiving process's
`CLAUDE_CODE_MESSAGING_SOCKET` via `buddy adapter endpoint`, bound to the captured
identity and verified PID/start time. Missing export is observed absence;
unavailable process binding is unknown. Endpoint metadata never includes
`CLAUDE_CODE_MESSAGING_TOKEN`, and a launched worker does not inherit its
coordinator's endpoint/token. A custom socket path is preserved. This is an
observation, not a claim that the socket is live or a wake was delivered.
The owned streaming transport is the adapter's wake path. The isolated native
endpoint exercise measures a custom export under `CLAUDE_CODE_TMPDIR` and a
genuinely absent inbox while the receipt-bound hook remains active. The latter
uses a restrictive sandbox only on the disposable native child, denying socket
binding without changing the host. Both cases verify native identity and kernel
process birth, hook denial/allowed controls and an unchanged queued assignment.
Bare mode is not an absence control for this contract because it skips hooks.

The separate peer fixture uses native `SendMessage` between its own disposable
sessions, with captured socket addresses. Native transport acceptance is not
delivery: held and refused sends still return `success: true`, followed by
notices bound to the exact recipient and native message ID. The fixture checks
those notices and whether the marker reaches the receiving provider input.
It leaves the Buddy body queued in all cases. This does not add socket sending
to the adapter or qualify attachment to existing sessions.
Both endpoint and peer cases have separate native receipts for 2.1.289 and
2.1.291; newer admission alone does not qualify these transport boundaries.

Run the isolated opt-in Codex exercise with
`python3 scripts/qualify-adapters.py`. It builds temporary binaries, creates a
disposable ledger and exact-hash test configuration, and uses a deterministic
loopback provider, which calls tools only by the route the build offers (D-279).
By `exec` the close names one escaped process that ended, by pid only; the
measured one was Codex's own `codex-code-mode-host`. It does not install anything, use real provider inference,
or establish Claude/mixed-fleet/recovery readiness. The canonical receipt in
`CODEX-ORCHESTRATOR-PLAN.md` names the exact checks that have run.

Run the isolated Claude exercise with `python3 scripts/qualify-claude.py`.
It builds temporary binaries, uses a disposable ledger and Claude configuration,
and supplies deterministic loopback Messages responses with an inert fixture
key. It measures native handshake, approval separation, actual hook refusal and
positive control, result/input correlation, a second idle assignment and endpoint
capture. It also checks claim renewal (D-078), on the worker's own claims read
from the ledger. On 2.1.291, the claim covering the allowed Write moves. The
operator-denied Write's claim, a never-named control claim and the holder's
claim behind the gate-denied Write do not. The journal holds the renewal after
the allow and before idle. On a version without the measured Write witness,
nothing moves and coverage reads `unknown`. With `--trace-native`, the observer
also records each tool block's id, name, path and `is_error` presence, and the
`tool_use_result` type and `filePath`. It never records bodies. A temporary native parent-policy argument supplies the managed-hook
suppression negative case; it edits no machine policy. Optional `--trace-native`
forwards native stdio unchanged through a temporary metadata observer. Every
attempt retains a `result.json`, including failures and explicit unqualified
cases. The fixture selects the pinned built-in Mod profile and independently
measures gate denial and an allowed control under it. This is local
contract evidence, not production or real-provider qualification.

The additional manual fixtures are:

```sh
python3 scripts/qualify-claude-mods.py
python3 scripts/qualify-claude-endpoints.py
python3 scripts/qualify-claude-peers.py
```

The Mod fixture checks the pinned profile and refusal of optional Mods before
input, then independently demonstrates an optional permissive Mod overriding
an actual Buddy gate denial in a disposable repository. It installs no plugin.
The endpoint fixture is macOS-specific and uses the native process table plus
`sandbox-exec` for its absence control. All fixtures use loopback deterministic
providers, retain artifact hashes and failure receipts, and clean up their owned
processes. See the canonical plan for current results and remaining gates.

The gate, Mod, completed-turn resume and cancellation runners bind the
`--claude` executable (default: `claude` on PATH) and take its own version as the
run's contract; a typed `--claude-version` that disagrees refuses (D-080).
2.1.289 and 2.1.290 are retired (D-079; no binary or hash survives), so the
binary must be one a committed record admits, or a qualification candidate
bound by its typed sha256 against a loopback provider (D-080):

```sh
python3 scripts/qualify-claude.py --claude-version 2.1.291 --trace-native
python3 scripts/qualify-claude-mods.py --claude-version 2.1.291
python3 scripts/qualify-claude-resume.py --claude-version 2.1.291
python3 scripts/qualify-claude-interrupted.py --claude-version 2.1.291
python3 scripts/qualify-claude-endpoints.py --claude-version 2.1.291
python3 scripts/qualify-claude-peers.py --claude-version 2.1.291
```

`--claude` selects the existing executable; the fixture refuses a version other
than the explicit contract. The option does not bypass adapter admission.
Endpoint and peer runners default to the newest recorded version and accept
only recorded ones (`choices=`); their explicit 2.1.291 exercises passed
separately. Mixed-fleet, SDK history, manual compaction and its refusal fixtures
default to the bound binary's own version.
The Mod fixture retains original native frames and effective settings before and after
reload alongside actual denial/allow and permissive-Mod controls.

New endpoint/peer receipts include original version, socket, native, provider
and inbox observations for the independent, read-only checker:

```sh
python3 scripts/check-claude-delivery.py /path/to/result.json
python3 scripts/check-claude-delivery.py /path/to/result.json --self-test
```

It ignores the fixture's summary flags, checks artifact hashes and exact
version/identity/message correlations, and rejects missing cases. Its self-test
damages evidence in memory without changing the receipt files. It starts no
native process and opens no Buddy ledger; hashes bind captured evidence, not
production readiness. Older receipts lacking these captures cannot pass this
checker. Native fixtures and their receipt checkers remain opt-in, separate
from the hermetic tier.

### Isolated mixed-fleet exercise

Run `python3 scripts/qualify-mixed-fleet.py` to build temporary binaries and
launch a Codex coordinator, one Claude worker and one independent Codex worker
through `buddy-adapter`. Each has its own linked worktree and native
configuration; all three use one disposable ledger. The script requires the
pinned native versions above and Python 3. Providers return deterministic local
responses, with no real inference or credentials. Native tools execute fixed
fixture programs; this does not measure a model's ability to coordinate work.

Each Codex call goes by the one route the request offers (D-283): direct
`exec_command` and `apply_patch`, or Code Mode's `exec` (0.178.0 on), one call
per script. A request offering neither or both gets no call. A step asking an
approval is sent by either route, and its request is allowed only in the shape
measured for that route (D-289; `python3 scripts/probe-codex-approval.py`
launches Codex and records both). Each Codex role's `<role>-provider.json`
records what each request offered, its route and what was sent; a run that
reaches its checker seals it, and the checker derives the route again from it.

The exercise queues assignments from the native coordinator, wakes idle
workers, fetches their exact inbox messages and records explicit body delivery.
Workers commit and declare READY, then report back to the idle coordinator.
An intentionally failing shared validation is routed to its worker with the
failed commit ID. The worker repairs it, and the coordinator validates the new
integration commit before advancing the disposable main branch to that exact
commit and publishing the run outcome and landing notices. Claim refusal in
both harness directions includes a whole-patch negative case and permitted
edits. Only exact fixture calls can be approved through the separate operator
descriptor; no persistent permission is granted.

Every attempt retains `result.json`, native/control observations, source and
binary hashes, per-turn tool outputs, coherent ledger snapshots and validation
logs beneath a new `/private/tmp/buddy-mixed-fleet-*` directory. The independent
receipt validator cross-checks native delivery evidence, captured identities,
READY/run rows, Git ancestry and the landing ref:

```sh
python3 scripts/check-mixed-fleet.py --receipt /private/tmp/buddy-mixed-fleet-EXAMPLE/result.json
python3 scripts/check-mixed-fleet.py --self-test
python3 scripts/mixed_fleet_provider.py --self-test
```

These Python qualification checks are separate from the toolchain-and-Git
hermetic tier. The exercise changes no installed configuration, production
ledger or source-checkout Git ref. It does not qualify real providers,
model-directed assignments, resume/compaction or coordinator succession.

### Isolated recovery and coordinator succession

```sh
python3 scripts/qualify-recovery.py
python3 scripts/check-recovery.py /private/tmp/buddy-recovery-EXAMPLE/result.json
python3 scripts/check-recovery.py /private/tmp/buddy-recovery-EXAMPLE/result.json --self-test
```

This opt-in fixture starts a Codex coordinator, independent Claude and Codex
workers, and a Codex successor in separate temporary worktrees. It closes the
coordinator's transport after a completed turn, resumes the exact captured
native identity/incarnation, suppresses an old wake, refuses an old approval
response and explicitly retrieves queued mail. Native conflicting and permitted
patches check the resumed gate; new request-scoped approvals remain usable.

Both workers remain READY while the outgoing coordinator transfers the open
orchestrator/run claims using `release --to`. The handoff names original claim
IDs, READY commits, identity receipts, the integration SHA, a running validation
job's output locations and its successor result-reader. The qualification
fixture owns that local subprocess; it continues across the outgoing adapter's
exit. The successor reads its result, lands the exact validated commit in the
temporary repository and delivers both landing notices. Buddy does not adopt
or supervise the job. Subsequent CLI injections of the old incarnation refuse,
leave the new incarnation's claim open, and cannot resume the stale receipt.

The independent checker reads preserved native receipts, delivery rows,
immutable ledger copies, Git objects and validation output. Its self-test first
requires a passing receipt, then rejects damaged evidence without changing the
original files. Every native attempt retains source/binary hashes, a handoff,
result-reader assignment and cleanup observations, including failed attempts.
No chat, real provider inference, production ledger migration or installation is
involved. The following fixture extends the bounded Codex recovery evidence.
Claude completed-turn and cancellation resume have separate fixtures below;
unfinished Claude and model-directed recovery remain open gates. Successful manual
Codex compaction is covered by the separate compaction fixture below.

### Isolated interrupted Codex recovery

```sh
python3 scripts/qualify-interrupted.py
python3 scripts/check-interrupted.py /private/tmp/buddy-interrupted-EXAMPLE/result.json --self-test
```

Four disposable Codex worktrees exercise exact-turn interruption while approval
is pending, abrupt adapter/native process-group loss during a held provider
request, process-group loss before answering an approval, and a dropped
`turn/completed` notification followed by process loss. The last case uses an
explicit fixture proxy seam; original adapter journals are never edited.

After resume, reconciliation reads the original turn without inference or input
replay. Claims retain their IDs, original bodies stay queued until explicit
native retrieval, old approvals refuse, and fresh exact fixture approvals work.
The dropped-result case checks that its fixture file was written once. This
proves that specific effect only, not general exactly-once tool execution.
The independent checker compares protocol captures, receipts, claim IDs and
immutable ledger copies; its self-test rejects damaged evidence in memory.

All responses come from deterministic loopback fixtures. No real inference,
installation, global hook trust or production ledger changes occur. The following
fixture extends this evidence to lost wake replies and two approval delivery seams.

### Isolated uncertain wake and approval recovery

```sh
python3 scripts/qualify-uncertain.py
python3 scripts/check-uncertain.py /private/tmp/buddy-uncertain-EXAMPLE/result.json --self-test
```

Three disposable Codex worktrees exercise a dropped `turn/start` reply with no
journalled turn ID, a partial approval response forwarded to native stdin, and a
complete approval response whose native resolution/result is withheld. The
fixture then kills only its owned adapter/native process group and resumes with
the original identity and journal. Original journals are never edited.

The lost wake stays unknown without a native history query or guessed turn ID.
The partial response leaves the fixture command unexecuted; the complete response
produces one observed fixture write. Both had already been written to the proxy
pipe, so the adapter's `submitted` receipt cannot establish native acceptance or
tool effects. Reconciliation projects only the exact recorded turn's history.
Old wakes and approval replies do not replay; fresh approval and explicit inbox
retrieval are positive controls. Claims remain open until explicitly released.

The independent checker reads journals, bidirectional wire captures, immutable
ledger snapshots and fixture effects, and checks artifact hashes. Its self-test
damages receipt fields in memory. Separate Go tests stop before a backend call
returns to qualify recovery from an intent-only journal; that crash boundary is
hermetic evidence, not a native crash measurement. See the next fixture for
bounded compaction evidence; unfinished Claude recovery, arbitrary crash offsets/tool effects
and real-provider recovery remain unqualified.

### Isolated compaction and resume

```sh
python3 scripts/qualify-compaction.py
python3 scripts/check-compaction.py /private/tmp/buddy-compaction-EXAMPLE/result.json --self-test
```

One disposable Codex worker, using fixed loopback responses, performs a native
tool approval, manual compaction and a clean adapter restart/resume. A fixture
proxy sends the single `thread/compact/start` request and records both wire
directions; that testing seam is separate from the adapter's control API.
The independent checker matches item observations to native frames and the
durable journal, verifies artifact hashes and reads immutable ledger snapshots.

The fixture preserves the captured identity, claim IDs, READY commit and wait
targets, and keeps the original body queued until an explicit native retrieval.
Old wakes and approval replies do not replay. Fresh approval, a whole-patch
claim denial and a permitted edit demonstrate that controls remain armed after
compaction and resume. Native history reconciliation still names the original
turn; missing history must remain unknown. Claims close only on explicit release.

This qualifies successful manual compaction with a deterministic summary, not
automatic thresholds, interrupted compaction, summary quality, model-directed
recovery, Claude compaction/resume or production installation. The script is
opt-in; it does not run in the toolchain-and-Git hermetic tier.

### Isolated interrupted compaction

```sh
python3 scripts/qualify-interrupted-compaction.py
python3 scripts/check-interrupted-compaction.py /private/tmp/buddy-interrupted-compaction-EXAMPLE/result.json --self-test
```

Three separate disposable Codex fixtures exercise cancellation while the
compaction response is held, an owned process-group crash at that same barrier,
and a crash after the native compaction completes but its item/turn completion
notifications are dropped by the fixture proxy. Each resumes the captured
identity with the original receipt and journal. The independent checker matches
the exact fault to native frames, reads immutable ledger snapshots, verifies
artifact hashes, and checks that the old wake and approval are never replayed.

On pinned Codex 0.160.0, native history reported the cancelled and crashed
compaction turns as `interrupted`, and the dropped-notification case as
`completed`. That history capture is a fixture-only `thread/read`; adapter
`reconcile` did read only the original Buddy wake's recorded turn in that
historical fixture; it is now withdrawn. Neither
observation proves work completion or tool effects. Missing notifications are
not synthesized into the journal, and manual compaction is never retried.

Claims, READY commit/wait targets and queued mail survive all three seams. Each
case requires fresh approval, an actual whole-patch denial with a permitted
edit as its control, explicit retrieval of the old body, explicit claim release
and observed shutdown of every owned native child. These opt-in checks use
fixed loopback responses. They do not qualify automatic thresholds, arbitrary
crash offsets or effects, summary quality, model-directed recovery, Claude
resume/compaction or production installation.

### Isolated Claude manual compaction and resume

```sh
python3 scripts/qualify-claude-compaction.py --claude-version 2.1.291
python3 scripts/check-claude-compaction.py /private/tmp/buddy-claude-compaction-EXAMPLE/result.json --self-test
```

This opt-in fixture was qualified on 2.1.290 and 2.1.291; its version is the
`--claude` executable's own (default `claude` on PATH), and 2.1.290 is retired
(D-079). It uses a disposable linked worktree and fixed
loopback Messages responses, and records original native frames,
journal, history copies and immutable ledger snapshots. Its private proxy
substitutes one explicitly armed `/compact` input while preserving the input
UUID; that seam is fixture code, not a Buddy command or permission granted by
peer text. The queued body remains in Buddy.

The independent checker verifies the boundary and separate local result,
captured-identity resume, the native summary in history and the first resumed
provider request, unchanged claims/READY targets, duplicate-wake and old-approval
suppression, explicit inbox retrieval, fresh approval and actual hook denial
with an allowed-write control. Missing native history refuses. Go regressions
also require incomplete compaction journals to refuse before native launch,
ledger refresh or journal mutation. Native child cleanup is observed explicitly.

This measures successful manual compaction and clean resume, not summary
quality, automatic thresholds, interrupted compaction, uncertain-turn recovery,
real-provider work or production installation. It adds no compaction support
to the separately retained 2.1.289 contract.

### Isolated Claude interrupted manual compaction

```sh
python3 scripts/qualify-claude-interrupted-compaction.py --claude-version 2.1.291
python3 scripts/check-claude-interrupted-compaction.py /private/tmp/buddy-claude-interrupted-compaction-EXAMPLE/result.json --self-test
```

Five disposable cases compare successful manual compaction/resume with
cancellation while the summary response is held, an owned-process crash at that
barrier, a dropped boundary, and a dropped local result. The proxy records the
original native frames before loss; a boundary-only journal is observed before
the lost-result case crashes. No fixture repairs a journal or retries compaction.

The four uncertain cases must refuse resume without a ledger refresh, native
launch or journal mutation, even where native history contains a completed
summary. Native `success` after cancellation remains an unknown outcome. The
successful control checks captured identity, summary preservation, duplicate
wake and old approval suppression, fresh approval, inbox retrieval, and actual
hook denial with an allowed-write control. All cases preserve claims, READY
commit/targets and queued bodies, and observe owned native child cleanup.

The checker reads original wire, journals, history, immutable SQLite captures
and hashes independently of the runner's verdict. `--self-test` rejects damaged
receipts and missing cases. This qualifies bounded refusal and the successful
control on separately measured 2.1.290 and 2.1.291. The version is the
`--claude` executable's own; 2.1.290 is retired (D-079). It does not add unfinished
recovery, compaction control, automatic thresholds, real-provider work or production
installation. Like the other native fixtures, this stays opt-in and outside
the hermetic tier.

### Isolated Claude completed-turn resume

```sh
python3 scripts/qualify-claude-resume.py
python3 scripts/check-claude-resume.py /private/tmp/buddy-claude-resume-EXAMPLE/result.json
python3 scripts/check-claude-resume.py /private/tmp/buddy-claude-resume-EXAMPLE/result.json --self-test
```

This opt-in fixture uses the selected exact Claude contract and a deterministic loopback
Messages provider in disposable state and worktrees. After a completed turn and
clean transport shutdown it resumes the same conversation and captured Buddy
incarnation. A separate empty-state attempt refuses before provider input.
The intact resume preserves conversation history, claim IDs, READY commit/wait
targets and queued mail; old wakes and approval replies are not replayed.
Fresh native approval, explicit body retrieval, a conflicting Write denial and
an allowed Write verify the resumed control and gate. Native results remain
separate from body delivery, acknowledgment, completed work and validation.

The independent checker reads original bidirectional wire captures, journals,
immutable ledger snapshots, provider tool results and artifact hashes. This
qualifies completed-turn local transport recovery only. The following fixture
extends cancellation evidence; unfinished-turn recovery, compaction, arbitrary crash offsets or tool effects,
real-provider/model-directed recovery and production installation remain open.

### Isolated Claude cancellation and unfinished-crash refusal

```sh
python3 scripts/qualify-claude-interrupted.py
# Optional when IPv4 ephemeral ports are occupied by other local work:
python3 scripts/qualify-claude-interrupted.py --ipv6
python3 scripts/check-claude-interrupted.py /private/tmp/buddy-claude-interrupted-EXAMPLE/result.json
python3 scripts/check-claude-interrupted.py /private/tmp/buddy-claude-interrupted-EXAMPLE/result.json --self-test
```

Four disposable fixtures exercise interruption during a held provider response,
interruption while approval is pending, and process-group crashes at each seam.
The qualified 2.1.289, 2.1.290 and 2.1.291 probes emitted `aborted_streaming` and
`aborted_tools` respectively, with exact input UUIDs, an empty queue and subsequent adapter idle.
These remain native error results, never successful work or rollback evidence.

The runner requires cancellation resume to preserve captured identity, claims,
READY and queued mail; old wakes and approval responses must not replay. Fresh
approval, explicit body retrieval and denied/permitted native Writes are controls.
Fresh provider requests must retain the original tool result or cancellation
record in native history. The optional `--ipv6` selects literal `::1`; the default
is `127.0.0.1`. Neither changes host network settings or permits an external bind.
Crashes without terminal evidence must refuse before native launch, ledger
refresh or journal changes. The independent checker reads original wire frames,
journals, immutable ledger snapshots and artifact hashes, and mutates receipt
copies in its self-test. See the latest plan receipt for actual executed results.

These checks use fixed loopback responses with chat absent. They do not qualify
unfinished/uncertain recovery, native history reconciliation, Claude compaction,
arbitrary tool effects, real-provider recovery or production installation.

### Isolated Claude history lookup

```sh
# Use explicit existing installations; no package or native binary is installed.
python3 scripts/qualify-claude-history.py --claude /absolute/path/to/claude-2.1.291 --claude-version 2.1.291 --sdk /absolute/path/to/claude-agent-sdk-0.3.202
python3 scripts/check-claude-history.py /private/tmp/buddy-claude-history-EXAMPLE/result.json --self-test
```

The SDK directory must contain the inspected package's `package.json`, `sdk.mjs`
and `sdk.d.ts`. The runner invokes Node (`--node` may select its executable) and
the lookup helper calls only `getSessionMessages`, for the captured session and
worktree. Native state is disposable. `--ipv6` selects literal IPv6 loopback;
the default is `127.0.0.1`.

`--claude-version` names the exact contract to probe; it defaults to the
`--claude` executable's own version. A mismatched executable refuses before builds, providers or workers.
The runner captures the native version and executable hash before building and
rechecks them before launch. SDK 0.3.202's package, module and declaration hashes
are captured before the exercise and by each lookup. The checker binds those
observations to the declared contract, saved launch, matching built-in Mod
profile and captured identity, and requires one source/build/version pair across
all five cases. A probe option alone does not qualify another version pair.

Five cases compare completed, dropped-result, dropped-acknowledgment,
active-response crash and pending-approval crash evidence. Both default and
`includeSystemMessages` reads are captured, with missing-session and empty-state
controls. The completed journal must admit resume and suppress an old wake;
all four incomplete journals must refuse before native launch, ledger refresh
or journal mutation. Input UUIDs, transcript availability and assistant
`end_turn` never repair an incomplete adapter journal or authorize replay.

The checker reads original wire frames, SDK output, journals, ledger snapshots
and hashes. It keeps input correlation separate from missing history and unknown
terminal status; claims, exact READY and queued mail must survive. These
measurements qualify lookup and conservative refusal, not recovery of unfinished
work. The adapter gains no Node/SDK dependency. The separate 2.1.289 and 2.1.291
history receipts use SDK 0.3.202. History lookup on other native/SDK pairs or after compaction,
arbitrary tool effects, real-provider recovery and production installation remain
unqualified. See the latest work-order receipt for actual versions and results.

## Offline compatibility diagnostic

`buddy diagnose` returns `buddy.diagnostic.v1` JSON without opening the source
ledger through Buddy's migrating store. Run from the worktree being inspected:

```sh
buddy diagnose
buddy diagnose --harness codex
buddy diagnose --harness claude --launch /absolute/worker-launch.json
buddy diagnose --receipt /absolute/saved-adapter-receipt.json
buddy diagnose --receipt /absolute/saved-adapter-receipt.json --evidence /absolute/native-capture.json
buddy diagnose --codex-hooks /absolute/path/to/hooks.json
```

`--codex-hooks` reads one hand-wired Codex `hooks.json` layer (F-31) and lists,
under `codex_hooks`, every `buddy` command its hooks run, by event, with the
`BUDDY_HARNESS` marker each carries. Its `verdict` is `unmarked` when any lacks
`BUDDY_HARNESS=codex` (such a hook is classified as a Claude hook unless the hook
process happens to inherit `CODEX_THREAD_ID`, and a lifecycle verb then changes a
logical session without its captured token), `unrecognized` when a command word
is not a fixed literal, `marked`, or `no_buddy_command_recognized`. A marked
lifecycle verb is listed as refused by design (D-069). Findings also report no
recognized `PreToolUse` buddy gate, a gate matcher outside the shared
`apply_patch` and `Bash` coverage contract, and a buddy command word that is not
an absolute path. The admitted matchers are empty, `.*`, `^(apply_patch|Bash)$`
and `^(Bash|apply_patch)$`; broader regular expressions are not guessed. A
missing gate appears as a `PreToolUse` finding without a verb. A gate whose
command is not the fail-closed line of "Opt-in wiring" (the gate call alone,
only `2>/dev/null`, then `|| { echo <text> >&2; exit 2; }`) is a finding, because Codex lets the call
through when the hook fails, and exit 2 with an empty stderr is a failure too;
so is an `async: true` gate, which cannot block. Only that shape is recognized:
another spelling draws the finding even if it would fail closed. A missing
`timeout` is not one (Codex's PreToolUse default is 600 s). These findings
do not change the marker verdicts: `marked` alone does not mean gate coverage.
Commands are parsed with
the gate's shell parser, parse only; `env NAME=value` prefixes are read, a
wrapper script or `sh -c` is not inspected. Unknown fields in the layer are
allowed (it is Codex's file, not Buddy's schema). It describes the file, not the
configuration Codex loaded, its trust or its enforcement; it does not apply to
`--harness claude`. Its `location` names the layer the path sits in (#102):
`user` (the folder is `${CODEX_HOME:-$HOME/.codex}`, an alias included),
`system` (`/etc/codex`), `project` (any other `.codex/` folder), `unknown` (a
`.codex/` folder with neither `CODEX_HOME` nor `HOME` set to compare it with) or
`other` (not a `hooks.json` Codex reads). A `project` layer also carries `trust`,
a note that Codex loads it only in a trusted project and that a gate there
otherwise fails open (`codex exec --trust`, "Opt-in wiring"); the project's trust
entry is not read. Neither field is a finding or moves the verdict.

`--receipt` accepts the saved `buddy.control.v1` object containing `identity`
and `launch`, not a single lifecycle CLI result. `--launch` uses the existing
adapter launch schema and requires `--harness`. The two inputs are exclusive.
All input paths must be absolute regular files, at most 1 MiB; final symlinks,
FIFOs, unknown JSON fields and trailing JSON documents are refused. Files and
versions are hashed or bounded; settings, peer bodies, secrets and observed
incarnation tokens are never echoed. Inputs are observations, never authority.

The report separates:

- **Ledger:** absent, discovery failed (`discovery_failed`: discovery erred
  for a reason other than "no ledger", never read as absent), unreadable,
  invalid, too large, changing, journal present, migration required, newer than this binary, or current schema. The binary's
  supported schema and the snapshot's version/hash are reported when available.
  `current_schema` describes the version and the small session projection read
  here, not every table's compatibility or runtime readiness.
- **Identity:** only a supplied captured token can match. Absent registrations,
  ended sessions, wrong incarnations and wrong worktrees remain distinct. No
  token is looked up to repair a stale receipt. A match is against the snapshot,
  not evidence that a process or native thread is alive.
- **Harness:** the adapter's implementation capabilities and pinned version
  contract, separate from installed version and live capability observations.
  The diagnostic never executes a native binary, including `--version`.
- **Hooks:** supplied file configuration, historical trust metadata and observed
  enforcement are different fields. Claude's bounded settings can be checked
  offline, but effective policy and Mods remain unknown. Codex's file presence
  and SHA256 do not establish its layered native hook configuration. Launch
  fields asserting `observed` never become diagnostic evidence.

The source ledger is read twice through read-only, nonblocking descriptors
(maximum 64 MiB), with identity/mtime/content and journal checks. Only a private
0600 temporary copy in a 0700 temporary directory is opened by SQLite, using
`mode=ro&immutable=1`; the copy is removed afterward. A nonempty WAL or rollback
journal produces `journal_present`, and an unreadable or special journal file
produces `unreadable`. Nothing checkpoints, locks, migrates or recovers the source
ledger. This conservative observation can report uncertainty while writers are
active; it does not claim an atomic snapshot of a continuously changing ledger.
No ledger, session, claim, inbox row or native configuration is created or
changed. The existing bounded Git discovery locates the shared ledger for linked
worktrees. Ordinary `adapter inspect` still uses store opening and may migrate.

Optional historical evidence has this schema:

```json
{
  "schema": "buddy.compatibility-evidence.v1",
  "harness": "codex",
  "captured_at": "2026-10-05T00:00:00Z",
  "worktree": "/absolute/worktree",
  "config_sha256": "SHA256 of the exact hook_config file bytes at capture time",
  "version": "codex-cli 0.160.0",
  "codex_hooks": {"data": []}
}
```

Replace the example values with an existing capture; `codex_hooks` is the
unwrapped native `hooks/list` result. The empty example proves no gate exists.
For Claude, omit `codex_hooks` and use its exact captured version output, for
example `2.1.312 (Claude Code)` (a version no admission record names, such as
the retired 2.1.289, is judged unsupported). Captures must name the same harness, worktree and
configuration hash and carry an RFC3339 timestamp. The file hash binds only that
file, not every layered or imported hook source. The report labels matching
captures `supplied_snapshot`; it does not authenticate their origin or freshness.
Codex trust is checked against exact gate command/hash, synchronous patch and
shell coverage, and absence of competing enabled hooks or native diagnostics, only
for the pinned captured version. Changed configuration invalidates the capture.
Installed version, present trust and enforcement remain unknown even when a
historical capture matches. No native capture is acquired by this command.

Exit 0 means the report was produced; `readiness` is always `not_established`.
Malformed arguments/inputs or a failed output write exit nonzero. Configuration
or ledger problems are report data, not an implicit install or repair action.
Fresh native version/trust/Mod observation and real denial/allow controls remain
separate qualification work. See the Step 4 receipt in
[CODEX-ORCHESTRATOR-PLAN.md](CODEX-ORCHESTRATOR-PLAN.md).
