# Native wake: what the harness's own session messaging would retire, and what it would not

Status: a design note, 2026-11-30, for issue #166 (with #149's numbers). Revised
2026-12-01 for #177: re-based on D-247, D-249 and #170, which landed after it, with
D-252 (#178, riding the same run r1201b, not on main at this revision's base) named
where it bears, and checked point by point against a Fable 5.2 read (the last section
answers each point). **Ruled by the operator on 2026-12-01** (in orc-16's pane, recorded
on #173): items 1 (buddy wakes nothing), 2 (the native channel carries the wake only)
and 6 (Codex: nothing retires), as recommended. **Items 3, 4 and 5 and questions A to
E were ruled the same day** (17:27Z, in orc-18's pane): D-256 records every ruling. The
sections below read as written before that, "open" included.

**Where the facts come from.** Claude Code facts were read from its docs and CHANGELOG
on 2026-11-30, installed version 2.1.332: the cross-session messaging page
(`code.claude.com/docs/en/cross-session-messaging.md`), prompt caching, agent view,
agent teams. The revision re-read the cross-session messaging, Remote Control and agent
view pages on 2026-12-01; the agent view page's idle-stop lines came back only as a
fetch summary, not verbatim, and are marked so. Codex facts were read on 2026-11-30 from
the app-server docs (`developers.openai.com/codex/app-server`), installed codex-cli
0.169.0; no page on the interactive CLI was read. Each harness fact is *read from docs*,
none measured: launching Claude Code or Codex was in neither pass's scope. A fact marked
*measured* comes from the decision entry it cites. Counts are #149's, over four weeks of
this machine's Claude Code transcripts (its verb counts say "four weeks from 11-09"), or
`docs/TAIL-HANDOFF-RESEARCH.md`'s (#150), over the weeks of 11-02, 11-09, 11-16 and 11-23.

## 1. The machinery today

buddy wakes nothing (D-039: "buddy still wakes nothing"; the Launching line of CLAUDE.md's
index). A message is a ledger row. The hooks deliver it, and everything else exists to
get a hook to run in a session that is running none.

| Piece | What it does | Decided |
| --- | --- | --- |
| Hook drains | `beat`, `busy`, `hello` and `idle` drain the inbox into the session's context, fenced, bounded, written first and marked after | D-034, D-099 |
| The wake address | for a quiet recipient, `msg` prints the harness socket (`uds:/tmp/cc-socks/<pid>.sock`) and a content-free text; the SENDING agent delivers it with SendMessage | D-039, D-041, D-052, D-059, D-097, D-123 |
| No wake needed | when the recipient's running `wait --for-mail --block` exits on this message, `msg` names no address: the block's exit is the wake | D-249 |
| The wake's timing | the wake is its own call, in the SAME response as the sender's next call or beside its closing text, never a request of its own; a lane that parked and said DONE is sent nothing, not even the answer | #170 (skill prose) |
| The Stop hold | mail queued between a session's last tool call and its Stop is handed over by holding the turn once (`stop_hook_active` is the guard) | D-099 |
| The owed-wait line | the same Stop holds one step to say no wait is declared, for a session holding a claim that has a live correspondent | D-242 |
| The owed wait at send | `msg`'s result line names that same owed wait, by the Stop's own predicate, so the sender declares it in the response it is writing; the Stop's hold is the backstop | D-247 |
| The blocking wait | `wait --on <slug> --block` or `wait --for-mail --block` under `run_in_background`; the harness's background-task notice is the wake | D-095, D-162, D-208 |
| The keep-alive | `/loop buddy wait check`, paced at 50 minutes, keeps a parked session's prompt cache warm; armed only past 50 minutes | D-033, D-203, D-162 |
| The wake's size (riding r1201b) | when `msg` names a wake, its result line also names the recipient's last observed prompt size; the wake clause is byte-identical; "a skill line teaching senders to hold or batch" is left open for the operator | D-252 (#178) |

D-247 and D-249 work together: the first asks a session that owes a wait to run
`wait --for-mail --block`, and the second then spares its senders the SendMessage, since
that block's exit wakes it. Since both landed, a quiet recipient's address is
dropped only when this message lands its open mail wait AND that wait's block is seen
running; it is still named for one that declared no wait, a timer, a block that ended
or was killed, or a block `msg` cannot observe (another `HOME`, a block starting or
exiting: D-249). (A Codex or adapter recipient is never named one: a Codex
session is logical, with no registered process or socket (invariant 12), and an
adapter wakes its own.)

What it costs. From #149: `wait` 2,958 calls and `msg` 2,836 in four weeks, two thirds
of all coordination-only requests; 4,596 inbox deliveries by hook (3.65 MB); 197
wait-owed lines since 11-21; wait-only requests per 1,000 requests rose from 2.8 to 26.0.
From #150 (TAIL-HANDOFF-RESEARCH 2.3 to 2.5): 2,818 requests whose act is a wake
delivery, 646 M prompt tokens, 2.7% of all prompt tokens; a turn a buddy wake opens costs
its recipient about 1.06 M prompt tokens on average (3,196 M over 3,011 turns, nearly all
cache reads); a wake turn and a wait-landing turn back to back, 419 pairs whose
second turns cost 397 M (D-249's target; adjacent turns, not shown to be one message, so
a candidate, neither a floor nor a ceiling); after a READY+DONE, 443 requests and 107 M
(#170's target). D-247's, D-249's and #170's re-measures are the operator's and not yet
made, so the costs above are before all three.

## 2. What the harness offers now (read from docs)

Claude Code:
- **SendMessage and ListAgents** (2.1.224, macOS and Linux). A message to an idle
  session starts a turn; a busy one reads it between tool calls. A session is addressed
  by its harness name (`/rename`, `--name`, else generated); when names collide a short
  identifier from ListAgents is added. On one machine the transport is a per-session Unix
  socket shown as `Peer address` (`uds:`) in `/status`. A session that binds no socket
  (`--bare`, `--restricted`) is neither listed nor reachable. The docs address a session
  by name or short identifier only; that a raw `uds:` path works as a `to` is D-039's
  measurement, and nothing in the docs says the socket path is stable.
- **The inbox socket.** Claude Code exports a session's own socket to that session's
  hooks and Bash as `CLAUDE_CODE_MESSAGING_SOCKET`, with `CLAUDE_CODE_MESSAGING_TOKEN`,
  for "a script or hook to post into a session": "a script posting to its own session's
  socket" (re-read 2026-12-01). On macOS and Linux the socket is limited to the OS user.
  A post the receiver can verify neither way is treated as asserting no permission class.
- **What the receiver sees.** The text is marked as coming from another session. It
  cannot approve a prompt or change configuration, and commands in it do not run.
  D-039 measured the same on the receiving side in 2026-09.
- **Delivery is not guaranteed.** The receiver rate-limits repeats per sender, drops
  identical repeats within a short window (D-059 measured this), queues at most 50
  accepted messages, and keeps at most 100 held ones, dropping the oldest. A rapid burst,
  or an oversized message, is refused at the sender, naming why. Since 2.1.238 the sender
  is told when the receiver drops for rate or a full queue, and when it refuses; a held
  message whose dialog expires is dropped and "reported as expired to a sender it can
  reach" (re-read 2026-12-01). What a sender learns when its message is held, and what
  happens to queued messages when the receiver exits, is not stated.
- **`crossSessionInbound`**: `accept`, `hold` or `refuse`. With no value set, the
  default depends on both sessions' modes. A receiver in a prompting mode (auto,
  acceptEdits, dontAsk) delivers, holding only a sender that bypasses permissions. A
  receiver that bypasses holds any sender that does not, and any post it cannot verify.
  A hold in an interactive terminal opens an approval dialog, dropped after
  `dialogExpiry`, 5 minutes by default. In auto mode the classifier reviews a
  SendMessage before it is sent.
- **`notify_when_idle`** (2.1.236). An input to SendMessage, not a separate tool. It
  sends one notice when a LOCAL peer next goes idle, "finished a turn with nothing
  queued", or exits. Subscribing on its own costs the watched session nothing. Only the
  main conversation can subscribe. With no notice in 12 hours the subscription is
  dropped and the subscriber is told. `refuse` on either side means no notice arrives.
  Whether a turn a Stop hook holds (D-099, D-242) "finished" is not stated.
- **Cache and idle.** The main conversation's prompt cache lives 1 hour on a
  subscription within plan usage and 5 minutes otherwise (overage included). The docs
  describe no keep-alive ping. A 1-hour conversation left idle can compact
  (`idleCompaction`). A background session finished or waiting, unattached, for about an
  hour has its process stopped by the supervisor, to resume the next time the operator
  attaches or replies (agent view; a fetch summary, not verbatim). That the reply meant
  is the operator's is an inference from that summary; a SendMessage is not named as a
  resume trigger.
- **Beyond the machine.** Remote Control sessions "run directly on your machine". Cloud
  sessions are reached through Anthropic's servers, and listed only while the sender is
  connected to Remote Control; a cloud session cannot answer by SendMessage.

Codex: `turn/steer` appends user input to the ACTIVE turn of an app-server thread. It
needs the active turn's id and fails when no turn is running. Starting a turn on an idle
thread is `turn/start`. These are calls an app-server client makes, which in this repo
is `buddy-adapter` for the one worker it launched (D-070, D-074). The app-server page
describes app-server clients, not the interactive CLI; no Codex page read for this note
describes cross-session messaging or an idle notice. The core skill teaches the
`SendMessage` recipe as Claude's alone ("Harness boundaries").

## 3. Piece by piece

**The hook drains stay.** They and `buddy inbox` are the paths by which the ledger's
copy, fenced and bounded, reaches the model (invariant 9; invariant 8 is the chat
alert's rule and applies here by analogy: an auto-injected body bypasses the fence and
the budget). A native message is model-visible text that passes through neither. If the
BODY rode the native channel, a drop (rate, repeat, full queue, refuse, an expired
dialog) would lose the message itself, where today it costs latency only: "this copy
stays queued either way". So the native channel can carry the wake and nothing more.
That is D-039's content-free wake and D-059's id-and-second text as they stand. D-099
records the failure this prevents: sessions worked around a subagent drain by pasting
instructions into the SendMessage wake, which bypassed the ledger and the fence.

**The wake address: the step it asks of the sender is the native wake itself.** No
part of it retires, because the native tool is what it already names. Two things
could change, and both are rulings rather than retirements:
- *Who sends it* (ruled: the sender). buddy cannot call a harness tool. A buddy process
  writing to a peer's socket would be buddy waking a session, against D-039. The docs
  describe the inbox socket for a session's own hooks and Bash posting into their own
  session; a `buddy msg` in the sender's Bash sees the SENDER's socket in that variable,
  not the recipient's, so the documented path does not reach a peer. A buddy process
  writing to the recipient's socket directly would most likely be a post the receiver
  cannot verify (an inference: the docs name the verified senders, and buddy is none of
  them), which the docs say is held by a receiver that bypasses permissions and
  delivered by one in a prompting mode (re-read 2026-12-01). If that inference holds (and
  whether a post without the session's token is accepted is not stated), the docs leave
  the path open on a prompting receiver, and D-039 closes it by decision, not the
  harness.
- *When it is named* (item 3, open). D-099 cut "a wake for any recipient seen recently",
  because it would fire on every send to a working session. What it would buy is
  narrower than this note first said. The race D-099 named (mail between the last tool
  call and the Stop) is closed already: the Stop drains it, and `idleAfterSend` re-reads
  the idle mark after the insert, so exactly one of the two acts. What remains is
  D-099's residual, restated as D-242's Recorded open (1): mail queued after the last
  tool call of a turn a Stop already continued, where `stop_hook_active` keeps the
  second Stop from holding. D-242's Recorded open (1) already notes that a recipient on
  `wait --for-mail --block` is not exposed (its wait lands on the arrival), and since
  D-247 every session that owes a wait is asked to run one, so the residual is confined
  to recipients with no running mail block. A native wake landing then would most likely
  start the next turn (a busy session reads a message between tool calls, and there are
  none left): an inference, not read. Its cost is not "one short line": the wake's text
  says "run buddy inbox" (`wakeText`), so a recipient whose `busy` hook drained the mail
  as the wake's turn opened (D-039 measured the wake running it) spends a tool call on
  an empty inbox, and each wake is a SendMessage the sender makes, reviewed by the
  classifier in auto mode and subject to the burst refusal (a coordinator answering six
  working lanes in one response sends six). Under D-252 each such wake would also carry
  the recipient's prompt size on the sender's line.

**The Stop hold (D-099) and the owed line (D-242) stay.** The hold delivers mail that
no sender woke: mail from the operator at a bare terminal, from a Codex session, from a
sender that dropped the wake address (D-041 and D-052 are two such incidents), and from
a wake that was held or dropped. The owed line tells the RECEIVER to declare its own
wake, and since D-247 the sender's result line says it first. A native wake is the
sender's choice and is subject to the receiver's settings, so it cannot stand in for the
receiver's own declaration.

**The blocking wait stays, and since D-249 it is the preferred wake.** `wait --for-mail
--block` is the receiver's guarantee: its exit comes from its own background task and
depends on no sender. When it is seen running and this message lands its wait, `msg`
names no address, so the sender sends nothing (D-249). A native wake that arrives anyway
is harmless (D-208's verdict lands on arrival and names `buddy inbox`) but can cost a
second turn, the class T2's 397 M candidate counts. `wait --on <slug>
--block` waits for a ledger event, a claim closing, which no session messages anyone
about. A native wake cannot see it.

**`notify_when_idle` retires nothing, and its supplement is smaller than first said.**
Idle is not READY. A lane that finishes a turn without sending READY goes idle and fires
the notice; a coordinator that took the notice for READY would skip the ledger, and DONE
is message text nothing in buddy reads (D-242's cut). A lane stopped at a permission
prompt has most likely not "finished a turn", so the notice would not fire for the stall
a coordinator most needs to see (`claude agents --json`'s `waitingFor` shows it): an
inference from the docs' one-line definition, reversing this note's first version, and
unmeasured (section 6). And the notice can itself start a turn: a coordinator parked on
`wait --for-mail --block` could be woken once by the READY's arrival and again by the
notice. If a notice turn cost what a buddy-wake turn does (an extrapolation from #150's
mean of about 1.06 M prompt tokens; notice turns are not measured), one per READY over
#150's 244 parked sessions in three weeks would be about 259 M, the class #170 just cut,
plus a re-subscription per notice (it is one-shot). Its limits, by the docs read:
one-shot, local only, main conversation only, Claude to Claude, 12 hours.

**The keep-alive stays, unchanged, and the ruling on item 2 confirms it.** It exists for
the cache, not for delivery. A native wake that lands after an hour comes back cold like
any other turn. The docs describe no native keep-alive. Two documented behaviours make a
parked session past an hour stranger, not warmer: an idle 1-hour conversation can
compact, and a background (`claude --bg`) session unattached for about an hour has its
process stopped. The fleet skill opens `--bg` lanes ("Or in the background"). Unread and
unmeasured: whether a stopped background session keeps its socket, whether its
backgrounded mail block survives, and whether a message resumes it. If the socket goes,
`wakeAddr` names no wake (it stats the socket), and if the process is stopped and the
block with it, nothing delivers the mail until someone attaches. If the supervisor
suspends rather than ends the process, the block's flock stays held and D-249 says "no
wake needed" for a block that cannot poll (D-249's Recorded open, SIGSTOP). A `/loop`
keep-alive turn every 50 minutes may keep such a lane from ever reaching an idle hour
(inference). And a claims question, worse than a late wake: D-056 measured that `claude
stop` ends a `--bg` session through `bye`. If the supervisor's idle stop runs SessionEnd
the same way, the lane ends in the ledger with its claims held, and they are orphaned at
the next `hello`, `sweep` or `claim` (invariant 12). Item 2's ruling ratified the
keep-alive with that question unread; it is restated as question C below.

**A Codex lane gets nothing new.** No Codex page read describes a way for an interactive
session to wake a peer or be woken; the app-server page does not describe the
interactive CLI, so this is "not found in the docs read", not "absent". `turn/steer`
requires a turn already running, and `turn/start` belongs to an app-server client, which
here is the opt-in adapter (D-070, D-074). Lanes here are not opened through it. A Codex
lane keeps draining at its own `buddy inbox`. The Stop hold does not apply to it: Codex
`idle` is unsupported (D-242), and D-247's clause is never printed under Codex. One cost
the first version left out: `wakeAddr` reads only the RECIPIENT, so a Codex sender
writing to a quiet Claude lane is shown a SendMessage it has no tool for, and that lane,
with no running mail block, waits for its next tool call or the operator. The other
direction: a Claude coordinator's answer to a Codex lane at its prompt names no address
(no registered process, no socket) and meets no Stop hold, so it waits for that lane's
own `buddy inbox`. Neither direction's frequency is counted.

## 4. Authority and the record

A native message is never authority (invariant 4). The harness verifies the sender's
process, and that is still a `from`, which never confers authority. The authoritative
record stays a ledger row entered through the CLI (invariant 1: announced is not
locked). Nothing in section 3 moves a decision, a claim, a park or a release onto the
native channel. A coordinator's ruling stays a `buddy msg` (the relay rule, D-083 and
D-109), and the wake only asks the recipient to read it.

When the harness holds or drops a wake, the ledger's copy waits. It is delivered at
the recipient's next tool call or at its Stop (D-099), or read by its `buddy inbox`
once its own mail wait wakes it (D-208).
`buddy sent` still says it is queued. The cost is time: up to the next drain, or up to
the operator for a session with none of those armed. What breaks is any design that
treats a successful SendMessage as delivery. SendMessage reports reaching the session,
not its Claude reading the message. A held message sits behind a dialog that expires
after 5 minutes by default.

## 5. Names

A session answers to up to four names in buddy: its id, its label, `s-<8hex>` (which
resolves only a default label), and any open claim slug peers use for it
(`docs/USAGE.md`, `who`). The harness adds two:
- the socket address, which is exact, derived from the pid buddy registered (D-025), and
  is what the wake already names;
- the harness name, which is not unique (two sessions may share one; the short
  identifier breaks the tie). buddy does not record it, and no hook payload read for
  this note carries it.

The first version asked whether lanes should be launched with `--name <label>`. They
already are: the fleet skill's recipe passes `-n <label>` to both `herdr agent start`
and `claude --bg` ("Opening lanes", and "The `-n` name is what `SendMessage` and `claude
agents --json` show"), as D-056 measured. So the fifth name exists today and is the
label the coordinator chose. A herdr lane also wears it in buddy (`--env
BUDDY_LABEL=<label>`); a `--bg` lane does not, since no launch variable reaches it, and
wears the default `<repo>/s-<8hex>`. Nothing checks the harness name against buddy's
names: D-206 refuses a supplied buddy label equal to another row's session id or to the
slug of an open claim another live session holds unparked (a derived or unchanged label
is exempt), but no check spans the harness's names, so a session the operator `/rename`d
to a lane's label shares that name. The live question is whether a wake may ever go BY
NAME rather than by the address `msg` prints. D-039 declined a label-to-harness-name
mapping ("No label-to-harness-name mapping": the socket address is exact). D-041's
incident (2026-09-24) is weaker evidence than it looks: a coordinator that lost the
address guessed a peer name and "that send never arrived" (`wakeClause`'s comment), but
that was a guess at a generated name, before named launches (D-056 counted 0 of 326
launches with `--name` up to 09-27). A name that matched the wrong session would cost
that session a turn reading an empty inbox, with no mail lost, since the wake carries
none.

## 6. Not measured, and what deciding each open item would need

Launching Claude Code or Codex was outside this note's scope both times, and the note
asked for no authorisation to measure. Each count below reads transcripts' counts (no
message text) or the ledger, but #165's instrument cannot take them as it stands:
`scripts/overhead-report.py` opens no ledger and has no pattern for a dropped peer
message, `session_idle` keeps one current row per session (no Stop history), and
`sweep` deletes inbox rows past their ttl. So each count is a code item of its own,
bounded by the inbox ttl. The harness-behaviour questions need a launch, which is the
operator's to authorise.
- **Item 3** needs: how many messages were stranded by D-099's residual (queued after
  the last tool call of a continued turn, then delivered only at a later turn), counted
  from the ledger's send and delivery times against the recipient's Stops; and how often
  a wake is held or dropped (the delivery notices and "Dropped a peer message" lines,
  counts only), both on data after D-247 landed and excluding recipients with a running
  mail block; and what a wake to a busy session costs per send, in bytes and requests.
  And one semantic read or launch: whether a native message that arrives after the last
  tool call starts the next turn.
- **Item 4** needs: how often a coordinator learned late that a lane went quiet without
  READY, counted from lanes idle with an open claim, no declared wait and no message
  after their last turn; and the double-wake cost from the T2 measure above. And, by a
  launch: whether a Stop held by D-099 or D-242 counts as a finished turn, and whether a
  lane at a permission prompt fires the notice.
- **Item 5** needs nothing measured: the recipe already names lanes.
- **Question C** (below) needs a launch: a `--bg` lane parked past an hour, with and
  without the keep-alive, sent a message, and whether the idle stop runs SessionEnd
  (`bye`). One count needs none: how many lanes were opened with `--bg` (roster rows
  with no pane).

## For the operator to rule on

Ruled 2026-12-01, as recommended: **1.** D-039 stands: buddy wakes nothing, and the
sending agent delivers the wake. **2.** The native channel carries the wake only, never
the body; the hook drains, the Stop hold, the owed line, the blocking waits and the
keep-alive stay (the keep-alive's `--bg` question is C). **6.** Codex: nothing retires,
and `turn/steer` stays the adapter's.

Open, revised:
3. **Whether to name a wake for a recipient seen recently** (reopens D-099's cut). What
   it would close is D-099's residual (D-242's Recorded open 1), not the race D-099
   closed; at the price of a SendMessage on nearly every send, a classifier review each
   in auto mode, the sender's burst refusal, and a likely empty-inbox call per wake.
   D-247 already narrows the residual to recipients with no running mail block.
   Recommended: no, unless section 6's stranded-mail count, on post-D-247 data, shows
   the residual costing more than the per-send cost would.
4. **Whether coordinators may use `notify_when_idle`** beside `wait --for-mail --block`,
   never instead of it. Revised recommendation: not as a standing fleet-skill practice.
   It fires for idle that is not READY, it can add a turn per watched lane per turn end
   (the class #170 cut), and it most likely does not fire for a lane stopped at a
   permission prompt (an inference; section 6). Revisit only on the section 6 count. The
   fleet skill has 2,421 B of headroom at this note's base (42,635 of 45,056,
   `docs/prose-budget.tsv`), 1,523 B if #175's fleet-skill change in the same run lands
   (43,533 B); each line this note recommends is roughly 100 to 250 B (an estimate).
5. **Lane names** (restated; the question as first asked is moot, since the recipe
   passes `-n <label>` already). Recommended: keep `-n <label>` in the recipe, and say
   in the fleet skill that a wake goes only to the address `msg` prints, never by name
   (D-039). A "no" to the first wording must not be read as removing `-n`.

Questions the read found missing:
- A. **Re-base before ruling**: done in this revision (D-247, D-249, #170), with D-252
  (#178) named. D-252's own open question, a skill line teaching senders to hold or
  batch a wake by the recipient's size, is the operator's and bears on item 3.
- B. **Authorisation to measure** section 6's harness questions (a launch is the
  operator's). Deciding it needs only the operator's word and a lane brief that names
  each launch.
- C. **Whether `--bg` lanes may park past an hour** until the stopped-process question is
  measured, including whether the idle stop ends the session in the ledger with its
  claims held (section 3). Recommended: until then, open lanes that may park past an hour
  in herdr panes (interactive) rather than with `--bg`; deciding needs C's launch in
  section 6, and the `--bg` count says how much rides on it.
- D. **Permission-mode uniformity.** The recipe sets `--permission-mode <mode>` per
  lane. With `crossSessionInbound` unset, a coordinator that bypasses permissions and a
  lane that prompts (or the reverse) put every wake between them behind an approval (a
  5-minute dialog in an interactive terminal), after which it is dropped. Settings are
  the operator's alone. Recommended: keep a fleet's coordinator and lanes in one mode
  class (all prompting, or all bypassing), or set `crossSessionInbound` deliberately;
  deciding needs the modes the operator runs.
- E. **The socket path is the harness's internal detail** (D-039). The docs now name the
  `Peer address` and ListAgents' short identifier, but not the path or its stability. If
  the path moves, `msg` stops naming a wake and reads as before D-039, with no error.
  env-check's measured-versions row (D-248) already WARNs (it records claude 2.1.328,
  for D-237's gate measurements; this note's installed version is 2.1.332), and it does
  not cover the address. Recommended: no change now, since wakes by address kept working
  through the week of 11-23 (3,011 wake-opened turns, TAIL-HANDOFF-RESEARCH 2.5); a
  re-measure of D-039's address is owed with the next row update. Deciding a move to
  ListAgents' identifier needs a launch showing it is stable per session.

## Answers to the second read (Fable 5.2, 2026-12-01)

Each point of the read, and what this revision did with it. "Fixed" names the section
that now says it; "answered" gives the evidence.
- Stale against D-247, D-249, #170: fixed (status, 1, 3).
- Item 1, the socket transport and the unverified post unsupported: fixed (2, "The inbox
  socket"; 3, "Who sends it"), from a re-read of the docs. The variable names the
  session's OWN socket, so it does not undercut the second claim; the second was half
  right: held only by a bypassing receiver.
- Item 1, D-056 cited for "wakes nothing": fixed (1 and 3 cite D-039).
- Item 1, the wake's cost unstated: fixed (1, #150's 2,818 requests and 646 M; D-249's
  397 M; re-measures pending).
- Item 2, D-099's workaround supported: no change needed.
- Item 2, invariant 8 is the chat alert's: fixed (3, "by analogy").
- Item 2, one yes ratified the keep-alive over an unread question: answered (3, the
  keep-alive paragraph; question C).
- Item 3, "close D-099's race without the hold" unsupported: fixed (3 and item 3: only
  the residual remains, and item 2 keeps the hold).
- Item 3, "one short line": fixed (3: "run buddy inbox" draws a call).
- Item 3, the burst and the classifier unstated: fixed (3 and item 3).
- Item 4, gate on a count, not on a read: fixed (item 4, section 6).
- Item 4, the doubled wake: fixed (3, with #150's per-turn cost as an extrapolation).
- Item 4, a held Stop as a finished turn: fixed (2 and 6: not stated, needs a launch).
- Item 4, the fleet skill's headroom: fixed (item 4).
- Item 5, moot as asked: fixed (5, item 5).
- Item 5, a "no" read as removing `-n`: fixed (item 5).
- Item 5, ask whether a wake may go by name: fixed (5, item 5).
- Item 6, "no interactive Codex session has a tool" unsupported: fixed (2 and 3: not
  found in the docs read).
- Item 6, a Codex sender shown a SendMessage: fixed (3, uncounted).
- Not put 1 to 5: questions A to E above.
