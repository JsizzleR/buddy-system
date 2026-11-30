package testguard

// ScrubGitEnv: a test binary that runs git must not inherit git's LOCAL
// environment (issue #49). TestMain calls it before m.Run, in every package
// whose tests exec git; check.sh fails a package that execs git in a test
// without it.
//
// WHAT HAPPENED (2026-09-27). A push from a LINKED worktree ran the pre-push
// hook, which runs the hermetic tier. Git runs a hook with GIT_DIR set, and in
// a linked worktree it is ABSOLUTE (<repo>/.git/worktrees/<name>). The
// fixtures' `git -C <tmp> …` inherited it, and -C does not override an
// absolute GIT_DIR, so every fixture ran against the REAL repository: the
// refused-repository fixture wrote core.bare=true and
// core.repositoryformatversion=99 into the real .git/config (every git
// command there then died, and the buddy gate failed closed for every
// session), and others created worktrees and branches in it. From the main
// checkout it never bit, only because there the hook's GIT_DIR is the
// relative ".git", which resolves inside each fixture's own temp dir.
//
// WHY HERE AS WELL AS IN THE HOOK AND check.sh. Those two cover the path it
// took. `go test` can be started from inside ANY hook — a machine's own
// hooks.local, a rebase --exec, an editor's — and the fixtures are what
// write, so the binary cleans its own environment. A test that needs GIT_DIR
// sets it with t.Setenv after this has run.
//
// THE LIST is git's own (`git rev-parse --local-env-vars`, which needs no
// repository) united with a fixed copy of it, so a git that cannot run — or
// dies on the very repository it was pointed at — still leaves nothing set.

import (
	"crypto/sha256"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// gitLocalEnv is `git rev-parse --local-env-vars` as of git 2.54: the
// fallback, never the only source.
var gitLocalEnv = []string{
	"GIT_ALTERNATE_OBJECT_DIRECTORIES", "GIT_CONFIG", "GIT_CONFIG_PARAMETERS",
	"GIT_CONFIG_COUNT", "GIT_OBJECT_DIRECTORY", "GIT_DIR", "GIT_WORK_TREE",
	"GIT_IMPLICIT_WORK_TREE", "GIT_GRAFT_FILE", "GIT_INDEX_FILE",
	"GIT_NO_REPLACE_OBJECTS", "GIT_REPLACE_REF_BASE", "GIT_PREFIX",
	"GIT_SHALLOW_FILE", "GIT_COMMON_DIR",
}

// ScrubGitEnv unsets git's local environment variables in this process, and
// returns the names that were set (for a caller that wants to say so).
func ScrubGitEnv() (removed []string) {
	names := append([]string(nil), gitLocalEnv...)
	if out, err := exec.Command("git", "rev-parse", "--local-env-vars").Output(); err == nil {
		names = append(names, strings.Fields(string(out))...)
	}
	seen := map[string]bool{}
	for _, n := range names {
		if seen[n] {
			continue
		}
		seen[n] = true
		if _, set := os.LookupEnv(n); set {
			os.Unsetenv(n)
			removed = append(removed, n)
		}
	}
	DisableUserCommitGate()
	return removed
}

// wrapperPrefix names the files DisableUserCommitGate writes; one already in
// GIT_CONFIG_GLOBAL is not wrapped again.
const wrapperPrefix = "buddy-test-gitconfig-"

// hookKeys matches the hook's own keys, never hook.buddy-commit-gate.x.*.
const hookKeys = `^hook\.buddy-commit-gate\.[^.]*$`

// DisableUserCommitGate turns the user-level commit gate (D-246:
// hook.buddy-commit-gate, written by install.sh --global-commit-gate) off for
// every git this process and its children run, and nothing else. With it on,
// a fixture's `git commit` ran PATH's buddy commit-gate against the fixture's
// ledger, and a buddy one schema behind the tree refused every such commit
// (exit 2: TestCommitGateAdjudicatesTheSourceOfARename and
// TestCommittingAFileRetractsTheClaimOnIt failed; the Fable cross-check,
// measured). GIT_CONFIG_COUNT and GIT_CONFIG_PARAMETERS are git's LOCAL
// variables, which ScrubGitEnv has just cleared; GIT_CONFIG_GLOBAL is not, so
// it names a file that INCLUDES the global config git would have read
// (GIT_CONFIG_GLOBAL's, else XDG's then ~/.gitconfig, git's order: identity
// and signing survive) and then sets enabled = false. Content-addressed in
// the temp dir, so repeated runs write nothing new. A test that needs its own
// global config sets GIT_CONFIG_GLOBAL with t.Setenv. Any failure changes
// nothing; scripts/lib.sh's isolate_user_git_hooks is the shell copy.
//
// ONLY WHERE THE HOOK IS: when git's config, includes followed, holds no
// hook.buddy-commit-gate key (or git cannot say), it returns having changed
// nothing, so a machine without the flag runs its tests exactly as before
// D-246. Wrapping every machine (the first cut) changed what a test reads:
// `git config --global --get` follows no include, so it read empty, and a
// --global write landed in the wrapper (the orchestrator's ruling).
func DisableUserCommitGate() {
	cur := os.Getenv("GIT_CONFIG_GLOBAL")
	if strings.HasPrefix(filepath.Base(cur), wrapperPrefix) {
		return
	}
	// Every scope, not --global: that reads ~/.gitconfig alone when it
	// exists, while git's own commit reads XDG's file beside it (measured;
	// the Codex code pass).
	if out, err := exec.Command("git", "config", "--includes", "--get-regexp", hookKeys).Output(); err != nil || len(out) == 0 {
		return
	}
	var incs []string
	if cur != "" {
		// Absolute: an include resolves a relative path against the file
		// holding it, the wrapper in the temp dir, not this cwd.
		abs, err := filepath.Abs(cur)
		if err != nil {
			return
		}
		incs = []string{abs}
	} else if home, err := os.UserHomeDir(); err == nil {
		xdg := os.Getenv("XDG_CONFIG_HOME")
		if xdg == "" {
			xdg = filepath.Join(home, ".config")
		}
		incs = []string{filepath.Join(xdg, "git", "config"), filepath.Join(home, ".gitconfig")}
	}
	var b strings.Builder
	b.WriteString("[include]\n")
	for _, p := range incs {
		if strings.ContainsAny(p, "\n\x00") {
			return // not representable in a config value: change nothing
		}
		p = strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(p)
		fmt.Fprintf(&b, "\tpath = \"%s\"\n", p)
	}
	b.WriteString("[hook \"buddy-commit-gate\"]\n\tenabled = false\n")
	sum := sha256.Sum256([]byte(b.String()))
	dst := filepath.Join(os.TempDir(), fmt.Sprintf("%s%d-%x", wrapperPrefix, os.Getuid(), sum[:8]))
	if got, err := os.ReadFile(dst); err != nil || string(got) != b.String() {
		tmp, err := os.CreateTemp(os.TempDir(), wrapperPrefix+"tmp-")
		if err != nil {
			return
		}
		_, werr := tmp.WriteString(b.String())
		cerr := tmp.Close()
		if werr != nil || cerr != nil || os.Rename(tmp.Name(), dst) != nil {
			os.Remove(tmp.Name())
			return
		}
	}
	os.Setenv("GIT_CONFIG_GLOBAL", dst)
}
