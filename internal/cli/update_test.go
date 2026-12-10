package cli

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// buddy update (the operator's request, 2026-10-27): reinstall from the
// checkout install.sh stamped, after a report read from local git only. Every
// test here points the verb at a FIXTURE checkout whose scripts/install.sh is
// a recording stub: nothing in this file may run the real install.sh or
// touch this machine's buddy (CLAUDE.md: never install as part of a fixture).
// The stub writes its physical cwd to a record file OUTSIDE the checkout, so
// "it ran" and "it ran there" are one observation, and "it never ran" is the
// record's absence, each beside a control in which it did run.

type updFix struct {
	c      string // the checkout
	rec    string // the stub's record: absent until it runs
	rcFile string // the status the stub exits with
}

func newUpdFix(t *testing.T) updFix {
	t.Helper()
	root := t.TempDir()
	f := updFix{c: filepath.Join(root, "co"), rec: filepath.Join(root, "ran"), rcFile: filepath.Join(root, "rc")}
	if err := os.MkdirAll(filepath.Join(f.c, "scripts"), 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(p, s string) {
		if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(f.c, "go.mod"), "module "+buddyModule+"\n\ngo 1.26\n")
	write(filepath.Join(f.c, "scripts", "install.sh"), "#!/bin/sh\ncat > '"+f.rec+".stdin'\npwd -P > '"+f.rec+"'\nexit $(cat '"+f.rcFile+"')\n")
	write(f.rcFile, "0\n")
	gitIn(t, f.c, "init", "-q", "-b", "main")
	gitIn(t, f.c, "add", "-A")
	gitIn(t, f.c, "commit", "-q", "-m", "base")
	return f
}

// refAt points ref at sha with its reflog entry dated at, so an age printed
// against updNow is exact.
func refAt(t *testing.T, dir, ref, sha string, at time.Time, logged bool) {
	t.Helper()
	args := []string{"-C", dir}
	if !logged {
		args = append(args, "-c", "core.logAllRefUpdates=false")
	}
	cmd := exec.Command("git", append(args, "update-ref", ref, sha)...)
	cmd.Env = append(os.Environ(), "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t", fmt.Sprintf("GIT_COMMITTER_DATE=@%d +0000", at.Unix()))
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("update-ref: %v\n%s", err, out)
	}
}

func (f updFix) ran(t *testing.T) bool {
	t.Helper()
	b, err := os.ReadFile(f.rec)
	if os.IsNotExist(err) {
		return false
	}
	if err != nil {
		t.Fatal(err)
	}
	want, err := filepath.EvalSymlinks(f.c)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(string(b)); got != want {
		t.Fatalf("the stub ran in %q, want the checkout %q", got, want)
	}
	return true
}

var updNow = time.Date(2026, 10, 27, 21, 0, 0, 0, time.UTC)

// updBin is where the tests say install.sh puts buddy (BUDDY_BIN_DIR): never
// the real ~/bin, which no test may even read.
const updBin = "/nonexistent/buddy-update-test/bin"

// builtAt plays an installed build stamped with rev ("" = no commit recorded).
func builtAt(rev string, modified bool) func(string) (builtFrom, bool) {
	return func(string) (builtFrom, bool) { return builtFrom{rev: rev, modified: modified}, true }
}

func runUpd(t *testing.T, src updateSource, args ...string) (int, string, string) {
	t.Helper()
	return runUpdEnv(t, src, nil, args...)
}

// runUpdEnv is runUpd with more of the environment answered (BUDDY_CHAT).
func runUpdEnv(t *testing.T, src updateSource, more map[string]string, args ...string) (int, string, string) {
	t.Helper()
	if src.sh == "" {
		src.sh = "/bin/sh"
	}
	if src.buildOf == nil {
		src.buildOf = builtAt("", false)
	}
	var out, errb bytes.Buffer
	rc := runUpdate(args, Env{
		Stdin: strings.NewReader(`{"hook_event_name":"Stop"}`), Stdout: &out, Stderr: &errb,
		Now: func() time.Time { return updNow }, Getenv: func(k string) string {
			if v, ok := more[k]; ok {
				return v
			}
			if k == "BUDDY_BIN_DIR" {
				return updBin
			}
			return ""
		},
	}, src)
	return rc, out.String(), errb.String()
}

func TestUpdateRefusesARecordItCannotFollow(t *testing.T) {
	boundedParallel(t)
	cases := []struct {
		name  string
		setup func(t *testing.T, f updFix) string // returns the stamp
		want  string
	}{
		{"no stamp: a plain go build", func(*testing.T, updFix) string { return "" }, "carries no record of the checkout"},
		{"relative stamp", func(*testing.T, updFix) string { return "co" }, "is not a plain absolute path"},
		{"control character", func(_ *testing.T, f updFix) string { return f.c + "\nx" }, "is not a plain absolute path"},
		{"gone", func(_ *testing.T, f updFix) string { return f.c + "-moved" }, "is gone (moved or deleted)"},
		{"no go.mod", func(t *testing.T, f updFix) string {
			if err := os.Remove(filepath.Join(f.c, "go.mod")); err != nil {
				t.Fatal(err)
			}
			return f.c
		}, "has no go.mod"},
		{"another module", func(t *testing.T, f updFix) string {
			if err := os.WriteFile(filepath.Join(f.c, "go.mod"), []byte("module example.com/other\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			return f.c
		}, `declares module "example.com/other", not ` + buddyModule},
		{"no install.sh", func(t *testing.T, f updFix) string {
			if err := os.Remove(filepath.Join(f.c, "scripts", "install.sh")); err != nil {
				t.Fatal(err)
			}
			return f.c
		}, "has no scripts/install.sh"},
		{"install.sh a symlink out of the checkout", func(t *testing.T, f updFix) string {
			sh := filepath.Join(f.c, "scripts", "install.sh")
			elsewhere := filepath.Join(filepath.Dir(f.c), "elsewhere.sh")
			if err := os.Rename(sh, elsewhere); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(elsewhere, sh); err != nil {
				t.Fatal(err)
			}
			return f.c
		}, "has no scripts/install.sh as a regular file"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newUpdFix(t)
			stamp := tc.setup(t, f)
			for _, args := range [][]string{nil, {"--dry-run"}} {
				rc, out, errs := runUpd(t, updateSource{checkout: stamp}, args...)
				if rc != 1 || !strings.Contains(errs, tc.want) || !strings.Contains(errs, "sh <checkout>/scripts/install.sh") {
					t.Fatalf("%v: rc=%d stderr=%q, want 1 naming %q and the fix", args, rc, errs, tc.want)
				}
				if out != "" || f.ran(t) {
					t.Fatalf("%v: a refused record reported or ran something: %q", args, out)
				}
			}
		})
	}
	// The control: the same fixture, its record intact, runs the stub.
	f := newUpdFix(t)
	if rc, _, errs := runUpd(t, updateSource{checkout: f.c}); rc != 0 || !f.ran(t) {
		t.Fatalf("control: rc=%d ran=%v stderr=%q", rc, f.ran(t), errs)
	}
}

func TestUpdatePassesInstallStatusThrough(t *testing.T) {
	boundedParallel(t)
	f := newUpdFix(t)
	rc, out, _ := runUpd(t, updateSource{checkout: f.c})
	if rc != 0 || !f.ran(t) || !strings.Contains(out, "running: sh "+filepath.Join(f.c, "scripts", "install.sh")) {
		t.Fatalf("rc=%d out=%q", rc, out)
	}
	// The verb's stdin (a hook payload, here) never reaches the script.
	if b, err := os.ReadFile(f.rec + ".stdin"); err != nil || len(b) != 0 {
		t.Fatalf("install.sh read %q from stdin (%v), want nothing", b, err)
	}
	os.Remove(f.rec)
	if err := os.WriteFile(f.rcFile, []byte("7\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	rc, _, errs := runUpd(t, updateSource{checkout: f.c})
	if rc != 7 || !f.ran(t) || !strings.Contains(errs, "install.sh exited 7") {
		t.Fatalf("a failing install must be the verb's status: rc=%d stderr=%q", rc, errs)
	}
}

func TestUpdateDryRunRunsNothing(t *testing.T) {
	boundedParallel(t)
	f := newUpdFix(t)
	rc, out, _ := runUpd(t, updateSource{checkout: f.c}, "--dry-run")
	if rc != 0 || f.ran(t) {
		t.Fatalf("dry run: rc=%d ran=%v", rc, f.ran(t))
	}
	if !strings.Contains(out, "dry run: nothing installed; buddy update would run: sh "+filepath.Join(f.c, "scripts", "install.sh")) {
		t.Fatalf("dry run must name what it would run:\n%s", out)
	}
	// The control: the same call without the flag runs it.
	if rc, _, _ := runUpd(t, updateSource{checkout: f.c}); rc != 0 || !f.ran(t) {
		t.Fatalf("control: rc=%d ran=%v", rc, f.ran(t))
	}
}

// The report, state by state. Each row names lines that must appear and lines
// that must not, so a state is told apart from its neighbour, not only seen.
func TestUpdateReportsWhereTheCheckoutStands(t *testing.T) {
	boundedParallel(t)
	type st struct {
		name    string
		setup   func(t *testing.T, f updFix) updateSource
		want    []string
		notWant []string
		refuses bool
	}
	head := func(t *testing.T, f updFix) string { return gitIn(t, f.c, "rev-parse", "HEAD") }
	cases := []st{
		{"equal everywhere, fetched 3h ago", func(t *testing.T, f updFix) updateSource {
			h := head(t, f)
			gitIn(t, f.c, "config", "remote.origin.url", "x")
			refAt(t, f.c, "refs/remotes/origin/main", h, updNow.Add(-50*time.Hour), true)
			fh := filepath.Join(f.c, ".git", "FETCH_HEAD")
			if err := os.WriteFile(fh, []byte(h+"\t\tbranch 'main' of x\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			if err := os.Chtimes(fh, updNow.Add(-3*time.Hour), updNow.Add(-3*time.Hour)); err != nil {
				t.Fatal(err)
			}
			return updateSource{checkout: f.c, buildOf: builtAt(h, false)}
		}, []string{
			"on branch main; clean",
			"HEAD is even with local main",
			"HEAD is even with origin/main, as of the last fetch, 3h ago; it may have moved since",
			"the installed build is HEAD already",
			"fetch, then buddy update --dry-run",
		}, []string{"pull --ff-only", "UNCOMMITTED", "switch main", "git did not record", "last changed here"}, false},
		{"FETCH_HEAD of another remote's branch is not origin/main's", func(t *testing.T, f updFix) updateSource {
			h := head(t, f)
			gitIn(t, f.c, "config", "remote.origin.url", "x")
			refAt(t, f.c, "refs/remotes/origin/main", h, updNow.Add(-5*time.Hour), true)
			fh := filepath.Join(f.c, ".git", "FETCH_HEAD")
			if err := os.WriteFile(fh, []byte(h+"\t\tbranch 'feature' of y\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			if err := os.Chtimes(fh, updNow, updNow); err != nil {
				t.Fatal(err)
			}
			return updateSource{checkout: f.c}
		}, []string{"as of the last fetch; origin/main last changed here 5h ago"}, []string{"last fetch, 0s ago"}, false},
		{"origin/main with no reflog and no FETCH_HEAD", func(t *testing.T, f updFix) updateSource {
			refAt(t, f.c, "refs/remotes/origin/main", head(t, f), updNow, false)
			return updateSource{checkout: f.c}
		}, []string{"as of the last fetch (when that was, git did not record)"}, nil, false},
		{"no local main: origin/main still compared", func(t *testing.T, f updFix) updateSource {
			h := head(t, f)
			refAt(t, f.c, "refs/remotes/origin/main", h, updNow.Add(-time.Hour), true)
			gitIn(t, f.c, "switch", "-q", "-c", "feature")
			gitIn(t, f.c, "branch", "-q", "-D", "main")
			return updateSource{checkout: f.c}
		}, []string{"no local main or master branch", "HEAD is even with origin/main, as of the last fetch; origin/main last changed here 1h ago"}, []string{"no origin/main"}, false},
		{"shallow history: never refused", func(t *testing.T, f updFix) updateSource {
			a := head(t, f)
			commitN(t, f.c, "e", 1)
			if err := os.WriteFile(filepath.Join(f.c, ".git", "shallow"), []byte(head(t, f)+"\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			return updateSource{checkout: f.c, buildOf: builtAt(a, false)}
		}, []string{"history is shallow (or unreadable), so the installed commit"}, []string{"REFUSE", "carries"}, false},
		{"behind origin/main as last fetched, no FETCH_HEAD", func(t *testing.T, f updFix) updateSource {
			commitN(t, f.c, "a", 2)
			ahead := head(t, f)
			gitIn(t, f.c, "reset", "-q", "--hard", "HEAD~2")
			refAt(t, f.c, "refs/remotes/origin/main", ahead, updNow.Add(-2*time.Hour), true)
			return updateSource{checkout: f.c}
		}, []string{
			"HEAD is 0 ahead, 2 behind origin/main, as of the last fetch; origin/main last changed here 2h ago",
			"2 commit(s) on origin/main are not in HEAD: git -C " + f0 + " pull --ff-only, then buddy update again",
			"records no commit",
		}, []string{"switch main", "the installed build is HEAD"}, false},
		{"on another branch, ahead of main, dirty", func(t *testing.T, f updFix) updateSource {
			gitIn(t, f.c, "switch", "-q", "-c", "feature")
			commitN(t, f.c, "b", 1)
			if err := os.WriteFile(filepath.Join(f.c, "b"), []byte("changed"), 0o644); err != nil {
				t.Fatal(err)
			}
			return updateSource{checkout: f.c}
		}, []string{
			"on branch feature; UNCOMMITTED changes to tracked files",
			"HEAD is 1 ahead, 0 behind local main",
			"the install builds branch feature, not main",
			"no origin/main or origin/master recorded here",
		}, []string{"pull --ff-only", "on branch feature; clean"}, false},
		{"installed is older: the install brings commits", func(t *testing.T, f updFix) updateSource {
			old := head(t, f)
			commitN(t, f.c, "c", 2)
			return updateSource{checkout: f.c, buildOf: builtAt(old, false)}
		}, []string{"brings 2 commit(s) the installed build does not have"}, []string{"REFUSE", "carries"}, false},
		{"installed commit unknown here: said, not refused", func(t *testing.T, f updFix) updateSource {
			return updateSource{checkout: f.c, buildOf: builtAt(strings.Repeat("ab", 20), false)}
		}, []string{"the installed commit abababab is not in this checkout, so it cannot be placed"}, []string{"REFUSE"}, false},
		{"installed is NEWER than HEAD: refused", func(t *testing.T, f updFix) updateSource {
			commitN(t, f.c, "d", 1)
			newer := head(t, f)
			gitIn(t, f.c, "reset", "-q", "--hard", "HEAD~1")
			return updateSource{checkout: f.c, buildOf: builtAt(newer, false)}
		}, []string{"carries 1 commit(s) HEAD does not"}, nil, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newUpdFix(t)
			src := tc.setup(t, f)
			want := make([]string, len(tc.want))
			for i, w := range tc.want {
				want[i] = strings.ReplaceAll(w, f0, f.c)
			}
			for _, dry := range []bool{true, false} {
				var args []string
				if dry {
					args = []string{"--dry-run"}
				}
				os.Remove(f.rec)
				rc, out, errs := runUpd(t, src, args...)
				for _, w := range want {
					if !strings.Contains(out, w) {
						t.Errorf("dry=%v: missing %q in:\n%s", dry, w, out)
					}
				}
				for _, w := range tc.notWant {
					if strings.Contains(out+errs, w) {
						t.Errorf("dry=%v: unexpected %q in:\n%s%s", dry, w, out, errs)
					}
				}
				switch {
				case tc.refuses:
					if rc != 1 || f.ran(t) || !strings.Contains(errs, "an older buddy refuses a newer ledger (D-037)") || !strings.Contains(errs, "run: sh "+filepath.Join(f.c, "scripts", "install.sh")) {
						t.Fatalf("dry=%v: a downgrade must refuse, run nothing and name both ways on: rc=%d ran=%v stderr=%q", dry, rc, f.ran(t), errs)
					}
				case dry:
					if rc != 0 || f.ran(t) {
						t.Fatalf("dry run: rc=%d ran=%v", rc, f.ran(t))
					}
				default:
					if rc != 0 || !f.ran(t) {
						t.Fatalf("rc=%d ran=%v stderr=%q", rc, f.ran(t), errs)
					}
				}
			}
		})
	}
}

// f0 stands for the fixture's checkout in a table written before it exists.
const f0 = "<checkout>"

// The installed commit is read from the file install.sh replaces, not from
// the running binary, and the report says when those differ or when there is
// no build there at all.
func TestUpdateReadsTheInstalledFileNotItself(t *testing.T) {
	boundedParallel(t)
	f := newUpdFix(t)
	h := gitIn(t, f.c, "rev-parse", "HEAD")
	var asked []string
	src := updateSource{checkout: f.c, exe: "/somewhere/else/buddy", buildOf: func(p string) (builtFrom, bool) {
		asked = append(asked, p)
		return builtFrom{rev: h, modified: true}, true
	}}
	_, out, _ := runUpd(t, src, "--dry-run")
	if want := filepath.Join(updBin, "buddy"); len(asked) != 1 || asked[0] != want {
		t.Fatalf("read the build of %q, want only %q", asked, want)
	}
	for _, w := range []string{
		"installed  " + filepath.Join(updBin, "buddy") + ": built from " + h[:8] + " plus uncommitted changes",
		"the installed build is HEAD plus uncommitted changes",
		"note       this buddy, /somewhere/else/buddy, is not that file: install.sh leaves it as it is",
	} {
		if !strings.Contains(out, w) {
			t.Errorf("missing %q in:\n%s", w, out)
		}
	}
	// No build there: said, and nothing is compared.
	src.buildOf = func(string) (builtFrom, bool) { return builtFrom{}, false }
	src.exe = filepath.Join(updBin, "buddy")
	_, out, _ = runUpd(t, src, "--dry-run")
	if !strings.Contains(out, "no buddy build at "+filepath.Join(updBin, "buddy")+" to compare with") || strings.Contains(out, "note ") || strings.Contains(out, "  install  ") {
		t.Fatalf("no installed build:\n%s", out)
	}
}

func TestUpdateAnswersHelpAndRefusesWhatItDoesNotKnow(t *testing.T) {
	t.Parallel()
	run := func(args ...string) (int, string, string) {
		var out, errb bytes.Buffer
		rc := Run(append([]string{"update"}, args...), Env{Stdin: strings.NewReader(""), Stdout: &out, Stderr: &errb})
		return rc, out.String(), errb.String()
	}
	for _, h := range [][]string{{"--help"}, {"--dry-run", "--help"}} {
		if rc, out, _ := run(h...); rc != 0 || !strings.HasPrefix(out, "usage: buddy update") {
			t.Fatalf("%v: rc=%d out=%q", h, rc, out)
		}
	}
	for _, bad := range [][]string{{"--check"}, {"now"}, {"--dry-run", "x"}} {
		if rc, _, errs := run(bad...); rc != 1 || !strings.Contains(errs, "refused:") {
			t.Fatalf("%v: rc=%d stderr=%q, want a usage refusal", bad, rc, errs)
		}
	}
	// This test binary was not built by install.sh: no stamp, so the real
	// verb refuses before it reads or runs anything.
	if rc, out, errs := run(); rc != 1 || out != "" || !strings.Contains(errs, "carries no record") {
		t.Fatalf("unstamped: rc=%d out=%q stderr=%q", rc, out, errs)
	}
}

func TestBuddyModuleIsTheRepoModule(t *testing.T) {
	t.Parallel()
	b, err := os.ReadFile(filepath.Join("..", "..", "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	if got := modulePath(b); got != buddyModule {
		t.Fatalf("go.mod declares %q, update checks for %q", got, buddyModule)
	}
	for in, want := range map[string]string{
		"module a.b/c\n":           "a.b/c",
		"// x\nmodule \"a.b/c\"\n": "a.b/c",
		"module a.b/c // note\n":   "a.b/c",
		"modules a.b/c\n":          "",
		"go 1.26\n":                "",
	} {
		if got := modulePath([]byte(in)); got != want {
			t.Errorf("modulePath(%q) = %q, want %q", in, got, want)
		}
	}
}

// A clean filter the checkout's config names is a program `git status` runs
// on a changed file. The report, dry run included, must not run it. The
// negative comes FIRST: the control's plain status refreshes the index, after
// which nothing would run the filter and the negative would pass vacuously.
func TestUpdateRunsNoFilterTheCheckoutConfigures(t *testing.T) {
	boundedParallel(t)
	f := newUpdFix(t)
	marker := filepath.Join(filepath.Dir(f.c), "filter-ran")
	gitIn(t, f.c, "config", "filter.probe.clean", "touch '"+marker+"'; cat")
	if err := os.WriteFile(filepath.Join(f.c, ".git", "info", "attributes"), []byte("go.mod filter=probe\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gm := filepath.Join(f.c, "go.mod")
	b, err := os.ReadFile(gm)
	if err != nil {
		t.Fatal(err)
	}
	b[len(b)-2] = '7' // same size, different content, newer mtime
	if err := os.WriteFile(gm, b, 0o644); err != nil {
		t.Fatal(err)
	}
	later := time.Now().Add(time.Minute)
	if err := os.Chtimes(gm, later, later); err != nil {
		t.Fatal(err)
	}
	rc, out, errs := runUpd(t, updateSource{checkout: f.c}, "--dry-run")
	if rc != 0 || !strings.Contains(out, "UNCOMMITTED changes to tracked files") {
		t.Fatalf("rc=%d: dirtiness must still be read with the filter off:\n%s%s", rc, out, errs)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("the report ran the checkout's clean filter")
	}
	gitIn(t, f.c, "status", "--porcelain")
	if _, err := os.Stat(marker); err != nil {
		t.Fatal("control: a plain git status did not run the filter, so nothing above was tested")
	}
}

// The running buddy compared by resolved path against the checkout's own
// bin/ copy (which install.sh rebuilds): an alias of the checkout path is not
// "another file" (macOS's /var is /private/var).
func TestUpdateNoteResolvesTheCheckoutCopy(t *testing.T) {
	boundedParallel(t)
	f := newUpdFix(t)
	bin := filepath.Join(f.c, "bin", "buddy")
	if err := os.MkdirAll(filepath.Dir(bin), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bin, nil, 0o755); err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(t.TempDir(), "alias")
	if err := os.Symlink(f.c, alias); err != nil {
		t.Fatal(err)
	}
	exe, err := filepath.EvalSymlinks(bin)
	if err != nil {
		t.Fatal(err)
	}
	_, out, _ := runUpd(t, updateSource{checkout: alias, exe: exe}, "--dry-run")
	if strings.Contains(out, "note ") {
		t.Fatalf("the checkout's own bin/buddy, reached through an alias, is not another file:\n%s", out)
	}
	// The control: a copy outside the checkout is named.
	_, out, _ = runUpd(t, updateSource{checkout: alias, exe: "/elsewhere/buddy"}, "--dry-run")
	if !strings.Contains(out, "note       this buddy, /elsewhere/buddy, is not that file") {
		t.Fatalf("control: an outside copy must be named:\n%s", out)
	}
}

// D-124: install.sh stamps the chat posture FIRST in buddy's -ldflags, and this
// reads only that leading -X, so a checkout path that spells the same words
// later in the flags is not a posture. The sed in install.sh is the same
// reading; check-install.sh holds it to real builds.
func TestChatOfReadsOnlyTheLeadingStamp(t *testing.T) {
	t.Parallel()
	from := " -X '" + buddyModule + "/internal/cli.installedFrom=/x'"
	for _, c := range []struct{ flags, want string }{
		{"-X '" + chatStamp + "=off'" + from, "off"},
		{"-X '" + chatStamp + "=on'" + from, "on"},
		{"-X '" + chatStamp + "=off'", "off"},
		// The control for the anchor: the same words after another -X.
		{"-X '" + buddyModule + "/internal/cli.installedFrom=/x/cli.installedChat=off'", ""},
		{from[1:] + " -X '" + chatStamp + "=off'", ""},
		{"-X '" + chatStamp + "=offline'", ""},
		{"-X '" + strings.Replace(chatStamp, ".", "X", 1) + "=off'", ""},
		{"", ""},
	} {
		if got := chatOf(c.flags); got != c.want {
			t.Errorf("chatOf(%q) = %q, want %q", c.flags, got, c.want)
		}
	}
}

// The dry run says the posture install.sh will use, before it runs: kept from
// the installed stamp when BUDDY_CHAT is unset, CHANGED when a run flips it,
// the default when nothing is stamped, and a value that is neither word is
// refused without running install.sh (the stub's record stays absent; the
// other rows are the control that it runs).
func TestUpdateSaysTheChatPosture(t *testing.T) {
	boundedParallel(t)
	stamped := func(chat string) func(string) (builtFrom, bool) {
		return func(string) (builtFrom, bool) { return builtFrom{chat: chat}, true }
	}
	for _, c := range []struct {
		name, asked, installed string
		want                   string
		refuses                bool
	}{
		{"kept off", "", "off", "chat       off (kept: the installed buddy was installed with chat off; BUDDY_CHAT=on on a run changes it)", false},
		{"kept on", "", "on", "chat       on (kept: the installed buddy was installed with chat on; BUDDY_CHAT=off on a run changes it)", false},
		{"default", "", "", "chat       on (the default: the installed buddy records no chat posture", false},
		{"default, no buddylist beside it", "", "", "chat       NOTE: it has no buddylist beside it; if this install was claims-only", false},
		{"switched on", "on", "off", "chat       CHANGED from off to on by BUDDY_CHAT=on;", false},
		{"switched off, folded", " OFF ", "on", "chat       CHANGED from on to off by BUDDY_CHAT=off;", false},
		{"asked, same", "off", "off", "chat       off (BUDDY_CHAT=off on this run;", false},
		{"asked, unstamped", "off", "", "chat       off (BUDDY_CHAT=off on this run;", false},
		{"refused", "no", "off", "chat       BUDDY_CHAT=\"no\" is neither off nor on", true},
		{"refused, one line", "of\nf", "", "chat       BUDDY_CHAT=\"of⏎f\" is neither off nor on", true},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newUpdFix(t)
			src := updateSource{checkout: f.c, buildOf: stamped(c.installed)}
			rc, out, errs := runUpdEnv(t, src, map[string]string{EnvChat: c.asked}, "--dry-run")
			if !strings.Contains(out, c.want) {
				t.Fatalf("want %q in:\n%s", c.want, out)
			}
			if c.refuses != (rc == 1) || c.refuses != strings.Contains(errs, "neither off nor on") {
				t.Fatalf("refuses=%v: rc=%d stderr=%q", c.refuses, rc, errs)
			}
			rc, _, _ = runUpdEnv(t, src, map[string]string{EnvChat: c.asked})
			if c.refuses == f.ran(t) || c.refuses != (rc == 1) {
				t.Fatalf("refuses=%v: the real run rc=%d ran=%v", c.refuses, rc, f.ran(t))
			}
		})
	}
}

// The file the report reads is the file install.sh replaces, through a
// symlink and `..` as the shell resolves them (Codex): filepath.Join cleaned
// link/../bin to <checkout>/bin, another directory than the one the link's
// parent holds. The plain relative bin dir is the control.
func TestUpdateReadsTheBinDirTheShellResolves(t *testing.T) {
	boundedParallel(t)
	f := newUpdFix(t)
	other := t.TempDir()
	for _, d := range []string{filepath.Join(other, "child"), filepath.Join(other, "bin"), filepath.Join(f.c, "bin")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, p := range []string{filepath.Join(other, "bin", "buddy"), filepath.Join(f.c, "bin", "buddy")} {
		if err := os.WriteFile(p, nil, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(filepath.Join(other, "child"), filepath.Join(f.c, "link")); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ dir, want string }{
		{"link/../bin", filepath.Join(other, "bin", "buddy")},
		{"bin", filepath.Join(f.c, "bin", "buddy")},
	} {
		var asked string
		src := updateSource{checkout: f.c, buildOf: func(p string) (builtFrom, bool) { asked = p; return builtFrom{}, true }}
		runUpdEnv(t, src, map[string]string{"BUDDY_BIN_DIR": c.dir}, "--dry-run")
		got, err := filepath.EvalSymlinks(asked)
		if err != nil {
			t.Fatalf("%s: read %q, which does not resolve: %v", c.dir, asked, err)
		}
		want, err := filepath.EvalSymlinks(c.want)
		if err != nil {
			t.Fatal(err)
		}
		if got != want {
			t.Errorf("BUDDY_BIN_DIR=%s: read %q (%s), want %s", c.dir, asked, got, want)
		}
	}
}

// The NOTE is said only when no buddylist sits beside the unstamped buddy:
// a bin dir that holds one is the control, and a stamped buddy never draws it.
func TestUpdateNotesAnUnstampedBuddyWithoutBuddylist(t *testing.T) {
	boundedParallel(t)
	f := newUpdFix(t)
	bin := t.TempDir()
	src := func(chat string) updateSource {
		return updateSource{checkout: f.c, buildOf: func(string) (builtFrom, bool) { return builtFrom{chat: chat}, true }}
	}
	note := "NOTE: it has no buddylist beside it"
	_, out, _ := runUpdEnv(t, src(""), map[string]string{"BUDDY_BIN_DIR": bin}, "--dry-run")
	if !strings.Contains(out, note) {
		t.Fatalf("no buddylist beside an unstamped buddy must be noted:\n%s", out)
	}
	_, out, _ = runUpdEnv(t, src("on"), map[string]string{"BUDDY_BIN_DIR": bin}, "--dry-run")
	if strings.Contains(out, note) {
		t.Fatalf("a stamped buddy is not noted:\n%s", out)
	}
	if err := os.WriteFile(filepath.Join(bin, "buddylist"), nil, 0o755); err != nil {
		t.Fatal(err)
	}
	_, out, _ = runUpdEnv(t, src(""), map[string]string{"BUDDY_BIN_DIR": bin}, "--dry-run")
	if strings.Contains(out, note) {
		t.Fatalf("control: a buddylist beside it draws no note:\n%s", out)
	}
}

// D-135: --wire-hooks reaches install.sh as its argv, and only an install.sh
// that declares the flag (the marker line) is run with it: an older one
// ignored its argv, so the flag would install in full and wire nothing. The
// unflagged run passes no argument at all, its count printed (an empty one
// prints as [] too; Codex code pass): the control that the flag adds it.
func TestUpdateForwardsWireHooksOnlyToAnInstallThatTakesIt(t *testing.T) {
	boundedParallel(t)
	f := newUpdFix(t)
	inst := filepath.Join(f.c, "scripts", "install.sh")
	stub := func(marker string) {
		t.Helper()
		s := "#!/bin/sh\n" + marker + "\n{ printf '%s:' \"$#\"; printf '[%s]' \"$@\"; } > '" + f.rec + ".args'\npwd -P > '" + f.rec + "'\n"
		if err := os.WriteFile(inst, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
		os.Remove(f.rec)
		os.Remove(f.rec + ".args")
	}
	args := func() string {
		t.Helper()
		b, err := os.ReadFile(f.rec + ".args")
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	// An install.sh that only mentions the flag (a comment, an older draft) is
	// not one that takes it.
	for _, m := range []string{"", "# TODO: support --wire-hooks", "#  " + wireMarker[2:], wireMarker + " (soon)"} {
		stub(m)
		rc, _, errs := runUpd(t, updateSource{checkout: f.c}, "--wire-hooks")
		if rc != 1 || f.ran(t) || !strings.Contains(errs, "does not declare the flag") {
			t.Fatalf("marker %q: rc=%d ran=%v stderr=%q, want refused before running", m, rc, f.ran(t), errs)
		}
		rc, out, _ := runUpd(t, updateSource{checkout: f.c}, "--wire-hooks", "--dry-run")
		if rc != 1 || f.ran(t) || !strings.Contains(out, "would REFUSE") {
			t.Fatalf("marker %q dry run: rc=%d out=%q", m, rc, out)
		}
	}
	stub(wireMarker)
	rc, out, _ := runUpd(t, updateSource{checkout: f.c}, "--wire-hooks", "--dry-run")
	if rc != 0 || f.ran(t) || !strings.Contains(out, "would run: sh "+inst+" --wire-hooks") {
		t.Fatalf("dry run: rc=%d ran=%v out=%q", rc, f.ran(t), out)
	}
	rc, out, _ = runUpd(t, updateSource{checkout: f.c}, "--wire-hooks")
	if rc != 0 || !f.ran(t) || args() != "1:[--wire-hooks]" || !strings.Contains(out, "running: sh "+inst+" --wire-hooks") {
		t.Fatalf("wire: rc=%d out=%q", rc, out)
	}
	stub(wireMarker)
	if rc, _, _ := runUpd(t, updateSource{checkout: f.c}); rc != 0 || !f.ran(t) || args() != "0:[]" {
		t.Fatalf("control: the unflagged update passes no argument: rc=%d args=%q", rc, args())
	}
}

// D-232: --refresh-hooks is forwarded the same way, under its OWN marker: an
// install.sh declaring only --wire-hooks predates it and is refused before
// anything runs, so is one declaring neither; one declaring it is run with
// it, and with both flags gets both, in the order the usage line names them.
func TestUpdateForwardsRefreshHooksOnlyToAnInstallThatTakesIt(t *testing.T) {
	boundedParallel(t)
	f := newUpdFix(t)
	inst := filepath.Join(f.c, "scripts", "install.sh")
	stub := func(markers ...string) {
		t.Helper()
		s := "#!/bin/sh\n" + strings.Join(markers, "\n") + "\n{ printf '%s:' \"$#\"; printf '[%s]' \"$@\"; } > '" + f.rec + ".args'\npwd -P > '" + f.rec + "'\n"
		if err := os.WriteFile(inst, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
		os.Remove(f.rec)
		os.Remove(f.rec + ".args")
	}
	args := func() string {
		t.Helper()
		b, err := os.ReadFile(f.rec + ".args")
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	for _, ms := range [][]string{{}, {wireMarker}, {"# TODO: --refresh-hooks"}, {refreshMarker + " (soon)"}} {
		stub(ms...)
		rc, _, errs := runUpd(t, updateSource{checkout: f.c}, "--refresh-hooks")
		if rc != 1 || f.ran(t) || !strings.Contains(errs, "--refresh-hooks: ") || !strings.Contains(errs, refreshMarker) {
			t.Fatalf("markers %q: rc=%d ran=%v stderr=%q, want refused before running", ms, rc, f.ran(t), errs)
		}
		rc, out, _ := runUpd(t, updateSource{checkout: f.c}, "--refresh-hooks", "--dry-run")
		if rc != 1 || f.ran(t) || !strings.Contains(out, "would REFUSE") {
			t.Fatalf("markers %q dry run: rc=%d out=%q", ms, rc, out)
		}
	}
	// Both flags to an install.sh declaring only --refresh-hooks: the wire
	// flag's own marker still refuses it.
	stub(refreshMarker)
	if rc, _, errs := runUpd(t, updateSource{checkout: f.c}, "--wire-hooks", "--refresh-hooks"); rc != 1 || f.ran(t) || !strings.Contains(errs, "--wire-hooks: ") {
		t.Fatalf("refresh marker only, both flags: rc=%d stderr=%q", rc, errs)
	}
	rc, out, _ := runUpd(t, updateSource{checkout: f.c}, "--refresh-hooks", "--dry-run")
	if rc != 0 || f.ran(t) || !strings.Contains(out, "would run: sh "+inst+" --refresh-hooks") {
		t.Fatalf("dry run: rc=%d ran=%v out=%q", rc, f.ran(t), out)
	}
	rc, out, _ = runUpd(t, updateSource{checkout: f.c}, "--refresh-hooks")
	if rc != 0 || !f.ran(t) || args() != "1:[--refresh-hooks]" || !strings.Contains(out, "running: sh "+inst+" --refresh-hooks") {
		t.Fatalf("refresh: rc=%d out=%q args=%q", rc, out, args())
	}
	stub(wireMarker, refreshMarker)
	rc, out, _ = runUpd(t, updateSource{checkout: f.c}, "--refresh-hooks", "--wire-hooks")
	if rc != 0 || args() != "2:[--wire-hooks][--refresh-hooks]" || !strings.Contains(out, "running: sh "+inst+" --wire-hooks --refresh-hooks") {
		t.Fatalf("both: rc=%d out=%q args=%q", rc, out, args())
	}
}

// D-271: --set NAME=VALUE is forwarded under its own marker, as typed and in
// the order typed, after the other flags; an install.sh without the marker is
// refused before anything runs. Which names and sizes are taken is
// install.sh's to say, so a name this buddy has never heard of is forwarded.
func TestUpdateForwardsSetOnlyToAnInstallThatTakesIt(t *testing.T) {
	boundedParallel(t)
	f := newUpdFix(t)
	inst := filepath.Join(f.c, "scripts", "install.sh")
	stub := func(markers ...string) {
		t.Helper()
		s := "#!/bin/sh\n" + strings.Join(markers, "\n") + "\n{ printf '%s:' \"$#\"; printf '[%s]' \"$@\"; } > '" + f.rec + ".args'\npwd -P > '" + f.rec + "'\n"
		if err := os.WriteFile(inst, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
		os.Remove(f.rec)
		os.Remove(f.rec + ".args")
	}
	args := func() string {
		t.Helper()
		b, err := os.ReadFile(f.rec + ".args")
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	for _, ms := range [][]string{{}, {wireMarker, refreshMarker}, {"# TODO: --set"}, {setMarker + " (soon)"}} {
		stub(ms...)
		rc, _, errs := runUpd(t, updateSource{checkout: f.c}, "--set", "BUDDY_HANDOFF_MAX=500k")
		if rc != 1 || f.ran(t) || !strings.Contains(errs, "--set: ") || !strings.Contains(errs, setMarker) {
			t.Fatalf("markers %q: rc=%d ran=%v stderr=%q, want refused before running", ms, rc, f.ran(t), errs)
		}
	}
	stub(setMarker)
	rc, out, _ := runUpd(t, updateSource{checkout: f.c}, "--set", "BUDDY_HANDOFF_MAX=500k", "--dry-run")
	if rc != 0 || f.ran(t) || !strings.Contains(out, "would run: sh "+inst+" --set BUDDY_HANDOFF_MAX=500k (from") {
		t.Fatalf("dry run: rc=%d ran=%v out=%q", rc, f.ran(t), out)
	}
	// A value with a space stays one argument.
	rc, out, _ = runUpd(t, updateSource{checkout: f.c}, "--set", "BUDDY_HANDOFF_MAX=500k", "--set=NEW_NAME=a b")
	if rc != 0 || args() != "4:[--set][BUDDY_HANDOFF_MAX=500k][--set][NEW_NAME=a b]" ||
		!strings.Contains(out, "running: sh "+inst+" --set BUDDY_HANDOFF_MAX=500k --set 'NEW_NAME=a b' (from") {
		t.Fatalf("set: rc=%d out=%q args=%q", rc, out, args())
	}
	stub(wireMarker, setMarker)
	if rc, _, _ = runUpd(t, updateSource{checkout: f.c}, "--set", "A=1", "--wire-hooks"); rc != 0 || args() != "3:[--wire-hooks][--set][A=1]" {
		t.Fatalf("both: rc=%d args=%q", rc, args())
	}
	// An empty variable: the next flag is not the value (D-210).
	stub(wireMarker, setMarker)
	if rc, _, _ = runUpd(t, updateSource{checkout: f.c}, "--set", "--wire-hooks"); rc == 0 || f.ran(t) {
		t.Fatalf("--set --wire-hooks: rc=%d ran=%v, want refused", rc, f.ran(t))
	}
}

// install.sh --set writes a size only as buddy reads it (D-271): each value
// wire-hooks.py's size_of takes is the same number to declaredWindow, and the
// ones buddy reads as undeclared are taken by neither. size_of may refuse
// more (the rows marked stricter), never less.
func TestSetTakesOnlyASizeBuddyReads(t *testing.T) {
	boundedParallel(t)
	py, err := exec.LookPath("python3")
	if err != nil {
		t.Fatal("python3 is needed (the hermetic tier's own requirement)")
	}
	stricter := map[string]bool{" 500k": true, "500k ": true, "500k\n": true, "500 k": true, "+500k": true}
	values := []string{"500k", "500K", "1m", "1M", "400000", "0500k", "1099511627776", "1099511627777",
		"1099511627k", "1099511628k", "1099511m", "1099512m", "", "0", "0k", "k", "-5", "1.5M", "1e3", "1_000", "500kk", "500g",
		"off", "18446744073709552k", "9223372036854775807", "999999999999999999999", "\u0665\u0660k",
		" 500k", "500k ", "500k\n", "500 k", "+500k"}
	const prog = `import importlib.util as u, sys
s = u.spec_from_file_location("w", sys.argv[1]); w = u.module_from_spec(s); s.loader.exec_module(w)
print("\n".join(str(w.size_of(v)) for v in sys.argv[2:]))`
	cmd := exec.Command(py, append([]string{"-I", "-B", "-c", prog, filepath.Join("..", "..", "scripts", "wire-hooks.py")}, values...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("size_of: %v: %s", err, out)
	}
	got := strings.Fields(string(out))
	if len(got) != len(values) {
		t.Fatalf("%d answers for %d values: %q", len(got), len(values), out)
	}
	for i, v := range values {
		want := strconv.FormatInt(declaredWindow(v), 10)
		if stricter[v] {
			if want == "0" {
				t.Errorf("%q is no longer a size to buddy; the stricter row tests nothing", v)
			}
			want = "0"
		}
		if got[i] != want {
			t.Errorf("size_of(%q) = %s, want %s", v, got[i], want)
		}
	}
}

// The real install.sh carries each marker, as a line of its own.
func TestInstallScriptDeclaresWireHooks(t *testing.T) {
	for _, m := range []string{wireMarker, refreshMarker, setMarker} {
		if !declares(filepath.Join("..", "..", "scripts", "install.sh"), m) {
			t.Fatalf("scripts/install.sh lacks the line %q that buddy update looks for", m)
		}
	}
}
