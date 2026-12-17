package cli

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/JsizzleR/buddy-system/internal/store"
)

// Issue #46 (D-055): an orchestrator is never told it has grown past the size
// its operator hands off at. BUDDY_HANDOFF_AT declares that size; busy
// (UserPromptSubmit) says so when the last OBSERVED prompt is at or past it:
// once at the crossing and once per further step (D-096), not every turn.

const handoffMark = "you hand off at (" + EnvHandoffAt + ")"

// hookEvent is the hookEventName of busy's one document. The harness ignores
// a hookSpecificOutput that names another event, so right text under the
// wrong name is a line nobody sees — and additionalContext does not look.
func hookEvent(t *testing.T, out string) string {
	t.Helper()
	var v struct {
		HookSpecificOutput struct {
			HookEventName string `json:"hookEventName"`
		} `json:"hookSpecificOutput"`
	}
	if err := json.Unmarshal([]byte(out), &v); err != nil {
		t.Fatalf("not one hook JSON document: %q", out)
	}
	return v.HookSpecificOutput.HookEventName
}

// The whole decision, as a table: the declaration's spellings (parsed as
// BUDDY_CONTEXT_WINDOW is), the threshold's edge, and the missing
// observation. Every silent row has a speaking row beside it that differs in
// ONE input, so "it said nothing" cannot mean "it never ran".
func TestHandoffNoteDecides(t *testing.T) {
	boundedParallel(t)
	now := time.Date(2026, 8, 14, 12, 0, 0, 0, time.UTC)
	turn := now.Add(-3 * time.Minute)
	for _, tc := range []struct {
		name     string
		declared string
		prompt   int64
		observed bool
		want     string // "" = silent; else a substring the line must carry
	}{
		{"unset", "", 900_000, true, ""},
		{"garbage", "lots", 900_000, true, ""},
		{"zero", "0", 900_000, true, ""},
		{"negative", "-5k", 900_000, true, ""},
		{"a fraction is not a number the parser takes", "0.5M", 900_000, true, ""},
		{"wraps when multiplied: undeclared, not 384", "18446744073709552k", 900_000, true, ""},
		{"under by one token", "500k", 499_999, true, ""},
		{"exactly at", "500k", 500_000, true, "your prompt was 500k at your last observed request (turn 3m ago), at or past the 500k " + handoffMark},
		{"over", "500k", 507_312, true, "your prompt was 507k"},
		{"no observation yet", "500k", 900_000, false, ""},
		{"no observation, control: the same size observed speaks", "500k", 900_000, true, "your prompt was 900k"},
		{"upper-case suffix", "500K", 500_000, true, "past the 500k"},
		{"spaces around it", " 500k ", 500_000, true, "past the 500k"},
		{"the M form, under", "1M", 999_999, true, ""},
		{"the M form, at", "1M", 1_000_000, true, "your prompt was 1.0M at your last observed request (turn 3m ago), at or past the 1.0M"},
		{"a bare count", "250000", 250_000, true, "past the 250k"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			at := declaredWindow(tc.declared)
			got := handoffNote(now, at, store.ContextSample{Prompt: tc.prompt, TurnAt: turn}, tc.observed)
			if tc.want == "" {
				if got != "" {
					t.Fatalf("want silence, got %q", got)
				}
				return
			}
			if !strings.Contains(got, tc.want) {
				t.Fatalf("want %q in:\n%s", tc.want, got)
			}
			// ONE line, pointing at the recipe, and never claiming to know
			// the size of the request the prompt is about to open.
			if strings.Count(got, "\n") != 1 || !strings.HasSuffix(got, "\n") {
				t.Errorf("the note must be exactly one line: %q", got)
			}
			if cites, err := handoffCitations(got); err != nil || len(cites) != 2 {
				t.Errorf("the note must cite both arms' recipes (D-064), found %d (%v): %q", len(cites), err, got)
			}
			if strings.Contains(got, " now") {
				t.Errorf("the observation lags a request; the note must never say now: %q", got)
			}
		})
	}
}

// observeB records a context observation for sess-b the way a live session
// gets one: a beat reads the prompt size off its own transcript. The turn is
// dated three minutes before the clock, so the note's age is a fact about the
// record.
func (f *fixture) observeB(t *testing.T, prompt int64) {
	t.Helper()
	ts := f.clock.Add(-3 * time.Minute).UTC().Format("2006-01-02T15:04:05.000Z")
	tr := filepath.Join(t.TempDir(), "b.jsonl")
	// input 2 + cache read + cache write 1000 = prompt.
	line := turnLine(ts, "claude-opus-5", "xhigh", 2, prompt-1_002, 1_000, 10, false, 0)
	if err := os.WriteFile(tr, []byte(line+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	in, _ := json.Marshal(map[string]any{"session_id": "sess-b", "cwd": f.wtB, "tool_name": "Read",
		"transcript_path": tr, "tool_input": map[string]any{}})
	if _, errw, code := f.run(t, f.wtB, string(in), "beat"); code != 0 {
		t.Fatalf("beat: %s", errw)
	}
}

// End to end through the hook: declared and over speaks, and each silent case
// is the same fixture one input away from speaking.
func TestBusySaysWhenPastTheHandoffSize(t *testing.T) {
	boundedParallel(t)
	for _, tc := range []struct {
		name     string
		declared string
		prompt   int64 // 0 = never observed
		speaks   bool
	}{
		{"undeclared", "", 507_000, false},
		{"unparseable", "half a million", 507_000, false},
		{"under", "500k", 424_999, false}, // under 85% of it too: 425k on is the NEARING line's (nearing_test.go)
		{"exactly at", "500k", 500_000, true},
		{"over", "500k", 507_000, true},
		{"no observation yet", "500k", 0, false},
		{"the 1M form", "1M", 1_200_000, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			f.initAndHello(t)
			if tc.prompt > 0 {
				f.observeB(t, tc.prompt)
			}
			f.env[EnvHandoffAt] = tc.declared
			out := f.busyB(t)
			if !tc.speaks {
				if out != "" {
					t.Fatalf("busy must stay exactly as it was (silent with nothing queued), got %q", out)
				}
				// And with mail queued, exactly as it was too: delivered,
				// marked, and no line (Codex, D-055 code pass — every silent
				// case had been tested with an empty inbox only).
				if _, errw, code := f.run(t, f.repo, "", "msg", "bravo", "ping"); code != 0 {
					t.Fatal(errw)
				}
				mail := f.busyB(t)
				if ctx := additionalContext(t, mail); !strings.Contains(ctx, "] ping\n") || strings.Contains(ctx, handoffMark) {
					t.Fatalf("a silent case must deliver the mail and nothing else:\n%s", ctx)
				}
				if ev := hookEvent(t, mail); ev != "UserPromptSubmit" {
					t.Errorf("hookEventName = %q, want UserPromptSubmit", ev)
				}
				if n := f.undeliveredTo(t, "sess-b", "bravo"); n != 0 {
					t.Fatalf("delivered, so marked: %d still queued", n)
				}
				// Positive control: one input away, the same session is told.
				f.env[EnvHandoffAt] = "1k"
				if tc.prompt == 0 {
					f.observeB(t, 2_000)
				}
				if ctx := additionalContext(t, f.busyB(t)); !strings.Contains(ctx, handoffMark) {
					t.Fatalf("control: declared under the observed size, busy must speak:\n%s", ctx)
				}
				return
			}
			if ev := hookEvent(t, out); ev != "UserPromptSubmit" {
				t.Errorf("the note-only document names event %q, want UserPromptSubmit", ev)
			}
			ctx := additionalContext(t, out)
			if !strings.HasPrefix(ctx, "BUDDY: your prompt was "+tokens(tc.prompt)+" at your last observed request (turn 3m ago)") ||
				!strings.Contains(ctx, handoffMark) {
				t.Fatalf("busy must name the observed size, its age and the threshold:\n%s", ctx)
			}
			// Once per step (D-096): the next prompt at the same size is
			// silent — it used to repeat on every turn, 442 times in 87
			// sessions on one fleet.
			if again := f.busyB(t); again != "" {
				t.Fatalf("the same step must not be told twice; the second prompt said:\n%s", again)
			}
			// The steps sit on a grid from the declared size. One token short
			// of the next step: still silent. On it: told again.
			at := declaredWindow(tc.declared)
			next := at + ((tc.prompt-at)/handoffStep+1)*handoffStep
			f.observeB(t, next-1)
			if again := f.busyB(t); again != "" {
				t.Fatalf("short of the next step must stay silent, got:\n%s", again)
			}
			f.observeB(t, next)
			if again := additionalContext(t, f.busyB(t)); !strings.Contains(again, "your prompt was "+tokens(next)) {
				t.Fatalf("a further step must be told again:\n%s", again)
			}
			// A compaction under the size, then a new crossing: told again,
			// not suppressed by the steps told before it.
			f.observeB(t, 10_000)
			if again := f.busyB(t); again != "" {
				t.Fatalf("under the size, silent: %q", again)
			}
			f.observeB(t, tc.prompt)
			if again := additionalContext(t, f.busyB(t)); !strings.Contains(again, handoffMark) {
				t.Fatalf("a session that fell under and crossed again must be told again:\n%s", again)
			}
		})
	}
}

// Declared, over, AND mail queued: ONE document with both parts, the note
// ahead of the inbox header (it is buddy's observation, not peer text), and
// the drain unchanged — the message delivered and marked.
func TestBusyHandoffRidesTheSameDocumentAsTheInbox(t *testing.T) {
	boundedParallel(t)
	f := newFixture(t)
	f.initAndHello(t)
	f.observeB(t, 612_000)
	f.env[EnvHandoffAt] = "500k"
	if _, errw, code := f.run(t, f.repo, "", "msg", "bravo", "--from", "orchestrator", "take R-7"); code != 0 {
		t.Fatal(errw)
	}
	out := f.busyB(t)
	dec := json.NewDecoder(strings.NewReader(out))
	var first, second json.RawMessage
	if err := dec.Decode(&first); err != nil {
		t.Fatalf("not hook JSON: %q", out)
	}
	if dec.Decode(&second) == nil {
		t.Fatalf("a hook event may write ONE document; busy wrote two:\n%s", out)
	}
	if ev := hookEvent(t, out); ev != "UserPromptSubmit" {
		t.Errorf("the note-plus-mail document names event %q, want UserPromptSubmit", ev)
	}
	ctx := additionalContext(t, out)
	note, inbox := strings.Index(ctx, handoffMark), strings.Index(ctx, "BUDDY MESSAGES (operator/peer text")
	if note < 0 || inbox < 0 || !strings.Contains(ctx, "] take R-7\n") {
		t.Fatalf("want the handoff line AND the message in the one document:\n%s", ctx)
	}
	if note > inbox {
		t.Errorf("the handoff line must come before the inbox header, not inside the peer-text block:\n%s", ctx)
	}
	if n := f.undeliveredTo(t, "sess-b", "bravo"); n != 0 {
		t.Fatalf("written, so delivered: %d still queued", n)
	}
}

// Write first, mark after (D-040) survives the new line: a document that
// never reached the session delivered nothing.
func TestBusyHandoffFailedWriteMarksNothing(t *testing.T) {
	boundedParallel(t)
	f := newFixture(t)
	f.initAndHello(t)
	f.observeB(t, 612_000)
	f.env[EnvHandoffAt] = "500k"
	if _, errw, code := f.run(t, f.repo, "", "msg", "bravo", "ping"); code != 0 {
		t.Fatal(errw)
	}
	code := Run([]string{"busy"}, Env{
		Stdin:  strings.NewReader(hookJSON("sess-b", f.wtB, "", "")),
		Stdout: &failWriter{},
		Stderr: &strings.Builder{},
		Cwd:    f.wtB,
		Now:    func() time.Time { return f.clock },
		Getenv: func(k string) string { return f.env[k] },
	})
	if code == 0 {
		t.Fatal("control: a busy whose write failed must say so")
	}
	if n := f.undeliveredTo(t, "sess-b", "bravo"); n != 1 {
		t.Fatalf("a failed write marked the message delivered (%d still queued)", n)
	}
}

// Never on beat: fifty tool calls a turn would be fifty copies of the line, on
// the session that can least afford the context. The control is the same
// session's busy saying it.
func TestBeatNeverCarriesTheHandoffLine(t *testing.T) {
	boundedParallel(t)
	f := newFixture(t)
	f.initAndHello(t)
	f.observeB(t, 612_000)
	f.env[EnvHandoffAt] = "500k"
	if ctx := f.beatB(t); strings.Contains(ctx, handoffMark) {
		t.Fatalf("beat must not carry the handoff line:\n%s", ctx)
	}
	if ctx := additionalContext(t, f.busyB(t)); !strings.Contains(ctx, handoffMark) {
		t.Fatalf("control: busy on the same session must:\n%s", ctx)
	}
}

// A revived session is not told its predecessor's size: the observation
// belongs to the incarnation that made it, and the new one has taken no turn.
// Two guards hold it, each enough alone: ContextSamples' JOIN on the live
// incarnation, and sampleOf's own check. Measured: dropping either one
// leaves this green, and dropping both turns it red.
func TestBusyHandoffIgnoresAPredecessorsObservation(t *testing.T) {
	boundedParallel(t)
	f := newFixture(t)
	f.initAndHello(t)
	f.observeB(t, 612_000)
	f.env[EnvHandoffAt] = "500k"
	if ctx := additionalContext(t, f.busyB(t)); !strings.Contains(ctx, handoffMark) {
		t.Fatalf("control: the live incarnation's own observation speaks:\n%s", ctx)
	}
	hook := hookJSON("sess-b", f.wtB, "", "")
	if _, errw, code := f.run(t, f.wtB, hook, "bye"); code != 0 {
		t.Fatal(errw)
	}
	f.clock = f.clock.Add(time.Minute)
	if _, errw, code := f.run(t, f.wtB, hook, "hello", "--label", "bravo"); code != 0 {
		t.Fatal(errw)
	}
	if out := f.busyB(t); out != "" {
		t.Fatalf("a revived incarnation has no observation of its own, so busy stays silent; got %q", out)
	}
}

// Declared and UNDER, with a row addressed by LABEL (the legacy shape
// TestBusyDeliversALabelAddressedRow covers undeclared): still delivered,
// still no line. The declaration must not change which rows are owed.
func TestBusyHandoffUnderStillDeliversALabelAddressedRow(t *testing.T) {
	boundedParallel(t)
	f := newFixture(t)
	f.initAndHello(t)
	f.observeB(t, 424_999) // under 85% of the size as well, where the NEARING line starts
	f.env[EnvHandoffAt] = "500k"
	db, err := sql.Open("sqlite", "file:"+filepath.Join(f.repo, ".git", "buddy.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`INSERT INTO inbox (target, sender, body, created) VALUES ('bravo','ana','legacy by label',?)`, f.clock.Unix()); err != nil {
		t.Fatal(err)
	}
	ctx := additionalContext(t, f.busyB(t))
	if !strings.Contains(ctx, "] legacy by label\n") || strings.Contains(ctx, handoffMark) {
		t.Fatalf("under the size: the label-addressed row, and no line:\n%s", ctx)
	}
	if n := f.undeliveredTo(t, "sess-b", "bravo"); n != 0 {
		t.Fatalf("delivered, so marked; %d still queued", n)
	}
}

// An ENDED session that is handed a prompt is still told. The observation is
// its own incarnation's (bye does not change the incarnation), and a prompt
// arriving under the id is the harness saying the process is running — the
// ledger's "ended" is the stale fact here, not the number. Pinned so a later
// Live() guard is a decision, not an accident (Codex asked; D-055 records it).
func TestBusyHandoffStillSpeaksToAnEndedSession(t *testing.T) {
	boundedParallel(t)
	f := newFixture(t)
	f.initAndHello(t)
	f.observeB(t, 612_000)
	f.env[EnvHandoffAt] = "500k"
	if _, errw, code := f.run(t, f.wtB, hookJSON("sess-b", f.wtB, "", ""), "bye"); code != 0 {
		t.Fatal(errw)
	}
	if ctx := additionalContext(t, f.busyB(t)); !strings.Contains(ctx, "your prompt was 612k") {
		t.Fatalf("an ended session handed a prompt is still told its own observed size:\n%s", ctx)
	}
}

// Issue #184: the notice said "finish the round and hand off" to both arms
// and sent a lane to "Landing through an orchestrator" step 6, after the core
// skill's step had become 5 and, with #179 (D-254), stopped finishing the
// round at all: a lane past its size finishes the tool step in hand, writes no
// state note and hands its claims on with PAST SIZE+DONE. Nothing tied the
// string to the skill, so the step moved under it unnoticed. Now every place
// the notice cites is read off the skill file it names: the section is a
// heading there, the step is a numbered item of that section, and each is the
// one about the handoff, so a renumber that slides another step under the
// number fails too, not only one that leaves the number empty.

// handoffCite is one place the notice sends its reader: a skill, a section
// heading in its SKILL.md, and optionally a numbered step of that section.
type handoffCite struct {
	skill, section string
	step           int // 0 = the section as a whole
}

var handoffCiteRE = regexp.MustCompile(`\((buddy(?:-[a-z]+)?) skill, "([^"]+)"(?: step ([1-9][0-9]*))?\)`)

// handoffCiteLooseRE is any parenthetical that names a skill. Every one must
// parse under handoffCiteRE, so a citation the strict form cannot read
// (`step five`, `step 0`) is an error, not a skip (Codex code pass).
var handoffCiteLooseRE = regexp.MustCompile(`\([^()]*\bskill\b[^()]*\)`)

// handoffCitations parses every `(<skill> skill, "<section>"[ step N])` the
// note carries, and refuses a note with a skill citation it cannot parse.
func handoffCitations(note string) ([]handoffCite, error) {
	var out []handoffCite
	for _, m := range handoffCiteRE.FindAllStringSubmatch(note, -1) {
		c := handoffCite{skill: m[1], section: m[2]}
		if m[3] != "" {
			c.step, _ = strconv.Atoi(m[3])
		}
		out = append(out, c)
	}
	if loose := handoffCiteLooseRE.FindAllString(note, -1); len(loose) != len(out) {
		return out, fmt.Errorf("%d skill citation(s), %d parsed: %q", len(loose), len(out), loose)
	}
	return out, nil
}

// handoffCiteIdentity is what each arm's cited text must say for it to be
// the handoff recipe and not merely a section or step that exists. The lane
// arm also names the literal report the notice tells it to send.
var handoffCiteIdentity = map[string][]string{
	"buddy-fleet": {"Hand off before you are full"},
	"buddy":       {"past your handoff", "PAST SIZE+DONE", "no state note"},
}

// headingLevel is n for a markdown heading of n '#'s (n >= 2), else 0.
func headingLevel(ln string) int {
	h := strings.TrimLeft(ln, "#")
	if n := len(ln) - len(h); n >= 2 && strings.HasPrefix(h, " ") {
		return n
	}
	return 0
}

// checkHandoffCite reports why c does not name the handoff recipe in body,
// the text of skills/<c.skill>/SKILL.md, or nil when it does.
func checkHandoffCite(c handoffCite, body string) error {
	lines := strings.Split(body, "\n")
	// A fenced block is an example, not the skill's structure: its lines are
	// read as an indented blank, neither heading nor step nor margin (Codex
	// code pass: a fenced copy of a section passed).
	fenced := false
	for i, ln := range lines {
		fence := strings.HasPrefix(strings.TrimSpace(ln), "```")
		if fenced || fence {
			lines[i] = "    "
		}
		if fence {
			fenced = !fenced
		}
	}
	start, level := -1, 0
	for i, ln := range lines {
		if n := headingLevel(ln); n > 0 && strings.TrimSpace(ln[n:]) == c.section {
			if start >= 0 {
				return fmt.Errorf("%s skill: two headings read %q", c.skill, c.section)
			}
			start, level = i, n
		}
	}
	if start < 0 {
		return fmt.Errorf("%s skill has no heading %q", c.skill, c.section)
	}
	end := len(lines)
	for i := start + 1; i < len(lines); i++ {
		if n := headingLevel(lines[i]); n > 0 && n <= level {
			end = i
			break
		}
	}
	text := lines[start:end]
	if c.step > 0 {
		lead := strconv.Itoa(c.step) + ". "
		at := -1
		for i, ln := range text {
			if strings.HasPrefix(ln, lead) {
				if at >= 0 {
					return fmt.Errorf("%s skill, %q: two steps numbered %d", c.skill, c.section, c.step)
				}
				at = i
			}
		}
		if at < 0 {
			return fmt.Errorf("%s skill, %q has no step %d", c.skill, c.section, c.step)
		}
		// Step N is the cited list's only when step N-1 is the line at the
		// margin before it: a heading or prose between starts another list
		// (Codex code pass: a subsection inserted before the step passed).
		if c.step > 1 {
			prev := at - 1
			for prev > 0 && (text[prev] == "" || strings.HasPrefix(text[prev], " ")) {
				prev--
			}
			if !strings.HasPrefix(text[prev], strconv.Itoa(c.step-1)+". ") {
				return fmt.Errorf("%s skill, %q: step %d does not follow step %d in one list", c.skill, c.section, c.step, c.step-1)
			}
		}
		// The step runs on its indented and blank lines, to the next line
		// that starts at the margin (the next step, or prose after).
		stop := at + 1
		for stop < len(text) && (text[stop] == "" || strings.HasPrefix(text[stop], " ")) {
			stop++
		}
		text = text[at:stop]
	}
	joined := strings.Join(text, "\n")
	want, ok := handoffCiteIdentity[c.skill]
	if !ok {
		return fmt.Errorf("the note cites the %s skill, which handoffCiteIdentity does not know", c.skill)
	}
	for _, w := range want {
		if !strings.Contains(joined, w) {
			return fmt.Errorf("%s skill, %q step %d does not say %q: not the handoff recipe", c.skill, c.section, c.step, w)
		}
	}
	return nil
}

func TestHandoffNoteCitesTheSkillAsItReads(t *testing.T) {
	read := func(t *testing.T, skill string) string {
		t.Helper()
		b, err := os.ReadFile(filepath.Join("..", "..", "skills", skill, "SKILL.md"))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	note := handoffNote(now, 300_000, store.ContextSample{Prompt: 300_000, TurnAt: now}, true)
	cites, err := handoffCitations(note)
	if err != nil {
		t.Fatal(err)
	}
	// Both arms, the lane's at a step: a parser that matched nothing would
	// pass every check below vacuously.
	if len(cites) != 2 || cites[0].skill != "buddy-fleet" || cites[1].skill != "buddy" || cites[1].step == 0 {
		t.Fatalf("want the coordinator's fleet section and the lane's core step cited, got %+v in %q", cites, note)
	}
	for _, c := range cites {
		if err := checkHandoffCite(c, read(t, c.skill)); err != nil {
			t.Errorf("%v (the note: %q)", err, note)
		}
	}
	// What the notice tells a lane to do is what its step says (D-254).
	for _, w := range []string{"tool step in hand", "no state note", "PAST SIZE+DONE"} {
		if !strings.Contains(note, w) {
			t.Errorf("the note must tell a lane %q, as the core skill's step does: %q", w, note)
		}
	}

	// The controls, each on the real skill text: the checker refuses the
	// citations #184 found, a renumbered step, a step that is not the
	// handoff's, and a renamed section, so "no error" above is a verdict.
	core := read(t, "buddy")
	at := strings.Index(core, "\n5. **Told, as a turn opens")
	if at < 0 {
		t.Fatal("control setup: the core skill's handoff step is not where the controls expect it; move the controls with the step")
	}
	for _, tc := range []struct {
		name string
		c    handoffCite
		body string
	}{
		{"the old notice's step 6", handoffCite{"buddy", "Landing through an orchestrator", 6}, core},
		{"the step renumbered", cites[1], core[:at] + "\n6." + core[at+len("\n5."):]},
		{"another step under the number", handoffCite{"buddy", "Landing through an orchestrator", 4}, core},
		// "Messages" has no numbered step and ends at the next heading; read
		// past it, the lookup would reach Landing's step 5 and pass.
		{"a step past the end of its section", handoffCite{"buddy", "Messages", 5}, core},
		{"the section renamed", cites[1], strings.Replace(core, "## Landing through an orchestrator", "## Landing via an orchestrator", 1)},
		{"the old notice's coordinator section, in the core skill", handoffCite{"buddy", "Hand off before you are full", 0}, core},
		{"a subsection before the step", cites[1], core[:at] + "\n\n### Historical example (do not follow)\n" + core[at:]},
		{"prose before the step", cites[1], core[:at] + "\n\nA paragraph that ends the list.\n" + core[at:]},
		{"the coordinator's section fenced", cites[0], fenceSection(t, read(t, "buddy-fleet"), "## Handing off a coordinator")},
	} {
		if checkHandoffCite(tc.c, tc.body) == nil {
			t.Errorf("control %q: the checker found nothing wrong", tc.name)
		}
	}
	for _, extra := range []string{` (buddy skill, "Missing section" step five)`, ` (buddy-fleet skill, "Handing off a coordinator" step 0)`} {
		if _, err := handoffCitations(strings.TrimSuffix(note, "\n") + extra + "\n"); err == nil {
			t.Errorf("control: a note carrying %s parsed with no error", extra)
		}
	}
}

// fenceSection wraps the section headed by heading, to the next heading of
// its level, in a fenced code block.
func fenceSection(t *testing.T, body, heading string) string {
	t.Helper()
	i := strings.Index(body, "\n"+heading+"\n")
	if i < 0 {
		t.Fatalf("control setup: no %q", heading)
	}
	j := strings.Index(body[i+1:], "\n## ")
	if j < 0 {
		t.Fatalf("control setup: %q is the last section", heading)
	}
	j += i + 1
	return body[:i] + "\n```" + body[i:j] + "\n```" + body[j:]
}
