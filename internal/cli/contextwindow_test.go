package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The roster's percentage from the window the harness reports on a hook
// payload (#212, D-284). The failing case before it: a session nobody had
// declared BUDDY_CONTEXT_WINDOW for printed `prompt 90k` and no percentage,
// although every one of its tool payloads said how big its window was.

// windowFixture is one session, one transcript it can append turns to, and
// the hooks that read it.
type windowFixture struct {
	*fixture
	tr string
}

func newWindowFixture(t *testing.T) *windowFixture {
	t.Helper()
	w := &windowFixture{fixture: newFixture(t), tr: filepath.Join(t.TempDir(), "session.jsonl")}
	w.initAndHello(t)
	w.hook(t, "hello", nil)
	w.turn(t, 0, 90_000)
	return w
}

// turn appends a finished request, `after` past the fixture's clock. The model
// string is the same whatever the window: that is the measured fact.
func (w *windowFixture) turn(t *testing.T, after time.Duration, prompt int64) {
	t.Helper()
	f, err := os.OpenFile(w.tr, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	ts := w.clock.Add(after).UTC().Format("2006-01-02T15:04:05.000Z")
	if _, err := f.WriteString(turnLine(ts, "claude-sonnet-5-6", "high", prompt, 0, 0, 10, false, 0) + "\n"); err != nil {
		t.Fatal(err)
	}
}

func (w *windowFixture) hook(t *testing.T, verb string, extra map[string]any) {
	t.Helper()
	in := map[string]any{"session_id": "sess-w", "cwd": w.repo, "tool_name": "Read",
		"transcript_path": w.tr, "tool_input": map[string]any{}}
	for k, v := range extra {
		in[k] = v
	}
	b, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	if _, errw, code := w.run(t, w.repo, string(b), verb); code != 0 {
		t.Fatalf("%s: exit %d: %s", verb, code, errw)
	}
}

func (w *windowFixture) row(t *testing.T) string {
	t.Helper()
	out, errw, code := w.run(t, w.repo, "", "sessions")
	if code != 0 {
		t.Fatalf("sessions: exit %d: %s", code, errw)
	}
	for _, ln := range strings.Split(out, "\n") {
		if strings.Contains(ln, "sess-w") {
			if !strings.Contains(ln, "prompt ") {
				t.Fatalf("control: the footprint itself must be on the row:\n  %s", ln)
			}
			return ln
		}
	}
	t.Fatalf("no row for sess-w in:\n%s", out)
	return ""
}

func reported(n any) map[string]any {
	return map[string]any{"context_window": map[string]any{"context_window_size": n}}
}

func with(m map[string]any, k string, v any) map[string]any {
	m[k] = v
	return m
}

func TestTheRosterUsesTheReportedWindow(t *testing.T) {
	boundedParallel(t)
	for _, tc := range []struct {
		name     string
		verb     string
		payload  map[string]any
		declared string
		want     string // "" = the count, and no percentage
	}{
		{"a tool call reports 1M", "beat", reported(1_000_000), "", "prompt 90k/1.0M 9%"},
		{"the same model string at 200k", "beat", reported(200_000), "", "prompt 90k/200k 45%"},
		{"a Stop reports it too", "idle", reported(200_000), "", "prompt 90k/200k 45%"},
		{"a declaration wins over the report", "beat", reported(200_000), "1M", "prompt 90k/1.0M 9%"},
		{"a declaration that does not parse is none", "beat", reported(200_000), "lots", "prompt 90k/200k 45%"},
		{"absent stays unknown", "beat", nil, "", ""},
		{"null", "beat", map[string]any{"context_window": nil}, "", ""},
		{"the object without the size", "beat", map[string]any{"context_window": map[string]any{"used": 5}}, "", ""},
		{"a number where the object was", "beat", map[string]any{"context_window": 200_000}, "", ""},
		{"a size in words", "beat", reported("200k"), "", ""},
		{"zero", "beat", reported(0), "", ""},
		{"negative", "beat", reported(-200_000), "", ""},
		{"past the bound", "beat", reported(int64(maxDeclaredWindow) + 1), "", ""},
		{"a subagent's payload may be its own window", "beat", with(reported(200_000), "agent_id", "a1"), "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := newWindowFixture(t)
			if tc.declared != "" {
				w.env[EnvContextWindow] = tc.declared
			}
			w.hook(t, tc.verb, tc.payload)
			got := w.row(t)
			if tc.want == "" && strings.Contains(got, "%") {
				t.Fatalf("nobody stated a window, so no percentage:\n  %s", got)
			}
			if !strings.Contains(got, tc.want) {
				t.Fatalf("want %q:\n  %s", tc.want, got)
			}
		})
	}
}

// The prompt hook's payload names no window (measured, 2.1.354), and neither
// does a subagent's as buddy reads it. Both re-read a request a tool hook has
// already sized, and must not blank it; a request nobody sized is unknown.
func TestAWindowBelongsToTheRequestItWasReportedWith(t *testing.T) {
	boundedParallel(t)
	const sized = "prompt 90k/1.0M 9%"
	prompt := map[string]any{"prompt": "next", "prompt_id": "p2"}
	for _, tc := range []struct {
		name  string
		verb  string
		extra map[string]any
	}{
		{"the prompt hook", "busy", prompt},
		{"a subagent's call", "beat", with(reported(200_000), "agent_id", "a1")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := newWindowFixture(t)
			w.hook(t, "beat", reported(1_000_000))
			if got := w.row(t); !strings.Contains(got, sized) {
				t.Fatalf("control: the tool call sized the request, want %q:\n  %s", sized, got)
			}
			w.hook(t, tc.verb, tc.extra)
			if got := w.row(t); !strings.Contains(got, sized) {
				t.Fatalf("the same request keeps its window, want %q:\n  %s", sized, got)
			}
			w.turn(t, 2*time.Second, 100_000)
			w.clock = w.clock.Add(3 * time.Second)
			w.hook(t, tc.verb, tc.extra)
			if got := w.row(t); !strings.Contains(got, "prompt 100k") || strings.Contains(got, "%") {
				t.Fatalf("a newer request with no window stated is unknown, not the old window:\n  %s", got)
			}
		})
	}
}

// A tool call that reports nonsense is one that did not report: it must not
// replace the size the same request already has. The table above cannot see
// this, since the roster hides a negative window by itself (Codex code pass).
func TestAnUnusableReportKeepsTheSizeItFound(t *testing.T) {
	boundedParallel(t)
	for _, v := range []any{-200_000, 0, "200k", int64(maxDeclaredWindow) + 1} {
		w := newWindowFixture(t)
		w.hook(t, "beat", reported(1_000_000))
		w.hook(t, "beat", reported(v))
		if got := w.row(t); !strings.Contains(got, "prompt 90k/1.0M 9%") {
			t.Errorf("a report of %v replaced a good one:\n  %s", v, got)
		}
	}
}

// Two requests can carry one millisecond; the later record wins the footprint,
// and must not wear the earlier one's window (Codex code pass).
func TestARequestDoesNotInheritAWindowOnATimestampTie(t *testing.T) {
	boundedParallel(t)
	w := newWindowFixture(t)
	w.hook(t, "beat", reported(1_000_000))
	w.turn(t, 0, 100_000)
	w.hook(t, "busy", map[string]any{"prompt": "next", "prompt_id": "p2"})
	if got := w.row(t); !strings.Contains(got, "prompt 100k") || strings.Contains(got, "%") {
		t.Fatalf("nobody sized the second request:\n  %s", got)
	}
}

// The gate decodes the same struct, and a failed decode is a DENY. A field
// only the roster reads must not be able to refuse a call.
func TestAnOddContextWindowNeverRefusesACall(t *testing.T) {
	boundedParallel(t)
	w := newWindowFixture(t)
	if _, errw, code := w.run(t, w.repo, "", "claim", "held", "--session", "sess-a", "--desc", "d", "--scope", "held.txt"); code != 0 {
		t.Fatalf("claim: exit %d: %s", code, errw)
	}
	for _, v := range []any{nil, 5, "x", []any{1}, map[string]any{}, map[string]any{"context_window_size": "x"}, map[string]any{"context_window_size": 1.5}, map[string]any{"context_window_size": 200_000}} {
		gate := func(file string) string {
			b, _ := json.Marshal(map[string]any{"session_id": "sess-w", "cwd": w.repo, "hook_event_name": "PreToolUse",
				"tool_name": "Write", "tool_input": map[string]any{"file_path": filepath.Join(w.repo, file)}, "context_window": v})
			out, _, _ := w.run(t, w.repo, string(b), "gate")
			return out
		}
		if out := gate("free.txt"); strings.Contains(out, `"deny"`) {
			t.Errorf("context_window %v refused a free file: %s", v, out)
		}
		if out := gate("held.txt"); !strings.Contains(out, `"permissionDecision":"deny"`) || !strings.Contains(out, "claimed by") {
			t.Errorf("control: with context_window %v the peer's file must still refuse, for the claim: %s", v, out)
		}
	}
}
