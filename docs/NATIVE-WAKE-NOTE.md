# Native wake: what the harness's own session messaging would retire, and what it would not

Status: a design note, 2026-11-30, for issue #166 (with #149's numbers). Nothing is
built and nothing here is a decision; it ends in a list for the operator to rule on.
No code item rests on it yet. Before one does, a second model reads it (the issue's
tier line).

**Where the facts come from.** Claude Code facts were read from its docs and
CHANGELOG on 2026-11-30, installed version 2.1.332: the cross-session messaging page
(`code.claude.com/docs/en/cross-session-messaging.md`), prompt caching, agent view,
agent teams. Codex facts were read the same day from the app-server docs
(`developers.openai.com/codex/app-server`), installed codex-cli 0.169.0. Each is
marked *read from docs on 2026-11-30*. None of them was measured: launching Claude
Code or Codex to measure something was not in this note's scope. A fact marked
*measured* comes from the decision entry it cites. Counts are #149's, over four
weeks of this machine's Claude Code transcripts from 2026-11-09.

## 1. The machinery today

buddy wakes nothing (D-039, restated by D-041, D-052, D-059, D-097, D-123). A message
is a ledger row. The hooks deliver it, and everything else exists to get a hook to run
in a session that is running none.

| Piece | What it does | Decided |
| --- | --- | --- |
| Hook drains | `beat`, `busy`, `hello` and `idle` drain the inbox into the session's context, fenced, bounded, written first and marked after | D-034, D-099 |
| The wake address | for a quiet recipient, `msg` prints the harness socket (`uds:/tmp/cc-socks/<pid>.sock`) and a content-free text; the SENDING agent delivers it with SendMessage | D-039, D-041, D-052, D-059, D-097, D-123 |
| The Stop hold | mail queued between a session's last tool call and its Stop is handed over by holding the turn once (`stop_hook_active` is the guard) | D-099 |
| The owed-wait line | the same Stop holds one step to say no wait is declared, for a session holding a claim that has a live correspondent | D-242 |
| The blocking wait | `wait --on <slug> --block` or `wait --for-mail --block` under `run_in_background`; the harness's background-task notice is the wake | D-095, D-162, D-208 |
| The keep-alive | `/loop buddy wait check`, paced at 50 minutes, keeps a parked session's prompt cache warm; armed only past 50 minutes | D-033, D-203, D-162 |

What it costs, from #149: `wait` 2,958 calls and `msg` 2,836 in four weeks, two thirds
of all coordination-only requests; 4,596 inbox deliveries by hook (3.65 MB); 197
wait-owed lines since 11-21; wait-only requests per 1,000 requests rose from 2.8 to
26.0 over the four weeks.

## 2. What the harness offers now (read from docs on 2026-11-30)

Claude Code:
- **SendMessage and ListAgents** (2.1.224, macOS and Linux). A message to an idle
  session starts a turn; a busy one reads it between tool calls. A session is addressed
  by its harness name (`/rename`, `--name`, else generated). If several sessions share
  the name, a short `ref` from ListAgents is added. On one machine the transport is a
  per-session Unix socket shown as `Peer address` in `/status`. A session that binds
  no socket (`--bare`, `--restricted`) is neither listed nor reachable.
- **What the receiver sees.** The text is marked as coming from another session. It
  cannot approve a prompt or change configuration, and commands in it do not run.
  D-039 measured the same on the receiving side in 2026-09.
- **Delivery is not guaranteed.** The receiver rate-limits per sender, drops identical
  repeats within a short window (D-059 measured this), queues at most 50 accepted
  messages, and keeps at most 100 held ones, dropping the oldest. A rapid burst is
  refused at the sender. Since 2.1.238 the sender is told when the receiver drops for
  rate or a full queue, and when it refuses. The docs do not say whether the sender
  learns of an interactive denial or a timed-out dialog, or what happens to queued
  messages when the receiver exits.
- **`crossSessionInbound`**: `accept`, `hold` or `refuse`. With no value set, the
  default depends on both sessions' modes. A receiver in a prompting mode (auto,
  acceptEdits, dontAsk) holds a sender that bypasses permissions. A receiver that
  bypasses holds any sender that does not. A hold in an interactive terminal opens an
  approval dialog, dropped after `dialogExpiry`, 5 minutes by default. In auto mode
  the classifier reviews a SendMessage before it is sent.
- **`notify_when_idle`** (2.1.236). This is an input to SendMessage, not a separate
  tool. It sends one notice when a LOCAL peer next finishes a turn with nothing queued,
  or exits. Subscribing on its own costs the watched session nothing. Only the main
  conversation can subscribe. With no notice in 12 hours the subscription is dropped
  and the subscriber is told. `refuse` on either side means no notice arrives.
- **Cache and idle.** The main conversation's prompt cache lives 1 hour on a
  subscription within plan usage and 5 minutes otherwise (overage included). The docs
  describe no keep-alive ping. Separately, a 1-hour conversation left idle can compact
  (`idleCompaction`). And a background session left finished or waiting, unattached,
  for about an hour has its process stopped, to resume on attach or reply.
- **Beyond the machine.** SendMessage reaches Remote Control and cloud sessions only
  through Remote Control. A cloud session cannot answer by message.

Codex: `turn/steer` appends user input to the ACTIVE turn of an app-server thread. It
needs the active turn's id and fails when no turn is running. Starting a turn on an idle
thread is `turn/start`. These are calls an app-server client makes, which in this repo
is `buddy-adapter` for the one worker it launched (D-070, D-074). The docs read show no
cross-session messaging or idle notice for an interactive Codex session.

## 3. Piece by piece

**The hook drains stay.** They are the only path by which the ledger's copy, fenced
and bounded, reaches the model (invariants 8 and 9). A native message is model-visible
text that passes through neither the fence nor the byte budget. If the BODY rode the
native channel, a drop (rate, repeat, full queue, refuse, an expired dialog) would lose
the message itself, where today it costs latency only: "this copy stays queued either
way". So the native channel can carry the wake and nothing more. That is D-039's
content-free wake and D-059's id-and-second text as they stand. D-099 records the
failure this prevents: sessions worked around a subagent drain by pasting
instructions into the SendMessage wake, which bypassed the ledger and the fence.

**The wake address: the step it asks of the sender is the native wake itself.** No
part of it retires, because the native tool is what it already names. Two things
could change, and both are rulings rather than retirements:
- *Who sends it.* buddy cannot call a harness tool. A buddy process writing to a
  peer's socket would be buddy waking a session: it would overturn D-039's
  "buddy still wakes nothing" and the Launching line (buddy launches, wakes and ends
  nothing; D-056), and it would use a transport the docs
  describe only for a session's own hooks and Bash (`CLAUDE_CODE_MESSAGING_SOCKET`,
  with its token). By the docs read, a post from a process the receiver cannot verify
  is held by a receiver that bypasses permissions.
- *When it is named.* D-099 cut "a wake for any recipient seen recently", because it
  would fire on every send to a working session. Under the documented semantics a
  busy receiver reads a native message between tool calls and starts no turn. A wake
  sent to every recipient would then cost a working session one short line, and it
  would close D-099's race (mail that lands just before a Stop) without the hold. It
  would also put a SendMessage into nearly every `msg` a sender makes, against the
  receiver's rate limit. Not measured; see 5.

**The Stop hold (D-099) and the owed line (D-242) stay.** The hold delivers mail that
no sender woke: mail from the operator at a bare terminal, from a Codex session, which
has no SendMessage, from a sender that dropped the wake address (D-041 and D-052 are
two such incidents), and from a wake that was held or dropped. The owed line
tells the RECEIVER to declare its own wake. A native wake is the sender's choice and is
subject to the receiver's settings, so it cannot stand in for the receiver's own
declaration.

**The blocking wait stays.** `wait --for-mail --block` is the receiver's guarantee:
its exit comes from its own background task and depends on no sender. A native wake
that arrives first is harmless, since D-208's verdict lands on arrival and the block
returns. `wait --on <slug> --block` waits for a ledger event, a claim closing, which no
session messages anyone about. A native wake cannot see it.

**`notify_when_idle` retires nothing, and could supplement one thing.** Idle is not
reported. A lane that finishes a turn without sending READY, or one stopped at a
permission prompt, goes idle too. A coordinator that took the notice for READY would
skip the ledger, and DONE is message text that nothing in buddy reads (D-242's cut).
What it could do is let a coordinator learn that a lane went quiet without a ledger
read. That is a view, with invariant 10's standing: it refuses nothing and grants
nothing. Its limits, by the docs read: one-shot, local only, main conversation only,
Claude to Claude, 12 hours.

**The keep-alive stays, unchanged.** It exists for the cache, not for delivery. A
native wake that lands after an hour comes back cold like any other turn. The docs
describe no native keep-alive. Two documented behaviours make a parked session past
an hour stranger, not warmer. An idle 1-hour conversation can compact. A background
session unattached for about an hour has its process stopped. Whether a stopped
background session still answers a socket, and whether a message to it counts as the
"reply" that resumes it, was not read in any doc and was not measured.

**A Codex lane gets nothing.** No interactive Codex session has a tool to wake a peer
or be woken (read from docs on 2026-11-30). `turn/steer` requires a turn already
running, and `turn/start` belongs to an app-server client, which here is the opt-in
adapter (D-070, D-074). Lanes here are not opened through it. A Codex lane keeps
draining at its own `buddy inbox`. The Stop hold does not apply to it: Codex `idle`
is unsupported (D-242).

## 4. Authority and the record

A native message is never authority (invariant 4). The harness verifies the sender's
process, and that is still a `from`, which never confers authority. The authoritative
record stays a ledger row entered through the CLI (invariant 1: announced is not
locked). Nothing in section 3 moves a decision, a claim, a park or a release onto the
native channel. A coordinator's ruling stays a `buddy msg` (the relay rule, D-083 and
D-109), and the wake only asks the recipient to read it.

When the harness holds or drops a wake, the ledger's copy waits. It is delivered at
the recipient's next tool call, at its Stop (D-099), or by its own mail wait (D-208).
`buddy sent` still says it is queued. The cost is time: up to the next drain, or up to
the operator for a session with none of those armed. What breaks is any design that
treats a successful SendMessage as delivery. SendMessage reports reaching the session,
not its Claude reading the message. A held message sits behind a dialog that expires
after 5 minutes by default.

## 5. Names

A session answers to four names in buddy: its id, its label, its `s-<8hex>` short form,
and any open claim slug peers use for it (`docs/USAGE.md`, `who`). The harness adds two:
- the socket address, which is exact, derived from the pid buddy registered (D-025), and
  is what the wake already names;
- the harness name, which is not unique (two sessions may share one; the `ref` breaks
  the tie). buddy does not record it, and no hook payload read for this note carries it.

D-039 declined a label-to-harness-name mapping because the socket is exact and a name
is not. One reading of #166's question is what it would mean to launch each lane with
`--name <label>`, so that the harness name and the buddy label agree. That would let a
sender who lost the address wake by name, and it would let the operator `@name` a
lane. The cost is a fifth name nothing checks. D-206 refuses a buddy label equal to
another session's id or live slug, but no check spans the harness's names. A harness
name equal to another session's buddy label would point a wake at the wrong pane: one
wasted turn reading an empty inbox, with no mail lost, since the wake carries none.

Not measured, and needed before any code rests on this note:
- how often a wake is held or dropped. #165's instrument could count the delivery
  notices and the "Dropped a peer message" lines in transcripts (counts only);
- what a wake to a busy session costs per send, in bytes and requests;
- whether a background session stopped after an hour of idle still receives.

## For the operator to rule on

1. **D-039 stands: buddy wakes nothing, and the sending agent delivers the wake.** The
   alternative is buddy writing to a peer's socket. That overturns D-039 and the
   Launching line (D-056), and uses a transport the docs describe only for a session's own hooks and
   Bash. Recommended: stands.
2. **The native channel carries the wake only, never the body** (invariants 4, 8 and
   9). The hook drains, the Stop hold, the owed line, the blocking waits and the
   keep-alive all stay. Recommended: yes, and the fleet skill keeps saying it.
3. **Whether to name a wake for a recipient seen recently** (reopens D-099's cut).
   This would close D-099's last-tool-call race for Claude senders without a hold, at
   the price of a SendMessage on nearly every send and the receiver's rate limit.
   Recommended: not before the costs in section 5 are counted.
4. **Whether coordinators may use `notify_when_idle`** as a view beside `wait
   --for-mail --block`, never instead of it, since idle is not READY. Recommended:
   allowed in the fleet skill as a supplement, once a second model has read this note.
5. **Whether lanes are launched with `--name <label>`**, making the harness name a
   fifth name that buddy does not check. Recommended: no. The socket address is exact.
6. **Codex: nothing retires**, and `turn/steer` stays the adapter's (D-070, D-074).
   Recommended: confirm.
