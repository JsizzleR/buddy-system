# Handing off a coordinator

Part of the `buddy-fleet` skill, moved out of its SKILL.md to be read before
you hand off, close down with no successor, or hand off at a batch boundary
(D-171). A section named in parentheses is SKILL.md's unless this file has
it. A second coordinator, holding `orc-<project>-<n>`, puts that name wherever
this file says `orc-<project>` (D-294).

- **Hand off before you are full.** Launch coordinators, and their successors,
  in a herdr tab with `herdr tab create … --env BUDDY_HANDOFF_AT=<the operator's size>` (or the
  operator sets it for every session in the settings `env` block, which reaches
  the first orchestrator too), never with `claude --bg`: a background lane's size is the
  one its claude daemon's starter had (`resume.md`, background lane), not its own. A
  prompt that opens a turn tells you once when your last observed prompt
  reaches it, and again at each 25k past it, not every turn (D-096; the
  optional `busy` hook must be wired, and a size must have been observed); your row in `buddy sessions` shows it any time (`prompt 521k`).
  Before that, once, at 85% of it, the line `BUDDY: NEARING your handoff
  size` (D-274): the moment to judge the next paragraph, with SKILL.md step
  10's comparison; you send no NEARING SIZE report, it is a lane's.
  **Nearly wrapped up?** Extend yourself, unasked (D-270, D-286):
  `buddy extend orc-<project> --at <size> --for "<what is left>"`, up to the
  operator's `BUDDY_HANDOFF_MAX`, when almost everything is done and the
  rest is a short list that ends (the run that is landing, its lanes to
  close). With more to come (lanes to open, items far from READY) it is a
  successor's: extending there only moves the same handoff to a costlier
  prompt. Then:
  1. Finish the round. Start nothing new, and no background job you will not
     see finish: a job you start is a child of YOUR session, and nothing hands
     it to your successor. A watcher on anything long (a remote run, a nightly)
     writes its result to a file; one that only echoes reports to a session
     about to close.
  2. Write a handoff file, where your repo keeps them. What the ledger cannot
     hold goes first, under these headings, each present even when it says
     "none":
     - **Running jobs:** every background job of yours still running: its
       command, pid and start time (`ps -p <pid> -o lstart=`), the file its output lands in, the line that says it
       finished, and who reads it next. A browser job is one too, with no pid to
       check: its owner answers for it.
     - **Timers and external runs:** whatever finishes or fires with nobody
       here watching (a nightly, a remote grader): when, and how to read it.
     - **Owed:** what you promised the operator or a lane and have not delivered.

     Then the role, the loop you run, the traps you measured, each lane's state
     and what is next, and the ledger as it stands: paste `buddy status`,
     `buddy sent`, and `buddy who <run>` for each run you hold; for each item
     parked with you, its READY message and the files that names (its lane has
     ended, and your inbox is not your successor's). Point your
     coordination claim at it, re-claiming with the SAME scopes you hold (a re-claim replaces
     them, and `buddy who <slug>` prints every one, uncut), never the handoff file in their place
     (a successor's `hello` shows a peer's description only when every scope is a slot, D-224):
     `buddy claim orc-<project> --desc "HANDOFF: read <file>" --scope <each path you hold>`.
  3. Open the successor the same way, in a herdr tab carrying the same size,
     with the brief "You are the next orchestrator, taking over from <your
     label>. Read <file>, then buddy inbox, then buddy calls --last 20. For every running job it lists with a pid,
     check that its pid is still that job and that you can read its output; one
     gone without its final line failed, whatever the file says. Say what you
     found, in your pane AND in one buddy msg to <your label> (session <your
     full id>; use the id if the label is refused), delivering the wake
     address its result prints: I hand you my claims when it arrives."
     It treats a failed job under a run as `red.md` says, once it holds
     the run (D-131). A `buddy wait --on` on a claim it is about to be handed is
     not refused, and its check reads LANDED, handed to it (D-093).
  4. `buddy msg` it anything since the file, and wake it, then arm a clock:
     `buddy wait --for-mail --until 5m --block` under run_in_background; its
     notice, at the first message or the deadline, opens a turn that drains
     your mail. Another session's message? Arm it again for what is
     left of the 5 minutes. EXPIRED: `buddy msg`
     it once asking for its report and wake it; still none, say so in your pane for the operator.
     `buddy wait clear` before the hand-on. When its message
     arrives (an answer said only in its own pane never reaches you, and both
     of you then wait on the other: D-192), hand it every claim you hold in ONE call (all or nothing, one notice):
     `buddy release <run> orc-<project> <parked riders> --to <its label>`. Each claim stays open with
     its scopes, and every wait on it follows it: riders keep waiting, stay
     READY on `buddy who <run>`, and land on the successor's outcome. The
     result line tells the successor with one message and ends with the address
     to wake it: deliver it. It refreshes each description by claiming again
     with the SAME scopes, a parked rider's excepted: a re-claim withdraws it. Never release a run and have it claimed afresh: a
     new claim is a new claim id, so every rider's wait lands with no outcome
     and its READY is lost (D-063).
     Then re-point your lanes: their briefs name YOU, by label and session id,
     as the coordinator whose relays they take, and nothing in the ledger
     changes that. While you are still live, `buddy msg` each lane you
     launched or inherited: "<successor label> (session <full id>) is your
     coordinator from now; it relays the same decisions I did." And edit each
     lane's brief file the same way, every place it names you (label, session
     id, a `buddy release --to` or a `buddy msg` target): a lane re-reading its brief after a
     compaction otherwise has its park refused (the run's holder is the
     successor), and sends its READY to, and runs its relay check against, a
     coordinator that is closing (D-192).
     **Never `.buddy/slot/browser`:** tabs and a running browser job do not move
     with a claim. Keep it, list it under Running jobs (a later handoff carries
     it on), and stay open: the successor closes no pane that holds it. Browser
     work over, release it and `buddy msg orc-<project> "<your label> DONE:
     browser work over, nothing held, no job running"`: the slug reaches whoever
     coordinates by then, who closes you on the usual evidence. Refused, or its
     result says ended: nobody does, so say so in your pane (D-134).
  5. **Account for every running job before you say you are done:** finished,
     handed over (its output file is in the handoff and the successor's
     `buddy msg` says it is alive and readable), stopped, or a browser job you stay open for. `buddy status`'s EXIT and JOBS lines see the
     ledger and the shells directly under your harness process, not a job that
     exec'd into another program: they check your list, never replace it (D-065).
     Then tell the
     operator you are done, naming any job still running and any browser slot you keep; they end your
     session, or your successor does once it holds your claims (Ending a lane).

  Closing down with no successor: leave no claim behind. Your exit may free
  what you still hold, with no outcome, or may not (a closed pane often runs
  no exit hook), and then it refuses everyone until the operator acts. In order:
  1. Write the handoff file (step 2) and account for every job (step 5).
  2. Release each claim but the coordination one. First every rider still parked
     with you (its branch, commit and READY message are in the file),
     `buddy release <item> --outcome <pass|fail|aborted> --note "<where it is>"`;
     then the run, the same way; then `buddy release <the other slugs>`.
     `.buddy/slot/browser` only once its work is over: until then stay open.
  3. Point the coordination claim at the file, then release it, last:
     `buddy claim orc-<project> --desc "CLOSED: read <file>" --scope .buddy/slot/orc-<project> && buddy release orc-<project>`.
     `buddy who <your id> --exit` then says no claims held.
  4. Give the operator the file's path in your closing words. The next
     coordinator finds it with `buddy ls --all orc-<project>` (the newest
     row; a `sweep` drops it a day after the release), else from the operator
     or where your repo keeps such files.

  Compaction (`/compact`, `claude --autocompact <size>`) is the other road; hand
  off when it would lose what the next coordinator must know.

- **Hand off at a batch boundary too.** A new batch of lanes gets a fresh
  coordinator when your last observed prompt is past the operator's
  batch-boundary size (their standing decisions; none set means this bullet
  does not fire) and the batch is independent of this conversation: the
  handoff file's three registers written and empty or handed, the batch's
  decisions in files, the successor's `buddy msg` saying it has read the file. A fold
  round on a lane you briefed is not independent: its brief names you. The
  recipe is the same. What is keyed to your session id does not carry over, so finish it
  first: drain `buddy inbox` and relay what is open, `buddy wait clear`, stop
  your loop, account for every job (step 5; D-117).
