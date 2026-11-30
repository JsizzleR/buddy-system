package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// What the commit gate relies on from the environment git hands a pre-commit
// hook, pinned against the git on this machine by REAL commits through a real
// hook (#162).
//
// WHY. The charter's git facts said "GIT_DIR is NOT exported" to a pre-commit
// hook, measured on git 2.50.1 (which worktree, it did not say). Re-measured
// on 2.54.0 (2026-11-30): true in a main worktree, false in a LINKED one,
// where git exports an absolute GIT_DIR=<common>/worktrees/<id>, and
// `git -C <subdir>` from such a hook then reports the subdirectory as the
// worktree root. And `git commit -a` points GIT_INDEX_FILE at
// <gitdir>/index.lock, which the real index does not match yet: a child git
// with GIT_* stripped reads the real index and MISSES the paths -a stages, a
// silent allow, worse than the partial commit's false warning the charter
// already named. check-commit-gate.sh's QA-5 drives the partial commit in a
// main worktree; nothing drove a linked one or -a, and a statement about
// git's environment no test pins holds only until the next git release.
//
// MUTATED (a private copy, 2026-11-30): commitGitEnv dropping GIT_INDEX_FILE,
// or every GIT_*, fails the four partial and -a rows (the -a commit then
// exits 0 carrying alpha's path); the shim unsetting GIT_DIR fails the four
// linked rows; it running from sub/, or exporting GIT_WORK_TREE, fails all
// eight, as does .githooks/pre-commit unsetting GIT_INDEX_FILE; the child not
// restoring git's environment fails partial and -a.
//
// WHAT IT PINS, per worktree kind (main, linked) and commit shape (plain,
// partial `git commit <path>` beside a staged path, `-a`, run from a
// subdirectory):
//   - the shape: the hook's cwd is the worktree's toplevel; GIT_WORK_TREE is
//     never set; GIT_DIR is unset in a main worktree and the absolute
//     per-worktree gitdir in a linked one; GIT_INDEX_FILE is the relative
//     ".git/index" for a main worktree's plain commit and otherwise absolute,
//     naming index, next-index-<pid>.lock or index.lock in the gitdir;
//     GIT_PREFIX is the subdirectory git was run from. Exact, so a git that
//     changes one fails here and names the charter GIVEN to re-measure.
//   - the verdict: the gate, run by the hook in git's own environment, refuses
//     (deny posture) exactly the commits that carry a peer's claimed path:
//     the partial commit is allowed though that path is staged, and the -a
//     commit refused though nothing was staged by hand.
//
// HOW THE GATE RUNS. git runs the shipped .githooks/pre-commit, whose
// `exec buddy commit-gate` finds a shim first on PATH; the shim execs this
// test binary as TestCommitGateHookChild, which runs Run(commit-gate) the way
// cmd/buddy does. One indirection: the child's TestMain scrubs git's local
// environment before any test runs (#49), so the shim first writes `env` to
// a file and the child puts back every GIT_* line from it. Those are the
// values the hook passed on, byte for byte; the cwd survives exec untouched.
//
// The commits run with a minimal environment (PATH, TMPDIR, a throwaway HOME,
// the identity) so neither this machine's global git config nor the session
// running the suite (CLAUDE_CODE_SESSION_ID, BUDDY_*) reaches the gate.

const (
	hookEnvOutVar = "BUDDY_TEST_HOOK_ENV_OUT"
	// hookChildDeadline bounds one commit, its hook and the child gate.
	hookChildDeadline = 60 * time.Second
)

// TestCommitGateHookChild is not a test on its own: it is the commit gate the
// fixture's pre-commit hook execs, and it returns at once otherwise. Its
// os.Setenv is not the race cli_test.go warns against: it runs only in that
// exec'd process, which runs this one test and exits before any other.
func TestCommitGateHookChild(t *testing.T) {
	dump := os.Getenv(hookEnvOutVar)
	if dump == "" {
		return
	}
	b, err := os.ReadFile(dump)
	if err != nil {
		fmt.Fprintf(os.Stderr, "hook child: %v\n", err)
		os.Exit(commitGateBroken)
	}
	for _, line := range strings.Split(string(b), "\n") {
		if k, v, ok := strings.Cut(line, "="); ok && strings.HasPrefix(k, "GIT_") {
			os.Setenv(k, v)
		}
	}
	cwd, _ := os.Getwd()
	os.Exit(Run([]string{"commit-gate"}, Env{Stdin: strings.NewReader(""), Stdout: os.Stdout, Stderr: os.Stderr, Cwd: cwd}))
}

func TestCommitGateUnderGitsHookEnvironment(t *testing.T) {
	boundedParallel(t)
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	type shape struct {
		name   string
		setup  func(t *testing.T, f *fixture, wt string) // after the base commit
		args   []string                                  // git commit's
		subdir string                                    // where git commit runs, under the worktree
		index  string                                    // GIT_INDEX_FILE: regexp of its base in the gitdir
		prefix string                                    // GIT_PREFIX
		refuse bool                                      // does the commit carry held/x?
	}
	write := func(t *testing.T, wt, p, s string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(wt, filepath.FromSlash(p)), []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	shapes := []shape{
		{name: "plain", setup: func(t *testing.T, f *fixture, wt string) {
			write(t, wt, "held/x", "2\n")
			f.git(t, wt, "add", "held/x")
		}, args: []string{"-q", "-m", "plain"}, index: `index`, refuse: true},
		// held/x staged, free/y committed alone: git builds a temporary index
		// holding only free/y's change, and the gate must read THAT one.
		{name: "partial", setup: func(t *testing.T, f *fixture, wt string) {
			write(t, wt, "held/x", "2\n")
			f.git(t, wt, "add", "held/x")
			write(t, wt, "free/y", "2\n")
		}, args: []string{"-q", "-m", "partial", "free/y"}, index: `next-index-[0-9]+\.lock`},
		// Nothing staged by hand: -a stages held/x into index.lock, and only
		// that index says the commit carries it.
		{name: "all", setup: func(t *testing.T, f *fixture, wt string) {
			write(t, wt, "held/x", "2\n")
		}, args: []string{"-q", "-a", "-m", "all"}, index: `index\.lock`, refuse: true},
		{name: "subdir", setup: func(t *testing.T, f *fixture, wt string) {
			write(t, wt, "held/x", "2\n")
			f.git(t, wt, "add", "held/x")
		}, args: []string{"-q", "-m", "subdir"}, subdir: "sub", index: `index`, prefix: "sub/", refuse: true},
	}
	for _, linked := range []bool{false, true} {
		for _, sh := range shapes {
			kind := "main"
			if linked {
				kind = "linked"
			}
			t.Run(kind+"/"+sh.name, func(t *testing.T) {
				f := newFixture(t)
				f.initAndHello(t)
				wt := f.repo
				if linked {
					wt = f.wtB
				}
				for _, p := range []string{"held/x", "free/y", "sub/z"} {
					if err := os.MkdirAll(filepath.Join(wt, filepath.Dir(p)), 0o755); err != nil {
						t.Fatal(err)
					}
					write(t, wt, p, "1\n")
				}
				f.git(t, wt, "add", "-A")
				f.git(t, wt, "commit", "-q", "-m", "base")
				// alpha holds held/; bravo commits.
				f.claimFor(t, "sess-a", "held-work", "peer", "held")
				sh.setup(t, f, wt)

				gitDir := canonPath(t, gitOut(t, wt, "rev-parse", "--absolute-git-dir"))
				// The SHIPPED hook, linked in, so what it does to git's
				// environment is under test too (Codex code pass: a hook of
				// the test's own let `unset GIT_INDEX_FILE` in
				// .githooks/pre-commit survive). It finds `buddy` on PATH;
				// the one first on it is a shim that records what it was
				// handed and execs this binary as the gate.
				hooks := filepath.Join(t.TempDir(), "hooks")
				bin := filepath.Join(t.TempDir(), "bin")
				for _, d := range []string{hooks, bin} {
					if err := os.MkdirAll(d, 0o755); err != nil {
						t.Fatal(err)
					}
				}
				shipped, err := filepath.Abs(filepath.Join("..", "..", ".githooks", "pre-commit"))
				if err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(shipped, filepath.Join(hooks, "pre-commit")); err != nil {
					t.Fatal(err)
				}
				dump := filepath.Join(hooks, "env.txt")
				shim := "#!/bin/sh\n[ \"$*\" = commit-gate ] || { echo \"shim: called as: $*\" >&2; exit 9; }\n" +
					"env > \"$" + hookEnvOutVar + "\"\npwd -P > \"$" + hookEnvOutVar + ".cwd\"\n" +
					"exec " + shQuote(exe) + " -test.run='^TestCommitGateHookChild$' -test.count=1\n"
				if err := os.WriteFile(filepath.Join(bin, "buddy"), []byte(shim), 0o755); err != nil {
					t.Fatal(err)
				}
				// Repository config, not `-c`: a -c reaches the hook as
				// GIT_CONFIG_PARAMETERS, which no real commit carries.
				f.git(t, wt, "config", "core.hooksPath", hooks)

				home := t.TempDir()
				ctx, cancel := context.WithTimeout(context.Background(), hookChildDeadline)
				defer cancel()
				cmd := exec.CommandContext(ctx, "git", append([]string{"commit"}, sh.args...)...)
				cmd.Dir = filepath.Join(wt, sh.subdir)
				cmd.WaitDelay = 10 * time.Second
				cmd.Env = []string{
					"PATH=" + bin + string(os.PathListSeparator) + os.Getenv("PATH"), "TMPDIR=" + os.Getenv("TMPDIR"), "HOME=" + home,
					"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t",
					EnvClaudeSession + "=sess-b", EnvCommitPosture + "=deny", EnvOwnClaim + "=warn",
					hookEnvOutVar + "=" + dump,
				}
				var out bytes.Buffer
				cmd.Stdout, cmd.Stderr = &out, &out
				runErr := cmd.Run()
				if ctx.Err() != nil {
					t.Fatalf("git commit did not finish in %s: %v\n%s", hookChildDeadline, runErr, out.String())
				}

				// The shape. Any failure here is git having changed what it
				// hands a hook: re-measure and correct the charter's "Git facts
				// relevant to hooks" GIVEN, then commitgate.go and
				// .githooks/pre-commit against it.
				b, err := os.ReadFile(dump)
				if err != nil {
					t.Fatalf("the hook never ran (%v); git said:\n%s", err, out.String())
				}
				env := map[string]string{}
				for _, line := range strings.Split(string(b), "\n") {
					if k, v, ok := strings.Cut(line, "="); ok && strings.HasPrefix(k, "GIT_") {
						env[k] = v
					}
				}
				cwd, err := os.ReadFile(dump + ".cwd")
				if err != nil {
					t.Fatal(err)
				}
				top := canonPath(t, wt)
				if got := strings.TrimSuffix(string(cwd), "\n"); got != top {
					t.Errorf("git charter fact: the hook's cwd is %q, not the worktree toplevel %q", got, top)
				}
				if v, ok := env["GIT_WORK_TREE"]; ok {
					t.Errorf("git charter fact: GIT_WORK_TREE is now exported (%q)", v)
				}
				switch v, ok := env["GIT_DIR"]; {
				case !linked && ok:
					t.Errorf("git charter fact: a main worktree's hook now gets GIT_DIR=%q", v)
				case linked && !ok:
					t.Errorf("git charter fact: a linked worktree's hook no longer gets GIT_DIR (it was the absolute %q)", gitDir)
				case linked && canonPath(t, v) != gitDir:
					t.Errorf("git charter fact: a linked worktree's GIT_DIR is %q, not its absolute gitdir %q", v, gitDir)
				}
				idx, ok := env["GIT_INDEX_FILE"]
				switch {
				case !ok:
					t.Errorf("git charter fact: GIT_INDEX_FILE is no longer exported")
				case !linked && sh.index == "index":
					if idx != ".git/index" {
						t.Errorf("git charter fact: a main worktree's plain commit names GIT_INDEX_FILE=%q, not the relative .git/index", idx)
					}
				case !filepath.IsAbs(idx) || canonPath(t, filepath.Dir(idx)) != gitDir ||
					!regexp.MustCompile(`^`+sh.index+`$`).MatchString(filepath.Base(idx)):
					t.Errorf("git charter fact: GIT_INDEX_FILE=%q, want an absolute %s/%s", idx, gitDir, sh.index)
				}
				if v, ok := env["GIT_PREFIX"]; !ok || v != sh.prefix {
					t.Errorf("git charter fact: GIT_PREFIX=%q (set %v), want %q", v, ok, sh.prefix)
				}

				// The verdict, from the gate run in that environment.
				refused := runErr != nil
				if refused {
					var ee *exec.ExitError
					if !errors.As(runErr, &ee) {
						t.Fatalf("git commit: %v\n%s", runErr, out.String())
					}
				}
				switch {
				case sh.refuse && !(refused && strings.Contains(out.String(), "REFUSING") && strings.Contains(out.String(), "held/x")):
					t.Errorf("the commit carries held/x, alpha's, and the gate must refuse it naming the path (exit err %v):\n%s", runErr, out.String())
				case !sh.refuse && refused:
					t.Errorf("the commit carries only free/y, and the gate refused it (it read an index other than the one being committed):\n%s", out.String())
				case !sh.refuse && strings.Contains(out.String(), "held/x"):
					t.Errorf("held/x is staged but not in this commit, and the gate named it:\n%s", out.String())
				case !sh.refuse && !strings.Contains(out.String(), "free/y"):
					// The positive control: the gate ran and listed the path
					// it saw, in the report of paths no claim of bravo's covers.
					t.Errorf("the gate did not report free/y, so it is not known to have run or to have seen the commit:\n%s", out.String())
				}
			})
		}
	}
}

// gitOut runs git in dir with the suite's (scrubbed) environment and returns
// its one line of output.
func gitOut(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	b, err := cmd.Output()
	if err != nil {
		t.Fatalf("git %v: %v", args, err)
	}
	return strings.TrimSuffix(string(b), "\n")
}

// canonPath resolves symlinks (TMPDIR is /var/folders, /private/var on disk).
func canonPath(t *testing.T, p string) string {
	t.Helper()
	c, err := filepath.EvalSymlinks(p)
	if err != nil {
		t.Fatalf("resolve %s: %v", p, err)
	}
	return c
}

// shQuote single-quotes s for sh.
func shQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }
