package cli

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/JsizzleR/buddy-system/internal/store"
)

// #162: the ledger lives in the git COMMON directory (D-001), beside files git
// owns, and nothing in git's documentation says what `git gc` or `git
// maintenance` do with a file there they do not know: buddy.db, its -wal and
// -shm, codex-passes.tsv (codex-review.sh's pass record). Git 2.54's
// maintenance runs tasks that clean (worktree-prune, reflog-expire,
// rerere-gc), and Git 3.0 plans SHA-256 and reftable as defaults. So this runs
// gc and every maintenance task against a common dir holding a ledger a live
// connection has open, in both the formats a repository has today and the
// ones Git 3.0 plans, and holds that afterwards each file is byte-identical
// and the gate still reads the claim out of it. A git whose gc or default
// maintenance starts cleaning unknown files, or a buddy that stops working in
// a reftable/SHA-256 repository, fails here instead of on a machine.
//
// What it cannot see: a task NAME a later git adds runs only once it is added
// to maintenanceTasks (the default `maintenance run` is covered either way);
// and a background `git maintenance` started by launchd or cron (`maintenance
// start`) runs the same tasks, but its schedule is the operator's and nothing
// here starts one.

// ledgerFiles are the common dir's files buddy and its scripts own.
var ledgerFiles = []string{ledgerName, ledgerName + "-wal", ledgerName + "-shm", "codex-passes.tsv"}

// ledgerSnapshot is each ledger file's sha256, or "absent".
func ledgerSnapshot(t *testing.T, common string) map[string]string {
	t.Helper()
	snap := map[string]string{}
	for _, n := range ledgerFiles {
		b, err := os.ReadFile(filepath.Join(common, n))
		switch {
		case errors.Is(err, fs.ErrNotExist):
			snap[n] = "absent"
		case err != nil:
			t.Fatalf("read %s: %v", n, err)
		default:
			h := sha256.Sum256(b)
			snap[n] = hex.EncodeToString(h[:])
		}
	}
	return snap
}

// ledgerChanges names each file whose snapshot differs, in a fixed order.
func ledgerChanges(before, after map[string]string) []string {
	var out []string
	for _, n := range ledgerFiles {
		if before[n] != after[n] {
			out = append(out, n+": "+before[n]+" -> "+after[n])
		}
	}
	return out
}

// ledgerHolds opens the ledger at path the way buddy does and says why it
// does not hold an open claim named slug ("" when it does).
func ledgerHolds(path, slug string, now func() time.Time) string {
	st, err := store.Open(path, now)
	if err != nil {
		return "open: " + err.Error()
	}
	defer st.Close()
	cs, err := st.Claims(false)
	if err != nil {
		return "read: " + err.Error()
	}
	for _, c := range cs {
		if c.Slug == slug {
			return ""
		}
	}
	return "no open claim " + slug
}

// isoGit runs git in dir with the user's and the system's git config kept
// out (a global commit.gpgSign or maintenance strategy is not what is
// measured, Codex code pass): only the repository's own config applies. cfg is
// the empty file fixtureGitConfig names.
func isoGit(cfg, dir string, args ...string) (string, error) {
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL="+cfg, "GIT_CONFIG_NOSYSTEM=1",
		"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
	out, err := cmd.CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

// fixtureGitConfig is the empty global config beside a format fixture's repo.
func fixtureGitConfig(f *fixture) string { return filepath.Join(filepath.Dir(f.repo), "gitconfig") }

// newFormatFixture is newFixtureNamed with extra `git init` flags, for a
// repository in a format the default fixture is not. It reports false when
// this git does not know the flags.
func newFormatFixture(t *testing.T, initFlags ...string) (*fixture, bool) {
	t.Helper()
	dir := t.TempDir()
	repo := filepath.Join(dir, "repo")
	cfg := filepath.Join(dir, "gitconfig")
	mustWrite(t, cfg, "")
	if out, err := isoGit(cfg, dir, append(append([]string{"init", "-q"}, initFlags...), repo)...); err != nil {
		t.Logf("git init %v: %v\n%s", initFlags, err, out)
		return nil, false
	}
	if err := os.WriteFile(filepath.Join(repo, "README"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	wtB := filepath.Join(dir, "wtB")
	for _, args := range [][]string{{"add", "README"}, {"commit", "-q", "-m", "init"}, {"worktree", "add", "-q", wtB}} {
		if out, err := isoGit(cfg, repo, args...); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	return &fixture{repo: repo, wtB: wtB, clock: time.Date(2026, 8, 14, 12, 0, 0, 0, time.UTC),
		env: map[string]string{}, alive: map[int]int64{}, sockDir: filepath.Join(dir, "socks")}, true
}

// maintenanceTasks is every task `git maintenance run --task` takes on git
// 2.54 (git-maintenance(1)). An older git refuses a newer name ("is not a
// valid task"), and that one is skipped by name, never silently.
var maintenanceTasks = []string{"gc", "commit-graph", "prefetch", "loose-objects", "incremental-repack",
	"pack-refs", "reflog-expire", "rerere-gc", "worktree-prune", "geometric-repack"}

func TestGitHousekeepingLeavesTheLedgerAlone(t *testing.T) {
	for _, tc := range []struct {
		name  string
		flags []string
	}{
		{"default formats", nil},
		{"sha256 and reftable", []string{"--object-format=sha256", "--ref-format=reftable"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			boundedParallel(t)
			f, ok := newFormatFixture(t, tc.flags...)
			if !ok {
				t.Skipf("this git cannot make a repository with %v", tc.flags)
			}
			housekeepAndCheck(t, f)
		})
	}
}

func housekeepAndCheck(t *testing.T, f *fixture) {
	cfg := fixtureGitConfig(f)
	git := func(args ...string) string {
		t.Helper()
		out, err := isoGit(cfg, f.repo, args...)
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return out
	}
	f.initAndHello(t)
	common := git("rev-parse", "--path-format=absolute", "--git-common-dir")
	db := filepath.Join(common, ledgerName)
	now := func() time.Time { return f.clock }

	// A connection held open across every command, as a live session's is:
	// it keeps the -wal and -shm on disk (the last close checkpoints and
	// deletes them), and the claim below is written into the WAL, not yet
	// the main file.
	held, err := store.Open(db, now)
	if err != nil {
		t.Fatal(err)
	}
	defer held.Close()
	if _, err := held.Claims(false); err != nil {
		t.Fatal(err)
	}
	f.claimFor(t, "sess-a", "router-work", "edge cap", "internal/router")
	mustWrite(t, filepath.Join(common, "codex-passes.tsv"), "2026-12-01T00:00:00Z\tissue162r\tlite\tcode\txhigh\n")

	// gate is the end-to-end reading: bravo's edit in alpha's scope is denied
	// only if the gate opened this ledger and found the claim in it.
	gateDenies := func() bool {
		out, _, _ := f.run(t, f.wtB, hookJSON("sess-b", f.wtB, "Edit", filepath.Join(f.wtB, "internal/router/x.go")), "gate")
		_, denied := decodeDeny(t, out)
		return denied
	}
	if !gateDenies() {
		t.Fatal("control: the gate does not deny bravo's edit in alpha's scope before any housekeeping")
	}

	// Give every task something to do: loose and unreachable objects, a
	// reflog to expire, a worktree whose directory is gone, a remote to
	// prefetch from. Each cleaner runs with its expiry at now.
	bare := filepath.Join(filepath.Dir(f.repo), "origin.git")
	git("clone", "-q", "--bare", f.repo, bare)
	git("remote", "add", "origin", bare)
	for _, kv := range [][2]string{{"gc.pruneExpire", "now"}, {"gc.reflogExpire", "now"},
		{"gc.reflogExpireUnreachable", "now"}, {"gc.worktreePruneExpire", "now"}, {"gc.rerereResolved", "now"},
		{"gc.rerereUnresolved", "now"}, {"rerere.enabled", "true"}} {
		git("config", kv[0], kv[1])
	}
	for i := range 3 {
		mustWrite(t, filepath.Join(f.repo, "churn"), strings.Repeat("x", i+1))
		git("add", "churn")
		git("commit", "-q", "-m", "churn")
	}
	git("reset", "-q", "--hard", "HEAD~2")
	gone := filepath.Join(filepath.Dir(f.repo), "gone")
	git("worktree", "add", "-q", gone)
	if err := os.RemoveAll(gone); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(common, "rr-cache", "deadbeef"), 0o755); err != nil {
		t.Fatal(err)
	}

	// A loose object nothing reaches, which a prune at now deletes: the
	// control that "nothing changed" below is not "nothing ran".
	loose := filepath.Join(filepath.Dir(f.repo), "loose")
	mustWrite(t, loose, "nothing reaches this\n")
	dangling := git("hash-object", "-w", loose)

	for _, n := range ledgerFiles {
		if _, err := os.Stat(filepath.Join(common, n)); err != nil {
			t.Fatalf("control: %s is not in the common dir before housekeeping, so nothing tests it: %v", n, err)
		}
	}
	if fi, err := os.Stat(db + "-wal"); err != nil || fi.Size() == 0 {
		t.Fatalf("control: the WAL holds nothing (%v), so the claim is not in it", err)
	}

	housekeep := func(dir string, args ...string) (string, error) { return isoGit(cfg, dir, args...) }

	type step struct {
		dir  string
		args []string
	}
	steps := []step{
		{f.repo, []string{"gc"}},
		{f.wtB, []string{"gc", "--prune=now"}},
		{f.repo, []string{"gc", "--aggressive", "--prune=now"}},
		{f.repo, []string{"maintenance", "run"}},
		{f.wtB, []string{"maintenance", "run"}},
	}
	for _, task := range maintenanceTasks {
		steps = append(steps, step{f.repo, []string{"maintenance", "run", "--task=" + task}})
	}
	for _, s := range steps {
		where := "main"
		if s.dir == f.wtB {
			where = "linked"
		}
		label := where + ": git " + strings.Join(s.args, " ")
		// The snapshot brackets the git command alone: buddy's own reads
		// below rewrite the -shm's read marks, which is not damage.
		before := ledgerSnapshot(t, common)
		out, err := housekeep(s.dir, s.args...)
		after := ledgerSnapshot(t, common)
		if err != nil {
			if strings.Contains(out, "is not a valid task") {
				t.Logf("SKIPPED %s: this git has no such task", label)
				continue
			}
			t.Fatalf("%s: %v\n%s", label, err, out)
		}
		if ch := ledgerChanges(before, after); len(ch) > 0 {
			t.Fatalf("%s changed the ledger's files:\n%s", label, strings.Join(ch, "\n"))
		}
		if why := ledgerHolds(db, "router-work", now); why != "" {
			t.Fatalf("%s: the ledger no longer holds alpha's claim: %s", label, why)
		}
		if !gateDenies() {
			t.Fatalf("%s: the gate no longer denies bravo's edit in alpha's scope", label)
		}
	}
	// The housekeeping did its work: the vanished worktree is pruned and the
	// loose object nothing reached is gone.
	if _, err := os.Stat(filepath.Join(common, "worktrees", "gone")); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("control: worktree-prune left the vanished worktree's admin dir (%v)", err)
	}
	if _, err := housekeep(f.repo, "cat-file", "-e", dangling); err == nil {
		t.Fatalf("control: the unreachable object %s survived a prune at now", dangling)
	}

	// POSITIVE CONTROLS: each check sees what it exists to see. A copy of the
	// ledger, damaged two ways, never the one the gate reads.
	held.Close()
	cp := filepath.Join(t.TempDir(), ledgerName)
	raw, err := os.ReadFile(db)
	if err != nil {
		t.Fatal(err)
	}
	mustWrite(t, cp, string(raw))
	if why := ledgerHolds(cp, "router-work", now); why != "" {
		t.Fatalf("control: an intact copy of the checkpointed ledger does not hold the claim: %s", why)
	}
	if err := os.Truncate(cp, 4096); err != nil {
		t.Fatal(err)
	}
	if ledgerHolds(cp, "router-work", now) == "" {
		t.Fatal("control: a ledger truncated to its first page still reads as holding the claim")
	}
	if err := os.Remove(cp); err != nil {
		t.Fatal(err)
	}
	if ledgerHolds(cp, "router-work", now) == "" {
		t.Fatal("control: a removed ledger still reads as holding the claim")
	}
	snap := ledgerSnapshot(t, common)
	if err := os.Remove(filepath.Join(common, "codex-passes.tsv")); err != nil {
		t.Fatal(err)
	}
	if ch := ledgerChanges(snap, ledgerSnapshot(t, common)); len(ch) != 1 || !strings.HasPrefix(ch[0], "codex-passes.tsv: ") {
		t.Fatalf("control: removing codex-passes.tsv is not seen as one change: %q", ch)
	}
}
