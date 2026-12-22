package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/JsizzleR/buddy-system/internal/store"
)

// idlewait.go — what the Stop hook records when the turn's reply is not on
// disk yet, and busy's re-read that picks it up (D-060, issue #52).
//
// WHAT WAS WRONG. `idle` reads the turn's final usage record from the
// transcript to date the idle mark, fence it to this incarnation (D-016, #11)
// and record the footprint the roster and the handoff note print (D-015,
// D-020, D-055). The harness has not written that record yet when Stop runs.
// Measured on 2.1.283 in an interactive Haiku lane, from the hook process's
// own start: the reply lands at 96.2 ms (p50), 98.0 (p90), 108.3 (max), n=20,
// in a tight cluster that looks like a write-behind flush — and `idle` itself
// is done by 26 ms (p50; 46 max). So `idle` read the PREVIOUS request. In a
// prose-only session that is the previous turn, and three things followed:
// the footprint and the handoff note lagged a whole turn (a first turn got
// none); `idle N` counted from the previous request, not from the turn that
// had just ended; and after a revival the previous request is the
// predecessor's, so the fence refused the revived session's first Stop and it
// reported no idle mark at all.
//
// WHAT THIS DOES. readTurn says, from the file itself, whether the reply has
// landed: a prompt or tool result newer than the newest usage record is still
// waiting for its answer (transcript.go). Landed — rare at Stop, the normal
// case for a hand-run or late hook — everything is dated and fenced by the
// reply, exactly as before. Pending — the normal case — no footprint is
// recorded (the reply on disk is the previous request's, and the ledger
// already has it or a newer one), the idle mark is dated by the write, and it
// is fenced by the pending record: this turn's own prompt or tool result,
// which a revived session's first turn passes and a Stop delayed across a bye
// and a hello still fails. The footprint of the turn that ended is then
// recorded by the next hook that can see it: busy, at the prompt that opens
// the following turn (measured: the reply was on disk for 7 of 7 prompts a
// human or a separate message started, and 3 of 4 a queued message started
// within 150 ms of the Stop), or the next beat.
//
// WHAT THE ROSTER SHOWS BETWEEN TURNS. A prose session's footprint (`prompt
// N`, and D-020's `cache 1h hot/cold` clock) is therefore normally one turn
// old while it rests — the observation busy made at the START of the turn that
// just ended — and older when that busy lost the queued-prompt race. It
// always carries its own request's time, never a fabricated "now". The error
// runs in the conservative direction for the cache clock: the real last
// request is newer than the observed one, so the roster can call a warm cache
// colder than it is, and never a cold one warm.
//
// CONSIDERED AND CUT. A bounded wait in `idle` for the reply: inside the
// hook's 100 ms budget (CLAUDE.md), a wait that ends 85 ms after process start
// caught 1 of the 20 measured; catching 19 of 20 takes ~110 ms of waiting, a
// ~120 ms hook, on every Stop, to record a number the next prompt records
// anyway. Waiting in a detached process instead: a writer racing the next
// turn's beat and busy is a new class of bug for the same number. Reading the
// Stop payload: its `last_assistant_message` is the reply's TEXT, a string
// with no usage in it, and buddy reads no message text by rule. Guessing
// freshness from the clock ("a reply more than N seconds old is stale"): the
// file says it exactly.

// sampleOfUsage is one usage record as the ledger stores it. The window is the
// operator's declaration, else what THIS hook's payload reported, else 0: the
// store keeps what it already had for the same request, and says nothing for a
// newer one (RecordContext).
func sampleOfUsage(u usageSample, h hookInput, env Env) store.ContextSample {
	window := declaredWindow(env.getenv(EnvContextWindow))
	if window == 0 {
		window = reportedWindow(h)
	}
	return store.ContextSample{
		Observed: nowOf(env), TurnAt: u.At, Model: u.Model, Effort: u.Effort,
		Prompt: u.Prompt, CacheRead: u.CacheRead, CacheWrite: u.CacheWrite,
		Output: u.Output, Window: window,
		Cache5m: u.Cache5m, Cache1h: u.Cache1h, TierAt: u.TierAt,
		HandoffAt: declaredWindow(env.getenv(EnvHandoffAt)),
	}
}

// recordTurnEnd is the Stop hook's whole write: the footprint and base of the
// turn that just ended, and the idle mark, under the fences described above.
// withBase is false in a fleet (D-191): no base is sampled there.
func recordTurnEnd(st *store.Store, h hookInput, env Env, withBase bool) error {
	r := readTurn(h.TranscriptPath, h.PromptID)
	if r.superseded {
		// This Stop's turn is on disk behind a newer prompt: the session has
		// begun another turn — a queued prompt whose busy may already have
		// run, or a successor incarnation after a bye and a hello, whose
		// pending prompt the time fence alone would have admitted (Codex code
		// pass). Late, so it records nothing: not a footprint, not a base, not
		// "idle" for a session that is working.
		return nil
	}
	since, fence := sampleTurn(st, h, env, r, withBase)
	return stopTurn(st, h, env, since, fence)
}

// sampleTurn is the Stop's footprint and base for the turn r read, each
// fenced by the incarnation st holds, and the since and fence its idle mark
// takes. Split from recordTurnEnd for a session on both ledgers (D-193): one
// transcript read, a sample in each ledger against that ledger's own
// incarnation, then one Stop for both (stopBoth).
func sampleTurn(st *store.Store, h hookInput, env Env, r turnRead, withBase bool) (since, fence time.Time) {
	switch {
	case r.pendingAt.IsZero() && r.ok:
		// The reply is on disk. THE SAMPLE IS FENCED BY THE TURN'S TIME, the
		// fence MarkIdle applies too. The transcript is read BEFORE the
		// identity here — the reverse of beat's order — so a Stop that sampled
		// incarnation I's turn, then lost its session to a bye and a revival,
		// stamped the NEW incarnation J with I's footprint and cache tier:
		// RecordContext checks only that J is current, and it is (Codex design
		// pass, D-033). A turn that ended before J registered cannot be J's.
		since, fence = r.u.At, r.u.At
		if si, known, err := st.SessionByID(h.SessionID); err == nil && known && si.Live() && !r.u.At.Before(si.Started) {
			_ = st.RecordContext(h.SessionID, si.Incarnation, sampleOfUsage(r.u, h, env))
			// THE BASE (D-038): the commit this session's tree was on as the
			// turn ended, under the same fence as the footprint. Here and not
			// on beat, which forks no git by design. Best effort: a HEAD that
			// cannot be read records nothing, and the previous base keeps its
			// own age.
			if sha := baseOf(h.Cwd, withBase); sha != "" {
				_ = st.RecordBase(h.SessionID, si.Incarnation, sha, r.u.At)
			}
		}
	case !r.pendingAt.IsZero():
		// The reply is not written yet. The newest usage record is the
		// PREVIOUS request's, so it is recorded as nothing: not as this turn's
		// footprint, and not as this turn's end. The mark is dated by the
		// write (a zero since) and fenced by the pending record, the one thing
		// on disk that is this turn's own. The base is this turn's HEAD
		// whatever the reply says, so it is recorded, dated by the observation
		// and behind the same fence.
		fence = r.pendingAt
		if si, known, err := st.SessionByID(h.SessionID); err == nil && known && si.Live() && !fence.Before(si.Started) {
			if sha := baseOf(h.Cwd, withBase); sha != "" {
				_ = st.RecordBase(h.SessionID, si.Incarnation, sha, nowOf(env))
			}
		}
	}
	// Neither: nothing readable, and the mark is written unfenced and dated by
	// the write, as it was before issue #11.
	return since, fence
}

// idleBoth is the Stop for a session on both ledgers (D-193): one read of the
// transcript, the footprint in each ledger (the base in the home only: the
// fleet keeps none, D-191), then stopBoth. A fleet that did not open is
// today's Stop on the home, exactly.
func idleBoth(st *store.Store, fb *fleetBeside, h hookInput, env Env) error {
	if !fb.ok() {
		return recordTurnEnd(st, h, env, true)
	}
	r := readTurn(h.TranscriptPath, h.PromptID)
	if r.superseded {
		return nil
	}
	since, fence := sampleTurn(st, h, env, r, true)
	sampleTurn(fb.st, h, env, r, false)
	return stopBoth(st, fb, h, env, since, fence)
}

// stopLead opens a Stop's held-open turn. It is buddy's own line, ahead of
// the inbox block the header marks as peer text.
const stopLead = "BUDDY: mail reached you as this turn ended, so the Stop hook kept the turn open to hand it over (D-099). Act on it if it asks for something; otherwise end the turn.\n"

// stopTurn is the idle mark, or the mail that would have been stranded
// behind it (D-099, amending D-016 and D-039).
//
// WHAT WAS WRONG. A lane's pattern is "msg the orchestrator, stop": the reply
// lands seconds after the lane's last tool call and before or at its Stop.
// msg saw "last seen 4s ago", named no wake (a session seen recently drains
// on its own), and the Stop then marked the session idle with the mail still
// queued. Nothing runs a tool at a prompt, so it sat there: six confirmed
// stalls of 6 to 75 minutes on one fleet (one: msg at 20:13:20.7, the
// target's last tool call 20:13:13, its turn ended 20:13:21.9).
//
// WHAT THIS DOES. In ONE transaction with the idle mark (store.StopTurn), the
// Stop looks for queued mail. If there is any, it is drained by beat's rules
// (bound, fence, write first and mark after) into a Stop `decision: block`
// whose reason is the mail, so the turn goes on one more step with it, and
// the session is not marked idle, since it is not resting. Otherwise idle is
// recorded exactly as before. One transaction is what closes the race from
// the other side: a msg whose insert commits first is seen here, and one that
// commits after finds the idle mark when it re-reads it (cmdMsg), and names
// the wake.
//
// NEVER TWICE IN A ROW: a turn a Stop hook already continued says so
// (stop_hook_active) and is marked idle with its mail queued, so a peer
// writing in a loop cannot keep a session from resting. RESIDUAL (Codex code
// pass): mail queued during such a continued turn, after its last tool call,
// is stranded as before D-099 — msg saw no idle mark and this Stop may not
// hold the turn again. Closing it needs a second hold (overturning "never
// twice in a row") or the time of the last hold (a schema change); mail sent
// after this Stop's idle mark is woken by msg. Never for a subagent (cmdIdle
// returns first), never for adapter mail (Undelivered excludes it). This is
// not inferring busy (D-016): the mark is withheld because the hook itself
// is continuing the turn.
//
// AND THE OWED-MAIL LINE (D-242, owedLine): a session that holds a claim, has
// exchanged mail with a live peer and has no wait that can still wake it is
// told so, between stopLead and the mail in a held turn (its bytes off the
// drain's room), or in a turn held for it alone after the idle mark. Same
// guard: never on stop_hook_active.
//
// CONSIDERED AND CUT. Delivering the mail as additionalContext on Stop: the
// documentation says the conversation continues for that too, but whether it
// sets stop_hook_active on the next Stop is unmeasured, and the loop guard
// rests on it; `decision: block` is documented to.
func stopTurn(st *store.Store, h hookInput, env Env, since, fence time.Time) error {
	owed := ""
	if !h.StopHookActive {
		owed = owedLine(env, h.SessionID, st, h.BackgroundTasks)
	}
	return stopTurnOwed(st, h, env, since, fence, owed)
}

// stopTurnOwed is stopTurn with its owed-mail line already judged: stopBoth's
// fallback, when the fleet's transaction never began, passes the line it read
// over BOTH ledgers, so a fleet wait still silences it (Fable cross-check:
// re-judged on the home alone, a pending `buddy fleet wait --for-mail` was
// ignored and the turn held).
func stopTurnOwed(st *store.Store, h hookInput, env Env, since, fence time.Time, owed string) error {
	label := ""
	if si, known, err := st.SessionByID(h.SessionID); err == nil && known {
		label = si.Label
	}
	now := nowOf(env)
	var deliverErr error
	out, err := st.StopTurn(h.SessionID, label, since, fence, !h.StopHookActive, func(msgs []store.InboxMsg) ([]int64, error) {
		shown := beatDrain(msgs, len(stopLead)+len(owed), now)
		if len(shown) == 0 {
			return nil, nil
		}
		var b strings.Builder
		b.WriteString(stopLead)
		b.WriteString(owed)
		ids := writeInbox(&b, shown, now)
		enc, err := json.Marshal(map[string]any{"decision": "block", "reason": b.String()})
		if err == nil {
			_, err = env.Stdout.Write(append(enc, '\n'))
		}
		if err != nil {
			deliverErr = err
			return nil, err
		}
		return ids, nil
	})
	if deliverErr != nil {
		// The write failed, so nothing was marked and the turn is not held:
		// the session IS resting, with its mail queued. Record that, so the
		// next msg names the wake, rather than leave no idle mark at all.
		_ = st.MarkIdle(h.SessionID, since, fence)
	}
	if err == nil && out == store.StopIdle && owed != "" {
		holdOwed(env, owed)
	}
	return err
}

// owedHint is the Stop's owed-mail line (D-242), ahead of any mail in a held
// turn's reason, or the whole reason of a turn held for it alone. %s is the
// wait verb: `buddy wait`, or `buddy fleet wait` when only the fleet owes.
// It names no peer, label or count, so nothing in it is untrusted.
//
// THE ORDER OF ITS SENTENCES IS MEASURED (D-262, #185). The line used to name
// the mail wait first and the session's own running job last, in a
// parenthesis. In the week of 2026-11-30, 151 of 175 holds went to sessions
// that coordinate nobody, and after 141 of those (93%) the next turn was
// opened by the session's OWN background job or subagent: the case the
// parenthesis covered. 53 of the 151 armed a wait anyway, and a wait armed
// under work is later cleared or replaced under its running block, whose exit
// 4 the harness reports like any other: 60 turns opened that way, 47 of them
// did nothing. So the job comes first and outright, then ONE wait. Mail sent
// to a session resting on its job still reaches it: `msg` names the wake to
// its sender (D-039), and the job's notice opens a turn whose calls, or whose
// Stop (D-099), drain it.
//
// Its first sentence, through "wakes nothing", is kept to the byte:
// scripts/overhead-report.py counts the hold by it (HOOK_KINDS, wait-owed),
// and a reworded one would empty F and V4 for every week after, reading as
// the change having worked (TestOwedHintFitsTheStopBudget holds it).
const owedHint = owedLead + " A background job or subagent of yours still running will wake you, and that turn takes your mail: arm nothing, end the turn. Otherwise arm ONE wait, then end the turn: `%[1]s --for-mail --block` under run_in_background, or `%[1]s --until 2h` if idle on purpose (D-242).\n"

// owedLead is the first sentence both forms open with: one literal, so the
// report's count cannot miss the coordinator's.
const owedLead = "BUDDY: you hold a claim and a live peer has exchanged mail with you this session, but no wait is declared, so a reply sent while you rest wakes nothing."

// owedHintCoordinator is the line for a holder of the coordination claim
// (issue #193, D-263 amended). D-263 keeps the line firing for a coordinator
// while its own job runs, because a lane's READY must not wait out a tier, and
// then printed owedHint, whose second sentence says such a job needs no wait
// and to arm nothing. Coordinators did as the text said: about 85 replies of
// "my job will wake me, no mail wait" across 15 coordinator sessions of one
// fleet (2026-12-08..14), one handing it on as a rule. So this form says the
// opposite for that case, and names the mail wait alone: a timer silences the
// line and leaves the READY where it was.
const owedHintCoordinator = owedLead + " You hold the coordination claim, so arm ONE mail wait now, then end the turn, even with a job or subagent of yours still running: its notice comes when it ends, not when a lane's mail does. `%[1]s --for-mail --block` under run_in_background (D-242, D-263).\n"

// owedLine is owedHint for a session on st alone, or "" when it is not owed
// mail or a wait can still wake it. Its Stop's fence is StopTurn's: the line
// is printed only on an outcome that admitted the turn.
//
// WHY AT THE STOP AND HOLDING THE TURN (the operator's word, 2026-11-21
// ~05:45Z, on design #2050). Stop text reaches the model only by continuing
// the turn: additionalContext on Stop continues it too (D-099's cut), and a
// systemMessage reaches only the operator. Bounded: never on
// stop_hook_active (the caller), so at most one step per turn end; any
// declared wait silences it, `--until 2h` included. CUT: SessionStart (the
// turn ends long after it), status and who (a view read on demand never
// reaches a resting session), and the line on msg's result alone, which
// misses a coordinator that reads a READY and sends nothing: the incident's
// shape.
func owedLine(env Env, id string, st *store.Store, tasks json.RawMessage) string {
	return owedOf(env, id, st, nil, tasks).line(true, false)
}

// owedState is what the owed-mail line rests on, read once before a Stop's
// transactions: which ledger owes, and whether the line may print at all.
// The fences are applied after (line): a ledger whose fence refused this
// Stop (a late predecessor's turn) must not make the line by its own owing
// (Codex code pass: a fleet registration newer than the turn, with a claim
// and mail, held a turn the home alone admitted, naming `buddy fleet wait`).
type owedState struct {
	home, fleet bool // the ledger owes (OwesMail)
	// quiet: a read failed or a live wait is declared in EITHER ledger (a
	// mail wait only while its block runs, when the Stop's input can say:
	// waitWillWake), or the session's own running subagent or job will wake
	// it (subagentWillWake, jobWillWake), so the line never prints. A wait
	// silences whatever the fence: the safe direction for a view.
	quiet bool
	// coordinator: the session holds the coordination claim (coordinates), so
	// its own job does not silence the line and the words are its own form.
	coordinator bool
}

// owedOf reads both halves (fleet nil for a session on one ledger). Owes are
// read first; the waits only when something owes. Every read error answers
// quiet: a hint that cannot be judged is not printed, and the Stop is exactly
// D-099's (invariant 2's chat-hook register: a view never costs the hook).
// The job sample is read last, only for a session the line would otherwise
// be printed to, and the other way round: it silences only on a positive
// reading (jobWillWake). tasks is the Stop input's background_tasks, raw: two
// questions are asked of it (mailBlockOf, subagentWillWake), and a caller
// without one passes nil, which answers both as before either was asked.
func owedOf(env Env, id string, st, fleet *store.Store, tasks json.RawMessage) owedState {
	return owedRead(env, id, st, fleet, tasks, mailBlockOf(tasks))
}

// owedRead is owedOf with the block already read: a Stop reads it from its
// list (mailBlockOf), and msg, which has none, passes taskNoList (#218).
func owedRead(env Env, id string, st, fleet *store.Store, tasks json.RawMessage, block taskRead) owedState {
	now := nowOf(env)
	var o owedState
	var err error
	if o.home, err = st.OwesMail(id); err != nil {
		return owedState{quiet: true}
	}
	if fleet != nil {
		if o.fleet, err = fleet.OwesMail(id); err != nil {
			return owedState{quiet: true}
		}
	}
	if !o.home && !o.fleet {
		return o
	}
	for _, s := range []*store.Store{st, fleet} {
		if s == nil {
			continue
		}
		w, armed, err := s.ArmedWait(id, now)
		if err != nil || (armed && waitWillWake(w, block)) || openMailBlocked(w, block, now) {
			return owedState{quiet: true}
		}
	}
	// Read once: the answer that keeps the line for a coordinator is the one
	// that picks its words (#193), so the two cannot disagree.
	o.coordinator = coordinates(id, st, fleet)
	if !o.coordinator && (subagentWillWake(tasks) || jobWillWake(env, id, st)) {
		return owedState{quiet: true}
	}
	return o
}

// openMailBlocked reports that this ledger still holds the session's mail
// wait OPEN, whatever its verdict, while the Stop's list names a running
// mail block: the block has not polled yet, and its exit will wake the
// session (#217, D-276).
//
// WHAT WAS WRONG. Mail drained inside a turn (beat, or the Stop's D-099
// hold) lands the wait at once, but its block sees that only at its next
// poll, up to waitBlockPoll later. A Stop in that gap read no PENDING wait
// (ArmedWait), told the session to arm ONE now (a coordinator: "even with
// a job ... still running"), and the new declaration made the old block
// exit 4 REPLACED: a notice that woke a coordinator for nothing, more than
// once on 2026-12-17. A LANDED or EXPIRED row stays open until the block's
// poll closes it, and the block exits in that same poll.
//
// ONLY WITH AN OPEN MAIL ROW IN THIS LEDGER (Codex code pass). A first cut
// silenced the line on any running block, and a block another repository's
// wait runs under the same session silenced a ledger that holds no wait at
// all: mail there lands nothing, and the session slept to that block's
// deadline. With no open row here the line is judged as before D-276. OPEN:
// a `wait check` that closes a landed row before its block polls leaves the
// gap D-276 closes (the skill says not to re-arm while a block runs); and,
// as for waitWillWake, a match by text.
//
// AND AT A SEND (#218). msg has no list (taskNoList), and judged the open
// landed row as no wait: a coordinator that drained its mail and answered a
// lane in the same turn, inside the block's poll, read "no wait declared ...
// run `buddy wait --for-mail --block`", re-declared, and the running block
// exited 4: the wake D-276 removed at the Stop, back at the send. An open
// mail row that LANDED now silences the send's clause, as a PENDING one
// already did there (waitWillWake); the Stop, which reads the list, judges
// again at the turn's end and holds where the block is gone. Only LANDED
// (Codex code pass): an EXPIRED row left open by a wait with no block is a
// session that needs telling, and a block over one exits at its own poll
// anyway. A Stop with no list to read (taskUnknown) is judged as before.
func openMailBlocked(w store.Wait, tasks taskRead, now time.Time) bool {
	if !w.IsMail() || w.Decl == "" {
		return false
	}
	return tasks == taskMailBlock || (tasks == taskNoList && w.Verdict(now) == store.WaitLanded)
}

// taskRead is what a Claude Stop's `background_tasks` says about the
// session's mail wait (mailBlockOf).
type taskRead int

const (
	// taskUnknown: no list to read (the key missing or null, a value that is
	// not a list of objects, a shell entry whose status or command is not a
	// string; a Codex Stop). Today's answer. msg has its own: taskNoList.
	taskUnknown taskRead = iota
	// taskNoMailBlock: a list, `[]` included, naming no running mail wait.
	taskNoMailBlock
	// taskMailBlock: a running shell task whose command is a mail wait's block.
	taskMailBlock
	// taskNoList: the caller has no Stop input at all (msg's owedAtSend): an
	// open mail row may have a block running, and only the Stop can see it.
	taskNoList
)

// waitWillWake reports that a PENDING wait can still wake the session, so it
// silences the owed-mail line (D-261 R3, amending D-242 clause 3).
//
// WHAT WAS WRONG. D-242's Recorded open 4: a mail wait whose blocking process
// died, or that was declared without `--block`, stays PENDING in the ledger,
// and the line stayed silent while nothing would wake the session for a reply
// until the deadline (up to 12 h). D-261 made it reachable: a `--bg` lane
// resumed by attach keeps its incarnation and its pending wait row, while the
// block died with its process. D-261 measured the Stop input (Claude Code
// 2.1.333): `background_tasks` lists a running run_in_background shell as
// {type "shell", status "running", command}, the command the call gave; once
// the wait exited, the next Stop's list was `[]` (a finished task is not
// listed).
//
// MAIL WAITS ONLY. A claim wait (`--on`) declared with no block and kept by
// `/loop buddy wait check` is the core skill's own park past 50 minutes, and
// a timer is how a session idles on purpose (D-242): both stay as they were,
// whatever the list says. A mail wait counts as dead only on a list that
// was read and names no running block (taskNoMailBlock); a list that cannot
// be read answers as before D-261, and a valid `[]` is an observation, the
// dead block's own shape (both reads of D-261, the operator's ruling).
//
// WHY THE LIST, AND NOT D-263's SAMPLE, FOR THIS QUESTION. The sample
// (ownShells) names pids and ages and reads no command, so it cannot tell the
// wait's block from a test run, and before this change owedOf answered quiet
// on the pending wait before the sample was read at all. The list names the
// command. Each answers one question, never the same one: the list, whether
// the declared mail wait's block is running; the sample (jobWillWake, read
// after), whether ANOTHER job of the session's will wake it. A dead mail wait
// under a running test is therefore still quiet for a session that
// coordinates nobody, by the sample, as a session with no wait is (D-263);
// and so is one under a running subagent, by subagentWillWake (#194).
//
// OPEN. The command was seen at 41 characters only: whether a long one is
// truncated is unmeasured, hence isMailBlock's two tokens; one cut before
// `--for-mail` reads as no block, and the line prints. A match by text: a shell that only prints the words
// passes (quiet: today's answer), and a script that runs the wait under
// another name does not (the line prints, and re-declaring replaces the
// running block: one wake for nothing, D-262). A block on the other ledger's
// verb (`buddy wait` for a fleet mail wait) also passes.
func waitWillWake(w store.Wait, tasks taskRead) bool {
	return !w.IsMail() || tasks != taskNoMailBlock
}

// mailBlockOf reads a Claude Stop's `background_tasks` for a running mail
// wait's block. Its commands are tested here and never printed or kept: the
// task text is the session's own call, and no task text reaches any output.
func mailBlockOf(raw json.RawMessage) taskRead {
	if t := bytes.TrimSpace(raw); len(t) == 0 || bytes.Equal(t, []byte("null")) {
		return taskUnknown
	}
	var tasks []map[string]json.RawMessage
	if json.Unmarshal(raw, &tasks) != nil {
		return taskUnknown
	}
	read := taskNoMailBlock
	for _, t := range tasks {
		typ, ok := jsonString(t["type"])
		if !ok {
			return taskUnknown
		}
		if typ != "shell" {
			continue
		}
		status, sok := jsonString(t["status"])
		command, cok := jsonString(t["command"])
		if !sok || !cok {
			return taskUnknown
		}
		if status == "running" && isMailBlock(command) {
			read = taskMailBlock
		}
	}
	return read
}

// subagentWillWake reports that a subagent of the session's own is running and
// its notice will open the next turn, so a lane's owed-mail line has nothing
// to add (#194, amending D-263, whose sample sees shells and so kept the line
// for "a session with only a subagent running").
//
// WHAT WAS WRONG. The line fired at every Stop of a lane resting on its
// subagents, up to 54 times in one session, each a held turn near 300k.
//
// MEASURED (2026-12-15, Claude Code 2.1.347, one `claude -p` run): a running
// background Agent call is listed as {type "subagent", status "running",
// agent_type} with no command; its notice opened a turn, and that turn's Stop
// listed `[]`. An interactive or `--bg` session was not measured.
//
// ONLY ON A POSITIVE READING, failing toward telling, as jobWillWake does:
// those two strings exactly. A list mailBlockOf cannot read, a subagent entry
// anywhere in it whose status is not a string,
// another status and another `type` (a workflow, a teammate, a monitor: their
// shapes and their notices are unmeasured) all answer false, and the line is
// judged as before. No minimum age: the list holds the session's tasks, not
// the hook's own shells that jobMinAge exists for.
//
// NEVER ASKED FOR A COORDINATOR (owedOf), for jobWillWake's reason. The
// entry's description is the session's own text: read past, never printed.
//
// OPEN: a subagent that never ends reads as one that will wake the session.
func subagentWillWake(raw json.RawMessage) bool {
	if mailBlockOf(raw) == taskUnknown {
		return false
	}
	var tasks []map[string]json.RawMessage
	_ = json.Unmarshal(raw, &tasks) // mailBlockOf has just decoded it
	running := false
	for _, t := range tasks {
		if typ, _ := jsonString(t["type"]); typ != "subagent" {
			continue
		}
		status, ok := jsonString(t["status"])
		if !ok {
			return false
		}
		running = running || status == "running"
	}
	return running
}

// jsonString is a raw value that is a JSON string, and false for anything
// else: absent, null, or another type. rawString's "" cannot tell those from
// an empty string, and json.Unmarshal reads null into a string without error
// (Codex code pass: `"command":null` and an entry with no `type` read as a
// list naming no block, and held the turn, where condition 3 keeps today's).
func jsonString(r json.RawMessage) (string, bool) {
	t := bytes.TrimSpace(r)
	if len(t) == 0 || t[0] != '"' {
		return "", false
	}
	var s string
	return s, json.Unmarshal(t, &s) == nil
}

// isMailBlock is the spelling of a mail wait's block: `buddy wait` or `buddy
// fleet wait` (which the Stop names when only the fleet owes) with
// `--for-mail`. A block declared without `--for-mail` would have replaced the
// mail wait, so it is not that wait. `--block` is not required: a mail wait
// declared without it returns as it declares, so a RUNNING one is the block,
// and a command cut short before its tail still reads as one (self-review:
// requiring it turned D-261's open truncation into a hold).
//
// Words are compared, not bytes: the shell splits `buddy  wait` or a tab the
// same way (Codex code pass: a doubled space read as no block and held a
// coordinator, whom the job sample never silences).
func isMailBlock(command string) bool {
	c := strings.Join(strings.Fields(command), " ")
	return (strings.Contains(c, "buddy wait") || strings.Contains(c, "buddy fleet wait")) &&
		strings.Contains(c, "--for-mail")
}

// jobMinAge is how old a shell must be to count as the session's running job
// (D-263). The Stop hook's own shell is in the sample's self chain, but the
// harness runs a Stop's other hooks, an async hook and the status line as
// shells under the same process, each a few to a hundred milliseconds old
// (CLAUDE.md's 100 ms hook budget). Every measured job was older: 1.4 s at
// the least of 124 at their Stops, in the week of 2026-11-30.
const jobMinAge = time.Second

// jobWillWake reports that the session's own running job will open its next
// turn, so the owed-wait line would only tell it what its notice will do
// (D-263, amending D-242). Measured: in the week of 2026-11-30, 141 of the
// 151 holds that went to sessions coordinating nobody were followed by a
// turn that session's own job or subagent opened, and a background Bash was
// running at the Stop in 137 of them; that job's notice opens a turn whose
// hooks drain the mail, and a msg sent before it names the wake (D-039: the
// idle mark is written either way).
//
// ONLY ON A POSITIVE READING, failing toward telling: true only when the
// sample of the session's own registered harness process (ownShells, the
// JOBS line's reading) names a shell at least jobMinAge old. A sample that
// cannot say (no registered process, a reused pid, an unreadable table or
// register), and no shell all answer false, and the line is judged as before.
// A subagent leaves no shell to see: the Stop's own list names it, and
// subagentWillWake reads that first.
//
// NEVER ASKED FOR A COORDINATOR (owedOf, coordinates). A session holding the coordination claim (D-101:
// a scope under .buddy/slot/orc-, in either ledger) keeps the line: that is
// D-242's incident (a coordinator that reads a READY and sends nothing), and
// there the line works (22 of 24 coordinators' holds that week armed a mail
// wait); a coordinator resting on a long tier would otherwise wait out the
// tier for a message (37.7 min the longest measured). A claim list that
// cannot be read counts as holding it. The coordinator's call (orc-19,
// 2026-12-01), not the operator's.
//
// OPEN (D-263): a shell that never ends (a server started in the background)
// reads as a job that will wake the session, and it does not; mail then waits
// for the wake msg names, or the session's next turn.
func jobWillWake(env Env, id string, st *store.Store) bool {
	si, known, err := st.SessionByID(id)
	if err != nil || !known || !si.Live() {
		return false
	}
	shells, _, why := ownShells(env, st, si)
	if why != "" {
		return false
	}
	now := nowOf(env)
	for _, sh := range shells {
		if now.Sub(time.UnixMicro(sh.Born)) >= jobMinAge {
			return true
		}
	}
	return false
}

// coordinates is THE coordinator test of the owed-mail line: id holds the
// coordination claim in either ledger (fleet nil for a session on one). It
// decides both that the session's own job does not silence the line (D-263)
// and which words the line and msg's clause use (#193).
func coordinates(id string, st, fleet *store.Store) bool {
	for _, s := range []*store.Store{st, fleet} {
		if s != nil && holdsCoordination(s, id) {
			return true
		}
	}
	return false
}

// coordinationSlot is the prefix of the coordination claim's scope (D-101:
// `.buddy/slot/orc-<project>`).
const coordinationSlot = ".buddy/slot/orc-"

// holdsCoordination reports that id holds an open claim on a coordination
// slot, or that st's claims could not be read (the answer that keeps the
// line). Compared under store.Fold (invariant 13): `.buddy/slot/ORC-x` is the
// same slot on this case-insensitive volume (Codex code pass).
func holdsCoordination(st *store.Store, id string) bool {
	claims, err := st.Claims(false)
	if err != nil {
		return true
	}
	for _, c := range claims {
		if c.Owner.SessionID != id {
			continue
		}
		for _, sc := range c.Scopes {
			if strings.HasPrefix(store.Fold(sc), store.Fold(coordinationSlot)) {
				return true
			}
		}
	}
	return false
}

// line is the owed-mail line over the ledgers whose fence admitted this
// Stop: owed if either admitted ledger owes; `buddy fleet wait` when only the
// fleet does, since a home mail wait does not wake on fleet mail.
func (o owedState) line(homeAdmitted, fleetAdmitted bool) string {
	if v := o.verb(homeAdmitted, fleetAdmitted); v != "" {
		return fmt.Sprintf(o.hint(), v)
	}
	return ""
}

// hint is the line's form for this session.
func (o owedState) hint() string {
	if o.coordinator {
		return owedHintCoordinator
	}
	return owedHint
}

// verb is the wait verb the line names, or "" when no line prints: the one
// judgement both the Stop's line and msg's clause (owedAtSend) print from.
func (o owedState) verb(homeAdmitted, fleetAdmitted bool) string {
	h, f := o.home && homeAdmitted, o.fleet && fleetAdmitted
	if o.quiet || (!h && !f) {
		return ""
	}
	if !h {
		return "buddy fleet wait"
	}
	return "buddy wait"
}

// owedSendNote is msg's clause when the Stop would hold for owedHint (D-247).
// %s is owedState.verb's. Short on purpose: D-244 had just cut this line's
// bytes, and the Stop's full line stays the backstop with its alternatives.
//
// "ends your turn" and "working on, arm nothing" are D-262's (#185). The
// clause said "in this same response" outright, and a lane reads it on its
// STARTED: a mail wait armed there runs under the lane's work and has to be
// cleared to say DONE, which exits the running block 4 and wakes the lane it
// just finished (17 turns opened on a mail block's exit 4 in the week of
// 2026-11-30, in sessions that coordinate nobody). A session that works on
// needs no wait: its own tool calls drain its mail.
const owedSendNote = "no wait declared: if this response ends your turn to rest for a reply, run `%s --for-mail --block` under run_in_background in it; working on, arm nothing (D-247)"

// owedSendNoteCoordinator is the clause for a holder of the coordination claim
// (#193). "To rest for a reply" reads, with a tier of its own running, as "not
// you: you rest on the job", and the Stop that follows then holds the turn for
// the wait this clause exists to have declared already.
const owedSendNoteCoordinator = "no wait declared: if this response ends your turn, a job of yours running or not, run `%s --for-mail --block` under run_in_background in it; working on, arm nothing (D-247)"

// owedAtSend is the owed-mail line's condition judged as a send returns
// (D-247, amending D-242): the clause naming the verb the Stop would name if
// the session ended its turn now, or "". The session declares the wait in the response it is
// already writing, so the Stop finds nothing to hold.
//
// WHY. #149/#152: wait-only requests per 1,000 rose from 2.8 to 26.0 in four
// weeks of November, and D-242's hold fired 197 times in nine days, each a
// held turn followed by a request that only declared the wait. msg is where
// clause 2 usually comes true, so its result line is read in the same turn.
//
// THE SAME PREDICATE, OVER THE SAME LEDGERS. owedOf, never a second copy: the
// Stop opens openSessionLedger(cwd) and the fleet beside it (cmdIdle,
// besideOf), judges the session on both, and on a fleet that did not open
// judges the home alone (idleBoth). So does this. A plain msg sent on that
// home already (st, rc); `buddy fleet msg` (env.fleetOnly) sent on the fleet,
// so the home is opened here as the Stop would, and so it is when git's local
// environment is still set (below). Fences are the Stop's alone
// (a late predecessor's turn): a send is the live incarnation's own act, so
// both ledgers count as admitted; stop_hook_active is the hold's loop guard,
// not owing, so a turn a Stop already continued is still told (its Stop is
// silent: D-242's Recorded open (1)). A send has no Stop input, so a mail
// wait whose block is gone silences the clause as before D-261 R3 and only
// the Stop's line catches it (no list: taskNoList), and so does an open mail
// row whose verdict is in, its block not yet polled (#218, openMailBlocked). For the same reason a
// lane whose subagent runs is still told here what its Stop will not say
// (#194), the one case where the two differ that way. Left so: no ledger row
// names a subagent, and the clause is conditional ("to rest for a reply").
// Judged AFTER the insert: the send is usually what makes clause 2 true. Every read or open error prints nothing,
// as at the Stop.
//
// NEVER UNDER CODEX: its `idle` is unsupported, so no Stop holds and a line
// promising one would be false. A subagent's msg cannot be told from its
// parent's here (the environment is the parent's); a subagent is not a lane
// and sends no mail (D-103).
//
// CUT. A copy on stderr beside the wake's (D-097): a sender that drops stdout
// is the one the Stop still catches. Replacing the Stop's hold: D-242's cut
// stands (a coordinator that reads a READY and sends nothing never sees this).
func owedAtSend(st *store.Store, rc repoContext, env Env) string {
	if env.getenv(EnvCodexThread) != "" || env.getenv(EnvHarness) == "codex" {
		return ""
	}
	id, _, err := environmentSession(env)
	if err != nil || id == "" {
		return ""
	}
	home, hrc := st, rc
	if env.fleetOnly || gitEnvLeft() {
		// The Stop discovers its home from the filesystem with git's local
		// environment unset (Run scrubs every hook verb, D-137). A plain msg
		// was scrubbed only under BUDDY_FLEET, and `buddy fleet` never is, so
		// a GIT_DIR still set here could name another repository's ledger
		// (Codex code pass: a timer there silenced the clause, and the Stop
		// in the working directory's repository held). Reopened as the Stop
		// opens it.
		defer scrubHookGitEnv()()
		e := env
		e.fleetOnly = false
		h, r, err := openSessionLedger(env.Cwd, e)
		if err != nil {
			return ""
		}
		defer h.Close()
		home, hrc = h, r
	}
	var fleet *store.Store
	if fb := besideOf(home, hrc, env); fb.ok() {
		defer fb.close()
		fleet = fb.st
	}
	o := owedRead(env, id, home, fleet, nil, taskNoList)
	v := o.verb(true, true)
	if v == "" {
		return ""
	}
	if o.coordinator {
		return fmt.Sprintf(owedSendNoteCoordinator, v)
	}
	return fmt.Sprintf(owedSendNote, v)
}

// gitEnvLeft reports a variable scrubHookGitEnv unsets still set in this
// process: the verb's ledger was found through it, and may not be the Stop's.
func gitEnvLeft() bool {
	for _, k := range hookGitEnv {
		if _, ok := os.LookupEnv(k); ok {
			return true
		}
	}
	return false
}

// reserve is the bytes a Stop's drain leaves for the line before the fences
// say which verb prints: the session's own form with the longer verb, whenever
// any can.
func (o owedState) reserve() int {
	if o.quiet || (!o.home && !o.fleet) {
		return 0
	}
	return len(fmt.Sprintf(o.hint(), "buddy fleet wait"))
}

// holdOwed holds a turn that took no mail for owedHint alone: the idle mark
// is already written, exactly as without it, and the held step's first tool
// call's beat retracts it (a msg in between names a wake: one redundant short
// turn, D-208's accepted cost). A failed write is dropped: the session rests
// as it would have, which is the failure a hint may cost.
func holdOwed(env Env, line string) {
	if enc, err := json.Marshal(map[string]any{"decision": "block", "reason": line}); err == nil {
		_, _ = env.Stdout.Write(append(enc, '\n'))
	}
}

// resampleFootprint is busy's read of the transcript before it answers the
// handoff question (D-055). By the time a turn-opening prompt runs, the
// previous turn's reply has usually landed, so the note sees the turn that
// just ended rather than the one before it, and a prose-only session's
// footprint is recorded at all (above: the Stop that ended it could not). In
// the race — a queued prompt within ~100 ms of the Stop — it reads the
// previous request, which the ledger already holds, and RecordContext's
// newer-or-equal-turn rule makes that a no-op. The order is beat's: the
// identity was read before the transcript, so a revival in between drops the
// sample instead of stamping a successor. And the fence is idle's: a reply
// from before this incarnation registered is its predecessor's, and D-055
// decided a revived session is not told its predecessor's size — at its
// first prompt the newest reply on disk is exactly that.
func resampleFootprint(st *store.Store, h hookInput, me store.SessionInfo, known bool, env Env) {
	if !known || !me.Live() {
		return
	}
	if u, ok := lastUsage(h.TranscriptPath); ok && !u.At.Before(me.Started) {
		_ = st.RecordContext(h.SessionID, me.Incarnation, sampleOfUsage(u, h, env))
	}
}

// baseOf is headOf where a base is kept, and "" in a fleet (withBase false),
// which forks no git for it.
func baseOf(dir string, withBase bool) string {
	if !withBase {
		return ""
	}
	return headOf(dir)
}
