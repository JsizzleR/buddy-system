package cli

import (
	"errors"
	"flag"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/JsizzleR/buddy-system/internal/fence"
	"github.com/JsizzleR/buddy-system/internal/store"
)

// extend.go — `buddy extend`, the finish-up allowance (D-270, issue #192).
//
// THE FAILURE. A lane at its handoff size hands its claims on and a successor
// starts cold in its worktree (D-254). For a lane with one review round and a
// message left, the successor's start (a cold prompt write, then the design,
// the diff and the report read again) can cost more than finishing would have.
// D-142 had accepted such overruns; the 2026-11-13 decision ended that, because
// what it let through was not only finishing: 129 of 184 sessions in the
// busiest project ran past 300k, $852 of requests at 300k or more.
//
// So the overrun is now a RECORD, per session, by its coordinator, up to a
// maximum the operator declares. A row in the ledger and not a message,
// because a message is never control (invariant 4); and advice, because the
// size is an observation (invariant 10): nothing here or in the gate refuses a
// tool call, and at the granted size the session does what D-254 says.
//
// IT TELLS THE LANE (#222, D-286). The grant alone was heard by nobody until
// the lane's next look at the roster, so each extension took a second call,
// `buddy msg`, and one forgotten left a lane handing off under a grant. The
// notice is the hand-on's (release --to): queued after the row commits, its
// failure said and never the grant's, the row still the only thing that counts.

// extendForMax bounds --for, in bytes: one line of a report.
const extendForMax = 512

func cmdExtend(args []string, env Env) error {
	if len(args) == 0 || strings.HasPrefix(args[0], "-") {
		return errors.New(usageExtend)
	}
	target := args[0]
	fs := flag.NewFlagSet("extend", flag.ContinueOnError)
	at := fs.String("at", "", "the size the session now hands off at, in tokens (400k)")
	left := fs.String("for", "", "what is left to finish: recorded, never checked")
	session := fs.String("session", "", "session id of the CALLER (default: resolve from env, then the worktree)")
	if help, err := parseFlags(fs, args[1:], usageExtend, env); help || err != nil {
		return err
	}
	if err := noStray("extend", fs, usageExtend); err != nil {
		return err
	}
	size := declaredWindow(*at)
	if size == 0 {
		return usageRefusal(fmt.Sprintf("--at needs a size in tokens, as 400k, got %s; nothing was granted",
			strconv.Quote(fence.Line(*at, 64))), usageExtend)
	}
	// The list is the whole of "nearly done" that is recorded, so an empty one
	// is refused; what it says is never judged.
	note := strings.TrimSpace(*left)
	if note == "" || len(note) > extendForMax {
		return usageRefusal(fmt.Sprintf("--for needs what is left to finish, in 1 to %d bytes, got %d; nothing was granted",
			extendForMax, len(note)), usageExtend)
	}
	most := declaredWindow(env.getenv(EnvHandoffMax))
	if most == 0 {
		return fmt.Errorf("refused: no maximum is declared (%s is %s), so no size is granted: it is the operator's to declare, in settings' env block",
			EnvHandoffMax, unsetOr(env.getenv(EnvHandoffMax)))
	}
	if size > most {
		return fmt.Errorf("refused: %s is past the %s maximum (%s), the operator's; nothing was granted", fence.Line(*at, 64), tokens(most), EnvHandoffMax)
	}
	st, rc, err := mustFleetLedger(env.Cwd, env)
	if err != nil {
		return err
	}
	defer st.Close()
	if err := fleetRefusal(rc, "extend", fleetNoExtend); err != nil {
		return err
	}
	project := mainCheckoutName(filepath.Dir(rc.ledger))
	if project == "" {
		return errors.New("refused: this repository's main checkout has no name, so no claim orc-<project> names its coordinator")
	}
	me, err := whoAmI(st, env, *session)
	if err != nil {
		return err
	}
	tgt, err := resolveTargetQuiet(st, target)
	if err != nil {
		return err
	}
	to, g, err := st.GrantHandoff(me.SessionID, me.Incarnation, "orc-"+project, tgt,
		store.HandoffGrant{Size: size, Max: most, Note: note})
	var no store.ErrGrantRefused
	if errors.As(err, &no) {
		return fmt.Errorf("refused: %s; nothing was granted", fence.Line(no.Why, 512))
	}
	if err != nil {
		return fencedErr(err)
	}
	seen := "no prompt of it observed yet"
	if g.Prompt > 0 {
		seen = "last observed at " + tokens(g.Prompt)
	}
	line := fmt.Sprintf("%s hands off at %s (%s)%s, for: %s", fence.Line(to.String(), 128), tokens(size), seen,
		grantCounts(env, size), fence.Line(note, extendForMax))
	wake := ""
	if to.ID != me.SessionID { // a coordinator extending itself has just read it
		var clause string
		clause, wake = tellExtended(st, rc, env, to, size, note)
		line += clause
	}
	fmt.Fprintln(env.Stdout, line)
	if wake != "" {
		writeWakeCopy(env, "buddy: %s\n", wake)
	}
	// The grant is heard only where the session's OWN hooks declare both
	// variables, which this process cannot see; its `buddy who` can.
	fmt.Fprintln(env.Stdout, "its own `buddy who` shows a HANDOFF row, and says whether its hooks count it")
	return nil
}

// tellExtended queues the granted session's notice and returns the result
// line's clause for it, led by "; ", and the wake's stderr copy ("" for none).
// Every clause `msg` appends that asks the sender to act is here, because this
// call replaces that msg: the wake (D-041) and the owed mail wait (D-247).
func tellExtended(st *store.Store, rc repoContext, env Env, to store.Target, size int64, note string) (clause, wake string) {
	body := fmt.Sprintf("EXTENDED to %s (buddy extend, D-270), to finish: %s. It counts only if your own `buddy sessions` row says `granted`; if not, hand off at your size.", tokens(size), note)
	if at := declaredWindow(env.getenv(EnvHandoffAt)); at != 0 && size <= at {
		// The newest grant stands, so this one withdraws any before it, by the
		// GRANTER's declaration: the lane may declare a smaller size, under
		// which it extends (Codex code pass), so its own row decides here too.
		body = fmt.Sprintf("GRANTED only %s (buddy extend, D-270), no more than the %s declared where it was granted: hand off at your declared size, unless your own `buddy sessions` row says `granted`. Left: %s", tokens(size), tokens(at), note)
	}
	failed := func(why string) (string, string) {
		return "; telling it FAILED (the grant stands): " + fence.Line(why, 256) + " — `buddy msg` it yourself", ""
	}
	// msg's own refusal: ids that disagree would sign this `operator`, and a
	// --session names the caller, not the sender (Codex code pass).
	if _, _, err := environmentSession(env); err != nil {
		return failed(err.Error())
	}
	sender, unregistered := senderFor(st, env, "")
	sid, known := senderSession(st, env)
	rcpt := observe(st, env, to.ID) // before the insert, as msg reads it
	// A message goes to the session id, a grant to one incarnation: a `/clear`
	// or an exit since the grant leaves nobody it is true for.
	if rcpt.ok && (!rcpt.si.Live() || rcpt.si.Incarnation != to.Incarnation) {
		return "; not told: it ended or registered anew just after the grant, which ended with that incarnation", ""
	}
	id, err := st.Send(to, sender, body, store.SendOpts{SenderSession: sid, SenderKnown: known})
	if err != nil {
		return failed(err.Error())
	}
	// "queued", never "told": delivery is the recipient's act (D-032).
	clause = fmt.Sprintf("; notice queued for it: message #%d", id)
	if unregistered != "" {
		clause += "; " + unregisteredClause(env, unregistered)
	}
	rcpt.idleAfterSend(st)
	w, isWake := wakeClause(st, env, rcpt, nowOf(env), id)
	if w != "" {
		clause += "; " + w
	}
	if owed := owedAtSend(st, rc, env); owed != "" {
		clause += "; " + owed
	}
	if isWake {
		wake = fmt.Sprintf("message #%d to %s is queued; %s", id, fence.Line(to.String(), 128), w)
	}
	return clause, wake
}

// grantCounts is what a granted size comes to under this process's own
// declarations, "" when it is counted whole: a clause, led by a space.
func grantCounts(env Env, size int64) string {
	at, most := declaredWindow(env.getenv(EnvHandoffAt)), declaredWindow(env.getenv(EnvHandoffMax))
	switch got := grantedSize(at, most, size); {
	case at == 0:
		return fmt.Sprintf(" (not counted here: no %s is declared, so no session is told)", EnvHandoffAt)
	case most == 0:
		return fmt.Sprintf(" (not counted here: no %s is declared)", EnvHandoffMax)
	case got == at:
		return fmt.Sprintf(" (extends nothing here: it hands off at %s, %s)", tokens(at), EnvHandoffAt)
	case got < size:
		return fmt.Sprintf(" (counted as %s here: %s)", tokens(got), EnvHandoffMax)
	}
	return ""
}

// unsetOr renders a variable's value for a refusal.
func unsetOr(v string) string {
	if strings.TrimSpace(v) == "" {
		return "not set"
	}
	return strconv.Quote(fence.Line(v, 64)) + ", not a size"
}
