package cli

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
)

// D-261 R3: the Stop reads its own input's background_tasks, so a PENDING
// mail wait silences the owed-mail line only while a running shell task is
// that wait's block. Every silence has its positive control in the same
// table: the same fixture with the list saying no block runs, held.

// stopPayloadTasks is stopPayload with background_tasks set to the raw JSON
// tasks; "" leaves the key out.
func stopPayloadTasks(session, cwd, tasks string) string {
	in := map[string]any{"session_id": session, "cwd": cwd, "hook_event_name": "Stop", "stop_hook_active": false}
	if tasks != "" {
		in["background_tasks"] = json.RawMessage(tasks)
	}
	b, _ := json.Marshal(in)
	return string(b)
}

// shellTask is one running run_in_background shell as D-261 measured it.
func shellTask(status, command string) string {
	b, _ := json.Marshal(map[string]any{"id": "b1", "type": "shell", "status": status, "description": "d", "command": command})
	return string(b)
}

const (
	mailBlockCmd  = "buddy wait --for-mail --until 20m --block" // the 41 characters D-261 saw
	fleetBlockCmd = "buddy fleet wait --for-mail --block"
)

func TestMailBlockOf(t *testing.T) {
	list := func(ts ...string) string { return "[" + strings.Join(ts, ",") + "]" }
	cases := []struct {
		name string
		raw  string // "" the key absent
		want taskRead
	}{
		// Condition 3: nothing to read answers as today.
		{"key absent", "", taskUnknown},
		{"null", "null", taskUnknown},
		{"an object, not a list", `{"type":"shell"}`, taskUnknown},
		{"a string, not a list", `"[]"`, taskUnknown},
		{"a list holding null", "[null]", taskUnknown},
		{"a list holding a string", `["buddy wait --for-mail --block"]`, taskUnknown},
		{"a shell entry with no command", `[{"type":"shell","status":"running"}]`, taskUnknown},
		{"a shell entry whose status is a number", `[{"type":"shell","status":1,"command":"x"}]`, taskUnknown},
		// null reads into a Go string without error (Codex code pass).
		{"a shell entry whose command is null", `[{"type":"shell","status":"running","command":null}]`, taskUnknown},
		{"a shell entry whose status is null", `[{"type":"shell","status":null,"command":"x"}]`, taskUnknown},
		{"an entry with no type", `[{}]`, taskUnknown},
		{"an entry whose type is null", `[{"type":null}]`, taskUnknown},
		{"an entry whose type is a number", `[{"type":1}]`, taskUnknown},
		// A valid empty list is an observation: no block runs.
		{"an empty list", "[]", taskNoMailBlock},
		{"the measured block, running", list(shellTask("running", mailBlockCmd)), taskMailBlock},
		// Condition 5: the spelling the Stop itself names when only the fleet owes.
		{"the fleet block, running", list(shellTask("running", fleetBlockCmd)), taskMailBlock},
		// The shell's word splitting, not the bytes (Codex code pass).
		{"a doubled space and a tab", list(shellTask("running", "buddy  wait\t--for-mail --block")), taskMailBlock},
		{"the fleet block, spaced", list(shellTask("running", "buddy fleet   wait --for-mail --block")), taskMailBlock},
		{"by path, inside the memory gate's admit", list(shellTask("running", "buddy mem admit test --wait 900 && { ~/bin/buddy wait --for-mail --until 2h --block; }")), taskMailBlock},
		{"the block beside another job", list(shellTask("running", "go test ./..."), shellTask("running", mailBlockCmd)), taskMailBlock},
		{"the block, finished", list(shellTask("completed", mailBlockCmd)), taskNoMailBlock},
		// A command cut before its tail: --block is not needed to be the block.
		{"cut short before --block", list(shellTask("running", "cd /a/long/path && buddy mem admit test --wait 900 && { buddy wait --for-mail --until")), taskMailBlock},
		{"no --for-mail is not the mail wait", list(shellTask("running", "buddy wait --block")), taskNoMailBlock},
		{"a claim wait's block", list(shellTask("running", "buddy wait --on r1 --ready HEAD --until 4h --block")), taskNoMailBlock},
		{"a timer's block", list(shellTask("running", "buddy wait --until 2h --block")), taskNoMailBlock},
		{"only another job", list(shellTask("running", "go test -p 4 ./internal/cli")), taskNoMailBlock},
		{"the memory gate's own --wait is not a wait", list(shellTask("running", "buddy mem admit test --wait 900 --for-mail --block")), taskNoMailBlock},
		// Not a shell: no command to test, skipped.
		{"an agent task", `[{"id":"a1","type":"agent","status":"running"}]`, taskNoMailBlock},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var raw json.RawMessage
			if tc.raw != "" {
				raw = json.RawMessage(tc.raw)
			}
			if got := mailBlockOf(raw); got != tc.want {
				t.Fatalf("mailBlockOf(%s) = %d, want %d", tc.raw, got, tc.want)
			}
		})
	}
	// Through the hook's own decoder, the field arrives raw.
	var h hookInput
	if err := json.Unmarshal([]byte(stopPayloadTasks("s", "/x", "["+shellTask("running", mailBlockCmd)+"]")), &h); err != nil {
		t.Fatal(err)
	}
	if mailBlockOf(h.BackgroundTasks) != taskMailBlock {
		t.Fatalf("decoded payload: want the block, got %q", h.BackgroundTasks)
	}
}

// The task text never reaches the hook's output: the marker in a running
// command is tested, and the hold that follows carries the hint alone.
const taskMarker = "zz-task-text-zz"

func TestStopReadsBackgroundTasksForAMailWait(t *testing.T) {
	hint := fmt.Sprintf(owedHint, "buddy wait")
	running := func(cmds ...string) string {
		var ts []string
		for _, c := range cmds {
			ts = append(ts, shellTask("running", c))
		}
		return "[" + strings.Join(ts, ",") + "]"
	}
	cases := []struct {
		name  string
		wait  []string // bravo's wait arguments; nil declares none
		tasks string   // background_tasks raw; "" absent
		held  bool
	}{
		// The positive control for every silence below: a pending mail
		// wait and a list naming no running block. The dead block's shape.
		{"a mail wait, an empty list: held", []string{"--for-mail", "--until", "2h"}, "[]", true},
		{"a mail wait, only another job running: held", []string{"--for-mail", "--until", "2h"}, running("go test " + taskMarker), true},
		{"a mail wait, its block finished: held", []string{"--for-mail", "--until", "2h"}, "[" + shellTask("completed", mailBlockCmd) + "]", true},
		{"a mail wait, its block running: quiet", []string{"--for-mail", "--until", "2h"}, running(mailBlockCmd + " --note " + taskMarker), false},
		{"a mail wait, the fleet spelling running: quiet", []string{"--for-mail", "--until", "2h"}, running(fleetBlockCmd), false},
		// Condition 3: no list to read is today's answer, the wait silences.
		{"a mail wait, the key absent: quiet", []string{"--for-mail", "--until", "2h"}, "", false},
		{"a mail wait, null: quiet", []string{"--for-mail", "--until", "2h"}, "null", false},
		{"a mail wait, not a list: quiet", []string{"--for-mail", "--until", "2h"}, `{"tasks":[]}`, false},
		{"a mail wait, a malformed entry: quiet", []string{"--for-mail", "--until", "2h"}, `[{"type":"shell","status":"running"}]`, false},
		// Condition 2: mail waits only. A timer and a claim wait silence
		// whatever the list says.
		{"a timer, an empty list: quiet", []string{"--until", "2h"}, "[]", false},
		{"a claim wait with no block, an empty list: quiet", []string{"--on", "other", "--until", "2h"}, "[]", false},
		// No wait at all: a running block in the list declares nothing.
		{"no wait, a mail block listed: held", nil, running(mailBlockCmd), true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			boundedParallel(t)
			f := newFixture(t)
			f.initAndHello(t)
			if _, errw, code := f.run(t, f.repo, "", "claim", "other", "--session", "sess-a", "--desc", "d", "--scope", "elsewhere"); code != 0 {
				t.Fatal(errw)
			}
			if _, errw, code := f.run(t, f.wtB, "", "claim", "item", "--session", "sess-b", "--desc", "d", "--scope", "pkg"); code != 0 {
				t.Fatal(errw)
			}
			f.asSession("sess-b", func() {
				if _, errw, code := f.run(t, f.wtB, "", "msg", "alpha", "READY"); code != 0 {
					t.Fatal(errw)
				}
				if tc.wait != nil {
					if _, errw, code := f.run(t, f.wtB, "", append([]string{"wait"}, tc.wait...)...); code != 0 {
						t.Fatal(errw)
					}
				}
			})
			out, errw, code := f.run(t, f.wtB, stopPayloadTasks("sess-b", f.wtB, tc.tasks), "idle")
			if code != 0 {
				t.Fatalf("idle: exit %d: %s", code, errw)
			}
			if strings.Contains(out+errw, taskMarker) {
				t.Fatalf("task text reached the output:\n%s\n%s", out, errw)
			}
			reason, blocked := stopBlock(t, out)
			if tc.held && reason != hint {
				t.Fatalf("want the hint alone as the reason, got blocked=%v:\n%q", blocked, reason)
			}
			if !tc.held && blocked {
				t.Fatalf("want no hold, got:\n%s", reason)
			}
		})
	}
}

// Condition 1: the list answers whether the mail wait's block runs; D-263's
// sample, read after, whether ANOTHER job will wake the session. Never both
// for one case: a dead mail wait under a job of its own is quiet by the
// sample for a session that coordinates nobody, and held for a coordinator,
// whom the sample never silences.
func TestStopDeadMailWaitThenTheJobSample(t *testing.T) {
	hint := fmt.Sprintf(owedHint, "buddy wait")
	running := "[" + shellTask("running", mailBlockCmd) + "]"
	cases := []struct {
		name        string
		coordinator bool
		job         bool   // a shell of its own, five minutes old
		tasks       string // background_tasks
		held        bool
	}{
		{"no job, the block gone: held", false, false, "[]", true},
		{"its own job, the block gone: quiet by the sample", false, true, "[]", false},
		{"a coordinator, its own job, the block gone: held", true, true, "[]", true},
		{"a coordinator, its own job, the block running: quiet", true, true, running, false},
		{"a coordinator, no job, the key absent: quiet", true, false, "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			boundedParallel(t)
			f := newFixture(t)
			if _, errw, code := f.run(t, f.repo, "", "init"); code != 0 {
				t.Fatal(errw)
			}
			if _, errw, code := f.run(t, f.repo, hookJSON("sess-a", f.repo, "", ""), "hello", "--label", "alpha"); code != 0 {
				t.Fatal(errw)
			}
			f.asProcess(500, 1, func() {
				if _, errw, code := f.run(t, f.wtB, hookJSON("sess-b", f.wtB, "", ""), "hello", "--label", "bravo"); code != 0 {
					t.Fatal(errw)
				}
			})
			slug, scope := "item", "pkg"
			if tc.coordinator {
				slug, scope = "orc-proj", ".buddy/slot/orc-proj"
			}
			if _, errw, code := f.run(t, f.wtB, "", "claim", slug, "--session", "sess-b", "--desc", "d", "--scope", scope); code != 0 {
				t.Fatal(errw)
			}
			f.asSession("sess-b", func() {
				if _, errw, code := f.run(t, f.wtB, "", "msg", "alpha", "READY"); code != 0 {
					t.Fatal(errw)
				}
				if _, errw, code := f.run(t, f.wtB, "", "wait", "--for-mail", "--until", "2h"); code != 0 {
					t.Fatal(errw)
				}
			})
			f.procs = []procEntry{
				{PID: 500, PPID: 1, Comm: "claude", Born: 1},
				{PID: 30, PPID: 500, Comm: "zsh", Born: f.clock.Add(-5 * time.Minute).UnixMicro()},
				{PID: 31, PPID: 30, Comm: "buddy", Born: f.clock.UnixMicro()},
			}
			f.self = 31
			if tc.job {
				f.procs = append(f.procs, procEntry{PID: 20, PPID: 500, Comm: "zsh", Born: f.clock.Add(-5 * time.Minute).UnixMicro()})
			}
			out, errw, code := f.run(t, f.wtB, stopPayloadTasks("sess-b", f.wtB, tc.tasks), "idle")
			if code != 0 {
				t.Fatalf("idle: exit %d: %s", code, errw)
			}
			want := hint
			if tc.coordinator {
				want = fmt.Sprintf(owedHintCoordinator, "buddy wait") // #193
			}
			reason, blocked := stopBlock(t, out)
			if tc.held && reason != want {
				t.Fatalf("want the hint alone as the reason, got blocked=%v:\n%q", blocked, reason)
			}
			if !tc.held && blocked {
				t.Fatalf("want no hold, got:\n%s", reason)
			}
		})
	}
}

// On two ledgers (stopBoth): a fleet mail wait is judged by the same list,
// and the fleet spelling the line names is its block.
func TestStopBothReadsBackgroundTasks(t *testing.T) {
	cases := []struct {
		name  string
		tasks string
		held  bool
	}{
		{"a fleet mail wait, an empty list: held", "[]", true},
		{"a fleet mail wait, its block running: quiet", "[" + shellTask("running", fleetBlockCmd) + "]", false},
		{"a fleet mail wait, the key absent: quiet", "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			boundedParallel(t)
			fe, _ := bothEnv(t)
			if _, errw, code := fe.hook(t, "hello", "sess-x", fe.repo); code != 0 {
				t.Fatal(errw)
			}
			fe.as(t, "sess-x", fe.repo, "fleet", "claim", "item", "--desc", "d", "--scope", ".buddy/slot/item")
			fe.as(t, "sess-x", fe.repo, "fleet", "msg", "orc-1", "READY")
			fe.as(t, "sess-x", fe.repo, "fleet", "wait", "--for-mail", "--until", "2h")
			out, errw, code := fe.run(t, fe.repo, stopPayloadTasks("sess-x", fe.repo, tc.tasks), "idle")
			if code != 0 {
				t.Fatalf("idle: %d %s", code, errw)
			}
			reason, blocked := stopBlock(t, out)
			if tc.held && reason != fmt.Sprintf(owedHint, "buddy fleet wait") {
				t.Fatalf("want the hint naming the fleet wait, got blocked=%v:\n%q", blocked, reason)
			}
			if !tc.held && blocked {
				t.Fatalf("want no hold:\n%s", reason)
			}
		})
	}
}
