# Landing by the push: one tier, the hook's

Read this at step 3 of SKILL.md's "Landing several lanes through one run",
once the integrated tree is built and its commit pinned (D-295). It replaces
that step's tier and fast-forward, nothing else.

**When.** All three hold; otherwise land the old way, as step 3 says:

- the repository's `pre-push` hook runs the WHOLE shared tier on the pushed
  commit, blocks on a red, and says so in lines that begin
  `pre-push: hermetic gate GREEN` and `pre-push: BLOCKED`;
- your operator allowed this order here. It pushes before local main moves,
  and its last step runs the main checkout's `scripts/install.sh`, where
  there is one, with no flags: their word must cover the push and that install;
- no push is held. While the operator holds one, a run lands the old way:
  the tier in the integration worktree, `git merge --ff-only`, no push.

**Why.** In the old order the hook tests the same commit a second time: at
least 32 of 36 pushes on one repository, none of which found a fault, about 45
minutes each.

**Run it** as ONE Bash call under run_in_background, output redirected, then
rest on your mail wait:

    sh ~/.claude/skills/buddy-fleet/land-by-push.sh <integration worktree> <commit>

(On macOS put `caffeinate -i` in front, so that the machine does not sleep
inside the tier.) Its first line names its pid: declare that one,
`buddy claim <run> ... --job <pid>` (step 4). It ends when its push ends and
then prints one last line, so it is the run's job, not a wrapper outliving it.

It prints the last CI verdict on main, again at the end if it is not a
success: a red one is yours to look into, and stops nothing. It refuses before
the tier whatever it can already see: a tree not clean at the commit, origin's
or local main not an ancestor of it, a second push URL, a hook that is missing,
skipped or (where the repository tracks it) not the commit's own, a main
checkout dirty where the commit writes.

**A run that changes the directory the hook in use is kept in lands the old
way.** With an absolute `core.hooksPath` git runs the main checkout's copy, so
the old hook would judge the new one. The script refuses it.

## Its last line, and what you do

| Line (exit) | What is true | Do |
|---|---|---|
| `DONE` (0) | origin and local main are the commit, installed | release the run with its outcome (step 3); `ACTION NEEDED` lines go to the operator |
| `REFUSED` (2) | nothing ran | fix what it names; the hook's directory changed: the old way |
| `HOOK RED` (1) | nothing pushed, nothing landed | below, then `red.md` |
| `NO TIER` (1) | the push failed before a verdict (network, a machine's own hook); origin was asked and does not have it | fix that, run it again |
| `TRANSFER UNKNOWN` (3) | no verdict, and origin could not be asked | `git ls-remote origin main` first. Not there: as `NO TIER`. There: as `PUSHED UNTESTED` |
| `TRANSFER FAILED` (3) | green, but origin does not have it, or could not be asked | ask origin first: there, run the command the line gives. Not there: settle why before a retry: a retry pays for the whole tier again. Never `git push --no-verify` to save it: that is the operator's |
| `PUSHED, NOT LANDED` (4) | origin has it, local main does not | the line says why and, where one is safe, gives ONE command for what is left: run it as printed (it checks the branch and the commit itself). Riders are not LANDED yet |
| `PUSHED UNTESTED` (4) | the hook let it through with no verdict | run the tier in the integration worktree now. Green: the command the line gives. Red: the operator, at once |
| `NOT INSTALLED` (5) | pushed and landed | release the run PASS; fix, and run `scripts/install.sh` again. No tier is owed |

No last line is a failed run, not a slow one (D-131). Before you rerun, look
whether its `git push` still runs (it can outlive the script, and push) and
what `git ls-remote origin main` says. Origin already at the commit makes the
script refuse, since a push would test nothing: a GREEN verdict in the push log
(`land-by-push.*/push.log` in the temp directory) leaves only what the old order
does after its tier, the fast-forward and the install; none, `PUSHED UNTESTED`.

## Reading a red

In this order a red costs the whole tier, and a retry another one. So first
read WHAT failed, in the push log the script names, beside the load it prints
at the start and the end.

- **A test's assertion, a compile, a gate:** a fault. `red.md`.
- **Only time limits** (`context deadline exceeded`, `timed out`, `signal:
  killed` at a round number of seconds) under a load many times the CPU count:
  likely the machine. On 2026-12-22 one repository's tier went red four times at
  loads of 100 to 700, on limits alone and never on a fault. Likely is not known: run
  the failed test by itself, on that commit. Red there too: a fault. Green:
  name the limit and both loads in the run's note, tell the riders it was no
  lane's, find what loads the machine, and rerun once the load is down.
- **`the memory gate refused the tier`:** no test ran. Rerun later.

Never skip the hook, narrow its tier or loop the script until it passes.
