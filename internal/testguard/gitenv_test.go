package testguard

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Every name git lists, and the fallback's, is gone after a scrub; a name
// outside the list survives (the control that it is not clearing GIT_*
// wholesale, which would take GIT_CONFIG_GLOBAL and the like with it).
func TestScrubGitEnvUnsetsGitsLocalEnvironment(t *testing.T) {
	for _, n := range gitLocalEnv {
		t.Setenv(n, "/nowhere/"+n)
	}
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1") // not a local var: must survive
	removed := ScrubGitEnv()
	for _, n := range gitLocalEnv {
		if v, set := os.LookupEnv(n); set {
			t.Errorf("%s still set to %q after the scrub", n, v)
		}
	}
	if len(removed) < len(gitLocalEnv) {
		t.Errorf("reported %d removed, planted %d: %v", len(removed), len(gitLocalEnv), removed)
	}
	if os.Getenv("GIT_CONFIG_NOSYSTEM") != "1" {
		t.Error("GIT_CONFIG_NOSYSTEM is not one of git's local vars and must survive")
	}
}

// With no git to ask, the fixed list still clears GIT_DIR: the arm that
// matters when git cannot run at all.
func TestScrubGitEnvWithoutGitStillClearsGitDir(t *testing.T) {
	t.Setenv("PATH", t.TempDir()) // an empty directory: no git on PATH
	t.Setenv("GIT_DIR", "/nowhere/.git/worktrees/x")
	ScrubGitEnv()
	if v, set := os.LookupEnv("GIT_DIR"); set {
		t.Fatalf("GIT_DIR still set to %q with git absent", v)
	}
}

// The fallback is git's list: a name git reports that the copy lacks means the
// copy has drifted, and a machine whose git cannot run would keep it set.
func TestScrubGitEnvFallbackCoversWhatGitReports(t *testing.T) {
	out, err := exec.Command("git", "rev-parse", "--local-env-vars").Output()
	if err != nil {
		t.Skipf("git unavailable: %v", err)
	}
	have := map[string]bool{}
	for _, n := range gitLocalEnv {
		have[n] = true
	}
	for _, n := range strings.Fields(string(out)) {
		if !have[n] {
			t.Errorf("git lists %s as a local env var and the fallback copy does not", n)
		}
	}
}

// The failure it exists for, end to end: an absolute GIT_DIR pointing at a
// "real" repository, a fixture-style `git -C <tmp> init` and `config` after
// the scrub, and the real repository's config untouched. Without the scrub
// (the control, run first) the same commands write into the real one —
// proving the leg is armed on this machine's git.
func TestScrubGitEnvKeepsAFixtureOutOfTheRealRepository(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git unavailable")
	}
	real := filepath.Join(t.TempDir(), "real")
	if out, err := exec.Command("git", "init", "-q", real).CombinedOutput(); err != nil {
		t.Fatalf("git init real: %v\n%s", err, out)
	}
	realGitDir := filepath.Join(real, ".git")
	fixture := func(t *testing.T) {
		tmp := t.TempDir()
		for _, args := range [][]string{{"init", "-q"}, {"config", "core.bare", "true"}} {
			cmd := exec.Command("git", append([]string{"-C", tmp}, args...)...)
			cmd.Env = os.Environ()
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("git %v: %v\n%s", args, err, out)
			}
		}
	}
	bare := func() string {
		out, _ := exec.Command("git", "--git-dir", realGitDir, "config", "core.bare").Output()
		return strings.TrimSpace(string(out))
	}

	t.Run("control: an inherited GIT_DIR sends the fixture to the real repository", func(t *testing.T) {
		t.Setenv("GIT_DIR", realGitDir)
		fixture(t)
		if got := bare(); got != "true" {
			t.Fatalf("the control did not reach the real repository (core.bare=%q): the leg is not armed", got)
		}
	})
	if out, err := exec.Command("git", "--git-dir", realGitDir, "config", "core.bare", "false").CombinedOutput(); err != nil {
		t.Fatalf("reset: %v\n%s", err, out)
	}
	t.Run("scrubbed: the fixture stays in its own temp dir", func(t *testing.T) {
		t.Setenv("GIT_DIR", realGitDir)
		ScrubGitEnv()
		fixture(t)
		if got := bare(); got != "false" {
			t.Fatalf("the real repository's core.bare is %q after a scrubbed fixture", got)
		}
	})
}

// D-246: under DisableUserCommitGate a user-level hook.buddy-commit-gate does
// not run, while the wrapped global's identity still reaches git (the commit
// needs it: the fixture repository sets none). The control: the same commit
// under the unwrapped file runs the hook. Re-calling it wraps nothing again.
func TestDisableUserCommitGateTurnsOffOnlyThatHook(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git on PATH")
	}
	dir := t.TempDir()
	real := filepath.Join(dir, "real")
	marker := filepath.Join(dir, "ran")
	cfg := "[user]\n\tname = w\n\temail = w@w\n[commit]\n\tgpgsign = false\n" +
		"[hook \"buddy-commit-gate\"]\n\tcommand = touch '" + marker + "'\n\tevent = pre-commit\n"
	if err := os.WriteFile(real, []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG_GLOBAL", real)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	git := func(args ...string) (string, error) {
		out, err := exec.Command("git", args...).CombinedOutput()
		return string(out), err
	}
	commit := func() bool { // whether the hook ran; a failed commit is fatal
		os.Remove(marker)
		repo := t.TempDir()
		if out, err := git("init", "-q", repo); err != nil {
			t.Fatalf("git init: %v: %s", err, out)
		}
		if out, err := git("-C", repo, "commit", "--allow-empty", "-q", "-m", "m"); err != nil {
			t.Fatalf("git commit (identity comes only from the global file): %v: %s", err, out)
		}
		_, err := os.Stat(marker)
		return err == nil
	}
	if out, _ := git("-C", dir, "hook", "list", "pre-commit"); !strings.Contains(out, "buddy-commit-gate") {
		t.Skipf("this git lists no config hooks (older than 2.54): %q", out)
	}
	if !commit() {
		t.Fatal("control: the user-level hook did not run under the unwrapped global config")
	}
	t.Setenv("TMPDIR", t.TempDir()) // the wrapper goes there, and with it: 298 were left in TMPDIR
	DisableUserCommitGate()
	w := os.Getenv("GIT_CONFIG_GLOBAL")
	if w == real || !strings.HasPrefix(filepath.Base(w), wrapperPrefix) {
		t.Fatalf("GIT_CONFIG_GLOBAL is %q, not a wrapper", w)
	}
	if commit() {
		t.Fatal("the user-level hook ran under the wrapper")
	}
	DisableUserCommitGate()
	if got := os.Getenv("GIT_CONFIG_GLOBAL"); got != w {
		t.Fatalf("a second call re-wrapped: %q, then %q", w, got)
	}
}

// D-246, the orchestrator's ruling: a machine whose global config holds no
// hook.buddy-commit-gate key runs its tests exactly as before, so
// GIT_CONFIG_GLOBAL is left as it was, unset included. The positive rows:
// the hook in ~/.gitconfig, in XDG's file, reached through an include, or
// a lone event, each wraps. A key of another hook whose name extends ours
// does not.
func TestDisableUserCommitGateOnlyWhereTheHookIs(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git on PATH")
	}
	const hook = "[hook \"buddy-commit-gate\"]\n\tcommand = true\n\tevent = pre-commit\n"
	const user = "[user]\n\tname = w\n\temail = w@w\n"
	for _, tc := range []struct {
		name              string
		global, home, xdg string // "" writes no file; global "" leaves GIT_CONFIG_GLOBAL unset
		included          string // a file global includes, when set
		wrap              bool
	}{
		{name: "no hook, GIT_CONFIG_GLOBAL unset", home: user, xdg: user},
		{name: "no hook, no global file at all"},
		{name: "no hook, GIT_CONFIG_GLOBAL set", global: user},
		{name: "another hook whose name extends ours", global: user + "[hook \"buddy-commit-gate.x\"]\n\tcommand = true\n"},
		{name: "the hook in ~/.gitconfig", home: user + hook, wrap: true},
		{name: "the hook in XDG's git/config", xdg: hook, wrap: true},
		{name: "the hook in XDG's git/config beside a ~/.gitconfig (which --global alone reads)", home: user, xdg: hook, wrap: true},
		{name: "the hook in GIT_CONFIG_GLOBAL", global: user + hook, wrap: true},
		{name: "the hook through an include", global: user, included: hook, wrap: true},
		{name: "an event alone", global: "[hook \"buddy-commit-gate\"]\n\tevent = pre-commit\n", wrap: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			write := func(p, s string) {
				if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(p, []byte(s), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			t.Setenv("HOME", dir)
			t.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, "xdg"))
			t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
			if tc.home != "" {
				write(filepath.Join(dir, ".gitconfig"), tc.home)
			}
			if tc.xdg != "" {
				write(filepath.Join(dir, "xdg", "git", "config"), tc.xdg)
			}
			want := ""
			t.Setenv("GIT_CONFIG_GLOBAL", "")
			if tc.global != "" {
				want = filepath.Join(dir, "global")
				g := tc.global
				if tc.included != "" {
					inc := filepath.Join(dir, "inc")
					write(inc, tc.included)
					g += "[include]\n\tpath = " + inc + "\n"
				}
				write(want, g)
				os.Setenv("GIT_CONFIG_GLOBAL", want)
			} else {
				os.Unsetenv("GIT_CONFIG_GLOBAL")
			}
			t.Setenv("TMPDIR", t.TempDir()) // the wrapper goes there, and with it: 298 were left in TMPDIR
			DisableUserCommitGate()
			got, set := os.LookupEnv("GIT_CONFIG_GLOBAL")
			switch {
			case tc.wrap && !strings.HasPrefix(filepath.Base(got), wrapperPrefix):
				t.Fatalf("the hook is configured, and GIT_CONFIG_GLOBAL is %q, not a wrapper", got)
			case !tc.wrap && want == "" && set:
				t.Fatalf("no hook, and GIT_CONFIG_GLOBAL was set to %q (it was unset)", got)
			case !tc.wrap && want != "" && got != want:
				t.Fatalf("no hook, and GIT_CONFIG_GLOBAL changed from %q to %q", want, got)
			}
		})
	}
}

// D-246: a relative GIT_CONFIG_GLOBAL is the caller's cwd's file. Included
// from the wrapper as written, git resolved it against the temp dir and the
// caller's identity vanished (the Codex code pass); the wrapper names it
// absolutely, so git run from anywhere still reads it.
func TestDisableUserCommitGateKeepsARelativeGlobal(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git on PATH")
	}
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "cfg"), 0o700); err != nil {
		t.Fatal(err)
	}
	cfg := "[user]\n\tname = rel\n[hook \"buddy-commit-gate\"]\n\tcommand = true\n\tevent = pre-commit\n"
	if err := os.WriteFile(filepath.Join(dir, "cfg", "gitconfig"), []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	t.Setenv("HOME", dir)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join("cfg", "gitconfig"))
	t.Setenv("TMPDIR", t.TempDir()) // the wrapper goes there, and with it: 298 were left in TMPDIR
	DisableUserCommitGate()
	if w := os.Getenv("GIT_CONFIG_GLOBAL"); !strings.HasPrefix(filepath.Base(w), wrapperPrefix) {
		t.Fatalf("the hook is configured, and GIT_CONFIG_GLOBAL is %q, not a wrapper", w)
	}
	cmd := exec.Command("git", "config", "user.name")
	cmd.Dir = t.TempDir()
	if out, err := cmd.Output(); err != nil || strings.TrimSpace(string(out)) != "rel" {
		t.Fatalf("user.name through the wrapper from another directory: %q, %v (want \"rel\")", out, err)
	}
}
