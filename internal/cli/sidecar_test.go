package cli

// Issue #148 (D-243): a -wal or -shm beside a writable ledger that refuses
// this process a write is named by the verb whose write failed, and by
// `buddy status`, and by nothing else. sidecar.go says why each rule is there.
//
// Every buddy call whose sidecar access is the point runs in a CHILD process
// (ledgerGate.child, TestLedgerAccessChild), as D-240's rows do: SQLite keeps
// one shared-memory node per inode per process, so a verb run in this process
// beside the fixture's own handles would reuse an -shm it already holds open
// and never open the sidecar itself. The explanation's own rules (which
// ledger, which errors, which wording) are judged in-process, on files this
// process holds no store open over.

import (
	"errors"
	"go/ast"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

// sidecarSaid opens each refused sidecar's line in a verb's text, and
// sidecarLine status's.
const (
	sidecarSaid  = "after the failure, this process could not open "
	sidecarLine  = "SIDECAR      "
	walCaution   = "never delete it: it can hold claims the ledger file does not yet"
	ownChmodText = "you own it and its mode 0444 lacks owner write"
)

// realT is p resolved through every symlink, as the text names it: SQLite
// names its sidecars after the file it opened (macOS's TMPDIR sits under the
// /var -> /private/var link).
func realT(t *testing.T, p string) string {
	t.Helper()
	r, err := filepath.EvalSymlinks(p)
	if err != nil {
		t.Fatalf("resolve %s: %v", p, err)
	}
	return r
}

func modeOf(t *testing.T, p string) os.FileMode {
	t.Helper()
	fi, err := os.Lstat(p)
	if err != nil {
		t.Fatalf("stat %s: %v", p, err)
	}
	return fi.Mode().Perm()
}

// statusOf runs `status` for bravo in the child and returns its stdout; status
// must exit 0 whatever the SIDECAR line says (a view: D-243).
func (g *ledgerGate) statusOf(t *testing.T, when string) string {
	t.Helper()
	out, errw, code := g.child(t, ledgerWrap{}, "", "status", "--session", "sess-b")
	if code != 0 || !strings.Contains(out, "bravo") {
		t.Fatalf("%s: status must report bravo and exit 0: exit %d\nstdout: %s\nstderr: %s", when, code, out, errw)
	}
	return out
}

// The #148 sequence, measured state by state, with its writable control and
// its cure. One gate call over a 0444 ledger in a writable directory leaves
// both sidecars 0444 (the -shm 32 KiB, the -wal empty); the ledger alone is
// made writable again; every write then fails (8).
func TestSidecarStaleShmIsNamed(t *testing.T) {
	boundedParallel(t)
	skipAsRoot(t)
	g := newLedgerGate(t)
	g.claim(t)
	g.wantNoSidecars(t, "before the sequence")
	shm, wal := realT(t, g.ledger)+"-shm", realT(t, g.ledger)+"-wal"
	hello := hookJSON("sess-b", g.f.wtB, "", "")
	beat := hookJSON("sess-b", g.f.wtB, "Bash", "")

	// Control: the same three writes and status, from the same child, on the
	// writable ledger: they succeed and say nothing of a sidecar.
	if _, errw, code := g.child(t, ledgerWrap{}, "", "claim", "c1", "--session", "sess-b", "--desc", "d", "--scope", "c1"); code != 0 || strings.Contains(errw, sidecarSaid) {
		t.Fatalf("control claim: exit %d: %s", code, errw)
	}
	for _, c := range []struct{ verb, in string }{{"hello", hello}, {"beat", beat}} {
		if _, errw, code := g.child(t, ledgerWrap{}, c.in, c.verb); code != 0 || strings.Contains(errw, sidecarSaid) {
			t.Fatalf("control %s: exit %d: %s", c.verb, code, errw)
		}
	}
	if out := g.statusOf(t, "control"); strings.Contains(out, sidecarLine) {
		t.Fatalf("control: a healthy ledger's status must print no SIDECAR line:\n%s", out)
	}
	g.wantNoSidecars(t, "after the control")

	// Steps 1-3.
	g.lock(t, 0o444, 0)
	out, errw, code := g.gate(t, ledgerWrap{}, "pkg/x.go")
	if reason, denied := decodeDeny(t, out); code != 0 || !denied || !strings.Contains(reason, ledgerHeldBy) {
		t.Fatalf("step 2: the gate must judge the read-only ledger: exit %d\nstdout: %s\nstderr: %s", code, out, errw)
	}
	// The issue said the -shm; both are 0444 (D-243 records the correction).
	// Not as measured is a failure, never a skip: the rows below would be in
	// another state.
	for _, p := range []string{shm, wal} {
		if m := modeOf(t, p); m != 0o444 {
			t.Fatalf("step 2: %s is mode %04o, not the ledger's 0444", p, m)
		}
	}
	// Status here, the ledger FILE still 0444: no SIDECAR line, though both
	// sidecars refuse too. A chmod of each would cure nothing; that is D-084's
	// case (the Fable cross-check, finding 1).
	if out := g.statusOf(t, "step 2, ledger 0444"); strings.Contains(out, sidecarLine) {
		t.Fatalf("step 2: a ledger whose own file refuses the write gets no SIDECAR line:\n%s", out)
	}
	chmodT(t, g.ledger, 0o644)

	// Step 4: claim, hello and beat each fail with SQLite's (8), the original
	// error first, and the -shm named with the chmod that restores it; never
	// D-084's escalation text, since the ledger file takes the write.
	for _, c := range []struct {
		name string
		in   string
		args []string
	}{
		{"claim", "", []string{"claim", "w", "--session", "sess-b", "--desc", "d", "--scope", "other"}},
		{"hello", hello, []string{"hello"}},
		{"beat", beat, []string{"beat"}},
	} {
		out, errw, code := g.child(t, ledgerWrap{}, c.in, c.args...)
		if code == 0 {
			t.Errorf("%s over the stale -shm must still fail: stdout %s stderr %s", c.name, out, errw)
			continue
		}
		head := "buddy " + c.name + ": "
		if !strings.HasPrefix(errw, head) || !strings.Contains(errw, ledgerWriteRefused) {
			t.Errorf("%s: the original error must come first, unchanged:\n%s", c.name, errw)
		}
		// The fix line ends at the quote: it is what a reader pastes into a
		// shell, and a trailing period made it name another file.
		for _, w := range []string{sidecarSaid + shm + " for writing (permission denied)", ownChmodText, "fix: chmod u+w '" + shm + "'\n"} {
			if !strings.Contains(errw, w) {
				t.Errorf("%s: stderr lacks %q:\n%s", c.name, w, errw)
			}
		}
		if strings.Contains(errw, ledgerCause) || strings.Contains(errw, "require_escalated") {
			t.Errorf("%s: the ledger file takes the write, so D-084's text must not print:\n%s", c.name, errw)
		}
		if strings.Contains(out, sidecarSaid) {
			t.Errorf("%s: the explanation is stderr's, never the hook's stdout:\n%s", c.name, out)
		}
	}
	// Read from the pinned SQLite (Fable's design pass, E) and seen here: the
	// first failing verb's open fchmods the EMPTY -wal to the ledger's new
	// mode, so only the 32 KiB -shm stays refused. Logged, not asserted: it
	// is SQLite's behaviour, and the rows above hold whichever is named.
	t.Logf("after the failures: -wal %04o, -shm %04o", modeOf(t, wal), modeOf(t, shm))

	// The gate still judges, and status still reads, now naming the -shm on
	// one line and exiting 0.
	g.wantJudged(t, "stale -shm", ledgerWrap{}, func(*testing.T, string) {})
	out = g.statusOf(t, "stale -shm")
	var lines []string
	for _, l := range strings.Split(out, "\n") {
		if strings.HasPrefix(l, sidecarLine) {
			lines = append(lines, l)
		}
	}
	if len(lines) != 1 || !strings.Contains(lines[0], shm+" (permission denied; "+ownChmodText+"; fix: chmod u+w '"+shm+"' )") {
		t.Fatalf("status over the stale -shm must print ONE SIDECAR line naming it and its fix:\n%s", out)
	}

	// Printed whether or not the report was (the Fable cross-check, finding
	// 9): a caller status cannot resolve exits 1, the line still on stdout.
	if out, errw, code := g.child(t, ledgerWrap{}, "", "status", "--session", "nobody-registered"); code == 0 || !strings.Contains(out, sidecarLine) {
		t.Fatalf("status for an unknown caller must fail and still print the SIDECAR line: exit %d\nstdout: %s\nstderr: %s", code, out, errw)
	}

	// The cure is the fix the text named, and nothing else.
	if err := os.Chmod(shm, modeOf(t, shm)|0o200); err != nil {
		t.Fatal(err)
	}
	if _, errw, code := g.child(t, ledgerWrap{}, "", "claim", "w", "--session", "sess-b", "--desc", "d", "--scope", "other"); code != 0 {
		t.Fatalf("after the named chmod u+w the claim must succeed: exit %d: %s", code, errw)
	}
	if out := g.statusOf(t, "cured"); strings.Contains(out, sidecarLine) {
		t.Fatalf("cured: status must print no SIDECAR line:\n%s", out)
	}
}

// A -wal holding frames that refuses the write: named, with the caution, and
// its frames survive the inspection. The peer (this process) made the claims
// after opening, so they are WAL frames only (D-240's instrument).
func TestSidecarRefusedWalIsNamedWithItsCaution(t *testing.T) {
	boundedParallel(t)
	skipAsRoot(t)
	g := newLedgerGate(t)
	g.holdOpen(t)
	g.claim(t)
	g.wantSidecars(t, "the peer's claims")
	wal, shm := realT(t, g.ledger)+"-wal", realT(t, g.ledger)+"-shm"
	// Control: the child writes while the -wal is writable.
	g.wantWrites(t, "control", g.wantSidecars)
	walBefore, err := os.Stat(wal)
	if err != nil {
		t.Fatal(err)
	}
	chmodT(t, wal, 0o444)
	if fh, err := os.OpenFile(wal, os.O_RDWR, 0); err == nil {
		fh.Close() // never reached as a non-root user (skipAsRoot)
		t.Fatal("mode 0444 did not refuse this process a write of the -wal")
	}
	_, errw, code := g.child(t, ledgerWrap{}, "", "claim", "w", "--session", "sess-b", "--desc", "d", "--scope", "other")
	if code == 0 || !strings.Contains(errw, ledgerWriteRefused) {
		t.Fatalf("a refused -wal must fail the write with (8): exit %d: %s", code, errw)
	}
	for _, w := range []string{sidecarSaid + wal + " for writing (permission denied)", ownChmodText, "lacks owner write; " + walCaution, "fix: chmod u+w '" + wal + "'\n"} {
		if !strings.Contains(errw, w) {
			t.Errorf("stderr lacks %q:\n%s", w, errw)
		}
	}
	if strings.Contains(errw, sidecarSaid+shm) {
		t.Errorf("the writable -shm must not be named:\n%s", errw)
	}
	if out := g.statusOf(t, "refused -wal"); !strings.Contains(out, sidecarLine) || !strings.Contains(out, walCaution) {
		t.Errorf("status must name the refused -wal with its caution:\n%s", out)
	}
	// Nothing was written, truncated or removed: the frames are still there,
	// and still read.
	walAfter, err := os.Stat(wal)
	if err != nil || walAfter.Size() != walBefore.Size() || !walAfter.ModTime().Equal(walBefore.ModTime()) {
		t.Fatalf("the inspection changed the -wal: before %v, after %v %v", walBefore, walAfter, err)
	}
	chmodT(t, wal, 0o644)
	if _, errw, code := g.child(t, ledgerWrap{}, "", "claim", "w", "--session", "sess-b", "--desc", "d", "--scope", "other"); code != 0 {
		t.Fatalf("after the named chmod the claim must succeed: exit %d: %s", code, errw)
	}
	g.wantJudged(t, "cured -wal", ledgerWrap{}, func(*testing.T, string) {})
}

// sidecarFixture is a ledger in a temporary repository with no store open on
// it, and an Env whose trail names it as errVerb's would.
func sidecarFixture(t *testing.T) (f *fixture, ledger string) {
	t.Helper()
	f = newFixture(t)
	f.initAndHello(t)
	return f, realT(t, filepath.Join(f.repo, ".git", ledgerName))
}

func trailEnv(cwd string, opened ...string) Env {
	return Env{Cwd: cwd, Getenv: func(string) string { return "" }, opened: &ledgerTrail{paths: opened}}
}

// makeSidecar creates p (a regular file with content) at mode.
func makeSidecar(t *testing.T, p string, mode os.FileMode) {
	t.Helper()
	if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	chmodT(t, p, mode)
}

// The rows where the explanation must add nothing, each beside the positive
// control that proves the same input with a refused sidecar is explained.
func TestSidecarSaysNothingOtherwise(t *testing.T) {
	boundedParallel(t)
	skipAsRoot(t)
	readonly := errors.New("insert claim: attempt to write a readonly database (8)")

	f, ledger := sidecarFixture(t)
	env := trailEnv(f.repo, ledger)
	if got := explainLedgerAccessIn("claim", readonly, env); got != readonly {
		t.Fatalf("sidecars absent: nothing to name: %v", got)
	}
	makeSidecar(t, ledger+"-wal", 0o644)
	makeSidecar(t, ledger+"-shm", 0o644)
	walFi, _ := os.Stat(ledger + "-wal")
	if got := explainLedgerAccessIn("claim", readonly, env); got != readonly {
		t.Fatalf("sidecars writable: nothing to name: %v", got)
	}
	// The probe opened both for writing and wrote, truncated and created
	// nothing (the Fable cross-check, finding 11: the refused -wal row could
	// not show it, its open failing).
	for _, sfx := range []string{"-wal", "-shm"} {
		if b, err := os.ReadFile(ledger + sfx); err != nil || string(b) != "x" {
			t.Fatalf("the probe changed %s: %q %v", sfx, b, err)
		}
	}
	if fi, err := os.Stat(ledger + "-wal"); err != nil || !fi.ModTime().Equal(walFi.ModTime()) {
		t.Fatalf("the probe touched the -wal's mtime: %v %v", fi, err)
	}
	chmodT(t, ledger+"-shm", 0o444)
	got := explainLedgerAccessIn("claim", readonly, env)
	if !strings.Contains(got.Error(), sidecarSaid+ledger+"-shm") || strings.Contains(got.Error(), ledger+"-wal") {
		t.Fatalf("control: a refused -shm, and it alone, is named: %v", got)
	}
	if !errors.Is(got, readonly) || !strings.HasPrefix(got.Error(), readonly.Error()+"\n") {
		t.Fatalf("the original error must stay first and in the chain: %v", got)
	}

	// Not an access error: unchanged, though the -shm refuses.
	other := errors.New(`no live session matches "nobody"`)
	if got := explainLedgerAccessIn("claim", other, env); got != other {
		t.Fatalf("an error not about access must come back unchanged: %v", got)
	}
	// Both families, the extended codes and the flattened string: not code 8
	// alone (the brief's mutation "restrict to code 8").
	for _, e := range []error{
		codedErr{code: 14, msg: "inspect ledger schema version: unable to open database file (14)"},
		codedErr{code: 1288, msg: "attempt to write a readonly database (1288)"},
		errors.New("buddy msg: unable to open database file"),
	} {
		if got := explainLedgerAccessIn("claim", e, env); !strings.Contains(got.Error(), sidecarSaid) {
			t.Errorf("%q must be explained like (8): %v", e, got)
		}
	}
	// No trail (every caller but errVerb, the gate included): nothing, over
	// the same refused -shm.
	if got := explainLedgerAccessIn("claim", readonly, Env{Cwd: f.repo, Getenv: env.Getenv}); got != readonly {
		t.Fatalf("without errVerb's trail nothing may be named: %v", got)
	}

	// The ledger file itself refused: D-084's text, and no sidecar line (the
	// ordering row: the sidecar probe runs only past the ledger's).
	chmodT(t, ledger, 0o444)
	got = explainLedgerAccessIn("claim", readonly, env)
	if !strings.Contains(got.Error(), ledgerCause) || strings.Contains(got.Error(), sidecarSaid) {
		t.Fatalf("a refused ledger file gets D-084's text only: %v", got)
	}
	chmodT(t, ledger, 0o644)

	// An -shm that is a directory is not a sidecar this text can judge.
	g, gl := sidecarFixture(t)
	if err := os.Mkdir(gl+"-shm", 0o555); err != nil {
		t.Fatal(err)
	}
	if got := explainLedgerAccessIn("claim", readonly, trailEnv(g.repo, gl)); got != readonly {
		t.Fatalf("an -shm that is a directory must not be named: %v", got)
	}
	// A directory answers EISDIR, which writeDenied ignores anyway; a 0444
	// FIFO answers EACCES, so only the regular-file guard keeps it out (the
	// Fable cross-check, finding 6).
	h, hl := sidecarFixture(t)
	if err := syscall.Mkfifo(hl+"-shm", 0o444); err != nil {
		t.Skipf("no FIFO here: %v", err)
	}
	if got := explainLedgerAccessIn("claim", readonly, trailEnv(h.repo, hl)); got != readonly {
		t.Fatalf("an -shm that is not a regular file must not be named: %v", got)
	}
}

// The ledger the verb USED, never one rediscovered from the process's cwd (a
// hook's payload cwd and a fleet differ from it; ruling b), resolved through a
// symlink before its sidecars are named (ruling c).
func TestSidecarNamesTheLedgerTheVerbUsed(t *testing.T) {
	boundedParallel(t)
	skipAsRoot(t)
	readonly := errors.New("attempt to write a readonly database (8)")
	used, usedLedger := sidecarFixture(t)
	makeSidecar(t, usedLedger+"-shm", 0o444)
	elsewhere, elsewhereLedger := sidecarFixture(t)

	// The process runs in `elsewhere`, a healthy repository; the verb opened
	// `used` (as a hook does from its payload's cwd): `used`'s -shm is named.
	got := explainLedgerAccessIn("hello", readonly, trailEnv(elsewhere.repo, usedLedger))
	if !strings.Contains(got.Error(), sidecarSaid+usedLedger+"-shm") {
		t.Fatalf("the ledger the verb opened must be the one inspected: %v", got)
	}
	// And the converse: run in `used`, the verb opened `elsewhere`: nothing,
	// though the process's own directory has a refused -shm.
	if got := explainLedgerAccessIn("hello", readonly, trailEnv(used.repo, elsewhereLedger)); got != readonly {
		t.Fatalf("a rediscovered ledger must never be blamed: %v", got)
	}
	// Through a symlink: the trail names the link, the sidecars sit beside
	// its target, and the target's path is what is named.
	link := filepath.Join(t.TempDir(), "link.db")
	if err := os.Symlink(usedLedger, link); err != nil {
		t.Fatal(err)
	}
	real, err := filepath.EvalSymlinks(usedLedger + "-shm")
	if err != nil {
		t.Fatal(err)
	}
	got = explainLedgerAccessIn("claim", readonly, trailEnv(elsewhere.repo, link))
	if !strings.Contains(got.Error(), sidecarSaid+real) || strings.Count(got.Error(), sidecarSaid) != 1 {
		t.Fatalf("a symlinked ledger's sidecars are beside its target, named once: %v", got)
	}
	// D-084's branch obeys the same rule (the Codex code pass, finding 2):
	// the process's cwd is a repository whose ledger FILE refuses the write,
	// the verb used `used`: `used`'s -shm is named, and the cwd's ledger is
	// not blamed. Control: with the cwd's ledger in the trail, D-084's text.
	locked, lockedLedger := sidecarFixture(t)
	chmodT(t, lockedLedger, 0o444)
	got = explainLedgerAccessIn("hello", readonly, trailEnv(locked.repo, usedLedger))
	if strings.Contains(got.Error(), ledgerCause) || !strings.Contains(got.Error(), sidecarSaid+usedLedger+"-shm") {
		t.Fatalf("a refused ledger the verb never opened must not be blamed, and the one it used must be inspected: %v", got)
	}
	if got := explainLedgerAccessIn("hello", readonly, trailEnv(locked.repo, lockedLedger)); !strings.Contains(got.Error(), ledgerCause) {
		t.Fatalf("control: the cwd's refused ledger, recorded, gets D-084's text: %v", got)
	}
	// A recorded ledger whose own file refuses the write gets no sidecar line,
	// though its -shm refuses too: that is D-084's case, and here D-084's
	// branch, judging the cwd's ledger, cannot speak for it (the mutation
	// check: skipping the ledger's own probe survived every other row).
	// Control: the same ledger writable, its -shm named.
	_, bothLedger := sidecarFixture(t)
	makeSidecar(t, bothLedger+"-shm", 0o444)
	if got := explainLedgerAccessIn("hello", readonly, trailEnv(elsewhere.repo, bothLedger)); !strings.Contains(got.Error(), sidecarSaid+bothLedger+"-shm") {
		t.Fatalf("control: a writable recorded ledger's refused -shm is named: %v", got)
	}
	chmodT(t, bothLedger, 0o444)
	if got := explainLedgerAccessIn("hello", readonly, trailEnv(elsewhere.repo, bothLedger)); got != readonly {
		t.Fatalf("a recorded ledger whose own file refuses the write must not have its sidecars named: %v", got)
	}
	// One ledger opened twice (noteHeard, then the verb) is inspected once.
	got = explainLedgerAccessIn("claim", readonly, trailEnv(elsewhere.repo, usedLedger, usedLedger, link))
	if n := strings.Count(got.Error(), sidecarSaid); n != 1 {
		t.Fatalf("one ledger, opened three ways, must be named once, not %d times: %v", n, got)
	}
}

// What each refusal's text says, by the stat around the open. The other-owner
// row is a unit test on the uid: a second user cannot be made without root.
func TestSidecarAdvice(t *testing.T) {
	boundedParallel(t)
	const me = 501
	p := "/r/.git/buddy.db-shm"
	for _, tc := range []struct {
		name      string
		r         sidecarRefusal
		want, not []string
	}{
		{"ours, no owner write: the chmod, quoted",
			sidecarRefusal{path: p, why: syscall.EACCES, settled: true, mode: 0o444, uid: me, hasUID: true},
			[]string{"you own it and its mode 0444 lacks owner write", "chmod u+w '" + p + "'"}, []string{"never delete"}},
		{"another user's: its owner, no chmod",
			sidecarRefusal{path: p, why: syscall.EACCES, settled: true, mode: 0o644, uid: 502, hasUID: true},
			[]string{"belongs to uid 502, not this process's uid 501", "ask its owner or the operator"}, []string{"chmod u+w '"}},
		{"EPERM: a sandbox or a flag, no chmod",
			sidecarRefusal{path: p, why: syscall.EPERM, settled: true, mode: 0o644, uid: me, hasUID: true},
			[]string{"refuses it, not its mode", "request sandbox escalation"}, []string{"chmod u+w '", "as well"}},
		{"EPERM over a mode that refuses too: both named",
			sidecarRefusal{path: p, why: syscall.EPERM, settled: true, mode: 0o444, uid: me, hasUID: true},
			[]string{"refuses it, not its mode", "mode 0444 lacks owner read or write as well"}, []string{"chmod u+w '"}},
		{"ours at 0000: read and write both",
			sidecarRefusal{path: p, why: syscall.EACCES, settled: true, mode: 0, uid: me, hasUID: true},
			[]string{"lacks owner read and write", "chmod u+rw '" + p + "'"}, nil},
		{"ours at 0200: read alone",
			sidecarRefusal{path: p, why: syscall.EACCES, settled: true, mode: 0o200, uid: me, hasUID: true},
			[]string{"lacks owner read", "chmod u+r '" + p + "'"}, []string{"something else"}},
		{"ours with owner write, EACCES: no chmod",
			sidecarRefusal{path: p, why: syscall.EACCES, settled: true, mode: 0o644, uid: me, hasUID: true},
			[]string{"has owner read and write, so something else", "ask the operator"}, []string{"chmod u+w '"}},
		{"changed mid-probe: no remedy from stale metadata",
			sidecarRefusal{path: p, why: syscall.EACCES, mode: 0o444, uid: me, hasUID: true},
			[]string{"it changed while it was inspected"}, []string{"chmod"}},
		{"a -wal: the caution, whatever the fix",
			sidecarRefusal{path: "/r/.git/buddy.db-wal", wal: true, why: syscall.EACCES, settled: true, mode: 0o444, uid: 502, hasUID: true},
			[]string{"ask its owner", walCaution}, nil},
		{"a path no shell quoting can carry: described, not printed",
			sidecarRefusal{path: "/r/it's/.git/buddy.db-shm", why: syscall.EACCES, settled: true, mode: 0o444, uid: me, hasUID: true},
			[]string{"restore its owner write permission (chmod u+w on that file)"}, []string{"chmod u+w '"}},
		{"a path the fence would change: described, not printed",
			sidecarRefusal{path: "/r/a\nb/.git/buddy.db-shm", why: syscall.EACCES, settled: true, mode: 0o444, uid: me, hasUID: true},
			[]string{"restore its owner write permission"}, []string{"chmod u+w '"}},
	} {
		cause, fix := tc.r.advice(me)
		text := cause + " | " + fix
		for _, w := range tc.want {
			if !strings.Contains(text, w) {
				t.Errorf("%s: %q lacks %q", tc.name, text, w)
			}
		}
		for _, w := range tc.not {
			if strings.Contains(text, w) {
				t.Errorf("%s: %q must not say %q", tc.name, text, w)
			}
		}
	}
	if q, ok := shellQuoted(strings.Repeat("a", 600)); ok {
		t.Errorf("a path the fence would truncate must not be printed as a command: %s", q)
	}
}

// A sidecar that changes between the first lstat and the open: replaced by
// another refused file, it is named without a remedy; made writable, it is
// not named at all.
func TestSidecarChangedMidProbe(t *testing.T) {
	boundedParallel(t)
	skipAsRoot(t)
	_, ledger := sidecarFixture(t)
	shm := ledger + "-shm"
	makeSidecar(t, shm, 0o444)
	// Control: a stable refused file is settled, with a remedy.
	if r := refusedSidecars(ledger); len(r) != 1 || !r[0].settled {
		t.Fatalf("control: a stable 0444 -shm is one settled refusal: %+v", r)
	}
	replaced := probeSidecars(ledger, func(p string) {
		tmp := p + ".new"
		if err := os.WriteFile(tmp, []byte("y"), 0o400); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(tmp, p); err != nil {
			t.Fatal(err)
		}
	})
	if len(replaced) != 1 || replaced[0].settled {
		t.Fatalf("a sidecar replaced mid-probe must be named unsettled: %+v", replaced)
	}
	healed := probeSidecars(ledger, func(p string) { os.Chmod(p, 0o644) })
	if len(healed) != 0 {
		t.Fatalf("a sidecar made writable before the open must not be named: %+v", healed)
	}
}

// Neither gate verb reaches the explanation or the status line: the gate's
// verdicts never depend on a sidecar probe (D-243; the brief's mutation
// "route the gate through it"). Two clauses: the scan, and controls that the
// same walk does find them from the verbs that own them.
func TestGateNeverReachesTheSidecarProbe(t *testing.T) {
	boundedParallel(t)
	g := buildCallGraph(t, parseDir(t, "."))
	r := g.reach("cmdGate", "cmdCommitGate")
	for _, fn := range []string{"explainLedgerAccessIn", "explainSidecars", "refusedSidecars", "probeSidecars", "sidecarStatusLine"} {
		if p, ok := r[fn]; ok {
			t.Errorf("a gate verb reaches %s: %s", fn, strings.Join(p, " -> "))
		}
	}
	for from, fn := range map[string]string{"errVerb": "explainSidecars", "cmdStatus": "sidecarStatusLine"} {
		if _, ok := g.reach(from)[fn]; !ok {
			t.Fatalf("control: %s is not reachable from %s; the scan above proves nothing until it is", fn, from)
		}
	}
}

// What the status line costs a healthy ledger, where it prints nothing: after
// status closes its store the sidecars are gone, so an O_RDWR open of the
// ledger, its EvalSymlinks walk and two lstats.
func BenchmarkSidecarStatusLineHealthy(b *testing.B) {
	dir := b.TempDir()
	ledger := filepath.Join(dir, "buddy.db")
	if err := os.WriteFile(ledger, nil, 0o644); err != nil {
		b.Fatal(err)
	}
	env := Env{Stdout: io.Discard}
	b.Run("absent", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			sidecarStatusLine(env, ledger)
		}
	})
	for _, s := range []string{"-wal", "-shm"} {
		if err := os.WriteFile(ledger+s, []byte("x"), 0o644); err != nil {
			b.Fatal(err)
		}
	}
	b.Run("present-writable", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			sidecarStatusLine(env, ledger)
		}
	})
}

// Every path reaches both outputs through the fence (invariant 9; the Fable
// cross-check, finding 8): a ledger under a directory whose name holds a
// newline gets exactly its lines, the newline shown as the marker, and no
// printed command.
func TestSidecarTextIsFenced(t *testing.T) {
	boundedParallel(t)
	skipAsRoot(t)
	dir := filepath.Join(t.TempDir(), "a\nb")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	ledger := realT(t, dir) + "/buddy.db"
	if err := os.WriteFile(ledger, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	makeSidecar(t, ledger+"-shm", 0o444)
	readonly := errors.New("attempt to write a readonly database (8)")
	got := explainSidecars(readonly, trailEnv(t.TempDir(), ledger)).Error()
	if n := strings.Count(got, "\n"); n != 2 || !strings.Contains(got, "a\u23ceb") || strings.Contains(got, "chmod u+w '") {
		t.Fatalf("the verb text must be its three lines, the newline fenced, no command printed (%d breaks):\n%s", n, got)
	}
	var b strings.Builder
	sidecarStatusLine(Env{Stdout: &b}, ledger)
	if out := b.String(); strings.Count(out, "\n") != 1 || !strings.HasPrefix(out, sidecarLine) || !strings.Contains(out, "a\u23ceb") {
		t.Fatalf("status must print ONE fenced line:\n%q", out)
	}
}

// Status probes only after its store is closed (sidecar.go's header; the
// Fable cross-check, finding 5: a deferred Close, probing beside the open
// store, left every behavioural test green, since one process cannot see the
// lock it dropped). Two clauses: cmdStatus defers no Close and calls
// st.Close() before sidecarStatusLine, and the probe has no other caller.
func TestSidecarProbeRunsAfterClose(t *testing.T) {
	boundedParallel(t)
	files := parseDir(t, ".")
	var body *ast.BlockStmt
	callers := map[string]bool{}
	for _, f := range files {
		for _, d := range f.Decls {
			fd, ok := d.(*ast.FuncDecl)
			if !ok || fd.Body == nil {
				continue
			}
			if fd.Name.Name == "cmdStatus" {
				body = fd.Body
			}
			ast.Inspect(fd.Body, func(n ast.Node) bool {
				if id, ok := n.(*ast.Ident); ok && (id.Name == "probeSidecars" || id.Name == "refusedSidecars") {
					callers[fd.Name.Name] = true
				}
				return true
			})
		}
	}
	if body == nil {
		t.Fatal("control: cmdStatus not found; the scan proves nothing")
	}
	closeAt, lineAt := -1, -1
	for i, st := range body.List {
		ast.Inspect(st, func(n ast.Node) bool {
			if d, ok := n.(*ast.DeferStmt); ok {
				if sel, ok := d.Call.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "Close" {
					t.Errorf("cmdStatus defers a Close, so the SIDECAR probe would run beside its open store")
				}
			}
			if c, ok := n.(*ast.CallExpr); ok {
				switch fn := c.Fun.(type) {
				case *ast.SelectorExpr:
					if x, ok := fn.X.(*ast.Ident); ok && x.Name == "st" && fn.Sel.Name == "Close" && closeAt < 0 {
						closeAt = i
					}
				case *ast.Ident:
					if fn.Name == "sidecarStatusLine" && lineAt < 0 {
						lineAt = i
					}
				}
			}
			return true
		})
	}
	if closeAt < 0 || lineAt < 0 || closeAt >= lineAt {
		t.Errorf("cmdStatus must call st.Close() (statement %d) before sidecarStatusLine (statement %d)", closeAt, lineAt)
	}
	for fn := range callers {
		switch fn {
		case "explainSidecars", "sidecarStatusLine", "refusedSidecars", "TestSidecarChangedMidProbe":
		default:
			if !strings.HasPrefix(fn, "Test") {
				t.Errorf("%s calls the sidecar probe; only explainSidecars and sidecarStatusLine may, after every store is closed", fn)
			}
		}
	}
	if !callers["explainSidecars"] || !callers["sidecarStatusLine"] {
		t.Fatalf("control: the probe's two callers were not found: %v", callers)
	}
}
