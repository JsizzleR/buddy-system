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

// landMailWait lands bravo's mail wait the way a coordinator's turn does
// (#217): alpha replies, and bravo's inbox read drains it, so no Stop hold
// carries mail and the wait reads LANDED while no block has polled it.
func landMailWait(t *testing.T, f *fixture) {
	t.Helper()
	f.asSession("sess-a", func() {
		if _, errw, code := f.run(t, f.repo, "", "msg", "bravo", "ok"); code != 0 {
			t.Fatal(errw)
		}
	})
	f.asSession("sess-b", func() {
		if _, errw, code := f.run(t, f.wtB, "", "inbox"); code != 0 {
			t.Fatal(errw)
		}
		out, errw, code := f.run(t, f.wtB, "", "who", "sess-b")
		if code != 0 {
			t.Fatal(errw)
		}
		// The positive control that the fixture made the gap: the wait
		// is no longer PENDING.
		if !strings.Contains(out, "LANDED: mail #") {
			t.Fatalf("want bravo's wait LANDED:\n%s", out)
		}
	})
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
		// landed: alpha replies after the declaration and bravo reads its
		// inbox, so the wait has LANDED while its block has not yet polled.
		landed bool
	}{
		// The positive control for every silence below: a pending mail
		// wait and a list naming no running block. The dead block's shape.
		{"a mail wait, an empty list: held", []string{"--for-mail", "--until", "2h"}, "[]", true, false},
		{"a mail wait, only another job running: held", []string{"--for-mail", "--until", "2h"}, running("go test " + taskMarker), true, false},
		{"a mail wait, its block finished: held", []string{"--for-mail", "--until", "2h"}, "[" + shellTask("completed", mailBlockCmd) + "]", true, false},
		{"a mail wait, its block running: quiet", []string{"--for-mail", "--until", "2h"}, running(mailBlockCmd + " --note " + taskMarker), false, false},
		{"a mail wait, the fleet spelling running: quiet", []string{"--for-mail", "--until", "2h"}, running(fleetBlockCmd), false, false},
		// Condition 3: no list to read is today's answer, the wait silences.
		{"a mail wait, the key absent: quiet", []string{"--for-mail", "--until", "2h"}, "", false, false},
		{"a mail wait, null: quiet", []string{"--for-mail", "--until", "2h"}, "null", false, false},
		{"a mail wait, not a list: quiet", []string{"--for-mail", "--until", "2h"}, `{"tasks":[]}`, false, false},
		{"a mail wait, a malformed entry: quiet", []string{"--for-mail", "--until", "2h"}, `[{"type":"shell","status":"running"}]`, false, false},
		// #217: mail drained in the turn lands the wait before its block's
		// next poll. Its block still running: quiet; gone: held.
		{"a mail wait landed, its block still running: quiet", []string{"--for-mail", "--until", "2h"}, running(mailBlockCmd), false, true},
		{"a mail wait landed, the fleet spelling running: quiet", []string{"--for-mail", "--until", "2h"}, running(fleetBlockCmd), false, true},
		{"a mail wait landed, an empty list: held", []string{"--for-mail", "--until", "2h"}, "[]", true, true},
		{"a mail wait landed, only another job running: held", []string{"--for-mail", "--until", "2h"}, running("go test " + taskMarker), true, true},
		// Condition 2: mail waits only. A timer and a claim wait silence
		// whatever the list says.
		{"a timer, an empty list: quiet", []string{"--until", "2h"}, "[]", false, false},
		{"a claim wait with no block, an empty list: quiet", []string{"--on", "other", "--until", "2h"}, "[]", false, false},
		// No open wait in this ledger: a running block declares nothing
		// here; it may be another repository's wait (#217, Codex code pass).
		{"no wait, a mail block listed: held", nil, running(mailBlockCmd), true, false},
		{"no wait, an empty list: held", nil, "[]", true, false},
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
			if tc.landed {
				landMailWait(t, f)
			}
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
		landed      bool // landMailWait before the Stop (#217)
	}{
		{"no job, the block gone: held", false, false, "[]", true, false},
		{"its own job, the block gone: quiet by the sample", false, true, "[]", false, false},
		{"a coordinator, its own job, the block gone: held", true, true, "[]", true, false},
		{"a coordinator, its own job, the block running: quiet", true, true, running, false, false},
		{"a coordinator, no job, the key absent: quiet", true, false, "", false, false},
		// #217, the shape reported: a coordinator's mail drained in its
		// turn, its block not yet polled. Told to arm, it replaced the
		// declaration and the block's exit 4 woke it for nothing.
		{"a coordinator, the wait landed, its block still running: quiet", true, false, running, false, true},
		{"a coordinator, its own job, the wait landed, its block still running: quiet", true, true, running, false, true},
		{"a coordinator, the wait landed, the block gone: held", true, false, "[]", true, true},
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
			if tc.landed {
				landMailWait(t, f)
			}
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

// #194: a running subagent of a lane's own silences the owed-mail line, read
// from the same list. Its entry is the one Claude Code 2.1.347 sent, its
// description swapped for the marker no output may carry.
const (
	runningSubagent  = `{"id":"a74028441a815295f","type":"subagent","status":"running","description":"` + taskMarker + `","agent_type":"general-purpose"}`
	finishedSubagent = `{"id":"a74028441a815295f","type":"subagent","status":"completed","description":"` + taskMarker + `","agent_type":"general-purpose"}`
)

func TestSubagentWillWake(t *testing.T) {
	cases := []struct {
		name string
		raw  string // "" the key absent
		want bool
		mail taskRead // mailBlockOf's answer, which the new reading moves nowhere
	}{
		{"a running subagent alone", "[" + runningSubagent + "]", true, taskNoMailBlock},
		{"beside a running shell, the measured first Stop", "[" + shellTask("running", "sleep 50") + "," + runningSubagent + "]", true, taskNoMailBlock},
		{"beside the mail wait's block", "[" + runningSubagent + "," + shellTask("running", mailBlockCmd) + "]", true, taskMailBlock},
		{"beside a finished one, after it", "[" + runningSubagent + "," + finishedSubagent + "]", true, taskNoMailBlock},
		{"beside a type nobody measured", `[{"type":"workflow","status":"running"},` + runningSubagent + "]", true, taskNoMailBlock},
		// The positive reading, or nothing.
		{"the key absent", "", false, taskUnknown},
		{"null", "null", false, taskUnknown},
		{"an object, not a list", runningSubagent, false, taskUnknown},
		{"an empty list", "[]", false, taskNoMailBlock},
		{"a running shell alone", "[" + shellTask("running", "sleep 50") + "]", false, taskNoMailBlock},
		{"a finished subagent", "[" + finishedSubagent + "]", false, taskNoMailBlock},
		{"a status nobody measured", `[{"type":"subagent","status":"pending"}]`, false, taskNoMailBlock},
		{"a status in another case", `[{"type":"subagent","status":"Running"}]`, false, taskNoMailBlock},
		{"an unknown type", `[{"type":"agent","status":"running"}]`, false, taskNoMailBlock},
		{"a teammate, a workflow, a monitor", `[{"type":"teammate","status":"running"},{"type":"workflow","status":"running"},{"type":"monitor","status":"running"}]`, false, taskNoMailBlock},
		{"no status", `[{"type":"subagent"}]`, false, taskNoMailBlock},
		{"a null status", `[{"type":"subagent","status":null}]`, false, taskNoMailBlock},
		{"a status that is not a string", `[{"type":"subagent","status":["running"]}]`, false, taskNoMailBlock},
		// A shell or subagent entry that does not read, or one with no
		// type, spoils the list, in either order.
		{"a running one, then one with no status", "[" + runningSubagent + `,{"type":"subagent"}]`, false, taskNoMailBlock},
		{"one with no status, then a running one", `[{"type":"subagent"},` + runningSubagent + "]", false, taskNoMailBlock},
		{"a running one, then an entry with no type", "[" + runningSubagent + ",{}]", false, taskUnknown},
		{"a running one, then a shell with no command", "[" + runningSubagent + `,{"type":"shell","status":"running"}]`, false, taskUnknown},
		{"a running one, then null", "[" + runningSubagent + ",null]", false, taskUnknown},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var raw json.RawMessage
			if tc.raw != "" {
				raw = json.RawMessage(tc.raw)
			}
			if got := subagentWillWake(raw); got != tc.want {
				t.Fatalf("subagentWillWake(%s) = %v, want %v", tc.raw, got, tc.want)
			}
			if got := mailBlockOf(raw); got != tc.mail {
				t.Fatalf("mailBlockOf(%s) = %d, want %d", tc.raw, got, tc.mail)
			}
		})
	}
}

// Through the real Stop, on one ledger and on two. No harness process is
// registered, so D-263's sample says nothing and the list alone decides. The
// `[]` rows are the positive control of every silence: the same session, held.
func TestStopSkipsTheOwedLineUnderARunningSubagent(t *testing.T) {
	one := "[" + runningSubagent + "]"
	cases := []struct {
		name        string
		coordinator bool
		wait        bool // a pending mail wait, its block not in the list
		tasks       string
		held        bool
	}{
		{"a lane, nothing running: held", false, false, "[]", true},
		{"a lane, its subagent running: quiet", false, false, one, false},
		{"a lane, its subagent finished: held", false, false, "[" + finishedSubagent + "]", true},
		{"a lane, an unknown type running: held", false, false, `[{"type":"workflow","status":"running","description":"` + taskMarker + `"}]`, true},
		{"a lane, a malformed entry beside it: held", false, false, "[" + runningSubagent + `,{"type":"subagent"}]`, true},
		{"a lane, the key absent: held", false, false, "", true},
		// D-261 R3's dead mail wait: quiet now by this reading, as it was
		// under a running test by the sample.
		// The first row proves the wait is pending: no list, and it silences
		// (Codex code pass: a refused declaration passed the other three).
		{"a lane, its mail wait pending, the key absent: quiet", false, true, "", false},
		{"a lane, its mail wait dead, nothing running: held", false, true, "[]", true},
		{"a lane, its mail wait dead, its subagent running: quiet", false, true, one, false},
		// A coordinator keeps its line, in its own words (#193).
		{"a coordinator, its subagent running: held", true, false, one, true},
		{"a coordinator, its mail wait dead, its subagent running: held", true, true, one, true},
	}
	for _, fleet := range []bool{false, true} {
		for _, tc := range cases {
			t.Run(fmt.Sprintf("fleet=%v/%s", fleet, tc.name), func(t *testing.T) {
				boundedParallel(t)
				slug := "item"
				if tc.coordinator {
					slug = "orc-proj"
				}
				claim := []string{"claim", slug, "--desc", "d", "--scope", ".buddy/slot/" + slug}
				wait := []string{"wait", "--for-mail", "--until", "2h"}
				var out, errw string
				var code int
				verb := "buddy wait"
				if fleet {
					verb = "buddy fleet wait"
					fe, _ := bothEnv(t)
					if _, errw, code := fe.hook(t, "hello", "sess-x", fe.repo); code != 0 {
						t.Fatal(errw)
					}
					fe.as(t, "sess-x", fe.repo, append([]string{"fleet"}, claim...)...)
					fe.as(t, "sess-x", fe.repo, "fleet", "msg", "orc-1", "READY")
					if tc.wait {
						if _, errw, code := fe.as(t, "sess-x", fe.repo, append([]string{"fleet"}, wait...)...); code != 0 {
							t.Fatal(errw)
						}
					}
					out, errw, code = fe.run(t, fe.repo, stopPayloadTasks("sess-x", fe.repo, tc.tasks), "idle")
				} else {
					f := newFixture(t)
					f.initAndHello(t)
					f.asSession("sess-b", func() {
						steps := [][]string{claim, {"msg", "alpha", "READY"}}
						if tc.wait {
							steps = append(steps, wait)
						}
						for _, args := range steps {
							if _, errw, code := f.run(t, f.wtB, "", args...); code != 0 {
								t.Fatal(errw)
							}
						}
					})
					out, errw, code = f.run(t, f.wtB, stopPayloadTasks("sess-b", f.wtB, tc.tasks), "idle")
				}
				if code != 0 {
					t.Fatalf("idle: exit %d: %s", code, errw)
				}
				if strings.Contains(out+errw, taskMarker) {
					t.Fatalf("task text reached the output:\n%s\n%s", out, errw)
				}
				want := fmt.Sprintf(owedHint, verb)
				if tc.coordinator {
					want = fmt.Sprintf(owedHintCoordinator, verb)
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
}
