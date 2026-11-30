package cli

// A RUNNING MAIL BLOCK, AS AN OBSERVATION (D-249, issue #169).
//
// THE COST. A sender delivers the harness wake address after a `buddy msg`
// to a quiet session (D-039), and a session parked on `buddy wait --for-mail
// --block` under run_in_background is quiet: it ended its turn. But its block
// exits on that very message, and the harness's completion notice is a wake
// of its own (D-208), so the sender's SendMessage was a request spent for
// nothing and, where both arrived, the recipient ran a second turn. Measured
// (docs/TAIL-HANDOFF-RESEARCH.md section 5, B2): 397 M prompt tokens over
// four weeks, 350 M of them in the last two.
//
// WHY THE LEDGER ALONE CANNOT SAY IT. A mail wait's row is the same with
// --block and without it, and nothing records that the block is still
// running (D-242's Recorded open 4): a mail wait declared without --block, or
// whose block ended or was killed, is woken by nothing. Telling a sender
// "no wake needed" on the row alone would leave that message unread until the
// session's next turn, which may never come by itself. A column would be a
// schema change; a pid would need a process probe of argv. So the block holds
// an flock(2) on a file named for its declaration while it polls, and `msg`
// asks with a non-blocking shared lock whether anything holds it. The kernel
// drops the lock when the process dies however it dies, so a killed block
// reads as no block, and a block that is still starting, or exiting, reads as
// none too: both arms then name the wake, the old behaviour, never a skipped
// one (a block suspended by SIGSTOP keeps its lock: D-249, Recorded open).
// The file is keyed to the declaration's own `decl` (a random token the
// store mints, checked here as 16 hex digits before it becomes a path), so a
// replacing declaration, which a block already treats as another wait, never
// reads as this one's block.
//
// WHERE. ~/.buddy/blocks, beside ~/.buddy/mem: the sender and the waiter are
// the one machine user (invariant 6), and a HOME that differs between them
// finds no file, which names the wake. Never beside a ledger: a fleet's
// directory refuses a repository's sidecars (D-240), and nothing else needs
// to know this directory exists. A file whose block was killed stays, empty
// and unlocked, reading as no block; nothing sweeps it (one per killed block,
// zero bytes).
//
// IT REFUSES AND GRANTS NOTHING (invariant 10): it decides only whether one
// clause of a result line names an address or says none is needed.

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
)

const blocksDirRel = ".buddy/blocks"

// blockLockPath is the lock file for declaration decl, or "" when there is
// no HOME or decl is not the token the store mints.
func blockLockPath(env Env, decl string) string {
	home := env.getenv("HOME")
	if home == "" || !isDeclToken(decl) {
		return ""
	}
	return filepath.Join(home, blocksDirRel, decl+".lock")
}

func isDeclToken(s string) bool {
	if len(s) != 16 {
		return false
	}
	for _, c := range s {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}

// holdBlockLock takes the exclusive lock for decl and returns what drops it.
// Any failure holds nothing and returns a no-op: a sender then names the wake,
// as before this existed, and the block itself never fails on it.
func holdBlockLock(env Env, decl string) func() {
	p := blockLockPath(env, decl)
	if p == "" {
		return func() {}
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return func() {}
	}
	// O_NONBLOCK: a FIFO at this path would otherwise hang the open.
	f, err := os.OpenFile(p, os.O_RDWR|os.O_CREATE|syscall.O_NONBLOCK, 0o600)
	if err != nil {
		return func() {}
	}
	// Blocking: a probe holds its shared lock for microseconds.
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		f.Close()
		return func() {}
	}
	return func() {
		// Removed while still held, so a probe opening after this finds no
		// file, and one that opened before gets the lock once it is dropped.
		os.Remove(p)
		syscall.Flock(int(f.Fd()), syscall.LOCK_UN) //nolint:errcheck // Close drops it too
		f.Close()
	}
}

// blockRunning reports whether a process holds decl's lock now. It never
// creates the file: no file is no block.
func blockRunning(env Env, decl string) bool {
	p := blockLockPath(env, decl)
	if p == "" {
		return false
	}
	// O_NONBLOCK: a FIFO at this path must not hang a send (self-review).
	f, err := os.OpenFile(p, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return false
	}
	defer f.Close()
	err = syscall.Flock(int(f.Fd()), syscall.LOCK_SH|syscall.LOCK_NB)
	if err == nil {
		syscall.Flock(int(f.Fd()), syscall.LOCK_UN) //nolint:errcheck // Close drops it too
		return false
	}
	return errors.Is(err, syscall.EWOULDBLOCK)
}
