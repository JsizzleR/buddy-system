# PostToolUse: what the two buddy hook lines cost per tool call, and a trial

Status: research note, 2026-12-01, for issue #164 (lite). Nothing is changed: no
settings file, README wiring, code or decision entry. Section 6 is a **proposal for the
operator**: a recommendation and a trial. The decision comes after the operator's trial.

**Where the facts come from.** The installed hook lines are read from
`~/.claude/settings.json` (read-only). Each was run here exactly as spelled there,
through `sh -c` with a hook payload on stdin, the way Claude Code runs a shell-form hook.
Claude Code and Codex were not launched. Claude Code facts come from its hooks page
(`code.claude.com/docs/en/hooks`, read whole and quoted verbatim on 2026-12-01; the page
gives no date or version note for `if`, `PostToolBatch` or `async`), against the
installed 2.1.333. Call counts come from this repository's own transcripts under
`~/.claude/projects/` (the main checkout's directory and every directory named for it
plus `-`): the 262 main-thread transcripts on disk, last written 2026-11-02..12-01, and
their 377 subagent transcripts. Only keys, types, tool names, message ids, timestamps
and Claude Code's own hook `durationMs` were read, never message text. The scripts are
scratch (section 8 gives their method), not committed.

## 1. What runs on every tool call today

```
PostToolUse  matcher "*"  [ -x "$HOME/bin/buddy" ] && "$HOME/bin/buddy" beat 2>/dev/null; exit 0
PostToolUse  matcher "*"  [ -x "$HOME/bin/buddylist" ] && "$HOME/bin/buddylist" alert 2>/dev/null; exit 0
```

Both lines match one event, so Claude Code starts them together: "When an event fires,
its matching hooks run in parallel" (hooks page, "Hook handler fields"). Each is shell
form ("`sh -c` on macOS and Linux", "Exec form and shell form"). Counted with a logging
`git` shim first on `PATH`, one tool call starts **6 processes**: `sh` and `buddy`, plus
the one `git rev-parse` that finds the ledger (a non-repository directory costs the
same, since it takes that call to prove there is no repository); `sh` and `buddylist`,
plus its own `git rev-parse` (it reads the ledger for the session's slugs). The `[ -x ]`
test is a shell builtin.

What each line does on that call. **`beat`** (`internal/cli/cli.go` `cmdBeat`):
- releases a foreground Bash call's memory-slot booking, or marks it detached if the
  call moved to the background (D-238, D-251). `PostToolUseFailure` on `Bash` runs the
  same verb for a failed call.
- the heartbeat: seen, claim renewal, the process binding.
- the dirty path a write tool named (invariant 10: attribution only from a tool call
  naming a path).
- the context footprint from the transcript tail, and a browser call (D-134).
- the authority and LANDED notices, and **the inbox drain** (D-099: written, then marked
  delivered, under the write lock; a subagent's call drains nothing).

**`alert`** (`cmd/buddylist` `runAlert`) asks the chat daemon, with a 750 ms bound, what
has named this session, prints counts and seqs only (invariant 8), and acks the cursor
after the write.

## 2. Measured cost per call

Each arm is run 300 times back to back after 5 discarded (warm), and its first run
before any loop. The table gives medians in ms, with p90 and p99. CPU is user plus sys
of every process the line started, from `getrusage(RUSAGE_CHILDREN)`. The binaries
are 15.6 MB (`buddy`) and 21.1 MB (`buddylist`). `beat` runs against a **throwaway
repository and ledger** under a fake session id: never a real ledger, inbox or claim.
Its memory release only read `~/.buddy/mem/bookings.json`, since no row names the fake
id. `alert` runs as **this session** (its own id, cwd and environment), which is the
call its own PostToolUse already makes.

| arm | first | warm median | p90 | p99 | CPU ms | git |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| floor: `sh -c 'exit 0'` | 4.2 | 3.8 | 4.1 | 4.4 | 2.4 | 0 |
| `beat`, not a repository | 20.4 | 20.3 | 21.2 | 25.0 | 17.7 | 1 |
| `beat`, ledger, unknown session | 23.2 | 22.1 | 23.1 | 24.1 | 19.4 | 1 |
| `beat`, live session, `Read` of a file | 35.2 | 22.7 | 23.8 | 26.7 | 20.0 | 1 (2 first) |
| `beat`, live session, `Bash` | 22.3 | 22.7 | 23.8 | 25.2 | 20.0 | 1 |
| `alert`, this session | 24.7 | 25.0 | 26.3 | 28.3 | 21.1 | 1 |
| **both, started together** | | **25.5** | 26.5 | 28.0 | **40.3** | 2 |

**Spaced, the cadence a session has.** Six runs of each arm, one every 20 s:

| arm | median | max | CPU ms | git |
| --- | ---: | ---: | ---: | ---: |
| `beat`, live session, `Read` | 35.5 | 36.6 | 30.8 | 2 |
| `alert` | 25.4 | 31.4 | 21.7 | 1 |
| both, started together | 35.2 | 38.4 | 52.1 | 3 |

The second `git` is `beat`'s dirty-path scan, a `git status` that may only retract rows
(invariant 10; `internal/cli/dirty.go`). It runs at most once every 15 s per session and
worktree (`DirtyScanEvery`), and only on a call that names a path. Edit, Write and Read
are about 10% of calls here (section 3). So a Bash call, 83% of them, costs the warm
figure, and a path call after a quiet spell costs about 35 ms and 7 processes.

Max RSS (`/usr/bin/time -l`) was 14.9 MB for `beat` and 19.8 MB for `alert`.

**In place, on the real ledgers.** Claude Code records a `hook_success` attachment with
`durationMs`. Here every `beat` record is of a call that printed something. In this
repository's main transcripts that is 791 `beat` calls that delivered a notice or mail (`alert` printed none). Those
calls ran median **24 ms**, p90 51, p99 208, max 4,811; 13 of the 791 were over the
100 ms budget. These are the calls that printed: a mail drain, which takes the write
lock (D-099), or a notice alone, which does not. So they are the slow arm, not a sample
of every call. A silent call is not recorded.

So the two lines cost the session about **25 ms of wall time per tool call**, the
slower of the two since they run in parallel (`alert` is the slower by about 2.3 ms).
They cost **about 40 ms of CPU and 6 processes**, or about 35 ms, 52 ms and 7 on a path
call that scans. Against a model request of seconds, that is well inside the 100 ms
budget.

## 3. How many calls

One tool call fires PostToolUse once. A call inside a subagent fires the parent's
configured hooks with the parent's `session_id` (D-099; the hooks page, "Hook
locations": "When a subagent calls a tool, tool events such as `PreToolUse` and
`PostToolUse` fire the same configured hooks as in the main conversation"). A *batch*
is the tool calls of one assistant message (one `message.id`), which is the unit
`PostToolBatch` would fire on.

| | sessions | calls | per session median (p10, p90, max) | batches | calls per batch |
| --- | ---: | ---: | --- | ---: | ---: |
| main threads | 262 | 27,660 | 100 (45, 171, 245) | 24,898 | 1.111 |
| subagents | 377 | 12,026 | 27 (11, 61, 121) | 10,364 | 1.160 |

- By tool, main threads: Bash 83.1%, Edit/Write 7.3%, other 5.7%, Read/Grep/Glob/LSP
  2.5%, Agent 1.4%, MCP 1 call. Subagents: Bash 80.8%. 30.3% of all calls are
  subagents'.
- Batch sizes, main: 22,846 single calls, 1,681 pairs, 210 triples, 161 of four or more.
- Rate: 28 calls an hour over the main transcripts' summed first-to-last spans (idle
  time included), 236 an hour in subagents.
- Machine-wide (every project, the same hooks): 130,391 main and 57,167 subagent calls.

At section 2's figures, this repository's 39,686 calls cost about 17 minutes of
session wall time (39,686 × 25.5 ms) and 27 minutes of CPU (× 40.3 ms), over 238,000
processes, across a month. A median main session pays about 2.6 s of wall time.

## 4. What the hooks page says about the three levers

**`if`** ("Common fields"): "Permission rule syntax to filter when this hook runs, such as
`"Bash(git *)"` or `"Edit(*.ts)"` … Only evaluated on `PreToolUse`, `PostToolUse`,
`PostToolUseFailure`, `PermissionRequest`, `PermissionDenied`, and
`PreSkillShellCommand`." "The `if` field holds exactly one permission rule. There is no
`&&`, `||`, or list syntax". On no match, the hook "would never run, avoiding the process
spawn overhead" ("How a hook resolves"). "Because the `if` filter is best-effort, use the
permission system rather than a hook to enforce a hard allow or deny" ("How `if` patterns
match Bash commands"): a command it cannot split runs the hook regardless.

**`PostToolBatch`** ("PostToolBatch"): "Runs once after every tool call in a batch has
resolved, before Claude Code sends the next request to the model. … There is no matcher
for this event." Its input is `tool_calls`, an array of `tool_name`, `tool_input`,
`tool_use_id`, `tool_response`. Its "`tool_response` contains the same content the model
receives in the corresponding `tool_result` block. The value is a serialized string or
content-block array", unlike PostToolUse's "structured `Output` object". It can return
`additionalContext`, and `decision: "block"` "stops the agentic loop". The page does not
say whether a subagent's batch fires it, or with which ids: "Hook locations" names
"tool events such as `PreToolUse` and `PostToolUse`".

**`async: true`** ("Run hooks in the background"): "Async hooks can't block or control
Claude's behavior". "After the background process exits, Claude Code delivers the
`additionalContext` and `systemMessage` fields … to Claude on the next conversation
turn". Under "Limitations": "If the session is idle, the response waits until the next
user interaction" and "Each execution creates a separate background process". "Once an
async hook is running in the background, Claude Code doesn't enforce `timeout` on it."
With `-p`, "Claude Code kills any async hook still running at teardown".

## 5. Each option: what it saves, and what it would skip or delay

| option | saves | skips or delays |
| --- | --- | --- |
| A. `if` on `beat` | at most the calls it excludes | see below: not adopted |
| B. `beat` on `PostToolBatch` | 10.0% of main-thread starts (27,660 → 24,898), 13.8% of subagents' | a successful heavy Bash call's release, D-251's read, dirty paths; mail and the D-099 guard unverified |
| C. `async: true` on `beat` | about 0.5 ms per call while `alert` stays synchronous (25.5 → 25.0); with D as well, the whole 25.5 ms; processes unchanged | **the operator's mail past the Stop** (below) |
| D. `async: true` on `alert` | **about 2.8 ms per call** (25.5 → 22.7: the pair's wall minus `beat`'s); processes unchanged | the alert arrives a turn late; nothing else |
| E. no change | 0 | nothing |

**A. `if`** can only narrow, by one rule per handler. Narrowing by tool name is already
the matcher's job, so what `if` adds is a filter on the call's arguments. `beat` does
read arguments: the command and `run_in_background` for the booking, and the path for
the dirty row. But its heartbeat and drain run on every call whatever the arguments,
so no rule leaves out a call `beat` has nothing to do for. `alert` reads no argument.
- Even by tool, `beat` has work on every one: the release on Bash (83%), dirty paths
  on Edit and Write (7.3%), the browser record on MCP tools, and seen and the drain on
  all.
- Dropping the rest (Read and the like 2.5%, Agent 1.4%, other 5.7%) saves at most
  about 10% of `beat`'s starts.
- In exchange, mail on those calls waits for the next call or the Stop.

Not adopted for either line.

**B. `PostToolBatch`** fires once per message, and 92% of messages here hold one call,
so it saves about a tenth. Moving `beat` there unchanged breaks four things:
- **The booking.** The payload has no top-level `tool_input`, so `memIsShell` (it
  reads `tool_input.command`) is false and `releaseMem` returns. A heavy foreground
  Bash call that succeeds inside 90 s then keeps its booking for the rest of its fade
  instead of dropping it when it returns. That is D-238's choice 2 failure ("a re-run
  that fits was refused") moved from failed calls to successful ones. A light command
  books nothing. A failed call keeps its PostToolUseFailure release. A booking past
  90 s already weighs nothing.
- **D-251.** The batch's `tool_response` is the serialized string the model sees, so
  `movedToBackground` cannot read `backgroundTaskId` from it.
- **Dirty paths and the browser record** need the per-call payload.
- **Mail.** `beat` writes `hookEventName: "PostToolUse"` (`writeHookContext`'s
  argument at the `beat` call site). Whether Claude Code delivers a PostToolBatch hook's
  context under another event's name is **not measured**; if it drops it, the mail is
  marked delivered and never seen. And the page does not say a subagent's batch carries
  `agent_id`, the marker D-099's guard reads, so a subagent's batch could drain the
  parent's mail into the subagent. Supporting it would take code that reads
  `tool_calls`, a per-event envelope, and a measured payload, all for 10%.

**C. `async` on `beat`** saves the most and breaks the most. `beat` marks mail
delivered once its write succeeds (D-099). Async, that write lands in Claude Code's
pending output, delivered "on the next conversation turn". Take a lane's usual close:
it messages its coordinator, then stops. If the last tool call's async `beat` drained
the coordinator's reply, the Stop hook's `StopTurn` finds nothing queued and marks the
session idle. The reply then waits for "the next user interaction". That re-opens
D-099 finding B (mail stranded between the last tool call and the Stop) with the mail
already marked delivered, so `buddy sent` reports a recorded delivery. A `-p` session that ends
before its next turn never delivers what an async `beat` has already marked. Unbounded timeouts let a beat that is
waiting on the write lock stay alive past its turn. The release still happens,
milliseconds later, or fades if killed. Rejected: nothing that can delay the drain is
free (#164).

**D. `async` on `alert`** touches neither half of the safety story. Invariant 2 holds
more strongly, since an async hook cannot cost the tool call anything. Invariant 8 holds
too: the text is unchanged. The cursor is acked after the write, as now. What changes is
when the alert reaches the model: "on the next conversation turn" instead of beside this
tool result. The page does not define whether a mid-loop request counts as that turn;
that is what the trial measures. An idle session gets nothing until it acts, as today,
because the alert runs only on PostToolUse. A `-p` teardown can drop an alert that was
written but not delivered. The room row stays in the journal for `chat_read`, since the
alert is a pointer. The saving is small, about 2.8 ms of a 25.5 ms call: `beat` is
almost as slow, and the two already overlap.

## 6. Recommendation and trial (a proposal for the operator)

**Recommendation.** Keep `beat` as wired: synchronous, PostToolUse `*`, no `if`, plus
PostToolUseFailure `Bash`. It costs about 23 ms and 3 processes a call, a quarter of the
budget (about 35 ms and 4 on a path call that scans). Every lever that makes it cheaper
either skips or delays a booking's release or the operator's mail (B, C), or saves
about a tenth of its starts (A, B). For `alert`, change
nothing unless the operator wants the 2.8 ms. If they do, D is the only option here that
saves wall time without touching the ledger half. The decision entry would record
section 2's figures either way, and README's wiring changes only if D is adopted.

**Trial of D (optional; the operator's to run).** On one machine, for one run, change one
`PostToolUse` entry in `~/.claude/settings.json` and leave `beat`'s untouched:

```json
{"type": "command",
 "command": "[ -x \"$HOME/bin/buddylist\" ] && \"$HOME/bin/buddylist\" alert 2>/dev/null; exit 0",
 "timeout": 10, "async": true,
 "statusMessage": "buddylist: addressed-message alert"}
```

What to measure, in order:
1. **The alert still reaches the model, and when.** In a session working through tool
   calls, post a room line naming its claim slug (`chat_send`). Count, from its
   transcript (keys and types only), the PostToolUse `hook_additional_context`
   attachment the alert produces, and how many model requests after the post it lands.
   Today it rides the next tool result. Pass: it arrives in the same agentic loop, not
   only after the next user prompt. Repeat with a session that is idle when the line is
   posted: expected, as today, nothing until it acts.
2. **No process left behind.** Async hooks get no timeout. After the run,
   `LC_ALL=C ps -axo pid,etime,command | grep -c '[b]uddylist alert'` is 0. Only each
   daemon round trip is bounded, at 750 ms: the alerts request, then one ack per room
   reported. Nothing bounds the process as a whole once it is async.
3. **The saving.** Re-run section 8's bench. The session's per-call wait becomes `beat`'s
   arm, and the difference is not separable from model latency inside a session, so
   this is computed, not observed.
4. **Nothing else moved.** `buddy sent` and the `beat` attachment counts per session are
   unchanged, and so are `sh scripts/overhead-report.sh`'s hook-text rows (table F).

**The done-check that would hold the chosen wiring.** Today `install.sh` reports
`buddy beat` wired wherever its grep finds the token (D-238: "install.sh's grep finds
`buddy beat` on any event"; `scripts/wire-hooks.py`: a token found anywhere "is present:
never added"). So a hand-edited `"async": true` or `if` on `beat` would read as wired.
Proposed, whichever way the operator rules: the install report reads `beat`'s
PostToolUse entry and names one carrying `async`, `asyncRewake` or `if`, or a matcher
other than `*`, as **custom, not verified**, with its reason (mail held past the Stop,
D-099; a booking not released, D-238). This is how it already reports the Agent-model
and issue-author hooks: `install.sh`'s `hook_report` reads "an if rule narrows when it
runs" and "async" as custom. A `scripts/check-install.sh` case would plant each shape and expect the line,
beside README's own entry reading **wired** as the positive control. If D is adopted,
the same case pins `async: true` on `alert`'s line and its absence on `beat`'s, and
README's wiring block and `wire-hooks.py`'s table spell the alert line with it.

## 7. Not measured here

- Whether Claude Code delivers context from a PostToolBatch hook whose output names
  `PostToolUse` as its event, and whether a subagent's batch fires PostToolBatch with
  `agent_id` (B). Each needs a live payload, which needs a settings change and a launch:
  the operator's.
- When "the next conversation turn" falls for an async PostToolUse hook in a running
  agentic loop (D's trial, item 1).
- Cold start from an empty page cache: `purge` needs root. "First" in section 2 is each
  arm's first run in this process tree, and the spaced runs are the realistic cadence.
- A ledger the size of the real one under `beat`'s bench. The throwaway ledger is small.
  The in-place durations (791 drains on the real ledgers) bound that arm instead.
- PreToolUse's `buddy gate` on Edit, Write and Bash calls, and the other projects'
  hooks: outside #164.

## 8. Method, for a re-run

- **Bench.** Make a throwaway directory. `git init` a repository in it, `$HOME/bin/buddy
  init` there, and register a fake session with a `SessionStart` payload piped to
  `buddy hello`, with `CLAUDE_CODE_SESSION_ID` set to the same fake id and `BUDDY_LABEL`
  unset. Write a 4 MB synthetic transcript ending in one assistant usage line, and name
  it in the payloads. For each arm, start `sh -c '<the settings line>'` with a
  PostToolUse payload on stdin, from the arm's cwd. Time with `time.perf_counter` and
  `getrusage(RUSAGE_CHILDREN)` deltas. Put `PATH=<shim>:$PATH` with a `git` that
  appends a line to a log before it `exec`s the real one. For the pair, write and close
  both stdins before reading either.
- **Counts.** For each JSONL line whose `type` is `assistant`, take every
  `message.content[]` block whose `type` is `tool_use`: one call, grouped by
  `message.id` into batches.
- **In place.** Take `attachment` records whose `type` starts with `hook` and whose
  `hookEvent` is `PostToolUse`. Classify the recorded command by the words `buddy` and
  `beat` (it is stored abbreviated), and read `durationMs`.
