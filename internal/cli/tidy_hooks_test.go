//go:build darwin

package cli

// Tidy through the verbs the hooks run (D-300): what each writes, and that all
// of them write nothing until `tidy init`. The home and the temporary root are
// the test's own; the process table is the real one and is only read.

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/JsizzleR/buddy-system/internal/store"
)

type tidyHooks struct {
	t               *testing.T
	home, tmp, cwd  string
	pad, envFile    string
	now             time.Time
	anchor          store.ProcRef
	folder, session string
}

func newTidyHooks(t *testing.T) *tidyHooks {
	t.Helper()
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	k := &tidyHooks{t: t, home: filepath.Join(base, "home"), tmp: filepath.Join(base, "tmp", "claude-501"), cwd: filepath.Join(base, "plain"),
		envFile: filepath.Join(base, "env.sh"), now: time.Now(), anchor: store.ProcRef{PID: 4100, Born: 77}, session: tidySess}
	k.folder = filepath.Join(k.tmp, "s", tidyNumber(tidySess))
	k.pad = filepath.Join(k.folder, "scratchpad")
	for _, d := range []string{k.home, k.cwd, k.pad} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	return k
}

func (k *tidyHooks) run(args ...string) string {
	k.t.Helper()
	in, _ := json.Marshal(map[string]any{"session_id": k.session, "cwd": k.cwd, "scratchpad_dir": k.pad, "tool_name": "Read",
		"transcript_path": filepath.Join(k.home, "t.jsonl"), "hook_event_name": map[string]string{"hello": "SessionStart", "beat": "PostToolUse", "busy": "UserPromptSubmit", "idle": "Stop", "bye": "SessionEnd"}[args[0]]})
	var out, errw bytes.Buffer
	code := Run(args, Env{Stdin: bytes.NewReader(in), Stdout: &out, Stderr: &errw, Cwd: k.cwd, TidyTmp: k.tmp,
		Now:       func() time.Time { return k.now },
		Getenv:    func(n string) string { return map[string]string{"HOME": k.home, tidyEnvFile: k.envFile}[n] },
		Anchor:    func() (harnessProc, bool) { return harnessProc{Ref: k.anchor}, true },
		ProcAlive: func(store.ProcRef) bool { return false },
		ProcTable: func() ([]procEntry, int, bool) { return nil, 0, true },
		SockDir:   filepath.Join(k.home, "socks")})
	if code != 0 {
		k.t.Fatalf("%v: exit %d: %s", args, code, errw.String())
	}
	return out.String()
}

func (k *tidyHooks) record() tidyRecord {
	k.t.Helper()
	b, err := os.ReadFile(filepath.Join(k.home, tidyDirRel, "sessions", tidySess+".json"))
	var r tidyRecord
	if err == nil {
		err = json.Unmarshal(b, &r)
	}
	if err != nil {
		k.t.Fatal(err)
	}
	return r
}

// tree is every path under dir with its times: what a verb that writes nothing
// leaves as it was.
func tidyTreeOf(t *testing.T, dir string) string {
	t.Helper()
	var b strings.Builder
	err := filepath.WalkDir(dir, func(p string, _ fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		in, err := tidyStat(p)
		b.WriteString(p + " " + time.Unix(0, in.Newest).String() + "\n")
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return b.String()
}

func TestTidyHooksWriteNothingUntilInit(t *testing.T) {
	boundedParallel(t)
	k := newTidyHooks(t)
	all := func() {
		for _, v := range []string{"hello", "beat", "busy", "idle", "bye"} {
			if out := k.run(v); out != "" {
				t.Fatalf("%s said %q", v, out)
			}
		}
		k.run("tidy", "--auto")
	}
	before := tidyTreeOf(t, filepath.Dir(k.home))
	if all(); tidyTreeOf(t, filepath.Dir(k.home)) != before {
		t.Fatalf("written while off:\n%s\nwas\n%s", tidyTreeOf(t, filepath.Dir(k.home)), before)
	}
	// Control: the same hooks, once it is on.
	k.run("tidy", "init", "--low-gb", "0")
	if all(); k.record().Scans == 0 {
		t.Fatalf("control: %+v", k.record())
	}
	// And off again.
	k.run("tidy", "init", "--off")
	before = tidyTreeOf(t, filepath.Dir(k.home))
	if all(); tidyTreeOf(t, filepath.Dir(k.home)) != before {
		t.Fatal("written after --off")
	}
}

// A session in a directory with no ledger is recorded all the same: it is the
// start no row will ever show.
func TestTidyHooksRecordASessionWithNoLedger(t *testing.T) {
	boundedParallel(t)
	k := newTidyHooks(t)
	k.run("tidy", "init", "--low-gb", "1000000")
	if out := k.run("hello"); !strings.Contains(out, "BUDDY: the disk is LOW") {
		t.Fatalf("hello said %q", out)
	}
	r := k.record()
	in, _ := tidyStat(k.folder)
	if r.Scratch != k.pad || r.ScratchIno != in.Ino || r.ScratchBorn != in.Born || r.Started != k.now.Unix() || r.Boot == "" ||
		len(r.Harness) != 1 || r.Harness[0].PID != 4100 || r.Transcript == "" || r.EndWall != 0 {
		t.Fatalf("the start: %+v", r)
	}
	if b, _ := os.ReadFile(k.envFile); string(b) != "\nexport TMPDIR='"+k.pad+"/t/'\n" || !exists(filepath.Join(k.pad, "t")) {
		t.Fatalf("TMPDIR: %q", b)
	}
	k.now = k.now.Add(time.Minute)
	k.run("idle")
	if r = k.record(); r.Scans != 1 || r.EndWall != 0 {
		t.Fatalf("a turn's end: %+v", r)
	}
	k.run("bye")
	if r = k.record(); r.Scans != 2 || r.EndWall != k.now.Unix() || r.EndMono == 0 || r.EndBoot != r.Boot {
		t.Fatalf("the end: %+v", r)
	}
	if r.Started >= r.EndWall {
		t.Fatal("the end reads as a start")
	}
}

func TestTidyHooksNameTheLedgerAndSpeakInTheDigest(t *testing.T) {
	boundedParallel(t)
	k := newTidyHooks(t)
	f := newFixture(t)
	k.cwd = f.repo
	k.run("tidy", "init", "--low-gb", "1000000")
	k.run("init")
	out := k.run("hello")
	if !strings.HasPrefix(out, "BUDDY: you are session") || strings.Count(out, "the disk is LOW") != 1 {
		t.Fatalf("the digest: %q", out)
	}
	if r := k.record(); len(r.Ledgers) != 1 || !strings.HasSuffix(r.Ledgers[0], filepath.Join(".git", ledgerName)) || !exists(r.Ledgers[0]) {
		t.Fatalf("ledgers: %v", r.Ledgers)
	}
	k.run("hello")
	if r := k.record(); len(r.Ledgers) != 1 {
		t.Fatalf("named twice: %v", r.Ledgers)
	}
	if out := k.run("status", "--session", tidySess); !strings.Contains(out, "DISK         LOW:") {
		t.Fatalf("status: %s", out)
	}
}

// Every hook of a live session gives it back a folder that lies aside, whichever
// of them comes first.
func TestTidyHooksGiveTheFolderBack(t *testing.T) {
	boundedParallel(t)
	for _, v := range []string{"hello", "beat", "busy", "idle"} {
		t.Run(v, func(t *testing.T) {
			k := newTidyHooks(t)
			k.run("tidy", "init", "--low-gb", "0")
			dir := filepath.Join(k.home, tidyDirRel, "aside", tidySess)
			if err := os.MkdirAll(dir, 0o700); err != nil {
				t.Fatal(err)
			}
			os.WriteFile(filepath.Join(k.pad, "a.txt"), []byte("mine"), 0o600) //nolint:errcheck
			if err := tidyWriteFile(filepath.Join(dir, "meta.json"), tidyAside{Session: tidySess, From: k.folder}); err != nil {
				t.Fatal(err)
			}
			if err := os.Rename(k.folder, filepath.Join(dir, "tree")); err != nil {
				t.Fatal(err)
			}
			os.MkdirAll(k.pad, 0o700) //nolint:errcheck // as Claude Code does at a start
			k.run(v)
			if b, _ := os.ReadFile(filepath.Join(k.pad, "a.txt")); string(b) != "mine" || exists(dir) {
				t.Fatalf("not given back: %q", b)
			}
			if r := k.record(); r.Started != k.now.Unix() {
				t.Fatalf("no start on the record: %+v", r)
			}
		})
	}
}

// TMPDIR goes nowhere but into a plain directory of this user's in the folder.
func TestTidyLeavesTmpdirAlone(t *testing.T) {
	boundedParallel(t)
	for name, c := range map[string]struct {
		change func(k *tidyHooks)
		set    bool
	}{
		"CONTROL: a plain folder":           {func(*tidyHooks) {}, true},
		"CONTROL: made at an earlier start": {func(k *tidyHooks) { os.Mkdir(filepath.Join(k.pad, "t"), 0o700) }, true},     //nolint:errcheck
		"a link in its place":               {func(k *tidyHooks) { os.Symlink(k.home, filepath.Join(k.pad, "t")) }, false}, //nolint:errcheck
		"no env file":                       {func(k *tidyHooks) { k.envFile = "" }, false},
		"not a scratch folder tidy knows": {func(k *tidyHooks) {
			k.pad = filepath.Join(k.tmp, "s", "x", "scratchpad")
			os.MkdirAll(k.pad, 0o700) //nolint:errcheck
		}, false},
	} {
		t.Run(name, func(t *testing.T) {
			k := newTidyHooks(t)
			k.run("tidy", "init", "--low-gb", "0")
			at := k.envFile
			c.change(k)
			k.run("hello")
			if b, _ := os.ReadFile(at); (len(b) > 0) != c.set {
				t.Fatalf("the env file holds %q", b)
			}
		})
	}
}

func TestTidyRefusesWhatItDoesNotUnderstand(t *testing.T) {
	boundedParallel(t)
	k := newTidyHooks(t)
	try := func(args ...string) (string, error) {
		var out bytes.Buffer
		err := cmdTidy(args, Env{Stdin: strings.NewReader(""), Stdout: &out, Stderr: &out, Cwd: k.cwd, TidyTmp: k.tmp,
			Now: func() time.Time { return k.now }, Getenv: func(n string) string { return map[string]string{"HOME": k.home}[n] }})
		return out.String(), err
	}
	for _, args := range []string{"--yes", "--scratch --processes", "--scratch --auto", "--auto --yes", "--session " + tidySess, "--scratch --session ..",
		"--scratch --session lane", "--own-folders", "--pid 5", "--scratch --pid 5", "--processes --pid 1", "--processes --pid 0", "--processes --own-folders --pid 5",
		"--worktrees --keep /x", "extra", "--bogus", "init --grace-hours 0", "init --grace-hours 0.5", "init --grace-hours NaN", "init --low-gb -1", "init --off --low-gb 3", "init x",
		"--scratch --dry-run --yes", "--worktrees --yes --dry-run", "--processes --yes --dry-run", "--auto --dry-run", "--keep /x --dry-run", "init --off --dry-run", "init --dry-run --grace-hours 0", "--dry-run init"} {
		if out, err := try(strings.Fields(args)...); err == nil || !strings.Contains(err.Error(), "refused") {
			t.Errorf("tidy %s: %v\n%s", args, err, out)
		}
	}
	if _, err := try("--keep", ""); err == nil {
		t.Error("an empty --keep was taken")
	}
	if exists(filepath.Join(k.home, ".buddy")) {
		t.Fatal("a refusal wrote something")
	}
	// Off, nothing acts; and there is nothing to keep a path from.
	for _, args := range []string{"--scratch --yes", "--processes --yes", "--worktrees --yes", "--keep " + k.pad} {
		if out, err := try(strings.Fields(args)...); err == nil || !strings.Contains(err.Error(), "not switched on") {
			t.Errorf("tidy %s while off: %v\n%s", args, err, out)
		}
	}
	// Turned on twice, it keeps what was set and since when.
	if _, err := try("init", "--grace-hours", "8"); err != nil {
		t.Fatal(err)
	}
	if _, err := try("--keep", k.pad); err != nil {
		t.Fatal(err)
	}
	since := k.now.Unix()
	k.now = k.now.Add(time.Hour)
	if _, err := try("init", "--low-gb", "55"); err != nil {
		t.Fatal(err)
	}
	var c tidyConfig
	b, _ := os.ReadFile(filepath.Join(k.home, tidyDirRel, "config.json"))
	if json.Unmarshal(b, &c) != nil || c.GraceHours != 8 || c.LowGB != 55 || c.Since != since || len(c.Keep) != 1 || c.Keep[0] != k.pad {
		t.Fatalf("%s", b)
	}
	// A config somebody broke is said, and nothing is done by it or over it.
	path := filepath.Join(k.home, tidyDirRel, "config.json")
	os.WriteFile(path, []byte(`{"version":1,"since":5,"low_gb":40}`), 0o600) //nolint:errcheck
	for _, args := range []string{"", "--scratch --yes", "init"} {
		if _, err := try(strings.Fields(args)...); err == nil || !strings.Contains(err.Error(), "not one this buddy wrote") {
			t.Errorf("tidy %s with no grace in the config: %v", args, err)
		}
	}
}

// The bare verb is a list. It touches nothing it lists, and no ledger.
func TestTidyListChangesNothing(t *testing.T) {
	boundedParallel(t)
	m := newTidyMachine(t)
	m.finished(true)
	m.h.env.Cwd = m.repo
	m.write(filepath.Join(m.h.home, ".cache", "uv", "x"), strings.Repeat("x", 9000))
	m.table = []tidyProcRow{{PID: 900, PPID: 1, UID: m.h.uid, Born: 9, Comm: "node"}, {PID: 901, PPID: 1, UID: m.h.uid, Born: 9, Comm: "launched", Launchd: true}}
	m.texts[900] = tidyProcText{EnvKnown: true, Env: []string{"A=b"}}
	base := filepath.Dir(m.h.home)
	for _, f := range []tidyFlags{{}, {scratch: true}, {processes: true}} {
		m.out.Reset()
		before := tidyTreeOf(t, base)
		if err := m.h.carryOut(f); err != nil {
			t.Fatal(err)
		}
		if after := tidyTreeOf(t, base); after != before {
			t.Fatalf("%+v changed something:\n%s\nwas\n%s", f, after, before)
		}
	}
	m.out.Reset()
	if err := m.h.carryOut(tidyFlags{}); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"tidy: on;", "DISK: 500.0 GB free of 1000.0 GB\n", "1 may go", "session " + tidySess, "LEFTOVER PROCESSES", "  1 other orphan(s) with no proven owner", "WORKTREES", "uv's cache", "uv cache prune"} {
		if !strings.Contains(m.out.String(), want) {
			t.Fatalf("no %q in\n%s", want, m.out)
		}
	}
	// Control: the same folder, asked for.
	if err := m.h.carryOut(tidyFlags{scratch: true, yes: true, session: strings.ToUpper(tidySess)}); err != nil || exists(m.folder) {
		t.Fatalf("control: %v\n%s", err, m.out)
	}
}

// What is kept is compared by spelling, and the volume does not care how a path
// was typed: a promise under the wrong one would be broken at the next pass.
func TestTidyKeepsOnlyWhatIsSpelledAsItIs(t *testing.T) {
	boundedParallel(t)
	m := newTidyMachine(t)
	m.mkdir(filepath.Join(m.h.home, "Projects", "x"))
	typed := filepath.Join(m.h.home, "projects", "x")
	if _, err := os.Stat(typed); err != nil {
		t.Skip("this volume tells upper from lower case, so nothing can be mistyped")
	}
	if err := m.h.keepPath(m.config(nil), true, typed); err == nil || !strings.Contains(err.Error(), "is not how that directory lists it") || len(m.config(nil).Keep) != 0 {
		t.Fatalf("kept: %v %v", err, m.config(nil).Keep)
	}
	if err := m.h.keepPath(m.config(nil), true, filepath.Join(m.h.home, "Projects", "x")); err != nil || len(m.config(nil).Keep) != 1 {
		t.Fatalf("control: %v", err)
	}
	// And a grace past what a duration holds is not one.
	c := m.config(nil)
	c.GraceHours = tidyGraceMax + 1
	if err := tidyWriteFile(filepath.Join(m.h.dir, "config.json"), c); err != nil {
		t.Fatal(err)
	}
	if _, on, err := m.h.config(); on || err == nil {
		t.Fatalf("on = %v, %v", on, err)
	}
}

// An update that cannot be written leaves its mark, and the mark keeps the folder:
// what was lost may have been a start.
func TestTidyMarksAnUpdateItCouldNotWrite(t *testing.T) {
	boundedParallel(t)
	m := newTidyMachine(t)
	m.finished(true)
	if why := m.keep(); why != "" || exists(m.h.unsurePath(tidySess)) {
		t.Fatalf("control: %q", why)
	}
	release, ok := m.h.lock("records.lock", 10*time.Second)
	if !ok {
		t.Fatal("no lock")
	}
	err := m.h.updateRecord(tidySess, func(r *tidyRecord) { r.Started = m.now.Unix() })
	release()
	if err == nil || !exists(m.h.unsurePath(tidySess)) || !strings.Contains(m.keep(), "a note about its session was lost") {
		t.Fatalf("%v, kept because %q", err, m.keep())
	}
}

// On a full disk the record itself became the mark. The next start takes it up:
// the processes and ledgers of the session's first life are still asked about.
func TestTidyTakesUpARecordThatBecameItsMark(t *testing.T) {
	boundedParallel(t)
	m := newTidyMachine(t)
	m.finished(true)
	m.record(func(r *tidyRecord) { r.Procs = []tidyProc{{PID: 77, Born: 5, Name: "server"}} })
	if err := os.Rename(m.h.recordPath(tidySess), m.h.unsurePath(tidySess)); err != nil {
		t.Fatal(err)
	}
	m.h.start(tidySess, m.pad, m.transcript(tidySess), m.repo, harnessProc{Ref: store.ProcRef{PID: 88, Born: 6}})
	r, err := m.h.readRecord(tidySess)
	if err != nil || len(r.Procs) != 1 || !slices.Equal(r.Ledgers, []string{m.ledger()}) || r.Started != m.now.Unix() {
		t.Fatalf("%+v %v", r, err)
	}
	if exists(m.h.unsurePath(tidySess)) {
		t.Fatal("control: a start leaves no mark")
	}
	// One that cannot be read stays the mark.
	os.Remove(m.h.recordPath(tidySess)) //nolint:errcheck
	m.write(m.h.unsurePath(tidySess), "{")
	m.h.start(tidySess, m.pad, m.transcript(tidySess), m.repo, harnessProc{Ref: store.ProcRef{PID: 88, Born: 6}})
	if m.read(m.h.unsurePath(tidySess)) != "{" {
		t.Fatal("what an unreadable record held was forgotten")
	}
}

// The gate decodes the field tidy added to the payload, and must not fail on it:
// one of another type would have denied every call.
func TestTidyFieldCannotFailTheGate(t *testing.T) {
	boundedParallel(t)
	k := newTidyHooks(t)
	gate := func(pad string) (int, string) {
		var out, errw bytes.Buffer
		code := Run([]string{"gate"}, Env{Stdin: strings.NewReader(`{"session_id":"` + k.session + `","cwd":"` + k.cwd + `","tool_name":"Write","tool_input":{"file_path":"x"}` + pad + `}`),
			Stdout: &out, Stderr: &errw, Cwd: k.cwd, Now: func() time.Time { return k.now }, Getenv: func(n string) string { return map[string]string{"HOME": k.home}[n] }})
		return code, out.String() + errw.String()
	}
	code, said := gate("")
	for _, pad := range []string{`,"scratchpad_dir":5`, `,"scratchpad_dir":{"a":[]}`, `,"scratchpad_dir":null`} {
		if c, s := gate(pad); c != code || s != said || code != 0 {
			t.Fatalf("%s: %d %q, without it %d %q", pad, c, s, code, said)
		}
	}
	if c, _ := gate(`,"cwd":5`); c == 0 {
		if _, s := gate(`,"cwd":5`); s == said {
			t.Fatal("control: a field of the wrong type is never noticed here")
		}
	}
}
