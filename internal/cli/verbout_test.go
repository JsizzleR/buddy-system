package cli

// #154 (D-244): what five verbs print, cut where a row or a paragraph said
// nothing the reader acts on. Each cut has a positive control beside it: the
// row or the text that must still print when it has something to say.

import (
	"database/sql"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// noneRowHas reports whether out's NONE row names item as one of its
// comma-separated registers, exactly.
func noneRowHas(out, item string) bool {
	for _, l := range strings.Split(out, "\n") {
		if rest, ok := strings.CutPrefix(l, "NONE         "); ok {
			for _, it := range strings.Split(rest, ", ") {
				if it == item {
					return true
				}
			}
		}
	}
	return false
}

// A one-claim session with nothing else on record: every register that holds
// nothing is NAMED on the one NONE row (D-023: never silently absent), and
// none of them has a row of its own. CLAIMS HELD, JOBS and EXIT keep their
// rows and words. The control: once the inbox holds a message and a wait is
// declared, those two leave the NONE row and print their own rows.
func TestStatusFoldsEmptyRegistersIntoOneNoneRow(t *testing.T) {
	boundedParallel(t)
	w := newWaitFx(t)
	out := w.ok(t, "sess-b", "status")
	for _, item := range []string{"dirty paths", "base", "inbox", "adapter", "wait", "waiters"} {
		if !noneRowHas(out, item) {
			t.Fatalf("the NONE row must name %q:\n%s", item, out)
		}
	}
	if !regexp.MustCompile(`(?m)^NONE .*, authority( \(\d+ watched path\(s\) unchecked: not readable as a file\))?$`).MatchString(out) {
		t.Fatalf("the NONE row names authority last:\n%s", out)
	}
	for _, row := range []string{"DIRTY PATHS", "BASE ", "INBOX ", "ADAPTER ", "WAITING ", "WAITED ON", "AUTHORITY"} {
		if strings.Contains(out, "\n"+row) {
			t.Fatalf("a register that holds nothing printed its own row %q:\n%s", row, out)
		}
	}
	if !strings.Contains(out, "CLAIMS HELD  1\n") || !strings.Contains(out, "\nJOBS         ") ||
		!strings.Contains(out, "\nEXIT         1 claim(s) held; no wait declared; ") {
		t.Fatalf("CLAIMS HELD, JOBS and EXIT keep their rows:\n%s", out)
	}
	if strings.Count(out, "\nNONE ") != 1 {
		t.Fatalf("one NONE row:\n%s", out)
	}

	// Control: a register with something in it prints its row and leaves
	// the NONE row.
	w.ok(t, "sess-a", "msg", "bravo", "hello")
	w.ok(t, "sess-b", "wait", "--until", "1h")
	out = w.ok(t, "sess-b", "status")
	if !strings.Contains(out, "\nINBOX        1 undelivered") || noneRowHas(out, "inbox") {
		t.Fatalf("a queued message prints INBOX and leaves NONE:\n%s", out)
	}
	if !strings.Contains(out, "\nWAITING      on a timer") || noneRowHas(out, "wait") {
		t.Fatalf("a declared wait prints WAITING and leaves NONE:\n%s", out)
	}
	if !noneRowHas(out, "adapter") {
		t.Fatalf("the rest stay on NONE:\n%s", out)
	}
	// --exit still prints the EXIT line alone.
	if ex := w.ok(t, "sess-b", "who", "--exit"); strings.Count(ex, "\n") != 1 || !strings.HasPrefix(ex, "EXIT ") {
		t.Fatalf("--exit is one line:\n%s", ex)
	}
}

// Named by a claim slug, `who <slug>` was asked about THAT claim's waiters,
// so an empty WAITED ON keeps its row there (D-092); by a session name it
// folds into NONE like every other empty register.
func TestWhoBySlugKeepsItsWaitedOnRow(t *testing.T) {
	boundedParallel(t)
	w := newWaitFx(t)
	if out := w.ok(t, "sess-a", "who", "api-work"); !strings.Contains(out, `WAITED ON    on claim "api-work" by no declared wait`) || noneRowHas(out, "waiters") {
		t.Fatalf("who <slug> answers for the claim:\n%s", out)
	}
	if out := w.ok(t, "sess-a", "who", "bravo"); strings.Contains(out, "WAITED ON") || !noneRowHas(out, "waiters") {
		t.Fatalf("who <label> folds the empty register:\n%s", out)
	}
}

// The keep-alive rule in full on the incarnation's first declaration, one
// short line on every later one, keyed to the session_waits row of THIS
// incarnation. Controls: the row moved to another incarnation brings the full
// text back, and a declaration for another session (--session) is always in
// full, since its reader is the declarer.
func TestKeepAliveInFullOncePerIncarnation(t *testing.T) {
	boundedParallel(t)
	w := newWaitFx(t)
	w.turn(t, w.clock, 214_000, 1_200, 0, 1_200)
	keep := func(out string) string {
		for _, l := range lines(out) {
			if strings.HasPrefix(l, "keep-alive:") {
				return l
			}
		}
		t.Fatalf("no keep-alive line:\n%s", out)
		return ""
	}
	full := "keep-alive: cache 1h tier (last written 0s ago): " + armLine("THIS session")
	// A first mail wait carries D-208's whole stop step, its check spelled
	// whole (waitmail_test's control, which now runs on a later wait).
	if first := newWaitFx(t); !strings.Contains(first.ok(t, "sess-a", "wait", "--for-mail"), "run `buddy wait check` once") {
		t.Fatal("a session's first mail wait carries the full mail stop step")
	}
	short := "keep-alive: cache 1h tier (last written 0s ago): `/loop buddy wait check` in THIS session, no interval, unless a wake is due within 50m (in full on this session's first wait); woken first: `buddy wait clear`, then stop the loop"

	if got := keep(w.ok(t, "sess-a", "wait", "--until", "2h")); got != full {
		t.Fatalf("the first declaration is in full:\n got %q\nwant %q", got, full)
	}
	out := w.ok(t, "sess-a", "wait", "--until", "2h")
	if got := keep(out); got != short {
		t.Fatalf("a later declaration is the short line:\n got %q\nwant %q", got, short)
	}
	if !strings.Contains(out, "a timer never lands: it ends at its deadline or at `buddy wait clear`") {
		t.Fatalf("the timer's own line stays:\n%s", out)
	}
	// After a clear (a closed row of this incarnation) it is still short.
	w.ok(t, "sess-a", "wait", "clear")
	if got := keep(w.ok(t, "sess-a", "wait", "--on", "api-work")); !strings.Contains(got, "(in full on this session's first wait)") {
		t.Fatalf("a closed row of this incarnation still counts:\n%s", got)
	}
	// A mail wait's short stop step keeps its one check, spelled whole:
	// this session's first wait was a timer, so it never read the mail step
	// in full (Codex code pass).
	w.ok(t, "sess-a", "wait", "clear")
	if got := keep(w.ok(t, "sess-a", "wait", "--for-mail")); !strings.HasSuffix(got, "; woken by your mail: clear nothing (with no block, run `buddy wait check` once); once it lands, stop the loop") {
		t.Fatalf("the mail wait's short stop step:\n%s", got)
	}

	// The short line cannot become a cron either (D-203).
	if strings.Contains(strings.ToLower(short), "every") || loopInterval(short[strings.Index(short, "/loop ")+len("/loop "):]) != "" {
		t.Fatalf("the short line parses to a /loop interval:\n%s", short)
	}
	if m := regexp.MustCompile("`(/loop [^`]*)`").FindStringSubmatch(short); m == nil || m[1] != "/loop buddy wait check" {
		t.Fatalf("the short line's command:\n%s", short)
	}

	// Control: the row is another incarnation's, so this one has not
	// declared, and the rule comes in full again.
	db, err := sql.Open("sqlite", "file:"+filepath.Join(w.repo, ".git", "buddy.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`UPDATE session_waits SET incarnation='an-earlier-one' WHERE session_id='sess-a'`); err != nil {
		t.Fatal(err)
	}
	if got := keep(w.ok(t, "sess-a", "wait", "--until", "2h")); got != full {
		t.Fatalf("another incarnation's row must not count:\n got %q\nwant %q", got, full)
	}

	// Control: for another session, always in full, though alpha has
	// declared before.
	if got := keep(w.ok(t, "sess-b", "wait", "--session", "sess-a", "--until", "90m")); !strings.Contains(got, "arm nothing if a wake is due") {
		t.Fatalf("a declaration for another session is in full:\n%s", got)
	}
}

// An unknown verb answers on ONE stderr line: the name (fenced), the nearest
// verbs and `buddy --help`, exit 2, and never the whole usage (9,524 bytes
// before). A known verb is the control that dispatch still runs.
func TestUnknownVerbIsOneLine(t *testing.T) {
	boundedParallel(t)
	f := newFixture(t)
	for _, tc := range []struct{ verb, want string }{
		{"stauts", `buddy: refused: unknown command "stauts" (nearest: status); ` + "`buddy --help` lists every verb\n"},
		{"wiat", `buddy: refused: unknown command "wiat" (nearest: wait); ` + "`buddy --help` lists every verb\n"},
		{"rel", `buddy: refused: unknown command "rel" (nearest: release); ` + "`buddy --help` lists every verb\n"},
		{"nosuchverb", `buddy: refused: unknown command "nosuchverb" (no verb is near it); ` + "`buddy --help` lists every verb\n"},
		{"x\ny", `buddy: refused: unknown command "x⏎y" (no verb is near it); ` + "`buddy --help` lists every verb\n"},
	} {
		out, errw, code := f.run(t, f.repo, "", tc.verb)
		if code != 2 || out != "" || errw != tc.want {
			t.Fatalf("%q: exit %d stdout %q\n got %q\nwant %q", tc.verb, code, out, errw, tc.want)
		}
	}
	if out, _, code := f.run(t, f.repo, "", "who", "--help"); code != 0 || out != usageWho+"\n" {
		t.Fatalf("control: a known verb still dispatches: %d %q", code, out)
	}
	if out, _, code := f.run(t, f.repo, "", "--help"); code != 0 || !strings.Contains(out, "agent verbs") {
		t.Fatalf("control: --help prints the whole usage: %d", code)
	}
}

// ls --all keeps every open claim and the newest 25 closed ones, and its last
// line counts the rest and names --all=every; --all=every prints every row
// and no fold; a narrowed list is never cut; any other value is refused.
func TestLsAllIsCapped(t *testing.T) {
	boundedParallel(t)
	w := newWaitFx(t)
	const closed = 28
	for i := range closed {
		slug := fmt.Sprintf("old%02d", i)
		w.ok(t, "sess-a", "claim", slug, "--desc", "x", "--scope", "p/"+slug)
		w.ok(t, "sess-a", "release", slug)
	}
	rows := func(out string) (open, shut int, fold string) {
		for _, l := range lines(out) {
			switch {
			case strings.HasPrefix(l, "(+ "):
				fold = l
			case strings.Contains(l, " open "):
				open++
			default:
				shut++
			}
		}
		return
	}
	out := w.ok(t, "sess-a", "ls", "--all")
	open, shut, fold := rows(out)
	want := "(+ 3 older released or orphaned claim(s) not shown: `buddy ls --all=every` lists them, `buddy ls --all <slug>` one)"
	if open != 1 || shut != 25 || fold != want || !strings.HasSuffix(out, want+"\n") {
		t.Fatalf("open %d closed %d fold %q:\n%s", open, shut, fold, out)
	}
	// The ones left out are the OLDEST closed claims.
	if strings.Contains(out, "old00 ") || strings.Contains(out, "old02 ") || !strings.Contains(out, "old03 ") || !strings.Contains(out, "old27 ") {
		t.Fatalf("the oldest closed rows are the ones folded:\n%s", out)
	}
	out = w.ok(t, "sess-a", "ls", "--all=every")
	if open, shut, fold := rows(out); open != 1 || shut != closed || fold != "" {
		t.Fatalf("--all=every prints every row: open %d closed %d fold %q", open, shut, fold)
	}
	if out := w.ok(t, "sess-a", "ls", "--all", "old00"); !strings.HasPrefix(out, "old00 ") || strings.Contains(out, "(+ ") {
		t.Fatalf("a narrowed list is never cut:\n%s", out)
	}
	// Not even when it names more than the cap.
	named := []string{"ls", "--all"}
	for i := range closed {
		named = append(named, fmt.Sprintf("old%02d", i))
	}
	if _, shut, fold := rows(w.ok(t, "sess-a", named...)); shut != closed || fold != "" {
		t.Fatalf("a narrowed list of %d slugs printed %d rows, fold %q", closed, shut, fold)
	}
	if out := w.ok(t, "sess-a", "ls"); strings.Contains(out, "(+ ") || strings.Contains(out, "old") {
		t.Fatalf("control: plain ls lists open claims only:\n%s", out)
	}
	if _, errw, code := w.as(t, "sess-a", "ls", "--all=some"); code == 0 || !strings.Contains(errw, "refused: ") || !strings.Contains(errw, `--all takes no value or =every, got "some"`) {
		t.Fatalf("an unknown value is refused: %d %q", code, errw)
	}
}

// A send to a session parked on mail says "on mail" and not the waiter's
// definition of what lands one; a claim wait's phrase is the control that
// the note is still there.
func TestMsgNamesAMailWaitInOneWord(t *testing.T) {
	boundedParallel(t)
	w := newWaitFx(t)
	w.ok(t, "sess-a", "wait", "--for-mail")
	out := w.ok(t, "sess-b", "msg", "alpha", "hi")
	if !strings.Contains(out, "; it declared a wait 0s ago on mail, deadline in ") || strings.Contains(out, "a broadcast or its own send") {
		t.Fatalf("the send names the mail wait in one word:\n%s", out)
	}
	// After it landed, the arrival is named (waitPhrase's own words).
	if out := w.ok(t, "sess-b", "msg", "alpha", "again"); !strings.Contains(out, "on mail (#") {
		t.Fatalf("a landed mail wait names its arrival:\n%s", out)
	}
	w.ok(t, "sess-a", "wait", "--on", "api-work")
	if out := w.ok(t, "sess-b", "msg", "alpha", "hi"); !strings.Contains(out, `on claim "api-work"`) {
		t.Fatalf("control: a claim wait keeps its phrase:\n%s", out)
	}
}
