package cli

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/JsizzleR/buddy-system/internal/testguard"
)

// The suite's limit on one git call. The product's are sized for a hook on a
// machine that answers in 9 ms; under a hermetic tier's own load a healthy git
// ran past 2 s, discovery read it as no answer, and three of 31 landings were
// lost to that and its like (D-298). No assertion rests on this number: it
// is long enough that load does not reach it, and a wedged git still ends.
const testLimit = time.Minute

// limits is every bound of this package's on a git child, with the PRODUCT's
// value and a call it bounds. A test that checks a limit sets its own.
// Left alone, on purpose: hookInputWait (parallel rows wait it out on an open
// pipe, and none can lower it for itself) and the memory slot's lock wait (no
// child under it, and a row reads its 2 s in the refusal).
var limits = []struct {
	name    string
	v       *time.Duration
	product time.Duration
	call    func(dir string) error
}{
	{"discoveryBudget", &discoveryBudget, 2 * time.Second, func(d string) error { _, err := revParse(d, "--git-common-dir"); return err }},
	{"baseBudget", &baseBudget, time.Second, func(d string) error { _, err := baseGit(d, "rev-parse", "--git-dir"); return err }},
	{"dirtyScanBudget", &dirtyScanBudget, 3 * time.Second, func(d string) error { _, err := gitDirtyPaths(d); return err }},
	{"dirtyScanBudget", &dirtyScanBudget, 3 * time.Second, func(d string) error {
		if _, failed := existingWorktrees(d); failed {
			return errors.New("existingWorktrees could not ask git")
		}
		return nil
	}},
	{"commitGateBudget", &commitGateBudget, 5 * time.Second, func(d string) error { _, err := stagedPaths(d); return err }},
	{"updateGitBudget", &updateGitBudget, 10 * time.Second, func(d string) error { _, err := updateGit(d, "rev-parse", "--git-dir"); return err }},
	{"lsListBudget", &lsListBudget, 10 * time.Second, func(d string) error { _, err := sourceCounts(d); return err }},
}

// shipped is what the product declared, read before the raise.
var shipped = map[string]time.Duration{}

// raiseLimits is TestMain's, before any test runs: the limits are process-wide.
func raiseLimits() {
	for _, l := range limits {
		if _, done := shipped[l.name]; !done {
			shipped[l.name] = *l.v
		}
		*l.v = testLimit
	}
}

// The raise is the test binary's alone: the declared values are the product's,
// and no product file writes one.
func TestOnlyTheTestBinaryRaisesTheLimits(t *testing.T) {
	var names []string
	for _, l := range limits {
		names = append(names, l.name)
		if got := shipped[l.name]; got != l.product {
			t.Errorf("%s ships as %v, want %v", l.name, got, l.product)
		}
		if *l.v != testLimit {
			t.Errorf("%s is %v in the suite, want %v", l.name, *l.v, testLimit)
		}
	}
	if sites, err := testguard.WritesTo(".", names...); err != nil || len(sites) != 0 {
		t.Errorf("a product file writes a limit (or could not be read: %v): %v", err, sites)
	}
}

// Each limit, alone at 200 ms while the others stand at a minute, ends a git
// that says nothing for 10 s and then succeeds: a call with no limit, or under
// another's, gets that success and its row fails. It is what a busy machine
// did to the product's values. Under the suite's limits a git that answers
// after 3 s is waited for. No t.Parallel(): PATH and the limits are
// process-wide.
func TestASlowGitMeetsEachLimit(t *testing.T) {
	realGit, err := exec.LookPath("git")
	if err != nil {
		t.Skip("no git")
	}
	repo := canon(t.TempDir())
	if out, err := exec.Command("git", "init", "-q", repo).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}
	path := os.Getenv("PATH")
	fake := func(script string) {
		bin := t.TempDir()
		if err := os.WriteFile(filepath.Join(bin, "git"), []byte("#!/bin/sh\n"+script+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", bin+string(os.PathListSeparator)+path)
	}

	fake("exec sleep 10")
	for i, l := range limits {
		raised := *l.v
		*l.v = 200 * time.Millisecond
		err := l.call(repo)
		*l.v = raised
		if err == nil {
			t.Errorf("%s (row %d) at 200 ms did not end a git that takes 10 s", l.name, i)
		}
	}

	fake("sleep 3\nexec '" + realGit + "' \"$@\"")
	errs := make([]error, len(limits))
	var wg sync.WaitGroup
	for i, l := range limits {
		wg.Go(func() { errs[i] = l.call(repo) })
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Errorf("%s (row %d) as TestMain left it (%v) ended a git that takes 3 s: %v", limits[i].name, i, *limits[i].v, err)
		}
	}
}
