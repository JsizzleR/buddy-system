# Merge time: what a claim is for once every lane has its own worktree

Status: a design note, 2026-11-30, for issue #167 (with #149's numbers). Revised
2026-12-01 for #177, checked point by point against a Fable 5.2 read (the last section
answers each point). **Ruled by the operator on 2026-12-01** (in orc-16's pane, recorded
on #174): items 3 (no CPU slot) and 5 (`git replay` and `git history` ruled out for
landing; D-122's cherry-pick and commit stand), as recommended. **Items 1, 2, 4 and 6 and
question A were ruled the same day** (17:27Z, in orc-18's pane): D-257 records every
ruling. The sections below read as written before that, "open" included.

**Where the facts come from.** Each figure says what it was measured over and how to
re-run it.
- *#149*: four weeks of this machine's Claude Code transcripts ("four weeks from 11-09",
  in #149's words; its weekly table starts at the week of 11-02).
- *Scratch*: run by this note's first lane on 2026-11-30 with the installed git (2.54.0,
  Apple Git-157). The repositories were under the session's scratchpad: a three-file
  repository built for the purpose, and a `git clone --no-hardlinks` of this checkout
  (751 files, 432 commits). Nothing ran in this repository. The revision ran nothing in
  scratch; it read `git replay -h` (2.54.0).
- *The record*: `docs/decisions.md`, `git log`, the fleet skill, and
  `sh scripts/model-report.sh` (read-only, counts only) over this repository's ledger
  as of 2026-11-30.
- *Docs*: git's man pages (2.54.0, local) and git-scm.com (2.56.0); Claude Code's and
  Codex's docs, read on 2026-11-30, and Claude Code's Remote Control page re-read on
  2026-12-01. None of them measured.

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

## 1. A merge-time check before the tier

**What `git merge-tree --write-tree` does** (man page; scratch confirms each point):
- It does a three-way merge of two commits, or of two trees with `--merge-base`, and
  writes the resulting tree to the object store. It never reads or writes the working
  tree or the index.
- It exits 0 when clean and 1 on conflict. The first line of output is the result
  tree; then the conflicted paths (`--name-only`), then messages unless
  `--no-messages`. A conflicted result tree "may have embedded conflict markers" (man
  page).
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
| The clone: the five commits under 09edd37, replayed as one range onto the tree ten commits back | rc 1, 7 paths: CLAUDE.md, docs/MANUAL.md, docs/USAGE.md, docs/decisions.md, docs/review-charter.md, internal/cli/cli.go, internal/cli/memread_other.go |
| Time per call on the clone | 0.02-0.05 s (8 calls, `/usr/bin/time -p`) |

To re-run: build the three-file repository with branches as the table says. In a clone,
run `git merge-tree --write-tree --name-only --no-messages --merge-base=<base> <P> <tip>`.

The fourth row matters for the recipe at this note's base, which applies a lane commit
by commit (`cherry-pick -n <base>..<tip>`, fleet skill "Landing" step 3): a three-way
check of the range can say "applies" for a lane whose landing then stops on a conflict.
A check has to run the integrator's own operation, or say which one it ran. #175's
change, riding the same run r1201b (6cfff16, not on main at this revision's base),
squashes each lane into one commit before the pick, which is the same three-way merge
as row 1, so row 4's divergence goes away; it also runs `git merge-tree --write-tree
--name-only --merge-base=<base> HEAD~ <tip>` after each landed commit, which prints the
lane's conflicted paths.

The fifth row shows the shared registers conflicting in one case of diverged trees. It is
one range of five successive commits replayed onto an older tree, not two lanes, so it
says nothing about how often two lanes conflict; and 2 of its 7 paths are code. What the
record does show for lanes: the fleet skill names an Edit at `docs/decisions.md`'s EOF as
the integrator's at landing, and 1b0e87f names two lanes' text on one CLAUDE.md index
line. The repository's record shows no charter conflict, but the coordinators' handoff
notes (outside the repository) do: "Charter and CLAUDE.md index conflicts: keep both
lanes' D-numbers" (2026-11-18), and one run (2026-11-17) expected conflicts in a charter
GIVEN's stub, `docs/USAGE.md`, `internal/store/store.go` between two full-tier lanes,
the core skill and two check scripts.

**What the record says has cost a run at integration.** It is not textual conflicts:
- *Budget sums.* `check-prose-budget` went red on the integrated tree of runs i78, i88,
  i90 and i92, each time because lanes that fitted alone did not fit together (commits
  2689e07, c569ce0, f98cafc, 1b0e87f, 2026-11-10 and 11-11). Those commits record the
  reds, not whether the picks conflicted; 1b0e87f's two lanes met on one index line.
- *A race widened.* A lane green on its branch went red squashed, under `-race`, on a
  race older than the lane that its change widened (D-122's record of the fleet skill's
  L324-326).
- *Load.* See section 2.
- *Conflicts.* No conflicted cherry-pick is counted in the repository's record. The
  integrator resolves one in the integration worktree; the coordinators' handoff notes
  name conflicts met or expected (13 of 15 mention them; "docs/decisions.md EOF
  conflicts on every squash", 2026-11-18), but none counts them or their cost. So how
  many conflicts happened, and what they cost, is not measured. One hazard of that
  hand resolution is measured and filed: the conflict procedure can drop commits (#175).

So `merge-tree` catches a class the record does not show costing a run, can call a
landing clean that then stops (row 4), and on a conflict writes a tree whose files may
hold conflict markers. What would have caught the four recorded budget reds before the
tier is `check-prose-budget` on the integrated tree; `check-index` and `check-charter`
belong beside it on the same tree, since a hand resolution can drop an index number or a
GIVEN's D-number, though no recorded red came from either.

**Where such a check would sit.** At READY the lane does not know the pinned tree: other
lanes are still arriving, and the order is the integrator's. Lanes already run all three
checks on their own tree before READY (run r1201b's common brief asks it). The
integrator knows the combined tree once it has squashed. So the step is: in the
integration worktree, after every pick, its hand resolutions and any commit of the
integrator's own, and before the tier, run `check-prose-budget`, `check-index` and
`check-charter`. A red is fixed (a trim, or the operator's word on a ceiling) before the
tier starts, not after it. Integrators already do this by habit (their handoff notes
say "After the squash run check-charter, check-index, check-prose-budget"); the fleet
skill does not say it.

#176, riding the same run (286b8b3, not on main at this revision's base), makes
`check.sh` run these three checks first, before gofmt and any `go`. Once it lands, a
tier on a tree with a docs red goes red in its first seconds, not, as on CI's run of
43c99f1, 14 minutes into a 23-minute job (#176's commit). What the recipe step then
still buys: the red is found before the tree is pinned and the run re-claimed, and
before the tier's 8 GB `tier` admission is waited for.

Its cost: seconds when admitted. With the memory slot on, the three are heavy `check`
starts, 3 GB by the cost table while they run (in one call, run one after another, they
book the larger part once: `seq` in `internal/cli/memclassify.go`), capped by D-239's fit
on a smaller machine (D-238's Recorded open: a check script that runs no Go still books
3 GB), so the step can queue behind lanes' tests on a loaded machine.

This needs no buddy code. It changes nothing a claim does. The claims and the gate stay
where the 93 refusals show them working, and the step only moves a discovery the tier
makes to before the pin.

## 2. Slots beyond memory, by the record

| Resource | Is a slot today | What the record shows it cost |
| --- | --- | --- |
| The shared test tier | yes: `.buddy/slot/<run>` and `.buddy/slot/main`, held from forming to landing (D-049, D-062, D-161) | D-049: a ~65-minute hermetic tier; five sessions finishing inside half an hour paid five tiers; one batched tier estimated at ~50 minutes against ~300 serial (arithmetic, not measured). D-062: about fifty minutes of unread mail, from what the recipe left unsaid |
| Memory | yes, opt-in (D-238, D-239, D-241) | D-238: two hard freezes in 30 minutes on 2026-11-17 (swap exhaustion; 12 lane resumes 3 s apart). #149: 194 heavy starts refused since 11-17 |
| CPU | no (ruled 2026-12-01) | Three tiers red under load, each fixed in the test, none by a slot: 37d7481 (load average 12-14) replaced a 200 ms deadline with a cancel and recorded "REFUTED: a longer deadline"; db2b504 (load 17, a docs-only integration) moved a helper's read to the first byte; 1f4fc58 (run-i96's full tier, load 16, a positive control at 7.31 s against a 5 s context) gave positive steps a two-minute bound. 66498c7 then reproduced the class under induced load (12 busy loops, load 26-55): 4 of 51 harness runs and 3 of 11 adapter runs red on the base. All between 2026-10-26 and 11-12. The record does not count tiers re-run for this reason |
| A plan's usage window | no | Nothing in decisions.md, the git log, the fleet skill or the report scripts names a usage limit costing a run. The one trace is 351e7cc: a turn that ends without a request ("a usage limit, a refused org, an API error") leaves a `<synthetic>` all-zero record, which the transcript reader now skips. So a count of those records is an upper bound on usage-limit stops, not a count of them |
| Browser, gh stack | yes, capacity 1 (D-108, D-134) | not counted here |

Outcomes as recorded on the ledger (`sh scripts/model-report.sh`; 364 item claims,
created 2026-11-03..11-30): 175 released with an outcome, 75 of them carrying a
`reds=<n>` count. The mean reds per item in every row with a count is at most 0.09
(code/lite: 0.09 over 34; code/full: 0.08 over 12). A red is rare where it is
counted, and 100 of the 175 outcomes carry no count.

Read against the record: the test tier and memory have each cost runs, and each is a
slot already. CPU cost re-runs, and each was fixed in the test that went red; a CPU slot
would serialize work those fixes now let overlap (ruled: no slot). One CPU risk no test
fix covers: at this note's base `scripts/check.sh` runs `go test ./... -count=1` and `go
test -race ./... -count=1` with no `-timeout`, so a package slowed past go's 10-minute
default reds the tier whatever its tests' deadlines; D-239 records "no CPU dimension".
#176 (same run) gives the race legs `-timeout 30m`; the plain leg keeps go's default.

No run is recorded as lost to a usage window. A usage window is per account, and
nothing in this repo reads it. Whether Claude Code exposes a local reading a slot could
judge was not checked: the Claude Code pages read for this note (worktrees, agent
teams, Remote Control) are not the ones that would say; its status-line input is the
first page to read (an unverified lead).

## 3. `git replay` and `git history` for an integrator

Ruled out for landing on 2026-12-01. The facts behind the ruling:

**`git replay`** (man page 2.54.0; git-scm.com 2.56.0; scratch):
- It replays a range onto a new base, needs no worktree, and works in a bare
  repository. Its own usage line in 2.54.0 opens "(EXPERIMENTAL!)".
- Since 2.53 it updates refs itself in one atomic transaction by default
  (`--ref-action=update`, or `print` to emit `update-ref` commands). `--advance
  <branch>` moves that branch.
- *Measured in scratch:* a clean `--advance int <base>..<tip>` exited 0 and moved
  `int`. A conflicting one exited 1 and left its branch where it was. Its usage
  (`git replay -h`, 2.54.0) offers no `--continue` or `--abort`: a conflict has no
  resolution step. A run whose registers conflicted at landing (as the fleet skill
  expects of decisions.md's EOF) could not land by replay alone.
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
- It lands nothing, so it is not an integrator's tool.

**What would run the commit gate instead.** D-122's reason is that git runs no
pre-commit on a plain cherry-pick, so the claim gate would never see the landed commit.
`git replay` is the same case: no pre-commit (measured above). The candidates:
- *Keep D-122:* `cherry-pick -n` and `commit`, and the gate runs. This is what is
  done now, and what the ruling keeps.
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

## 4. Sessions outside this machine's ledger

The first version put "cloud and Remote Control" together as outside the ledger. By
Claude Code's Remote Control page (re-read 2026-12-01), "Remote Control sessions run
directly on your machine and interact with your local filesystem". So a Remote Control
session on THIS machine, working in a checkout buddy is wired into, runs this machine's
hooks and is an ordinary ledger session (an inference: the page does not name hooks, and
no launch measured it). What is outside is a cloud session, or a session on another
machine. Multi-machine claims are out of scope (CLAUDE.md, "Out of scope"). SendMessage
reaches a cloud session through Anthropic's servers only while the sender is connected to
Remote Control, and a cloud session cannot answer by SendMessage.

A rule that keeps the boundary where it is: outside work enters as a branch that the
integrator, or a local lane, adopts under a LOCAL claim and lands by the recipe's step 3,
through the commit gate. Never a claim, a park or a release on a remote session's word
(invariants 4 to 6). Its cost: the branch's overlap with a path a local lane holds is
found only when it is adopted or landed, not when the remote session edits.

## For the operator to rule on

Ruled 2026-12-01, as recommended: **3.** No CPU slot. **5.** `git replay` and `git
history` ruled out for landing; D-122's cherry-pick and commit stand.

Open, revised:
1. **A pre-tier document check, as an integrator recipe step and not a verb.** In the
   integration worktree, after every pick, its resolutions and any commit of the
   integrator's own, run `check-prose-budget`, `check-index` and `check-charter`, and
   fix a red before the tier. It would have caught the four recorded budget reds (i78,
   i88, i90, i92); it costs seconds, plus a `check` booking (3 GB by the table) while it
   runs. Integrators already do it by habit, and once #176 lands the tier itself finds a
   docs red in its first seconds, so the step's remaining gain is finding it before the
   pin and before the tier's admission. Recommended: yes, as one fleet-skill line
   recording what integrators do. Revised: no pre-squash `merge-tree` forecast. It has
   cost no recorded run, at this note's base it can call a landing clean that then stops
   (row 4), and its conflicted tree may hold markers the checks would read. #175's
   check after each landed commit is a different thing and is not affected.
2. **The shared registers** (`docs/decisions.md` EOF, CLAUDE.md's index lines).
   Recommended: no `merge=union` (it would interleave two entries silently and change
   every merge of that file). Revised: with no merge-tree step, the question is what the
   integrator may resolve by hand at the picks. Recommended: by location, not by path.
   Two entries meeting at `docs/decisions.md`'s EOF (keep both, in D-number order) and
   two D-numbers meeting on one CLAUDE.md index line or one charter GIVEN's line (keep
   both, as the handoff notes already say) are the integrator's. A conflict anywhere
   else, an invariant, a rule line, a GIVEN's text or any code, goes back to the lanes
   to restack: text a lane's review saw is text the integrator does not rewrite. Two
   lanes each adding a clause to one invariant is the case this keeps out of a hand
   merge (D-238 added one to invariant 10). Its cost: a restack round trip for such a
   conflict, which can be large (the 2026-11-17 run expected two full-tier lanes to
   conflict in `internal/store/store.go`; under this rule one of them restacks and its
   tier reruns), at a frequency nobody has counted (question A).
4. **No usage-window slot.** Revised: no slot, rather than "count first". A usage window
   is per account and nothing in this repo reads it, so a slot would have nothing to
   judge unless Claude Code exposes a local reading (an inference: section 2 names the
   pages read and the one to read first), and no run is recorded as lost to one. A
   per-session count of `<synthetic>` records by #165's instrument stays available if
   the operator wants the number; it is an upper bound, since the same record follows a
   refused org or an API error (351e7cc).
6. **Sessions outside the ledger.** Split, revised: a Remote Control session on this
   machine is a ledger session like any other; a cloud or other-machine session stays
   outside, and its work enters as a branch adopted under a local claim (section 4).
   Recommended: do not move the boundary; adopt section 4's rule in the fleet skill.
   Deciding whether a Remote Control session's hooks run as an ordinary session's needs
   one launch, the operator's to authorise.

Questions the read found missing:
- A. **Count conflicts.** Item 1's merge-tree and item 2's restack both turn on a number
  nobody records. The first data exist: the coordinators' handoff notes (conflicts met
  and expected, per run) and, once #175 lands, its step-3 `merge-tree --name-only`
  output after each landed commit. Recommended: the integrator's run outcome note names
  each conflicted pick, its paths and how it was resolved (a recipe line, no code); a
  few runs of that decide whether a merge-tree forecast ever earns its place.

Every fleet-skill line recommended here (items 1, 2 and 6, question A) is roughly 100 to
300 B (an estimate). The fleet skill has 2,421 B of headroom at this note's base
(42,635 of 45,056), 1,523 B if #175's change lands (43,533 B); its ceiling is the
operator's to raise.
- B. **The conflict procedure can drop commits** (measured by the read's scratch
  repository): filed as #175, in run r1201b.
- C. **Fail fast and a `-timeout` in `check.sh`**: filed as #176, in run r1201b; its
  change bears on item 1 (section 1).

## Answers to the second read (Fable 5.2, 2026-12-01)

Each point of the read, and what this revision did with it. "Fixed" names the section
that now says it; "answered" gives the evidence.
- Item 1, run the checks in the integration worktree, not on a merge-tree tree with
  markers: fixed (1, item 1).
- Item 1, drop merge-tree until conflicts are counted: fixed (item 1, question A).
- Item 1, "Every merge was clean" unsupported: fixed (1: the commits record the reds,
  not the picks; 1b0e87f's lanes met on one index line).
- Item 1, "would have caught the recorded reds": fixed (1: the four budget reds only;
  no red came from check-index or check-charter).
- Item 1, the 3 GB booking per check: fixed (1, item 1).
- Item 2, "most paths that conflict between two lanes are shared registers"
  unsupported: fixed (1: row 5 is one range onto an older tree, 2 of 7 paths code;
  the charter's conflicts, two D-numbers on one GIVEN line, are in the coordinators'
  handoff notes, not the repository's record).
- Item 2, skip by conflict location, not by path: fixed (item 2).
- Item 2, invariant text hand-merged unreviewed: fixed (item 2 sends it back).
- Item 3, "each fixed in a test deadline" inexact: fixed (2's CPU row names each fix).
- Item 3, no `-timeout` in check.sh: fixed (2; #176).
- Item 4, `<synthetic>` is not a usage-limit marker alone: fixed (2's table, item 4).
- Item 4, per account, nothing local to judge: fixed (2, item 4).
- Item 5, claims checked hold: no change needed.
- Item 5, replay offers no conflict resolution: fixed (3, from `git replay -h`).
- Item 6, "Remote Control sessions are outside" half wrong: fixed (4, from a re-read).
- Item 6, outside work as an adopted branch: fixed (4, item 6).
- Not put: #175 and #176 (questions B and C); count conflicts (question A).
