package cli

// A -wal or -shm beside a writable ledger that refuses this process a write
// (issue #148, D-243).
//
// THE FAILURE. A gate call over a 0444 ledger in a writable directory makes
// both sidecars itself, with the ledger's mode, and a read-only connection
// cannot take the lock the last close's checkpoint-and-delete needs, so they
// stay (D-240). Re-mode the ledger alone to 0644 and every write fails
// `attempt to write a readonly database (8)`: `claim` with that bare line,
// `hello` and `beat` into the hook wiring's `2>/dev/null; exit 0`, while
// `status` and the gate keep reading. D-084's cause text did not fire: it
// fires only when the ledger FILE refuses an O_RDWR open, and this one did not.
// A session's claims and lifecycle stopped recording and nothing it could see
// said why.
//
// WHAT THIS DOES. Two views, neither a verdict:
//   - a verb whose ledger access failed (errVerb; looksLikeLedgerAccess's two
//     families, extended codes and the flattened string, not code 8 alone),
//     over a ledger whose own O_RDWR open succeeds, has each existing sidecar
//     that refuses an O_RDWR open named, with what would restore it;
//   - `buddy status` prints one SIDECAR line when the ledger it read takes the
//     write and has such a sidecar, because the lifecycle hooks discard stderr and status is what a
//     session runs when something looks wrong.
//
// AN OPEN, NOT A STAT. Mode bits miss a sidecar owned by another user (0644
// reads writable to a mode check), a seatbelt's deny (modes say writable, the
// open says EPERM) and a `chflags uchg` file; the OS answer is the evidence,
// and the stat only says what to do about it. No create, no truncate, no
// write, no unlink: a -wal can hold claims the ledger file does not yet, and
// a chmod is the operator's to run, not ours (the Fable and Codex design
// passes; D-084 already cut repair-and-retry).
//
// ONLY AFTER EVERY STORE HANDLE IS CLOSED. Closing any descriptor on a file
// drops every fcntl lock this process holds on it (D-240's trap), and SQLite
// holds its -shm locks through its own descriptor: a probe beside a live
// connection could hand a peer the "last connection" reading. errVerb calls
// this after the verb returned, and status after closing its store.
//
// OBSERVED, NOT PROVEN. The probe runs after the failure, so it can see a
// sidecar re-moded since, either way: the text says what it saw "after the
// failure" and never that it was the cause. Absent, not a regular file, or
// writable by the time of the probe: nothing is added.
//
// CUT: preventing the stale sidecar at the gate's open (`immutable=1` read
// stale, D-240's mutant; SQLite's readonly_shm turns a judged row into a
// refused one, which D-240 pins; a chmod after the open makes the gate write
// modes), and a mode-bits check (above). The gate and commit-gate never come
// here.

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"github.com/JsizzleR/buddy-system/internal/fence"
)

// ledgerTrail is Env.opened: the ledger paths one verb asked SQLite to open.
type ledgerTrail struct{ paths []string }

// noteLedger records p as a ledger this verb opens. A no-op outside errVerb.
func (e Env) noteLedger(p string) {
	if e.opened != nil {
		e.opened.paths = append(e.opened.paths, p)
	}
}

// holds reports whether fi is one of the ledgers recorded, by file identity.
// No record (a nil trail, outside errVerb, or one no open was noted in, the
// verb having failed before any) holds every ledger: D-084's rediscovery
// stands where nothing better is known.
func (lt *ledgerTrail) holds(fi os.FileInfo) bool {
	if lt == nil || len(lt.paths) == 0 {
		return true
	}
	for _, p := range lt.paths {
		if pi, err := os.Stat(p); err == nil && os.SameFile(pi, fi) {
			return true
		}
	}
	return false
}

// sidecarRefusal is one sidecar that refused this process an O_RDWR open.
type sidecarRefusal struct {
	path string
	wal  bool
	why  error // the open's errno: EACCES or EPERM
	// What the two lstats around the open saw. settled is false when they
	// disagree (the file was replaced or re-moded mid-probe) or the second
	// failed: then no remedy is derived from either.
	settled bool
	mode    fs.FileMode
	uid     uint32
	hasUID  bool
}

// refusedSidecars probes the -wal and -shm beside ledger (resolved through a
// symlink first, since SQLite names its sidecars after the file it opened)
// and returns the ones that exist as regular files and refuse an O_RDWR open
// with EACCES or EPERM.
func refusedSidecars(ledger string) []sidecarRefusal {
	return probeSidecars(ledger, nil)
}

// probeSidecars is refusedSidecars with between run after a sidecar's first
// lstat and before its open: the seam a test replaces the file through
// mid-probe. A parameter, not a package variable, so that test stays
// parallel with the rest.
func probeSidecars(ledger string, between func(path string)) []sidecarRefusal {
	if real, err := filepath.EvalSymlinks(ledger); err == nil {
		ledger = real
	}
	var out []sidecarRefusal
	for _, suf := range []string{"-wal", "-shm"} {
		p := ledger + suf
		before, err := os.Lstat(p)
		if err != nil || !before.Mode().IsRegular() {
			continue // absent, or nothing SQLite made: not ours to judge
		}
		if between != nil {
			between(p)
		}
		denied, why := writeDenied(p)
		if !denied {
			continue
		}
		r := sidecarRefusal{path: p, wal: suf == "-wal", why: why}
		after, err := os.Lstat(p)
		if err == nil && os.SameFile(before, after) && before.Mode() == after.Mode() {
			r.settled = true
			r.mode = after.Mode().Perm()
			if st, ok := after.Sys().(*syscall.Stat_t); ok {
				r.uid, r.hasUID = st.Uid, true
				if bst, ok := before.Sys().(*syscall.Stat_t); !ok || bst.Uid != st.Uid {
					r.settled = false
				}
			}
		}
		out = append(out, r)
	}
	return out
}

// shellQuoted is p single-quoted for a shell, or false when it cannot be
// printed as a command safely: the fence would change it (a control
// character, a literal ⏎, past 512 bytes) or it holds a single quote.
func shellQuoted(p string) (string, bool) {
	if p == "" || fence.Line(p, 512) != p || strings.Contains(p, "'") {
		return "", false
	}
	return "'" + p + "'", true
}

// advice is what a refusal's text says: why the sidecar refuses, as far as the
// stat can tell, and what restores it. euid is this process's.
func (r sidecarRefusal) advice(euid uint32) (cause, fix string) {
	switch {
	case !r.settled:
		cause = "it changed while it was inspected, so nothing here says why"
		fix = "run the verb again; if it fails the same way, ask the operator"
	case errors.Is(r.why, syscall.EPERM):
		cause = "a sandbox or a file flag (chflags uchg) refuses it, not its mode"
		fix = "ask the operator, or request sandbox escalation; a chmod alone will not restore it"
		if r.mode&0o600 != 0o600 {
			// Fable, finding 3: a 0444 file under a flag needs both.
			cause += fmt.Sprintf(", and its mode %04o lacks owner read or write as well", r.mode)
			fix += ", and it needs one as well once that is lifted"
		}
	case r.hasUID && r.uid != euid:
		cause = fmt.Sprintf("it belongs to uid %d, not this process's uid %d", r.uid, euid)
		fix = "ask its owner or the operator to restore write access; a chmod of yours would be refused"
	case r.mode&0o600 == 0o600:
		cause = fmt.Sprintf("you own it and its mode %04o has owner read and write, so something else (an ACL, a sandbox) refuses it", r.mode)
		fix = "ask the operator"
	default:
		// An O_RDWR open needs read as well as write (Fable, finding 2: a
		// 0000 file given u+w alone still refuses it).
		perm, lacks := "u+w", "owner write"
		if r.mode&0o400 == 0 {
			perm, lacks = "u+rw", "owner read and write"
			if r.mode&0o200 != 0 {
				perm, lacks = "u+r", "owner read"
			}
		}
		cause = fmt.Sprintf("you own it and its mode %04o lacks %s", r.mode, lacks)
		if q, ok := shellQuoted(r.path); ok {
			fix = "chmod " + perm + " " + q
		} else {
			fix = "restore its " + lacks + " permission (chmod " + perm + " on that file)"
		}
	}
	// The caution rides on the cause, never after the fix: a fix line is
	// what a reader copies into a shell, and `chmod u+w '<f>'; never delete
	// it` would run "never" (the Codex code pass's finding 1 was the same
	// class: a trailing period made the copied chmod name another file).
	if r.wal {
		cause += "; never delete it: it can hold claims the ledger file does not yet"
	}
	return cause, fix
}

// errnoText is the open's error as one fenced phrase.
func (r sidecarRefusal) errnoText() string {
	return fence.Line(r.why.Error(), 64)
}

// explainSidecars appends, to a verb's failed ledger access, every refused
// sidecar beside a ledger the verb opened whose own O_RDWR open succeeds.
// The original error stays first and unchanged, and so does the exit status
// (errVerb reads it from err's chain, which %w keeps).
func explainSidecars(err error, env Env) error {
	if env.opened == nil {
		return err
	}
	var b strings.Builder
	euid := uint32(os.Geteuid())
	seen := map[string]bool{}
	for _, p := range env.opened.paths {
		real, rerr := filepath.EvalSymlinks(p)
		if rerr != nil || seen[real] {
			continue
		}
		seen[real] = true
		// The ledger file itself must take the write: one that refuses it is
		// D-084's case (or, beside a rediscovered ledger, not this text's to
		// guess at), and a sidecar beside it explains nothing more.
		f, oerr := os.OpenFile(real, os.O_RDWR, 0)
		if oerr != nil {
			continue
		}
		f.Close()
		for _, r := range refusedSidecars(real) {
			cause, fix := r.advice(euid)
			fmt.Fprintf(&b, "\n  after the failure, this process could not open %s for writing (%s): %s.\n  fix: %s",
				fence.Line(r.path, 512), r.errnoText(), cause, fix)
		}
	}
	if b.Len() == 0 {
		return err
	}
	return fmt.Errorf("%w%s", err, b.String())
}

// sidecarStatusLine prints status's one SIDECAR line when the ledger it read
// has a sidecar this process may not write, and nothing otherwise. Called with
// status's store closed (the header says why). A view: it grants, refuses and
// repairs nothing, and status's exit status does not depend on it.
func sidecarStatusLine(env Env, ledger string) {
	if ledger == "" {
		return
	}
	// The ledger file must take the write first, as explainSidecars asks:
	// over a 0444 ledger status's own open makes 0444 sidecars (D-240 O1),
	// and naming them with a chmod each would cure nothing while the file
	// itself refuses. That is D-084's case, the verb's to explain (the Fable
	// cross-check, finding 1).
	f, err := os.OpenFile(ledger, os.O_RDWR, 0)
	if err != nil {
		return
	}
	f.Close()
	refused := refusedSidecars(ledger)
	if len(refused) == 0 {
		return
	}
	euid := uint32(os.Geteuid())
	parts := make([]string, 0, len(refused))
	for _, r := range refused {
		cause, fix := r.advice(euid)
		parts = append(parts, fence.Line(r.path, 512)+" ("+r.errnoText()+"; "+cause+"; fix: "+fix+" )")
	}
	subject := "a file beside the ledger refused"
	if len(refused) > 1 {
		subject = strconv.Itoa(len(refused)) + " files beside the ledger refused"
	}
	// "refused ... when probed" and "while it does", never "every write
	// fails": the probe is one moment, and a file re-moded since would make
	// a present-tense claim false (the Codex code pass, finding 3).
	fmt.Fprintf(env.Stdout, "SIDECAR      %s this process a write when probed; while one does, every write to the ledger fails (claim, hello, beat; the hooks print nothing): %s\n",
		subject, strings.Join(parts, "; "))
}
