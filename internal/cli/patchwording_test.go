package cli

import (
	"strings"
	"testing"
)

// TestShellPatchDenyAssertsNothingAboutThePayload pins the words a Codex
// model reads when its shell-routed patch is refused. They used to say "the
// hook payload omits the command's working directory", which D-259 measured
// false on Codex 0.172.0 (the payload's cwd is the shell call's workdir). The
// operator kept the refusal on what holds on every build: a path judged in the
// wrong directory is a wrong verdict, and the apply_patch tool's paths are what
// the gate checks (the D-259 ruling, item 3). So the deny names the reason it
// still has and says nothing about the payload either way.
//
// Both Codex arms are driven through the gate: a literal apply_patch (found)
// and text the gate cannot rule out (uncertain). Each carries its own positive
// control: the arm's own words ("invokes", "cannot rule out") prove the refusal
// came from shellPatchReason and not some other deny that would trivially lack
// the old claim.
func TestShellPatchDenyAssertsNothingAboutThePayload(t *testing.T) {
	f := newFixture(t)
	f.initAndHello(t)
	patch := patchText("*** Add File: free.go\n+x\n")
	for _, tc := range []struct {
		name, cmd, arm string
	}{
		{"found", "apply_patch <<'EOF'\n" + patch + "EOF\n", "invokes, or cannot safely rule out"},
		{"uncertain", `eval "$x"`, "cannot rule out apply_patch through the shell"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out, errw, code := f.run(t, f.repo, codexBashHookJSON("sess-b", f.repo, tc.cmd), "gate")
			if code != 0 || errw != "" {
				t.Fatalf("gate must answer on stdout with exit 0: code=%d stderr=%q", code, errw)
			}
			reason, denied := decodeDeny(t, out)
			if !denied {
				t.Fatalf("want a deny, got %q", out)
			}
			for _, want := range []string{tc.arm, "wrong verdict", "apply_patch tool"} {
				if !strings.Contains(reason, want) {
					t.Errorf("deny lacks %q: %q", want, reason)
				}
			}
			for _, old := range []string{"payload", "working directory", "cannot place"} {
				if strings.Contains(reason, old) {
					t.Errorf("deny asserts the old payload claim (%q): %q", old, reason)
				}
			}
		})
	}
}
