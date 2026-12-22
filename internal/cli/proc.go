package cli

// The process a hook arrived from, and whether it is still there.
//
// WHY THIS EXISTS (D-025). The SessionEnd hook carries a session id and no
// incarnation, so `bye` could only say "end whichever incarnation of this id
// is live" — and a delayed bye from a dead incarnation ended a LIVE one
// (`claude --resume` keeps the id). The one thing the old and the new
// incarnation provably do not share is the harness PROCESS that spawns their
// hooks. Measured 2026-09-20 on this box, 17 of 17 sampled hook processes
// had the claude process as their DIRECT parent, and `kern.procargs2` names
// it: exec path `.../bin/claude`, argv[0] `claude`. (`p_comm` did NOT — the
// kernel records the basename of the file actually exec'd, which for the
// launcher was a version string such as `2.1.278`; matching on it would never
// have anchored. Measured before it was believed. Since the app-bundle layout
// it reads `claude`, for a session and a background lane alike: D-282.)
//
// THE ANCHOR IS FOUND BY NAME, NOT BY DEPTH. "The hook's parent" breaks the
// moment an operator wraps the hook line in `timeout` or a script: the
// wrapper is short-lived, a session anchored to it is dead by bye time, and
// the Codex design pass showed that the "dead anchor, so end" arm then
// recreates the very defect. Walking up until a process NAMED claude is
// found goes through any wrapper and stops at the harness, and finding no
// such ancestor within 16 hops records NO anchor — the session is unbound
// and its bye behaves as it always did, which is the honest degraded state
// rather than a fence that fires on the wrong process.
//
// THE PID TRAVELS WITH ITS BIRTH TIME. A pid is a recycled number; the
// process's start time as the kernel reports it is not. Liveness is "this
// pid exists AND was born when we recorded" — a recycled pid reads as dead.
//
// Nothing here is identity: identity stays (session_id, incarnation). This
// is the proof `bye` carries of WHICH process is saying it, and the charter
// says so (GIVEN 10, amended by D-025).

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/JsizzleR/buddy-system/internal/store"
)

// harnessNames are the executable basenames a registration is anchored to.
// Only the compiled `claude` binary is known; an npm-installed harness runs
// as `node` and is deliberately NOT matched — a hook written in node would
// anchor to itself, which is the wrapper failure above wearing a different
// name. Such a setup records no anchor and stays unbound.
var harnessNames = map[string]bool{"claude": true}

// maxAnchorHops bounds the walk. Measured depth is 1; a shell and a wrapper
// or two is the most a hook line can add.
const maxAnchorHops = 16

// procInfo is the platform seam: the parent pid, the names the process goes
// by (its exec path, then its argv[0]; either may be missing, and the order is
// what harnessMatch reads argv[0] by), and its start time. ok is false when
// the pid does not exist or the platform cannot answer. Implemented in
// proc_darwin.go; proc_other.go answers false for everything, which leaves
// every session on that platform unbound.

// lastProcErr is the error the most recent procInfo drew from the kernel,
// for procAlive to classify through procGone. Not concurrent: hooks are
// single-threaded and the roster reads pids one at a time.
var lastProcErr error

// harnessProc is the anchor a walk found: the process, and whether it was
// recognised by a RETITLED argv[0] (see harnessMatch). A retitled anchor is
// read as a process the harness's daemon spawned, which is the shape measured,
// not a session started from a terminal, and hello records no terminal handle
// for it (D-058).
type harnessProc struct {
	Ref      store.ProcRef
	Retitled bool
}

// harnessMatch says whether a process's names (procInfo's: the exec path, then
// argv[0]; either may be missing) make it the harness, and whether its argv[0]
// is the RETITLE.
//
// THE RETITLE (D-058, #50). A `claude --bg` lane is a process the claude
// daemon spawns, and it renames its own argv to the single string
// `claude bg-spare` (measured 2026-09-27, 2.1.283: procargs2's argv[0] is
// "claude bg-spare", one string with a space in it; its exec path is the
// versioned file, base "2.1.283"). Neither name's base is `claude`, so the
// walk went on past the lane and its pty host and stopped at the shared
// `…/bin/claude daemon`: the row named the daemon's pid, which outlives every
// lane, and bye's fence judged the daemon instead of the lane. The lane is
// the hook's DIRECT parent (measured: a hook's ppid was the pid `claude
// agents --json` reports), so matching the retitle stops the walk there.
//
// argv[0] IS JUDGED BEFORE THE EXEC PATH (D-282, #206). D-058 let an exact name
// on either win over the retitle, which held only while a lane's exec path
// ended in a version. From 2.1.349 that path is a symlink into an app bundle,
// and the lane is exec'd by the resolved one (measured on 2.1.354:
// `…/claude.app/Contents/MacOS/claude`, argv[0] still "claude bg-spare"), so
// the exec path matched exactly, the lane read as an interactive session, and
// its row named the pane of whoever started the daemon: the pane a
// coordinator closes. What the process calls itself is what tells the two
// apart; its exec path's base name no longer does. An interactive
// session's argv[0], as measured, is `claude` or a path to it, exact either
// way; one started under a chosen argv[0] of `claude <word>` reads as a lane
// and loses its pane, which is the honest side to be wrong on.
//
// EXACTLY the word `claude` before the first space, and never a path: the
// harness writes the bare word, and a looser rule would let an exec path
// with a space in it ("/Users/x/claude stuff/bin/node") or a lookalike
// ("claudette x") anchor a session. Beside an argv[0] the exec path is never
// read as a retitle, and an argv[0] whose BASE is `claude` is exact before it can be one: a
// relative "claude stuff/bin/claude" is a path to the harness, and calling it
// a retitle would drop an interactive session's pane (Codex design pass).
//
// If a later harness stops retitling, a lane matches exactly and can name the
// daemon starter's pane again, and nothing here can notice.
func harnessMatch(names []string) (match, retitled bool) {
	if len(names) == 0 {
		return false, false
	}
	// With one name procInfo cannot say which it is; it is read as argv[0].
	argv0 := names[len(names)-1]
	if harnessNames[filepath.Base(argv0)] {
		return true, false
	}
	if first, rest, ok := strings.Cut(argv0, " "); ok && rest != "" && harnessNames[first] {
		return true, true
	}
	for _, name := range names[:len(names)-1] {
		if harnessNames[filepath.Base(name)] {
			return true, false
		}
	}
	return false, false
}

// anchorProc finds the harness process this hook was spawned by, or reports
// that there is none.
func anchorProc() (harnessProc, bool) {
	return anchorWalk(os.Getppid(), procInfo)
}

// anchorWalk is the walk over an injected process lookup, so the tree a
// test describes is the only tree it reads (the suite runs under a claude
// process of its own; see Env.Anchor).
func anchorWalk(pid int, info func(int) (int, []string, int64, bool)) (harnessProc, bool) {
	for hop := 0; hop < maxAnchorHops && pid > 1; hop++ {
		ppid, names, born, ok := info(pid)
		if !ok {
			return harnessProc{}, false
		}
		if match, retitled := harnessMatch(names); match {
			return harnessProc{Ref: store.ProcRef{PID: pid, Born: born}, Retitled: retitled}, true
		}
		pid = ppid
	}
	return harnessProc{}, false
}

// procAlive reports whether the registered process is still the process
// that registered: it exists, and — when a birth time was recorded — it was
// born then. It is the `alive` seam ByeFrom takes, and its failure
// direction matters: a wrong "alive" keeps a session live until the
// operator looks; a wrong "dead" is the delayed-bye defect. So a pid that
// exists with an UNKNOWN birth time (the platform could not say) is alive.
func procAlive(p store.ProcRef) bool {
	if p.PID <= 0 {
		return false
	}
	_, _, born, ok := procInfo(p.PID)
	if !ok {
		// Dead only when the kernel said "no such process"; any other
		// answer is "cannot say", and cannot-say is alive.
		return !procGone(lastProcErr)
	}
	return p.Born == 0 || born == 0 || born == p.Born
}

// terminalHandle is the terminal the harness inherited its environment from,
// as "<provider>:<id>": a herdr pane, else a tmux pane, else nothing. It is
// reported at registration for the OPERATOR — "which window is this row" —
// and buddy never acts on it; the value is fenced wherever it is rendered
// because it is read from an environment and printed into other sessions'
// context. Only a hook-driven hello records it: a hand-run hello from the
// operator's own terminal would record the operator's pane.
func terminalHandle(env Env) string {
	if v := env.getenv("HERDR_PANE_ID"); v != "" {
		return "herdr:" + v
	}
	if v := env.getenv("TMUX_PANE"); v != "" {
		return "tmux:" + v
	}
	return ""
}
