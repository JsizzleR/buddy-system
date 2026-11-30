# Merge time: what a claim is for once every lane has its own worktree

Status: a design note, 2026-11-30, for issue #167 (with #149's numbers). Nothing is
built and nothing here is a decision; it ends in a list for the operator to rule on.

**Where the facts come from.** Each figure says what it was measured over and how to
re-run it.
- *#149*: four weeks of this machine's Claude Code transcripts, from 2026-11-09.
- *Scratch*: run by this note's lane on 2026-11-30 with the installed git (2.54.0, Apple
  Git-157). The repositories were under the session's scratchpad: a three-file
  repository built for the purpose, and a `git clone --no-hardlinks` of this checkout
  (751 files, 432 commits). Nothing ran in this repository.
- *The record*: `docs/decisions.md`, `git log`, the fleet skill, and
  `sh scripts/model-report.sh` (read-only, counts only) over this repository's ledger
  as of 2026-11-30.
- *Docs*: git's man pages (2.54.0, local) and git-scm.com (2.56.0); Claude Code's and
  Codex's docs. All read on 2026-11-30 and marked so. None of them measured.

## The question behind the three

Measured (#149, four weeks): 1,988 claims, 93 refused at declaration, 1 edit refused by
the gate for a claim, 194 heavy starts refused by the memory gate (since 11-17), 0
pauses. Both harnesses now isolate by worktree, though not everywhere (read from docs
on 2026-11-30):
- Claude Code moves a session dispatched in the background (`claude --bg`, agent
  view) into `.claude/worktrees/` before it edits. A session sent to the background
  with `/background` stays where it was, and `worktree.bgIsolation: "none"` turns the
  move off.
- The Codex desktop app creates worktrees in `$CODEX_HOME/worktrees`. The page does
  not say the CLI does.
- Neither reserves anything. Claude Code's agent-teams page: "Two teammates editing the
  same file leads to overwrites."

So a conflict between two lanes now surfaces when their work is put together, not when
the second edit is made. A claim still does its work before that: 93 refusals at
declaration are 93 times a lane was steered off a path before it wrote anything. The one
gate refusal says the gate is now the backstop, not the place a conflict is found.

## 1. A merge-time check at READY

**What `git merge-tree --write-tree` does** (man page; scratch confirms each point):
- It does a three-way merge of two commits, or of two trees with `--merge-base`, and
  writes the resulting tree to the object store. It never reads or writes the working
  tree or the index.
- It exits 0 when clean and 1 on conflict. The first line of output is the result
  tree; then the conflicted paths (`--name-only`), then messages unless
  `--no-messages`.
- `--merge-base` takes a single base. It merges two heads, not a range.

A lane's range `<base>..<tip>` onto the run's pinned tree `P` is therefore
`git merge-tree --write-tree --merge-base=<base> P <tip>`: one three-way merge of the
whole range.

**Measured in scratch:**

| Case | Result |
| --- | --- |
| Lane edits a line no other lane touched | rc 0. The tree is byte-identical to `cherry-pick -n <base>..<tip>` then `write-tree` (same tree OID) |
| Two lanes each append an entry at EOF of one file (the `docs/decisions.md` pattern) | rc 1, the file listed as conflicted |
| The same, with `dec.md merge=union` in `.gitattributes` | rc 0 |
| A range whose first commit changes line b and second commit restores it, onto a tree that changed b | merge-tree rc 0 (clean); `cherry-pick -n <base>..<tip>` rc 1, `UU` on the file |
| The clone: the five commits under 09edd37 onto the tree ten commits back | rc 1, 7 paths: CLAUDE.md, docs/MANUAL.md, docs/USAGE.md, docs/decisions.md, docs/review-charter.md, internal/cli/cli.go, internal/cli/memread_other.go |
| Time per call on the clone | 0.02-0.05 s (8 calls, `/usr/bin/time -p`) |

To re-run: build the three-file repository with branches as the table says. In a clone,
run `git merge-tree --write-tree --name-only --no-messages --merge-base=<base> <P> <tip>`.

The fourth row matters. The landing recipe applies a lane commit by commit
(`cherry-pick -n <base>..<tip>`, fleet skill "Landing" step 3). A three-way check of
the range can say "applies" for a lane whose landing then stops on a conflict. A check
has to run the integrator's own operation, or say which one it ran.

The fifth row is the cost. Most paths that conflict between two lanes here are shared
registers that every lane edits in the same places: `docs/decisions.md`'s EOF,
CLAUDE.md's index line, the charter. The integrator resolves them by hand today. The
fleet skill names the decisions.md EOF as an Edit made at landing. A check that calls
these conflicts would fire on almost every run with two lanes that record a decision.

**What the record says has cost a run at integration.** It is not textual conflicts:
- *Budget sums.* `check-prose-budget` went red on the integrated tree of runs i78, i88,
  i90 and i92, each time because lanes that fitted alone did not fit together (commits
  2689e07, c569ce0, f98cafc, 1b0e87f, 2026-11-10 and 11-11). Every merge was clean.
- *A race widened.* A lane green on its branch went red squashed, under `-race`, on a
  race older than the lane that its change widened (D-122's record of the fleet skill's
  L324-326).
- *Load.* See section 2.
- *Conflicts.* No conflicted cherry-pick is counted anywhere in the record. The
  integrator resolves one in the integration worktree, and nothing writes it down. So
  how many conflicts happened, and what they cost, is not measured.

So `merge-tree` at READY catches the class the record does not show costing a run, and
misses the class that did. What would have caught the recorded reds before the tier is
the whole-tree document checks on the merged tree: `check-prose-budget`, `check-index`,
`check-charter`. They take seconds against the tier's hour.

**Where such a check would sit.** At READY the lane does not know the pinned tree:
other lanes are still arriving, and the order is the integrator's. The integrator
knows both once it squashes. A recipe step before the tier, with no new verb:
1. For each READY lane in landing order, run `merge-tree` onto the accumulating tree.
   A conflict on a path that is not a shared register goes back to the lane, naming the
   path, before any squash.
2. On the tree with every lane in, run the three document checks.

This needs no buddy code. It also changes nothing a claim does. The claims and the
gate stay where the 93 refusals show them working, and the check only moves a
discovery the tier makes today to before the tier.

## 2. Slots beyond memory, by the record

| Resource | Is a slot today | What the record shows it cost |
| --- | --- | --- |
| The shared test tier | yes: `.buddy/slot/<run>` and `.buddy/slot/main`, held from forming to landing (D-049, D-062, D-161) | D-049: a ~65-minute hermetic tier; five sessions finishing inside half an hour paid five tiers; one batched tier estimated at ~50 minutes against ~300 serial (arithmetic, not measured). D-062: about fifty minutes of unread mail, from what the recipe left unsaid |
| Memory | yes, opt-in (D-238, D-239, D-241) | D-238: two hard freezes in 30 minutes on 2026-11-17 (swap exhaustion; 12 lane resumes 3 s apart). #149: 194 heavy starts refused since 11-17 |
| CPU | no | Three tiers red under load, each fixed in the test's timing, none by a slot. 37d7481: the hermetic tier at load average 12-14. db2b504: load 17, on a docs-only integration. 1f4fc58: run-i96's full tier at load 16, a positive control at 7.31 s against a 5 s context. 66498c7 then reproduced the class under induced load (12 busy loops, load 26-55): 4 of 51 harness runs and 3 of 11 adapter runs red on the base. All between 2026-10-26 and 11-12. The record does not count tiers re-run for this reason |
| A plan's usage window | no | Nothing in decisions.md, the git log, the fleet skill or the report scripts names a usage limit costing a run. The one trace is 351e7cc: a turn ended by a usage limit leaves a `<synthetic>` all-zero record, which the transcript reader now skips. How many lanes stopped on one is not measured |
| Browser, gh stack | yes, capacity 1 (D-108, D-134) | not counted here |

Outcomes as recorded on the ledger (`sh scripts/model-report.sh`; 364 item claims,
created 2026-11-03..11-30): 175 released with an outcome, 75 of them carrying a
`reds=<n>` count. The mean reds per item in every row with a count is at most 0.09
(code/lite: 0.09 over 34; code/full: 0.08 over 12). A red is rare where it is
counted, and 100 of the 175 outcomes carry no count.

Read against the record: the test tier and memory have each cost runs, and each is a
slot already. CPU cost re-runs, and every one was fixed where it was found, in a
deadline. A CPU slot would serialize work that the timing fixes now let overlap. No
run is recorded as lost to a usage window. Counting `<synthetic>` records per session,
counts only, is the measurement that would say whether one has been.

## 3. `git replay` and `git history` for an integrator

**`git replay`** (man page 2.54.0; git-scm.com 2.56.0; scratch):
- It replays a range onto a new base, needs no worktree, and works in a bare
  repository. Its own usage line in 2.54.0 opens "(EXPERIMENTAL!)".
- Since 2.53 it updates refs itself in one atomic transaction by default
  (`--ref-action=update`, or `print` to emit `update-ref` commands). `--advance
  <branch>` moves that branch.
- *Measured in scratch:* a clean `--advance int <base>..<tip>` exited 0 and moved
  `int`. A conflicting one exited 1 and left its branch where it was.
- *Hooks, measured in scratch* with every relevant hook installed and logging
  (pre-commit, commit-msg, post-commit, post-rewrite, pre-rebase, pre-merge-commit,
  pre-applypatch, post-checkout, reference-transaction):
  - a replay ran only `reference-transaction` (preparing, prepared, committed);
  - a `reference-transaction` hook that failed aborted the replay: exit 128, "update
    aborted by the reference-transaction hook";
  - control: `cherry-pick -n` then `commit` in the same repository ran pre-commit,
    commit-msg, post-commit and post-checkout once each.
- It keeps each lane commit as a commit with the lane's own message. The recipe makes
  one commit per lane from its message file. With lanes that commit once, those come
  out alike.

**`git history`** (2.54.0's `-h`; release notes 2.54-2.56):
- It rewrites commits already in history: `reword` and `split` in 2.54.0, `fixup` in
  2.55, `drop` in 2.56. "Does not execute any githooks(5)" (man page).
- It refuses histories with merges and any operation that could conflict.
- It lands nothing, so it is not an integrator's tool. Ruled out.

**What would run the commit gate instead.** D-122's reason is that git runs no
pre-commit on a plain cherry-pick, so the claim gate would never see the landed commit.
`git replay` is the same case: no pre-commit (measured above). The candidates:
- *Keep D-122:* `cherry-pick -n` and `commit`, and the gate runs. This is what is
  done now.
- *`reference-transaction` as the seat.* It is the one hook a replay runs, and it can
  refuse. But it sees ref updates, not staged paths. It would have to diff old..new
  itself, and it fires on every ref update in every worktree: each commit, branch,
  fetch and checkout. It would be a new installed hook, and hook wiring is the
  operator's. The commit gate warns by default (D-012), so a new seat would mostly
  carry a warning.
- *`buddy commit-gate` over each replayed commit's paths.* `commit-gate` reads only
  the index (`git diff --cached`, `commitgate.go`), so this needs a new input, which is
  code. Its header records a pre-push variant as cut, because a range compared with
  CURRENT claims asks a different question. At landing the claims are current: the
  riders are parked and the integrator holds the run. So the cut's reason applies
  less there, but it has not been re-ruled.

Not having to use a worktree is replay's draw. That matters under Claude Code's
sandbox, where worktree add and cherry-pick in an integration worktree need the
sandbox off (D-188). But the advantage does not survive the next step. The shared
tier runs on exactly the pinned tree, and a test tier needs that tree checked out. A
replay would save the squash's worktree and not the tier's. Whether a replay's ref
writes succeed under that sandbox was not measured.

## The operator's question, not a lane's

Sessions in the cloud, or reached over Remote Control, are outside a ledger that lives
in one machine's git directory. Multi-machine claims are out of scope today (CLAUDE.md,
"Out of scope"). By Claude Code's docs (read on 2026-11-30), SendMessage reaches such
sessions only through Remote Control, and a cloud session cannot answer by message.
Whether that boundary should move is for the operator. **Unanswered here.**

## For the operator to rule on

1. **A pre-tier merge check, as an integrator recipe step and not a verb.** For each
   READY in landing order, `merge-tree` onto the accumulating tree, plus
   `check-prose-budget`, `check-index` and `check-charter` on the merged tree.
   Recommended: yes for the document checks, which would have caught the recorded
   reds. `merge-tree` itself only as an early notice, since it has cost no recorded run.
2. **The shared registers** (`docs/decisions.md` EOF, CLAUDE.md's index, the
   charter). Either accept that a merge check flags them every run, or give
   `docs/decisions.md` `merge=union`. Union was clean in scratch for two EOF appends.
   It would also interleave two entries silently and change every merge of that file
   in the repository. Recommended: accept, and have the check skip those three paths
   by name.
3. **No CPU slot.** The record's three load reds were each fixed in a test deadline.
   Recommended: no slot.
4. **No usage-window slot until it is counted.** Have #165's instrument count
   `<synthetic>` records per session. Recommended: count first.
5. **`git replay` and `git history` ruled out for landing.** D-122's cherry-pick and
   commit stand. A replay runs only `reference-transaction`, and the tier still needs
   a worktree. Recommended: confirm.
6. **Cloud and Remote Control sessions outside the ledger**: the operator's question,
   unanswered above.
