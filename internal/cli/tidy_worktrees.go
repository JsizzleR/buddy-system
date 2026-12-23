package cli

// buddy tidy --worktrees: a finished lane's worktree (D-300).
//
// `git worktree remove`, never forced, from this repository's own list, and the
// branch is never deleted, so a commit on a branch cannot be lost here. What can
// be lost is what no branch holds, and each check below is one such thing:
// commits only the worktree's own reflog names (a detached tip somebody moved
// off), an edit git was told not to look at, files git ignores, a second
// worktree or repository under an ignored directory (Claude Code puts its
// subagents' there), untracked files a user's own configuration hides from the
// check git itself makes.

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/JsizzleR/buddy-system/internal/fence"
	"github.com/JsizzleR/buddy-system/internal/store"
)

// tidyTree is one linked worktree as git lists it.
type tidyWorktree struct {
	Path, Head, Branch string
	Locked             bool
	GitDir             string // its own directory under .git/worktrees
	Bytes              int64
	Ignored            []string
	Digest             string
	Sessions           []string // the ids of the sessions that worked in it
	Keep               string
}

// tidyListed is what the last listing showed of a worktree's ignored files.
type tidyListed struct {
	Digest string `json:"digest"`
	At     int64  `json:"at"`
}

const tidyListedFor = 24 * time.Hour

// tidyInProgress are the files and directories of a worktree's git directory
// that say an operation is half done.
var tidyInProgress = []string{"MERGE_HEAD", "MERGE_AUTOSTASH", "CHERRY_PICK_HEAD", "REVERT_HEAD", "BISECT_LOG",
	"rebase-merge", "rebase-apply", "sequencer", "index.lock"}

// worktrees lists this repository's worktrees and judges them, or judges only the
// one at the path only.
func (w *tidyWorld) worktrees(common, only string) ([]tidyWorktree, error) {
	out, err := tidyGit("", "--git-dir="+common, "worktree", "list", "--porcelain", "-z")
	if err != nil {
		return nil, fmt.Errorf("git worktree list: %w", err)
	}
	var all []tidyWorktree
	for i, block := range strings.Split(strings.TrimSuffix(out, "\x00\x00"), "\x00\x00") {
		var t tidyWorktree
		bare := false
		for _, ln := range strings.Split(block, "\x00") {
			k, v, _ := strings.Cut(ln, " ")
			switch k {
			case "worktree":
				t.Path = v
			case "HEAD":
				t.Head = v
			case "branch":
				t.Branch = v
			case "locked":
				t.Locked = true
			case "bare":
				bare = true
			}
		}
		if i == 0 || bare || t.Path == "" {
			continue // the first is the main checkout
		}
		all = append(all, t)
	}
	main, err := tidyMainRef(common)
	if err != nil {
		return nil, err
	}
	for i := range all {
		t := &all[i]
		if only != "" && t.Path != only {
			t.Keep = "it was not asked about"
			continue
		}
		t.Keep = w.worktreeKept(t, all, common, main)
		if in, err := tidyStat(t.Path); err == nil && in.Dir && only == "" {
			if tr, err := tidyWalk(t.Path, in); err == nil {
				t.Bytes = tr.bytes
			}
		}
	}
	return all, nil
}

// tidyMainRef is the branch work lands on: main, else master. Not the branch the
// main checkout happens to have out.
func tidyMainRef(common string) (string, error) {
	for _, r := range []string{"refs/heads/main", "refs/heads/master"} {
		if _, err := tidyGit("", "--git-dir="+common, "rev-parse", "--verify", "--quiet", r+"^{commit}"); err == nil {
			return r, nil
		}
	}
	return "", errors.New("this repository has no branch called main or master, so whether work has landed cannot be told")
}

func (w *tidyWorld) worktreeKept(t *tidyWorktree, all []tidyWorktree, common, main string) string {
	in, err := tidyStat(t.Path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return "its directory is gone already: `git worktree prune` clears the entry"
	case err != nil || !in.Dir || in.UID != w.h.uid:
		return "it is not a plain directory of this user's"
	case t.Locked:
		return "it is locked"
	case w.blind != "":
		return "a check cannot be made: " + w.blind
	}
	real, err := filepath.EvalSymlinks(t.Path)
	if err != nil {
		return "its path could not be resolved"
	}
	for _, k := range w.cfg.Keep {
		if tidyWithin(k, real) || tidyWithin(real, k) {
			return "you asked to keep it (--keep)"
		}
	}
	// Whose: every session that ever worked in it, all over. None at all is not
	// "nobody": a coordinator's integration tree has no session of its own.
	var worked []string
	for key, rows := range w.rows {
		for _, r := range rows {
			spelled := r.Worktree == t.Path || r.Worktree == real
			if !spelled && !tidySamePlace(r.Worktree, real) {
				continue
			}
			if r.Ended == 0 {
				return "a session in it has not ended (" + fence.Line(r.Label, 64) + ")"
			}
			if rec, ok := w.records[key]; w.unsure[key] || (ok && rec.Started >= r.Ended) {
				return "a session in it may have started again (" + fence.Line(r.Label, 64) + ")"
			}
			if r.Ended < in.Born/1e9 {
				continue // of a worktree that stood here before this one was made
			}
			worked = append(worked, r.ID)
			if spelled {
				// Only by its own name does an ended session say that somebody
				// worked HERE: a link may have led elsewhere then (Codex).
				t.Sessions = append(t.Sessions, r.ID)
			}
		}
	}
	if len(t.Sessions) == 0 {
		return "no session is known to have worked in it, so nobody can be said to have finished with it"
	}
	branch := strings.TrimPrefix(t.Branch, "refs/heads/")
	for _, l := range w.ledgers {
		for _, c := range l.Claims {
			if (branch != "" && c.Slug == branch) || strings.HasSuffix(filepath.Base(t.Path), "."+c.Slug) || filepath.Base(t.Path) == c.Slug || // fence: not peer text — compared, never printed
				strings.Contains(c.Desc, t.Path) || contains(worked, c.SessionID) {
				return "an open claim is about it (" + fence.Line(c.Slug, 128) + ")"
			}
		}
	}
	for _, o := range w.open.Paths {
		if tidyWithin(o.Path, real) || tidyWithin(o.Path, t.Path) {
			return fmt.Sprintf("a process has a file or its working directory in it (%d)", o.PID)
		}
	}
	for _, o := range all {
		if o.Path != t.Path && tidyWithin(o.Path, t.Path) {
			return "another worktree is inside it"
		}
	}
	g, err := tidyGit("", "-C", t.Path, "rev-parse", "--absolute-git-dir")
	if err != nil {
		return "git could not read it"
	}
	t.GitDir = strings.TrimSuffix(g, "\n")
	if filepath.Dir(filepath.Dir(t.GitDir)) != common {
		return "it does not belong to this repository"
	}
	for _, n := range tidyInProgress {
		if _, err := os.Lstat(filepath.Join(t.GitDir, n)); !errors.Is(err, fs.ErrNotExist) {
			return "a merge, rebase or the like is under way in it (" + n + ")"
		}
	}
	if why := w.worktreeClean(t, in); why != "" {
		return why
	}
	return tidyLanded(t, common, main)
}

// tidySamePlace: two paths name one directory that is there. A volume that folds
// case, and /tmp, give one place several spellings, and a session that is live
// under the other one was not seen.
func tidySamePlace(a, b string) bool {
	x, err := os.Stat(a)
	if err != nil || !filepath.IsAbs(a) {
		return false
	}
	y, err := os.Stat(b)
	return err == nil && os.SameFile(x, y)
}

func (w *tidyWorld) worktreeClean(t *tidyWorktree, in tidyInode) string {
	out, err := tidyGit("", "-C", t.Path, "ls-files", "-v", "-z")
	if err != nil {
		return "git could not list its files"
	}
	for _, e := range strings.Split(out, "\x00") {
		// A lower-case letter is assume-unchanged, S is skip-worktree: git
		// reports either as clean whatever was done to the file.
		if e != "" && (e[0] == 'S' || (e[0] >= 'a' && e[0] <= 'z')) {
			return "git was told not to look at changes in " + e[2:]
		}
	}
	if out, err = tidyGit("", "-C", t.Path, "status", "--porcelain", "-z", "--untracked-files=all", "--ignore-submodules=none"); err != nil {
		return "git could not say whether it is clean"
	} else if out != "" {
		return "it holds changes that are not committed"
	}
	tr, err := tidyWalk(t.Path, in)
	if err != nil {
		return "it could not be read through"
	}
	if tr.mount != "" {
		return "another disk is mounted in it"
	}
	if tr.foreign != "" {
		return "it holds a file of another user's"
	}
	for _, g := range tr.repos {
		if g != filepath.Join(t.Path, ".git") {
			rel, _ := filepath.Rel(t.Path, g)
			return "another repository is inside it (" + rel + ")"
		}
	}
	// Each ignored file by itself, not git's collapsed `dir/`: what is agreed to
	// is these files at these sizes, written then.
	if out, err = tidyGit("", "-C", t.Path, "ls-files", "-z", "--others", "--ignored", "--exclude-standard"); err != nil {
		return "git could not list its ignored files"
	}
	sum := sha256.New()
	for _, e := range strings.Split(out, "\x00") {
		if e == "" {
			continue
		}
		in, err := tidyStat(filepath.Join(t.Path, e))
		if err != nil {
			return "an ignored file in it could not be looked at"
		}
		t.Ignored = append(t.Ignored, e)
		fmt.Fprintf(sum, "%q %d %d %d\n", e, in.Ino, in.Bytes, in.Newest)
	}
	t.Digest = hex.EncodeToString(sum.Sum(nil))
	return ""
}

// tidyLanded: what the worktree has checked out is on main, and so is everything
// only it could name.
func tidyLanded(t *tidyWorktree, common, main string) string {
	if tidyReftable(common) {
		return "its repository keeps its refs in a form this does not read"
	}
	// Its own HEAD's reflog and per-worktree refs go with it.
	own, err := tidyLogged(filepath.Join(t.GitDir, "logs"))
	if err != nil {
		return "its reflog could not be read"
	}
	if refs, err := tidyGit("", "-C", t.Path, "for-each-ref", "--format=%(objectname)", "refs/bisect", "refs/worktree", "refs/rewritten"); err != nil {
		return "its own refs could not be read"
	} else {
		for _, x := range strings.Fields(refs) {
			own[x] = true
		}
	}
	if len(own) > 0 {
		// A branch keeps its commits, and its reflog keeps what was amended or
		// rebased away from it; neither goes with the worktree. Without the
		// reflog every lane that ever rebased would stay for good.
		kept, err := tidyBranchLogs(common)
		if err != nil {
			return "the branches' reflogs could not be read"
		}
		ask := tidyLines(own)
		for _, x := range kept {
			ask += "^" + x + "\n"
		}
		out, err := tidyGit(ask, "--git-dir="+common, "rev-list", "--max-count=1", "--stdin", "--not", "--branches", "--remotes", "--tags")
		if err != nil {
			return "whether a branch keeps every commit made in it could not be told"
		}
		if strings.TrimSpace(out) != "" {
			return "a commit made in it is on no branch (" + shortSHA(strings.TrimSpace(out)) + ")"
		}
	}
	if _, err := tidyGit("", "--git-dir="+common, "merge-base", "--is-ancestor", t.Head, main); err == nil {
		return ""
	}
	if t.Branch == "" {
		return "its commit is on no branch and not on main"
	}
	// Squashed: the branch's whole change, byte for byte, is one commit of
	// main's. --verbatim, because an ordinary patch id drops whitespace, and
	// `print("a b")` and `print("ab")` are then one patch.
	base, err := tidyGit("", "--git-dir="+common, "merge-base", t.Head, main)
	if err != nil {
		return "its work is not on main"
	}
	base = strings.TrimSpace(base)
	whole, err := tidyGit("", "--git-dir="+common, "diff", "--no-ext-diff", "--no-textconv", "--full-index", "--binary", base, t.Head)
	if err != nil {
		return "whether its work is on main could not be told"
	}
	id, err := tidyPatchID(common, whole)
	if err != nil || id == "" {
		return "its work is not on main"
	}
	each, err := tidyGit("", "--git-dir="+common, "log", "-p", "--no-ext-diff", "--no-textconv", "--full-index", "--binary", "--max-count=500", "--format=commit %H", base+".."+main)
	if err != nil {
		return "whether its work is on main could not be told"
	}
	ids, err := tidyGit(each, "--git-dir="+common, "patch-id", "--verbatim")
	if err != nil {
		return "whether its work is on main could not be told"
	}
	for _, ln := range strings.Split(ids, "\n") {
		if got, _, _ := strings.Cut(ln, " "); got == id {
			return ""
		}
	}
	return "its work is not on main, or landed changed"
}

// tidyBranchLogs is every commit a branch's reflog names that is still there. git
// has no flag for these alone: --reflog takes in every worktree's HEAD, the one
// about to go too.
func tidyBranchLogs(common string) ([]string, error) {
	named, err := tidyLogged(filepath.Join(common, "logs", "refs", "heads"))
	if err != nil || len(named) == 0 {
		return nil, err
	}
	out, err := tidyGit(tidyLines(named), "--git-dir="+common, "cat-file", "--batch-check=%(objectname) %(objecttype)")
	if err != nil {
		return nil, err
	}
	var kept []string
	for _, ln := range strings.Split(out, "\n") {
		if x, ok := strings.CutSuffix(ln, " commit"); ok {
			kept = append(kept, x)
		}
	}
	return kept, nil
}

func tidyPatchID(common, diff string) (string, error) {
	out, err := tidyGit(diff, "--git-dir="+common, "patch-id", "--verbatim")
	id, _, _ := strings.Cut(strings.TrimSpace(out), " ")
	return id, err
}

func (h tidyHost) listedPath(wt string) string {
	sum := sha256.Sum256([]byte(wt))
	return filepath.Join(h.dir, "listed", hex.EncodeToString(sum[:8])+".json")
}

// agreed: the ignored files in it are the ones the last listing showed.
func (h tidyHost) agreed(t tidyWorktree) string {
	if len(t.Ignored) == 0 {
		return ""
	}
	var l tidyListed
	b, err := os.ReadFile(h.listedPath(t.Path))
	if err == nil {
		err = json.Unmarshal(b, &l)
	}
	switch {
	case err != nil || l.Digest != t.Digest:
		return "the ignored files in it have not been listed as they are now: they are above; run it again"
	case h.now().Unix()-l.At > int64(tidyListedFor.Seconds()) || h.now().Unix() < l.At:
		return "the listing of its ignored files is over a day old: it is above; run it again"
	}
	return ""
}

func (h tidyHost) worktreesVerb(cfg tidyConfig, f tidyFlags) error {
	rc, err := discoverRepo(h.env.Cwd)
	if err != nil {
		return err
	}
	common := filepath.Dir(rc.ledger)
	all, err := h.look(cfg).worktrees(common, "")
	if err != nil {
		return err
	}
	var may []tidyWorktree
	n := 0
	for _, t := range all {
		if f.session != "" {
			in := false
			for _, s := range t.Sessions {
				in = in || store.Fold(s) == store.Fold(f.session)
			}
			if !in {
				continue
			}
		}
		n++
		h.printWorktree(t)
		if t.Keep == "" {
			may = append(may, t)
		}
	}
	if n == 0 {
		fmt.Fprintln(h.env.Stdout, "no worktree here to speak of")
		return nil
	}
	// A dry run leaves no trace, this note included. Off, neither: --yes is
	// refused there, and the note would be the first file of a tidy nobody asked for.
	if !f.dry {
		os.MkdirAll(filepath.Join(h.dir, "listed"), 0o700) //nolint:errcheck // a listing that cannot be kept is never agreed to
	}
	unnoted := false
	failed := 0
	removed := 0
	for _, t := range may {
		why := h.agreed(t)
		if len(t.Ignored) > 0 && f.dry {
			unnoted = true
		} else if len(t.Ignored) > 0 {
			tidyWriteFile(h.listedPath(t.Path), tidyListed{Digest: t.Digest, At: h.now().Unix()}) //nolint:errcheck
		}
		if !f.yes {
			continue
		}
		if why == "" {
			why = h.removeWorktree(cfg, common, t)
		}
		if why != "" {
			failed++
			fmt.Fprintf(h.env.Stdout, "  not removed: %s: %s\n", fence.Line(t.Path, 512), fence.Line(why, 512))
			continue
		}
		removed++
	}
	if !f.yes {
		fmt.Fprintf(h.env.Stdout, "%d of %d may go; nothing was removed; --yes does it\n", len(may), n)
		if unnoted {
			fmt.Fprintln(h.env.Stdout, "nor were the ignored files above noted down: with tidy on, `buddy tidy --worktrees` alone does that, and --yes asks for it")
		}
		return nil
	}
	fmt.Fprintf(h.env.Stdout, "removed %d worktree(s); every branch is still there\n", removed)
	if failed > 0 {
		return fmt.Errorf("%d not removed", failed)
	}
	return nil
}

// removeWorktree asks everything once more, from fresh readings, then lets git
// do it: without --force, git looks again itself.
//
// ABOUT THIS ONE ONLY. Judging the others too, as the list does, came after this
// one's answer and took seconds to minutes: a session that started in it
// meanwhile, a build that wrote ignored files, a commit on no branch would have
// gone with it, and git asks about none of the three.
func (h tidyHost) removeWorktree(cfg tidyConfig, common string, t tidyWorktree) string {
	all, err := h.look(cfg).worktrees(common, t.Path)
	if err != nil {
		return err.Error()
	}
	for _, now := range all {
		if now.Path != t.Path {
			continue
		}
		if now.Keep != "" {
			return now.Keep
		}
		if now.Head != t.Head || now.Digest != t.Digest {
			return "it changed while this ran"
		}
		if err := h.log("remove-worktree", strings.Join(t.Sessions, ","), now.Bytes, fmt.Sprintf("%s at %s", fence.Line(t.Path, 512), t.Head)); err != nil {
			return "the log could not be written: " + err.Error()
		}
		// Its HEAD was read first of all, and its files after it.
		if head, err := tidyGit("", "-C", t.Path, "rev-parse", "HEAD"); err != nil || strings.TrimSpace(head) != t.Head {
			return "a commit was made in it while this ran"
		}
		// A quarter of an hour: git ended half way leaves half a worktree.
		if _, err := tidyGitFor(15*time.Minute, "", "--git-dir="+common, "worktree", "remove", t.Path); err != nil {
			return "git refused: " + err.Error()
		}
		return ""
	}
	return "git no longer lists it"
}

func (h tidyHost) printWorktree(t tidyWorktree) {
	word := "may go"
	if t.Keep != "" {
		word = "stays: " + t.Keep
	}
	fmt.Fprintf(h.env.Stdout, "  %8s  %s: %s\n", tidySize(t.Bytes), fence.Line(t.Path, 512), fence.Line(word, 512))
	if t.Keep != "" || len(t.Ignored) == 0 {
		return
	}
	// A line each and none cut: what is listed here is what --yes then removes.
	fmt.Fprintf(h.env.Stdout, "            %d ignored file(s) would go with it:\n", len(t.Ignored))
	for _, n := range tidyTops(t.Ignored) {
		fmt.Fprintf(h.env.Stdout, "              %s\n", fence.Line(n, 8192))
	}
}

// tidyTops names ignored files: each of them where a top directory holds a few,
// and the directory with its count where it holds more.
func tidyTops(files []string) []string {
	const few = 5
	top := func(f string) string { d, _, _ := strings.Cut(f, "/"); return d }
	n := map[string]int{}
	for _, f := range files {
		n[top(f)]++
	}
	var out []string
	said := map[string]bool{}
	for _, f := range files {
		switch d := top(f); {
		case n[d] <= few:
			out = append(out, f)
		case !said[d]:
			said[d] = true
			out = append(out, fmt.Sprintf("%s/ (%d files)", d, n[d]))
		}
	}
	return out
}
