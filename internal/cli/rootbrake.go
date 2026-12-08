package cli

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/JsizzleR/buddy-system/internal/fence"
)

// rootbrake.go — a Codex hook's brake also follows the session's own root
// (#189, D-268; amends D-267).
//
// What was wrong. The gate opens its home ledger from the payload's `cwd`,
// and on Codex 0.166.0 and later that is the SHELL CALL's workdir, a plain
// argument the model picks (D-259). D-267 measured on 0.172.0: a session
// rooted in paused R (`codex exec -C R`) that made one shell call with
// workdir O (plain, L1) or Q (governed, unpaused, L4) and wrote R/a.txt by
// absolute path was judged from O or Q, never read R, and wrote. The same
// call with workdir R was denied (L2), and so was `cd R && ...` from O
// (D-138, L3). A Claude payload carries the session's own directory, which
// only a gated Bash call moves, so a paused Claude session is braked for
// Bash wherever it writes; a Codex one only where a workdir or a literal
// `cd` reached R.
//
// The signal. The hook PROCESS ran in the session's root on all six of
// D-267's launches, whatever the workdir and whatever directory launched
// codex (L5: launched from Q with `-C O`, the hook ran in O). The codex-rs
// source agrees, read, not driven: run_pre_tool_use_hooks (rust-v0.162.1,
// 0.165.0, 0.169.0, 0.172.0) hands the hooks tool_hook_cwd(environments,
// turn), the local environment's directory or else the turn's, and
// run_command (0.165.0 to 0.172.0) starts each command handler as
// `$SHELL -lc <line>` with current_dir(cwd); 0.169.0 split the payload's
// `cwd` off as tool_cwd ("The hook process still runs in `cwd`"). A handler
// sourced from an Environment goes to that environment's executor instead.
// buddy-adapter runs its worker's gate with cmd.Dir = the launch worktree.
// So env.Cwd, cmd/buddy/main.go's os.Getwd, is the root, unless the login
// shell's profile changes directory, which moves every hook (panel lens B,
// reproduced with zsh, bash and sh profiles): recorded open in D-268.
//
// The rule. Under the EXPLICIT Codex marker only ($BUDDY_HARNESS=codex, or
// with it unset the payload's buddy_harness), read before classifyHook, the
// brake of each ledger governing the gate process's own directory applies
// too, besides the home's and never instead: no ledger there is feature-off,
// one that cannot be read denies (invariant 3), a ledgerless repository
// climbs to the first ledger above it (D-212), and every distinct governed
// ancestor's brake applies (D-226), at the physical root and, when git
// names another worktree root (core.worktree), at that root as well, as the
// home walks from it (Codex design pass, P1; code pass, P1). Brake only: claims are judged by
// path already, and the shell-patch refusal, gh stack's slot and the
// own-claim arm stay the payload directory's. The leg runs right after the
// home's DISCOVERY, before the home's brake: the early arms below it allow.
// So the home's own ledger, reached from the root (root R, workdir R/src),
// is left to the home's brake, which follows for every clear identity with
// a home and says "paused this session ... stop current work"; the leg read
// it first and said "paused edits in R ... stop current work there", the
// target's words (Fable cross-check, finding 5). Its ancestors are still
// read here.
//
// Not CODEX_THREAD_ID alone: no CODEX* variable reached a 0.172.0 hook
// (D-267), and a Claude session launched from a Codex shell inherits it. A
// Claude hook with no marker in its line, environment or payload never
// reaches this file; its own working directory was never measured.
//
// Its own cache, never the call's (Codex design pass, P1). The call's cache
// is keyed by the nearest .git entry, which a bare repository nested in a
// worktree shares (D-138's collision): seeded with the root R's unpaused
// answer, a later `cd R/cache.git && ...` read R's brake instead of the bare
// repository's pause, a base DENY turned ALLOW. And a root in another
// worktree of the home's repository opened the home ledger a second time,
// whose handle a later target then took, so the own-claim arm's pointer
// compare stopped judging (panel lens C). Nothing here is shared with the
// rest of the call: a root that differs from the payload directory pays its
// own discoveries (measured in D-268).
//
// No home-key skip (Codex design pass, P1): from root R/cache.git, a bare
// repository with its own paused ledger, a payload cwd of R shares its key,
// and skipping it passed the root's own pause. Only a root PHYSICALLY equal
// to the payload directory is skipped: the home discovery already read the
// same string's ledger and ancestors. That is every recorded command (D-267:
// each of 1,254 workdirs equal to its root, 0 below it), so a call that
// stays home costs two path resolutions; a workdir below the root pays the
// root's own discoveries (Fable cross-check, finding 6).
//
// Recorded open, in D-268: a login profile that changes directory, or a
// codex build that ran hooks somewhere else, brakes every Codex call from
// that directory's ledger (D-044's class: an over-refusal by its `pause
// all` or its unreadable ledger, never a relaxed refusal); the user
// and trusted-project hooks.json layers were read in source, not driven; a
// session rooted OUTSIDE R writing into R by absolute path (L5) is D-138's
// open class.

// codexMarked reports the explicit Codex marker: $BUDDY_HARNESS, or with it
// unset the payload's buddy_harness, as classifyHook reads them, without its
// CODEX_THREAD_ID fallback. Call it with the payload as decoded, before
// classifyHook rewrites h.Harness.
func codexMarked(h hookInput, env Env) bool {
	marker := env.getenv(EnvHarness)
	if marker == "" {
		marker = h.Harness
	}
	return marker == "codex"
}

// sessionRoot is the physical directory the gate process runs in, when it is
// a Codex session's root the payload directory does not already answer: ""
// when the hook carries no explicit Codex marker, the process directory is
// unknown, or it is physically the payload's cwd. A vanished root is its
// deepest existing directory (homeWalkStart, D-102).
func sessionRoot(h hookInput, env Env, marked bool) string {
	if !marked || env.Cwd == "" {
		return ""
	}
	root, ok := homeWalkStart(env.Cwd)
	if !ok {
		// Not placeable (a vanished directory whose ancestor walk stands
		// down, e.g. under GIT_DISCOVERY_ACROSS_FILESYSTEM): handed to
		// discovery as it is, which answers off or unavailable, never
		// skipped, the silent-allow arm invariant 3 forbids (panel lens B).
		return env.Cwd
	}
	if cwd, ok := homeWalkStart(h.Cwd); ok && cwd == root {
		return ""
	}
	return root
}

// gateRootBrake applies the brake of every ledger governing root (see the
// file header) and returns the deny text, or "" when none stops the caller.
// root is sessionRoot's, never "".
//
// Git's own worktree root for root is braked as a root of its own: a
// repository S whose core.worktree names R has git answer R as its root, and
// R's brake applies whether S holds a ledger, holds none (where the walk
// above S found nothing, Codex code pass P1), or sits under another governed
// directory whose walk replaced git's answer. root's discovery is made once
// and handed to openGateRepo, which reuses it for the same string.
//
// Only on this leg (a payload cwd physically different from the root, an
// identity that is clear): a payload cwd physically equal to such a ledgerless S
// is the home's, whose D-212 walk climbs from S and never reads git's
// answer, and with an ambiguous identity the root joins governedAny, which
// does not either; both judge S as base judged it as any cwd, Claude's
// included (Fable cross-check, finding 2: narrowed here and recorded open
// in D-268, not widened into the home's walk, which Claude shares).
//
// homeCD is the home ledger's common directory, nil with no home: a ledger
// that is the home's is braked by the home (see the file header).
func gateRootBrake(h hookInput, env Env, root string, homeCD os.FileInfo) string {
	repos := &gateCache{m: make(map[string]gateRepo)}
	defer repos.closeAll()
	rc, err := gateResolve(root)
	repos.cwd = &discoveredDir{dir: root, rc: rc, err: err}
	reason, walkedTop := rootBrakeAt(h, env, root, root, homeCD, repos)
	if reason != "" {
		return reason
	}
	var tops []string
	if err == nil && rc.top != "" {
		tops = append(tops, rc.top)
	}
	if walkedTop != "" {
		tops = append(tops, walkedTop)
	}
	for _, top := range tops {
		if top = canon(top); top == root {
			continue
		}
		// Each worktree root in a cache of its own: a ledgerless S whose
		// core.worktree names S/cache.git, a bare repository with its own
		// pause, shares S's nearest-.git key, and the root's cached "off"
		// answered for it (Codex re-verify, round 1, P1).
		own := &gateCache{m: make(map[string]gateRepo)}
		reason, _ := rootBrakeAt(h, env, root, top, homeCD, own)
		own.closeAll()
		if reason != "" {
			return reason
		}
	}
	return ""
}

// rootBrakeAt is gateRootBrake for one directory dir, root itself or git's
// worktree root for it: the brake of the ledger governing dir (D-212's walk
// included) unless it is the home's, then of every distinct governed
// ancestor (D-226). It also returns the governing ledger's worktree root.
func rootBrakeAt(h hookInput, env Env, root, dir string, homeCD os.FileInfo, repos *gateCache) (string, string) {
	d, key := repoKeyForDir(dir)
	repo := openGateRepo(h, env, d, key, repos)
	switch {
	case repo.off():
		return "", ""
	case repo.err != nil:
		where := fence.Line(root, 512)
		if dir != root {
			// git's worktree root for the session's root, never named as the
			// root itself (Fable cross-check, finding 5).
			where += ", through its worktree root " + fence.Line(dir, 512) + ","
		}
		return fmt.Sprintf("buddy: this Codex session's root %s is in a repo whose ledger is unavailable (%s); refusing %s. The gate fails closed while a ledger it cannot read may govern this session. Fix what the error names, or ask the operator; never delete a ledger.",
			where, fence.Line(repo.err.Error(), 512), fencedTool(h)), ""
	case repo.paused != "" && !isHomeLedger(repo, homeCD):
		return repo.paused, ""
	}
	anc, _ := gateAncestors(h, env, d, repo, false, repos)
	for _, a := range anc {
		if reason := ancestorBrake(h, a); reason != "" {
			return reason, ""
		}
	}
	return "", repo.rc.top
}

// isHomeLedger reports whether repo's ledger is the home's, by its common
// directory's identity, as openGateRepo shares handles.
func isHomeLedger(repo gateRepo, homeCD os.FileInfo) bool {
	if homeCD == nil || repo.rc.ledger == "" {
		return false
	}
	cd, err := os.Stat(filepath.Dir(repo.rc.ledger))
	return err == nil && os.SameFile(cd, homeCD)
}
