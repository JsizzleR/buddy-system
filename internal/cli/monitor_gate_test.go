package cli

// #157 (D-245): Claude Code's Monitor tool runs `command`, "Shell command or
// script ... in the same shell environment as Bash", and the gate's matcher
// did not name it. A command Monitor reached `buddy gate` only by Claude
// Code's undocumented rewrite of it into a Bash call for a matcher that
// selects Bash (measured on 2.1.332, the Fable gate-verdict lens), a ws one
// never. The matcher now names it (scripts/gate-hook.py MATCHER), and these
// tests pin that the
// gate, once it is sent a Monitor payload, judges its command exactly as it
// judges a Bash one: every shell verdict here runs for both tools from one
// table, Bash being the positive control that the guard is armed at all.
//
// The gate reads tool_input.command for ANY tool but apply_patch (cli.go
// shellCmd, patch.go shellPatchRoute, memslot.go memIsShell), so the code
// needed no Monitor arm to READ it. What these tests guard against is a later
// narrowing of any of those reads to `tool_name == "Bash"`, or Monitor landing
// in readOnlyTools: each such mutant kills a Monitor row while the Bash row
// passes. The memory slot is the one place the tools differ (memCallOf): a
// Monitor call returns at once, so its booking must not be released by its
// own PostToolUse.
//
// The payload shape is the tool's own schema on 2.1.332 (command,
// description, timeout_ms, or ws instead of command), and its PreToolUse
// payload carrying tool_input.command was measured in a session on that
// build: the operator's issue-author hook, whose matcher names Monitor,
// refused a Monitor call by its command.

import (
	"encoding/json"
	"strings"
	"testing"
)

// shellTools are the tools whose command the gate judges as a shell's.
// Bash first: it is the control every Monitor row is compared with.
var shellTools = []string{"Bash", "Monitor"}

// toolHookJSON is a PreToolUse payload of tool carrying command, in the
// shape that tool's input has: Monitor's carries description and timeout_ms
// beside it (its schema requires both).
func toolHookJSON(tool, session, cwd, command string) string {
	in := map[string]any{"command": command}
	if tool == "Monitor" {
		in["description"] = "a watch"
		in["timeout_ms"] = 300000
	}
	b, _ := json.Marshal(map[string]any{"session_id": session, "cwd": cwd, "tool_name": tool, "tool_input": in})
	return string(b)
}

func TestMonitorTwinsTheBashPause(t *testing.T) {
	for _, tool := range shellTools {
		t.Run(tool, func(t *testing.T) {
			boundedParallel(t)
			f, plain := pausedBravo(t)
			// The home ledger's brake.
			wantGate(t, f, f.wtB, toolHookJSON(tool, "sess-b", f.wtB, "tail -f log"), true, "hold the line")
			// A literal cd into the governed repo from a plain cwd (D-138).
			cmd := "cd " + f.repo + " && tail -f log"
			wantGate(t, f, plain, toolHookJSON(tool, "sess-b", plain, cmd), true, "hold the line")
			wantGate(t, f, plain, toolHookJSON(tool, "sess-b", plain, "git -C "+f.repo+" log -1"), true, "hold the line")
			// Controls: the unpaused session's same calls pass, and the paused
			// one's command that reaches no ledger does too.
			wantGate(t, f, f.repo, toolHookJSON(tool, "sess-a", f.repo, "tail -f log"), false, "")
			wantGate(t, f, plain, toolHookJSON(tool, "sess-a", plain, cmd), false, "")
			wantGate(t, f, plain, toolHookJSON(tool, "sess-a", plain, "git -C "+f.repo+" log -1"), false, "")
			wantGate(t, f, plain, toolHookJSON(tool, "sess-b", plain, "cd "+plain+" && tail -f log"), false, "")
		})
	}
}

func TestMonitorTwinsTheBashShellPatchRefusal(t *testing.T) {
	for _, tool := range shellTools {
		t.Run(tool, func(t *testing.T) {
			boundedParallel(t)
			f := newFixture(t)
			f.initAndHello(t)
			patch := "apply_patch <<'EOF'\n" + patchText("*** Delete File: held.go\n") + "EOF\n"
			wantGate(t, f, f.repo, toolHookJSON(tool, "sess-a", f.repo, patch), true, "this "+tool+" command runs apply_patch")
			// Wrapped, as a watch would be.
			wantGate(t, f, f.repo, toolHookJSON(tool, "sess-a", f.repo, "while true; do "+strings.TrimSuffix(patch, "\n")+"\ndone"), true, "runs apply_patch")
			// From a plain cwd, a cd into the governed repo (the ungoverned arm).
			plain := t.TempDir()
			wantGate(t, f, plain, toolHookJSON(tool, "sess-a", plain, "cd "+f.repo+" && "+patch), true, "runs apply_patch")
			// False-denial controls: the word as data, and the same patch from
			// a plain cwd that reaches no ledger.
			wantGate(t, f, f.repo, toolHookJSON(tool, "sess-a", f.repo, "tail -f log | grep --line-buffered apply_patch"), false, "")
			wantGate(t, f, plain, toolHookJSON(tool, "sess-a", plain, patch), false, "")
		})
	}
}

func TestMonitorTwinsTheBashGHStackSlot(t *testing.T) {
	for _, tool := range shellTools {
		t.Run(tool, func(t *testing.T) {
			boundedParallel(t)
			f := newFixture(t)
			f.initAndHello(t)
			wantGate(t, f, f.repo, toolHookJSON(tool, "sess-a", f.repo, "gh stack rebase"), true, "Nobody holds")
			mustClaim(t, f, f.repo, "s", "sess-a", ".buddy/slot/gh-stack")
			// The holder passes; another session is refused naming it.
			wantGate(t, f, f.repo, toolHookJSON(tool, "sess-a", f.repo, "gh stack rebase"), false, "")
			wantGate(t, f, f.repo, toolHookJSON(tool, "sess-b", f.repo, "gh stack rebase"), true, `held by session alpha (slug "s"`)
			// A read-only gh stack subcommand needs no slot.
			wantGate(t, f, f.repo, toolHookJSON(tool, "sess-b", f.repo, "gh stack view"), false, "")
		})
	}
}

func TestMonitorTwinsTheBashAmbiguousIdentity(t *testing.T) {
	for _, tool := range shellTools {
		t.Run(tool, func(t *testing.T) {
			boundedParallel(t)
			f := newFixture(t)
			f.initAndHello(t)
			plain := t.TempDir()
			f.env = map[string]string{"CLAUDE_CODE_SESSION_ID": "claude-1", "CODEX_THREAD_ID": "codex-parent"}
			wantGate(t, f, plain, toolHookJSON(tool, "claude-1", plain, "cd "+f.repo+" && make"), true, "ambiguous")
			wantGate(t, f, plain, toolHookJSON(tool, "claude-1", plain, "cd "+plain+" && make"), false, "")
			// Control: a consistent identity's same call passes.
			f.env = map[string]string{"CLAUDE_CODE_SESSION_ID": "claude-1"}
			wantGate(t, f, plain, toolHookJSON(tool, "claude-1", plain, "cd "+f.repo+" && make"), false, "")
		})
	}
}

// The memory slot judges a heavy start made through either tool, and refuses
// the one that does not fit, telling a Monitor caller nothing about a
// run_in_background field its tool does not have.
func TestMonitorTwinsTheBashMemorySlot(t *testing.T) {
	for _, tool := range shellTools {
		t.Run(tool, func(t *testing.T) {
			boundedParallel(t)
			f, _ := memSlotFixture(t, 14)
			dir := t.TempDir()
			// 14 free, floor 4: one 6 GB test fits (8 left), a second does not.
			if reason, denied := gateVerdict(t, f, dir, toolHookJSON(tool, "s1", dir, "go test ./...")); denied {
				t.Fatalf("a start that fits is allowed: %s", reason)
			}
			if rows := memRows(t, f); len(rows) != 1 || rows[0].GB != 6 {
				t.Fatalf("the start is booked, 6 GB: %+v", rows)
			}
			reason, denied := gateVerdict(t, f, dir, toolHookJSON(tool, "s2", dir, "go test -count=1 ./..."))
			if !denied || !strings.Contains(reason, "MEMORY GATE: nothing in this call ran") {
				t.Fatalf("the start that does not fit is refused: denied=%v %q", denied, reason)
			}
			if got := strings.Contains(reason, "run_in_background"); got != (tool == "Bash") {
				t.Errorf("run_in_background named=%v for %s: %s", got, tool, reason)
			}
			if tool == "Monitor" && !strings.Contains(reason, "as the Monitor's command with timeout_ms past the wait") {
				t.Errorf("a Monitor's refusal says to send the admit as its command: %s", reason)
			}
			// A light watch is never the slot's.
			if _, denied := gateVerdict(t, f, dir, toolHookJSON(tool, "s2", dir, "tail -f log")); denied {
				t.Fatal("a light command is never refused by the slot")
			}
		})
	}
}

// A Monitor call's PostToolUse fires as its script STARTS (the tool returns
// "Monitor started"), so the beat there must not release its booking: the
// row is booked detached and fades, as a run_in_background Bash call's does.
// A foreground Bash call's row, released by the same beat, is the control.
// The cost, accepted in D-245 (the Fable gate-verdict lens reproduced it): a
// Monitor run that ends in seconds keeps its row until it fades, so a re-run
// can be refused where the Bash twin's is allowed; nor does a
// PostToolUseFailure release it, as it releases a failed Bash call's (D-238).
func TestMonitorBookingSurvivesItsOwnPostToolUse(t *testing.T) {
	boundedParallel(t)
	for _, ev := range []string{"PostToolUse", "PostToolUseFailure"} {
		t.Run(ev, func(t *testing.T) { monitorBookingAfter(t, ev) })
	}
}

func monitorBookingAfter(t *testing.T, ev string) {
	f, _ := memSlotFixture(t, 20)
	dir := t.TempDir()
	post := func(tool, session, id string) string {
		var m map[string]any
		json.Unmarshal([]byte(toolHookJSON(tool, session, dir, "go test ./...")), &m)
		m["hook_event_name"], m["tool_use_id"] = ev, id
		b, _ := json.Marshal(m)
		return string(b)
	}
	pre := func(tool, session, id string) string {
		var m map[string]any
		json.Unmarshal([]byte(toolHookJSON(tool, session, dir, "go test ./...")), &m)
		m["tool_use_id"] = id
		b, _ := json.Marshal(m)
		return string(b)
	}
	for _, c := range []struct {
		tool, postTool, session, id string
		detached, kept              bool
	}{
		{"Bash", "Bash", "sb", "tb", false, false},
		{"Monitor", "Monitor", "sm", "tm", true, true},
		// The old matcher's route: Claude Code rewrites a command Monitor's
		// PreToolUse into a Bash one (booked foreground), and its PostToolUse
		// on matcher "*" names Monitor, which must not release that row as
		// the script starts (before #157 it did).
		{"Bash", "Monitor", "sr", "tr", false, true},
	} {
		if reason, denied := gateVerdict(t, f, dir, pre(c.tool, c.session, c.id)); denied {
			t.Fatalf("%s: a start that fits is allowed: %s", c.tool, reason)
		}
		var row *memRow
		for _, r := range memRows(t, f) {
			if r.Owner == c.session {
				r := r
				row = &r
			}
		}
		if row == nil || row.Detached != c.detached {
			t.Fatalf("%s: one row, detached=%v: %+v", c.tool, c.detached, memRows(t, f))
		}
		if _, errw, code := f.run(t, dir, post(c.postTool, c.session, c.id), "beat"); code != 0 {
			t.Fatalf("%s beat: %s", c.tool, errw)
		}
		kept := false
		for _, r := range memRows(t, f) {
			kept = kept || r.Owner == c.session
		}
		if kept != c.kept {
			t.Fatalf("%s then %s: row kept after its %s=%v, want %v", c.tool, c.postTool, ev, kept, c.kept)
		}
	}
}

// A Monitor with a WebSocket source carries no command: it decodes (the ws
// object is not a field the gate's decoder types, so it cannot fail the
// decode into a drift DENY), passes unpaused, and is braked by a pause as any
// other non-read-only tool is.
func TestMonitorWebSocketSourceIsPauseOnly(t *testing.T) {
	boundedParallel(t)
	f, _ := pausedBravo(t)
	ws := func(session, cwd string) string {
		b, _ := json.Marshal(map[string]any{"session_id": session, "cwd": cwd, "tool_name": "Monitor",
			"tool_input": map[string]any{"ws": map[string]any{"url": "wss://127.0.0.1:9/x", "protocols": []string{"v1"}},
				"description": "events", "timeout_ms": 300000}})
		return string(b)
	}
	wantGate(t, f, f.repo, ws("sess-a", f.repo), false, "")
	wantGate(t, f, f.wtB, ws("sess-b", f.wtB), true, "hold the line")
}
