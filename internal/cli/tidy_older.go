package cli

// A session that ended before tidy was switched on, or whose hooks wrote no
// record (D-300): where it ran, and whether the Claude process it ran in has
// gone. A record answers both; without one they are read from what the session
// itself left, and what cannot be told keeps the folder.
//
// WHY THIS IS NOT "OLD FOLDERS STAY, NEW ONES WILL GO". Measured on the machine
// this was built for, the day it was built: 401 folders, 27 GB, all from before
// it. Reading only the ledger tidy was typed in left 371 of them, 25 GB, with
// no row anybody had looked for; with every ledger read, one idle Claude
// process kept 152, 17 GB (mayHaveRun).

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

// tidyWhere is what a session's transcripts say of where it ran.
type tidyWhere struct {
	dirs  int
	first int64  // unix seconds of its earliest dated record
	lost  string // why not every ledger over its directories is known
}

// claudeDirs is where Claude Code keeps its state: the usual place, and the one
// this caller was given. A pass run from a session under another one read only
// that one's, and nothing there spoke for anybody else.
func (w *tidyWorld) claudeDirs() []string {
	usual := filepath.Join(w.h.home, ".claude")
	if dir := w.h.env.getenv("CLAUDE_CONFIG_DIR"); dir != "" && dir != usual {
		return []string{usual, dir}
	}
	return []string{usual}
}

// readTranscripts lists every session's transcript and returns the ledgers over
// the directories they ran in.
//
// ALL OF THEM, not only the ones whose folder is there: a lane's worktree is
// removed when it lands, so its own directory leads to nothing, and the ledger
// it was in is found through the sessions that ran in the main checkout. More
// ledgers read can only keep more: each may hold the row that says "live".
func (w *tidyWorld) readTranscripts(fail func(string, ...any)) map[string]bool {
	paths := map[string]bool{}
	var projects []string
	for _, c := range w.claudeDirs() {
		root := filepath.Join(c, "projects")
		ents, err := os.ReadDir(root)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			fail("Claude Code's transcripts could not be listed: %v", err)
		}
		for _, e := range ents {
			projects = append(projects, filepath.Join(root, e.Name()))
		}
	}
	type over struct {
		ledgers []string
		err     error
	}
	known := map[string]over{}
	for _, d := range projects {
		ents, err := os.ReadDir(d)
		if err != nil {
			if !errors.Is(err, fs.ErrNotExist) && !errors.Is(err, syscall.ENOTDIR) {
				fail("Claude Code's transcripts could not be listed: %v", err)
			}
			continue
		}
		for _, e := range ents {
			id, ok := strings.CutSuffix(e.Name(), ".jsonl")
			if !ok {
				continue
			}
			k, ok := tidyKey(id)
			if !ok {
				continue
			}
			p := filepath.Join(d, e.Name())
			// Two of one name: the newer speaks for when it was last written,
			// both for where it ran.
			if old, had := w.trans[k]; !had || tidyNewer(p, old) {
				w.trans[k] = p
			}
			w.numbered[tidyNumber(id)], w.numbered[tidyNumber(strings.ToLower(id))] = true, true
			at := w.where[k]
			got, err := transcriptPlaces(p, id)
			if err != nil {
				at.lost = "its session's transcript could not be read"
			}
			if got.Blind {
				at.lost = "its transcript does not say where its session ran"
			}
			at.dirs += len(got.Dirs)
			if got.First > 0 && (at.first == 0 || got.First < at.first) {
				at.first = got.First
			}
			for _, dir := range got.Dirs {
				o, had := known[dir]
				if !had {
					o.ledgers, o.err = tidyLedgersOver(dir)
					known[dir] = o
				}
				if o.err != nil {
					at.lost = "whether a ledger is over a directory its session ran in could not be told"
				}
				for _, l := range o.ledgers {
					paths[l] = true
				}
			}
			w.where[k] = at
		}
	}
	return paths
}

func tidyNewer(a, b string) bool {
	x, xerr := os.Stat(a)
	y, yerr := os.Stat(b)
	return xerr == nil && (yerr != nil || x.ModTime().After(y.ModTime()))
}

// tidyLedgersOver is every ledger at or above dir, found by looking and never
// by running git: hundreds of directories are asked about in one pass, and git
// would read each one's configuration. Each level is asked as the gate asks it
// (commonDirOf, bareLevel). A directory that is gone is asked from its deepest
// ancestor that is not.
//
// An error is "could not tell", for the caller to keep on; what was found is
// returned with it.
func tidyLedgersOver(dir string) (out []string, err error) {
	if !filepath.IsAbs(dir) {
		return nil, errors.New("not a whole path")
	}
	d, err := physicalLevelStart(dir)
	if err != nil {
		return nil, err
	}
	add := func(common string) {
		p := filepath.Join(common, ledgerName)
		if real, err := filepath.EvalSymlinks(common); err == nil {
			p = filepath.Join(real, ledgerName) // one ledger, one name
		}
		if _, lerr := os.Lstat(p); lerr == nil {
			out = append(out, p)
		} else if !tidyNone(lerr) {
			err = lerr
		}
	}
	for {
		entry := filepath.Join(d, ".git")
		if _, lerr := os.Lstat(entry); lerr == nil {
			if common, ok := commonDirOf(entry); ok {
				add(common)
			} else {
				err = fmt.Errorf("%s does not say where its repository is", entry)
			}
		} else if !tidyNone(lerr) {
			err = lerr
		}
		switch loc, kind, why := bareLevel(d); kind {
		case levelLedger:
			add(filepath.Dir(loc))
		case levelUnknown:
			err = errors.New(why)
		case levelSkip:
			err = fmt.Errorf("%s cannot be searched", d)
		}
		up := filepath.Dir(d)
		if up == d {
			return out, err
		}
		d = up
	}
}

// tidyNone: the error says there is nothing there, as against "could not look".
func tidyNone(err error) bool {
	return errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR)
}

// readRunning reads the list Claude Code keeps of its own running sessions,
// <config>/sessions/<pid>.json. It is the one thing that shows a session taken
// up again, where no ledger is, that has not yet written a word. Undocumented,
// so nothing may rest on its silence: an entry whose process is alive keeps that
// session's folder, and one that is missing leaves its process under every
// suspicion it was under before (mayHaveRun).
func (w *tidyWorld) readRunning() {
	for _, c := range w.claudeDirs() {
		dir := filepath.Join(c, "sessions")
		ents, _ := os.ReadDir(dir)
		for _, e := range ents {
			if filepath.Ext(e.Name()) != ".json" {
				continue
			}
			b, err := tidySmallFile(filepath.Join(dir, e.Name()))
			if err != nil {
				continue
			}
			var r struct {
				PID     int    `json:"pid"`
				Session string `json:"sessionId"`
			}
			if json.Unmarshal(b, &r) != nil || r.PID <= 0 {
				continue
			}
			if k, ok := tidyKey(r.Session); ok && w.alive(tidyProc{PID: r.PID}) {
				w.running[k], w.listed[r.PID] = r.PID, k
			}
		}
	}
}

// tidySmallFile is a plain file of a size a note about one session has.
func tidySmallFile(p string) ([]byte, error) {
	fi, err := os.Lstat(p)
	if err != nil {
		return nil, err
	}
	if !fi.Mode().IsRegular() || fi.Size() > 1<<20 {
		return nil, errors.New("not a small plain file")
	}
	return os.ReadFile(p)
}

const (
	// tidyClearSlack is how much older than this session's end another session
	// in the same process must be to prove the process was not this one's. At
	// /clear the two are written in the same second, in either order.
	tidyClearSlack = 60
	// tidyBornSlack is how long before a session's first sign its folder may
	// have been made: Claude Code makes it, then runs the start hooks, then
	// writes the first record (0.7 to 11 s, measured). The number ties the
	// folder to the session; this only says nothing made it long before.
	tidyBornSlack = 60
)

// olderGone: a folder whose session left no record. The number ties it, its
// birth must fall inside the session's life, every ledger over a directory it
// ran in must have been looked for, and the one thing no row says, whether the
// process went on under a new session (/clear), is ruled out from the Claude
// processes alive now.
func (w *tidyWorld) olderGone(key string, rows []tidyRow, in tidyInode, end int64) string {
	born := in.Born / 1e9
	if born >= w.cfg.Since {
		return "its session left no record, and it was made after tidy was switched on"
	}
	at, found := w.where[key]
	switch {
	case !found:
		return tidyNoTranscript
	case at.lost != "":
		return at.lost
	case at.dirs == 0:
		return "its transcript does not say where its session ran"
	}
	inside := false
	for _, r := range rows {
		// The row's `started` is when it LAST came to life: a session that
		// ended and was resumed has a folder hours older than its row (one of
		// 1.6 GB, measured). Its transcript still opens with its first day.
		from := r.Started
		if at.first > 0 {
			from = min(from, at.first)
		}
		if born >= from-tidyBornSlack && born <= r.Ended {
			inside = true
		}
	}
	if !inside {
		return "it was not made during its session"
	}
	for _, p := range w.table {
		if p.UID != w.h.uid || p.Zombie || p.Born/1e6 > end {
			continue
		}
		t := w.texts[p.PID]
		if m, _ := harnessMatch(append([]string{}, t.Names...)); !m && filepath.Base(p.Comm) != "claude" {
			continue
		}
		if why := w.mayHaveRun(p, rows, end); why != "" {
			return why
		}
	}
	return ""
}

// mayHaveRun: could p, a Claude process as old as the session, be the one it
// ran in? The ledger is asked before the working directory is.
//
// THE ROW NAMES A PROCESS, the last one whose start hook registered the session
// (sessions.pid: bye clears session_procs and leaves it). That one still
// running is a /clear, wherever it now sits.
//
// ANOTHER ONE may still be it: a session open in two terminals, whose second
// left first. That process went on under a new session, which its start hook
// registered to it in the same ledger. So a process that sits IN the session's
// directory counts against it, and so does one that sits ABOVE it and has a
// live session registered to it. What does not count is a process above it when
// three things are said: the row names another process, no live session in any
// ledger is registered to this one, and Claude Code's own list has it running
// another session. One idle Claude session opened in the directory all the
// repositories are in was "near" every lane of every one, and kept 152 folders,
// 17 GB. Where the row names no process (32 of 552 did not), or the list does
// not name this one, it counts as before: a session open in two terminals up
// there, whose second went into a repository, compacted and left, is ended by
// that one and still runs in the first (the Fable read, 3).
func (w *tidyWorld) mayHaveRun(p tidyProcRow, rows []tidyRow, end int64) string {
	for _, r := range rows {
		if r.PID == p.PID {
			return fmt.Sprintf("the Claude process its session ran in is still running (%d)", p.PID)
		}
	}
	another, named := w.registered(p, end)
	if another {
		return ""
	}
	cwd := w.open.Cwd[p.PID]
	near := cwd == ""
	for _, r := range rows {
		above := cwd != "/" && tidyWithin(r.Worktree, cwd)
		near = near || tidyWithin(cwd, r.Worktree) || above && (named || r.PID == 0 || w.listed[p.PID] == "")
	}
	if near {
		return fmt.Sprintf("a running Claude process (%d) may be the one its session ran in", p.PID)
	}
	return ""
}

// registered asks the ledgers about p. another: it was already running a
// different session, by a margin, when this one ended. named: some live session
// is registered to it.
func (w *tidyWorld) registered(p tidyProcRow, end int64) (another, named bool) {
	for _, l := range w.ledgers {
		for _, s := range l.Sessions {
			if s.Ended != 0 {
				continue
			}
			for _, r := range l.Procs[s.ID] {
				if r.PID == p.PID && r.Born == p.Born {
					named = true
					another = another || s.Started < end-tidyClearSlack
				}
			}
		}
	}
	return another, named
}
