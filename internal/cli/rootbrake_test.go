package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// #189, D-268 (rootbrake.go): a Codex session's root brakes it too. D-267
// measured on Codex 0.172.0 that a session rooted in paused R whose shell
// call names workdir O (plain, L1) or Q (governed, unpaused, L4) and writes
// R/a.txt by absolute path was judged from the workdir alone and wrote; the
// hook PROCESS ran in R every time. In these tests the gate process's
// directory is f.run's cwd (Env.Cwd) and the call's workdir is the payload's
// cwd, so every row names both.

// rootFixture is f.repo (R) with `pause all` noted "root frozen", a plain
// directory O, and a second governed, unpaused repository Q.
func rootFixture(t *testing.T) (f *fixture, o, q string) {
	t.Helper()
	f = newFixture(t)
	f.initAndHello(t)
	o = t.TempDir()
	q = filepath.Join(t.TempDir(), "Q")
	nestGit(t, q, "init", "-q")
	initLedger(t, f, q)
	pauseAll(t, f, f.repo, "root frozen")
	return f, o, q
}

func pauseAll(t *testing.T, f *fixture, dir, note string) {
	t.Helper()
	if _, errw, code := f.run(t, dir, "", "pause", "all", "--note", note); code != 0 {
		t.Fatal(errw)
	}
}

func codexToolJSON(session, cwd, tool string, input map[string]any) string {
	b, _ := json.Marshal(map[string]any{
		"session_id": session, "cwd": cwd, "tool_name": tool, "buddy_harness": "codex",
		"tool_input": input,
	})
	return string(b)
}

// The measured rows. Positive control L2 (workdir R) and L3 (`cd R` from O)
// denied at base; L1 and L4 passed at base and deny now, with R's own text
// ("paused edits in"), which the home's deny never carries.
func TestCodexRootBrakesAWorkdirOutsideTheRoot(t *testing.T) {
	boundedParallel(t)
	f, o, q := rootFixture(t)
	r := f.repo
	write := "printf x > " + filepath.Join(r, "a.txt")
	wantGate(t, f, r, codexBashHookJSON("sess-b", r, write), true, "root frozen")                           // L2
	wantGate(t, f, r, codexBashHookJSON("sess-b", o, "cd "+r+" && printf x > a3.txt"), true, "root frozen") // L3
	wantGate(t, f, r, codexBashHookJSON("sess-b", o, write), true, "paused edits in")                       // L1
	wantGate(t, f, r, codexBashHookJSON("sess-b", q, write), true, "paused edits in")                       // L4
	// A workdir below the root: R's ledger is the home's, braked by the home
	// in its own words, never the root leg's target text (Fable cross-check,
	// finding 5: "paused edits in R ... stop current work there").
	src := filepath.Join(r, "src")
	if err := os.MkdirAll(src, 0o755); err != nil {
		t.Fatal(err)
	}
	wantGate(t, f, r, codexBashHookJSON("sess-b", src, write), true, "paused this session")
	// A call that writes nowhere near R is braked too: the brake stops the
	// session, not a path (the home's rule, "stop current work").
	wantGate(t, f, r, codexBashHookJSON("sess-b", o, "touch "+filepath.Join(o, "x")), true, "root frozen")
	// The apply_patch tool and a file tool, workdir outside R.
	add := codexToolJSON("sess-b", o, "apply_patch", map[string]any{"command": patchText("*** Add File: " + filepath.Join(o, "n.txt") + "\n+y\n")})
	wantGate(t, f, r, add, true, "paused edits in")
	wantGate(t, f, r, codexToolJSON("sess-b", o, "Write", map[string]any{"file_path": filepath.Join(o, "w.txt")}), true, "paused edits in")
	// The early arm (no home ledger, a shell-routed patch) allowed before
	// the brake was read: a patch touching only O.
	routed := "apply_patch <<'EOF'\n" + patchText("*** Add File: "+filepath.Join(o, "p.txt")+"\n+y\n") + "EOF"
	wantGate(t, f, r, codexBashHookJSON("sess-b", o, routed), true, "paused edits in")
	// Read-only tools still pass (paired with the Bash deny above).
	wantGate(t, f, r, codexToolJSON("sess-b", o, "Read", map[string]any{"file_path": filepath.Join(r, "README")}), false, "")
	// The root spelled through a symlink to the main checkout, from O.
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(r, link); err != nil {
		t.Fatal(err)
	}
	wantGate(t, f, link, codexBashHookJSON("sess-b", o, write), true, "paused edits in")
}

// The marker is the EXPLICIT one, from either source; nothing else turns the
// leg on. Claude's rows (no marker, Bash and a file tool, the same gate cwd
// and payload) are base's verdicts: allowed.
func TestCodexRootLegNeedsTheExplicitMarker(t *testing.T) {
	boundedParallel(t)
	f, o, _ := rootFixture(t)
	r := f.repo
	write := "printf x > " + filepath.Join(r, "a.txt")
	wantGate(t, f, r, bashHookJSON("sess-b", o, write), false, "")
	wantGate(t, f, r, hookJSON("sess-b", o, "Write", filepath.Join(o, "w.txt")), false, "")
	wantGate(t, f, r, hookJSON("sess-b", o, "Edit", filepath.Join(o, "w.txt")), false, "")
	// The env marker alone.
	g := newFixture(t)
	g.initAndHello(t)
	pauseAll(t, g, g.repo, "root frozen")
	g.env[EnvHarness] = "codex"
	wantGate(t, g, g.repo, bashHookJSON("sess-b", o, write), true, "paused edits in")
	// BUDDY_HARNESS=claude: no leg.
	g.env[EnvHarness] = "claude"
	wantGate(t, g, g.repo, bashHookJSON("sess-b", o, write), false, "")
	// CODEX_THREAD_ID alone classifies the hook as Codex (identity clear) but
	// is not the explicit marker: no leg.
	delete(g.env, EnvHarness)
	g.env[EnvCodexThread] = "sess-b"
	wantGate(t, g, g.repo, bashHookJSON("sess-b", o, write), false, "")
	delete(g.env, EnvCodexThread)
	// A payload marked claude (an adapter's Claude worker): no leg.
	delete(g.env, EnvHarness)
	claudeMarked, _ := json.Marshal(map[string]any{"session_id": "sess-b", "cwd": o, "tool_name": "Bash", "buddy_harness": "claude", "tool_input": map[string]any{"command": write}})
	wantGate(t, g, g.repo, string(claudeMarked), false, "")
	// F-04's input: a Claude session that inherited a Codex parent's
	// CODEX_THREAD_ID has an ambiguous identity, refused only where a home or
	// target ledger governs: the root, never marked, does not count (base
	// allowed; a leg keyed on anything but the explicit marker denies every
	// Write from a governed process directory). Control: from cwd R it denies.
	g.env[EnvClaudeSession] = "s1"
	g.env[EnvCodexThread] = "t9"
	wantGate(t, g, g.repo, hookJSON("s1", o, "Write", filepath.Join(o, "x")), false, "")
	wantGate(t, g, g.repo, hookJSON("s1", g.repo, "Write", filepath.Join(o, "x")), true, "ambiguous")
	delete(g.env, EnvClaudeSession)
	delete(g.env, EnvCodexThread)
	// $BUDDY_HARNESS=codex beside a payload marked claude disagree: an
	// ambiguous identity, refused only where a ledger governs, and the root's
	// ledger now counts. Control: the same from a plain root passes.
	g.env[EnvHarness] = "codex"
	b, _ := json.Marshal(map[string]any{"session_id": "sess-b", "cwd": o, "tool_name": "Bash", "buddy_harness": "claude", "tool_input": map[string]any{"command": write}})
	wantGate(t, g, g.repo, string(b), true, "ambiguous")
	wantGate(t, g, t.TempDir(), string(b), false, "")
}

// Unpaused, nothing changes; a pause by the label R's ledger knows the
// session by stops that session only.
func TestCodexRootBrakeIsTheBrakeOnly(t *testing.T) {
	boundedParallel(t)
	f := newFixture(t)
	f.initAndHello(t)
	r, o := f.repo, t.TempDir()
	write := "printf x > " + filepath.Join(r, "a.txt")
	wantGate(t, f, r, codexBashHookJSON("sess-b", o, write), false, "")
	if _, errw, code := f.run(t, r, "", "pause", "bravo", "--note", "bravo only"); code != 0 {
		t.Fatal(errw)
	}
	wantGate(t, f, r, codexBashHookJSON("sess-b", o, write), true, "bravo only")
	wantGate(t, f, r, codexBashHookJSON("sess-a", o, write), false, "")
	// Additive: the payload directory's own pause still refuses whatever the
	// root says (root O plain, workdir R paused for bravo).
	wantGate(t, f, o, codexBashHookJSON("sess-b", r, "true"), true, "bravo only")
}

// Invariant 3 at the root: no ledger is feature-off, an unreadable one
// denies; a repository git refuses with no ledger is feature-off (D-044).
func TestCodexRootLedgerStates(t *testing.T) {
	boundedParallel(t)
	f := newFixture(t)
	f.initAndHello(t)
	o := t.TempDir()
	cmd := "touch " + filepath.Join(o, "x")
	plain := t.TempDir()
	wantGate(t, f, plain, codexBashHookJSON("sess-b", o, cmd), false, "")
	never := filepath.Join(t.TempDir(), "never")
	nestGit(t, never, "init", "-q")
	wantGate(t, f, never, codexBashHookJSON("sess-b", o, cmd), false, "")
	// Unreadable: a dangling ledger link. Armed: from inside it denies at base.
	u := filepath.Join(t.TempDir(), "U")
	nestGit(t, u, "init", "-q")
	if err := os.Symlink(filepath.Join(o, "nowhere", "buddy.db"), filepath.Join(u, ".git", "buddy.db")); err != nil {
		t.Fatal(err)
	}
	wantGate(t, f, u, codexBashHookJSON("sess-b", u, cmd), true, "unavailable")
	wantGate(t, f, u, codexBashHookJSON("sess-b", o, cmd), true, "root")
	wantGate(t, f, u, bashHookJSON("sess-b", o, cmd), false, "") // Claude
	// Reached through git's worktree root: a ledgerless S5 whose core.worktree
	// is U names both, the root first (Fable cross-check, finding 5).
	s5 := filepath.Join(t.TempDir(), "S5")
	nestGit(t, s5, "init", "-q")
	nestGit(t, s5, "config", "core.worktree", u)
	wantGate(t, f, s5, codexBashHookJSON("sess-b", o, cmd), true, "root "+canon(s5)+", through its worktree root "+canon(u)+",")
	// A repository git refuses (format 99): with no ledger, off; with one, deny.
	refused := filepath.Join(t.TempDir(), "refused")
	nestGit(t, refused, "init", "-q")
	nestGit(t, refused, "config", "core.repositoryformatversion", "99")
	wantGate(t, f, refused, codexBashHookJSON("sess-b", o, cmd), false, "")
	gov := filepath.Join(t.TempDir(), "gov")
	nestGit(t, gov, "init", "-q")
	initLedger(t, f, gov)
	nestGit(t, gov, "config", "core.repositoryformatversion", "99")
	wantGate(t, f, gov, codexBashHookJSON("sess-b", o, cmd), true, "unavailable")
}

// A root below R climbs as any cwd does: a plain subdirectory, a ledgerless
// nested repository (D-212), a ledger-bearing one under R (D-226), a vanished
// directory (its deepest existing one, D-102), and a repository whose
// core.worktree names R (the home's second walk; Codex design pass, P1).
func TestCodexRootClimbsToTheGoverningLedger(t *testing.T) {
	boundedParallel(t)
	f, o, _ := rootFixture(t)
	r := f.repo
	cmd := "touch " + filepath.Join(o, "x")
	sub := filepath.Join(r, "src")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	wantGate(t, f, sub, codexBashHookJSON("sess-b", o, cmd), true, "root frozen")
	lib := filepath.Join(r, "vendor/lib")
	nestGit(t, lib, "init", "-q")
	wantGate(t, f, lib, codexBashHookJSON("sess-b", o, cmd), true, "root frozen")
	gov := filepath.Join(r, "vendor/gov")
	nestGit(t, gov, "init", "-q")
	initLedger(t, f, gov)
	wantGate(t, f, gov, codexBashHookJSON("sess-b", o, cmd), true, "root frozen")
	// The same root spelled through a link outside R: walked physically, as
	// the home is (a lexical walk from the link climbs past nothing of R's).
	govLink := filepath.Join(t.TempDir(), "gov-link")
	if err := os.Symlink(gov, govLink); err != nil {
		t.Fatal(err)
	}
	wantGate(t, f, govLink, codexBashHookJSON("sess-b", o, cmd), true, "root frozen")
	gone := filepath.Join(r, "gone")
	if err := os.MkdirAll(gone, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(gone); err != nil {
		t.Fatal(err)
	}
	wantGate(t, f, gone, codexBashHookJSON("sess-b", o, cmd), true, "root frozen")
	s := filepath.Join(t.TempDir(), "S")
	nestGit(t, s, "init", "-q")
	initLedger(t, f, s)
	nestGit(t, s, "config", "core.worktree", r)
	wantGate(t, f, s, codexBashHookJSON("sess-b", o, cmd), true, "root frozen")
	// The same with no ledger at S, alone and under a governed, unpaused
	// directory whose walk replaces git's answer (Codex code pass, P1).
	s2 := filepath.Join(t.TempDir(), "S2")
	nestGit(t, s2, "init", "-q")
	nestGit(t, s2, "config", "core.worktree", r)
	wantGate(t, f, s2, codexBashHookJSON("sess-b", o, cmd), true, "root frozen")
	p := filepath.Join(t.TempDir(), "P")
	nestGit(t, p, "init", "-q")
	initLedger(t, f, p)
	s3 := filepath.Join(p, "S3")
	nestGit(t, s3, "init", "-q")
	nestGit(t, s3, "config", "core.worktree", r)
	wantGate(t, f, s3, codexBashHookJSON("sess-b", o, cmd), true, "root frozen")
	// The walked ledger's own worktree root: L ledgerless in governed,
	// unpaused GG, whose core.worktree is R (Fable cross-check, finding 4:
	// killed M19, the walked top dropped).
	gg := filepath.Join(t.TempDir(), "GG")
	nestGit(t, gg, "init", "-q")
	initLedger(t, f, gg)
	nestGit(t, gg, "config", "core.worktree", r)
	gl := filepath.Join(gg, "L")
	nestGit(t, gl, "init", "-q")
	wantGate(t, f, gl, codexBashHookJSON("sess-b", o, cmd), true, "root frozen")
	// A link outside R to a bare repository nested in R: placed physically,
	// it climbs to R; the link's own spelling climbs past nothing (Fable
	// cross-check, finding 4: killed M12, the raw process directory).
	bare := filepath.Join(r, "b.git")
	nestGit(t, bare, "init", "-q", "--bare")
	bareLink := filepath.Join(t.TempDir(), "bare-link")
	if err := os.Symlink(bare, bareLink); err != nil {
		t.Fatal(err)
	}
	wantGate(t, f, bareLink, codexBashHookJSON("sess-b", o, cmd), true, "root frozen")
	// Control: the same roots with R unpaused pass.
	if _, errw, code := f.run(t, r, "", "resume", "all"); code != 0 {
		t.Fatal(errw)
	}
	for _, root := range []string{sub, lib, gov, govLink, gone, s, s2, s3, gl, bareLink} {
		wantGate(t, f, root, codexBashHookJSON("sess-b", o, cmd), false, "")
	}
}

// The root's discoveries never answer for the rest of the call (Codex design
// pass, P1): R's key is shared by a bare repository nested in it, so a root
// R seeded into the call's cache read R's unpaused brake for `cd
// R/cache.git`, which base denies; and a root R/cache.git beside a workdir R
// shares the home's key, which a home-key skip passed.
func TestCodexRootNeverAnswersForANestedBareRepo(t *testing.T) {
	boundedParallel(t)
	f := newFixture(t)
	f.initAndHello(t)
	r, o := f.repo, t.TempDir()
	cache := filepath.Join(r, "cache.git")
	nestGit(t, cache, "init", "-q", "--bare")
	initLedger(t, f, cache)
	pauseAll(t, f, cache, "cache frozen")
	wantGate(t, f, r, codexBashHookJSON("sess-b", o, "cd "+cache+" && printf x > a"), true, "cache frozen")
	wantGate(t, f, cache, codexBashHookJSON("sess-b", r, "printf x > "+filepath.Join(cache, "a")), true, "cache frozen")
	// Control: the root R itself is unpaused.
	wantGate(t, f, r, codexBashHookJSON("sess-b", o, "true"), false, "")
	// A root with no worktree names its ledger's directory, not "in  ".
	wantGate(t, f, cache, codexBashHookJSON("sess-b", o, "true"), true, "paused edits in "+canon(cache))
	// Panel lens A: a ledgerless bare root must not answer for R's gh stack
	// slot (base denies: the slot is unheld), and a governed bare root must
	// not make a free file in R unplaceable (base allows).
	mirror := filepath.Join(r, "mirror.git")
	nestGit(t, mirror, "init", "-q", "--bare")
	wantGate(t, f, mirror, codexBashHookJSON("sess-b", o, "cd "+r+" && gh stack rebase"), true, "gh-stack")
	if _, errw, code := f.run(t, cache, "", "resume", "all"); code != 0 {
		t.Fatal(errw)
	}
	wantGate(t, f, cache, codexToolJSON("sess-b", o, "Edit", map[string]any{"file_path": filepath.Join(r, "free.txt")}), false, "")
}

// Panel lens A: with an ambiguous identity the root's jurisdiction is judged
// in a cache of its own. N is ledgerless, N/c.git a bare repository with a
// ledger; from root N/c.git, `cd N` cached N's "no ledger" under the key the
// root shares, and the root passed unread. Control: the same from a plain root.
func TestCodexAmbiguousRootIsJudgedApart(t *testing.T) {
	boundedParallel(t)
	f := newFixture(t)
	n := filepath.Join(t.TempDir(), "N")
	nestGit(t, n, "init", "-q")
	c := filepath.Join(n, "c.git")
	nestGit(t, c, "init", "-q", "--bare")
	initLedger(t, f, c)
	o := t.TempDir()
	f.env[EnvSession] = "zz"
	in := codexBashHookJSON("sess-b", o, "cd "+n+" && touch x")
	wantGate(t, f, c, in, true, "ambiguous")
	wantGate(t, f, t.TempDir(), in, false, "")
}

// The own-claim arm judges with the home's own handle; a root in another
// worktree of the same repository must not hand a later target a second one
// (panel lens C: base denied, a shared-cache leg allowed).
func TestCodexRootLeavesTheOwnClaimArmAlone(t *testing.T) {
	boundedParallel(t)
	f := newFixture(t)
	f.initAndHello(t)
	f.env["BUDDY_OWN_CLAIM"] = "deny"
	mustClaim(t, f, f.repo, "held", "sess-a", "src")
	x := filepath.Join(f.repo, "x.go")
	in := codexToolJSON("sess-z", f.wtB, "Write", map[string]any{"file_path": x})
	wantGate(t, f, f.wtB, in, true, "no claim")  // base: root == workdir
	wantGate(t, f, f.repo, in, true, "no claim") // root the main checkout
	in = codexToolJSON("sess-z", f.repo, "Write", map[string]any{"file_path": filepath.Join(f.wtB, "x.go")})
	wantGate(t, f, f.wtB, in, true, "no claim")
}

// A root the walk cannot place (a vanished directory under git's discovery
// knob, where the D-102 fallback stands down) is handed to discovery, which
// cannot tell and denies, as the same directory as a payload cwd does; never
// skipped (panel lens B). Control: without the knob the vanished lane is
// placed in its unpaused checkout and passes. Not parallel: t.Setenv.
func TestCodexRootThatCannotBePlacedIsNotSkipped(t *testing.T) {
	f := newFixture(t)
	lane := deadLane(t, f)
	o := t.TempDir()
	in := codexBashHookJSON("sess-l", o, "true")
	wantGate(t, f, lane, in, false, "")
	t.Run("under the discovery knob", func(t *testing.T) {
		t.Setenv("GIT_DISCOVERY_ACROSS_FILESYSTEM", "1")
		wantGate(t, f, lane, in, true, "root")
	})
}

// The home's own ledger is left to the home's brake, its ancestors are not:
// root R, the main checkout of a repository nested in braked G, and workdir
// W, R's linked worktree outside G, share one ledger, and the home walks
// only from W. Skipping the ancestors with the ledger passed G's pause
// (mutant M22). Control: G resumed passes.
func TestCodexRootSharingTheHomeLedgerStillReadsItsAncestors(t *testing.T) {
	boundedParallel(t)
	f := newFixture(t)
	g := filepath.Join(t.TempDir(), "G")
	nestGit(t, g, "init", "-q")
	initLedger(t, f, g)
	pauseAll(t, f, g, "outer frozen")
	r := filepath.Join(g, "R")
	nestGit(t, r, "init", "-q")
	nestGit(t, r, "commit", "-q", "--allow-empty", "-m", "init")
	initLedger(t, f, r)
	w := filepath.Join(t.TempDir(), "W")
	nestGit(t, r, "worktree", "add", "-q", w)
	o := t.TempDir()
	in := codexBashHookJSON("sess-b", w, "touch "+filepath.Join(o, "x"))
	wantGate(t, f, r, in, true, "outer frozen")
	wantGate(t, f, w, in, false, "") // the home alone, as base
	if _, errw, code := f.run(t, g, "", "resume", "all"); code != 0 {
		t.Fatal(errw)
	}
	wantGate(t, f, r, in, false, "")
}

// git's worktree root is braked in a cache of its own (Codex re-verify,
// round 1, P1): a ledgerless S whose core.worktree names S/cache.git, a bare
// repository with its own ledger, shares S's nearest-.git key, so S's cached
// "off" answered for it. Paused, unreadable, and the resumed control.
func TestCodexRootWorktreeRootIsJudgedApart(t *testing.T) {
	boundedParallel(t)
	f := newFixture(t)
	o := t.TempDir()
	cmd := codexBashHookJSON("sess-b", o, "touch "+filepath.Join(o, "x"))
	s := filepath.Join(t.TempDir(), "S")
	nestGit(t, s, "init", "-q")
	cache := filepath.Join(s, "cache.git")
	nestGit(t, cache, "init", "-q", "--bare")
	initLedger(t, f, cache)
	nestGit(t, s, "config", "core.worktree", cache)
	pauseAll(t, f, cache, "cache frozen")
	wantGate(t, f, s, cmd, true, "cache frozen")
	if _, errw, code := f.run(t, cache, "", "resume", "all"); code != 0 {
		t.Fatal(errw)
	}
	wantGate(t, f, s, cmd, false, "")
	u := filepath.Join(t.TempDir(), "SU")
	nestGit(t, u, "init", "-q")
	ub := filepath.Join(u, "u.git")
	nestGit(t, ub, "init", "-q", "--bare")
	if err := os.Symlink(filepath.Join(o, "nowhere", "buddy.db"), filepath.Join(ub, "buddy.db")); err != nil {
		t.Fatal(err)
	}
	nestGit(t, u, "config", "core.worktree", ub)
	wantGate(t, f, u, cmd, true, "unavailable")
}
