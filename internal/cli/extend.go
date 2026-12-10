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
	fmt.Fprintf(env.Stdout, "%s hands off at %s (%s)%s, for: %s\n", fence.Line(to.String(), 128), tokens(size), seen,
		grantCounts(env, size), fence.Line(note, extendForMax))
	// The grant is heard only where the session's OWN hooks declare both
	// variables, which this process cannot see; its `buddy who` can.
	fmt.Fprintln(env.Stdout, "nothing tells it: send it a message; its own `buddy who` then shows a HANDOFF row, and says whether its hooks count it")
	return nil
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
