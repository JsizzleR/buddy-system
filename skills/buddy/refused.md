# A claim refused by a parked rider, or a stale holder

Read this when a refusal says its holder is PARKED in a run your brief says
your tree is built on, or calls the holder STALE. SKILL.md keeps the choices
every refusal leaves you.

**The refusal says the holder is PARKED in a run, and your tree is built on that
run's tree** (your brief says so)? `buddy claim <slug> --based-on <run> --scope
...`: only a rider parked in that run yields to it, and never to `--shared`. Nothing checks this: on an
older tree you would be admitted, and your hunks would integrate without the
rider's work. A re-claim says `--based-on` again, and your edits need a claim
of yours covering each path. If that run closes with the rider still held (a red,
usually), the rider refuses you again and your edits on its paths are denied: tell
your orchestrator, who sorts it out. `--based-on` exiting 1 with "no claim of that
name" can be a run long closed and swept: claim without the flag.

A stale claim refuses exactly like a fresh one. A session whose
exit at its prompt buddy can confirm frees its claims itself. If the holder has ENDED and its claim is still
open (a `/clear`, a typed bye), your own successful `buddy claim` or a plain `buddy sweep` frees it
(`buddy sweep --dry-run` says what a sweep would free, and writes nothing). If the holder
only went silent, only the operator frees it: its process GONE, with a plain
`buddy bye <its id>` and then `buddy sweep`; else `buddy release <slug>
--session <its id>` (a live row's only), or `buddy sweep --force` after 24h. Never do that yourself.
