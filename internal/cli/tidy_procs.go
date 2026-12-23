package cli

// buddy tidy --processes: a leftover process of an ENDED session (D-300).
//
// THIS AMENDS D-027, on the operator's word and only this far: buddy asks a
// process to quit, on a typed command, when it is recorded under a session now
// over and its parent has died. It never ends a session, a harness or a pane,
// never on a peer's request, and never by name: a name is how the operator's own
// server gets killed by somebody's cleanup.
//
// WHAT A RECORD PROVES. That the session STARTED the process, never that nobody
// else uses it: a database, a container's helper, a terminal multiplexer all
// daemonize and outlive the call that first needed them (both design reviews).
// So a process that listens is left alone unless it runs in that session's own
// scratch folder with nobody outside its own tree connected to it, or the
// operator names its pid.
//
// SIGTERM, NEVER SIGKILL, and one pid at a time. macOS has no handle that ties a
// signal to a process rather than to a number, so between the last look and the
// signal the number could in theory be another's: the start time is read again
// immediately before, and that window is recorded as open.

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/JsizzleR/buddy-system/internal/fence"
	"github.com/JsizzleR/buddy-system/internal/store"
)

// tidyLeft is one recorded process that is still running, and whether it may be
// asked to quit.
type tidyLeft struct {
	tidyProc
	Session, Label string
	Cwd            string
	Own            bool // it runs in its session's own scratch folder or worktree
	Listens        bool
	Live           bool // its session has not ended: a server at work, not a leftover
	Keep           string
}

// leftovers is every recorded process of every ended session that is still
// running and whose parent has died, judged. named is the pid the operator
// typed, 0 for none.
func (w *tidyWorld) leftovers(named int) []tidyLeft {
	kids := map[int][]tidyProcRow{}
	at := map[int]tidyProcRow{}
	for _, p := range w.table {
		kids[p.PPID] = append(kids[p.PPID], p)
		at[p.PID] = p
	}
	var out []tidyLeft
	for key, rec := range w.records {
		if rec.Boot != w.boot {
			continue
		}
		for _, p := range rec.Procs {
			row, ok := at[p.PID]
			if !ok || row.Zombie || row.Born != p.Born || p.Born == 0 || row.PPID != 1 {
				continue
			}
			l := tidyLeft{tidyProc: p, Session: rec.Session, Cwd: w.open.Cwd[p.PID]}
			l.Name = tidyName(row.Comm)
			l.Keep = w.leftoverKept(key, rec, row, kids, named, &l)
			out = append(out, l)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Session != out[j].Session {
			return out[i].Session < out[j].Session
		}
		return out[i].Born < out[j].Born
	})
	return out
}

func (w *tidyWorld) leftoverKept(key string, rec tidyRecord, row tidyProcRow, kids map[int][]tidyProcRow, named int, l *tidyLeft) string {
	var worktrees []string
	end := int64(0)
	live := false
	for _, r := range w.rows[key] {
		l.Label = r.Label
		if r.Ended == 0 {
			live = true
		}
		if r.Ended > end {
			end = r.Ended
		}
		worktrees = append(worktrees, r.Worktree)
	}
	l.Live = live
	inScratch := false
	// Its own alone: a parent and the child it started may have been given one
	// folder, and then the parent may be at work there.
	if d := w.h.scratchFolder(rec.Scratch); d != "" && l.Cwd != "" && len(w.byPath[rec.Scratch]) == 1 {
		inScratch = tidyWithin(l.Cwd, d) || tidyWithin(l.Cwd, filepath.Join(w.h.asideDir(key), "tree"))
	}
	l.Own = inScratch || w.ownWorktree(l.Cwd, worktrees)
	tree := w.treeOf(row.PID, kids)
	l.Listens = w.listens(tree)

	switch {
	case w.blind != "":
		return "a check cannot be made: " + w.blind
	case w.unsure[key]:
		return "a note about its session was lost or does not parse"
	case w.running[key] != 0:
		return fmt.Sprintf("Claude Code lists its session as running (%d)", w.running[key])
	case len(w.rows[key]) == 0:
		return "no ledger knows its session"
	case live:
		return "its session has not ended"
	case rec.Started >= end:
		return "its session started again"
	case row.UID != w.h.uid || row.Launchd:
		return "it is not an orphan of this user's"
	case row.Unsure:
		return "whether launchd started it could not be told"
	case len(rec.Harness) == 0:
		return "which Claude process its session ran in was never recorded"
	}
	for _, l := range rec.Ledgers {
		if w.gone[l] {
			return "a ledger its session was in is gone"
		}
	}
	for _, p := range rec.Harness {
		if w.alive(p) {
			return "the Claude process it came from is still running"
		}
	}
	if why := w.unrecorded(rec, w.rows[key]); why != "" {
		return why
	}
	if why := w.transcriptQuiet(key, rec.Transcript, end); why != "" {
		return why
	}
	registered := map[store.ProcRef]bool{}
	for _, led := range w.ledgers {
		for _, ps := range led.Procs {
			for _, p := range ps {
				registered[p] = true
			}
		}
	}
	for _, p := range w.table {
		if !tree[p.PID] {
			continue
		}
		t := w.texts[p.PID]
		switch {
		case tidySpared(p.Comm, t.Names):
			return fmt.Sprintf("a harness or a tool that hosts sessions is in it (%d)", p.PID)
		case registered[store.ProcRef{PID: p.PID, Born: p.Born}]:
			return fmt.Sprintf("a session is registered to it (%d)", p.PID)
		}
		for _, e := range t.Env {
			// A Codex worker started from a Bash call hands down both ids, and what
			// it leaves running is the worker's.
			if v, ok := strings.CutPrefix(e, EnvCodexThread+"="); ok && v != "" {
				return fmt.Sprintf("a process of a Codex session is in it (%d)", p.PID)
			}
			if strings.HasPrefix(e, tidyEnvSession) && !tidyEnvIs([]string{e}, rec.Session) {
				return fmt.Sprintf("a process of another session is in it (%d)", p.PID)
			}
		}
	}
	// A harness the session started, and that outlived it, may be using it.
	for pid, t := range w.texts {
		if tidyForeign("", t.Names) && tidyEnvIs(t.Env, rec.Session) {
			return fmt.Sprintf("a harness its session started is still running (%d)", pid)
		}
	}
	for k, other := range w.records {
		if k == key {
			continue
		}
		for _, p := range other.Procs {
			if p.PID == row.PID && p.Born == row.Born {
				return "another session recorded it too"
			}
		}
	}
	if l.Listens && named != row.PID {
		if !inScratch {
			return "it is a server that is listening: name it with --pid if nobody uses it"
		}
		if w.connectedOutside(tree) {
			return "it is a server somebody is connected to: name it with --pid if that is over"
		}
	}
	return ""
}

// ownWorktree: cwd is in a worktree of the ended session's that no session still
// open works in. The main checkout is many sessions', and nobody's own.
func (w *tidyWorld) ownWorktree(cwd string, worktrees []string) bool {
	if cwd == "" {
		return false
	}
	for _, wt := range worktrees {
		if wt == "" || wt == "/" || wt == w.h.home || !tidyWithin(cwd, wt) {
			continue
		}
		shared := false
		for _, rows := range w.rows {
			for _, r := range rows {
				if r.Ended == 0 && (tidyWithin(cwd, r.Worktree) || tidyWithin(r.Worktree, wt)) {
					shared = true
				}
			}
		}
		if !shared {
			return true
		}
	}
	return false
}

// treeOf is a process and everything beneath it.
func (w *tidyWorld) treeOf(pid int, kids map[int][]tidyProcRow) map[int]bool {
	tree := map[int]bool{}
	var down func(int)
	down = func(p int) {
		if tree[p] {
			return
		}
		tree[p] = true
		for _, k := range kids[p] {
			down(k.PID)
		}
	}
	down(pid)
	return tree
}

func (w *tidyWorld) listens(tree map[int]bool) bool {
	for _, s := range w.open.Socks {
		if tree[s.PID] && s.Listens {
			return true
		}
	}
	return false
}

// connectedOutside: a socket of the tree is joined to a process outside it. A
// unix socket names the other end by address, a TCP one by port; an end that
// cannot be found counts as somebody.
func (w *tidyWorld) connectedOutside(tree map[int]bool) bool {
	owner := map[string]int{}
	ports := map[string]bool{}
	for _, s := range w.open.Socks {
		if !s.Internet && s.Dev != "" {
			owner[s.Dev] = s.PID
		}
		if tree[s.PID] && s.Internet && s.Listens {
			if i := strings.LastIndexByte(s.Name, ':'); i >= 0 {
				ports[s.Name[i:]] = true
			}
		}
	}
	for _, s := range w.open.Socks {
		peer, joined := strings.CutPrefix(s.Name, "->")
		switch {
		case s.Internet:
			from, to, ok := strings.Cut(s.Name, "->")
			if !ok && s.Name == "" && tree[s.PID] {
				return true // lsof could not name it: whom it is joined to is not known
			}
			if !ok {
				continue
			}
			i, j := strings.LastIndexByte(from, ':'), strings.LastIndexByte(to, ':')
			if i < 0 || j < 0 {
				if tree[s.PID] {
					return true // whom it is joined to cannot be read
				}
				continue
			}
			// A client of ours seen from its own side, or our side of one whose
			// owner is not among this user's processes.
			if !tree[s.PID] && ports[to[j:]] {
				return true
			}
			if tree[s.PID] && ports[from[i:]] && !w.dialledFrom(tree, from, to) {
				return true
			}
		case joined && tree[s.PID]:
			if pid, known := owner[peer]; !known || !tree[pid] {
				return true
			}
		case joined:
			if pid, known := owner[peer]; known && tree[pid] {
				return true
			}
		}
	}
	return false
}

// dialledFrom: the tree itself holds the other end of from->to, which is the
// socket to->from and no other. By the port alone, a client on another machine
// that dialled from the server's own number was taken for the server's child.
func (w *tidyWorld) dialledFrom(tree map[int]bool, from, to string) bool {
	for _, s := range w.open.Socks {
		if tree[s.PID] && s.Internet && s.Name == to+"->"+from {
			return true
		}
	}
	return false
}

// chosen says whether this command line asks for this process.
func (l tidyLeft) chosen(f tidyFlags) bool {
	if f.session != "" && store.Fold(l.Session) != store.Fold(f.session) {
		return false
	}
	if f.pid != 0 && l.PID != f.pid {
		return false
	}
	return !f.own || l.Own
}

func (h tidyHost) processesVerb(cfg tidyConfig, f tidyFlags) error {
	w := h.look(cfg)
	var may []tidyLeft
	shown := 0
	for _, l := range w.leftovers(f.pid) {
		if !l.chosen(f) {
			continue
		}
		shown++
		fmt.Fprintln(h.env.Stdout, w.leftLine(l))
		if l.Keep == "" {
			may = append(may, l)
		}
	}
	if shown == 0 {
		fmt.Fprintln(h.env.Stdout, "no leftover process is recorded under an ended session"+map[bool]string{true: " and in its own folders"}[f.own]+
			" (one from before `buddy tidy init`, or of a session that wrote no record, is not known here: `sh scripts/leftover-report.sh`, in buddy's checkout, lists every orphan)")
		return nil
	}
	if !f.yes {
		fmt.Fprintf(h.env.Stdout, "%d of %d may be asked to quit; nothing was signalled; --yes does it\n", len(may), shown)
		return nil
	}
	return h.quit(w, may)
}

func (w *tidyWorld) leftLine(l tidyLeft) string {
	word := "may quit"
	if l.Keep != "" {
		word = "stays: " + l.Keep
	}
	var tags []string
	if l.Via == "env" {
		tags = append(tags, "tied by environment only")
	}
	if l.Listens {
		tags = append(tags, "listening")
	}
	if l.Own {
		tags = append(tags, "in its session's own folders")
	}
	tag := ""
	if len(tags) > 0 {
		tag = " [" + strings.Join(tags, ", ") + "]"
	}
	return fence.Line(fmt.Sprintf("  pid %d %s, started %s ago, of session %s (%s)%s: %s", l.PID, l.Name,
		age(w.now, time.UnixMicro(l.Born)), l.Session, l.Label, tag, word), 512)
}

// quit asks each process to quit, looking at it once more immediately before: at
// its session, which has had the seconds a look takes to come back and may be
// using it again, and at the process. The log's line is written before both,
// because syncing it to the disk is the slowest step here.
func (h tidyHost) quit(w *tidyWorld, may []tidyLeft) error {
	failed := 0
	var asked []tidyLeft
	for _, l := range may {
		if err := h.log("sigterm", l.Session, 0, fmt.Sprintf("pid %d born %d %s", l.PID, l.Born, l.Name)); err != nil {
			return fmt.Errorf("the log could not be written, so nothing more was signalled: %w", err)
		}
		key, ok := tidyKey(l.Session)
		if !ok || w.cameBack(key, "") {
			h.log("not-signalled", l.Session, 0, fmt.Sprintf("pid %d: its session came back", l.PID)) //nolint:errcheck // nothing was done
			fmt.Fprintf(h.env.Stdout, "  pid %d: its session came back; not signalled\n", l.PID)
			continue
		}
		table, ok := h.procs()
		if !ok {
			h.log("not-signalled", l.Session, 0, fmt.Sprintf("pid %d: the process table could not be read again", l.PID)) //nolint:errcheck // nothing was done
			return fmt.Errorf("the process table could not be read again; %d were asked to quit", len(asked))
		}
		// Claude Code's own list again as well: a session taken up again where no
		// hook runs writes no record, and only that says so (Codex, twice).
		w.table, w.running, w.listed = table, map[string]int{}, map[int]string{}
		if w.readRunning(); w.running[key] != 0 {
			h.log("not-signalled", l.Session, 0, fmt.Sprintf("pid %d: Claude Code lists its session as running", l.PID)) //nolint:errcheck // nothing was done
			fmt.Fprintf(h.env.Stdout, "  pid %d: its session is running again; not signalled\n", l.PID)
			continue
		}
		same := false
		for _, p := range table {
			if p.PID != l.PID || p.Born != l.Born || p.PPID != 1 || p.UID != h.uid || p.Zombie || p.Launchd || p.Unsure {
				continue
			}
			// The name AGAIN, from the live process: a shell that has since
			// exec'd a harness keeps its pid and its start time.
			// Not readable is not "no harness".
			t, ok := h.text(p.PID)
			same = ok && !tidySpared(p.Comm, t.Names)
		}
		if !same {
			h.log("not-signalled", l.Session, 0, fmt.Sprintf("pid %d: no longer the process that was listed", l.PID)) //nolint:errcheck // nothing was done
			fmt.Fprintf(h.env.Stdout, "  pid %d: no longer the process that was listed; not signalled\n", l.PID)
			continue
		}
		if err := h.signal(l.PID); err != nil {
			failed++
			fmt.Fprintf(h.env.Stdout, "  pid %d: %v\n", l.PID, err)
			continue
		}
		asked = append(asked, l)
	}
	still := asked
	for i := 0; i < 20 && len(still) > 0; i++ {
		h.env.sleep(100 * time.Millisecond)
		table, ok := h.procs()
		if !ok {
			break
		}
		procs := make([]tidyProc, 0, len(still))
		for _, l := range still {
			procs = append(procs, l.tidyProc)
		}
		left := map[int]bool{}
		for _, p := range tidyStill(procs, table) {
			left[p.PID] = true
		}
		var next []tidyLeft
		for _, l := range still {
			if left[l.PID] {
				next = append(next, l)
			}
		}
		still = next
	}
	fmt.Fprintf(h.env.Stdout, "asked %d process(es) to quit; %d still running after two seconds (never forced)\n", len(asked), len(still))
	for _, l := range still {
		fmt.Fprintf(h.env.Stdout, "  still running: pid %d %s\n", l.PID, l.Name)
	}
	if failed > 0 {
		return fmt.Errorf("%d could not be signalled", failed)
	}
	return nil
}
