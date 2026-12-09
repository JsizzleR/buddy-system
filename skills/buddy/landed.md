# After READY: parked again, LANDED, FAIL, ABORTED

Read this when your wait on a run exits, when you commit after parking, or when
a park is refused or EXPIRES. SKILL.md keeps the READY call itself.

**Parked and committed more?** Declare again (the block exits 4, replaced); if
the run's description already says RUNNING, the new commit rides the next run
(the running tree is pinned). A deliverable that is not code (notes, a report)
has no commit to name: its path and a version word stand in,
`buddy wait --on <run> --until 12h --note "READY: <path> <version word>"` when
you park, and in the message. Never fake a commit.

**Refused** because no claim `<run>` exists, or its holder is not the one you
hand on to? Nobody is integrating there: ask. **EXPIRED** while the run is still
open (a hold plus a long tier can outlast 12h): declare the same wait again.

**Your LANDED** carries the integrator's outcome.

- PASS naming you: your work is on main. Release your claims with the
  outcome and say so in ONE Bash call:
  `buddy release <item> --outcome pass --note "reds=<n> <batches>" && buddy msg orc-<project> "<item> DONE: nothing held, no job running"`
  (an item abandoned on the orchestrator's word: `--outcome fail`). That
  message is what lets your pane be closed. Leave the worktree: the
  orchestrator removes it after the close. A lane whose cwd is the worktree it
  removed has lost its working directory, and the harness then fails every
  shell command it runs, its DONE message included.
- FAIL naming you: fix on your branch, commit, declare
  `buddy wait --on <next run> --ready HEAD` (ask which), and say so; not named,
  ask.
- ABORTED: that run landed nothing; its note says what happened and who
  reruns, so declare again on the run it names, or ask.
- A release that came with NO outcome, or a claim ORPHANED (its
  integrator ended), says nothing about your work going in: ask.

A full-tier lane told to hand on at READY after all: `buddy wait clear`, then
the chore-or-lite call (clearing takes your READY row out of `buddy who <run>`;
the message names your commit exactly).
