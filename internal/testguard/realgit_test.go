package testguard

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// The stub, xcrun and the real git are scripts, so every way to doubt is
// planted on any platform. A row that changes nothing must also leave nothing.
func TestDirectGitOnlyWhereTheStubIs(t *testing.T) {
	const real = "#!/bin/sh\necho /exec/core\n"
	for _, tc := range []struct {
		name              string
		stub, xcrun, real string // scripts; "" writes none. REAL and STUB name the paths.
		tmp               string // TMPDIR's last element, when it matters
		otherGit          bool   // another git stands before the stub in PATH
		want              bool
	}{
		{name: "the stub", stub: real, xcrun: "echo REAL", real: real, want: true},
		{name: "git is not the stub", stub: real, xcrun: "echo REAL", real: real, otherGit: true},
		{name: "no xcrun", stub: real, real: real},
		{name: "xcrun fails", stub: real, xcrun: "echo REAL; exit 1", real: real},
		{name: "xcrun says two lines", stub: real, xcrun: "echo REAL; echo REAL", real: real},
		{name: "xcrun names the stub", stub: real, xcrun: "echo STUB", real: real},
		{name: "xcrun names a relative path", stub: real, xcrun: "echo git", real: real},
		{name: "the real git is not there", stub: real, xcrun: "echo REAL"},
		{name: "the link does not run", stub: real, xcrun: "echo REAL", real: "#!/bin/sh\necho /exec/core\nexit 1\n"},
		{name: "the link has another exec-path", stub: real, xcrun: "echo REAL", real: "#!/bin/sh\necho /elsewhere\n"},
		{name: "TMPDIR would split PATH", stub: real, xcrun: "echo REAL", real: real, tmp: "a:b"},
		{name: "TMPDIR holds a space", stub: real, xcrun: "echo REAL", real: real, tmp: "a b"},
		{name: "a child holds the answer open", stub: real, xcrun: "echo REAL", real: "#!/bin/sh\nsleep 20 &\necho /exec/core\n"},
		{name: "neither says an exec-path", stub: "#!/bin/sh\n", xcrun: "echo REAL", real: "#!/bin/sh\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d, tmp := t.TempDir(), filepath.Join(t.TempDir(), tc.tmp)
			if err := os.MkdirAll(tmp, 0o755); err != nil {
				t.Fatal(err)
			}
			t.Setenv("TMPDIR", tmp)
			paths := strings.NewReplacer("REAL", filepath.Join(d, "real", "git"), "STUB", filepath.Join(d, "stub", "git"))
			write := func(p, s string) string {
				p = filepath.Join(d, p)
				if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
					t.Fatal(err)
				}
				if s != "" {
					if err := os.WriteFile(p, []byte(s), 0o755); err != nil {
						t.Fatal(err)
					}
				}
				return p
			}
			stub := write("stub/git", tc.stub)
			real := write("real/git", tc.real)
			xcrun := write("xcrun", "")
			if tc.xcrun != "" {
				write("xcrun", "#!/bin/sh\n[ \"$*\" = '-f git' ] || exit 2\n"+paths.Replace(tc.xcrun)+"\n")
			}
			path := filepath.Dir(stub) + ":/usr/bin:/bin"
			if tc.otherGit {
				path = filepath.Dir(write("other/git", real)) + ":" + path
			}
			t.Setenv("PATH", path)

			cleanup := directGit(stub, xcrun)
			left, _ := os.ReadDir(tmp)
			if !tc.want {
				if got := os.Getenv("PATH"); got != path || len(left) != 0 {
					t.Fatalf("PATH %q (was %q), left behind: %v", got, path, left)
				}
				return
			}
			dir, rest, _ := strings.Cut(os.Getenv("PATH"), ":")
			if rest != path || filepath.Dir(dir) != tmp {
				t.Fatalf("PATH is %q, want one new directory before %q", os.Getenv("PATH"), path)
			}
			if in, _ := os.ReadDir(dir); len(in) != 1 || in[0].Name() != "git" {
				t.Fatalf("the directory holds %v, want git alone", in)
			}
			if to, err := os.Readlink(filepath.Join(dir, "git")); err != nil || to != real {
				t.Fatalf("git links to %q, %v; want %q", to, err, real)
			}
			// A helper process of this binary inherits that PATH.
			directGit(stub, xcrun)()
			if left, _ := os.ReadDir(tmp); len(left) != 1 {
				t.Fatalf("a second call made another directory: %v", left)
			}
			cleanup()
			if left, _ := os.ReadDir(tmp); len(left) != 0 {
				t.Fatalf("left behind after the cleanup: %v", left)
			}
		})
	}
}

// On this machine, after TestMain: the git the tests call reads the same
// system configuration and helpers as the launcher does.
func TestDirectGitIsTheSameGit(t *testing.T) {
	git, err := exec.LookPath("git")
	if git == "/usr/bin/git" && runtime.GOOS == "darwin" && lineOf("/usr/bin/xcrun", "-f", "git") != "" && !strings.ContainsAny(os.TempDir(), ": \t\n") {
		t.Fatal("TestMain's DirectGit left Apple's launcher in place, and xcrun names a git")
	}
	if err != nil || !strings.HasPrefix(filepath.Base(filepath.Dir(git)), "buddy-test-git-") {
		t.Skipf("git here is %q, no link of DirectGit's (%v)", git, err)
	}
	for _, args := range [][]string{{"--version"}, {"--exec-path"}, {"config", "--list", "--show-origin", "--show-scope"}} {
		run := func(name string) string {
			cmd := exec.Command(name, args...)
			cmd.Dir = t.TempDir()
			out, err := cmd.Output()
			if err != nil {
				t.Fatalf("%s %v: %v", name, args, err)
			}
			return string(out)
		}
		// Never printed: a git configuration can hold a credential.
		if run(git) != run("/usr/bin/git") {
			t.Errorf("git %v answers otherwise through the link than through /usr/bin/git", args)
		}
	}
}
