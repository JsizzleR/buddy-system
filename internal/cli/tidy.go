package cli

// buddy tidy: clear what FINISHED sessions leave behind (D-300).
//
// WHY. The operator, 2026-12-23: disk space kept running out across several
// projects because sessions leave files and processes behind, "buddy system
// should help avoid that and manage that/clean that up so i dont have to keep
// figuring it out". Measured that day on a 460 GB disk with 34 GB free: 25 GB
// of Claude Code scratch folders in 385 directories, nearly all under two days
// old, so an age rule finds nothing and what is needed is "this session has
// ended", which only the ledger knows.
//
// WHAT MAY GO, AND WHO SAID SO. The operator answered the list in the record
// ("yes, build the cleanup as listed"): automatically, a finished session's own
// scratch folder and nothing else; on a typed command, a leftover process of an
// ended session (D-027 amended that far and no further) and a finished
// worktree. Everything else is only shown.
//
// THE SHAPE OF EVERY CHECK IS "KEEP UNLESS PROVEN". A check that could not be
// made is a reason to keep, never a pass: an unreadable ledger, an lsof that
// did not list this very process, a record that does not parse, a process
// table that would not come. Two reviews of the design raised 22 ways to
// delete something still wanted, and most were a check that passed without
// having been made.
//
// OFF UNTIL `buddy tidy init`. With no ~/.buddy/tidy/config.json every hook
// looks for that one file (beat and busy: for one folder) and writes nothing, so a machine whose operator never
// asked for this behaves exactly as before. That is the memory slot's rule
// (D-238), and its reason is stronger here: this deletes.
//
// NOT THE LEDGER. The state is under ~/.buddy/tidy: a scratch folder and a
// process belong to the machine, while a ledger belongs to one repository
// (D-001), and a schema bump would make every older binary refuse (D-037).

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/JsizzleR/buddy-system/internal/fence"
	"github.com/JsizzleR/buddy-system/internal/store"
)

const (
	tidyDirRel        = ".buddy/tidy"
	tidyConfigVersion = 1

	// tidyGrace is how long a session must have been over, and its folder
	// still, before the folder is set aside; tidyHold is how long it then lies
	// aside before it is deleted. Six hours is the operator's answer: at 24
	// only 0.9 GB of 24.7 was old enough, at 2 a successor was still reading
	// its predecessor's files (it happened twice the day this was asked for).
	tidyGrace = 6 * time.Hour
	tidyHold  = time.Hour
	// tidyEvery is how often a session start may run the automatic pass, for
	// the whole machine.
	tidyEvery = time.Hour
	// tidyRetry is how soon one may run after a pass that did not end.
	tidyRetry = 15 * time.Minute
	// tidyLowGB is the free space under which a session start says so.
	tidyLowGB = 40.0

	tidyLogMax = 1 << 20
)

// tidyGraceMax is a year. Far past it the hours no longer fit a duration, and on
// amd64 that many come out NEGATIVE: every session then ended long enough ago.
const tidyGraceMax = 24 * 365

const usageTidy = "usage: buddy tidy   (list what finished sessions left on this machine, with sizes; changes nothing)\n" +
	"       buddy tidy init --dry-run [--grace-hours <n>] [--low-gb <n>]   (what switching it on, or these settings, would do: every folder the first pass would set aside; changes nothing)\n" +
	"       buddy tidy init [--grace-hours <n>] [--low-gb <n>] [--off]   (the OPERATOR's act: turn it on, ~/.buddy/tidy: a finished session's scratch folder is then set aside <n> hours after it ended (default 6, at least 1) and deleted an hour or more later, and a session start says when under <n> GB of disk is free (default 40); --off turns it off and deletes nothing)\n" +
	"       buddy tidy --scratch [--session <id>] [--yes | --dry-run]   (the finished sessions' scratch folders; --yes sets aside and deletes now what the automatic pass would, by the same checks; --dry-run, here and below: only list, and note nothing down)\n" +
	"       buddy tidy --processes [--session <id>] [--own-folders] [--pid <n>] [--yes | --dry-run]   (leftover processes recorded under an ended session; --yes asks each to quit, SIGTERM; --own-folders: only those running in that session's own scratch folder or worktree; --pid: only that one, which may then be a server that is listening)\n" +
	"       buddy tidy --worktrees [--session <id>] [--yes | --dry-run]   (this repository's worktrees whose sessions ended and whose work is on main; --yes runs `git worktree remove`, never forced, and keeps the branch)\n" +
	"       buddy tidy --keep <path>   (never set this folder, or anything in it, aside)\n" +
	"       buddy tidy --auto   (the SessionStart hook's: at most once an hour, silent)"

// tidyConfig is ~/.buddy/tidy/config.json, written by init and --keep alone.
type tidyConfig struct {
	Version    int      `json:"version"`
	Since      int64    `json:"since"` // unix seconds of the first init: a folder born later owes a record
	GraceHours float64  `json:"grace_hours"`
	LowGB      float64  `json:"low_gb"`
	Keep       []string `json:"keep,omitempty"`
}

func (c tidyConfig) grace() time.Duration { return time.Duration(c.GraceHours * float64(time.Hour)) }

// tidySessionID is the shape an id must have to name a file here. It is
// narrower than fence.ValidSessionID, which allows `.`: an id of ".." would
// put a session's folder in the state directory itself.
var tidySessionID = regexp.MustCompile(`^[0-9A-Za-z][0-9A-Za-z_-]{7,127}$`)

// tidyKey is the file name a session's state goes under. Folded, because the
// default macOS volume is: two spellings of one id would share a file and not
// know it. Every record carries the id as written, and a reader compares it.
func tidyKey(id string) (string, bool) {
	if !tidySessionID.MatchString(id) {
		return "", false
	}
	return store.Fold(id), true
}

// tidyHost is the machine as tidy reads it. Every field is a seam: a test
// builds a machine of its own, and must never read, move or signal anything on
// the one it runs on.
type tidyHost struct {
	home string // $HOME
	dir  string // <home>/.buddy/tidy
	tmp  string // /private/tmp/claude-<uid>, Claude Code's own temporary root
	uid  int
	now  func() time.Time
	// clock is this boot's id and a monotonic reading in nanoseconds that
	// counts sleep. Every wait is measured on it as well as on the wall clock:
	// one forward step of the wall clock would otherwise finish the six hours
	// and the hour aside together (the Fable design read, 10).
	clock func() (boot string, mono int64, ok bool)
	// procs is the whole process table; text is one process's arguments and
	// environment, in memory only and never printed (D-065).
	procs func() ([]tidyProcRow, bool)
	text  func(pid int) (tidyProcText, bool)
	// open lists the files and working directories this user's processes hold.
	open func() (tidyOpenFiles, error)
	// signal is SIGTERM to one pid.
	signal func(pid int) error
	free   func(path string) (free, total uint64, err error)
	// wait is how long a pass waits for the mover's lock before it gives up.
	wait time.Duration
	// starting is the session whose start runs this pass, "" for any other: its
	// folder is not touched. Claude Code runs a start's hooks side by side, so a
	// resumed session's `buddy hello` may not have written yet that it is back;
	// taken then, the folder came back a tool call later and the session ran
	// without its own TMPDIR.
	starting string
	self     int
	env      Env
}

// tidyProcRow is one row of the process table.
type tidyProcRow struct {
	PID, PPID, UID int
	Born           int64
	Comm           string
	Zombie         bool
	// Launchd: started by launchd itself, as against orphaned to it. ppid 1
	// says neither (leftover-report.py measured 431 of 452). False when the
	// kernel would not say.
	Launchd bool
	// Unsure: the kernel would not say, so an orphan's parent may have been
	// launchd all along. Kept by, never signalled on.
	Unsure bool
}

// tidyProcText is a process's arguments and environment. EnvKnown is false
// where the kernel withholds the environment: Apple's own binaries (/bin/sh,
// /bin/zsh, sleep), which is most of what a Bash call leaves behind.
type tidyProcText struct {
	Names    []string // exec path, argv[0]
	Args     []string
	Env      []string
	EnvKnown bool
}

func tidyHostOf(env Env) (tidyHost, error) {
	home := env.getenv("HOME")
	if home == "" || !filepath.IsAbs(home) {
		return tidyHost{}, errors.New("no HOME: there is nowhere to keep ~/" + tidyDirRel)
	}
	// The state directory by its real name: what lies aside is looked for among
	// the open files, and the kernel names those by theirs.
	dir := filepath.Join(home, tidyDirRel)
	if real, err := filepath.EvalSymlinks(dir); err == nil {
		dir = real
	} else if real, err := filepath.EvalSymlinks(home); err == nil {
		dir = filepath.Join(real, tidyDirRel)
	}
	h := tidyHost{
		home: home, dir: dir,
		tmp:    fmt.Sprintf("/private/tmp/claude-%d", os.Getuid()),
		uid:    os.Getuid(),
		now:    func() time.Time { return nowOf(env) },
		clock:  readTidyClock,
		procs:  readTidyProcs,
		text:   readTidyProcText,
		signal: func(pid int) error { return syscall.Kill(pid, syscall.SIGTERM) },
		free:   readDiskFree,
		wait:   10 * time.Second,
		self:   os.Getpid(),
		env:    env,
	}
	if env.TidyTmp != "" {
		h.tmp = env.TidyTmp
	}
	h.open = func() (tidyOpenFiles, error) { return readOpenFiles(h.uid, h.self) }
	return h, nil
}

// config reads config.json. on is false, with no error, when there is none.
func (h tidyHost) config() (c tidyConfig, on bool, err error) {
	b, err := os.ReadFile(filepath.Join(h.dir, "config.json"))
	if errors.Is(err, fs.ErrNotExist) {
		return c, false, nil
	}
	if err != nil {
		return c, false, err
	}
	if err := json.Unmarshal(b, &c); err != nil {
		return c, false, fmt.Errorf("%s does not parse: %w", filepath.Join(h.dir, "config.json"), err)
	}
	// Every figure is checked on the way in as well as at init: a hand edit
	// that lost grace_hours reads as 0, and 0 hours of grace deletes the
	// folder of a session that ended a second ago.
	if c.Version != tidyConfigVersion || c.Since <= 0 || !(c.GraceHours >= 1 && c.GraceHours <= tidyGraceMax) || !(c.LowGB >= 0) {
		return c, false, fmt.Errorf("%s is not one this buddy wrote (version %d, grace_hours %v, low_gb %v)",
			filepath.Join(h.dir, "config.json"), c.Version, c.GraceHours, c.LowGB)
	}
	return c, true, nil
}

// tidyWriteFile replaces path whole, through a synced temporary file.
func tidyWriteFile(path string, v any) error { return tidyWrite(path, v, true) }

// tidyReplaceFile is the same without the sync, for a session's record, which a
// Stop hook writes at every turn's end: after a power cut the file may be empty
// or an older one. An empty one does not parse, which keeps; an older one
// names a boot that is over.
func tidyReplaceFile(path string, v any) error { return tidyWrite(path, v, false) }

func tidyWrite(path string, v any, sync bool) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tidy-*.tmp")
	if err != nil {
		return err
	}
	_, werr := tmp.Write(b)
	if werr == nil && sync {
		werr = tmp.Sync()
	}
	if cerr := tmp.Close(); werr == nil {
		werr = cerr
	}
	if werr == nil {
		werr = os.Rename(tmp.Name(), path)
	}
	if werr != nil {
		os.Remove(tmp.Name())
	}
	return werr
}

// tidyLock takes one of the state directory's locks: "auto.lock", held by the
// hook line's pass from its start to its end; "lock", held by
// whoever moves or deletes, and "records.lock", held for the moment a record is
// merged. ok is false when it could not be had in time.
func (h tidyHost) lock(name string, wait time.Duration) (release func(), ok bool) {
	f, err := os.OpenFile(filepath.Join(h.dir, name), os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, false
	}
	deadline := time.Now().Add(wait)
	for {
		err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			return func() { f.Close() }, true
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) || !time.Now().Before(deadline) {
			f.Close()
			return nil, false
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// log writes one line and syncs it BEFORE the act it names. A log that cannot
// be written stops the act: the operator is owed the account of what was
// deleted, and a full disk, the very state this exists for, is where an
// unsynced line is lost.
func (h tidyHost) log(act, session string, bytes int64, what string) error {
	path := filepath.Join(h.dir, "log")
	if fi, err := os.Stat(path); err == nil && fi.Size() > tidyLogMax {
		if err := os.Rename(path, path+".1"); err != nil {
			return err
		}
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o600)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(f, "%s %s session=%s bytes=%d %s\n", h.now().UTC().Format(time.RFC3339), act,
		fence.Line(session, 128), bytes, fence.Line(what, 512))
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

// tidyFlags is the verb's command line.
type tidyFlags struct {
	scratch, processes, worktrees, auto, yes, dry, own bool
	session, keep                                      string
	pid                                                int
}

func cmdTidy(args []string, env Env) error {
	if len(args) > 0 && args[0] == "init" {
		return tidyInit(args[1:], env)
	}
	var f tidyFlags
	fl := flag.NewFlagSet("tidy", flag.ContinueOnError)
	fl.BoolVar(&f.scratch, "scratch", false, "")
	fl.BoolVar(&f.processes, "processes", false, "")
	fl.BoolVar(&f.worktrees, "worktrees", false, "")
	fl.BoolVar(&f.auto, "auto", false, "")
	fl.BoolVar(&f.yes, "yes", false, "")
	fl.BoolVar(&f.dry, "dry-run", false, "")
	fl.BoolVar(&f.own, "own-folders", false, "")
	fl.StringVar(&f.session, "session", "", "")
	fl.StringVar(&f.keep, "keep", "", "")
	fl.IntVar(&f.pid, "pid", 0, "")
	if help, err := parseFlags(fl, args, usageTidy, env); help || err != nil {
		return err
	}
	if err := noStray("tidy", fl, usageTidy); err != nil {
		return err
	}
	given := map[string]bool{}
	fl.Visit(func(x *flag.Flag) { given[x.Name] = true })
	if why := f.refusal(given); why != "" {
		return usageRefusal(why, usageTidy)
	}
	h, err := tidyHostOf(env)
	if err != nil {
		return err
	}
	if runtime.GOOS != "darwin" {
		if f.auto {
			return nil
		}
		return errors.New("tidy works on macOS only: here it cannot tell whether a process still holds a file, so it lists, deletes and ends nothing")
	}
	return h.carryOut(f)
}

// refusal says why this combination is not one tidy understands. Refused, not
// guessed at: `tidy --yes` alone must never mean "all three".
func (f tidyFlags) refusal(given map[string]bool) string {
	modes := 0
	for _, n := range []string{"scratch", "processes", "worktrees", "auto", "keep"} {
		if given[n] {
			modes++
		}
	}
	switch {
	case modes > 1:
		return "one of --scratch, --processes, --worktrees, --keep and --auto at a time; nothing was done"
	case f.yes && f.dry:
		return "--yes does it and --dry-run does nothing: one of the two; nothing was done"
	case f.dry && (f.auto || given["keep"]):
		return "--dry-run goes with a list, or with init: `buddy tidy init --dry-run` says what the automatic pass would do; nothing was done"
	case f.yes && !f.scratch && !f.processes && !f.worktrees:
		return "--yes acts on one list: name --scratch, --processes or --worktrees; nothing was done"
	case given["session"] && !tidySessionID.MatchString(f.session):
		return "--session takes one full session id; nothing was done"
	case given["session"] && !f.scratch && !f.processes && !f.worktrees:
		return "--session goes with --scratch, --processes or --worktrees; nothing was done"
	case (f.own || given["pid"]) && !f.processes:
		return "--own-folders and --pid go with --processes; nothing was done"
	case given["pid"] && f.pid <= 1:
		return "--pid takes one process id; nothing was done"
	case f.own && given["pid"]:
		return "--own-folders is for what nobody named and --pid names one: not both; nothing was done"
	case given["keep"] && f.keep == "":
		return "--keep takes a path; nothing was done"
	}
	return ""
}

// carryOut is what the command line asked for. Not named run, and its helpers not
// list, clear or auto: the fleet-reach scan (fleet_reach_test.go) walks calls by
// name, and what reads every fleet's ledger here must not share one with what
// the gate runs.
func (h tidyHost) carryOut(f tidyFlags) error {
	cfg, on, err := h.config()
	if f.auto {
		// The hook's arm says nothing and fails at nothing: it runs beside a
		// session start that must not learn of it.
		if err != nil || !on {
			return nil
		}
		// Whose start this is. Unread (typed at a terminal, a payload that does
		// not parse) nobody is spared, and the pass still asks each session last.
		if in, err := decodeHook(h.env); err == nil {
			h.starting, _ = tidyKey(in.SessionID)
		}
		return h.autoPass(cfg)
	}
	if err != nil {
		return err
	}
	if f.keep != "" {
		return h.keepPath(cfg, on, f.keep)
	}
	if !on && f.yes {
		return errors.New("tidy is not switched on here, so there is no record of which session a folder or a process belongs to; `buddy tidy init` (the operator's act) switches it on; nothing was done")
	}
	if !on {
		// A machine that never ran init still gets the list: judged by the
		// default grace, with every folder an "older" one.
		if cfg, err = h.defaults(); err != nil {
			return err
		}
		f.dry = true // nothing acts, so nothing is noted down for a later --yes either
	}
	switch {
	case f.scratch:
		return h.scratchVerb(cfg, f)
	case f.processes:
		return h.processesVerb(cfg, f)
	case f.worktrees:
		return h.worktreesVerb(cfg, f)
	}
	return h.printList(cfg, on)
}

// offPath is the config as --off left it. Removed, it took the paths somebody
// asked to keep with it, and switched on again tidy set those folders aside.
func (h tidyHost) offPath() string { return filepath.Join(h.dir, "config.off.json") }

// defaults is what init writes where tidy is off and nothing is asked for: the
// standing settings, or those it had when it was last on, and what was kept then.
// Kept without the hours, 24 of them came back as 6.
func (h tidyHost) defaults() (tidyConfig, error) {
	c := tidyConfig{Version: tidyConfigVersion, Since: h.now().Unix(), GraceHours: tidyGrace.Hours(), LowGB: tidyLowGB}
	var was tidyConfig
	b, err := os.ReadFile(h.offPath())
	if errors.Is(err, fs.ErrNotExist) {
		return c, nil
	}
	if err == nil {
		err = json.Unmarshal(b, &was)
	}
	if err != nil {
		return c, fmt.Errorf("%s may name what you asked to keep and cannot be read; mend it, or take it away: %w", h.offPath(), err)
	}
	c.Keep = was.Keep
	if was.GraceHours >= 1 && was.GraceHours <= tidyGraceMax && was.LowGB >= 0 {
		c.GraceHours, c.LowGB = was.GraceHours, was.LowGB
	}
	return c, nil
}

// settings is what is in force (on false: nothing is) and what init would write
// over it. One answer for init and for its dry run.
func (h tidyHost) settings(grace, low float64, given map[string]bool) (now, next tidyConfig, on bool, err error) {
	now, on, err = h.config()
	if err != nil {
		return now, next, false, err // never written over: it may hold the operator's keep list
	}
	next = now
	if !on {
		if next, err = h.defaults(); err != nil {
			return now, next, false, err
		}
	}
	if given["grace-hours"] {
		next.GraceHours = grace
	}
	if given["low-gb"] {
		next.LowGB = low
	}
	return now, next, on, nil
}

func tidyInit(args []string, env Env) error {
	fl := flag.NewFlagSet("tidy init", flag.ContinueOnError)
	grace := fl.Float64("grace-hours", 0, "")
	low := fl.Float64("low-gb", 0, "")
	off := fl.Bool("off", false, "")
	dry := fl.Bool("dry-run", false, "")
	if help, err := parseFlags(fl, args, usageTidy, env); help || err != nil {
		return err
	}
	if err := noStray("tidy init", fl, usageTidy); err != nil {
		return err
	}
	given := map[string]bool{}
	fl.Visit(func(x *flag.Flag) { given[x.Name] = true })
	switch {
	case *off && len(given) > 1:
		return usageRefusal("--off goes alone; nothing was changed", usageTidy)
	case given["grace-hours"] && !(*grace >= 1 && *grace <= tidyGraceMax):
		return usageRefusal("--grace-hours is 1 or more: a session that just ended may have a successor reading its files; nothing was changed", usageTidy)
	case given["low-gb"] && !(*low >= 0 && *low <= 1e6):
		return usageRefusal("--low-gb is 0 (never say it) or more; nothing was changed", usageTidy)
	}
	h, err := tidyHostOf(env)
	if err != nil {
		return err
	}
	if runtime.GOOS != "darwin" {
		return errors.New("tidy works on macOS only; nothing was changed")
	}
	if *dry {
		// Before init and beside it, never a switch inside it: init's first act
		// is to make the directories, and its second the lock's file.
		return h.preview(*grace, *low, given)
	}
	return h.init(*grace, *low, given, *off)
}

func (h tidyHost) init(grace, low float64, given map[string]bool, off bool) error {
	path := filepath.Join(h.dir, "config.json")
	if off {
		// FIRST, and with no lock: a pass holds that for a look and twenty
		// folders at a time and reads the config before each lot, so waiting for
		// it answered "still on, try again" while it went on deleting (the final
		// Fable read, 2).
		err := os.Rename(path, h.offPath())
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		busy := ""
		if err == nil {
			// AGAIN, behind the lock: a --keep that had read "on" writes it back.
			release, ok := h.lock("lock", h.wait)
			err = os.Rename(path, h.offPath())
			if ok {
				release()
			} else {
				busy = " A pass that is running ends with the folders it has in hand."
			}
			if err != nil && !errors.Is(err, fs.ErrNotExist) {
				return err
			}
		}
		fmt.Fprintf(h.env.Stdout, "tidy: off. This deleted nothing; your settings and what you asked to keep are remembered, and what was set aside is still in %s.%s\n", fence.Line(filepath.Join(h.dir, "aside"), 512), busy)
		return nil
	}
	for _, d := range []string{h.dir, filepath.Join(h.dir, "sessions"), filepath.Join(h.dir, "aside"), filepath.Join(h.dir, "trash")} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			return err
		}
	}
	// Under the lock --keep takes: read before it and written after it, the
	// config would lose the path somebody asked to keep in between.
	release, ok := h.lock("lock", h.wait)
	if !ok {
		return errors.New("a tidy pass is running; nothing was changed, try again")
	}
	defer release()
	_, cfg, _, err := h.settings(grace, low, given)
	if err != nil {
		return err
	}
	if err := tidyWriteFile(path, cfg); err != nil {
		return err
	}
	// config.off.json stays, and the next --off writes over it. Removed here, it
	// was the file an --off typed that moment had just made of this very config,
	// and what was kept was in neither (Codex).
	fmt.Fprintf(h.env.Stdout, "tidy: on (%s). A finished session's scratch folder is set aside %s hours after it ended and deleted an hour or more later, by the SessionStart hook line `buddy tidy --auto` (with no such line nothing goes by itself: install.sh --wire-hooks); a session start says when under %s GB is free. `buddy tidy` lists it all; the log is %s\n",
		fence.Line(path, 512), tidyNum(cfg.GraceHours), tidyNum(cfg.LowGB), fence.Line(filepath.Join(h.dir, "log"), 512))
	return nil
}

func tidyNum(f float64) string { return strconv.FormatFloat(f, 'f', -1, 64) }

func (h tidyHost) keepPath(cfg tidyConfig, on bool, p string) error {
	if !on {
		return errors.New("tidy is not switched on here, so nothing is ever set aside and there is nothing to keep it from")
	}
	if !filepath.IsAbs(p) {
		p = filepath.Join(h.env.Cwd, p)
	}
	// Under the lock from here: a pass moves folders, and one resolved before it
	// may be somewhere else after.
	release, ok := h.lock("lock", h.wait)
	if !ok {
		return errors.New("a tidy pass is running; nothing was changed, try again")
	}
	defer release()
	// Resolved, because /tmp is a link to /private/tmp and the folders are
	// compared by their real names. A path that does not resolve is refused:
	// kept under a name that matches nothing, it would protect nothing.
	real, err := filepath.EvalSymlinks(p)
	aside := h.takenFrom(real, h.realScratch(filepath.Clean(p)))
	switch {
	case aside != "":
		real = aside
	case err != nil:
		return fmt.Errorf("cannot keep %s: %w", fence.Line(p, 512), err)
	case tidyWithin(real, h.dir):
		return fmt.Errorf("cannot keep %s: it is tidy's own, and nothing there is a folder it may be asked to leave; nothing was changed", fence.Line(p, 512))
	}
	if wrong := tidyMisspelled(real); aside == "" && wrong != "" {
		return fmt.Errorf("cannot keep %s: %s is not how that directory lists it (upper and lower case count here), so what is kept would never be matched; nothing was changed", fence.Line(p, 512), fence.Line(wrong, 512))
	}
	// Read again under the lock: an --auto pass reads the config once.
	cfg, on, err = h.config()
	if err != nil || !on {
		return fmt.Errorf("the config changed while it was read; nothing was changed (%v)", err)
	}
	for _, k := range cfg.Keep {
		if k == real {
			fmt.Fprintf(h.env.Stdout, "tidy: already kept: %s\n", fence.Line(real, 512))
			return nil
		}
	}
	cfg.Keep = append(cfg.Keep, real)
	// Never what switches it on again: --off waits for no lock.
	if _, err := os.Lstat(filepath.Join(h.dir, "config.json")); err != nil {
		return errors.New("tidy was switched off meanwhile; nothing was changed")
	}
	if err := tidyWriteFile(filepath.Join(h.dir, "config.json"), cfg); err != nil {
		return err
	}
	if aside != "" {
		fmt.Fprintf(h.env.Stdout, "tidy: it lies aside, in %s: it is not deleted, and a later pass puts it back\n", fence.Line(filepath.Join(h.dir, "aside"), 512))
	}
	fmt.Fprintf(h.env.Stdout, "tidy: kept from now on: %s (to undo, take it out of \"keep\" in %s)\n",
		fence.Line(real, 512), fence.Line(filepath.Join(h.dir, "config.json"), 512))
	return nil
}

// takenFrom is the place a folder lying aside was taken from, when one of paths
// is that place, the folder, or something in either; "" when none is. The list
// prints where it lies, and kept by that name it was deleted all the same: the
// verdict compares where a folder belongs (the final Fable read, 1).
func (h tidyHost) takenFrom(paths ...string) string {
	ents, _ := os.ReadDir(filepath.Join(h.dir, "aside"))
	for _, e := range ents {
		a, err := h.readAside(e.Name())
		if err != nil {
			continue
		}
		for _, p := range paths {
			if p != "" && (tidyWithin(p, h.asideDir(e.Name())) || tidyWithin(p, a.From)) {
				return a.From
			}
		}
	}
	return ""
}

// tidyMisspelled is the first part of a path that its own directory lists under
// another spelling, or cannot be asked about; "" when there is none. The volume
// folds case and EvalSymlinks keeps what was typed.
func tidyMisspelled(p string) string {
	for d := filepath.Dir(p); p != d; p, d = d, filepath.Dir(d) {
		ents, err := os.ReadDir(d)
		if err != nil {
			return p
		}
		there := false
		for _, e := range ents {
			there = there || e.Name() == filepath.Base(p)
		}
		if !there {
			return p
		}
	}
	return ""
}

// tidyWithin says path is dir or inside it, by whole components.
func tidyWithin(path, dir string) bool {
	return path == dir || strings.HasPrefix(path, strings.TrimSuffix(dir, "/")+"/")
}

func tidySize(b int64) string {
	switch {
	case b >= 1e9:
		return fmt.Sprintf("%.1f GB", float64(b)/1e9)
	case b >= 1e6:
		return fmt.Sprintf("%.0f MB", float64(b)/1e6)
	default:
		return fmt.Sprintf("%.0f KB", float64(b)/1e3)
	}
}
