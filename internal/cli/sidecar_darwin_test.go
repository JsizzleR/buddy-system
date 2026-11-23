//go:build darwin

package cli

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

// The two refusals mode bits cannot see, on the platform that has both: an
// -shm with the user-immutable flag, and a seatbelt that denies the -shm alone.
// In each the -shm's mode is 0644, so a check by mode bits passes it as
// writable (the brief's mutation "probe by mode bits"), while the open says
// EPERM. Measured by hand first (2026-11-23, macOS 27.2): over a uchg -shm
// SQLite answers a claim "attempt to write a readonly database (8)", the
// shape of #148's.

// staleShmGate is the #148 state with the -shm's mode restored to 0644: what
// is left refusing it is whatever the row adds.
func staleShmGate(t *testing.T) (*ledgerGate, string) {
	t.Helper()
	skipAsRoot(t)
	g := newLedgerGate(t)
	g.claim(t)
	g.wantNoSidecars(t, "before the sequence")
	g.wantWrites(t, "control", g.wantNoSidecars)
	g.wantNoSidecars(t, "after the control")
	g.lock(t, 0o444, 0)
	out, errw, code := g.gate(t, ledgerWrap{}, "pkg/x.go")
	if reason, denied := decodeDeny(t, out); code != 0 || !denied || !strings.Contains(reason, ledgerHeldBy) {
		t.Fatalf("the gate must judge the read-only ledger: exit %d\nstdout: %s\nstderr: %s", code, out, errw)
	}
	chmodT(t, g.ledger, 0o644)
	shm := realT(t, g.ledger) + "-shm"
	chmodT(t, shm, 0o644)
	chmodT(t, g.ledger+"-wal", 0o644)
	return g, shm
}

// wantEPERMNamed: the write fails (8), the -shm is named with EPERM, and no
// chmod is offered; with the refusal lifted the same write succeeds.
func (g *ledgerGate) wantEPERMNamed(t *testing.T, w ledgerWrap, shm string) {
	t.Helper()
	_, errw, code := g.child(t, w, "", "claim", "w", "--session", "sess-b", "--desc", "d", "--scope", "other")
	if code == 0 || !strings.Contains(errw, ledgerWriteRefused) {
		t.Fatalf("the write must fail with (8): exit %d: %s", code, errw)
	}
	for _, want := range []string{sidecarSaid + shm + " for writing (operation not permitted)", "refuses it, not its mode", "request sandbox escalation"} {
		if !strings.Contains(errw, want) {
			t.Errorf("stderr lacks %q:\n%s", want, errw)
		}
	}
	if strings.Contains(errw, "chmod u+w '") || strings.Contains(errw, ledgerCause) {
		t.Errorf("an EPERM sidecar gets no chmod, and the writable ledger no D-084 text:\n%s", errw)
	}
}

func TestSidecarImmutableFlagIsNamed(t *testing.T) {
	boundedParallel(t)
	g, shm := staleShmGate(t)
	if out, err := exec.Command("chflags", "uchg", shm).CombinedOutput(); err != nil {
		t.Skipf("chflags uchg is not available here: %v %s", err, out)
	}
	t.Cleanup(func() { exec.Command("chflags", "nouchg", shm).Run() })
	if fh, err := os.OpenFile(shm, os.O_RDWR, 0); err == nil {
		fh.Close()
		t.Fatal("the uchg flag did not refuse this process a write of the -shm")
	}
	g.wantEPERMNamed(t, ledgerWrap{}, shm)
	if out, err := exec.Command("chflags", "nouchg", shm).CombinedOutput(); err != nil {
		t.Fatalf("chflags nouchg: %v %s", err, out)
	}
	g.wantWrites(t, "flag cleared", func(*testing.T, string) {})
}

func TestSidecarSeatbeltOnTheShmIsNamed(t *testing.T) {
	boundedParallel(t)
	sb, err := exec.LookPath("sandbox-exec")
	if err != nil {
		t.Skip("no sandbox-exec on this machine")
	}
	g, shm := staleShmGate(t)
	real := realT(t, shm)
	w := ledgerWrap{argv: []string{sb, "-p", `(version 1)(allow default)(deny file-write* (literal "` + real + `"))`}, cannot: seatbeltUnapplied}
	g.wantEPERMNamed(t, w, real)
	// Positive control, unsandboxed, the same files and modes: the same child
	// writes. After the sandboxed row, never before it: a clean last close
	// checkpoints and unlinks both sidecars, and the sandboxed child would
	// then fail creating them, CANTOPEN (14) with nothing beside the ledger
	// to name (seen, the first time this was written that way round).
	g.wantWrites(t, "unsandboxed", func(*testing.T, string) {})
}
