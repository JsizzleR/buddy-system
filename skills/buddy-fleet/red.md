# When a run goes red, and lanes on a run's tree

Part of the `buddy-fleet` skill, moved out of its SKILL.md to be read before
anyone repairs or reruns when a tier goes red, its declared job reads GONE or
CANNOT SAY, or a rider leaves its run, and before you brief a lane branched
from a run's tree (D-171). A step number is SKILL.md's, under Landing several
lanes through one run.

## A red that is one lane's

Keep the run's claim, re-claimed "RED, ejecting <item>, one more tier", run
again, then release with the outcome; or release it now with the
outcome fail and the attribution in the note (riders: A rider ejected, below).

A lane kept open for a restack fixes, re-declares, and rides the next run. Any
other ended at READY, full tier too (D-297). Reopen its item in its worktree,
once the lanes `BASED ON` the run are dealt with (below), by
`buddy release <item> --to <its new holder>`, which also withdraws the rider:

- **A fresh `<item>_2` lane** (the default). Its brief is the item's own, the
  READY message and each file that names, and the failing check with its
  output. A full item's message carries its reviews: the fix keeps their
  settled points, or says which it reopens. Review rounds already spent count.
- **Or the lane resumed** by its session id (the line in `resume.md`, step 4),
  if it was under its handoff size and the fix turns on what only its context
  holds. It costs one cold re-write of its whole prompt.

Reopened the same way: a parked item whose scope a later ruling changes, and an
ended lane whose base moved (an item ejected from its run's tree, a fold in the
lane it was built on), before you restack it. An `<item>_2` with a lane built
on its branch stays open to LANDED: say so in its brief.

A red whose cause predates the lane still goes to it, as a SEPARATE commit with its own message file
and tier, landed first. The lane makes the fix its first commit on `<base>`
(check: `git rev-parse <fix>~ <base>` prints one sha twice, else back
to the lane) and re-reports, naming each part's files; land
`<base>..<fix>`, then `<fix>..<tip>`, as step 3 lands two lanes.
Never squash the rest on `<base>`: what the lane undid of the fix would
stay applied, and every check agrees.

## A job killed under a run

Step 4 has the declaration. `buddy who <run>` then prints
a JOB line: alive; GONE (the process ended, result unknown; a finished job
reads this too); or CANNOT SAY (no identity readable, as on a platform that
reads none: check by hand with step 4's `ps`, and note the start). A re-claim
naming a job replaces the declaration, one naming none keeps it, and handing
the claim on carries it. A pid not running when declared is granted and reads
GONE: the result line says so, so check the pid you typed. No reading releases
or refuses anything, riders keep waiting, and JOBS shows what is present when
sampled, never what died. So check on a schedule, whatever your cache tier, as
nothing else looks. Only two things tell you anything: a tier's final status
line, the one it prints last, only on reaching its end (its GREEN summary, or
the like), which is the result, only for the invocation you declared; and a
declared job reading GONE, which says only that it ended, so look for that
line. With it: it finished. Without it: a FAILED run, not a slow one. Output
growing or flat says neither, since a test runner may print only as each
package ends. Riders hear a failed run in that same turn.
Rerunning now with the same riders: keep the claim, re-claimed "RED, job
killed, one more tier" naming the new job (waits and READYs stand),
and `buddy msg` each rider, since a re-claim tells nobody; look first at what
else is running, as whatever killed it may still be there. Otherwise (no
rerun starting this turn, or the riders change):
`buddy release <run> --outcome aborted --note "<what happened, who reruns>"`,
and form the next run.

## A lane branched from the run's tree

- **A new lane branched from the run's tree** claims, not shared, with
  `buddy claim <slug> --based-on <run> --scope ...`, and only a parked rider of
  that run yields to it: an active peer, a slot, a slug and a rider of another
  run still refuse. Its gate and commit gate read that claim, so it needs one
  covering each path it edits, and a re-claim says `--based-on` again. Put the
  flag in the brief of a lane you branched there, and no other.
- **Nothing checks a declaration.** It names the run, not a commit. A lane at an
  older tree that copies the flag, or one you branched from a READY lane's tip or
  from a tree without this rider's commit, is admitted over work its tree lacks, and `git
  cherry-pick -n` merges disjoint hunks without complaint (measured on one file), so
  only the tier can catch it. The base you name in a brief is the one guard: restack
  such a lane (step 6). A rider you leave out of the run: `buddy release <rider>
  --unpark`, and `--in-run <next run>` once that run's tree holds its commit.

## A rider ejected, or its run closed

- **On a red, or ejecting one rider while the run is open, you act before anyone
  repairs.** `buddy release <rider> --unpark` withdraws one in place, and the run's
  release all of them; a plain `buddy release <rider> --to <item>_2` also withdraws
  it, and is refused while a lane holds the path. The ledger revokes nothing: an
  admitted lane's edits on the path are DENIED at the gate, and your repair is
  refused by its claim. So: `buddy ls` for each `BASED ON` claim on the rider's
  paths, tell that lane to narrow off the path or hand you the claim, then assign
  the repair (a `buddy pause` would deny it its own `buddy release` too). Narrowing
  names the exact scope it holds (`buddy release <slug> --scope <scope>`), so a
  directory over the rider's file hands over instead, and a last scope closes the
  claim with no outcome. A claim handed to you still overlaps the rider: narrow or
  release it before a `--to` of the rider to a fixer. A lane that needs the fix
  waits and restacks (step 6). A closed run's riders refuse again: once each
  commit is in your next run's tree, `buddy release <riders> --in-run <run>`
  re-parks them; a claim `overlap stands` names gets no yield until re-declared.
