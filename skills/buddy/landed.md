# After READY: parked again, LANDED, FAIL, ABORTED

Most lanes hand on and end at READY, and never see LANDED; one kept open for a
restack does. Read this when your wait on a run exits, when you commit after parking, when
a park is refused or EXPIRES, or when the harness stops a blocked wait (any
wait, READY or not). SKILL.md keeps the READY call itself.

**Your block was stopped** (Claude Code may stop an idle session's background
tasks when memory runs critically low)? A stop is no verdict: what you waited
for may have happened before the notice reached you.

1. `buddy wait check`. LANDED, MAIL or EXPIRED: handle it as usual. NO WAIT:
   the wait is already closed; read the verdict in the stopped block's output.
2. Only on STILL WAITING, declare the same wait again, on what is still open,
   for the time that line says is left (1m at least), and block on it under
   run_in_background:
   `buddy wait --on <run> --ready <the same commit> --until <left> --block`.
   Repeat its `--note` if it had one, leave `--ready` out if it had none; a
   mail wait is `--for-mail`. The stopped block's output opens with a
   `WAITING on` line that has the commit and the note.

Never re-run the command blind: a new declaration REPLACES the wait, and an
outcome you had not read can go with it.

**The run says its tier passes 50 minutes?** Declare without the block,
`buddy wait --on <run> --ready HEAD --until 12h && buddy msg ...`, and arm
`/loop buddy wait check`: a block keeps no cache warm.

**Parked and committed more?** Declare again (the block exits 4, replaced); if
the run's description already says RUNNING, the new commit rides the next run
(the running tree is pinned). A deliverable that is not code (notes, a report)
has no commit to name: its path and a version word stand in, in the READY
message, and in your note if you wait,
`buddy wait --on <run> --until 12h --note "READY: <path> <version word>"`.
Never fake a commit.

**Refused** because no claim `<run>` exists, or its holder is not the one you
hand on to? Nobody is integrating there: ask. **EXPIRED** while the run is still
open (a hold plus a long tier can outlast 12h): declare the same wait again,
without asking.

**Your LANDED** carries the integrator's outcome.

- PASS naming you as in: your work is on main. Named NEXT, or out? It is not:
  keep the claim and declare on the next run. In, release your claims with the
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
  integrator ended, at its exit if that was confirmed), says nothing about your work going in: ask.

Parked until LANDED, then told no restack needs you: `buddy wait clear`, then
step 3's READY+DONE call (clearing takes your READY row out of `buddy who <run>`;
the message names your commit exactly).
