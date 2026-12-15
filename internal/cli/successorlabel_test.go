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
// '-' or '_' (1-32 characters)"), read 2026-12-15.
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
