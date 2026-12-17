package cli

import (
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/JsizzleR/buddy-system/internal/fence"
)

// A successor lane's label is `<item>_2`, never `<item>-2` (#198, D-254's
// note of 2026-12-15).
//
// THE FAILURE. The coordinator holds a past-size lane's claims until the
// successor is up, lanes commonly name a second claim `<item>-2`, and hello
// refuses a label that is another live session's open, unparked slug (D-206). So a
// successor opened as `<item>-2` lost its name and its messages went to the
// coordinator. `.` was the first pick and is refused by herdr, whose agent
// name is the same `<label>` in the launch recipe.

// herdrAgentName is herdr's rule for an agent name, as its binary prints it
// ("start with a lowercase letter and contain only lowercase letters, digits,
// '-' or '_' (1-32 characters)"), read 2026-12-15 and measured on 0.9.5.
var herdrAgentName = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,31}$`)

func TestASuccessorLabelIsFreeWhereItsPredecessorsSlugsAreNot(t *testing.T) {
	boundedParallel(t)
	b := newBatchFx(t)
	// sess-a is the coordinator, holding what the past-size lane handed it.
	b.ok(t, "sess-a", "claim", "fix-74", "--desc", "the item", "--scope", "a.go")
	b.ok(t, "sess-a", "claim", "fix-74-2", "--desc", "the item's second claim", "--scope", "b.go")

	hello := func(label string) (string, int) {
		_, errw, code := b.run(t, b.repo, "", "hello", "--session", "sess-d", "--label", label)
		return errw, code
	}
	// The control: the old convention is refused, so the guard was armed.
	if errw, code := hello("fix-74-2"); code == 0 || !strings.Contains(errw, "is the slug of an open claim") {
		t.Fatalf("a label that is the coordinator's open slug: exit %d, %s", code, errw)
	}
	const label = "fix-74_2"
	if !fence.ValidLabel(label) || !herdrAgentName.MatchString(label) {
		t.Fatalf("%q is not a name both buddy and herdr admit", label)
	}
	if errw, code := hello(label); code != 0 {
		t.Fatalf("hello --label %s: exit %d: %s", label, code, errw)
	}
	// It is an address: for a message, and for the hand-on of the claims.
	b.ok(t, "sess-a", "msg", label, "your brief is in the file")
	b.ok(t, "sess-a", "release", "fix-74", "fix-74-2", "--to", label)
	if out := b.ok(t, "sess-a", "who", "sess-d"); !strings.Contains(out, "CLAIMS HELD  2") {
		t.Fatalf("the successor does not hold both claims:\n%s", out)
	}
}

// The launch recipe's label is a buddy label AND a herdr agent name (#201).
//
// THE FAILURE. The recipe gave buddy's rule alone (a-z 0-9 . _ -, 1-64, a
// letter or digit at each end), so a label with a dot, over 32 characters or
// starting with a digit followed the recipe and had its start refused. Nor is
// herdr's rule enough: it admits `ab-`, `all` and `s-ab`, which hello drops.
//
// So the recipe's words are pinned, and the predicate they spell is held equal
// to both rules at once: a change to fence.ValidLabel fails here. A change to
// herdr's does not (nothing here runs herdr); it is re-measured by hand, with
// `herdr agent start <name> --kind claude --pane <no such pane>`.
func TestTheLaunchRecipesLabelRuleIsBuddysAndHerdrs(t *testing.T) {
	const rule = "the label is herdr's agent name too: 1-32 of `a-z 0-9 _ -`, a letter first, or herdr refuses the start; " +
		"a letter or digit last, not `all`, `operator`, `you`, `agent`, `s-`-led or another session's id or open slug"
	b, err := os.ReadFile("../../skills/buddy-fleet/SKILL.md")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(strings.Fields(string(b)), " "), rule) {
		t.Fatalf("the launch recipe does not say:\n%s", rule)
	}
	in := func(c byte, set string) bool { return strings.IndexByte(set, c) >= 0 }
	const letters, digits = "abcdefghijklmnopqrstuvwxyz", "0123456789"
	stated := func(l string) bool { // the sentence above, clause by clause
		if len(l) < 1 || len(l) > 32 {
			return false
		}
		for i := range len(l) {
			if !in(l[i], letters+digits+"_-") {
				return false
			}
		}
		if !in(l[0], letters) || !in(l[len(l)-1], letters+digits) {
			return false
		}
		return l != "all" && l != "operator" && l != "you" && l != "agent" && !strings.HasPrefix(l, "s-")
	}
	// Every string of up to four bytes over one of each class, then the words
	// and the lengths a short string cannot reach.
	names := []string{"", "all", "operator", "you", "agent", "s-abcdef", "alls", "operator_2"}
	for _, n := range []int{31, 32, 33, 64, 65} {
		names = append(names, strings.Repeat("a", n))
	}
	short := []string{""}
	for range 4 {
		var next []string
		for _, n := range short {
			for _, c := range []string{"a", "s", "0", "_", "-", ".", "A", " "} {
				next = append(next, n+c)
			}
		}
		names, short = append(names, next...), next
	}
	var both, buddyOnly, herdrOnly int
	for _, n := range names {
		buddy, herdr := fence.ValidLabel(n), herdrAgentName.MatchString(n)
		if got := stated(n); got != (buddy && herdr) {
			t.Errorf("%q: the recipe's rule says %v, buddy %v, herdr %v", n, got, buddy, herdr)
		}
		switch {
		case buddy && herdr:
			both++
		case buddy:
			buddyOnly++
		case herdr:
			herdrOnly++
		}
	}
	if both == 0 || buddyOnly == 0 || herdrOnly == 0 {
		t.Fatalf("the names do not tell the two rules apart: both %d, buddy only %d, herdr only %d", both, buddyOnly, herdrOnly)
	}
}

// The skills' own text. Every successor name they write takes the `_`; the
// count is the control that the pattern still meets the recipes.
func TestTheSkillsNameASuccessorWithAnUnderscore(t *testing.T) {
	successor := regexp.MustCompile(`<(?:item|lane|label)>([^a-zA-Z0-9\s])[0-9]`)
	n := 0
	for _, p := range skillFiles {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range successor.FindAllStringSubmatch(string(b), -1) {
			if n++; m[1] != "_" {
				t.Errorf("%s names a successor %q: a lane's claim slug may already be that (#198)", p, m[0])
			}
		}
	}
	if n < 5 {
		t.Fatalf("only %d successor names in the skills: the pattern no longer meets the recipes", n)
	}
}

// No skill teaches a blocking wait the verb refuses. handoff.md's clock was
// `buddy wait --until 5m --block`, a timer, which --block has always refused.
func TestTheSkillsBlockOnlyOnAClaimOrMail(t *testing.T) {
	span := regexp.MustCompile("`buddy wait [^`]*`")
	// The flag bare, not a substring: `--for-mail=false` is a timer too.
	lands := regexp.MustCompile("--on |--for-mail[\\s`]")
	n := 0
	for _, p := range skillFiles {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		for _, s := range span.FindAllString(string(b), -1) {
			if !strings.Contains(s, "--block") {
				continue
			}
			if n++; !lands.MatchString(s) {
				t.Errorf("%s teaches %s, which is refused: a timer never lands", p, s)
			}
		}
	}
	if n < 4 {
		t.Fatalf("only %d blocking waits in the skills: the pattern no longer meets the recipes", n)
	}
}
