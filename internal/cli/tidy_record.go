package cli

// The record a session leaves for tidy, written by its own hooks (D-300):
// where its scratch folder is, which Claude process it ran in, and which
// processes came from it. ~/.buddy/tidy/sessions/<id>.json, one per session.
//
// WHY A RECORD WHEN THE LEDGER HAS A ROW. The row says a session ended; it does
// not say the folder is that session's, that it has not started again in a
// directory with no ledger (hello registers nothing there), or that the
// process it ran in has gone (/clear ends the row and keeps the process). Each
// was a way to delete a live session's files (the Codex design pass, 2; the
// Fable read, 3 and 4).
//
// FIELDS ARE MERGED, NEVER BLANKED. A hello typed by hand inside a live session
// has no payload: written whole, it would erase the folder and the process.
//
// THE PROTOCOL WITH THE MOVER. hello writes its start FIRST and then looks for
// a folder set aside; tidy sets the folder aside FIRST and then reads the
// record again. Whichever is second sees the other, so a session that returns
// while its folder is being moved is always seen by one of the two. A hello
// that never ran (the binary being replaced, a kill, a full disk) leaves no
// start, so the return is read two more ways: every beat, busy and idle takes
// the same look, one stat, and tidy treats the original path existing again as
// a return by itself: Claude Code makes the folder at every start, 0.2 s
// before hello (measured on 30 of 30).

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/JsizzleR/buddy-system/internal/fence"
	"github.com/JsizzleR/buddy-system/internal/store"
)

const (
	tidyRecordVersion = 1
	// tidyProcCap bounds the processes one record keeps. Past it the record
	// says Overflow, and "every recorded process has exited" is then never
	// true of it.
	tidyProcCap = 512

	tidyEnvSession = "CLAUDE_CODE_SESSION_ID="
	tidyEnvFile    = "CLAUDE_ENV_FILE"
)

// tidyProc is a process as recorded: pid, start time and, on the record, the
// boot. Via says how it was tied: "tree" (a descendant of the session's Claude
// process) or "env" (it inherited the session's id).
type tidyProc struct {
	PID  int    `json:"pid"`
	Born int64  `json:"born"`
	Name string `json:"name,omitempty"`
	Via  string `json:"via,omitempty"`
}

type tidyRecord struct {
	Version int    `json:"version"`
	Session string `json:"session"`
	First   int64  `json:"first"`   // unix seconds of the first start seen
	Started int64  `json:"started"` // and of the newest
	Boot    string `json:"boot"`

	Scratch     string `json:"scratch,omitempty"` // …/s/<12 digits>/scratchpad, as Claude Code gave it
	ScratchIno  uint64 `json:"scratch_ino,omitempty"`
	ScratchBorn int64  `json:"scratch_born,omitempty"`

	Transcript string     `json:"transcript,omitempty"`
	Harness    []tidyProc `json:"harness,omitempty"`
	Ledgers    []string   `json:"ledgers,omitempty"`
	Worktree   string     `json:"worktree,omitempty"`

	Scans    int        `json:"scans"` // finished process scans: 0 is "nobody looked"
	Procs    []tidyProc `json:"procs,omitempty"`
	Overflow bool       `json:"overflow,omitempty"`

	// The end as the session's own SessionEnd hook saw it, on both clocks.
	EndWall int64  `json:"end_wall,omitempty"`
	EndMono int64  `json:"end_mono,omitempty"`
	EndBoot string `json:"end_boot,omitempty"`
}

func (h tidyHost) recordPath(key string) string {
	return filepath.Join(h.dir, "sessions", key+".json")
}

func (h tidyHost) unsurePath(key string) string {
	return filepath.Join(h.dir, "sessions", key+".unsure")
}

// readRecord is one session's record, or fs.ErrNotExist.
func (h tidyHost) readRecord(key string) (tidyRecord, error) {
	return tidyReadRecord(h.recordPath(key), key)
}

func tidyReadRecord(path, key string) (tidyRecord, error) {
	var r tidyRecord
	b, err := os.ReadFile(path)
	if err != nil {
		return r, err
	}
	if err := json.Unmarshal(b, &r); err != nil {
		return r, err
	}
	if r.Version != tidyRecordVersion {
		return r, fmt.Errorf("a record of version %d", r.Version)
	}
	if k, ok := tidyKey(r.Session); !ok || k != key {
		return r, errors.New("it names another session")
	}
	return r, nil
}

// updateRecord merges change into the session's record under records.lock. When
// it cannot, it leaves <id>.unsure beside it, which tidy reads as "keep": an
// update that was lost may have been a start.
func (h tidyHost) updateRecord(session string, change func(*tidyRecord)) error {
	key, ok := tidyKey(session)
	if !ok {
		return errors.New("not a session id tidy can name a file by")
	}
	err := func() error {
		release, ok := h.lock("records.lock", 500*time.Millisecond)
		if !ok {
			return errors.New("the records are locked")
		}
		defer release()
		r, err := tidyReadRecord(h.recordPath(key), key)
		if errors.Is(err, fs.ErrNotExist) {
			// On a full disk the record itself became the mark (below). What it
			// says is still so: a fresh one in its place forgot the processes and
			// the ledgers of the session's first life (Codex).
			// Unless the mark is the empty file it mostly is, what cannot be read
			// stays the mark.
			if r, err = tidyReadRecord(h.unsurePath(key), key); err != nil {
				if fi, serr := os.Lstat(h.unsurePath(key)); !tidyNone(serr) && (serr != nil || fi.Size() > 0) {
					return err
				}
				r, err = tidyRecord{Version: tidyRecordVersion}, nil
			}
		}
		if err != nil {
			return err // unreadable stays unreadable: tidy keeps on it
		}
		r.Session = session
		change(&r)
		return tidyReplaceFile(h.recordPath(key), r)
	}()
	if err != nil {
		if f, ferr := os.OpenFile(h.unsurePath(key), os.O_CREATE|os.O_WRONLY, 0o600); ferr == nil {
			f.Close()
		} else {
			// No room even for an empty file, on the full disk this is for. A
			// name can still be changed: the record becomes its own mark.
			os.Rename(h.recordPath(key), h.unsurePath(key)) //nolint:errcheck // then nothing can be said at all
		}
	}
	return err
}

// tidyScratchShape is the one layout tidy knows: <tmp>/s/<12 digits>.
var tidyScratchNumber = regexp.MustCompile(`^[0-9]{12}$`)

// realScratch spells a scratchpad_dir under the temporary root's real name.
// Claude Code's documentation writes it under /tmp, which macOS makes a link to
// /private/tmp, and every comparison here is by the real one.
func (h tidyHost) realScratch(p string) string {
	if real, ok := strings.CutPrefix(h.tmp, "/private"); ok && tidyWithin(p, real) {
		return "/private" + p
	}
	return p
}

// scratchFolder is the s/<n> folder of a scratchpad_dir, or "" when the path is
// not of the one shape tidy may touch.
func (h tidyHost) scratchFolder(scratchpad string) string {
	if scratchpad == "" || filepath.Clean(scratchpad) != scratchpad || filepath.Base(scratchpad) != "scratchpad" {
		return ""
	}
	d := filepath.Dir(scratchpad)
	if !tidyScratchNumber.MatchString(filepath.Base(d)) || filepath.Dir(d) != filepath.Join(h.tmp, "s") {
		return ""
	}
	return d
}

func tidyAddProc(list []tidyProc, p tidyProc) []tidyProc {
	for i, q := range list {
		if q.PID == p.PID && q.Born == p.Born {
			if q.Name == "" {
				list[i].Name = p.Name
			}
			return list
		}
	}
	return append(list, p)
}

// tidyStart is hello's half: record the start, give a set-aside folder back,
// and point the session's Bash calls at a TMPDIR inside its own folder. It
// answers with lines for the SessionStart digest, or "". It never fails the
// hook: a session must start whatever state this directory is in.
func tidyStart(env Env, session, scratchpad, transcript, cwd string, anchor harnessProc) string {
	h, err := tidyHostOf(env)
	if err != nil {
		return ""
	}
	return h.start(session, scratchpad, transcript, cwd, anchor)
}

func (h tidyHost) start(session, scratchpad, transcript, cwd string, anchor harnessProc) string {
	cfg, on, err := h.config()
	if err != nil || !on {
		return ""
	}
	key, ok := tidyKey(session)
	if !ok {
		return ""
	}
	scratchpad = h.realScratch(scratchpad)
	folder := h.scratchFolder(scratchpad)
	// THE START FIRST, then the look for a folder set aside (the header).
	if err := h.updateRecord(session, func(r *tidyRecord) {
		now := h.now().Unix()
		if r.First == 0 {
			r.First = now
		}
		boot, _, _ := h.clock()
		if boot != r.Boot {
			// Another boot: no process recorded before it is alive, and a pid
			// of that boot must not be looked up in this one.
			r.Procs, r.Harness, r.Overflow = nil, nil, false
			r.Boot = boot
		}
		r.Started = now
		r.Scans = 0 // a scan of its last life says nothing of this one
		r.EndWall, r.EndMono, r.EndBoot = 0, 0, ""
		if anchor.Ref.PID > 0 {
			r.Harness = tidyAddProc(r.Harness, tidyProc{PID: anchor.Ref.PID, Born: anchor.Ref.Born})
		}
		if transcript != "" && filepath.IsAbs(transcript) {
			r.Transcript = transcript
		}
		if cwd != "" {
			r.Worktree = cwd
		}
		if folder != "" {
			r.Scratch = scratchpad
			r.ScratchIno, r.ScratchBorn = 0, 0
			if in, err := tidyStat(folder); err == nil && in.Dir {
				r.ScratchIno, r.ScratchBorn = in.Ino, in.Born
			}
		}
	}); err == nil {
		// Whatever an earlier lost update held, this start holds newer: only a
		// start may say so, being the one thing whose loss is dangerous.
		os.Remove(h.unsurePath(key))
	}
	var b strings.Builder
	b.WriteString(h.giveBack(key, 3*time.Second))
	aside := false
	if a, err := h.readAside(key); err == nil && !a.Returned {
		// The mover holds the lock and has not looked yet. The next tool call
		// asks again (tidyLook), and nothing is put into the new folder before.
		aside = true
		fmt.Fprintf(&b, "BUDDY: this session's scratch folder had been set aside as a finished session's and comes back with your next tool call; until then, and afterwards for whatever a new file already stands in place of, look in %s\n",
			fence.Line(filepath.Join(h.asideDir(key), "tree"), 512))
	}
	if folder != "" && !aside {
		// Giving the folder back can have changed which folder stands there.
		if in, err := tidyStat(folder); err == nil && in.Dir {
			h.updateRecord(session, func(r *tidyRecord) { r.ScratchIno, r.ScratchBorn = in.Ino, in.Born }) //nolint:errcheck
		}
		h.ownTmpdir(scratchpad)
	}
	b.WriteString(h.lowDiskLine(cfg))
	return b.String()
}

// tidyLedgerSeen adds the ledger a session registered in. Tidy reads every
// ledger any record names, so a session's row is found wherever it is.
func tidyLedgerSeen(env Env, session, ledger string) {
	h, err := tidyHostOf(env)
	if err != nil {
		return
	}
	if _, on, err := h.config(); err != nil || !on {
		return
	}
	key, ok := tidyKey(session)
	if !ok {
		return
	}
	if r, err := h.readRecord(key); err == nil {
		for _, l := range r.Ledgers {
			if l == ledger {
				return
			}
		}
	}
	h.updateRecord(session, func(r *tidyRecord) { //nolint:errcheck
		for _, l := range r.Ledgers {
			if l == ledger {
				return
			}
		}
		r.Ledgers = append(r.Ledgers, ledger)
	})
}

// ownTmpdir gives the session's Bash calls a TMPDIR inside its scratch folder,
// so what a test or a build leaves there goes when the folder goes: 6 GB lay in
// the shared one with no owner anybody could prove. CLAUDE_ENV_FILE is Claude
// Code's own door for it (SessionStart only); each Bash call runs the file
// first. Appended, never rewritten: other hooks write there too.
//
// The name is one letter because a Unix socket's path may hold 104 bytes and
// tests put sockets under TMPDIR: this is 5 bytes longer than macOS's own. The
// trailing slash is macOS's, and scripts that write "${TMPDIR}x" rely on it.
//
// After giveBack, never before: a folder with something in it is not one a
// set-aside copy can be moved back onto.
func (h tidyHost) ownTmpdir(scratchpad string) {
	file := h.env.getenv(tidyEnvFile)
	if file == "" || !filepath.IsAbs(file) {
		return
	}
	dir := filepath.Join(scratchpad, "t")
	if err := os.Mkdir(dir, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
		return
	}
	if in, err := tidyStat(dir); err != nil || !in.Dir || in.UID != h.uid {
		return // a link or another user's: leave TMPDIR alone
	}
	f, err := os.OpenFile(file, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	// The path is digits and fixed words (scratchFolder), so the quotes are for
	// the reader.
	fmt.Fprintf(f, "\nexport TMPDIR='%s/'\n", dir)
}

func (h tidyHost) lowDiskLine(cfg tidyConfig) string {
	free, _, err := h.free(h.home)
	if err != nil || float64(free) >= cfg.LowGB*1e9 {
		return ""
	}
	return fmt.Sprintf("BUDDY: the disk is LOW: %s free (under %s GB). `buddy tidy` lists what finished sessions left and what else is large; keep your own scratch small, and tell the operator if you need room.\n",
		tidySize(int64(free)), tidyNum(cfg.LowGB))
}

// tidyLook is the one stat beat, busy and idle take: a folder of this very
// session lying aside means its hello did not give it back.
func tidyLook(env Env, session string) {
	key, ok := tidyKey(session)
	home := env.getenv("HOME")
	if !ok || home == "" {
		return
	}
	if _, err := os.Lstat(filepath.Join(home, tidyDirRel, "aside", key)); err != nil {
		return
	}
	if h, err := tidyHostOf(env); err == nil {
		h.wake(session, key)
	}
}

// wake: this session is running, and its folder lies aside.
func (h tidyHost) wake(session, key string) {
	if a, err := h.readAside(key); err == nil && a.Returned {
		return // what could be given back has been; the rest is kept and said
	}
	h.updateRecord(session, func(r *tidyRecord) { r.Started = h.now().Unix() }) //nolint:errcheck
	h.giveBack(key, 100*time.Millisecond)
}

// tidyScan is idle's and bye's half: which processes came from this session.
func tidyScan(env Env, session string, anchor harnessProc, ending bool) {
	h, err := tidyHostOf(env)
	if err != nil {
		return
	}
	if _, on, err := h.config(); err != nil || !on {
		return
	}
	h.scan(session, anchor, ending)
}

func (h tidyHost) scan(session string, anchor harnessProc, ending bool) {
	key, ok := tidyKey(session)
	if !ok {
		return
	}
	table, tableOK := h.procs()
	prev, err := h.readRecord(key)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return
	}
	since := prev.First * 1_000_000
	var found []tidyProc
	if tableOK {
		found = h.came(session, anchor.Ref, table, since)
	}
	h.updateRecord(session, func(r *tidyRecord) { //nolint:errcheck
		boot, mono, clockOK := h.clock()
		if boot != r.Boot {
			r.Procs, r.Harness, r.Overflow = nil, nil, false
			r.Boot = boot
		}
		if anchor.Ref.PID > 0 {
			r.Harness = tidyAddProc(r.Harness, tidyProc{PID: anchor.Ref.PID, Born: anchor.Ref.Born})
		}
		if tableOK {
			r.Scans++
			for _, p := range found {
				r.Procs = tidyAddProc(r.Procs, p)
			}
			r.Procs = tidyStill(r.Procs, table)
			if len(r.Procs) > tidyProcCap {
				r.Procs, r.Overflow = r.Procs[len(r.Procs)-tidyProcCap:], true
			}
		}
		if ending && clockOK {
			r.EndWall, r.EndMono, r.EndBoot = h.now().Unix(), mono, boot
		}
	})
}

// tidyStill keeps the recorded processes that are still the ones recorded.
func tidyStill(list []tidyProc, table []tidyProcRow) []tidyProc {
	born := make(map[int]int64, len(table))
	for _, p := range table {
		if !p.Zombie {
			born[p.PID] = p.Born
		}
	}
	out := list[:0]
	for _, p := range list {
		if b, ok := born[p.PID]; ok && b == p.Born {
			out = append(out, p)
		}
	}
	return out
}

// tidyForeign says a process is a harness, or something a harness's owner
// controls: never this session's to record, and never one to signal.
func tidyForeign(comm string, names []string) bool {
	if match, _ := harnessMatch(names); match {
		return true
	}
	for _, n := range append([]string{comm}, names...) {
		switch tidyWord(n) {
		case "claude", "codex", "buddy-adapter", "buddylistd", "buddylist", "herdr", "tmux", "screen":
			return true
		}
	}
	return false
}

// tidyWord is the name a process goes by. argv[0] may be a retitle ("claude
// bg-spare"), whose first word counts, or a login shell's ("-tmux").
func tidyWord(n string) string {
	first, _, _ := strings.Cut(filepath.Base(n), " ")
	return strings.TrimPrefix(first, "-")
}

// tidySpared is a process never asked to quit: a foreign one, or buddy itself.
// The hook line's pass runs for minutes beneath the Claude process of the session
// that started, and stopped half way it leaves folders aside. It is recorded all
// the same, and keeps the folder while it runs: a program may carry the name
// (Codex).
func tidySpared(comm string, names []string) bool {
	if tidyForeign(comm, names) {
		return true
	}
	for _, n := range append([]string{comm}, names...) {
		if tidyWord(n) == "buddy" {
			return true
		}
	}
	return false
}

// came is every live process that came from the session, by two ties:
//
//   - TREE: a descendant of its Claude process. Exact, and it misses the
//     commonest leftover: `server &` inside one Bash call has lost its parent
//     before the turn ends, when this looks.
//   - ENV: it holds the session's CLAUDE_CODE_SESSION_ID, which every child of
//     a Bash call inherits and keeps after it is orphaned. Apple's own binaries
//     withhold their environment, so a `sleep` is tied by tree or not at all.
//
// A nested harness, and everything beneath it, is somebody else's: a lane
// started from a coordinator's Bash call is a session with a record of its own.
func (h tidyHost) came(session string, anchor store.ProcRef, table []tidyProcRow, since int64) []tidyProc {
	kids := map[int][]tidyProcRow{}
	for _, p := range table {
		kids[p.PPID] = append(kids[p.PPID], p)
	}
	mine := h.selfChain(table)
	names := map[int][]string{}
	nameOf := func(p tidyProcRow) []string {
		if n, ok := names[p.PID]; ok {
			return n
		}
		t, _ := h.text(p.PID)
		names[p.PID] = t.Names
		return t.Names
	}
	foreign := map[int]bool{}
	var mark func(p tidyProcRow, depth int)
	mark = func(p tidyProcRow, depth int) {
		if foreign[p.PID] || depth > 64 {
			return
		}
		foreign[p.PID] = true
		for _, k := range kids[p.PID] {
			mark(k, depth+1)
		}
	}
	var out []tidyProc
	seen := map[int]bool{}
	add := func(p tidyProcRow, via string) {
		if !seen[p.PID] {
			seen[p.PID] = true
			out = append(out, tidyProc{PID: p.PID, Born: p.Born, Name: tidyName(p.Comm), Via: via})
		}
	}
	var down func(pid, depth int)
	down = func(pid, depth int) {
		if depth > 64 {
			return
		}
		for _, k := range kids[pid] {
			if mine[k.PID] || k.UID != h.uid || k.Zombie {
				continue
			}
			if tidyForeign(k.Comm, nameOf(k)) {
				mark(k, 0)
				continue
			}
			add(k, "tree")
			down(k.PID, depth+1)
		}
	}
	if anchor.PID > 0 {
		for _, p := range table {
			if p.PID == anchor.PID && (anchor.Born == 0 || p.Born == anchor.Born) {
				down(p.PID, 0)
			}
		}
	}
	// Every other harness's own tree is marked before the environment is read:
	// an MCP server under a lane inherits the id of whoever launched the lane.
	for _, p := range table {
		if p.PID != anchor.PID && p.UID == h.uid && !seen[p.PID] && !foreign[p.PID] && tidyForeign(p.Comm, nil) {
			mark(p, 0)
		}
	}
	for _, p := range table {
		if p.UID != h.uid || p.Zombie || p.Launchd || seen[p.PID] || foreign[p.PID] || mine[p.PID] || p.Born < since || p.PID == anchor.PID {
			continue
		}
		t, ok := h.text(p.PID)
		if !ok || tidyForeign(p.Comm, t.Names) {
			continue
		}
		if tidyEnvIs(t.Env, session) {
			add(p, "env")
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Born < out[j].Born })
	return out
}

func tidyEnvIs(env []string, session string) bool {
	for _, e := range env {
		if v, ok := strings.CutPrefix(e, tidyEnvSession); ok {
			return store.Fold(v) == store.Fold(session)
		}
	}
	return false
}

// tidyName is the kernel's 16-byte executable name in a safe set: it is printed
// in lists that reach other sessions' contexts.
func tidyName(comm string) string {
	return fence.Line(strings.Map(func(r rune) rune {
		if r == ' ' || r > 126 || r < 33 {
			return '?'
		}
		return r
	}, comm), 32)
}

// selfChain is this process and its ancestors: a hook must not record itself or
// the shell it runs in.
func (h tidyHost) selfChain(table []tidyProcRow) map[int]bool {
	entries := make([]procEntry, 0, len(table))
	for _, p := range table {
		entries = append(entries, procEntry{PID: p.PID, PPID: p.PPID})
	}
	return selfChain(h.self, entries)
}

// --- a folder set aside, and given back ------------------------------------

// tidyAside is aside/<id>/meta.json: what lies in aside/<id>/tree, where it came
// from and since when, on both clocks.
type tidyAside struct {
	Session string `json:"session"`
	From    string `json:"from"`
	Wall    int64  `json:"wall"`
	Mono    int64  `json:"mono"`
	Boot    string `json:"boot"`
	Bytes   int64  `json:"bytes"`
	// Which folder it was, as it was judged: a path is only a name, and what
	// was moved from it may have been something else.
	Ino  uint64 `json:"ino"`
	Born int64  `json:"born"`
	// Judged: the second look, after the move, let it go. A pass killed between
	// the two leaves this unsaid, and the next one asks again at once.
	Judged   bool `json:"judged,omitempty"`
	Returned bool `json:"returned,omitempty"` // the session came back and this could not be put back: never deleted
}

func (h tidyHost) asideDir(key string) string { return filepath.Join(h.dir, "aside", key) }

func (h tidyHost) readAside(key string) (tidyAside, error) {
	var a tidyAside
	b, err := os.ReadFile(filepath.Join(h.asideDir(key), "meta.json"))
	if err == nil {
		err = json.Unmarshal(b, &a)
	}
	if err == nil && (filepath.Dir(a.From) != filepath.Join(h.tmp, "s") || !tidyScratchNumber.MatchString(filepath.Base(a.From))) {
		err = errors.New("it does not say where the folder came from")
	}
	return a, err
}

// giveBack puts a session's set-aside folder back, waiting at most wait for the
// mover's lock. It answers with one line for the digest, or "".
func (h tidyHost) giveBack(key string, wait time.Duration) string {
	if _, err := os.Lstat(h.asideDir(key)); err != nil {
		return ""
	}
	release, ok := h.lock("lock", wait)
	if !ok {
		return "" // the next tool call looks again (tidyLook), and start says so
	}
	defer release()
	return h.giveBackLocked(key)
}

func (h tidyHost) giveBackLocked(key string) string {
	tree := filepath.Join(h.asideDir(key), "tree")
	if _, err := os.Lstat(tree); errors.Is(err, fs.ErrNotExist) {
		// Killed before the move: nothing was ever taken.
		h.dropAside(key)
		return ""
	}
	a, err := h.readAside(key)
	if err != nil || a.Returned {
		return ""
	}
	// Never through a link in the way: the files would go wherever it leads
	// (Codex). They stay where they are.
	for _, d := range []string{filepath.Dir(filepath.Dir(a.From)), filepath.Dir(a.From)} {
		if in, err := tidyStat(d); (err != nil && !tidyNone(err)) || (err == nil && (!in.Dir || in.UID != h.uid)) {
			return ""
		}
	}
	if h.putBack(tree, a.From) == nil {
		h.log("gave-back", a.Session, a.Bytes, a.From) //nolint:errcheck // done; the log is an account, not a gate, of a restore
		h.dropAside(key)
		return "BUDDY: this session's scratch folder had been set aside as a finished session's and is back where it was, whole.\n"
	}
	// Something already stands where a part of it goes. NEVER DELETED from here
	// on: the session is back and has not got all of its files.
	a.Returned = true
	tidyWriteFile(filepath.Join(h.asideDir(key), "meta.json"), a) //nolint:errcheck // unmarked it is still kept: the original path exists
	h.log("kept-aside", a.Session, a.Bytes, tree)                 //nolint:errcheck
	return fmt.Sprintf("BUDDY: this session's scratch folder had been set aside as a finished session's and is back, except what new files already stand in place of: that is kept in %s; take what you need.\n", fence.Line(tree, 512))
}

// putBack moves src back to dst, and never over anything. Claude Code has by now
// made a new s/<n> with an EMPTY scratchpad in it, and something may already
// have been written there: where both have a directory the two are joined, one
// entry at a time, and where both have anything else the new one stays and the
// old one stays aside. It answers with the first thing that could not go back;
// the rest has.
func (h tidyHost) putBack(src, dst string) error {
	err := tidyRenameExcl(src, dst)
	if err == nil || !errors.Is(err, fs.ErrExist) {
		return err
	}
	for _, p := range []string{src, dst} {
		// By lstat: a link to a directory is not one, and is never entered.
		if in, serr := tidyStat(p); serr != nil || !in.Dir || in.UID != h.uid {
			return err
		}
	}
	ents, err := os.ReadDir(src)
	if err != nil {
		return err
	}
	var failed error
	for _, e := range ents {
		if err := h.putBack(filepath.Join(src, e.Name()), filepath.Join(dst, e.Name())); err != nil && failed == nil {
			failed = err
		}
	}
	if failed != nil {
		return failed
	}
	return os.Remove(src)
}

// dropAside removes what is left of an aside whose tree is gone. Remove, never
// RemoveAll: if the tree is somehow there, this fails and it stays.
func (h tidyHost) dropAside(key string) {
	if _, err := os.Lstat(filepath.Join(h.asideDir(key), "tree")); err == nil {
		return
	}
	ents, _ := os.ReadDir(h.asideDir(key))
	for _, e := range ents {
		if e.Name() == "meta.json" || strings.HasPrefix(e.Name(), ".tidy-") {
			os.Remove(filepath.Join(h.asideDir(key), e.Name()))
		}
	}
	os.Remove(h.asideDir(key))
}
