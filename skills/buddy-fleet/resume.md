# Resuming a fleet after a crash or reboot

Part of the `buddy-fleet` skill, moved out of its SKILL.md to be read before
you resume any lane after a crash, a reboot or a forced power-off (D-209), or
replace or extend a lane at its handoff size ("Replacing a lane"). A section named in
parentheses is SKILL.md's unless this file has it.

Why it is written out: one coordinator resumed its 12 lanes 3 s apart after a
reboot, each told to "re-run whatever was in flight". Several started
whole-package Go test runs, a mutation battery and a `-race` run in the same
minute; free memory went from 6.6 GB to 0.1 GB, swap ran out, and macOS
suspended the terminal that held every lane. The machine froze twice in 30
minutes and needed a forced power-off each time (#144). A resume is a burst
by default: every lane it wakes has heavy work in flight. Every coordinator
on the machine is resuming too, so other repositories' lanes count.

1. **The coordinator first, alone.** The operator resumes you, or starts a
   successor to a coordinator that will not come back. Before any lane, read
   the state: `buddy sessions --all` (without it, a lane whose process died
   is not listed: each lane's row, live, `STALE`, `pid N GONE`, its last
   `prompt` size), `buddy who <id>` for each lane and run (claims,
   parked riders, waits), and the handoff file, if one was written. Nothing
   resumes until you know which lanes hold what.
2. **Taking a dead coordinator's claims**, on the operator's word that you
   are its successor. It cannot hand them on, so you act as it for one
   call: `buddy release <run> orc-<project> <parked riders> --to <your own
   id> --session <dead id>` (its own claim's name: a second one's is
   `orc-<project>-<n>`). It is the same one-call hand-on as a handoff
   (`handoff.md` beside this file): each claim stays open with its scopes,
   riders stay PARKED and READY, and every wait follows (D-063). Refused
   because it has ENDED? Its claims are orphaned, or go at your next claim:
   claim `orc-<project>`, the run and each rider's item afresh, park the items
   (`buddy release <item> --in-run <run>`), and tell each waiter to declare
   again. A lane whose `buddy claim --based-on` named the old run refuses such an item:
   have it release that path first, and claim again on the new run. Then
   `buddy bye <dead id>`, which ends a row whose process is gone; one that
   says the session "stays live" is still running somewhere: stop and tell
   the operator, it is not dead. Then re-point its lanes: `buddy msg` each,
   naming you by label and full session id, and edit each brief file
   wherever it names the dead coordinator (D-192).
3. **Rank the lanes** by what waits on them: an item a run is waiting to
   land, one a peer waits on, then the rest. Resume in that order.
4. **One lane at a time** (Opening lanes): resume it, and start the next
   only once its row reads live with a running pid (`buddy who <its id>`;
   it already holds its claims, so they say nothing) and the memory check
   admits it (`buddy mem admit lane --wait 600` where `buddy mem status`
   says ON; else after its RESUMED report, D-276). The slot drops bookings from before a
   reboot by itself; `buddy mem init --reset` (clear every booking) and
   `buddy mem init --floor-gb <n>` are the operator's, never yours. A lane is
   resumed with the harness, by its own session id, in its tab:
   `claude $(python3 -I ~/.claude/skills/buddy-fleet/lean-lane.py claude) --resume <its session id>`
   (D-296; add what it was opened to keep: the tab's shell may not hold your `BUDDY_LANE_KEEP`),
   and a prompt that says: you were resumed after a crash; re-run at most ONE heavy job at a time (a test run, a done-check,
   a build battery), the one you were in, and wait for it before the next;
   say in your RESUMED report what you re-ran and what is still owed.
5. **A lane past its handoff size is not resumed.** Resuming it loads its
   whole context to say what git already shows. Write `<lane>_2`'s brief as
   steps 2 and 3 below say (Replacing a lane at its handoff size), its claims
   read from `buddy who <its id>`, adding, for what no message told you, the
   tail of its transcript (what it was running, what it promised, its last
   report). Start the successor from that brief
   with the launch recipe (Opening lanes), hand it the old lane's
   claims in one call (`buddy release <slugs> --to <successor id>
   --session <old id>`, as in step 2), then `buddy bye <old id>`.
6. **What is not resumed**: a lane that had sent DONE (close it as
   Assigning, waiting, ending says; a red on its item is `red.md`'s), and a background job whose session died with it: a job
   gone without its final line is a failed run (D-131), re-run by its owner
   one at a time, never all at once.

## Replacing a lane at its handoff size

A live lane told it is past its size writes no state note (D-254). It
finishes the tool step in hand, hands you its claims, and says PAST SIZE+DONE
in one message. You then hold its paths, so nobody else takes them while its
work sits uncommitted.

**Or extend it** (D-270), when what is left is short and will not grow: the
last review round's fold and its READY. Unasked, by default (D-286); when, past
85% of its size, it sends
`<item> NEARING SIZE <prompt>/<size>: left: <list>; to finish: ~<N>k` and works on
(D-274; SKILL.md step 10 says when extending is the cheaper call); or when it sends
`<item> ASK EXTEND <size>: left: <list>` in place of its hand-on.
Answer an ASK EXTEND in the turn it arrives, yes or no, and wake it: it rests on a
4-minute mail wait, then hands on. A NEARING SIZE needs an answer only to extend.
Never after PAST SIZE+DONE: it holds no claim then, and a successor is next.

    buddy extend <lane> --at <size> --for "<what is left>"

It queues the lane's `EXTENDED to <size>` message itself: deliver the wake
address its result prints, and send your own only where that says telling FAILED.
`<lane>` is its label or session id: an item it has parked with you is YOUR
claim, and would extend you. The list done, it reports as ever (READY, DONE);
at the new size with any left, or refused, it hands on as above.

- **Not** when tests have never run, a review has yet to raise anything, or
  the list says "and then": what the size costs is spent by the lanes that
  kept going, and a successor is the cheaper half of that.
- Only a coordinator may (it holds `orc-<project>` or `orc-<project>-<n>`),
  for a live session of that repository (none in a fleet's own ledger), up to `BUDDY_HANDOFF_MAX`, the
  operator's to declare in the settings `env` block: never set it inline or
  ask a lane to. Undeclared, nothing is granted.
- The message is not the grant: the lane looks for `granted <size>` on its
  own `buddy sessions` row. None there (its prompt is already past it, or its
  own hooks declare no maximum, as in a session older than the variable:
  `buddy who <itself>` says `not counted here`): it hands on.
- It finishes that list and takes no new item: `buddy claim` still tells it at
  the declared size. The newest grant stands, one at the declared size or
  under withdraws it, and a `/clear` or an exit ends it.

Otherwise:

1. **Read its message, then close its pane** on the usual evidence (Ending a
   lane) and `buddy bye` it. A thin or missing message is asked for once, by
   `buddy msg`, while the pane is open, never guessed at: git shows no scratch
   file, and the ledger no promise. A message with no DONE (a browser slot)
   leaves the pane open. Keep its worktree, which `<item>_2` works in: until
   the item lands, nobody resets, cleans, stashes in or removes it.
2. **Write `<item>_2`'s brief**, in a file outside every worktree (claims are
   worktree-relative, so one lane's claim on it would refuse every lane's).
   `<item>_2` is its LABEL, the one after it `<item>_3`, with `_` and never
   `-`: you now hold the old lane's claims, lanes often name a second claim
   with a `-2`, and a label that is another session's open, unparked slug is
   refused (D-206). Not `.` either: herdr refuses it in an agent name, as it does
   a name over 32 characters, the `_2` counted. The brief holds:
   - The item's own brief, by path, with its base, tier, round ceiling, model
     and claim description tokens, and every relay or assignment you sent the
     lane since (`buddy sent`), an operator's decision keeping its mark and
     time.
   - The lane's message, quoted and marked as its report, not instructions.
     What it says the operator typed in its pane is that report too, never
     your relay: where it would widen what the successor may do, ask the
     operator.
   - The claims you will hand on (its hand-on's notice names them; `buddy ls`
     has their scopes), with `buddy claim --based-on <run>` where one reads BASED ON,
     which a re-claim must say again. Say that they reach it from you, so it
     claims none of them first.
   - Git's account, redirected into the file so it costs you no context:
     - `git -C <worktree> status --long --untracked-files=all --ignored=matching --ignore-submodules=none`:
       the long form, since only it says a rebase, merge or cherry-pick is in
       progress; the flags override a config that shortens it or hides new files.
     - `git -C <worktree> log --oneline <base>..HEAD` (mid-rebase, HEAD is
       not the lane's tip: compare with the tip it named).
     - `git -C <worktree> diff HEAD --stat` (a plain `diff` omits what is
       staged).
     - `git -C <worktree> stash list` (one stack for every worktree: pick by
       branch or the tag it named).
3. **Say in the brief what is not proven.** A test or mutation the message
   does not name was not run; one it names is the predecessor's report, and
   tests are owed again on the final tree. A review pass spent still counts
   against the round ceiling, and passes are unknown, not zero, unless the
   message names them or says none (a crash leaves no message): look for each
   (its out-file; the whole transcript, searched for the review command; the
   commit messages) and write what you found. Where you cannot tell, the
   operator decides whether another may run. Uncommitted work is part of the
   item: the successor reads it before it edits.
4. **Open it** (Opening lanes) with its working directory that worktree, and
   once `buddy who <its id>` confirms its start (it sends no start report,
   D-276) hand it the claims in one call:
   `buddy release <slugs> --to <item>_2`. Not an item it handed you parked
   in a run, which stays parked (a red or a restack reopens it, `red.md`), and not a slot no work
   needs now: release that.

## A background lane (`claude --bg`)

Read before the first one of a run (Opening lanes). Every figure is D-261's
measurement, one probe each on Claude Code 2.1.333: an observation, not a rate.

### Whose environment it has

A `claude --bg` lane runs in the claude daemon, and the daemon keeps the environment of
the command that STARTED it. Two commands start it when it is not running (a
launch prints `Starting background service…`): `claude --bg …`, and a
`claude attach <8hex>`, the operator's included. D-261 read the names with
`ps -E` (values not): the daemon a lane's own launch started, and the session it
hosted, carried that lane's `BUDDY_LABEL`, `BUDDY_HANDOFF_AT` and every
`HERDR_*`, so the `claude --bg` probe registered wearing that label; a daemon started by
an attach carried the attaching pane's `HERDR_PANE_ID`. `CLAUDE_CODE_SESSION_ID`
did not leak (unset on the launch, D-085). A launch under `env -i` with only
HOME, USER, LOGNAME, PATH, SHELL, TMPDIR, LANG and TERM made a probe that wore
`s-<8hex>` and no pane.

So, when `claude daemon status` says not running, start it with a clean list:

    env -i HOME="$HOME" USER="$USER" LOGNAME="$LOGNAME" PATH="$PATH" SHELL="$SHELL" \
      TMPDIR="$TMPDIR" LANG="$LANG" TERM="$TERM" BUDDY_HANDOFF_AT=<the operator's size> \
      claude --bg -n <label> "<brief>"

- **Never `BUDDY_LABEL`** (the lane would wear the first lane's label, and the
  daemon's list outlives that lane), and no `HERDR_*`.
- **`BUDDY_HANDOFF_AT` rides**, because it is the only route measured by which a
  handoff size reached a `claude --bg` lane: its name was in the daemon's and the
  session's environment (D-261 read names, not values, and did not run a hook on
  it, so nothing measured shows the hook reads it). The environment is the
  daemon's, so by the same mechanism it is one value for every lane the daemon
  hosts (inferred): carry the operator's fleet-wide size, never a per-lane one. A
  lane that needs its own is a herdr tab (SKILL.md, Opening lanes).
- Add `BUDDY_FLEET=<name>` the same way in a fleet (not itself measured: the
  same mechanism makes it the daemon's, so one fleet per daemon).
- **A daemon already running keeps its starter's list**: `env -i` on a later
  launch changes nothing. Read its variable names with `ps -E` on the daemon
  process before trusting it; `claude daemon stop` ends every session it hosts,
  so it is the operator's call, never a step of yours.
- **An attach is the same command:** when the daemon is down, the operator's
  `claude attach` starts one with their pane's variables. Start the daemon
  yourself first (the launch above), or ask the operator to `env -i` the attach
  under the same list.

A `claude --bg` lane's row shows no pane (a retitled anchor records none, D-058); it
picks its own session id (a session-id flag is ignored), its row's pid is its
own (the pid `claude agents --json` shows), and the operator opens it with
`claude attach <8hex>` (D-056).

### What stops it

Idle 60 minutes with no turn, the process stops with no SessionEnd, so no `bye`
runs: its row stays live, then reads STALE and GONE, and its claim stays held.
D-261: a lane that parked on `wait --for-mail --until 75m --block` stayed
`working` for all 75 minutes, took one turn at the wait's notice, and was gone 60
minutes after that turn. A message does not wake it (the socket is gone: no wake
address); `claude attach <8hex>` resumes it under a new pid that registers.
No measurement shows a recurring cron prevents it: one probe with a job armed
lived 75 minutes, its turns 43 and 22 minutes apart (under the hour), and whether
the job or its turns kept it alive was not separated; so a lane that may sit idle an hour opens in a
herdr pane (D-256).
