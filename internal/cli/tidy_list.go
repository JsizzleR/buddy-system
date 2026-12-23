package cli

// Bare `buddy tidy`: one list of what finished sessions left and what else is
// large, each with its size and what clears it (D-300). It changes nothing. It
// is what the operator asked for in place of working it out: which of it is
// buddy's to clear, which needs one command, and which is somebody else's with
// that somebody's own command beside it.

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/JsizzleR/buddy-system/internal/fence"
)

// tidyMeasure bounds the time spent sizing what is only shown: the largest
// cache measured holds 14 GB in a million files. What is not done by then is
// said to be unmeasured, never given a partial figure.
const tidyMeasure = 25 * time.Second

// tidyShown is a thing buddy never deletes.
type tidyShown struct {
	What, Path, Clear string
	Bytes             int64
	Done              bool
}

// shown is what is only ever shown. The command is the owner's own: a cache's
// files are held together by an index only its tool keeps right.
func (h tidyHost) shown() []tidyShown {
	at := func(p ...string) string { return filepath.Join(append([]string{h.home}, p...)...) }
	tmp := h.env.getenv("TMPDIR")
	if tidyWithin(tmp, h.tmp) {
		tmp = "" // a session's own, already counted with its folder
	}
	all := []tidyShown{
		{What: "uv's cache", Path: at(".cache", "uv"), Clear: "uv cache prune"},
		{What: "Go's build cache", Path: at("Library", "Caches", "go-build"), Clear: "go clean -cache"},
		{What: "Go's module cache", Path: at("go", "pkg", "mod"), Clear: "go clean -modcache"},
		{What: "npm's cache", Path: at(".npm"), Clear: "npm cache clean --force"},
		{What: "podman's images and volumes", Path: at(".local", "share", "containers"), Clear: "podman system prune (never its volumes unless you know them)"},
		{What: "Docker's disk", Path: at("Library", "Containers", "com.docker.docker"), Clear: "docker system prune"},
		{What: "old temporary files", Path: tmp, Clear: "no owner can be proved; macOS clears what it thinks old"},
		{What: "adapter evidence", Path: at(".buddy", "harness"), Clear: "yours to judge: decisions cite some of it"},
		{What: "briefs and their scratch", Path: at(".buddy", "briefs"), Clear: "yours to judge"},
		{What: "coordinators' working files", Path: at(".buddy", "work"), Clear: "yours to judge"},
	}
	var out []tidyShown
	for _, s := range all {
		if s.Path == "" {
			continue
		}
		if fi, err := os.Stat(s.Path); err == nil && fi.IsDir() {
			out = append(out, s)
		}
	}
	deadline := time.Now().Add(tidyMeasure)
	var wg sync.WaitGroup
	for i := range out {
		wg.Add(1)
		go func(s *tidyShown) {
			defer wg.Done()
			s.Bytes, s.Done = tidyDu(s.Path, deadline)
		}(&out[i])
	}
	wg.Wait()
	sort.SliceStable(out, func(i, j int) bool { return out[i].Bytes > out[j].Bytes })
	return out
}

// tidyDu sums a tree. Best effort: an entry that cannot be read is not counted,
// because nothing is decided on this figure.
func tidyDu(root string, deadline time.Time) (int64, bool) {
	var sum int64
	n := 0
	done := true
	filepath.WalkDir(root, func(p string, e fs.DirEntry, err error) error { //nolint:errcheck
		if err != nil {
			return nil
		}
		if n++; n%1024 == 0 && time.Now().After(deadline) {
			done = false
			return fs.SkipAll
		}
		if in, err := tidyStat(p); err == nil {
			sum += in.Bytes
		}
		return nil
	})
	return sum, done
}

func (h tidyHost) printList(cfg tidyConfig, on bool) error {
	out := h.env.Stdout
	if on {
		fmt.Fprintf(out, "tidy: on; a finished session's folder is set aside %s hours after it ended\n", tidyNum(cfg.GraceHours))
	} else {
		fmt.Fprintln(out, "tidy: OFF; this is only a list. `buddy tidy init` switches it on (the operator's act)")
	}
	if free, total, err := h.free(h.home); err == nil && total > 0 {
		low := ""
		if float64(free) < cfg.LowGB*1e9 {
			low = fmt.Sprintf(", LOW (under %s GB)", tidyNum(cfg.LowGB))
		}
		fmt.Fprintf(out, "DISK: %s free of %s%s\n", tidySize(int64(free)), tidySize(int64(total)), low)
	}
	// Sized beside the readings: together they are what a person waits for.
	shown := make(chan []tidyShown, 1)
	go func() { shown <- h.shown() }()

	w := h.look(cfg)
	w.sizes = true
	h.printScratch(w, "", tidyListMost)

	fmt.Fprintln(out, "LEFTOVER PROCESSES recorded under an ended session (`buddy tidy --processes --yes` asks them to quit):")
	n, known := 0, map[int]bool{}
	for _, l := range w.leftovers(0) {
		known[l.PID] = true
		if l.Live {
			continue
		}
		n++
		fmt.Fprintln(out, w.leftLine(l))
	}
	if n == 0 {
		fmt.Fprintln(out, "  none recorded")
	}
	// The rest is counted, never listed as a candidate: no session can be named.
	stray := 0
	for _, p := range w.table {
		if p.PPID == 1 && p.UID == h.uid && !p.Zombie && !p.Launchd && !known[p.PID] && !tidyForeign(p.Comm, w.texts[p.PID].Names) {
			stray++
		}
	}
	if stray > 0 {
		fmt.Fprintf(out, "  %d other orphan(s) with no proven owner: never signalled; `sh scripts/leftover-report.sh`, in buddy's checkout, describes each\n", stray)
	}

	if rc, err := discoverRepo(h.env.Cwd); err == nil {
		if _, serr := os.Stat(filepath.Dir(rc.ledger)); serr == nil {
			fmt.Fprintln(out, "WORKTREES of this repository (`buddy tidy --worktrees --yes` removes those that may go):")
			if all, err := w.worktrees(filepath.Dir(rc.ledger), ""); err != nil {
				fmt.Fprintf(out, "  not listed: %s\n", fence.Line(err.Error(), 256))
			} else {
				for _, t := range all {
					h.printWorktree(t)
				}
				if len(all) == 0 {
					fmt.Fprintln(out, "  none")
				}
			}
		}
	}

	fmt.Fprintln(out, "ONLY SHOWN: buddy never deletes these; each with what does:")
	for _, s := range <-shown {
		size := tidySize(s.Bytes)
		if !s.Done {
			size = "unmeasured"
		}
		fmt.Fprintf(out, "  %10s  %s (%s): %s\n", size, s.What, fence.Line(s.Path, 256), s.Clear)
	}
	fmt.Fprintln(out, "sizes are as `du` counts them; copies that share blocks free less")
	return nil
}

// tidyListMost is how many folders the bare list names: they are one part of a
// page. Asked about the folders alone, nothing is left out.
const tidyListMost = 20

// printScratch lists the scratch folders: those that may go one by one (the
// first most of them; 0 is all), those that stay counted under their reason.
func (h tidyHost) printScratch(w *tidyWorld, only string, most int) {
	out := h.env.Stdout
	fmt.Fprintf(out, "SCRATCH FOLDERS of finished sessions, %s (`buddy tidy --scratch --yes`):\n", fence.Line(filepath.Join(h.tmp, "s"), 256))
	all, err := w.folders()
	if err != nil {
		fmt.Fprintf(out, "  not listed: %s\n", fence.Line(err.Error(), 256))
		return
	}
	if only != "" {
		var its []tidyFolder
		for _, f := range all {
			if f.Key != only {
				continue
			}
			if its = append(its, f); f.Keep != "" {
				fmt.Fprintf(out, "  %8s  %s stays: %s\n", tidySize(f.Bytes), f.Num, fence.Line(f.Keep, 256))
			}
		}
		all = its
	}
	may, bytes := tidyMay(all)
	fmt.Fprintf(out, "  %d may go, %s\n", len(may), tidySize(bytes))
	for i, f := range may {
		if i == most && most > 0 {
			fmt.Fprintf(out, "    and %d more: `buddy tidy --scratch` names them all\n", len(may)-i)
			break
		}
		fmt.Fprintln(out, w.mayLine(f))
	}
	if only == "" {
		h.printStays(all)
	}
	h.printAsides(w, only)
}

// tidyMay is what may go of all, the largest first, and its size together.
func tidyMay(all []tidyFolder) (may []tidyFolder, bytes int64) {
	for _, f := range all {
		if f.Keep == "" {
			may = append(may, f)
			bytes += f.Bytes
		}
	}
	sort.SliceStable(may, func(i, j int) bool { return may[i].Bytes > may[j].Bytes })
	return may, bytes
}

func (w *tidyWorld) mayLine(f tidyFolder) string {
	end := time.Unix(f.Ended, 0)
	return fmt.Sprintf("  %8s  %s, session %s (%s), ended %s ago, at %s", tidySize(f.Bytes), f.Num,
		fence.Line(f.Session, 64), fence.Line(f.Label, 64), age(w.now, end), end.Format(tidyMinute))
}

const tidyMinute = "2006-01-02 15:04"

// printStays counts what stays under its reason: on the machine measured 190 of
// 387 folders are empty, and a list of them says nothing.
func (h tidyHost) printStays(all []tidyFolder) {
	type sum struct {
		n     int
		bytes int64
	}
	stay := map[string]*sum{}
	for _, f := range all {
		if f.Keep == "" {
			continue
		}
		k := tidyReason(f.Keep)
		if stay[k] == nil {
			stay[k] = &sum{}
		}
		stay[k].n++
		stay[k].bytes += f.Bytes
	}
	reasons := make([]string, 0, len(stay))
	for k := range stay {
		reasons = append(reasons, k)
	}
	sort.Slice(reasons, func(i, j int) bool { return stay[reasons[i]].bytes > stay[reasons[j]].bytes })
	for _, k := range reasons {
		fmt.Fprintf(h.env.Stdout, "  %8s  %d stay: %s\n", tidySize(stay[k].bytes), stay[k].n, fence.Line(k, 256))
	}
}

// printAsides lists what a pass has moved already, and what one was stopped at.
func (h tidyHost) printAsides(w *tidyWorld, only string) {
	out := h.env.Stdout
	for _, a := range w.asides() {
		if only != "" && a.Key != only {
			continue
		}
		word := "the next pass deletes it (none runs while tidy is off)"
		if a.Keep != "" {
			word = "stays: " + a.Keep
		}
		fmt.Fprintf(out, "  %8s  set aside, session %s (%s): %s\n", tidySize(a.Bytes), fence.Line(a.Session, 64), fence.Line(a.Path, 256), fence.Line(word, 256))
	}
	ents, _ := os.ReadDir(filepath.Join(h.dir, "trash"))
	for _, e := range ents {
		word := "a pass was stopped while deleting it: the next one finishes"
		if why := w.trashKept(e.Name()); why != "" {
			word = "stays: " + why
		}
		fmt.Fprintf(out, "            %s: %s\n", fence.Line(filepath.Join(h.dir, "trash", e.Name()), 256), fence.Line(word, 256))
	}
}

// preview is `tidy init --dry-run`. The operator, 2026-12-23: "switching cleanup
// on should also have a dry run or test command for the operator to see results
// without change".
//
// IT ASKS WHAT THE PASS ASKS: the same settings, readings and verdict (settings,
// look, folders, asides), under the settings that would be written. A second
// copy of the rules would drift, and a preview that names other folders than the
// pass then takes is worse than none.
//
// IT WRITES NOTHING, the lock's own file included; a ledger is read from a copy
// in $TMPDIR, as every list reads it, and the copy is removed again. So it does not wait for a
// running pass, and says what it saw; and a hook, which finds tidy off by one
// missing file, still does.
func (h tidyHost) preview(grace, low float64, given map[string]bool) error {
	out := h.env.Stdout
	now, next, on, err := h.settings(grace, low, given)
	if err != nil {
		return err
	}
	state := "tidy is OFF and stays off"
	if on {
		state = fmt.Sprintf("tidy is ON and keeps the settings it has: %s hours, %s GB", tidyNum(now.GraceHours), tidyNum(now.LowGB))
	}
	fmt.Fprintf(out, "DRY RUN: nothing is changed. %s\n", state)
	fmt.Fprintf(out, "SETTINGS it would write (%s): a finished session's folder is set aside %s hours after it ended; a session start says when under %s GB is free\n",
		fence.Line(filepath.Join(h.dir, "config.json"), 512), tidyNum(next.GraceHours), tidyNum(next.LowGB))
	if free, total, err := h.free(h.home); err == nil && total > 0 {
		word := "not under that, so it would say nothing"
		if float64(free) < next.LowGB*1e9 {
			word = "LOW, so each session start would say it"
		}
		fmt.Fprintf(out, "DISK: %s free of %s: %s\n", tidySize(int64(free)), tidySize(int64(total)), word)
	}

	w := h.look(next)
	w.sizes = true
	all, err := w.folders()
	if err != nil {
		return fmt.Errorf("the scratch folders could not be listed, so this cannot say what would go: %w", err)
	}
	may, bytes := tidyMay(all)
	fmt.Fprintf(out, "THE FIRST PASS would set aside %d folder(s), %s, out of %s:\n", len(may), tidySize(bytes), fence.Line(filepath.Join(h.tmp, "s"), 256))
	for _, f := range may {
		fmt.Fprintln(out, w.mayLine(f))
	}
	fmt.Fprintln(out, "WHAT STAYS, by reason (each later pass asks again), and what lies aside already:")
	h.printStays(all)
	h.printAsides(w, "")
	if on && next.GraceHours != now.GraceHours {
		// The same readings under the other settings: only the answer differs.
		w.cfg, w.sizes = now, false
		if all, err = w.folders(); err != nil {
			return err
		}
		n, b := tidyMay(all)
		fmt.Fprintf(out, "WITH THE %s HOURS IN FORCE it would be %d folder(s), %s\n", tidyNum(now.GraceHours), len(n), tidySize(b))
	}

	first := h.nextPass()
	fmt.Fprintf(out, "WHEN: a session start runs the pass, by the hook line `buddy tidy --auto` (with no such line nothing goes by itself), at most one an hour: not before %s. What it sets aside is deleted by a later pass: not before %s. A session that comes back before that is given its folder back.\n",
		first.Format(tidyMinute), first.Add(tidyHold).Format(tidyMinute))
	fmt.Fprintln(out, "NOT A PROMISE: the pass asks everything again before it moves a folder, and again before it deletes one. A folder named here may stay, and one whose time comes by then may go. The pass reads the repository and the CLAUDE_CONFIG_DIR of the session that starts it, this one those of this shell: run it where your sessions start. `buddy tidy --keep <path>`, once it is on, keeps one for good.")
	fmt.Fprintln(out, "ALSO, once it is on: each session's TMPDIR is put in its own scratch folder, and which processes it started is noted; none is ever stopped by itself.")
	cmd := "buddy tidy init"
	if given["grace-hours"] {
		cmd += " --grace-hours " + tidyNum(next.GraceHours)
	}
	if given["low-gb"] {
		cmd += " --low-gb " + tidyNum(next.LowGB)
	}
	switch {
	case !on:
		fmt.Fprintf(out, "TO SWITCH IT ON: first the hook line that runs the pass, `sh scripts/install.sh --wire-hooks` in buddy's checkout; then `%s`. OFF AGAIN: `buddy tidy init --off`\n", cmd)
	case next.GraceHours == now.GraceHours && next.LowGB == now.LowGB:
		fmt.Fprintln(out, "NOTHING TO SET: these are the settings in force. OFF: `buddy tidy init --off`")
	default:
		fmt.Fprintf(out, "TO SET IT: `%s`. OFF: `buddy tidy init --off`\n", cmd)
	}
	return nil
}

// tidyDiffers is what differs between folders kept for one reason and stands in
// brackets: a pid, a name, a place.
var tidyDiffers = regexp.MustCompile(` \([^()]*\)`)

// tidyReason drops what differs between folders kept for one reason: an age, a
// pid, a note's name. The rest of the sentence stays: cut at the bracket, "a
// running Claude process (7935) may be the one its session ran in" lost what
// was the matter with it, and it stood for 17 GB.
func tidyReason(why string) string {
	why = tidyDiffers.ReplaceAllString(why, "")
	for _, c := range []struct{ start, cut, say string }{
		{"its session ended", " only ", " too short a while ago"},
		{"something in it", " changed ", " changed too short a while ago"},
		{"named in the note ", "", "named in a note"},
		{"named in the open claim ", "", "named in an open claim"},
	} {
		if !strings.HasPrefix(why, c.start) {
			continue
		}
		if c.cut == "" {
			return c.say
		}
		if i := strings.Index(why, c.cut); i > 0 {
			return why[:i] + c.say
		}
	}
	return why
}

// tidyStatusLine is `buddy status`'s DISK line: only where tidy is on, and only
// while it is low.
func tidyStatusLine(env Env) {
	h, err := tidyHostOf(env)
	if err != nil {
		return
	}
	cfg, on, err := h.config()
	if err != nil {
		fmt.Fprintf(env.Stdout, "TIDY         cannot say: %s\n", fence.Line(err.Error(), 256))
		return
	}
	if !on {
		return
	}
	if free, _, err := h.free(h.home); err == nil && float64(free) < cfg.LowGB*1e9 {
		fmt.Fprintf(env.Stdout, "DISK         LOW: %s free (under %s GB): `buddy tidy` lists what can go\n", tidySize(int64(free)), tidyNum(cfg.LowGB))
	}
}
