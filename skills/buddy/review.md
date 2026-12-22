# Your review, its receipt, and a budgeted text

Read this before you start an item (a full tier's design pass comes before the
code), before you write its receipt, and before you edit a text a repo budgets. SKILL.md keeps the rules you
must obey before then.

Your brief names the review tier, picked by what the change touches, and a
ceiling on review rounds. Run what it owes:

- **chore:** no outside review; the receipt says why (`review: chore (docs)`).
- **lite:** re-read your own diff as a reviewer would, against the brief's
  questions, then ONE second-model pass through the review script on the
  finished diff; fix or answer each finding in the commit.
- **full:** the second model's design pass before the code; on the finished
  diff, a panel of read-only subagents, one lens each (bypass, concurrency,
  the refusal and its positive control, the docs' claims), spawned without
  asking; the second model's code pass; a cross-check by another model in a
  fresh context; then its re-verify of your fixes, up to the ceiling. A panel
  subagent reads, greps and reasons; it does not edit, build, test or run a
  git command that writes. Anything that must mutate (a reproducer, a
  mutation run) gets its own worktree at a commit.

- **The review script is the repo's own** (its CLAUDE.md names it). Run it in
  the FOREGROUND with a long tool timeout, output redirected to a file you
  then read; never background it and never hand-roll the second model's CLI.
  A second-model CLI backgrounded under an agent harness can wedge with no
  output at all, and an empty output file looks the same as a live run. If
  the repo names a flag for reviews of the code your diff touches, pass it.
- **Your foreground review was moved to the background** (Claude Code can move
  a running call, as when a subagent reports back)? Start no second pass: wait
  for its completion notice, then read the out-file as usual. Running the pass
  when no subagent is about to report avoids most moves. None of this lets you
  start one in the background.
- **The MEMORY GATE refused the review?** It is a wait, in the two
  steps its text names. Never one backgrounded call, the admit with the review
  behind it: that form is for every other kind. Split a call that mixes the
  review with other heavy work.
  1. `buddy mem admit codex --wait 900 --hold`, alone, under run_in_background.
     Its notice opens a turn. Exit 0: admitted. Exit 3: not admitted, nothing
     booked: send it once more, and a second exit 3 is for your orchestrator or
     the operator, with its output (some machines can never admit it). Exit 1:
     the slot could not judge it, or you mistyped it; its output says which.
  2. On exit 0, that turn's first call is the review, bare, in the foreground
     with its long timeout.

  `--hold` keeps the place the admit waited in, for 90 s: the review is judged
  there, so nobody still waiting behind it counts against it, and it takes the
  admit's booking over. One place is one pass, of this session, in a call that
  starts nothing else heavy and has no `&`, function, loop, `<(...)` or `xargs`
  (build the prompt file in a call before). The machine can still have
  filled up in between: refused again in that form, send the same two steps
  again, with no sleep. Only where the admit's output says `no place is kept`
  (Linux, a Codex session), make step 1
  `buddy mem admit codex --wait 900 && sleep 90`, so that the admit's own
  booking is gone when the review is judged. Do not squeeze a short `--wait`
  and the review into one foreground call: each call that gives up loses its
  place in line.
- **Stop at the round ceiling.** Fold what the last round raised that you can
  fold narrowly; answer the rest in the commit message and record it open.
  Folding findings makes new defects: on one repo's gate work, every fold
  regressed something, and one change took six re-verify rounds. Past the
  ceiling, ask your orchestrator; only the operator raises it.
- **Every review subagent names its model on the Agent call** (a panel lens,
  a cross-check, a re-verify read, a ruling): the one your operator's
  decisions name for that kind of review; side work names the one they keep
  for side work. The call's `model` takes a family alias (`sonnet`, `opus`,
  `haiku`, `fable`), not a full id. A call with none runs on YOUR model, and
  a receipt cannot tell a chosen model from an inherited one; a hook the
  operator may wire refuses a general-purpose call that names none. The
  receipt's `panel` names it: `panel@<model>`.
- **Never raise or lower the brief's tier on your own.** If the change turns
  out to touch a class that owes more, say so to your orchestrator and wait.
- **A review is never test evidence.** The tests and the mutation check
  (break the fix, watch the test fail) are owed at every tier. A reviewer's
  finding is a defect once a test reproduces it.
- **The receipt is the last line of the commit body** and names every layer
  that ran, each second-model pass with its effort:
  `review: lite (self + <model>@<effort> code)`. A bare model name cannot tell
  a pinned pass from a silent fallback. After each layer, inside the
  parenthesis, what it found:
  `<model>@<effort> code: 3 raised, 2 fixed, 1 answered, 1 reproduced` (any
  of the four, each once; reproduced: a test watched to fail; `0 raised` when
  it found nothing). On a lite or full receipt, counts are owed on every
  panel, cross-check and second-model layer, so keep them as the layer runs;
  a self layer's are optional. A count you did not keep is left out, never
  written 0. Report it in your READY.

## A repo that budgets its prose

Where a repo puts byte ceilings, in a table its own check reads, on what
sessions and reviewers load unasked, a lane never raises a ceiling, as it never
raises its own tier. It consolidates, retires, or names the overage in READY
with the bytes, and the operator decides at landing. A lane that trims a
budgeted text lowers its ceiling in the same commit. Where the always-loaded
copies of the decisions are topical, a new decision amends the line its ruling
belongs to and adds its number; it does not add a line. READY names any
overage, each retirement (`retires: <what, from where, bytes>`) and each clause
map (`amends: <which clause went where>`).
