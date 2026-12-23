package harness

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/JsizzleR/buddy-system/internal/testguard"
)

// testLimit is the suite's bound on a child the product gives 10 s: a landing
// was lost when a busy machine took longer to start a script that only prints a
// version (D-298). A test that checks a limit sets its own.
const testLimit = time.Minute // under liveBound, so a wedged probe says so itself

var shippedVersion, shippedLedger time.Duration

// raiseLimits is TestMain's, before any test runs.
func raiseLimits() {
	shippedVersion, shippedLedger = nativeVersionBudget, observeLedgerTimeout
	nativeVersionBudget, observeLedgerTimeout = testLimit, testLimit
}

func TestOnlyTheTestBinaryRaisesTheLimits(t *testing.T) {
	if shippedVersion != 10*time.Second || shippedLedger != 10*time.Second {
		t.Errorf("the product's limits ship as %v (version) and %v (ledger), want 10s each", shippedVersion, shippedLedger)
	}
	if nativeVersionBudget != testLimit || observeLedgerTimeout != testLimit {
		t.Errorf("the suite's limits are %v (version) and %v (ledger), want %v each", nativeVersionBudget, observeLedgerTimeout, testLimit)
	}
	if sites, err := testguard.WritesTo(".", "nativeVersionBudget", "observeLedgerTimeout"); err != nil || len(sites) != 0 {
		t.Errorf("a product file writes a limit (or could not be read: %v): %v", err, sites)
	}
}

// A --version that takes 3 s: a 200 ms limit ends it (without one it would
// answer), and the suite's waits for it. No t.Parallel(): the limit is
// process-wide.
func TestASlowVersionProbeMeetsTheLimit(t *testing.T) {
	exe := filepath.Join(t.TempDir(), "native")
	if err := os.WriteFile(exe, []byte("#!/bin/sh\nsleep 3\necho '1.2.3 (Fixture)'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	raised := nativeVersionBudget
	defer func() { nativeVersionBudget = raised }()
	nativeVersionBudget = 200 * time.Millisecond
	if v, err := probeNativeVersion(context.Background(), exe); err == nil {
		t.Fatalf("a 200 ms limit did not end a probe that takes 3 s: %q", v)
	}
	nativeVersionBudget = raised
	if v, err := probeNativeVersion(context.Background(), exe); err != nil || v != "1.2.3 (Fixture)" {
		t.Fatalf("the suite's limit (%v) ended a probe that takes 3 s: %q, %v", raised, v, err)
	}
}
