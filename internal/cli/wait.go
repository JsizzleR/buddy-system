package cli

// `buddy wait`: a declared wait, and the check a parked session's OWN
// scheduler runs so its prompt cache stays warm and its inbox drains (D-033,
// issue #26). The store file carries the register's why; this one carries the
// verb surface and the ONE rendering of a wait that every view shares.
//
// THE TRIGGER IS NOT BUDDY'S. A session that has declared a wait arms its own
// harness timer (`/loop buddy wait check`), and each firing is one tool call:
// the request that makes it refreshes the cache (a read restarts the entry's
// hour), the beat after it delivers the inbox, and the check prints one
// verdict. Buddy never wakes, schedules or types into a pane — the charter's
// "no wake" stands, and a timer typing into someone's terminal was cut by name.
//
// THE PACING IS FROM THE CHECK ITSELF, NOT FROM THE LEDGER'S CLOCK. The plan
// said `next check in = tier clock + 1h - now - 8m`. Measured while taking
// its own measurements, that is wrong: a check runs BETWEEN its own PreToolUse
// gate and its own PostToolUse beat, and only beat (and Stop's idle) write the
// context observation — so during a check the ledger's newest observation is
// the PREVIOUS request. At the second of two scheduled fires on 2026-09-23 the
// ledger said 06:17:03 while the request running the check was at 06:21:03.
// In a steady loop that observation is the previous ping, fifty minutes old,
// and the formula prints "2m"; the ping after it prints "50m"; the loop pays
// two pings a period. From-now is safe by construction (Fable design pass):
// every request after the check — the one that reads its result, the one that
// makes the scheduling call, the one after THAT call's result — touches the
// cache later still, and the scheduler times the wake from the scheduling
// call, so the gap to the next ping is the delay plus the wake's lateness.
//
// WHY 50 MINUTES. Measured on this box's transcripts (D-033): scheduled
// firings 3,602 s or less after the previous request read the cache (9 of 9),
// firings 3,633-3,660 s after re-wrote it (9 of 9), and a self-paced wake
// fired 0-58 s after the delay it was given, rounding up to the next minute.
// 3,000 s plus 58 is 3,058: nine minutes inside the measured edge. The
// harness's own tool text says any delay up to 3,600 wakes warm; measured, 9
// of 11 one-hour wakes came back cold.
//
// WHAT THE LEDGER OBSERVATION IS STILL FOR: the cache TIER (1h or 5m, from
// the newest record that wrote one, D-020) and whether the last OBSERVED
// request read the prefix or re-wrote it. Both lag one request and are said
// to: "the last observed request (50m ago)", never "this check".

import (
	"flag"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/JsizzleR/buddy-system/internal/fence"
	"github.com/JsizzleR/buddy-system/internal/store"
)

const usageWait = "usage: buddy wait [--on <slug>]... [--until <dur>] [--note <text>] [--ready <commit>] [--block] [--session <id>]   declare what you wait on\n" +
	"       buddy wait --for-mail [--until <dur>] [--note <text>] [--block]   wait for a direct message to THIS session (D-208)\n" +
	"                (default --until 3h, ceiling 12h; no --on is a timer that expires and never lands;\n" +
	"                 --for-mail lands on mail already queued or sent after it, never on a broadcast or your own send;\n" +
	"                 --ready HEAD|<commit>: count your work in on the run the claim guards, ready at that commit;\n" +
	"                 --block: then stay running until the verdict, exit 0 LANDED, 3 EXPIRED, 4 cleared or replaced,\n" +
	"                 5 session ended — run it with run_in_background, so the harness's completion notice is the wake)\n" +
	"       buddy wait check    one verdict — STILL WAITING / LANDED / EXPIRED / NO WAIT — run by THIS session's\n" +
	"                           own model, armed with: /loop buddy wait check\n" +
	"       buddy wait clear [--session <id>]   withdraw the wait (its next check says NO WAIT)\n" +
	"       buddy wait ls       every open wait, oldest first"

const (
	// waitDefault is the deadline a wait gets when it names none. Three hours
	// covers the serialized ~60-minute tiers and review slots in the field
	// notes twice over; the ceiling is store.WaitCeiling.
	waitDefault = 3 * time.Hour
	// keepAlivePeriod: see the header.
	keepAlivePeriod = 50 * time.Minute
	// maxWaitNote is the cap on a note, measured on the RENDERED form: the
	// note is shown through fence.Line, which expands a line break to three
	// bytes, and a raw-byte cap equal to the render cap still truncates
	// (D-021's finding, the same arithmetic).
	maxWaitNote = 512
	// maxOutcomeNote caps release's --note on the rendered form, as
	// maxWaitNote does a wait's (D-049).
	maxOutcomeNote = 512
	// hookTargetsRoom bounds the awaited claims where a wait rides HOOK
	// output (hello's digest, beat's LANDED notice), and hookFlagsRoom the
	// `--on` flags of hello's re-declaration. Every target used to be
	// rendered whole there: forty claims with 128-byte slugs made the wait
	// lines larger than the whole digest (helloBudget), which crowded the
	// claims list out of it, and hook output past 10,000 characters is
	// replaced by a preview. The views a session runs deliberately (`status`,
	// `who`, `wait ls`, `wait check`) still list every target.
	hookTargetsRoom = 1024
	hookFlagsRoom   = 1024
	// hookHandedRoom bounds beat's "handed to you" slug list (D-093); past
	// it the line counts them.
	hookHandedRoom = 256
	// maxHookWaitLine is the longest wait line either hook can print: the
	// fixed words, both rooms, a note at its cap, and the advice. Measured
	// against the worst slugs by TestAWaitOnManyClaimsStaysInsideTheHooksBudgets.
	maxHookWaitLine = 3072
)

func cmdWait(args []string, env Env) error {
	if len(args) > 0 {
		switch args[0] {
		case "check":
			return cmdWaitCheck(args[1:], env)
		case "clear":
			return cmdWaitClear(args[1:], env)
		case "ls":
			return cmdWaitLs(args[1:], env)
		}
	}
	return cmdWaitDeclare(args, env)
}

func cmdWaitDeclare(args []string, env Env) error {
	fs := flag.NewFlagSet("wait", flag.ContinueOnError)
	var on multiFlag
	fs.Var(&on, "on", "an OPEN claim slug of another session to wait on (repeatable; resolved once, to that claim)")
	until := fs.Duration("until", waitDefault, "how long to wait before the wait expires (1m..12h)")
	note := fs.String("note", "", "what you mean to do when it lands (shown back to you, fenced)")
	ready := fs.String("ready", "", "HEAD or a commit: your work is ready at it, for the run the awaited claim guards (D-049)")
	block := fs.Bool("block", false, "after declaring, stay running until the wait lands, expires, is cleared or the session ends (D-095)")
	forMail := fs.Bool("for-mail", false, "land when a direct message to this session is queued or arrives; not a broadcast, not your own send (D-208)")
	var session string
	sessionFlag(fs, &session)
	if help, err := parseFlags(fs, args, usageWait, env); help || err != nil {
		return err
	}
	if fs.NArg() > 0 {
		// Go's parser stops at the first non-flag, so `buddy wait api-work
		// --until 1h` would otherwise declare a three-hour TIMER with the
		// slug and the flag after it both unread.
		a := fence.Line(fs.Arg(0), 128)
		hint := ""
		if flags, _ := onFlags([]string{fs.Arg(0)}); flags != "" {
			hint = "; did you mean `" + buddyCmd(env) + " wait" + flags + "`?"
		}
		return usageRefusal(fmt.Sprintf("wait takes its claims as --on <slug>, got %s — flags after it would be IGNORED%s",
			strconv.Quote(a), hint), usageWait)
	}
	if *forMail && (len(on) > 0 || *ready != "") {
		return usageRefusal("--for-mail names no claim: \"every claim closed\" (--on, --ready) and \"you have mail\" are two meanings of LANDED; nothing was recorded", usageWait)
	}
	if *block && len(on) == 0 && !*forMail {
		// A timer never lands, so a blocked timer is a sleep that ends in
		// EXPIRED: the harness's own timer does that without a ledger.
		// Both remedies are named because the reader wants one of them: of
		// the refusals surveyed, every one (9 of 9, #198) was meant to wait
		// for mail, and the text spoke only of claims and --on.
		return usageRefusal("a wait with neither --for-mail nor --on is a timer that only expires, so --block has nothing to wait for: add --for-mail to rest for a message, or --on <slug> to wait for a claim; nothing was recorded", usageWait)
	}
	if n := renderedLen(*note); n > maxWaitNote {
		return fmt.Errorf("--note renders to %d bytes and the cap is %d, so %d would be cut silently (a line break renders as ⏎, which is 3 bytes)",
			n, maxWaitNote, n-maxWaitNote)
	}
	st, rc, err := mustFleetLedger(env.Cwd, env)
	if err != nil {
		return err
	}
	defer st.Close()
	// --ready names a commit, and a fleet keeps none (D-191, section 6).
	// Refused here and not left to git: in 5.2's second errNoLedger case the
	// cwd is a repository never `buddy init`ed, whose HEAD would resolve, and
	// a READY at an unrelated commit would read as work handed in.
	if *ready != "" {
		if err := fleetRefusal(rc, "--ready", "a fleet ledger keeps no commits; put where the work is in --note (\"READY: <path> <version word>\")"); err != nil {
			return err
		}
	}
	si, err := whoAmI(st, env, session)
	if err != nil {
		return err
	}
	var readySHA string
	if *ready != "" {
		if readySHA, err = readyCommit(env.Cwd, *ready); err != nil {
			return err
		}
	}
	// "THIS session" only when the harness says the caller IS the session
	// that waits: a `--session B` from session A's shell would otherwise tell
	// A to arm a loop whose checks speak for A (Codex code pass).
	where, self := "THIS session", true
	nativeID, nativeSource, nativeErr := nativeSession(env)
	if nativeErr != nil || nativeID != si.SessionID {
		where, self = "session "+fence.Line(si.Label, 64), false
	}
	if *forMail && !self {
		// The same test as "THIS session", not whether --session was given:
		// a $BUDDY_SESSION naming another session, or no native id at all,
		// sends a block's completion notice to a harness that is not the
		// waiter's, or to none (verdict panel lens).
		return usageRefusal("--for-mail is for the harness's own session: a mail wait's wake is its block's completion notice, which reaches only the harness that ran it, and this one is not "+fence.Line(si.Label, 64)+"'s; nothing was recorded", usageWait)
	}
	// ONCE PER SESSION (#154, D-244): the keep-alive rule in full on this
	// incarnation's first declaration, one short line on every later one.
	// The state is the session_waits row already there, one per session_id
	// and never deleted, carrying the incarnation it was declared under: a
	// row of THIS incarnation, open or closed, means this session has
	// declared before and was handed the rule then. No schema change. Read
	// before the declaration overwrites it, outside its transaction: a race
	// with a second declaration costs the full text once more, never less.
	// Declared for another session (--session from an orchestrator's shell),
	// the reader is the declarer, who was told nothing: always in full.
	declaredBefore := false
	if self {
		if prev, ok, err := st.WaitOf(si.SessionID); err == nil && ok && prev.Incarnation == si.Incarnation {
			declaredBefore = true
		}
	}
	var w store.Wait
	var replaced *store.Wait
	if *forMail {
		w, replaced, err = st.DeclareMailWait(si.SessionID, si.Incarnation, *until, *note)
	} else {
		w, replaced, err = st.DeclareWaitReady(si.SessionID, si.Incarnation, on, *until, *note, readySHA)
	}
	if err != nil {
		return fencedErr(err)
	}
	now := nowOf(env)
	c, observed := sampleOf(st, si)
	fmt.Fprintf(env.Stdout, "WAITING on %s — deadline in %s%s%s\n", waitPhrase(now, w), span(w.Deadline.Sub(now)), readyPhrase(w), notePhrase(w))
	if ask := askHolderLine(st, env, now, w, nativeID); ask != "" {
		fmt.Fprintln(env.Stdout, ask)
	}
	codex := nativeSource == EnvCodexThread || env.getenv(EnvCodexThread) != ""
	if codex {
		fmt.Fprintln(env.Stdout, "Codex: run `"+buddyCmd(env)+" wait check` in "+where+" to read its wait; automatic scheduling is unsupported and cache timing is unknown")
	} else {
		clear := waitClearCmd(self, si, buddyCmd(env))
		if declaredBefore {
			fmt.Fprintln(env.Stdout, keepAliveAdviceShort(now, c, observed, buddyCmd(env), wokenStepShort(w, clear, buddyCmd(env))))
		} else {
			fmt.Fprintln(env.Stdout, keepAliveAdvice(now, c, observed, where, buddyCmd(env), wokenStep(w, clear, buddyCmd(env))))
		}
	}
	if len(w.Targets) == 0 && !w.IsMail() {
		// A timer never lands, so no verdict ever ends it early: the park it
		// covers (a session's own run, a lane waiting for its orchestrator,
		// D-054) ends with a wake buddy never sees — the harness's completion
		// notice, a message, the operator. Said HERE, the last thing the
		// declaring shell reads; measured, nothing said it anywhere, and a
		// forgotten timer checks on until its deadline and shows the session
		// as waiting while it works.
		fmt.Fprintln(env.Stdout, timerEndAdvice(self, si, buddyCmd(env)))
	}
	if replaced != nil {
		fmt.Fprintf(env.Stdout, "replaced your open wait on %s (declared %s ago)\n", waitPhrase(now, *replaced), span(now.Sub(replaced.Since)))
	}
	if *block {
		return blockOn(st, env, si, w)
	}
	return nil
}

// cmdWaitCheck is the keep-alive's one tool call.
//
// IT SPEAKS ONLY FOR THE HARNESS'S OWN SESSION. Its whole meaning — a request
// was just made on this session's cache, `last_check` is the keep-alive's
// heartbeat, a LANDED verdict is being handed to the session that waited — is
// true only when this session's own model ran it through its own harness, and
// the harness says which logical session that is in its native environment. A
// `--session X` from another shell would stamp a keep-alive that never
// happened on X's row, and could CLEAR X's LANDED before X ever saw it (Fable
// design pass). So there is no --session here; `buddy who <target>` and
// `buddy wait ls` report a wait from outside without touching it.
func cmdWaitCheck(args []string, env Env) error {
	fs := flag.NewFlagSet("wait check", flag.ContinueOnError)
	if help, err := parseFlags(fs, args, usageWait, env); help || err != nil {
		return err
	}
	if err := noStray("wait check", fs, usageWait); err != nil {
		return err
	}
	id, source, err := nativeSession(env)
	if err != nil {
		return err
	}
	if id == "" {
		return fmt.Errorf("wait check is a session's own check, run by its model through its harness, and native identity ($%s or $%s) is unset here — from outside, `buddy who <target>` or `buddy wait ls` reports a wait without touching it",
			EnvClaudeSession, EnvCodexThread)
	}
	if b := env.getenv(EnvSession); b != "" && b != id {
		// Not silently ignored: an override that is not honoured, with
		// nothing said, looks exactly like one that was (D-031).
		return fmt.Errorf("$%s names %s but the harness says this is session %s; a check speaks only for the harness's own session",
			EnvSession, fence.Line(b, 128), fence.Line(id, 128))
	}
	st, _, err := mustFleetLedger(env.Cwd, env)
	if err != nil {
		return err
	}
	defer st.Close()
	si, known, err := st.SessionByID(id)
	if err != nil {
		return err
	}
	if !known || !si.Live() {
		// Both harness variables may carry the id (nativeSession refuses only
		// disagreement, and answers Codex's first): the Claude one is passed
		// so the remedy clears both (D-204, Codex code pass).
		var rest []struct{ id, from string }
		if source == EnvCodexThread {
			rest = append(rest, struct{ id, from string }{env.getenv(EnvClaudeSession), EnvClaudeSession})
		}
		return assertedNotLive(st, id, source, known, rest)
	}
	r, err := st.WaitCheck(si.SessionID, si.Incarnation)
	if err != nil {
		return fencedErr(err)
	}
	// Everything printed below comes from the one transaction above plus the
	// context observation; nothing is printed before the verdict is known, so
	// a failure is an error and never half a verdict (and never STILL WAITING
	// over an unreadable ledger).
	now := nowOf(env)
	c, observed := sampleOf(st, si)
	stop := "stop the /loop that runs this check (schedule no further check)"
	if source == EnvCodexThread {
		stop = "schedule no further check"
	}
	var b strings.Builder
	w := r.Wait
	switch {
	case !r.Found:
		last := ""
		if w.Decl != "" {
			last = " (" + lastWaitPhrase(now, w) + ")"
		}
		fmt.Fprintf(&b, "NO WAIT: nothing is registered for this session%s — %s\n", last, stop)
	case r.Verdict == store.WaitLanded:
		b.WriteString(landedLines(now, w, si.Label, stop, buddyCmd(env))) // fence: not peer text — landedLines fences the label itself
	case r.Verdict == store.WaitExpired:
		b.WriteString(expiredLines(now, w, stop))
	default:
		pacing := nextCheck(now, w.Deadline, c, observed)
		if source == EnvCodexThread {
			pacing = "Codex scheduling is unsupported; cache timing is unknown"
		}
		fmt.Fprintf(&b, "STILL WAITING on %s — %s so far, deadline in %s; %s\n",
			waitPhrase(now, w), span(now.Sub(w.Since)), span(w.Deadline.Sub(now)), pacing)
	}
	b.WriteString(observedRequest(now, c, observed) + "\n")
	// ONE write, so "the verdict was written" is one fact and not three.
	if _, err := io.WriteString(env.Stdout, b.String()); err != nil {
		return err // nothing closed: the next check says the same verdict again
	}
	// THE ROW IS CLOSED ONLY AFTER THE VERDICT WAS WRITTEN (D-028's rule, and
	// the Codex code pass's finding): a check that closed first and then
	// failed to write lost its LANDED for good. The close is keyed to the
	// declaration, and its failure is bookkeeping — the verdict has been
	// delivered, and the worst a lost close does is say it once more.
	if r.Found && r.Verdict != store.WaitPending {
		reason := "landed"
		if r.Verdict == store.WaitExpired {
			reason = "expired"
		}
		// Silent, like D-028's marks: a fourth line would break the check's
		// one-to-three, and the only cost of a lost close is a repeat.
		_, _ = st.CloseWait(si.SessionID, w.Decl, reason)
	}
	return nil
}

// landedLines and expiredLines are a check's verdict as it prints it, shared
// with `wait --block` (D-095) so the two cannot say a verdict two ways.
func landedLines(now time.Time, w store.Wait, label, stop, bin string) string {
	var b strings.Builder
	if w.IsMail() {
		if !w.Mail.Found {
			// Closed landed by another read (a check, a clear) whose message
			// no longer reads as an arrival here (swept, or a row this build
			// cannot see): say the recorded verdict, never an invented #0
			// (Codex code pass).
			fmt.Fprintf(&b, "MAIL: the wait of session %s was closed as landed (mail had come) — `%s inbox` shows anything still queued; the wait is over after %s; %s\n",
				fence.Line(label, 64), bin, span(now.Sub(w.Since)), stop)
			return b.String()
		}
		fmt.Fprintf(&b, "MAIL: %s for session %s — %s; the wait is over after %s; %s\n",
			arrivalPhrase(w.Mail), fence.Line(label, 64), readMailStep(w.Mail, bin), span(now.Sub(w.Since)), stop)
		if w.Note != "" {
			fmt.Fprintf(&b, "note: %s\n", fence.Line(w.Note, maxWaitNote))
		}
		return b.String()
	}
	fmt.Fprintf(&b, "LANDED: %s%s — the wait is over after %s; %s\n", targetsPhrase(now, w.Targets), handedPhrase(w, 0, bin), span(now.Sub(w.Since)), stop)
	if c := riderCaveat(w); c != "" {
		b.WriteString(c + "\n")
	}
	if w.Note != "" {
		fmt.Fprintf(&b, "note: %s\n", fence.Line(w.Note, maxWaitNote))
	}
	return b.String()
}

// readyNote opens the note of a READY that names no commit, as the skills
// write it: --note "READY: <path> <version word>". Nothing else in the row
// tells it from a rider still working (`--note "done in 10"`): same verb, same
// target, no sha. The note is the waiter's own words and picks only the advice
// the waiter itself is shown, never a verdict, an exit code or a listing, so a
// note that says READY of something else costs its writer one line of advice.
// Exact, as documented: a near miss keeps the older, more cautious words.
const readyNote = "READY:"

// A wait declared --ready is a lane's READY on a run (D-049), and the skill
// has it declared again unasked while the run is open, so this line must not
// say to ask. Any other wait's does, and so does a READY's whose run has
// closed since (a block can read a row another check closed as expired):
// there is no run left to be ready for. "On what is still open", never "the
// same wait": a target closed or handed to the waiter refuses that (Codex).
//
// A deliverable that is not code has no commit for --ready to name: its READY
// is a plain wait whose note starts readyNote (#202), and it is never told
// --ready, which needs a commit it must not fake.
func expiredLines(now time.Time, w store.Wait, stop string) string {
	var b strings.Builder
	still, next := "", "ask before waiting longer"
	if open := openTargets(w.Targets); len(open) > 0 {
		still = " with " + targetsPhrase(now, open) + " still open"
		if w.ReadySHA != "" {
			next = "declare --ready again on what is still open, without asking"
		} else if strings.HasPrefix(w.Note, readyNote) {
			next = "declare it again, with its READY note, on what is still open, without asking"
		}
	}
	fmt.Fprintf(&b, "EXPIRED: the deadline passed %s ago%s — the wait is over after %s; %s, and %s\n",
		span(now.Sub(w.Deadline)), still, span(now.Sub(w.Since)), stop, next)
	if w.Note != "" {
		fmt.Fprintf(&b, "note: %s\n", fence.Line(w.Note, maxWaitNote))
	}
	return b.String()
}

func cmdWaitClear(args []string, env Env) error {
	fs := flag.NewFlagSet("wait clear", flag.ContinueOnError)
	var session string
	sessionFlag(fs, &session)
	if help, err := parseFlags(fs, args, usageWait, env); help || err != nil {
		return err
	}
	if err := noStray("wait clear", fs, usageWait); err != nil {
		return err
	}
	st, _, err := mustFleetLedger(env.Cwd, env)
	if err != nil {
		return err
	}
	defer st.Close()
	si, err := whoAmI(st, env, session)
	if err != nil {
		return err
	}
	w, err := st.ClearWait(si.SessionID, si.Incarnation)
	if err != nil {
		return fencedErr(err)
	}
	if w == nil {
		fmt.Fprintf(env.Stdout, "no open wait to clear for %s\n", fence.Line(si.Label, 64))
		return nil
	}
	now := nowOf(env)
	stop := "stop the /loop that runs it"
	if env.getenv(EnvCodexThread) != "" || env.getenv(EnvHarness) == "codex" {
		stop = "schedule no further check"
	}
	if w.Reason == "landed" {
		// A mail wait whose mail had come is closed landed, not cleared
		// (D-208, store.ClearWait): the one verdict, said here as a check
		// would say it, so a block that reads the close says the same.
		_, err := io.WriteString(env.Stdout, landedLines(now, *w, si.Label, stop+" (it had already landed, so it was closed as landed, not cleared)", buddyCmd(env))) // fence: not peer text — landedLines fences the label itself
		return err
	}
	fmt.Fprintf(env.Stdout, "cleared the wait of %s on %s (declared %s ago, %d check(s)) — its next `%s wait check` says NO WAIT; %s\n",
		fence.Line(si.Label, 64), waitPhrase(now, *w), span(now.Sub(w.Since)), w.Checks, buddyCmd(env), stop)
	return nil
}

// cmdWaitLs is the operator's view: every open wait of a live session's
// current incarnation, oldest first, one line each. Rows begin "wait " so a
// label cannot open a line as a notice (the D-028/D-029 review finding).
func cmdWaitLs(args []string, env Env) error {
	fs := flag.NewFlagSet("wait ls", flag.ContinueOnError)
	if help, err := parseFlags(fs, args, usageWait, env); help || err != nil {
		return err
	}
	if err := noStray("wait ls", fs, usageWait); err != nil {
		return err
	}
	st, _, err := mustFleetLedger(env.Cwd, env)
	if err != nil {
		return err
	}
	defer st.Close()
	waits, err := st.OpenWaits()
	if err != nil {
		return err
	}
	if len(waits) == 0 {
		fmt.Fprintln(env.Stdout, "no open waits")
		return nil
	}
	now := nowOf(env)
	labels := map[string]string{}
	if sessions, err := st.Sessions(store.ByLastSeen); err == nil {
		for _, si := range sessions {
			labels[si.SessionID] = si.Label
		}
	}
	for _, w := range waits {
		fmt.Fprintf(env.Stdout, "wait %-24s declared %s ago, %s, %s; on %s%s\n",
			fence.Field(labels[w.SessionID], 64), span(now.Sub(w.Since)), deadlinePhrase(now, w), lastCheckPhrase(now, w),
			waitPhrase(now, w), notePhrase(w))
	}
	return nil
}

// ---- the one rendering of a wait, shared by every view ----

// span renders a duration to the minute: the waits here are measured in
// hours and a deadline "in 2h" that is really 2h59m is off by most of an
// hour, so the roster's coarse age() is not used. Go's own duration syntax,
// so a printed "--until 1h12m" can be pasted back.
func span(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%ds", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	default:
		return fmt.Sprintf("%dh%dm", int(d.Hours()), int(d.Minutes())%60)
	}
}

// targetPhrase is one awaited claim as the ledger has it now. Slug and
// labels are peer text: fenced, each on this one line.
func targetPhrase(now time.Time, t store.WaitTarget) string {
	name := "claim " + strconv.Quote(fence.Line(t.Slug, 128))
	switch {
	case t.HandedToWaiter:
		// Third-person on purpose: `who` and the roster render another
		// session's wait with this phrase; the waiter's own LANDED lines add
		// "handed to you" (handedPhrase).
		return name + " (handed to " + fence.Line(t.Holder.Label, 64) + ", which waited on it: open, and held by it now)"
	case t.IsOpen():
		held := fmt.Sprintf("held by %s, seen %s ago", fence.Line(t.Holder.Label, 64), age(now, t.Holder.LastSeen))
		return name + " (" + held + ")"
	case t.State == "":
		return name + " closed (its row has since been swept)" + reopenedPhrase(now, t)
	default:
		reported := ""
		if t.Outcome != "" {
			reported = ", outcome " + outcomePhrase(t.Outcome, t.OutcomeNote) // fence: not peer text — Outcome is a CHECK-constrained word; outcomePhrase fences the note
		}
		return fmt.Sprintf("%s %s %s ago%s%s", name, t.State, span(now.Sub(t.Closed)), reported, reopenedPhrase(now, t))
	}
}

// handedPhrase is what the WAITER's own LANDED lines (check, beat) add when a
// target landed by being handed to it (D-093): the measured successor polled
// `buddy ls | grep <its id>` six times for exactly this sentence.
// In hook output (room > 0) a list longer than room is counted instead, so
// the LANDED line stays inside maxHookWaitLine however many claims moved.
func handedPhrase(w store.Wait, room int, bin string) string {
	var handed []string
	for _, t := range w.Targets {
		if t.HandedToWaiter {
			handed = append(handed, strconv.Quote(fence.Line(t.Slug, 128)))
		}
	}
	if len(handed) == 0 {
		return ""
	}
	list := strings.Join(handed, ", ")
	if room > 0 && len(list) > room {
		list = fmt.Sprintf("%d of them", len(handed))
	}
	return " — " + list + " handed to you: yours now, open, with its scopes (`" + bin + " who <slug>` prints them)"
}

// outcomePhrase is a holder's reported outcome as every view renders it (D-049):
// the word upper-cased, and its note fenced and quoted on this one line. It is
// the HOLDER's report — "reported" is in the sentences around it, never "passed"
// in buddy's own voice.
func outcomePhrase(outcome, note string) string {
	p := strings.ToUpper(outcome)
	if note != "" {
		p += " " + strconv.Quote(fence.Line(note, maxOutcomeNote))
	}
	return p
}

// readyPhrase is the waiter's own READY declaration, as its own views show it.
func readyPhrase(w store.Wait) string {
	if w.ReadySHA == "" {
		return ""
	}
	return "; you declared your work ready at " + shortSHA(w.ReadySHA)
}

func shortSHA(sha string) string {
	if len(sha) < 8 {
		return fence.Line(sha, 16)
	}
	return sha[:8]
}

// riderCaveat is what a LANDED says to a waiter that declared --ready when a
// released claim carries no outcome: the release ended the reservation, and
// nothing said the run it guarded happened, let alone passed. An integrator
// that aborted before running anything releases too (Codex design pass, D-049),
// so LANDED alone must not read as "your work went through".
func riderCaveat(w store.Wait) string {
	if w.ReadySHA == "" {
		return ""
	}
	for _, t := range w.Targets {
		if t.State == "" {
			// sweep deletes closed rows past their ttl, and the outcome went
			// with the row (Codex code pass): say it is gone, never nothing.
			return "That claim's row has since been swept, so whatever outcome its release reported is no longer on record — ask its holder."
		}
		if t.State == "released" && t.Outcome == "" {
			return "No outcome was reported with that release: it says the claim closed, not that a run with your work passed — ask its holder."
		}
		if t.State == "orphaned" {
			return "That claim was ORPHANED, not released: its holder ended without reporting, so nothing says the run with your work happened."
		}
	}
	return ""
}

// reopenedPhrase names a different claim open now under the awaited slug
// (Fable design pass): the awaited claim closed, and the slug is held again.
func reopenedPhrase(now time.Time, t store.WaitTarget) string {
	if !t.Reopened {
		return ""
	}
	return fmt.Sprintf(" (the slug is open again: a new claim by %s, taken %s ago)", fence.Line(t.ReopenedBy, 64), span(now.Sub(t.ReopenedAt)))
}

// targetsWithin is targetsPhrase inside room bytes, for hook output. The
// targets are taken in order and the list stops at the first that does not
// fit, never skipping ahead to a shorter one (D-036's rule for the claims
// list); the rest are counted, with where to read them. The room held back
// for that count is its own worst case, rendered.
func targetsWithin(now time.Time, ts []store.WaitTarget, room int, where string) string {
	full := targetsPhrase(now, ts)
	if len(full) <= room {
		return full
	}
	rest := func(n int) string { return fmt.Sprintf("; and %d more claim(s) — %s", n, where) }
	room -= len(rest(len(ts)))
	var b strings.Builder
	shown := 0
	for _, t := range ts {
		p := targetPhrase(now, t)
		if shown > 0 {
			p = "; " + p
		}
		if b.Len()+len(p) > room {
			break
		}
		b.WriteString(p)
		shown++
	}
	if shown == 0 {
		return fmt.Sprintf("%d claims, too long to list here — %s", len(ts), where)
	}
	return b.String() + rest(len(ts)-shown)
}

func targetsPhrase(now time.Time, ts []store.WaitTarget) string {
	if len(ts) == 0 {
		return "a timer (no claim named: it never lands, it expires)"
	}
	parts := make([]string, 0, len(ts))
	for _, t := range ts {
		parts = append(parts, targetPhrase(now, t))
	}
	return strings.Join(parts, "; ")
}

// waitPhrase is what a wait waits on, for every view: a mail wait's phrase,
// or targetsPhrase's. ONE function so no view can call a mail wait "a timer
// (it never lands)" — msg's waiterNote would say so to the very sender whose
// message lands it (verdict panel lens).
func waitPhrase(now time.Time, w store.Wait) string {
	if !w.IsMail() {
		return targetsPhrase(now, w.Targets)
	}
	if w.Mail.Found {
		return "mail (" + arrivalPhrase(w.Mail) + ")"
	}
	return fmt.Sprintf("mail (a direct message after #%d, or one still queued; a broadcast or its own send does not land it)", w.MailAfter)
}

// arrivalPhrase names what landed a mail wait: its id, how many more, and
// its sender AS THE LEDGER HAS IT — the label of the sending session, through
// fence.Field so it is one token, and its short id. NEVER inbox.sender: that
// is the sender's own free text (`--from`, verbatim when it has no session),
// and this line reaches a model as buddy's own words on a completion notice,
// outside the inbox's untrusted header, where a crafted name could write the
// rest of the line (hostile panel lens; invariants 8 and 9).
func arrivalPhrase(m store.MailArrival) string {
	more := ""
	if m.More > 0 {
		// After the sender, so the others are not read as the same sender's.
		more = fmt.Sprintf(" (and %d more)", m.More)
	}
	var from string
	switch {
	case !m.SenderKnown:
		from = "an unknown sender"
	case m.SenderSession == "":
		from = "a sender with no session"
	default:
		from = fence.Field(m.SenderLabel, 64) + " (" + store.ShortID(m.SenderSession) + ")"
	}
	state := "queued"
	if m.Delivered {
		state = "delivery recorded"
	}
	return fmt.Sprintf("#%d from %s, %s%s", m.ID, from, state, more)
}

// readMailStep is how to read what landed. QUEUED names plain `inbox`, which
// drains and marks: `inbox <id>` marks nothing, so the next drain would put
// the body into context a second time. DELIVERED names `inbox <id>`, a
// re-read: a delivery row proves a write to some shell, not that this model
// saw it (another shell's `inbox --session` records one).
func readMailStep(m store.MailArrival, bin string) string {
	if m.Delivered {
		return fmt.Sprintf("re-read it with `%s inbox %d`", bin, m.ID)
	}
	return "read it with `" + bin + " inbox`"
}

// openTargets is the targets still being waited on: open and held by somebody
// else. A claim handed to the waiter is open and over (D-093), so it is never
// "still open" in an EXPIRED line, nor re-declared by hello's paste-back
// (a wait on your own claim is refused).
func openTargets(ts []store.WaitTarget) []store.WaitTarget {
	var out []store.WaitTarget
	for _, t := range ts {
		if t.Pending() {
			out = append(out, t)
		}
	}
	return out
}

// notePhrase is a wait's note as every view shows it: the declarer's own
// reminder, which is peer text to every other reader — fenced, on this line.
func notePhrase(w store.Wait) string {
	if w.Note == "" {
		return ""
	}
	return "; note: " + fence.Line(w.Note, maxWaitNote)
}

// deadlinePhrase is the deadline against the clock, and the verdict when
// the clock and the claims say the wait is over and no check has closed it.
// It is Verdict's rendering — the one computation — so the roster, `who`,
// `wait ls`, `hello` and `msg` cannot disagree about it (Codex design pass).
func deadlinePhrase(now time.Time, w store.Wait) string {
	switch w.Verdict(now) {
	case store.WaitLanded:
		if w.IsMail() {
			return fmt.Sprintf("LANDED: mail #%d is here (a check clears it)", w.Mail.ID)
		}
		for _, t := range w.Targets {
			if t.HandedToWaiter {
				return "LANDED: every claim it waits on has closed or been handed to it (a check clears it)"
			}
		}
		return "LANDED: every claim it waits on has closed (a check clears it)"
	case store.WaitExpired:
		return fmt.Sprintf("EXPIRED: its deadline passed %s ago (a check clears it)", span(now.Sub(w.Deadline)))
	default:
		return "deadline in " + span(w.Deadline.Sub(now))
	}
}

// verdictWord is the roster's one-token form of the same verdict.
func verdictWord(now time.Time, w store.Wait) string {
	switch w.Verdict(now) {
	case store.WaitLanded:
		return " LANDED"
	case store.WaitExpired:
		return " EXPIRED"
	}
	return ""
}

func lastCheckPhrase(now time.Time, w store.Wait) string {
	if w.LastCheck.IsZero() {
		return "no check since declaring"
	}
	return fmt.Sprintf("last check %s ago (%d check(s))", span(now.Sub(w.LastCheck)), w.Checks)
}

// lastWaitPhrase says what became of a session's last wait, for NO WAIT.
func lastWaitPhrase(now time.Time, w store.Wait) string {
	switch {
	case w.IsOpen():
		// An open row NO WAIT still reports is another incarnation's; the
		// check's own cleanup closes those, so this is a belt, not a path.
		return "the last wait on record belongs to an earlier run of this session"
	case w.Reason == "landed":
		return "your last wait LANDED " + span(now.Sub(w.Cleared)) + " ago"
	case w.Reason == "expired":
		return "your last wait EXPIRED " + span(now.Sub(w.Cleared)) + " ago"
	case w.Reason == "cleared":
		return "your last wait was cleared " + span(now.Sub(w.Cleared)) + " ago"
	default:
		return "your last wait ended with an earlier run of this session"
	}
}

// sampleOf is the session's context observation, for its current
// incarnation only (a predecessor's footprint is not this session's).
func sampleOf(st *store.Store, si store.SessionInfo) (store.ContextSample, bool) {
	samples, err := st.ContextSamples()
	if err != nil {
		return store.ContextSample{}, false
	}
	c, ok := samples[si.SessionID]
	if !ok || c.Incarnation != si.Incarnation {
		return store.ContextSample{}, false
	}
	return c, true
}

// cacheTier reads the tier off an observation: the label, whether a
// keep-alive pays on it, and whether any tier was recorded at all. A turn
// that wrote BOTH tiers is judged by the shorter, as the roster judges it
// (D-020): the prompt is wholly hot only while every part is, and keeping
// a five-minute part warm is exactly what does not pay.
func cacheTier(c store.ContextSample, observed bool) (label string, pays, known bool) {
	switch {
	case !observed:
		return "", true, false
	case c.Cache1h > 0 && c.Cache5m > 0:
		return "1h+5m", false, true
	case c.Cache1h > 0:
		return "1h", true, true
	case c.Cache5m > 0:
		return "5m", false, true
	default:
		return "", true, false
	}
}

// nextCheck is STILL WAITING's pacing line. From NOW (see the header), the
// period capped by the deadline so the check that says EXPIRED comes at it
// rather than up to fifty minutes past it. The cap is rounded UP to the
// scheduler's whole minute: rounded to the nearest, 20m29s left scheduled a
// check 29 s BEFORE the deadline, which could only say STILL WAITING and
// schedule one more (Codex code pass); rounded up it lands at or after it,
// and a pending wait always has some time left, so it is never under a
// minute. Seconds are printed beside the minutes because the self-paced form
// hands the scheduler a number, and "50m" read as 50 seconds is a keep-alive
// that pings sixty times an hour.
func nextCheck(now, deadline time.Time, c store.ContextSample, observed bool) string {
	label, pays, known := cacheTier(c, observed)
	if !pays {
		return fmt.Sprintf("no next check: the last observed cache write (%s ago) was on the %s tier, where keeping the cache warm costs more than re-writing it — stop the /loop that runs this check",
			age(now, c.TierAt), label)
	}
	d, why := keepAlivePeriod, ""
	if left := deadline.Sub(now); left < d {
		d, why = (left+time.Minute-1)/time.Minute*time.Minute, ", at the deadline"
	}
	if !known {
		why += "; no cache tier observed for this session yet"
	}
	return fmt.Sprintf("next check in %s (%ds from now%s)", span(d), int(d.Seconds()), why)
}

// timerEndAdvice is a timer declaration's third line (D-054): that it never
// lands, and the verb that ends it early. ONE FACT SINCE D-167 (D-123's rule,
// views say facts and the skill says why): it was 173 B on each of 119
// declarations in 14 days saying what the core skill's "Before you park"
// already says (woken first: clear it and stop the loop). Declared with
// `--session` from another shell (an orchestrator parking a lane), the verb
// names the session: a bare `wait clear` there cleared the DECLARER's wait,
// measured, and the lane's timer stayed open; the fleet skill says to tell
// the lane.
func timerEndAdvice(self bool, si store.SessionInfo, bin string) string {
	return "a timer never lands: it ends at its deadline or at " + waitClearCmd(self, si, bin)
}

// waitClearCmd is the clear a declaration's lines name, the timer's and the
// keep-alive's stop step alike (D-203): `--session <id>` when declared for
// another session, since a bare clear from the declaring shell clears the
// declarer's own wait (D-054, measured).
func waitClearCmd(self bool, si store.SessionInfo, bin string) string {
	if !self {
		// The paste rule (D-201): an id that would not paste back as printed
		// is never written as a command.
		return "`" + bin + " wait clear --session " + pasteIDOr(si.SessionID, "<its session id>") + "`"
	}
	return "`" + bin + " wait clear`"
}

// keepAliveAdvice is the declaration's second line: the cache tier observed,
// whether a keep-alive check pays on it, and the command, in the session that
// must run it (a check speaks only for its own harness's session). FACTS
// SINCE D-167 (D-123): it was 289 B on each of 119 declarations, carrying
// what a check costs (a turn of about three cache reads, D-054), what it
// does, and a fixed-interval fallback, all of which the core skill's "Before
// you park" holds; the check itself says when the next is due.
//
// THE COMMAND IS SELF-PACED, AND THE LINE SAYS WHEN TO ARM NOTHING AND HOW TO
// STOP (D-203). It ended `/loop buddy wait check in THIS session, every 50m`,
// and Claude Code's /loop reads a trailing "every <N><unit>" as its
// interval: a cron, and 50 minutes does not divide the hour, so the skill
// rounds it. Measured in another project's sessions: a coordinator obeyed it
// as `17,47 * * * *`, 7 fires in a 4h30m wait instead of about 4. A bare
// `/loop <prompt>` is the skill's dynamic mode, one wakeup at a time, paced
// by the check's own `next check in 50m (3000s …)`; so the line names the
// command alone in backticks, says "no interval", and carries no "every".
// The same investigation found a lane woken by the message it waited for 40 s
// before a 1800 s wakeup, which it neither cleared nor stopped: 5 stale
// requests. The skip and the stop step were the skill's only (D-167), and the
// line is what a session reads at arm time, so both ride here; the stop is
// the dynamic loop's real cancel, ScheduleWakeup with stop: true. Buddy
// cannot know when the session expects its wake, so "a wake due within 50m"
// is the session's own judgement, worded, not a flag.
func keepAliveAdvice(now time.Time, c store.ContextSample, observed bool, where, bin, clear string) string {
	label, pays, known := cacheTier(c, observed)
	switch {
	case !pays:
		return fmt.Sprintf("keep-alive: none: the last observed cache write (%s ago) was on the %s tier", age(now, c.TierAt), label)
	case !known:
		return "keep-alive: no cache tier observed for this session yet: " + keepAliveArm(where, bin, clear)
	default:
		return fmt.Sprintf("keep-alive: cache %s tier (last written %s ago): %s", label, age(now, c.TierAt), keepAliveArm(where, bin, clear))
	}
}

// keepAliveAdviceShort is the keep-alive line on a session's later
// declarations (#154, D-244): the same tier facts, the command, its skip
// and its stop, without the why the first one gave. 330 of 489 bytes on
// each of 2,958 `wait --until 2h` calls in four weeks was that paragraph,
// read again by a session that had read it already. The command keeps its
// "no interval" (D-203: an interval makes a cron) and the stop step stays,
// because the lanes D-203 measured were woken and never stopped.
//
// Only for the session's own declaration (self), so "THIS session" is always
// the right session here. RESIDUAL: a wait an orchestrator declared for this
// session (--session) leaves a row of this incarnation too, so the session's
// own first declaration after it is short; the short line still names the
// command, its skip and its stop, and the core skill holds the why.
func keepAliveAdviceShort(now time.Time, c store.ContextSample, observed bool, bin, woken string) string {
	label, pays, known := cacheTier(c, observed)
	arm := "`/loop " + bin + " wait check` in THIS session, no interval, unless a wake is due within " + span(keepAlivePeriod) +
		" (in full on this session's first wait); " + woken
	switch {
	case !pays:
		return fmt.Sprintf("keep-alive: none: the last observed cache write (%s ago) was on the %s tier", age(now, c.TierAt), label)
	case !known:
		return "keep-alive: no cache tier observed yet: " + arm
	default:
		return fmt.Sprintf("keep-alive: cache %s tier (last written %s ago): %s", label, age(now, c.TierAt), arm)
	}
}

// wokenStepShort is wokenStep's stop step without its why. A mail wait keeps
// its one check (Codex code pass): with no --block nothing else closes the
// row once the mail lands, and a session whose first wait was a timer was
// never told the mail step in full. The check is spelled whole, as
// wokenStep's is (a bare `wait check` is the shell's builtin).
func wokenStepShort(w store.Wait, clear, bin string) string {
	if w.IsMail() {
		return "woken by your mail: clear nothing (with no block, run `" + bin + " wait check` once); once it lands, stop the loop"
	}
	return "woken first: " + clear + ", then stop the loop"
}

// keepAliveArm is the advice both arming arms share (D-203): skip, arm, stop.
// woken is wokenStep's: the stop step for the wait declared.
func keepAliveArm(where, bin, woken string) string {
	return "arm nothing if a wake is due within " + span(keepAlivePeriod) + " (a job's exit, a promised message); else `/loop " + bin +
		" wait check` in " + where + ", no interval (it self-paces; an interval makes a cron); " + woken
}

// wokenStep is the keep-alive line's stop step. clear is waitClearCmd's:
// declared for another session, the declarer reads this line too, and a bare
// clear there would clear its own wait.
//
// A MAIL WAIT HAS ITS OWN (D-208, amending D-203). "Woken first: clear" was
// for a timer standing in for an outside wake. A mail wait is not over until
// the mail comes: a lane woken by its own test job that cleared would have
// no mail wake left (verdict panel lens), and one woken by the mail itself
// that cleared would turn its block's MAIL into CLEARED.
//
// bin is buddyCmd's: the no-block step names the WHOLE command. A bare
// `wait check` is the shell's own builtin, which leaves the buddy wait open,
// and a fleet declaration checked by a bare `buddy` reads the wrong ledger
// (Codex re-verify).
func wokenStep(w store.Wait, clear, bin string) string {
	if w.IsMail() {
		return "woken by your mail: clear nothing, it has landed (its block says MAIL and closes it; with no block, run `" + bin + " wait check` once); woken by anything else: leave it, and " +
			clear + " only if you no longer want the message; once it lands, stop the loop (ScheduleWakeup stop: true)"
	}
	return "woken first: " + clear + ", then stop the loop (ScheduleWakeup stop: true)"
}

// observedRequest is the check's last line: what the ledger's newest
// observation of this session's requests says about the cache. It LAGS ONE
// REQUEST and is dated so a reader cannot take it for this check's own.
//
// COLD WRITE is the counts and nothing more (Codex and Fable design passes):
// a request that wrote more than it read was mostly not served from cache.
// That is what a lapsed cache looks like, and it is also what a changed
// prefix or an enormous new tool result looks like; the line says the
// first only conditionally. Residual: the shared system and tool prefix
// (21-30k measured) reads warm even on a cold restart, so a session under
// about 60k can re-write without tripping this — the cheap direction.
func observedRequest(now time.Time, c store.ContextSample, observed bool) string {
	if !observed {
		return "no request of this session has been observed yet"
	}
	head := fmt.Sprintf("last observed request %s ago read %s, wrote %s", age(now, c.TurnAt), tokens(c.CacheRead), tokens(c.CacheWrite))
	switch {
	case c.CacheWrite > c.CacheRead:
		return "COLD WRITE: " + head + " — more of that prompt was written to the cache than read from it: a lapsed cache (for a check, a keep-alive that missed) or a changed or grown prompt; the counts cannot say which"
	case c.CacheRead == 0:
		// Nothing read and nothing written is not "served from cache"
		// (Codex code pass): it is a request the cache played no part in.
		return head + " (nothing read from the cache)"
	default:
		return head + " (mostly read from the cache)"
	}
}

// onFlags renders `--on <slug>` for each slug that can be pasted back and
// still name its claim, and counts the ones that cannot. A slug the fence
// alters (a line break shown as ⏎, a stripped control character) printed as
// a command names a DIFFERENT slug — the pasted line is refused, or waits on
// another claim that happens to carry the rendered name (Codex code pass).
// Such a slug is left out and counted, never printed as something to run.
func onFlags(slugs []string) (flags string, unpastable int) {
	var b strings.Builder
	for _, slug := range slugs {
		if fence.Line(slug, 128) != slug {
			unpastable++
			continue
		}
		b.WriteString(" --on " + shellQuote(slug))
	}
	return b.String(), unpastable
}

// unpastableNote says what onFlags left out.
func unpastableNote(n int) string {
	if n == 0 {
		return ""
	}
	return fmt.Sprintf(" (and %d claim(s) whose slug cannot be pasted back as printed, so it is not written as a command)", n)
}

// shellQuote makes a slug safe to paste into a command line. A slug is
// free text: `buddy wait --on a b` would wait on "a" and refuse "b" (Codex
// design pass). Values made only of the characters below go bare — except
// one that BEGINS with "=", which zsh's EQUALS option expands as a command
// lookup: a bare `=sh` pastes as /bin/sh (Codex code pass, D-066).
func shellQuote(s string) string {
	if s == "" || strings.HasPrefix(s, "=") {
		return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
	}
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("._/:@%+=,-", r)) {
			return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
		}
	}
	return s
}

// askHolderLine is the declaration's second line when the wait names a
// claim (D-130, issue #59): who to ask, and what.
//
// THE FAILURE. An orchestrator queued a job of its own behind a lane's
// `.buddy/slot/` claim and told the operator "waiting on <lane>" for about
// twenty minutes without a message to it. One `buddy msg`, sent when the
// operator asked, answered it: the lane's test had already ended (red, on a
// timeout), and it released the slot at once. A wait is a row in the ledger;
// nothing sends it to the holder, which sees it only where somebody looks
// (`status`, `who`, `wait ls`) or in the waiter list its own release prints
// (releasedWaitersNote). So both sides were blind, and the one place every
// waiter passes through is this line.
//
// It says what to ask and names the command, per claim, the way
// refusalNote does (msgTargetFor, pasted back only as printed), and then
// checks the command it would print really reaches that holder alone: the
// fallback to the holder's session id is unchecked in msgTargetFor, and a
// session registered under the id `all` would turn it into a broadcast
// (Codex code pass). A holder that is GONE or silent gets the operator, as
// every STALE view says (D-090), in the views' observational words, never a
// prediction that it cannot answer (Codex code pass). An ENDED holder never
// reaches here: DeclareWait refuses a claim whose holder said bye, in the
// same transaction (Fable cross-check); the arm stays for holderPhrase's sake.
//
// Not asked: a claim the CALLER holds (`wait --session <lane> --on <run>`
// from the run's holder would tell it to message itself; Codex code pass),
// and a live integrator of a --ready rider (D-049): its READY message is
// that conversation already. A rider's GONE or silent integrator still gets
// the operator arm, since no READY message reaches it (Fable cross-check).
// WORDS ONLY: nothing is sent; buddy sends and wakes nothing (D-039, D-041).
func askHolderLine(st *store.Store, env Env, now time.Time, w store.Wait, caller string) string {
	ts := openTargets(w.Targets)
	if len(ts) == 0 {
		return ""
	}
	h := readHolders(env, st)
	var ask, quiet []string
	for _, t := range ts {
		if caller != "" && t.Holder.SessionID == caller {
			continue
		}
		slug := strconv.Quote(fence.Line(t.Slug, 128))
		if s := h.state(now, t.Holder); s != holderLive {
			p := staleness{holder: s, seen: t.Holder.LastSeen, ended: t.Holder.Ended}.holderPhrase(now)
			quiet = append(quiet, slug+" ("+p+")")
			continue
		}
		if w.ReadySHA != "" {
			continue
		}
		cmd := buddyCmd(env) + " msg <the holder of " + slug + "> (its name cannot be pasted back as printed)"
		if to := msgTargetFor(st, t.Slug, t.Holder.SessionID); fence.Line(to, 128) == to && reachesOnly(st, to, t.Holder.SessionID) {
			cmd = buddyCmd(env) + " msg " + shellQuote(to) + ` "<ask>"`
		}
		ask = append(ask, cmd)
	}
	var parts []string
	if len(ask) > 0 {
		parts = append(parts, "the holder is not told of this wait: ask it now what it is running, how long it has left, and to release as soon as it is done — "+strings.Join(ask, "; "))
	}
	if len(quiet) > 0 {
		parts = append(parts, "STALE: "+strings.Join(quiet, ", ")+"; ask the operator")
	}
	return strings.Join(parts, "; ")
}

// reachesOnly reports whether `buddy msg <to>` would queue for exactly the
// session holder: resolved now, to that id, and not as the broadcast name.
func reachesOnly(st *store.Store, to, holder string) bool {
	if to == "" || st == nil {
		return false
	}
	r, err := st.ResolveTarget(to)
	return err == nil && r.Via != "all" && r.ID == holder
}

// ---- the views ----

// openWaitOf is the session's OPEN wait of its CURRENT incarnation, the only
// one any view other than hello reports as the session's. A read error comes
// back as an error, never as "no wait": the report that prints "none
// declared" must know it (Codex code pass).
func openWaitOf(st *store.Store, si store.SessionInfo) (store.Wait, bool, error) {
	w, ok, err := st.WaitOf(si.SessionID)
	if err != nil {
		return store.Wait{}, false, err
	}
	if !ok || !w.IsOpen() || w.Incarnation != si.Incarnation || !si.Live() {
		return store.Wait{}, false, nil
	}
	return w, true, nil
}

// waitNotice is beat's one-shot LANDED line, and its mark. Marked through the
// returned commit, only after the hook output was written — D-028's pattern:
// a lost write costs nothing permanently, and a lost mark repeats the line
// once, which is the at-least-once every beat-borne notice accepts. Keyed to
// the declaration, so a notice about one wait can never mark its replacement.
// Only LANDED is announced here, and only for the current incarnation's open
// row: EXPIRED is the check's to say, and nothing here closes the row — the
// check that reads the verdict does.
//
// CLAUDE ONLY, so no Codex wording (Codex report B4). This took a codex flag
// and said "schedule no further check" under it, but its one caller is
// cmdBeat, which refuses every Codex hook (the JSON marker, BUDDY_HARNESS or
// CODEX_THREAD_ID, each of which classifyHook turns into h.Harness) before it
// gets here, and h is not reassigned between: the flag was always false and
// the arm unreachable. A Codex session reads LANDED from `buddy wait check`,
// whose advice already speaks Codex. TestCodexBeatNeverReachesWaitNotice pins
// the refusal; a beat that one day accepts Codex must word this again.
func waitNotice(st *store.Store, me store.SessionInfo, now time.Time, bin string) (string, func() error) {
	nothing := func() error { return nil }
	w, ok, err := openWaitOf(st, me)
	if err != nil || !ok || w.Told || w.Verdict(now) != store.WaitLanded {
		return "", nothing
	}
	caveat := riderCaveat(w)
	if caveat != "" {
		caveat = " " + caveat
	}
	what := targetsWithin(now, w.Targets, hookTargetsRoom, "`"+bin+" status` lists every one")
	if w.IsMail() {
		what = waitPhrase(now, w)
	}
	line := fmt.Sprintf("BUDDY: your wait LANDED — %s%s%s. `%s wait check` clears it; then stop the /loop that runs it.%s\n",
		what, handedPhrase(w, hookHandedRoom, bin), notePhrase(w), bin, caveat)
	return line, func() error { return st.MarkWaitTold(me.SessionID, w.Decl) }
}

// waitHelloLines is what hello's digest says about a wait, if anything.
//
// The same incarnation (a /compact start, or a second process on a live id;
// NOT a /clear, which mints a new session id and so finds no wait here at all,
// measured in D-034): the wait is still this session's, so it is restated with its
// verdict, and the scheduled check is questioned rather than assumed. The
// harness documents scheduled tasks as session-only and not written to disk;
// whether one survives a given kind of start was NOT measured (D-033,
// measurement 5), so the line asks the session to look, and re-arm only if
// nothing is scheduled — re-arming blind would run two loops.
//
// A predecessor's wait that ended with its run, still inside its deadline:
// named as the earlier run's, never as this session's, with the line that
// would declare it again — only the claims still open, because the others
// have landed.
func waitHelloLines(st *store.Store, si store.SessionInfo, now time.Time, codex bool, bin string) string {
	w, ok, err := st.WaitOf(si.SessionID)
	if err != nil || !ok {
		return ""
	}
	if w.IsOpen() && w.Incarnation == si.Incarnation {
		what := targetsWithin(now, w.Targets, hookTargetsRoom, "`"+bin+" status` lists every one")
		if w.IsMail() {
			what = waitPhrase(now, w)
		}
		head := fmt.Sprintf("BUDDY: you are WAITING on %s — declared %s ago, %s%s.",
			what, span(now.Sub(w.Since)), deadlinePhrase(now, w), notePhrase(w))
		// The advice follows the verdict and the tier, as the declaration's
		// does (Codex code pass): a wait that is over needs one check to take
		// its verdict, not a loop, and on a tier where a keep-alive does not
		// pay there is nothing to re-arm.
		label, pays, _ := cacheTier(sampleOf(st, si))
		switch {
		case codex:
			return head + " Run `" + bin + " wait check` in this Codex thread to read the verdict; automatic scheduling is unsupported and cache timing is unknown.\n"
		case w.Verdict(now) != store.WaitPending:
			return head + " Run `" + bin + " wait check` once to take the verdict; no loop needs arming.\n"
		case !pays:
			return head + " No keep-alive on the " + label + " cache tier.\n"
		default:
			return head + " The harness keeps scheduled checks for the session only, not on disk: if no /loop running `" + bin + " wait check` is scheduled here, re-arm it: /loop " + bin + " wait check\n"
		}
	}
	if w.Incarnation == si.Incarnation || w.Reason != "ended" || !now.Before(w.Deadline) {
		return ""
	}
	left := w.Deadline.Sub(now).Round(time.Minute)
	if left < time.Minute {
		left = time.Minute
	}
	arm := ""
	if _, pays, _ := cacheTier(sampleOf(st, si)); pays && !codex {
		arm = ", then /loop " + bin + " wait check"
	}
	if w.IsMail() {
		// The mail form of "its claims have all closed since" (D-208): what
		// arrived for the ended row is computed before any recipe is printed,
		// because a re-declaration takes a NEW watermark (a new incarnation's
		// row is not its own open mail wait) and would sleep over it.
		head := fmt.Sprintf("BUDDY: an earlier run of this session id was WAITING on mail (declared %s ago, deadline in %s); that wait ended with it.",
			span(now.Sub(w.Since)), span(w.Deadline.Sub(now)))
		if w.Mail.Found {
			return head + " Mail came since (" + arrivalPhrase(w.Mail) + "): " + readMailStep(w.Mail, bin) + "; nothing is left to wait for.\n"
		}
		block := " --block (under run_in_background)"
		if codex {
			block = ""
		}
		return head + " To wait again: " + bin + " wait --for-mail --until " + span(left) + block + arm + "\n"
	}
	// The earlier run's wait is closed, so `status` no longer shows it; the
	// claims it named that are still open are in `buddy ls`.
	head := fmt.Sprintf("BUDDY: an earlier run of this session id was WAITING on %s (declared %s ago, deadline in %s); that wait ended with it.",
		targetsWithin(now, w.Targets, hookTargetsRoom, "`"+bin+" ls` lists the open ones"), span(now.Sub(w.Since)), span(w.Deadline.Sub(now)))
	open := openTargets(w.Targets)
	if len(w.Targets) > 0 && len(open) == 0 {
		return head + " Its claims have all closed since: nothing is left to wait for.\n"
	}
	slugs := make([]string, 0, len(open))
	for _, t := range open {
		slugs = append(slugs, t.Slug)
	}
	flags, unpastable := onFlags(slugs)
	if len(open) > 0 && unpastable == len(open) {
		return head + " Its open claims' slugs cannot be pasted back as printed; `" + bin + " ls` lists them.\n"
	}
	// Never a command cut short: pasted, it would wait on fewer claims than
	// the earlier wait named, and nothing on the line would say which.
	if len(flags) > hookFlagsRoom {
		return head + fmt.Sprintf(" Its %d open claims are too many to write here as one command; `%s ls` lists them.\n", len(open), bin)
	}
	return head + " To wait again: " + bin + " wait" + flags + " --until " + span(left) + arm + unpastableNote(unpastable) + "\n"
}

// waiterNote is msg's arm for a recipient with a declared wait: the
// observation (declared when, last check when) and never a forecast of when
// the message will be read.
func waiterNote(st *store.Store, si store.SessionInfo, now time.Time) string {
	w, ok, err := openWaitOf(st, si)
	if err != nil || !ok {
		return "" // a note never costs the send (D-032)
	}
	// An unlanded mail wait is "mail" alone here (#154, D-244): waitPhrase's
	// definition of what lands one (a direct message after #N, never a
	// broadcast or its own send) is for the waiter, about 95 bytes on every
	// send to a session parked on mail; the sender of a direct message needs
	// only that the recipient waits on one.
	on := waitPhrase(now, w)
	if w.IsMail() && !w.Mail.Found {
		on = "mail"
	}
	return fmt.Sprintf("; it declared a wait %s ago on %s, %s, %s", span(now.Sub(w.Since)), on,
		deadlinePhrase(now, w), lastCheckPhrase(now, w))
}

// waitersOn lists the open waits that name claimID among their targets.
func waitersOn(st *store.Store, claimID string) ([]store.Wait, error) {
	waits, err := st.OpenWaits()
	if err != nil {
		return nil, err
	}
	var out []store.Wait
	for _, w := range waits {
		for _, t := range w.Targets {
			if t.ClaimID == claimID {
				out = append(out, w)
				break
			}
		}
	}
	return out, nil
}

// waitersPhrase renders waiters for release and WAITED ON: each label with
// the wait's age, and its verdict word when the clock and claims say it is
// over. Labels are peer text in a list: Field'ed, so each stays one token.
func waitersPhrase(st *store.Store, waits []store.Wait, now time.Time) string {
	labels := map[string]string{}
	if sessions, err := st.Sessions(store.ByLastSeen); err == nil {
		for _, si := range sessions {
			labels[si.SessionID] = si.Label
		}
	}
	parts := make([]string, 0, len(waits))
	for _, w := range waits {
		p := fmt.Sprintf("%s %s", fence.Field(labels[w.SessionID], 64), span(now.Sub(w.Since)))
		if w.Verdict(now) == store.WaitExpired {
			p += fmt.Sprintf(" (deadline passed %s ago)", span(now.Sub(w.Deadline)))
		}
		parts = append(parts, p)
	}
	return strings.Join(parts, ", ")
}

// ridersLines is WAITED ON's long form when any waiter declared --ready
// (D-049): one line per waiter, READY first, so the holder of a batched run
// reads who is in and who is not without a chat round. Every value is the
// waiter's own declaration or an observation with its age — "not ready" is
// "declared nothing ready", and the note is the waiter's own words about when
// (a prediction the ledger stores, never renders as state: no OVERDUE, Fable
// design pass). Labels are Field'ed and notes fenced, one waiter per line.
func ridersLines(st *store.Store, waits []store.Wait, now time.Time) (summary string, lines []string) {
	seen := map[string]store.SessionInfo{}
	if sessions, err := st.Sessions(store.ByLastSeen); err == nil {
		for _, si := range sessions {
			seen[si.SessionID] = si
		}
	}
	var ready, not []string
	for _, w := range waits {
		si := seen[w.SessionID]
		obs := fmt.Sprintf("declared %s ago, seen %s ago", span(now.Sub(w.Since)), age(now, si.LastSeen))
		if w.Verdict(now) == store.WaitExpired {
			obs += fmt.Sprintf(", its deadline passed %s ago", span(now.Sub(w.Deadline)))
		}
		note := ""
		if w.Note != "" {
			note = " — note " + strconv.Quote(fence.Line(w.Note, maxWaitNote))
		}
		if w.ReadySHA != "" {
			ready = append(ready, fmt.Sprintf("  %-24s READY at %s (%s)%s", fence.Field(si.Label, 64), shortSHA(w.ReadySHA), obs, note))
		} else {
			not = append(not, fmt.Sprintf("  %-24s not ready (%s)%s", fence.Field(si.Label, 64), obs, note))
		}
	}
	return fmt.Sprintf("%d READY, %d not", len(ready), len(not)), append(ready, not...)
}

// readyCommit resolves --ready to a full object name in the caller's tree:
// HEAD, a branch, a sha. Refused when git cannot name a commit by it — a
// declaration of readiness at a commit that does not exist would hand the
// integrator nothing (D-049). Anything that begins with "-" is refused before
// it reaches git's argv.
func readyCommit(dir, rev string) (string, error) {
	if strings.HasPrefix(rev, "-") {
		return "", fmt.Errorf("--ready %s: a commit, not an option; nothing was recorded", strconv.Quote(fence.Line(rev, 64)))
	}
	// Two steps, never `rev^{commit}` in one (Codex code pass): appended
	// to a path revision, the suffix becomes part of the PATH — with a
	// tracked file literally named `x^{commit}`, `HEAD:x` + `^{commit}`
	// resolves to that file's blob, and a blob would be recorded as the
	// commit a rider is ready at. The revision is resolved to an object name
	// first, and only a full name is then peeled to a commit.
	nope := fmt.Errorf("--ready %s names no commit here (git rev-parse --verify found none); nothing was recorded",
		strconv.Quote(fence.Line(rev, 64)))
	obj, err := baseGit(dir, "rev-parse", "--verify", "-q", rev)
	if err != nil || !isSHA(obj) {
		return "", nope
	}
	out, err := baseGit(dir, "rev-parse", "--verify", "-q", obj+"^{commit}")
	if err != nil || !isSHA(out) {
		return "", nope
	}
	return out, nil
}

// slotPrefix is the reserved home of resource slots (D-035, issue #27): a
// claim on `.buddy/slot/<name>` reserves a shared resource — the test box,
// a serialized tier, `main` during a land — rather than a file. Nothing is
// built for it: NormalizeScope consults no filesystem, a claim is already
// exclusive, `release` frees it, `wait --on` queues on it and `who` counts
// the queue. The prefix NAMES the convention, and a refusal under it says
// what kind of thing was refused. The measured failure it answers was a slot
// protocol that lived in chat ("ask before you start") and so had no state:
// four suites ran against a serialized hour-long tier, assembled out of four
// individually correct permissions.
//
// A register with counted capacity was cut until a counted resource is
// measured contended; a capacity-1 claim is the whole mechanism here.
const slotPrefix = store.SlotPrefix // one spelling: claimScopes refuses --shared on it (D-042)

// isSlot reports whether a scope lies under the slot prefix, by invariant
// 14's containment on invariant 13's fold — the same comparison the conflict
// scan makes, so `.Buddy/Slot/box` is a slot exactly when it collides with
// `.buddy/slot/box`, and `.buddy/slots/x` is not one.
func isSlot(scope string) bool {
	f := store.Fold(scope)
	return f == slotPrefix || strings.HasPrefix(f, slotPrefix+"/")
}

// slotNote is the line a refusal prints when what is in the way is a resource
// slot: without it the refusal reads like a file collision, and the refused
// session's natural next move — go ahead, it is only a path — is exactly the
// overlapping run the slot exists to prevent. Either side of a conflict can
// be the slot (a held `.buddy` contains every slot; a requested `.buddy/slot`
// asks for all of them), and the held side is named when both are.
func slotNote(conflicts []store.Conflict) string {
	seen := map[string]bool{}
	var slots []string
	for _, c := range conflicts {
		s := ""
		switch {
		case c.Scope == "":
			continue
		case isSlot(c.Their):
			s = c.Their
		case isSlot(c.Scope):
			s = c.Scope
		default:
			continue
		}
		if !seen[store.Fold(s)] {
			seen[store.Fold(s)] = true
			slots = append(slots, s)
		}
	}
	switch len(slots) {
	case 0:
		return ""
	case 1:
		return "SLOT: " + scopeList(slots) +
			" is a shared resource, not a file — do not start the job it guards until it frees; buddy who <slug> counts who else is waiting\n"
	default:
		return "SLOT: " + scopeList(slots) +
			" are shared resources, not files — do not start the jobs they guard until they free; buddy who <slug> counts who else is waiting\n"
	}
}

// waitSuggestion is the line a refused claim prints after its REFUSED lines:
// the command that would declare a wait on every claim in the way. It
// SUGGESTS and never registers — a refusal is a fact about a claim, not
// about what the refused session means to do next (D-016: declared or
// nothing).
func waitSuggestion(conflicts []store.Conflict, bin string) string {
	seen := map[string]bool{}
	var slugs []string
	for _, c := range conflicts {
		if c.Slug == "" || seen[c.Slug] {
			continue
		}
		seen[c.Slug] = true
		slugs = append(slugs, c.Slug)
	}
	flags, unpastable := onFlags(slugs)
	switch {
	case len(slugs) == 0:
		return ""
	case flags == "":
		return "to be told when it frees: " + bin + " wait --on <slug> — the slug(s) above cannot be pasted back as printed, so none is written as a command\n"
	default:
		return "to be told when it frees: " + bin + " wait" + flags + unpastableNote(unpastable) + "\n"
	}
}
