package cli

// A finished session's scratch folder: may it go (D-300)?
//
// ONE VERDICT, ASKED TWICE. tidyWorld is everything that has a say, read once
// per pass; verdict answers for one folder with the first reason to KEEP it, or
// "" when none was found. It is asked before the folder is set aside, asked
// again from fresh readings after it was moved, and asked again before it is
// deleted an hour or more later. Nothing else in this file decides anything.
//
// DELETION IS THREE RENAMES AND A REMOVE. s/<n> -> aside/<id>/tree (reversible,
// one step, the session gets it back), then aside -> trash/ (the decision, under
// the lock hello waits for), then the remove, which can take seconds and may be
// killed: what it leaves in trash/ is judged again by the next pass.

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/JsizzleR/buddy-system/internal/fence"
	"github.com/JsizzleR/buddy-system/internal/store"
)

// tidyInode is one file as lstat gives it. Newest is the latest of its change,
// modification and birth times: 26% of the files measured carried a
// modification time copied from somewhere else (rsync -a, cp -p, tar), so a
// copy made a minute ago read as months old.
type tidyInode struct {
	Dev                 int64
	Ino                 uint64
	UID                 int
	Mode                uint32
	Born, Mtime, Newest int64 // nanoseconds
	Bytes               int64
	Dir                 bool
}

// tidyOpenFiles is what lsof said.
type tidyOpenFiles struct {
	Cwd   map[int]string
	Paths []tidyOpen
	Socks []tidySock
}

type tidyOpen struct {
	PID  int
	Path string
}

type tidySock struct {
	PID               int
	Dev, Name, State  string // Dev is a unix socket's own address, Name what it is or whom it is connected to
	Internet, Listens bool
}

// parseLsof reads `lsof -F pfdnPT`: a p line opens a process, an f line a file,
// and the lines after it describe that file.
func parseLsof(out string) tidyOpenFiles {
	o := tidyOpenFiles{Cwd: map[int]string{}}
	pid, fd := 0, ""
	var dev, name, proto, state string
	flush := func() {
		if pid != 0 && fd != "" {
			switch {
			case fd == "cwd":
				o.Cwd[pid] = name
				o.Paths = append(o.Paths, tidyOpen{pid, name})
			case proto != "":
				o.Socks = append(o.Socks, tidySock{PID: pid, Name: name, State: state, Internet: true, Listens: state == "LISTEN" || (proto == "UDP" && !strings.Contains(name, "->"))})
			case strings.HasPrefix(name, "/"):
				o.Paths = append(o.Paths, tidyOpen{pid, name})
				if strings.HasPrefix(dev, "0x") {
					// A unix socket with a path is one that was bound: a server.
					o.Socks = append(o.Socks, tidySock{PID: pid, Dev: dev, Name: name, Listens: true})
				}
			case strings.HasPrefix(name, "->0x"):
				o.Socks = append(o.Socks, tidySock{PID: pid, Dev: dev, Name: name})
			}
		}
		fd, dev, name, proto, state = "", "", "", "", ""
	}
	for _, ln := range strings.Split(out, "\n") {
		if ln == "" {
			continue
		}
		v := ln[1:]
		switch ln[0] {
		case 'p':
			flush()
			pid, _ = strconv.Atoi(v)
		case 'f':
			flush()
			fd = v
		case 'd':
			dev = v
		case 'n':
			name = tidyLsofName(v)
		case 'P':
			proto = v
		case 'T':
			if s, ok := strings.CutPrefix(v, "ST="); ok {
				state = s
			}
		}
	}
	flush()
	return o
}

// tidyLsofName is a name as the file system has it. lsof writes a byte that is
// not printable ASCII as \xNN, and names a unix socket as it was bound: under
// /tmp, which is a link. Compared as printed, neither was ever found inside
// anything, and "nobody holds it" passed unmade.
func tidyLsofName(s string) string {
	for i := 0; i+3 < len(s); i++ {
		if s[i] != '\\' || s[i+1] != 'x' {
			continue
		}
		if b, err := strconv.ParseUint(s[i+2:i+4], 16, 8); err == nil {
			s = s[:i] + string([]byte{byte(b)}) + s[i+4:]
		}
	}
	for _, d := range []string{"/tmp", "/var"} {
		if tidyWithin(s, d) {
			return "/private" + s
		}
	}
	return s
}

// tidyWorld is every reading a verdict rests on, taken together.
type tidyWorld struct {
	h    tidyHost
	cfg  tidyConfig
	now  time.Time
	boot string
	mono int64
	// blind is why nothing at all may go: a reading that covers every folder
	// could not be made.
	blind string
	// sizes: what stays is measured too. A list owes that; the automatic pass
	// would read a quarter of a million files an hour to throw it away.
	sizes bool

	ledgers map[string]store.TidyLedger
	gone    map[string]bool // named by a record, and no longer there
	repos   map[string]bool // git directories of the ledgers read
	rows    map[string][]tidyRow
	records map[string]tidyRecord
	unsure  map[string]bool
	byPath  map[string][]string // scratchpad -> keys
	byNum   map[string][]string // older folders: the number an id gives -> keys

	names []tidyNamed
	table []tidyProcRow
	texts map[int]tidyProcText
	open  tidyOpenFiles
	trans map[string]string // key -> its transcript
	// What its transcript says of where it ran: for a session with no record.
	where map[string]tidyWhere
	// numbered: the folder numbers of sessions that have a transcript.
	numbered map[string]bool
	running  map[string]int // key -> the live process Claude Code lists it under
	listed   map[int]string // and the other way round
}

type tidyRow struct {
	store.TidySession
	Ledger string
}

type tidyNamed struct{ what, text string }

// tidyNumber is the folder number Claude Code gives a session: the first eight
// bytes of the SHA-256 of its id, as a number, modulo 10^12. Not documented:
// measured on 201 of 201 folders whose session is known (170 by the id as
// written, 31 by the id in lower case). It ties a folder made before
// `tidy init`, and only that: a newer one is tied by the path Claude Code gave.
func tidyNumber(id string) string {
	sum := sha256.Sum256([]byte(id))
	return fmt.Sprintf("%012d", binary.BigEndian.Uint64(sum[:8])%1_000_000_000_000)
}

// look takes every reading. It never fails: what it could not read is in blind.
func (h tidyHost) look(cfg tidyConfig) *tidyWorld {
	w := &tidyWorld{h: h, cfg: cfg, now: h.now(),
		ledgers: map[string]store.TidyLedger{}, gone: map[string]bool{}, repos: map[string]bool{},
		rows: map[string][]tidyRow{}, records: map[string]tidyRecord{}, unsure: map[string]bool{},
		byPath: map[string][]string{}, byNum: map[string][]string{}, texts: map[int]tidyProcText{},
		trans: map[string]string{}, where: map[string]tidyWhere{}, numbered: map[string]bool{}, running: map[string]int{}, listed: map[int]string{}}
	fail := func(f string, a ...any) {
		if w.blind == "" {
			w.blind = fmt.Sprintf(f, a...)
		}
	}
	var ok bool
	if w.boot, w.mono, ok = h.clock(); !ok {
		fail("this boot's clock could not be read")
	}
	w.readRecords(fail)
	w.readLedgers(w.readTranscripts(fail), fail)
	w.readNotes(fail)
	if w.table, ok = h.procs(); !ok {
		fail("the process table could not be read")
	}
	for _, p := range w.table {
		if p.UID == h.uid && !p.Zombie {
			if t, ok := h.text(p.PID); ok {
				w.texts[p.PID] = t
			}
		}
	}
	w.readRunning()
	var err error
	if w.open, err = h.open(); err != nil {
		fail("%v", err)
	}
	return w
}

func (w *tidyWorld) readRecords(fail func(string, ...any)) {
	ents, err := os.ReadDir(filepath.Join(w.h.dir, "sessions"))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		fail("the session records could not be listed: %v", err)
	}
	for _, e := range ents {
		if k, ok := strings.CutSuffix(e.Name(), ".unsure"); ok {
			w.unsure[k] = true
			continue
		}
		k, ok := strings.CutSuffix(e.Name(), ".json")
		if !ok {
			continue
		}
		r, err := w.h.readRecord(k)
		if err != nil {
			w.unsure[k] = true
			continue
		}
		w.records[k] = r
		if r.Scratch != "" {
			w.byPath[r.Scratch] = append(w.byPath[r.Scratch], k)
		}
	}
}

// readLedgers reads every ledger any record names, every one over a directory a
// session ran in (paths, from readTranscripts), every fleet's, the home
// directory's own and the one tidy was typed in. One that exists and cannot be
// read leaves tidy blind: the row that says "live" may be the one in it.
func (w *tidyWorld) readLedgers(paths map[string]bool, fail func(string, ...any)) {
	for _, r := range w.records {
		for _, l := range r.Ledgers {
			paths[l] = true
		}
	}
	// Listed, never globbed, here and below: a glob answers a directory it could
	// not read, or a name with a bracket in it, with "nothing there".
	fleets, err := os.ReadDir(filepath.Join(w.h.home, fleetHomeRel))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		fail("the fleet ledgers could not be listed: %v", err)
	}
	for _, e := range fleets {
		paths[filepath.Join(w.h.home, fleetHomeRel, e.Name(), ledgerName)] = true
	}
	paths[filepath.Join(w.h.home, ".git", ledgerName)] = true
	if rc, err := discoverRepo(w.h.env.Cwd); err == nil && rc.ledger != "" {
		if _, err := os.Lstat(rc.ledger); err == nil {
			paths[rc.ledger] = true
		}
	}
	for p := range paths {
		l, err := store.ReadTidyLedger(p, "", w.now.Add(-24*time.Hour))
		if errors.Is(err, store.ErrNoTidyLedger) {
			w.gone[p] = true
			continue
		}
		if err != nil {
			fail("the ledger %s could not be read: %v", p, err)
			continue
		}
		w.ledgers[p] = l
		if filepath.Base(filepath.Dir(p)) == ".git" || filepath.Ext(filepath.Dir(p)) == ".git" {
			w.repos[filepath.Dir(p)] = true
		}
		for _, s := range l.Sessions {
			k, ok := tidyKey(s.ID)
			if !ok {
				continue
			}
			w.rows[k] = append(w.rows[k], tidyRow{s, p})
			for _, n := range []string{tidyNumber(s.ID), tidyNumber(strings.ToLower(s.ID))} {
				if !contains(w.byNum[n], k) {
					w.byNum[n] = append(w.byNum[n], k)
				}
			}
		}
		for _, t := range l.Texts {
			w.names = append(w.names, tidyNamed{t.Kind, strings.ToLower(t.Text)})
		}
	}
}

func contains(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}

// tidyNoteDirs are where this project's coordinators keep briefs, results and
// message bodies: a successor told to read its predecessor's files is told
// there. Text files of a sane size, three levels deep.
var tidyNoteDirs = []string{"briefs", "work", "msgs"}

// tidyNoteMax is the largest note read. A longer one is not read in part: what
// it says after that is what nobody would have looked at.
const tidyNoteMax = 64 << 20

func (w *tidyWorld) readNotes(fail func(string, ...any)) {
	for _, d := range tidyNoteDirs {
		root := filepath.Join(w.h.home, ".buddy", d)
		// WalkDir does not enter a link, its root included: a briefs directory
		// kept elsewhere would have been read as an empty one.
		if real, err := filepath.EvalSymlinks(root); err == nil {
			root = real
		} else if !errors.Is(err, fs.ErrNotExist) {
			fail("the notes in %s could not be read: %v", root, err)
			continue
		}
		err := filepath.WalkDir(root, func(p string, e fs.DirEntry, err error) error {
			if err != nil {
				if errors.Is(err, fs.ErrNotExist) {
					return nil
				}
				return err
			}
			rel, _ := filepath.Rel(root, p)
			if e.IsDir() {
				if strings.Count(rel, "/") >= 3 {
					return fs.SkipDir
				}
				return nil
			}
			if ext := strings.ToLower(filepath.Ext(p)); ext != ".md" && ext != ".txt" {
				return nil
			}
			fi, err := os.Stat(p) // through a link: a brief may be one
			if errors.Is(err, fs.ErrNotExist) || (err == nil && !fi.Mode().IsRegular()) {
				return nil
			}
			if err != nil {
				return err
			}
			if fi.Size() > tidyNoteMax {
				return fmt.Errorf("%s is %s, more than is read", p, tidySize(fi.Size()))
			}
			b, err := os.ReadFile(p)
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			if err != nil {
				return err
			}
			w.names = append(w.names, tidyNamed{"the note " + p, strings.ToLower(string(b))})
			return nil
		})
		if err != nil {
			fail("the notes in %s could not be read: %v", root, err)
		}
	}
}

// tidyFolder is one scratch folder and what became of the question.
type tidyFolder struct {
	Path    string // where it is now
	From    string // …/s/<n>, where it belongs
	Num     string
	Key     string
	Session string
	Label   string
	Ended   int64
	Bytes   int64
	Aside   *tidyAside
	Ino     uint64 // which directory was judged, whatever its path
	Born    int64
	Keep    string // why it stays; "" when it may go
	// Untied: no session could be named for it, so nothing about it is proved.
	Untied bool
	// Wanted: it lies aside, and a check that was made says it should not.
	Wanted bool
}

// folders is every folder in s/, judged.
func (w *tidyWorld) folders() ([]tidyFolder, error) {
	root := filepath.Join(w.h.tmp, "s")
	// The root itself must be the plain directory of this user it always is: a
	// link here would send every path below it somewhere else.
	for _, d := range []string{w.h.tmp, root} {
		in, err := tidyStat(d)
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		if !in.Dir || in.UID != w.h.uid {
			return nil, fmt.Errorf("%s is not a directory of this user's", d)
		}
	}
	ents, err := os.ReadDir(root)
	if err != nil {
		return nil, err
	}
	var out []tidyFolder
	for _, e := range ents {
		if !tidyScratchNumber.MatchString(e.Name()) {
			continue
		}
		p := filepath.Join(root, e.Name())
		f := tidyFolder{Path: p, From: p, Num: e.Name()}
		w.judge(&f)
		out = append(out, f)
	}
	return out, nil
}

// tie names the one session a folder belongs to.
func (w *tidyWorld) tie(f *tidyFolder) string {
	keys := w.byPath[filepath.Join(f.From, "scratchpad")]
	recorded := len(keys) > 0
	if !recorded {
		keys = w.byNum[f.Num]
	}
	switch {
	case len(keys) == 0 && w.numbered[f.Num]:
		f.Untied = true
		return "its session ran where no ledger is, so nothing says whether it has ended"
	case len(keys) == 0:
		f.Untied = true
		return "no ledger and no transcript here knows whose it is"
	case len(keys) > 1:
		f.Untied = true
		return "more than one session could own it"
	}
	f.Key = keys[0]
	rows := w.rows[f.Key]
	if recorded {
		f.Session = w.records[f.Key].Session
	} else if len(rows) > 0 {
		f.Session = rows[0].ID
	}
	for _, r := range rows {
		f.Label = r.Label
		if r.Ended > f.Ended {
			f.Ended = r.Ended
		}
	}
	return ""
}

func (w *tidyWorld) judge(f *tidyFolder) {
	in, err := tidyStat(f.Path)
	switch {
	case err != nil:
		f.Keep = fmt.Sprintf("it could not be looked at: %v", err)
		return
	case !in.Dir || in.UID != w.h.uid:
		f.Keep = "it is not a plain directory of this user's"
		return
	case f.Aside != nil && (in.Ino != f.Aside.Ino || in.Born != f.Aside.Born):
		// A move keeps both, so this is not what was judged before it.
		f.Keep = "it is not the folder that was judged: something else stood in its place when it was moved"
		return
	}
	f.Ino, f.Born = in.Ino, in.Born
	f.Keep = w.verdict(f, in)
	if w.sizes && f.Bytes == 0 {
		if t, err := tidyWalk(f.Path, in); err == nil {
			f.Bytes = t.bytes
		}
	}
}

// verdict is the whole decision, cheapest evidence first. Each arm returns the
// reason to KEEP; reaching the end is the only way a folder may go.
func (w *tidyWorld) verdict(f *tidyFolder, in tidyInode) string {
	if why := w.tie(f); why != "" {
		return why
	}
	if w.blind != "" {
		return "nothing is cleared while a check cannot be made: " + w.blind
	}
	rec, recorded := w.records[f.Key]
	if w.unsure[f.Key] {
		return "a note about its session was lost or does not parse"
	}

	// 1. THE SESSION HAS ENDED, in every ledger that knows it.
	rows := w.rows[f.Key]
	if len(rows) == 0 {
		return "no ledger knows its session"
	}
	proved := false
	for _, r := range rows {
		if store.Fold(r.ID) != f.Key {
			return "its session's id is not the one recorded"
		}
		if r.Ended == 0 {
			return "its session has not ended"
		}
		for _, p := range w.ledgers[r.Ledger].Procs[r.ID] {
			if w.h.env.procAlive(p) {
				return fmt.Sprintf("its session is registered to a running process (%d)", p.PID)
			}
		}
		if tidyWithin(r.Ledger, f.From) {
			return "a ledger its session was in lies in it" // why it is asked now: below
		}
		proved = proved || !w.copied(r)
	}
	if !proved {
		return "only a copy of its ledger says that it has ended"
	}
	if pid := w.running[f.Key]; pid != 0 {
		return fmt.Sprintf("Claude Code lists its session as running (%d)", pid)
	}
	for _, l := range rec.Ledgers {
		if w.gone[l] {
			return "a ledger its session was in is gone"
		}
		if tidyWithin(l, f.From) {
			// Asked before it moves: moved with the folder, it would be gone,
			// and the folder would go aside and come back at every pass.
			return "a ledger its session was in lies in it"
		}
	}
	if f.Aside == nil {
		if _, err := os.Lstat(w.h.asideDir(f.Key)); !errors.Is(err, fs.ErrNotExist) {
			return "an earlier copy of it still lies aside"
		}
	}
	end := f.Ended

	// 2. LONG ENOUGH AGO, on both clocks where both are known.
	if over := w.now.Unix() - end; over < int64(w.cfg.grace().Seconds()) {
		return fmt.Sprintf("its session ended only %s ago", age(w.now, time.Unix(end, 0)))
	}
	if recorded && rec.EndBoot == w.boot && rec.EndMono > 0 && w.mono-rec.EndMono < int64(w.cfg.grace()) {
		return "its session ended only a short while ago by the clock that is never set"
	}

	// 3. IT HAS NOT STARTED AGAIN, and the process it ran in has gone.
	if recorded {
		if why := w.recordedGone(rec, in, f, end); why != "" {
			return why
		}
	} else if why := w.olderGone(f.Key, rows, in, end); why != "" {
		return why
	}
	if why := w.transcriptQuiet(f.Key, rec.Transcript, end); why != "" {
		return why
	}

	// 4. NOBODY NAMES IT, HOLDS IT OR WAS TOLD TO KEEP IT.
	for _, k := range w.cfg.Keep {
		if tidyWithin(k, f.From) || tidyWithin(f.From, k) {
			return "you asked to keep it (--keep)"
		}
	}
	id := strings.ToLower(f.Session)
	for _, n := range w.names {
		if strings.Contains(n.text, f.Num) || strings.Contains(n.text, id) {
			return "named in " + n.what
		}
	}
	// Its life began when its folder was made, or at its record's first start:
	// a row's `started` is written anew each time an ended session comes back,
	// and an orphan of its first hours would then have been nobody's.
	from := in.Born / 1e9
	if rec.First > 0 {
		from = min(from, rec.First)
	}
	for _, r := range rows {
		from = min(from, r.Started)
	}
	if why := w.used(f, rows, from, end); why != "" {
		return why
	}

	// 5. WHAT IS IN IT: still for as long, on this disk, and no work that is
	// nowhere else.
	t, err := tidyWalk(f.Path, in)
	if err != nil {
		return fmt.Sprintf("it could not be read through: %v", err)
	}
	f.Bytes = t.bytes
	if t.mount != "" {
		return "another disk is mounted in it"
	}
	if t.foreign != "" {
		return "it holds a file of another user's"
	}
	if quiet := w.now.UnixNano() - t.newest; quiet < int64(w.cfg.grace()) {
		return fmt.Sprintf("something in it changed %s ago", age(w.now, time.Unix(0, t.newest)))
	}
	for _, g := range t.repos {
		if why := w.repoSafe(g, f, rows); why != "" {
			rel, _ := filepath.Rel(f.Path, g)
			return "the git repository in it (" + rel + ") " + why
		}
	}
	return ""
}

// unrecorded: the ledger knows of a life of this session that its record does not.
// Nothing is recorded while tidy is off, so a session resumed then and left by a
// /clear read as over since its first end, with its process still at work and its
// old watcher's name on the record (the final Fable read).
func (w *tidyWorld) unrecorded(rec tidyRecord, rows []tidyRow) string {
	// A session that ran already when tidy was switched on has a record of its
	// turns' ends and no start: what is known of it ends with its end.
	known := rec.Started
	if known == 0 {
		known = rec.EndWall
	}
	for _, r := range rows {
		if r.Started > known+tidyStartSlack {
			return "its session started once more than was recorded"
		}
		for _, p := range w.table {
			// One born after the end only has its number.
			if r.PID > 0 && p.PID == r.PID && p.Born/1e6 <= r.Ended && !p.Zombie && tidyForeign(p.Comm, w.texts[p.PID].Names) {
				return fmt.Sprintf("the Claude process its ledger row names is still running (%d)", p.PID)
			}
		}
	}
	return ""
}

// tidyStartSlack is how much later than the record a row may say that a session
// started. One hello writes both, the record first.
const tidyStartSlack = 60

// recordedGone: a session whose hooks wrote a record.
func (w *tidyWorld) recordedGone(rec tidyRecord, in tidyInode, f *tidyFolder, end int64) string {
	if rec.Started >= end {
		return "its session started again after it ended"
	}
	if why := w.unrecorded(rec, w.rows[f.Key]); why != "" {
		return why
	}
	if f.Aside == nil && rec.ScratchIno == 0 {
		return "its session's start did not say which folder it was given"
	}
	if f.Aside == nil && (rec.ScratchIno != in.Ino || rec.ScratchBorn != in.Born) {
		return "it is not the folder its session was given: something made a new one there"
	}
	if len(rec.Harness) == 0 {
		return "which Claude process its session ran in was never recorded"
	}
	if rec.Boot == "" {
		return "its record names no boot"
	}
	if rec.Boot != w.boot {
		// Nothing of another boot is running. Asked before the scans are: a
		// session cut off in its first turn has none, and would stay for good.
		return ""
	}
	if rec.Scans == 0 {
		return "the processes its session started were never looked at"
	}
	if rec.Overflow {
		return "its session started more processes than were recorded"
	}
	for _, p := range rec.Harness {
		if p.Born == 0 {
			return "when its Claude process started was never recorded"
		}
		if w.alive(p) {
			return fmt.Sprintf("the Claude process it ran in is still running (%d)", p.PID)
		}
	}
	for _, p := range rec.Procs {
		if w.alive(p) {
			return fmt.Sprintf("a process its session started is still running (%d, %s)", p.PID, p.Name)
		}
	}
	return ""
}

func (w *tidyWorld) alive(p tidyProc) bool {
	for _, q := range w.table {
		if q.PID == p.PID && !q.Zombie && (p.Born == 0 || q.Born == p.Born) {
			return true
		}
	}
	return false
}

const tidyNoTranscript = "its session's transcript was not found, so whether it went on is not known"

// transcriptQuiet: the session's own transcript was not written after it ended.
// Only its date is read. It is what betrays a session resumed where no ledger
// saw it. A second of slack: the end is stored in whole seconds, and 24 of 27
// transcripts measured were up to 0.9 s newer than it.
func (w *tidyWorld) transcriptQuiet(key, path string, end int64) string {
	// Both, where they differ: resumed from another directory it writes a second
	// file of the same name, and the record names the first.
	n := 0
	for _, p := range []string{path, w.trans[key]} {
		if p == "" {
			continue
		}
		n++
		fi, err := os.Stat(p)
		if err != nil {
			return "its session's transcript could not be looked at"
		}
		if fi.ModTime().Unix() > end+1 {
			return "its session's transcript was written after it ended"
		}
	}
	if n == 0 {
		return tidyNoTranscript
	}
	return ""
}

// used: some process holds it, names it, or belongs to its session.
func (w *tidyWorld) used(f *tidyFolder, rows []tidyRow, from, end int64) string {
	for _, o := range w.open.Paths {
		// Both names: the kernel answers with where a file is NOW, so one held
		// across the move is reported under aside/ (the Fable read, 9).
		if tidyWithin(o.Path, f.Path) || tidyWithin(o.Path, f.From) {
			return fmt.Sprintf("a process has a file or its working directory in it (%d)", o.PID)
		}
	}
	for pid, t := range w.texts {
		if pid == w.h.self {
			continue
		}
		if tidyEnvIs(t.Env, f.Session) {
			return fmt.Sprintf("a process of its session is still running (%d)", pid)
		}
		for _, list := range [][]string{t.Args, t.Env} {
			for _, s := range list {
				if f.named(s) {
					return fmt.Sprintf("a running process names it (%d)", pid)
				}
			}
		}
	}
	return w.strayOf(rows, from, end)
}

// strayOf: an orphan nothing ties to any session. Apple's own shells withhold
// their environment, so `nohup sh job.sh &` cannot say whose it is, and its
// next temporary file may be in this folder. It counts against every session
// that was alive when it started, unless a child of its own or its working
// directory ties it to another one.
func (w *tidyWorld) strayOf(rows []tidyRow, from, end int64) string {
	for _, p := range w.table {
		if p.PPID != 1 || p.UID != w.h.uid || p.Zombie || p.Launchd || tidyForeign(p.Comm, w.texts[p.PID].Names) {
			continue
		}
		if w.texts[p.PID].EnvKnown {
			continue // it says whose it is, and used() has asked
		}
		if born := p.Born / 1e6; born < from-5 || born > end || w.elsewhere(p, rows) {
			continue
		}
		return fmt.Sprintf("a process nobody can place started while its session ran and is still running (%d, %s)", p.PID, tidyName(p.Comm))
	}
	return ""
}

// elsewhere: the orphan is shown to be another session's.
func (w *tidyWorld) elsewhere(p tidyProcRow, rows []tidyRow) bool {
	for _, q := range w.table {
		if q.PPID == p.PID && w.texts[q.PID].EnvKnown {
			for _, e := range w.texts[q.PID].Env {
				if strings.HasPrefix(e, tidyEnvSession) {
					return true // used() has asked that child whether it is this session's
				}
			}
		}
	}
	cwd := w.open.Cwd[p.PID]
	if cwd == "" || cwd == "/" {
		return false
	}
	for _, r := range rows {
		if tidyWithin(cwd, r.Worktree) {
			return false
		}
	}
	born := p.Born / 1e6
	for _, others := range w.rows {
		for _, r := range others {
			if r.Worktree != "" && r.Worktree != "/" && r.Worktree != w.h.home && tidyWithin(cwd, r.Worktree) &&
				born >= r.Started-5 && (r.Ended == 0 || born <= r.Ended) {
				return true
			}
		}
	}
	return false
}

// --- what is inside --------------------------------------------------------

type tidyTree struct {
	bytes  int64
	files  int
	newest int64
	mount  string
	// foreign: something in it is not its owner's. A directory's owner may
	// delete another user's file in it, and lsof does not list who holds it.
	foreign string
	repos   []string // git directories, and .git files
}

// tidyWalk reads a whole tree by lstat: never through a link. The root's own
// change time is left out, because setting it aside changes that and nothing
// else.
func tidyWalk(root string, top tidyInode) (tidyTree, error) {
	var t tidyTree
	err := filepath.WalkDir(root, func(p string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		in, err := tidyStat(p)
		if err != nil {
			return err
		}
		if in.Dev != top.Dev {
			t.mount = p
			return fs.SkipAll
		}
		if in.UID != top.UID && t.foreign == "" {
			t.foreign = p
		}
		t.bytes += in.Bytes
		t.files++
		n := in.Newest
		if p == root {
			n = in.Mtime
		}
		if n > t.newest {
			t.newest = n
		}
		switch {
		case in.Dir && tidyIsRepo(p):
			t.repos = append(t.repos, p)
		case !in.Dir && e.Name() == ".git":
			t.repos = append(t.repos, p)
		}
		return nil
	})
	return t, err
}

// tidyIsRepo knows a git directory by what is in it, not by its name: 85 bare
// ones lay in the folders measured, none called .git.
func tidyIsRepo(dir string) bool {
	if _, err := os.Lstat(filepath.Join(dir, "HEAD")); err != nil {
		return false
	}
	for _, n := range []string{"objects", "refs"} {
		if fi, err := os.Stat(filepath.Join(dir, n)); err != nil || !fi.IsDir() {
			return false
		}
	}
	return true
}

// repoSafe: nothing in the git directory g is the only copy of anything a git
// repository exists to keep. Uncommitted edits are not asked about: the
// operator was told they go, and nearly all are a test's mutations.
func (w *tidyWorld) repoSafe(g string, f *tidyFolder, rows []tidyRow) string {
	in, err := tidyStat(g)
	if err != nil {
		return "could not be looked at"
	}
	if !in.Dir {
		return gitFileSafe(g, f)
	}
	own := w.ownRepos(rows)
	if len(own) == 0 {
		return "cannot be compared: its session's own repository was not found"
	}
	if tidyReftable(g) {
		return "keeps its refs in a form this does not read"
	}
	// A repository somewhere else that borrows this one's objects would be
	// broken by its going. Only the ones buddy knows can be asked.
	for r := range w.repos {
		b, err := os.ReadFile(filepath.Join(r, "objects", "info", "alternates"))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil || f.named(string(b)) || f.lends(filepath.Join(r, "objects"), string(b)) {
			return "may be lending its objects to another repository"
		}
	}
	// A worktree elsewhere that points back here lives on this repository. One
	// that does not is a copy's leftover: rsync copies .git/worktrees too.
	links, err := tidyEntries(filepath.Join(g, "worktrees"), "gitdir")
	if err != nil {
		return "has worktrees that could not be listed"
	}
	for _, l := range links {
		b, err := os.ReadFile(l)
		if err != nil {
			return "has a worktree that could not be read"
		}
		there := strings.TrimSpace(string(b))
		if !filepath.IsAbs(there) {
			there = filepath.Join(filepath.Dir(l), there) // git worktree add --relative-paths
		}
		if tidyWithin(there, f.Path) || tidyWithin(there, f.From) {
			continue
		}
		back, err := os.ReadFile(there)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if at, ok := strings.CutPrefix(strings.TrimSpace(string(back)), "gitdir: "); ok && !filepath.IsAbs(at) {
			back = []byte(filepath.Join(filepath.Dir(there), at))
		}
		if err != nil || f.named(string(back)) {
			return "has a worktree outside this folder"
		}
	}
	// A ledger in it that a session not yet over is registered in.
	for p, l := range w.ledgers {
		if !tidyWithin(p, g) {
			continue
		}
		for _, s := range l.Sessions {
			k, _ := tidyKey(s.ID)
			for _, row := range w.rows[k] {
				if row.Ended == 0 {
					return "holds a ledger a live session uses"
				}
			}
		}
	}
	for _, o := range own {
		if why := tidyCommitsElsewhere(g, o); why != "" {
			return why
		}
	}
	return ""
}

// tidyReftable: refs and reflogs in git's newer format are one binary table, HEAD
// is a stub and logs/ is not there. What is read here as files would then be
// found empty, and every check on it passed without being made.
func tidyReftable(gitDir string) bool {
	_, err := os.Lstat(filepath.Join(gitDir, "reftable"))
	return !tidyNone(err)
}

// tidyEntries is <dir>/<each>/<name> for those that have one; no dir is none.
func tidyEntries(dir, name string) ([]string, error) {
	ents, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	var out []string
	for _, e := range ents {
		p := filepath.Join(dir, e.Name(), name)
		if _, err := os.Lstat(p); err == nil {
			out = append(out, p)
		} else if !errors.Is(err, fs.ErrNotExist) && !errors.Is(err, syscall.ENOTDIR) {
			return nil, err
		}
	}
	return out, nil
}

// gitFileSafe: g is a .git FILE, which says where the repository is. A real
// linked worktree's repository points back at it, and `git worktree remove` is
// what removes one. A COPY of a worktree (rsync -a, the usual way a session
// makes a tree to break) carries the same file, and the repository still points
// at the original: nothing git keeps is in the copy.
func gitFileSafe(g string, f *tidyFolder) string {
	b, err := os.ReadFile(g)
	if err != nil {
		return "could not be read"
	}
	at, ok := strings.CutPrefix(strings.TrimSpace(string(b)), "gitdir: ")
	if !ok {
		return "could not be read"
	}
	if !filepath.IsAbs(at) {
		at = filepath.Join(filepath.Dir(g), at)
	}
	if tidyWithin(at, f.From) || tidyWithin(at, f.Path) {
		return "" // its repository is in here too, and is asked for itself
	}
	if _, err := os.Lstat(at); errors.Is(err, fs.ErrNotExist) {
		return "" // there is no repository behind it any more
	}
	back, err := os.ReadFile(filepath.Join(at, "gitdir"))
	if errors.Is(err, fs.ErrNotExist) {
		return "is the working tree of a repository kept elsewhere"
	}
	if err != nil {
		return "could not be compared with the repository it belongs to"
	}
	if s := strings.TrimSpace(string(back)); !filepath.IsAbs(s) {
		back = []byte(filepath.Join(at, s))
	}
	if f.named(string(back)) {
		return "is a worktree of another one: `git worktree remove` is what removes it"
	}
	return ""
}

// named says text has a path into this folder in it, under either spelling of
// the temporary root and wherever the folder now is.
func (f *tidyFolder) named(text string) bool {
	root := filepath.Base(filepath.Dir(filepath.Dir(f.From))) // claude-<uid>
	return strings.Contains(text, filepath.Join(root, "s", f.Num)) || strings.Contains(text, f.Path)
}

// lends: a line of an alternates file leads into the folder. git reads a relative
// one from the objects directory it stands in, and such a line spells neither
// the folder's place nor the one it lies aside in (Codex).
func (f *tidyFolder) lends(objects, alternates string) bool {
	for _, l := range strings.Split(alternates, "\n") {
		if l == "" || strings.HasPrefix(l, "#") {
			continue
		}
		if !filepath.IsAbs(l) {
			l = filepath.Join(objects, l)
		}
		real, err := filepath.EvalSymlinks(l)
		if err != nil {
			return true // it leads nowhere now: the folder may lie aside
		}
		l = real
		if tidyWithin(l, f.From) || tidyWithin(l, f.Path) {
			return true
		}
	}
	return false
}

// ownRepos is the git directory of each repository the session worked in. A
// commit must be in ALL of them: taken from the first row, in whatever order the
// ledgers were read, the answer differed from one asking to the next, and one
// that was in a second checkout alone read as safe (the Fable read of cleanup_3's
// change, 1). Never one inside a scratch folder: compared with itself, a
// repository holds everything it holds.
func (w *tidyWorld) ownRepos(rows []tidyRow) (out []string) {
	for _, r := range rows {
		if d := filepath.Dir(r.Ledger); w.repos[d] && !w.copied(r) && !contains(out, d) {
			out = append(out, d)
		}
	}
	return out
}

// copied: the row lies in a COPY of the ledger it was written in, so it says
// how things stood when the copy was made and not that the session has ended. A
// whole repository copied with its buddy.db (rsync, cp -c) has every row of the
// original, and is read once any session starts in it. A row is the ledger's own
// where the ledger is over the directory the session ran in; where that
// directory is gone, as a landed lane's is, nothing can be told and it counts.
// A copy still KEEPS: a row that says "live" is believed wherever it lies.
func (w *tidyWorld) copied(r tidyRow) bool {
	if tidyWithin(r.Ledger, w.h.tmp) || tidyWithin(r.Ledger, w.h.dir) || !filepath.IsAbs(r.Worktree) {
		return true
	}
	if !w.repos[filepath.Dir(r.Ledger)] {
		return false // a fleet's ledger is over no directory
	}
	if _, err := os.Stat(r.Worktree); err != nil {
		return !tidyNone(err)
	}
	here, err := os.Stat(r.Ledger)
	if err != nil {
		return true
	}
	over, _ := tidyLedgersOver(r.Worktree)
	for _, l := range over {
		if fi, err := os.Stat(l); err == nil && os.SameFile(fi, here) {
			return false
		}
	}
	return true
}

// tidyGit runs one git over a repository named outright, with none of the
// caller's environment and nothing a repository can configure to run, nor to
// make git see less: told to trust neither a file's change time nor more than
// its size and date, it answers "clean" for an edit whose date was put back.
func tidyGit(stdin string, args ...string) (string, error) {
	return tidyGitFor(60*time.Second, stdin, args...)
}

func tidyGitFor(limit time.Duration, stdin string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	base := []string{"-c", "core.fsmonitor=false", "-c", "core.hooksPath=/dev/null", "-c", "core.untrackedCache=false",
		"-c", "status.showUntrackedFiles=all", "-c", "core.trustctime=true", "-c", "core.checkStat=default", "-c", "status.relativePaths=false", "-c", "core.quotePath=true", "--no-optional-locks"}
	cmd := exec.CommandContext(ctx, "git", append(base, args...)...)
	cmd.Env = append(cleanGitEnv(), "LC_ALL=C", "GIT_TERMINAL_PROMPT=0", "GIT_NO_LAZY_FETCH=1")
	cmd.Stdin = strings.NewReader(stdin)
	cmd.WaitDelay = time.Second
	out, err := cmd.Output()
	return string(out), err
}

// tidyCommitsElsewhere: every commit the repository g can name is also in own.
//
// What a REF OR A HEAD names must be REACHABLE there from a ref or a reflog:
// "the object exists" passes for one that git will collect next week. What only
// a REFLOG names must exist there: a copied repository's reflogs name commits
// its original has already let go of, and nobody would call those work. So must
// every other commit OBJECT in g, named by nothing at all: a bare repository
// keeps no reflog, so a branch pushed over leaves its old commits like that, a
// fetch by address leaves its in FETCH_HEAD alone, and own may be shallow.
func tidyCommitsElsewhere(g, own string) string {
	const unsure = "could not be compared with its session's own repository"
	refs, err := tidyGit("", "--git-dir="+g, "for-each-ref", "--format=%(objectname)")
	if err != nil {
		return unsure
	}
	tips := map[string]bool{}
	for _, t := range strings.Fields(refs) {
		tips[t] = true
	}
	heads, err := tidyEntries(filepath.Join(g, "worktrees"), "HEAD")
	if err != nil {
		return unsure
	}
	for _, p := range append(heads, filepath.Join(g, "HEAD")) {
		b, err := os.ReadFile(p)
		if err != nil {
			return unsure
		}
		if s := strings.TrimSpace(string(b)); tidyIsHash(s) {
			tips[s] = true
		}
	}
	logs, err := tidyEntries(filepath.Join(g, "worktrees"), "logs")
	if err != nil {
		return unsure
	}
	logged := map[string]bool{}
	for _, root := range append(logs, filepath.Join(g, "logs")) {
		l, err := tidyLogged(root)
		if err != nil {
			return unsure
		}
		for x := range l {
			if !tips[x] {
				logged[x] = true
			}
		}
	}
	have := func(set map[string]bool) (missing bool, err error) {
		if len(set) == 0 {
			return false, nil
		}
		out, err := tidyGit(tidyLines(set), "--git-dir="+own, "cat-file", "--batch-check=%(objectname) %(objecttype)")
		if err != nil {
			return false, err
		}
		n := 0
		for _, ln := range strings.Split(strings.TrimSpace(out), "\n") {
			n++
			if strings.HasSuffix(ln, " missing") {
				missing = true
			}
		}
		if n != len(set) {
			return false, errors.New("short answer")
		}
		return missing, nil
	}
	const lacks = "holds commits that are not in its session's own repository"
	if missing, err := have(tips); err != nil {
		return unsure
	} else if missing {
		return lacks
	}
	if len(tips) > 0 {
		// Commits reachable from the copy's refs and from nothing of the
		// original's. --stdin takes the tips, then what to leave out.
		out, err := tidyGit(tidyLines(tips), "--git-dir="+own, "rev-list", "--max-count=1", "--stdin", "--not", "--all", "--reflog")
		if err != nil {
			return unsure
		}
		if strings.TrimSpace(out) != "" {
			return "holds commits that no branch of its session's own repository keeps"
		}
	}
	// Last, because it is the one that reads every object: a large clone of
	// something else has been kept for its tips by now.
	every, err := tidyGit("", "--git-dir="+g, "cat-file", "--batch-all-objects", "--unordered", "--batch-check=%(objectname) %(objecttype)")
	if err != nil {
		return unsure
	}
	for _, ln := range strings.Split(every, "\n") {
		if x, ok := strings.CutSuffix(ln, " commit"); ok && !tips[x] {
			logged[x] = true
		}
	}
	if missing, err := have(logged); err != nil {
		return unsure
	} else if missing {
		return lacks
	}
	return ""
}

// tidyLogged is every commit the reflogs under root name, before or after.
func tidyLogged(root string) (map[string]bool, error) {
	named := map[string]bool{}
	err := filepath.WalkDir(root, func(p string, e fs.DirEntry, err error) error {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil || !e.Type().IsRegular() {
			return err
		}
		fh, err := os.Open(p)
		if err != nil {
			return err
		}
		defer fh.Close()
		sc := bufio.NewScanner(fh)
		sc.Buffer(nil, 1<<20)
		for sc.Scan() {
			for i, x := range strings.Fields(sc.Text()) {
				if i < 2 && tidyIsHash(x) && strings.Trim(x, "0") != "" {
					named[x] = true
				}
			}
		}
		return sc.Err()
	})
	return named, err
}

func tidyIsHash(s string) bool {
	if len(s) != 40 && len(s) != 64 {
		return false
	}
	return strings.Trim(s, "0123456789abcdef") == ""
}

func tidyLines(set map[string]bool) string {
	l := make([]string, 0, len(set))
	for s := range set {
		l = append(l, s)
	}
	sort.Strings(l)
	return strings.Join(l, "\n") + "\n"
}

// --- moving and deleting ---------------------------------------------------

// autoPass is the SessionStart hook's pass. Silent, and at most hourly for the
// machine: the stamp is taken under the lock, so ten sessions starting together
// make one pass.
func (h tidyHost) autoPass(cfg tidyConfig) error {
	// One at a time, however long one takes: tidyRetry alone let a second in
	// beside a first that was still at work after 15 minutes. The system drops
	// this lock with the process, so a killed pass holds nothing.
	whole, ok := h.lock("auto.lock", 0)
	if !ok {
		return nil
	}
	defer whole()
	release, ok := h.lock("lock", 0)
	if !ok {
		return nil
	}
	if h.nextPass().After(h.now()) {
		release()
		return nil
	}
	stamp := h.stampPath()
	err := os.WriteFile(stamp, nil, 0o600)
	if err == nil {
		// Good for tidyRetry until the pass has ended: Claude Code kills a hook
		// in the background when a `claude -p` ends, seconds after its start.
		err = os.Chtimes(stamp, h.now(), h.now().Add(tidyRetry-tidyEvery))
	}
	release()
	if err != nil {
		return nil
	}
	for _, s := range h.clearFolders(cfg, "", nil).Failed {
		h.log("failed", "", 0, s) //nolint:errcheck // nobody reads this hook's output, so the log is the only account
	}
	os.Chtimes(stamp, h.now(), h.now()) //nolint:errcheck // the next one is then early, which costs a look
	return nil
}

func (h tidyHost) stampPath() string { return filepath.Join(h.dir, "last-auto") }

// nextPass is from when a session start may run the pass: now, or an hour after
// the last one. A stamp from the future is a clock set back, and waits for nothing.
func (h tidyHost) nextPass() time.Time {
	now := h.now()
	if fi, err := os.Stat(h.stampPath()); err == nil {
		if since := now.Sub(fi.ModTime()); since >= 0 && since < tidyEvery {
			return fi.ModTime().Add(tidyEvery)
		}
	}
	return now
}

// tidyDone is what one pass did.
type tidyDone struct {
	Deleted, Aside []tidyFolder
	Failed         []string
}

// tidyBatch is how many folders one hold of the lock covers.
const tidyBatch = 20

// tidyLetIn is the pause between batches. A returning session's hook asks for the
// lock every 5 ms and nobody keeps a queue: taken again at once, the lock was
// never seen free, and its folder stayed aside for the whole of a long pass.
const tidyLetIn = 25 * time.Millisecond

// clearFolders deletes what has lain aside long enough and sets aside what may go. only
// limits it to one session's key.
//
// EVERYTHING IS ASKED AGAIN UNDER THE LOCK, from readings taken after the move,
// and the lock is what a returning session's hello waits for when its folder is
// aside. So one set of readings (about two seconds: every ledger, lsof, the
// process table) serves a batch, and the lock is let go between batches: per
// folder, a first pass over 150 of them would have read the machine 150 times.
func (h tidyHost) clearFolders(cfg tidyConfig, only string, say func(string)) tidyDone {
	var done tidyDone
	if say == nil {
		say = func(string) {}
	}
	w := h.look(cfg)
	h.finishTrash(w, &done)
	pick := func(all []tidyFolder) (out [][]tidyFolder) {
		var may []tidyFolder
		for _, f := range all {
			if f.Keep == "" && (only == "" || f.Key == only) && (h.starting == "" || f.Key != h.starting) {
				may = append(may, f)
			}
		}
		for len(may) > 0 {
			n := min(tidyBatch, len(may))
			out, may = append(out, may[:n]), may[n:]
		}
		return out
	}
	fail := func(f tidyFolder, err error) {
		done.Failed = append(done.Failed, fmt.Sprintf("%s: %v", fence.Line(f.Path, 512), err))
	}
	aside := w.asides()
	h.takeBack(aside, only)
	h.newHour(w, aside, only)
	for _, b := range pick(aside) {
		h.env.sleep(tidyLetIn)
		for _, a := range h.deleteAsides(b, fail) {
			// Outside the lock: the decision is made, and this can take seconds.
			if err := h.remove(filepath.Join(h.dir, "trash", a.Key)); err != nil {
				fail(a, err)
				continue
			}
			done.Deleted = append(done.Deleted, a)
			say(fmt.Sprintf("deleted %s of session %s", tidySize(a.Bytes), a.Session))
		}
	}
	if only == "" {
		h.prune(w)
	}
	all, err := w.folders()
	if err != nil {
		done.Failed = append(done.Failed, err.Error())
		return done
	}
	for _, b := range pick(all) {
		h.env.sleep(tidyLetIn)
		for _, f := range h.setAside(w, b, fail) {
			done.Aside = append(done.Aside, f)
			say(fmt.Sprintf("set aside %s of session %s", tidySize(f.Bytes), f.Session))
		}
	}
	return done
}

// tidyRecordFor is how long a session's record is kept once nothing it speaks of
// is left.
const tidyRecordFor = 30 * 24 * time.Hour

// prune drops the records that have nothing left to say: old, no folder in its
// place, aside or half deleted, and no recorded process alive. A session whose
// record is gone is one nothing may be cleared of, so a record dropped too soon
// costs a folder kept, never one lost.
func (h tidyHost) prune(w *tidyWorld) {
	for key, r := range w.records {
		if w.now.Unix()-r.Started < int64(tidyRecordFor.Seconds()) || w.unsure[key] {
			continue
		}
		left := false
		places := []string{h.asideDir(key), filepath.Join(h.dir, "trash", key)}
		if r.Scratch != "" {
			places = append(places, filepath.Dir(r.Scratch))
		}
		for _, p := range places {
			if _, err := os.Lstat(p); !errors.Is(err, fs.ErrNotExist) {
				left = true
			}
		}
		for _, p := range append(append([]tidyProc{}, r.Harness...), r.Procs...) {
			left = left || (r.Boot == w.boot && w.alive(p))
		}
		if left {
			continue
		}
		release, ok := h.lock("records.lock", time.Second)
		if !ok {
			return
		}
		if now, err := h.readRecord(key); err == nil && now.Started == r.Started {
			os.Remove(h.recordPath(key))
		}
		release()
	}
}

// takeBack returns to its place what lies aside and turns out to be wanted: a
// brief written since names a file in it, and whoever reads that brief looks
// where it says, not here.
func (h tidyHost) takeBack(aside []tidyFolder, only string) {
	for _, f := range aside {
		if !f.Wanted || (only != "" && f.Key != only) {
			continue
		}
		release, ok := h.lock("lock", h.wait)
		if !ok {
			return // the next pass asks again
		}
		h.log("put-back", f.Session, f.Bytes, f.Keep) //nolint:errcheck // putting back is never gated on the log
		h.giveBackLocked(f.Key)
		release()
	}
}

// under takes the mover's lock and reads the config again beneath it: a pass
// takes minutes, and `--keep` or `init --off` typed meanwhile has been answered.
func (h tidyHost) under(batch []tidyFolder, fail func(tidyFolder, error)) (cfg tidyConfig, release func(), ok bool) {
	release, ok = h.lock("lock", h.wait)
	if !ok {
		fail(batch[0], errors.New("another pass holds the lock"))
		return cfg, nil, false
	}
	cfg, on, err := h.config()
	if err != nil || !on {
		release()
		return cfg, nil, false
	}
	return cfg, release, true
}

// setAside moves a batch, then asks everything again. It returns what stayed
// moved: a folder whose second answer differs is put back and is no failure.
func (h tidyHost) setAside(first *tidyWorld, batch []tidyFolder, fail func(tidyFolder, error)) (moved []tidyFolder) {
	cfg, release, ok := h.under(batch, fail)
	if !ok {
		return nil
	}
	defer release()
	boot, mono, ok := h.clock()
	if !ok {
		fail(batch[0], errors.New("this boot's clock could not be read"))
		return nil
	}
	var out []tidyFolder
	for _, f := range batch {
		dir := h.asideDir(f.Key)
		if err := os.Mkdir(dir, 0o700); err != nil {
			if errors.Is(err, fs.ErrExist) {
				err = errors.New("an earlier copy of this session's folder is still kept in " + dir)
			}
			fail(f, err)
			continue
		}
		a := tidyAside{Session: f.Session, From: f.From, Wall: h.now().Unix(), Mono: mono, Boot: boot, Bytes: f.Bytes, Ino: f.Ino, Born: f.Born}
		err := tidyWriteFile(filepath.Join(dir, "meta.json"), a)
		if err == nil {
			err = h.log("set-aside", f.Session, f.Bytes, f.From)
		}
		if err == nil && first.cameBack(f.Key, "") {
			// It would be put back below, but not before a whole look: seconds
			// in which a session at work has no folder.
			h.log("not-moved", f.Session, f.Bytes, "its session came back") //nolint:errcheck // nothing was done
			h.dropAside(f.Key)
			continue
		}
		if err == nil {
			err = tidyRenameExcl(f.From, filepath.Join(dir, "tree"))
		}
		if err != nil {
			h.dropAside(f.Key)
			fail(f, err)
			continue
		}
		f.Aside, f.Path = &a, filepath.Join(dir, "tree")
		out = append(out, f)
	}
	if len(out) == 0 {
		return nil
	}
	// AGAIN, FROM FRESH READINGS. Whatever came between the first look and the
	// move, a start, an open, a write, shows now; whatever comes after it finds
	// the folder gone from its place, and hello looks here.
	w := h.look(cfg)
	for _, f := range out {
		g := tidyFolder{Path: f.Path, From: f.From, Num: f.Num, Aside: f.Aside}
		if w.judge(&g); g.Keep != "" {
			h.log("put-back", f.Session, f.Bytes, g.Keep) //nolint:errcheck // putting back is never gated on the log
			h.giveBackLocked(f.Key)
			continue
		}
		a := *f.Aside
		a.Judged = true
		tidyWriteFile(filepath.Join(h.asideDir(f.Key), "meta.json"), a) //nolint:errcheck // unsaid, the next pass asks again
		moved = append(moved, f)
	}
	return moved
}

// asides is what lies aside, judged: may it be deleted now?
func (w *tidyWorld) asides() []tidyFolder {
	var out []tidyFolder
	ents, _ := os.ReadDir(filepath.Join(w.h.dir, "aside"))
	for _, e := range ents {
		key := e.Name()
		tree := filepath.Join(w.h.asideDir(key), "tree")
		f := tidyFolder{Path: tree, Key: key}
		if _, err := os.Lstat(tree); errors.Is(err, fs.ErrNotExist) {
			// A pass was killed before the move. Left here, the empty place
			// would keep the folder for good (verdict).
			f.Keep, f.Wanted = "nothing was moved here: a pass was stopped before it could", true
			out = append(out, f)
			continue
		}
		a, err := w.h.readAside(key)
		if err != nil {
			f.Keep = "its note does not say where it came from"
			out = append(out, f)
			continue
		}
		f.Aside, f.From, f.Num, f.Session, f.Bytes = &a, a.From, filepath.Base(a.From), a.Session, a.Bytes
		f.Keep = w.asideReady(a)
		if _, err := os.Lstat(a.From); err == nil && !a.Returned {
			// Back without a hook that would have asked for it. Joined to what
			// stands there now, which is never written over.
			f.Wanted = true
		}
		// Whether it is wanted is asked once its time is up, and before that when
		// the pass that moved it was killed before its second look.
		if young := f.Keep; young == "" || (!a.Judged && !a.Returned && !f.Wanted) {
			f.Keep = ""
			w.judge(&f)
			if f.Keep == "" && f.Key != key {
				f.Keep = "it is filed under another session"
			}
			f.Key = key
			// Another folder than the one judged (Ino is set only for that one) is
			// put back when a pass took it for that one, and left alone when it was
			// put here since.
			f.Wanted = f.Keep != "" && w.blind == "" && (f.Ino != 0 || !a.Judged)
			if f.Keep == "" {
				f.Keep = young
			}
		}
		out = append(out, f)
	}
	return out
}

// asideReady: it has lain long enough and its session has not come back.
func (w *tidyWorld) asideReady(a tidyAside) string {
	if a.Returned {
		return "its session came back and could not be given it: take what you need, then remove it"
	}
	if _, err := os.Lstat(a.From); !errors.Is(err, fs.ErrNotExist) {
		return "its session came back: a folder stands in its place again"
	}
	if w.now.Unix()-a.Wall < int64(tidyHold.Seconds()) {
		return "set aside less than an hour ago"
	}
	if a.Boot != w.boot {
		return "the machine restarted since it was set aside: its hour starts again" // newHour
	}
	if w.mono-a.Mono < int64(tidyHold) {
		return "set aside less than an hour ago by the clock that is never set"
	}
	return ""
}

// newHour starts the hour of what was set aside before the machine restarted: it
// is counted in one boot, on the clock nobody sets. A pass does this, under the
// lock and from the note as it is then. The list asks asideReady too, and wrote
// the note back from its own copy: over a "came back" marked since, the one mark
// that says never to delete.
func (h tidyHost) newHour(w *tidyWorld, aside []tidyFolder, only string) {
	for _, f := range aside {
		if f.Aside == nil || f.Aside.Boot == w.boot || w.boot == "" || (only != "" && f.Key != only) {
			continue
		}
		release, ok := h.lock("lock", h.wait)
		if !ok {
			return // it waits for the next pass to start its hour
		}
		if a, err := h.readAside(f.Key); err == nil && a.Boot != w.boot {
			a.Boot, a.Mono, a.Wall = w.boot, w.mono, w.now.Unix()
			tidyWriteFile(filepath.Join(h.asideDir(f.Key), "meta.json"), a) //nolint:errcheck // unwritten, it waits again
		}
		release()
	}
}

// cameBack: the session has started since w was read, or may have. A start
// writes its record first and looks for its folder second (start), so whoever
// reads the record last, and finds it as it was, decided before the session came
// back. from is where its folder belongs, "" when none is asked about: Claude
// Code makes a new one a moment before any hook runs.
func (w *tidyWorld) cameBack(key, from string) bool {
	if from != "" {
		if _, err := os.Lstat(from); !errors.Is(err, fs.ErrNotExist) {
			return true
		}
	}
	if _, err := os.Lstat(w.h.unsurePath(key)); !errors.Is(err, fs.ErrNotExist) {
		return true
	}
	was, had := w.records[key]
	now, err := w.h.readRecord(key)
	if errors.Is(err, fs.ErrNotExist) {
		return had
	}
	return err != nil || !had || now.Started != was.Started || len(now.Harness) != len(was.Harness)
}

// deleteAsides is the decision: under the lock, from fresh readings, the note is
// written and the folder leaves the place hello looks in. What it returns lies
// in trash/, and nobody will ask for it again.
//
// THE READINGS ARE NOT THE LAST WORD. They serve a batch, and judging one folder
// reads its whole tree and runs git over what is in it: seconds in which its
// session can come back, write its record and wait for this very lock, to find
// its files gone. So that much is asked once more, last of all.
func (h tidyHost) deleteAsides(batch []tidyFolder, fail func(tidyFolder, error)) (gone []tidyFolder) {
	cfg, release, ok := h.under(batch, fail)
	if !ok {
		return nil
	}
	defer release()
	w := h.look(cfg)
	for _, f := range batch {
		a, err := h.readAside(f.Key)
		if err != nil {
			continue // given back since the first look
		}
		if w.asideReady(a) != "" {
			continue
		}
		g := tidyFolder{Path: f.Path, From: a.From, Num: filepath.Base(a.From), Aside: &a}
		if w.judge(&g); g.Keep != "" || g.Key != f.Key {
			continue
		}
		err = h.log("delete", f.Session, f.Bytes, a.From)
		if err == nil && w.cameBack(f.Key, a.From) {
			h.log("not-deleted", f.Session, f.Bytes, "its session came back") //nolint:errcheck // nothing was done
			continue
		}
		if err == nil {
			err = tidyRenameExcl(h.asideDir(f.Key), filepath.Join(h.dir, "trash", f.Key))
		}
		if err != nil {
			fail(f, err)
			continue
		}
		gone = append(gone, f)
	}
	return gone
}

// finishTrash ends what a killed pass began: judged again, because its session
// may have come back in between. Then what is left of it is kept and shown.
func (h tidyHost) finishTrash(w *tidyWorld, done *tidyDone) {
	ents, _ := os.ReadDir(filepath.Join(h.dir, "trash"))
	for _, e := range ents {
		p := filepath.Join(h.dir, "trash", e.Name())
		if h.starting != "" && e.Name() == h.starting {
			continue // it may be back, and what is left is still its own
		}
		if why := w.trashKept(e.Name()); why != "" {
			continue
		}
		if err := h.remove(p); err != nil {
			done.Failed = append(done.Failed, fmt.Sprintf("%s: %v", p, err))
		}
	}
}

// trashKept: why what lies in trash/ is not deleted. A tree there was decided on
// by a pass that was killed, or was put there by something else: it goes only
// with its note beside it, a ledger that still says its session ended, and
// nobody and nothing in it.
func (w *tidyWorld) trashKept(key string) string {
	dir := filepath.Join(w.h.dir, "trash", key)
	tree := filepath.Join(dir, "tree")
	in, err := tidyStat(tree)
	if tidyNone(err) {
		ents, err := os.ReadDir(dir)
		for _, e := range ents {
			if !e.Type().IsRegular() || (e.Name() != "meta.json" && !strings.HasPrefix(e.Name(), ".tidy-")) {
				return "something tidy did not put there lies in it"
			}
		}
		if err != nil {
			return "it could not be read"
		}
		return "" // the tree is gone, and its note is all there is
	}
	if err != nil || !in.Dir || in.UID != w.h.uid {
		return "it is not a plain directory of this user's"
	}
	if w.blind != "" {
		return "a check cannot be made: " + w.blind
	}
	if w.unsure[key] {
		return "a note about its session was lost"
	}
	if w.running[key] != 0 {
		return "its session came back while it was being deleted"
	}
	if len(w.rows[key]) == 0 {
		return "no ledger knows its session"
	}
	for _, r := range w.rows[key] {
		if r.Ended == 0 {
			return "its session came back while it was being deleted"
		}
	}
	rec, ok := w.records[key]
	if ok {
		var end int64
		for _, r := range w.rows[key] {
			if r.Ended > end {
				end = r.Ended
			}
		}
		if rec.Started >= end {
			return "its session came back while it was being deleted"
		}
	}
	var a tidyAside
	b, err := os.ReadFile(filepath.Join(dir, "meta.json"))
	if err == nil {
		err = json.Unmarshal(b, &a)
	}
	if k, _ := tidyKey(a.Session); err != nil || a.From == "" || k != key {
		return "its note does not say whose it was"
	}
	if in.Ino != a.Ino || in.Born != a.Born {
		return "it is not the folder that was judged: something else stands in its place"
	}
	if _, err := os.Lstat(a.From); !errors.Is(err, fs.ErrNotExist) {
		return "its session came back while it was being deleted"
	}
	for _, o := range w.open.Paths {
		if tidyWithin(o.Path, dir) || tidyWithin(o.Path, a.From) {
			return fmt.Sprintf("a process has a file or its working directory in it (%d)", o.PID)
		}
	}
	if t, err := tidyWalk(tree, in); err != nil || t.mount != "" {
		return "another disk is mounted in it, or it could not be read through"
	}
	return ""
}

// remove deletes one entry of trash/, through a handle on trash/ itself, so no
// link anywhere in the path or the tree can lead it out. The note goes last: a
// tree with no note is one nobody can judge.
func (h tidyHost) remove(p string) error {
	root, err := os.OpenRoot(filepath.Join(h.dir, "trash"))
	if err != nil {
		return err
	}
	defer root.Close()
	name := filepath.Base(p)
	tree := filepath.Join(name, "tree")
	err = root.RemoveAll(tree)
	if err != nil {
		// A module cache's directories are read-only, and nothing can be
		// removed from one until it is not.
		werr := filepath.WalkDir(filepath.Join(p, "tree"), func(q string, e fs.DirEntry, err error) error {
			if e == nil || !e.IsDir() {
				return nil
			}
			rel, rerr := filepath.Rel(filepath.Join(h.dir, "trash"), q)
			if rerr != nil {
				return rerr
			}
			root.Chmod(rel, 0o700) //nolint:errcheck // RemoveAll says what it could not do
			return nil
		})
		if werr != nil {
			return werr
		}
		err = root.RemoveAll(tree)
	}
	if err != nil {
		return err
	}
	// Tidy's own files one by one, and then the empty directory: whatever else
	// was put in here was never judged, and stays with its place (Codex).
	ents, err := os.ReadDir(filepath.Join(h.dir, "trash", name))
	if err != nil {
		return err
	}
	for _, e := range ents {
		if e.Type().IsRegular() && (e.Name() == "meta.json" || strings.HasPrefix(e.Name(), ".tidy-")) {
			if err := root.Remove(filepath.Join(name, e.Name())); err != nil {
				return err
			}
		}
	}
	// Something else in it holds the place open, and the list names that. What was
	// to be deleted is deleted.
	if err := root.Remove(name); err != nil && !errors.Is(err, syscall.ENOTEMPTY) {
		return err
	}
	return nil
}

// scratchVerb is `buddy tidy --scratch`.
func (h tidyHost) scratchVerb(cfg tidyConfig, f tidyFlags) error {
	key := ""
	if f.session != "" {
		key, _ = tidyKey(f.session)
	}
	w := h.look(cfg)
	w.sizes = true
	h.printScratch(w, key, 0)
	if !f.yes {
		fmt.Fprintln(h.env.Stdout, "nothing was changed; --yes does it")
		return nil
	}
	done := h.clearFolders(cfg, key, func(s string) { fmt.Fprintln(h.env.Stdout, "  "+fence.Line(s, 512)) })
	var del, aside int64
	for _, x := range done.Deleted {
		del += x.Bytes
	}
	for _, x := range done.Aside {
		aside += x.Bytes
	}
	fmt.Fprintf(h.env.Stdout, "deleted %d folder(s), %s; set aside %d, %s, which a pass an hour or more from now may delete (the hook line's, or this typed again); log: %s\n",
		len(done.Deleted), tidySize(del), len(done.Aside), tidySize(aside), fence.Line(filepath.Join(h.dir, "log"), 512))
	if len(done.Failed) > 0 {
		for _, s := range done.Failed {
			fmt.Fprintln(h.env.Stdout, "  not done: "+fence.Line(s, 512))
		}
		return fmt.Errorf("%d folder(s) could not be handled", len(done.Failed))
	}
	return nil
}
