package testguard

// DirectGit: on macOS a test binary calls git itself, not Apple's launcher
// (D-298). /usr/bin/git there is a stub that asks xcrun which developer
// directory is selected and execs that one's git. MEASURED (2026-12-22, git
// 2.54): 100 `rev-parse` took 0.96 to 1.20 s through the stub and 0.42 to
// 0.58 s without it, and internal/cli calls git about 30 times a test.
//
// A directory holding ONLY a `git` link goes first in PATH. REFUTED: Xcode's
// own usr/bin there, which also swaps python3, sample and everything else in
// it. The link is asked for its exec-path and must give the stub's answer:
// git finds its helpers and its system config from where it runs, and a link
// it did not look through would be a git with neither. Beyond speed, the stub
// also sets SDKROOT, CPATH, LIBRARY_PATH and MANPATH for its child; nothing
// here reads them.
//
// On any doubt (not darwin, `git` is not the stub, no xcrun, a link that does
// not run or answers otherwise) nothing changes. A test that puts its own git
// first in PATH still gets it: it prepends to what this leaves. A helper
// process (this binary, re-exec'd) inherits the PATH, finds the link rather
// than the stub, and makes no second directory, so one that never returns to
// TestMain leaves none (short of an xcrun that failed only for its parent).

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// DirectGit puts the real git first in PATH and returns what removes the
// directory again: TestMain calls it after m.Run and before os.Exit, which
// runs no defer. A binary killed from outside leaves its directory, one link.
func DirectGit() (cleanup func()) {
	if runtime.GOOS != "darwin" {
		return func() {}
	}
	return directGit("/usr/bin/git", "/usr/bin/xcrun")
}

func directGit(stub, xcrun string) (cleanup func()) {
	none := func() {}
	if p, err := exec.LookPath("git"); err != nil || p != stub {
		return none
	}
	real := lineOf(xcrun, "-f", "git")
	if real == "" || real == stub {
		return none
	}
	dir, err := os.MkdirTemp("", "buddy-test-git-")
	if err != nil {
		return none
	}
	remove := func() { os.RemoveAll(dir) }
	// A `:` would split the PATH entry, and the suite's shims name git
	// unquoted (Codex code pass).
	if strings.ContainsAny(dir, ": \t\n") {
		remove()
		return none
	}
	link := filepath.Join(dir, "git")
	if os.Symlink(real, link) != nil {
		remove()
		return none
	}
	if got := lineOf(link, "--exec-path"); got == "" || got != lineOf(stub, "--exec-path") {
		remove()
		return none
	}
	os.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return remove
}

// lineOf is what a command prints, its newline cut, "" when it fails. An answer
// that is no path gives a link that does not run, so none is judged here. Bounded: this runs before the test binary's own -timeout does.
func lineOf(name string, args ...string) string {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.WaitDelay = time.Second // a child of its own may hold stdout past it
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	return strings.TrimSuffix(string(out), "\n")
}
