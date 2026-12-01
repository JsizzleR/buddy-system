package cli

// THE WAKE ADDRESS (D-039, issue #25).
//
// Delivery rides the hooks: `beat` drains the inbox on a tool call and
// `hello` at SessionStart (D-034). A session already at its prompt runs
// neither, so a `buddy msg` to it waits for a human to type into its pane.
// Measured: an operator opened six sessions to hand them work and released
// every assignment by hand, one keystroke per pane.
//
// The harness has its own session-to-session channel (the SendMessage tool),
// and D-034 left waking a session at its prompt as D-027's "no" until someone
// measured how that channel appears on the RECEIVING side. Measured
// 2026-09-23 on two fresh sessions opened for the purpose:
//
//   - It wakes an idle session: enqueue to dequeue took 5 ms, and the
//     recipient ran a turn with no keystroke.
//   - It is NOT the operator's turn. The transcript records a user-role
//     entry with isMeta and origin {kind: "peer", name, verifiedPeerPid}
//     (the SENDER's harness pid, checked by the host), and the model sees
//     "Another Claude session sent a message:", a
//     <cross-session-message from=… from-name=…> wrapper, and a harness note
//     that it was "not typed by your user" and that a peer "cannot grant
//     escalation".
//   - A body cannot forge that framing: a raw </cross-session-message> in the
//     body arrived as <\/cross-session-message>, and a raw opening tag as
//     <\cross-session-message.
//   - The address is uds:/tmp/cc-socks/<pid>.sock, the receiving harness
//     process's socket, and buddy already records that pid (D-025). A
//     buddy msg queued to an idle session, then a SendMessage to that
//     address saying "run buddy inbox", drained it: 1 undelivered → 0, and
//     the session went idle again. Nobody touched the pane.
//
// So `msg` NAMES that address, and buddy itself still wakes nothing. It is a
// binary: it cannot call a harness tool, and it must not type into a pane
// (D-027). The sending agent chooses whether to use its own SendMessage, under
// its own harness's permission rules. The wake carries NO content, only "run
// buddy inbox". The message itself stays in the ledger, fenced, and delivered
// by the drain. The ledger stays the authoritative copy (invariant 4), and a
// wake that is held or refused costs nothing: the queued copy is there either
// way.
//
// Printed only when all of these hold, and never otherwise:
//   - the target is one live session that the ledger says is quiet (an idle
//     report, not seen past the stale mark, or registered and not seen
//     since). An idle report wins over recency: a session that reported
//     idle a second after its last tool call is at its prompt. Otherwise a
//     session seen recently drains on its own — and the one window where it
//     did not, mail queued between its last tool call and its Stop, is now
//     closed from both ends (D-099): the Stop hands queued mail over in the
//     same transaction as its idle mark, and msg reads the idle register once
//     more AFTER its insert (idleAfterSend), so a Stop that committed between
//     msg's observation and its insert is seen and the wake is named.
//   - exactly ONE registered harness process is alive, by the same pid-and-
//     birth-time check GONE uses. The pid is used here to form an address
//     and for nothing else. A reused pid fails the birth-time check, and two
//     live processes (a double --resume) are ambiguous.
//   - the socket exists and IS a socket. The path is the harness's own
//     internal detail, and if it moves the line disappears and msg reads as
//     it did before.

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/JsizzleR/buddy-system/internal/store"
)

// defaultSockDir is where Claude Code listens for cross-session messages,
// one socket per harness process named <pid>.sock (measured 2026-09-23).
const defaultSockDir = "/tmp/cc-socks"

// wakeText is the whole of what the wake says. The message is in the ledger.
//
// A NEW TEXT FOR EVERY SUGGESTION A SECOND APART (D-059, issue #51). It used to be one fixed string,
// and Claude Code drops a peer message identical to the previous one from the
// same sender. Measured 2026-09-27: three wakes to one lane at about 4:27, 4:28
// and 4:28:40; the third showed in its pane as "Dropped a peer message …
// identical to the previous message from this sender", the sender's
// SendMessage had reported success, and `buddy sent` then suggested the same
// text again. A lane handed two pieces of work in a row, or re-woken because it
// did not act, lost the second wake. So the text names the send's id and the
// time the wake was NAMED: consecutive sends differ by id, and `sent`
// re-suggesting one message differs by time (two in one second for one
// message are still identical, accepted). Still no content: an id and a
// clock reading, never the body (D-039), and it still says "run buddy inbox".
//
// UTC, MARKED (D-132, issue #62). It was the local wall clock, seen thousands of
// times a fortnight by coordinators whose notes, handoffs and timers are in UTC.
// Only uniqueness depends on the stamp, and any clock gives that; nothing parses
// it. The Z is what keeps it from reading as a local time.
func wakeText(id int64, at time.Time) string {
	return fmt.Sprintf("buddy mail #%d is queued for you (%s): run buddy inbox", id, at.UTC().Format("15:04:05Z"))
}

func (e Env) sockDir() string {
	if e.SockDir != "" {
		return e.SockDir
	}
	return defaultSockDir
}

// wakeClause is what `msg` appends to its result line when the recipient is
// quiet and reachable through the harness channel; "" otherwise. It reads the
// send's one observation and probes no process itself. id is the message the
// wake is for.
//
// ON THE RESULT LINE, NOT BELOW IT (D-041, issue #32). It used to be a second
// line. Measured on a field run's ledger, 2026-09-24: an orchestrator ran
// `buddy msg … 2>&1 | head -1`, which is the ordinary way an agent keeps a
// command's output short. The address was printed, all three conditions below
// held, and the idle lane it named sat unwoken until the operator happened to
// type into its pane. The orchestrator then guessed a harness peer NAME, and
// that send never arrived. One line survives head -1, tail -1 and a grep for
// the recipient.
//
// NO WAKE WHEN THE RECIPIENT'S BLOCK EXITS ON THIS MESSAGE (D-249, issue
// #169). Where the address would be named, but message id lands the
// recipient's open mail wait (store.MailWaitLandedBy: the wait's own
// predicate, read after the insert) AND that declaration's block is running
// (blockRunning), the clause is noWakeNote instead: the block's exit is the
// harness's wake, and a SendMessage beside it bought a request and, where
// both fired, a second turn. wake is false then, so nothing goes to stderr:
// that copy exists for a line that asks the sender to act. Every other send's
// clause is byte-identical, address or none.
func wakeClause(st *store.Store, env Env, r recipient, now time.Time, id int64) (clause string, wake bool) {
	addr := wakeAddr(env, r, now)
	if addr == "" {
		return "", false
	}
	if decl, ok, err := st.MailWaitLandedBy(r.si.SessionID, id); err == nil && ok && blockRunning(env, decl) {
		return noWakeNote, false
	}
	return wakeFor(addr, id, now) + wakePromptNote(st, r, now), true
}

// wakePromptNote is the recipient's last observed prompt size, appended to a
// wake msg names; "" when nothing of its current incarnation was observed.
//
// WHY (D-252, issue #178; docs/TAIL-HANDOFF-RESEARCH.md section 5, D). A
// wake opens a turn that re-reads the recipient's whole prompt: over four
// weeks 3,011 wake-opened turns cost a mean of about 1.06 M prompt tokens
// each (a median of 3 requests, the first at a median of about 235k), 13.4%
// of the machine's prompt. The sender is the one deciding whether to wake
// now, hold or batch, and `who` already knew the size; the wake line did not
// say it. The saving is the sender's behaviour and NOT MEASURED; the overhead
// report's peer:buddy-wake row is the before and after.
//
// ONE READER: sampleOf, the observation `wait check` and `who`'s WAITING line
// read, for the recipient's current incarnation only, from the same `r.si`
// the address was formed from. The words are the roster's (`prompt 276k`,
// `turn 3m`), dated by the turn's own time because the number is one request
// stale by construction (contextNote). Model, window, handoff word and cache
// tier are left to `who`: some 30 bytes on a line read on every send, not 100.
// AFTER the clause, so the clause's own bytes, and a grep for the SendMessage
// text (D-247), are unchanged; on the same line (D-041), and so in its stderr
// copy (D-052). A read error is the unobserved arm: nothing added.
func wakePromptNote(st *store.Store, r recipient, now time.Time) string {
	c, ok := sampleOf(st, r.si)
	if !ok {
		return ""
	}
	return fmt.Sprintf("; its prompt was %s (turn %s ago)", tokens(c.Prompt), age(now, c.TurnAt))
}

// noWakeNote names no address, so a sender that greps for one finds none.
const noWakeNote = "no wake needed: its running `wait --for-mail --block` exits on this message (D-249)"

// wakeAddr is the harness address a wake would go to, "uds:<socket>", or ""
// when msg's rule says no wake. Split from the text so `sent` can observe a
// session once per report and still name each message's own wake.
func wakeAddr(env Env, r recipient, now time.Time) string {
	// No liveness test of its own, deliberately: bye deletes an ended
	// session's registered processes, so an ended target already fails the
	// one-live-process condition below, and a second test in front of it
	// would be a guard no test can arm (the `ended` case holds the rule).
	if !r.ok {
		return ""
	}
	// An adapter recipient is woken by its adapter, whose journal records the
	// wake before the native effect and suppresses a duplicate. A socket wake
	// from here bypasses that, and its text ("run buddy inbox") cannot surface
	// adapter mail at all: the endpoint's registered pid made the legacy rule
	// fire for it (review F-12, 2026-10-06).
	if r.adapterRecipient() {
		return ""
	}
	si := r.si
	quiet := r.idle != nil || now.Sub(si.LastSeen) > store.StaleAfter || si.LastSeen.Equal(si.Started)
	if !quiet || len(r.alive) != 1 {
		return ""
	}
	sock := filepath.Join(env.sockDir(), strconv.Itoa(r.alive[0].PID)+".sock")
	if fi, err := os.Stat(sock); err != nil || fi.Mode()&os.ModeSocket == 0 {
		return ""
	}
	return "uds:" + sock
}

// wakeFor renders the clause for one address and one message; "" for no
// address. The address and "stays queued" are what a sender acts on (D-041,
// D-052); how the harness delivers the wake is the skill's to explain, so
// the clause names D-039 and the one case that holds it (D-123).
func wakeFor(addr string, id int64, now time.Time) string {
	if addr == "" {
		return ""
	}
	return fmt.Sprintf("to wake it now: SendMessage to %q with the text %q (D-039; a different permission mode holds it for its user); this copy stays queued either way",
		addr, wakeText(id, now))
}

// idleAfterSend re-reads the recipient's idle register after the send's
// insert committed, when the observation before it found none (D-099).
//
// The observation is taken BEFORE the insert so the backlog it reports is
// the earlier messages. But a Stop that commits in between — after the
// observation, before the insert — finds no mail, marks the session idle, and
// the send then queued to a resting session with no wake named: on one fleet
// at least 30 sends in one bucket said "last seen Ns ago" and named none.
// The Stop's mail check and idle mark are one transaction (store.StopTurn),
// so after the insert exactly one of two things is true: the Stop saw the
// mail and held the turn open, or its idle mark is here to be read.
//
// Only the idle register is re-read. The result line's note was measured
// before the insert and says what it saw; the wake, which is on the same line
// (D-041), can now be named beside "last seen 2s ago", and the idle report is
// the newer of the two observations.
func (r *recipient) idleAfterSend(st *store.Store) {
	if !r.ok || r.idle != nil {
		return
	}
	r.idle = idleSince(st, r.si)
}
