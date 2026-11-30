# The end-of-session tail and the handoff wrap-up: what those requests are

Status: RESEARCH, 2026-11-30, for #150 and #153 (definitions: #149). No verb, flag,
skill or hook changed with it; section 5 is for the operator to rule on. Written by the
`issue150` and `issue150-2` lanes (Opus 5.5, high effort) on base 99e6146, the run r1130a
tree that carries #165's `scripts/overhead-report.sh`.

Register: counts, token counts and fixed category names only, read from the developing
machine's Claude Code transcripts; no message, command or path text was read into this
note, and the instrument prints none (its self-test and `check-overhead-report.sh` plant
a sentinel in every new field). Every figure names its table; re-run them with

    sh scripts/overhead-report.sh > /tmp/oh.out     # every week; --weeks N for the newest N

and read the named table's rows for the weeks given. "Four weeks" is 11-02, 11-09, 11-16
and 11-23 (local-time Mondays; 11-30 and 10-26 are partial and left out), summed across
the weeks' rows: 112,489 main-thread requests, 23,782 M prompt tokens, 98.7% of them
cache reads (table A). The tail is #149's: requests after a session's last
Edit/Write/NotebookEdit/MultiEdit or `git commit`, keyed by the week of that last edit:
970 sessions and 3,176 M prompt tokens, 13.4% of the four weeks' prompt tokens (table K),
11,637 requests (table Q's rows, or M's buckets, summed). Shares below are of those tail
tokens unless they say otherwise.

## 1. What #165's instrument gained

New columns, none moving a number #149 published: run over the same transcripts, the base
99e6146 instrument's tables (A to N and SUMMARY) and this one's are identical for every
full week; only the all-weeks CAVEATS counts differ, as the open week 11-30 grew between
the runs, and two new caveat rows. Each is named in `overhead-report.py`'s DEFINITIONS
block:

- **turn and trigger.** Claude Code writes a `turnOrigin` on the user record that opens a
  turn (`human`, `peer`, `task_notification`, `scheduled`, ...), present from the oldest
  transcript kept. A request's trigger is its turn's: `operator-typed`;
  `peer:buddy-wake` (a cross-session message whose body is, whole, buddy's wake line,
  `internal/cli/wake.go`, in either clock form it has had: unmarked local time before
  2026-11-04, UTC marked `Z` after); `peer:session` (any other cross-session message);
  `peer:subagent-handback`; `task:wait`, `task:test`, `task:subagent`, `task:other` (a
  background job's notification, resolved through its `<tool-use-id>` to the call that
  started the job); `scheduled` (a ScheduleWakeup or `/loop` fire); `other`.
- **mail sender.** The class of each inbox line's `[sender]` slot read in the turn before
  the request (BUDDY MESSAGES hook text or a `buddy inbox` result): `operator`,
  `coordinator` (a label beginning `orc-`), `peer`, or `mixed`. The label is its holder's
  choice; `orc-` is a convention, so an integrator or a coordinator named otherwise counts
  as a peer.
- **act.** What a request does: the first of a fixed order among its calls (park, release,
  msg, wake delivery, wait, ScheduleWakeup, state note, test run, commit, edit, claim,
  inbox, look (`who`, `status`, `ls`, `sent`, ...), other buddy verbs, chat MCP, skill,
  other SendMessage, subagent, job control, git read, re-read (a Read of a path the
  session Read before), read (Read, Grep, Glob, `cat`/`sed`/`grep`/... in Bash), other
  Bash, other tool), `text-only` when it calls nothing. A request's act is its highest
  one: a request whose act is the wake delivery holds no park, release or msg, and may
  hold any later act's work.
- **coordination-only+wake**: #149's coordination-only, with a SendMessage carrying the
  wake line and a ScheduleWakeup call also counted as coordination.
- **park**: a `buddy release ... --in-run`; a session's READY turn is the turn holding its
  last park. **state note**: a write (tool or shell redirect/`tee`) to a path ending
  `-state.md` or a `*handoff*.md` file name, case-insensitive.

Tables P, P2, P3, Q, Q2, Q3, R, S, S2, T, T2, U, U2 and U3 carry them; the script's header
says what each holds.

## 2. #150: the tail

### 2.1 What precedes a tail request (table P, its turn's trigger)

| trigger | requests | share of tail tokens |
|---|---:|---:|
| task:other (a background job of the session's own, neither a wait nor a recognized test) | 4,656 | 40.3% |
| peer:buddy-wake | 3,053 | 26.7% |
| operator-typed | 1,029 | 8.3% |
| task:test | 918 | 7.9% |
| task:wait (a `buddy wait --block` landed) | 677 | 5.9% |
| peer:subagent-handback | 599 | 5.4% |
| scheduled | 633 | 4.9% |
| peer:session, task:subagent, other | 72 | 0.6% |

Per week the wake's share is 30.7%, 23.7%, 25.8%, 26.4%, and the wait's 3.4%, 1.7%,
7.0%, 22.5%: the wait landing took over part of the wake's job in the week of 11-23.
`task:other` is a job the test pattern does not know: `sh <script>` runs, builds and
tests behind wrappers (so `task:test` is a lower bound), background reads; P does not say
which of them it is.

**Whose mail (table P2).** 54.5% of tail requests (53.4% of tokens) had no inbox line in
their turn before them; 23.3% (23.4%) had a peer's, 20.0% (20.8%) a coordinator's, 2.1%
(2.5%) more than one class. No operator-sent inbox line was read in a tail turn outside a
mixed one: the operator's word arrives typed (operator-typed above).

**Hook text since the previous request (table P3).** None for 85.5% of tail requests; an
inbox delivery for 1,471 (12.9% of tokens); the handoff notice 100 (1.1%); a wait status
55, wait-owed 22, the authority line 18, a chat alert 16, the rest under 10 each.

### 2.2 What a tail request is (table Q, its act)

| act | requests | share of tail tokens |
|---|---:|---:|
| text-only (a reply or acknowledgement, no call) | 3,061 | 26.3% |
| `buddy msg` (a report) | 1,370 | 12.2% |
| read (Read, Grep, Glob, a reading shell command) | 1,307 | 11.2% |
| wake delivery (SendMessage of the wake line) | 1,017 | 9.1% |
| `buddy wait` | 1,037 | 8.5% |
| `buddy release` (not a park) | 807 | 7.2% |
| look (`who`, `status`, `ls`, `sent`, ...) | 599 | 5.4% |
| other tool | 580 | 4.7% |
| git read (`log`, `status`, `diff`, `show`, ...) | 400 | 3.2% |
| ScheduleWakeup | 336 | 2.7% |
| park (`release --in-run`) | 238 | 2.0% |
| other Bash | 220 | 1.7% |
| test run | 134 | 1.2% |
| inbox, other SendMessage, claim, state note, the rest | 528 | 4.8% |
| re-read | 3 | 0.0% |

Grouped: coordination (every buddy verb, wake delivery, ScheduleWakeup, chat, skill)
5,675 requests, 49.3% of tail tokens; text-only 26.3%; reading (read, git read, re-read)
14.4%; other work (edits, commits, the state note, other SendMessage, other Bash and
tools) 8.9%; a test run 1.2%. A re-read of the same file is not where the tail goes.

### 2.3 Does #149 understate coordination? Yes, by about half (table R)

| week | coordination-only, #149 | with wake and ScheduleWakeup | tail: #149 | tail: with them |
|---|---:|---:|---:|---:|
| 11-02 | 0.8% | 3.8% | 2.4% | 13.4% |
| 11-09 | 1.9% | 4.5% | 5.6% | 16.8% |
| 11-16 | 3.4% | 6.1% | 9.7% | 20.7% |
| 11-23 | 4.9% | 7.6% | 12.8% | 22.1% |

(Shares of the week's prompt tokens, and of its tail tokens; the tail's #149 column is
table M's `1-coord-only`.) Over four weeks the requests double, 2,743 to 5,541, and add
653 M prompt tokens, 2.7 points of the machine's prompt; in the tail they go 778 to 2,034.
3,347 wake deliveries and 789 ScheduleWakeup calls were made in main threads. In Q3,
2,818 requests (646 M tokens, 2.7% of all prompt tokens) have the wake delivery as their
act: 84% of the wakes sit in a request holding no park, release or msg, which may still
carry other work (a wait, a read) beside the wake. A ScheduleWakeup is counted whatever
it schedules, so the column is an upper bound by up to those 789 calls.

### 2.4 The READY turn and what follows it (tables S and S2)

Parks began in the week of 11-09. Over 11-09, 11-16 and 11-23 (82,346 requests, 17,015 M
prompt tokens), 244 sessions parked. Their READY turn (from the last park to the turn's
end) is 811 requests, a median of 3 and a p90 of 4 to 5, 202 M tokens (about 249k a
request); 653 of the 811 are READY acts (park, release, msg, wake, wait, closing text).

After the READY turn: 443 requests, 107 M tokens (0.63% of those weeks' prompt), in only
25 of the 244 sessions. Their turns: a buddy wake 250 (56.9 M), the session's own job
94, a wait landing 58, a subagent handback 27, another session 7, the operator 6. The
mail read in them: a peer's 288 (66.8 M), none 129 (32.9 M), a coordinator's 26 (6.8 M).

### 2.5 What a wake costs its recipient (tables T and T2)

Every main turn by its trigger, four weeks: 3,011 turns opened by a buddy wake, 13,685
requests, 3,196 M prompt tokens, 13.4% of the machine's prompt. Each such turn's first
request carried a median 228k to 250k prompt (per week; p90 313k to 335k) and the turn
ran a median of 3 requests; the mean cost is 3,196 M / 3,011 = about 1.06 M prompt tokens
a wake turn, nearly all cache reads (98.7% of all prompt, table A). These turns include
every coordinator woken by a lane's READY, which is the work, not overhead.

One message can wake a recipient twice: the SendMessage wake opens a turn, and a `buddy
wait --block` the recipient had open lands on the same mail and opens another. T2 counts
a wake turn and a wait-landing turn back to back, in either order (adjacent, not shown to
be one message): four weeks, 419 pairs whose second turns ran 1,739 requests and 397 M
prompt tokens (1.7% of the machine's prompt), and whose wake-side turns ran 403 M
(`wake_turn_prompt_tok`); 357 of the pairs, 1,547 second-turn requests and 350 M tokens
fall in 11-16 and 11-23, as waits on mail spread. That is a measured candidate, neither a
floor nor a ceiling: an adjacent pair may be two messages, and a double wake whose turns
are not adjacent is not counted.

## 3. #153: after the first handoff notice (tables U, U2, U3)

U uses #149's anchor (the first hook text of kind handoff-size) and N's weeks (the week
of the session's last request). Four weeks: 398 sessions, 10,474 requests, 3,717 M prompt
tokens after the notice (about 355k a request). The 2026-11-13 no-overrun rule split the
period, so the weeks of 11-16 and 11-23 are given alone: 129 sessions, 1,789 requests,
585 M tokens.

| phase (U2) | four weeks: requests, tokens share | 11-16 and 11-23: requests, tokens share |
|---|---:|---:|
| no state note in the session | 4,063, 38.3% | 347, 20.6% |
| to the first note (finishing the step) | 2,085, 19.3% | 249, 13.5% |
| from the first note write to the last | 1,719, 17.2% | 329, 18.2% |
| after the last note | 2,607, 25.3% | 864, 47.8% |

Sessions writing a note: 228 of 398 (105 of 129 after the rule). Median requests from the
notice to the note: 10, 3, 2, 1 by week; after the last note: 8, 7, 7, 9.

What they are, 11-16 and 11-23 (U2, by phase; shares of the phase's tokens):

- **to the note** (249): reading 45.7%, other work 29.3% (edits, commits, other Bash),
  a test run 10.6%, coordination 10.6%, text-only 3.8%. This is finishing the step in
  hand, as the rule asks.
- **the note** (329): requests whose act is the note 97 (29.1%; a note written beside a
  `buddy msg` counts as the msg), coordination 35.4%, text-only 17.6%, reading 11.3%,
  other work 5.3%. Sessions rewrite their note, and the requests between a first and a
  last write are counted here.
- **after the note** (864): coordination 58.5%, text-only 32.6%, reading 4.8%, other work
  3.9%, a test run 0.1%. Its acts: text-only 281, wake delivery 114, wait 107, msg 103,
  release 93, look 50, read 36, inbox 26. This is the report and the hand-on, and the
  replies to what comes back.
- **no note** (347): reading 30.9%, coordination 28.6%, text-only 21.2%, a test run
  10.4%, other work 8.9%.

What starts those turns (U3, 11-16 and 11-23): the session's own job 33.2%, a buddy wake
23.6%, a subagent handback 13.2%, the operator 10.8%, a wait landing 9.8%, a test 8.3%.

Since the rule, the longest phase is not the work or the note: it is the half of the
post-notice tokens after the note, 58.5% of it coordination and 32.6% replies.

## 4. Caveats

- A trigger is what opened the turn, not proof the request answers it; "after mail" is
  the same: it shows the mail was read first, not that it caused the request.
- `coordinator` is a sender label beginning `orc-`. Messages after a park are mostly
  `peer`-labeled (288 of 443 requests); who those senders are (an integrator lane, a
  second coordinator) is NOT MEASURED, since the note reads no label.
- A state note written by `cp`, an editor or a script is not seen; a file named
  `*handoff*.md` that is not a note is counted as one.
- The test-run patterns are a lower bound (#165's caveat), so `task:test` and the test act
  are too, and `task:other` is correspondingly high.
- Requests are main threads only (table L holds subagents); edge weeks are partial; a
  week of 11-23 in this repo alone is three sessions, so every figure is the machine's.
- Carried context, the fourth #149 definition, is not used here: every figure is a
  request's own prompt.

## 5. Proposal (for the operator to rule on)

Savings are against the counts above. Each ceiling assumes the change removes the
requests it targets and nothing else moves; where a figure is a measured candidate rather
than a ceiling, it says so.

**A. Count coordination with the wake (instrument only, no behavior).** Adopt table R's
coordination-only+wake beside #149's column in later audits, so a lever is not judged on
a measure that misses half of it: four weeks, 5,541 requests instead of 2,743, 6.1% of the
week's prompt tokens in 11-16 instead of 3.4%. Cost: none; it ships with this note.

**B. A one-step READY.** The READY turn is already short (median 3: park+msg, the wake
delivery, the closing text). A turn that makes a call is at least two requests (the call,
then the response to its result), so folding the park, the message and the wake into one
call saves at most the sum over READY turns of (requests - 2): 811 - 2 x 244 = 323
requests over three weeks (about 80 M tokens, 0.47%). The larger item in it is the wake
delivery as a request's act: 2,818 requests, 646 M tokens (2.7% of four weeks' prompt),
machine-wide. Two ways to take part of it, each a separate item the operator would brief:
  1. Skill wording only: send the wake delivery and the next call (the wait, the closing
     text) in the same response. Saves up to one request per wake: the 1,017 tail wake
     requests (287 M, 9.1% of tail tokens) bound it in the tail.
  2. Skip the wake when the recipient's `buddy wait --block` on mail is open and the
     message will land it: `buddy msg` already says so in its result. Saves the sender's
     wake request and, where both fired, the recipient's second turn: T2's measured
     candidate is 397 M tokens over four weeks (1.7%), 350 M of it in the last two. This
     touches what a sender is told to do (D-039, D-097), so it is its own decision.

**C. A coordinator's message to a lane that parked and said DONE: do not send it.** After
the READY turn, 443 requests (107 M tokens, 0.63% of three weeks' prompt) ran in 25 of 244
parked sessions; 250 of them were wake-opened. A rule "nothing is sent to a parked lane
but its close" saves at most those 107 M; the coordinator-labeled mail is 6.8 M of it,
peer-labeled 66.8 M and none 32.9 M. Recommended as a fleet-skill line, not a verb, and
small: this is not where the tail goes.

**D. `buddy msg` prints the recipient's last observed prompt size when it wakes one.** A
wake turn costs its recipient a mean of about 1.06 M prompt tokens (a median of 3
requests, its first at a median of about 235k), and wake turns are 13.4% of the
machine's prompt (3,196 M, four weeks). `buddy who` already shows the last observed
request's size; putting it on the wake line costs some 30 bytes a result. Its saving is
behavioral (a sender that holds or batches a wake to a large recipient) and NOT MEASURED;
if ruled in, table T's `peer:buddy-wake` row per week is the measure before and after.

**E. #153: a coordinator-assembled state note.** Since the rule, finishing the step and
writing the note are 578 of 1,789 post-notice requests (32.3%, 185 M tokens, two weeks);
the requests whose act is the note are 97 (30.9 M). If a lane at the notice finishes the
tool step, sends one message (past size, its tip) and stops, and the coordinator
assembles the successor's state from the ledger and git as resume.md already does after a
crash, the note phase (329 requests, 106 M) goes and part of the to-note reading may. The
larger phase, after the note (864 requests, 280 M, 47.8% of post-notice tokens), is the
report, hand-on and replies, so B and C are what shorten it; E alone does not. The
handoff size is not revisited.

Recommended order: A (done); B2 first of the rest, as the largest measured candidate (the
recipient's 397 M second turns, plus the share of the sender's 646 M wake requests that
went to a recipient with an open wait, which is NOT MEASURED); B1 and C as prose; D its
own item; E as a fleet-skill change with resume.md after B lands.
