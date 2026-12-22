package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/JsizzleR/buddy-system/internal/store"
)

// The ids here are invented families (`acme-big`), so no test goes stale with a
// release and none passes because a real name is special.

func TestParseModelID(t *testing.T) {
	for _, tc := range []struct {
		id      string
		family  string // "" = must not parse
		version []int
	}{
		{"acme-big-5-6", "acme-big", []int{5, 6}},
		{"acme-big-5", "acme-big", []int{5}},
		{"acme-big-4-5-20251001", "acme-big", []int{4, 5}},
		{"acme-big-5-20251001", "acme-big", []int{5}},
		{"acme-6.3", "acme", []int{6, 3}},
		{"acme-big-5-10", "acme-big", []int{5, 10}},
		{"acme-3-5-big-20241022", "", nil}, // a word after the version
		{"acme-6.3-star", "", nil},
		{"acme-big", "", nil},
		{"acme-big-20251001", "", nil}, // a date is no version
		{"acme-big-5-6-7-8", "", nil},
		{"acme-big-05-6", "", nil},
		{"Acme-big-5-6", "", nil},
		{"acme-big-5-6[1m]", "", nil},
		{"acme-big-5-6\nx", "", nil},
		{"<synthetic>", "", nil},
		{"5-6", "", nil},
		{"", "", nil},
	} {
		got, ok := parseModelID(tc.id)
		if ok != (tc.family != "") || got.family != tc.family || !reflect.DeepEqual(got.version, tc.version) {
			t.Errorf("%q: got %+v %v, want %q %v", tc.id, got, ok, tc.family, tc.version)
		}
	}
}

func TestNewerModels(t *testing.T) {
	const me = "sess-me"
	for _, tc := range []struct {
		name  string
		seen  []string
		lanes []string
		picks []store.ModelPick
		want  string // "<new> over <lanes>", comma-joined
	}{
		{"newer (the control)", []string{"acme-big-5-5", "acme-big-5-6"}, []string{"acme-big-5-5"}, nil, "acme-big-5-6 over acme-big-5-5"},
		{"ten is over nine", []string{"acme-big-5-10"}, []string{"acme-big-5-9"}, nil, "acme-big-5-10 over acme-big-5-9"},
		{"a missing part is zero", []string{"acme-big-5-1"}, []string{"acme-big-5"}, nil, "acme-big-5-1 over acme-big-5"},
		{"equal", []string{"acme-big-5-5"}, []string{"acme-big-5-5"}, nil, ""},
		{"equal, spelled with a zero", []string{"acme-big-5-0"}, []string{"acme-big-5"}, nil, ""},
		{"equal, another date", []string{"acme-big-5-5-20260101"}, []string{"acme-big-5-5-20250101"}, nil, ""},
		{"older", []string{"acme-big-5-4"}, []string{"acme-big-5-5"}, nil, ""},
		{"another family", []string{"acme-small-9"}, []string{"acme-big-5-5"}, nil, ""},
		{"unparsed seen", []string{"acme-9-big"}, []string{"acme-big-5-5"}, nil, ""},
		{"unparsed lane", []string{"acme-big-5-6"}, []string{"acme-big"}, nil, ""},
		{"no lane yet", []string{"acme-big-5-6"}, nil, nil, ""},
		{"any lane on it ends it", []string{"acme-big-5-6"}, []string{"acme-big-5-6", "acme-big-5-5"}, nil, ""},
		{"the newest of several", []string{"acme-big-5-6", "acme-big-6", "acme-big-5-7"}, []string{"acme-big-5-4", "acme-big-5-5"}, nil, "acme-big-6 over acme-big-5-5"},
		{"two families", []string{"acme-big-6", "acme-small-2"}, []string{"acme-small-1", "acme-big-5"}, nil, "acme-big-6 over acme-big-5,acme-small-2 over acme-small-1"},
		{"told this coordinator", []string{"acme-big-5-6"}, []string{"acme-big-5-5"},
			[]store.ModelPick{{Subject: "acme-big-5-6", Session: me, Told: true}}, ""},
		{"told another coordinator", []string{"acme-big-5-6"}, []string{"acme-big-5-5"},
			[]store.ModelPick{{Subject: "acme-big-5-6", Session: "x", Told: true, Coord: true}}, "acme-big-5-6 over acme-big-5-5"},
		{"answered by a coordinator", []string{"acme-big-5-6"}, []string{"acme-big-5-5"},
			[]store.ModelPick{{Subject: "acme-big-5-6", Session: "x", Told: true}, {Subject: "acme-big-5-6", Session: "x", Coord: true}}, ""},
		{"answered before anyone knew the id", []string{"acme-big-5-6"}, []string{"acme-big-5-5"},
			[]store.ModelPick{{Subject: "acme-big-5-6", Session: "x", Coord: true}, {Subject: "acme-big-5-6", Session: "x", Told: true}}, "acme-big-5-6 over acme-big-5-5"},
		{"a lane's decide answers nothing", []string{"acme-big-5-6"}, []string{"acme-big-5-5"},
			[]store.ModelPick{{Subject: "acme-big-5-6", Session: "x", Told: true}, {Subject: "acme-big-5-6", Session: me}}, "acme-big-5-6 over acme-big-5-5"},
		{"answered, then a newer one", []string{"acme-big-5-6", "acme-big-5-7"}, []string{"acme-big-5-5"},
			[]store.ModelPick{{Subject: "acme-big-5-6", Session: "x", Told: true}, {Subject: "acme-big-5-6", Session: me, Coord: true}}, "acme-big-5-7 over acme-big-5-5"},
		{"answered in another family", []string{"acme-big-5-6"}, []string{"acme-big-5-5"},
			[]store.ModelPick{{Subject: "acme-small-9", Session: "x", Told: true}, {Subject: "acme-small-9", Session: me, Coord: true}}, "acme-big-5-6 over acme-big-5-5"},
		{"answered about no model", []string{"acme-big-5-6"}, []string{"acme-big-5-5"},
			[]store.ModelPick{{Subject: "herm", Session: me, Coord: true}}, "acme-big-5-6 over acme-big-5-5"},
	} {
		var seen []store.ModelSighting
		for _, m := range tc.seen {
			seen = append(seen, store.ModelSighting{Model: m, Label: "l"})
		}
		var got []string
		for _, n := range newerModels(seen, tc.lanes, tc.picks, me) {
			got = append(got, n.New+" over "+n.Lanes)
		}
		if strings.Join(got, ",") != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, strings.Join(got, ","), tc.want)
		}
	}
}

// observeModel gives a session a context row as a live one gets it: a beat
// over its own transcript.
func (f *fixture) observeModel(t *testing.T, session, cwd, model string) {
	t.Helper()
	ts := f.clock.Add(-time.Minute).UTC().Format("2006-01-02T15:04:05.000Z")
	tr := filepath.Join(t.TempDir(), "t.jsonl")
	if err := os.WriteFile(tr, []byte(turnLine(ts, model, "high", 2, 50_000, 1_000, 10, false, 0)+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	in, _ := json.Marshal(map[string]any{"session_id": session, "cwd": cwd, "tool_name": "Read",
		"transcript_path": tr, "tool_input": map[string]any{}})
	if _, errw, code := f.run(t, cwd, string(in), "beat"); code != 0 {
		t.Fatalf("beat: %s", errw)
	}
}

// modelLines is the newer-model lines in a verb's output.
func modelLines(out string) (lines []string) {
	for _, l := range strings.Split(out, "\n") {
		if strings.HasPrefix(l, "model: ") {
			lines = append(lines, l)
		}
	}
	return lines
}

// End to end: who is told, when, once, and what ends it. sess-a coordinates,
// sess-b is the lane, sess-c the next coordinator.
func TestCoordinatorIsToldOnceOfANewerModel(t *testing.T) {
	boundedParallel(t)
	f := callsFixture(t) // sess-a already holds orc-<project>
	orc := func(s, desc string, more ...string) string {
		return f.must(t, s, append([]string{"claim", f.orcSlug(), "--desc", desc, "--scope", ".buddy/slot/" + f.orcSlug()}, more...)...)
	}
	run := func(s, slug, desc string) string {
		return f.must(t, s, "claim", slug, "--desc", desc, "--scope", ".buddy/slot/"+slug, "--scope", ".buddy/slot/main")
	}
	f.observeModel(t, "sess-a", f.repo, "acme-big-5-6")
	f.observeModel(t, "sess-b", f.wtB, "acme-big-5-5")
	if got := modelLines(orc("sess-a", "no lane yet")); got != nil {
		t.Fatalf("no lane has run: %q", got)
	}
	// The lane's own claims never carry it, an item or a run it takes by hand.
	if got := modelLines(f.must(t, "sess-b", "claim", "item", "--desc", "d", "--scope", "pkg/b")); got != nil {
		t.Fatalf("a lane was told: %q", got)
	}
	if got := modelLines(run("sess-b", "lanerun", "FORMING")); got != nil {
		t.Fatalf("a lane's run claim was told: %q", got)
	}
	f.must(t, "sess-b", "release", "lanerun")

	// A forecast says nothing and uses nothing up.
	if got := modelLines(orc("sess-a", "refresh", "--dry-run")); got != nil {
		t.Fatalf("a dry run told: %q", got)
	}
	// A coordinator already holding orc-<project> hears it at its next run.
	// Nor does its claim on anything else.
	if got := modelLines(f.must(t, "sess-a", "claim", "own", "--desc", "d", "--scope", ".buddy/slot/own")); got != nil {
		t.Fatalf("told at a slot claim: %q", got)
	}
	got := modelLines(run("sess-a", "r1", "FORMING riders"))
	if len(got) != 1 {
		t.Fatalf("want one line at the run claim, got %q", got)
	}
	for _, want := range []string{"acme-big-5-5 at the newest", "acme-big-5-6 is in use (seen on alpha)",
		"Nothing was switched", "buddy decide model-pick --for acme-big-5-6 --why"} {
		if !strings.Contains(got[0], want) {
			t.Errorf("the line lacks %q: %s", want, got[0])
		}
	}
	// The run's own row still landed beside the told row.
	forming, told := 0, 0
	r1 := f.claimID(t, "r1")
	for _, r := range f.callRows(t) {
		if r.Kind == store.CallRunState && r.SubjectClaim == r1 && r.State == "forming" {
			forming++
		}
		if r.Kind == "model-pick" && r.Auto && r.Subject == "acme-big-5-6" && r.By.Session == "sess-a" {
			told++
		}
	}
	if forming != 1 || told != 1 {
		t.Fatalf("want one forming row of r1 and one told row, got %d and %d: %s", forming, told, kinds(f.callRows(t)))
	}
	if out, _, _ := f.run(t, f.repo, "", "calls"); strings.Contains(out, "model-pick") {
		t.Fatalf("being told is no call to list: %s", out)
	}
	// Once: not at the next run state, run or orc claim of the same session.
	for _, out := range []string{run("sess-a", "r1", "PINNED riders"), orc("sess-a", "refresh")} {
		if got := modelLines(out); got != nil {
			t.Fatalf("told twice: %q", got)
		}
	}
	// A successor is HANDED the claim and only refreshes it: told there. The
	// item handed to it too, still open and produced by nobody named, makes
	// that coordinator no lane: its own newer model would end the line.
	f.observeModel(t, "sess-c", f.repo, "acme-big-5-6")
	f.must(t, "sess-b", "release", "item", "--to", "charlie")
	f.must(t, "sess-a", "release", "r1")
	f.must(t, "sess-a", "release", f.orcSlug(), "--to", "charlie")
	if got := modelLines(orc("sess-c", "took over")); len(got) != 1 {
		t.Fatalf("the successor was not told once: %q", got)
	}
	f.must(t, "sess-c", "release", f.orcSlug(), "--to", "alpha")

	// A lane cannot answer; the coordinator can, for every one after it.
	out := f.must(t, "sess-b", "decide", "model-pick", "--for", "acme-big-5-6", "--why", "w")
	if !strings.Contains(out, "only by the session holding "+f.orcSlug()) {
		t.Fatalf("a lane's decide must say it answers nothing: %q", out)
	}
	fresh := func(id string) string {
		t.Helper()
		if _, errw, code := f.run(t, f.repo, hookJSON(id, f.repo, "", ""), "hello", "--label", id); code != 0 {
			t.Fatal(errw)
		}
		f.must(t, "sess-a", "release", f.orcSlug(), "--to", id)
		out := orc(id, "took over")
		f.must(t, id, "release", f.orcSlug(), "--to", "alpha")
		return out
	}
	if got := modelLines(fresh("next-1")); len(got) != 1 {
		t.Fatalf("a lane's decide quieted the line: %q", got)
	}
	out = f.must(t, "sess-a", "decide", "model-pick", "--for", "acme-big-5-6", "--why", "operator: stay")
	if !strings.Contains(out, "answered here until a newer one is seen") {
		t.Fatalf("decide: %q", out)
	}
	// A mistyped id says so, and an item whose slug has an id's shape is the item.
	if out := f.must(t, "sess-a", "decide", "model-pick", "--for", "acme-big-5-66", "--why", "w"); !strings.Contains(out, "not resolved") {
		t.Fatalf("decide on an id nobody ran: %q", out)
	}
	f.must(t, "sess-b", "claim", "fix-9", "--desc", "d", "--scope", "pkg/nine")
	if out := f.must(t, "sess-a", "decide", "model-pick", "--for", "fix-9", "--why", "w"); !strings.Contains(out, "the claim fix-9") {
		t.Fatalf("decide on an item: %q", out)
	}
	if got := modelLines(fresh("next-2")); got != nil {
		t.Fatalf("answered, and still told: %q", got)
	}
	f.clock = f.clock.Add(2 * time.Minute)
	f.observeModel(t, "sess-a", f.repo, "acme-big-5-7")
	if got := modelLines(fresh("next-3")); len(got) != 1 || !strings.Contains(got[0], "acme-big-5-7") {
		t.Fatalf("a still newer model is told: %q", got)
	}
}

// What makes a session a lane, against a coordinator that let go first. Each
// case is the same ledger one act away from the control.
func TestOnlyALanesModelEndsTheLine(t *testing.T) {
	boundedParallel(t)
	for _, tc := range []struct {
		name string
		act  func(t *testing.T, f *fixture)
		told bool
	}{
		{"nothing more (the control)", func(t *testing.T, f *fixture) {}, true},
		{"a lane on the newer one holds an item", func(t *testing.T, f *fixture) {
			f.must(t, "sess-c", "claim", "work", "--desc", "d", "--scope", "pkg/c")
		}, false},
		{"it holds a slot, no item", func(t *testing.T, f *fixture) {
			f.must(t, "sess-c", "claim", "work", "--desc", "d", "--scope", ".buddy/slot/port")
		}, true},
		{"it handed its item on, and the claim is closed", func(t *testing.T, f *fixture) {
			f.must(t, "sess-c", "claim", "work", "--desc", "d", "--scope", "pkg/c")
			f.must(t, "sess-c", "release", "work", "--to", "alpha")
			f.must(t, "sess-a", "release", "work")
		}, false},
		{"it only closed another's item, an ex-coordinator's act", func(t *testing.T, f *fixture) {
			f.must(t, "sess-b", "claim", "other", "--desc", "d", "--scope", "pkg/o")
			f.must(t, "sess-b", "release", "other", "--to", "charlie")
			f.must(t, "sess-c", "release", "other", "--outcome", "pass", "--note", "reds=0 x")
		}, true},
		{"a revived session's item, its model not observed again", func(t *testing.T, f *fixture) {
			if _, errw, code := f.run(t, f.repo, hookJSON("sess-c", f.repo, "", ""), "bye"); code != 0 {
				t.Fatal(errw)
			}
			if _, errw, code := f.run(t, f.repo, hookJSON("sess-c", f.repo, "", ""), "hello"); code != 0 {
				t.Fatal(errw)
			}
			f.must(t, "sess-c", "claim", "work", "--desc", "d", "--scope", "pkg/c")
		}, true},
		{"it was handed an item while it coordinated, and let go since", func(t *testing.T, f *fixture) {
			f.must(t, "sess-a", "release", f.orcSlug(), "--to", "charlie")
			f.must(t, "sess-b", "release", "item", "--to", "charlie")
			// As its own rows say nothing, only the hand-on names its role.
			f.must(t, "sess-c", "release", f.orcSlug())
			for _, r := range f.callRows(t) {
				if r.By.Session == "sess-c" {
					t.Fatalf("control: sess-c recorded %s", r.Kind)
				}
			}
		}, true},
		{"it parked its item, held by the coordinator since", func(t *testing.T, f *fixture) {
			// Its claim first: the run claim is a moment the line can come.
			f.must(t, "sess-c", "claim", "work", "--desc", "d", "--scope", "pkg/c")
			f.must(t, "sess-a", "claim", "r0", "--desc", "x", "--scope", ".buddy/slot/r0", "--scope", ".buddy/slot/main")
			f.must(t, "sess-c", "release", "work", "--to", "alpha", "--in-run", "r0")
		}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := callsFixture(t)
			f.observeModel(t, "sess-b", f.wtB, "acme-big-5-5")
			f.observeModel(t, "sess-c", f.repo, "acme-big-5-6")
			f.must(t, "sess-b", "claim", "item", "--desc", "d", "--scope", "pkg/b")
			tc.act(t, f)
			for _, r := range f.callRows(t) {
				if r.Kind == "model-pick" {
					t.Fatal("control: the line came before the claim this case judges")
				}
			}
			out := f.must(t, "sess-a", "claim", f.orcSlug(), "--desc", "refresh", "--scope", ".buddy/slot/"+f.orcSlug())
			want := 0
			if tc.told {
				want = 1
			}
			if got := modelLines(out); len(got) != want {
				t.Fatalf("told %q, want %d", got, want)
			}
		})
	}
}

// The answer is judged where it is given: an id decided before any session ran
// it answers nothing later, and one decided unprompted, but seen, does.
func TestADecideAnswersOnlyAModelSeenThen(t *testing.T) {
	boundedParallel(t)
	for _, seenFirst := range []bool{false, true} {
		f := callsFixture(t)
		f.observeModel(t, "sess-b", f.wtB, "acme-big-5-5")
		f.must(t, "sess-b", "claim", "item", "--desc", "d", "--scope", "pkg/b")
		if seenFirst {
			f.observeModel(t, "sess-c", f.repo, "acme-big-5-6")
		}
		out := f.must(t, "sess-a", "decide", "model-pick", "--for", "acme-big-5-6", "--why", "w")
		if strings.Contains(out, "not resolved") == seenFirst {
			t.Fatalf("seen=%v: %q", seenFirst, out)
		}
		f.observeModel(t, "sess-c", f.repo, "acme-big-5-6")
		f.must(t, "sess-a", "release", f.orcSlug(), "--to", "charlie")
		out = f.must(t, "sess-c", "claim", f.orcSlug(), "--desc", "x", "--scope", ".buddy/slot/"+f.orcSlug())
		if got := modelLines(out); (len(got) == 0) != seenFirst {
			t.Fatalf("seen before the decide: %v, and the line: %q", seenFirst, got)
		}
	}
}

// Two claims of one session at once: the row is the arbiter.
func TestTellModelIsOncePerSession(t *testing.T) {
	boundedParallel(t)
	f := callsFixture(t)
	st, err := store.Open(filepath.Join(f.repo, ".git", "buddy.db"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	const n = 8
	got := make(chan bool, n)
	for i := 0; i < n; i++ {
		go func() {
			first, err := st.TellModel(store.CallFacts{Session: "sess-a", Incarnation: "i", Coord: 1}, "acme-big-5-6")
			if err != nil {
				t.Error(err)
			}
			got <- first
		}()
	}
	firsts := 0
	for i := 0; i < n; i++ {
		if <-got {
			firsts++
		}
	}
	if firsts != 1 {
		t.Fatalf("%d of %d calls were the first", firsts, n)
	}
	if first, err := st.TellModel(store.CallFacts{Session: "sess-c", Incarnation: "i", Coord: 1}, "acme-big-5-6"); err != nil || !first {
		t.Fatalf("another session is told on its own: %v %v", first, err)
	}
	if first, err := st.TellModel(store.CallFacts{Session: "sess-a", Incarnation: "i", Coord: 1}, "acme-big-5-7"); err != nil || !first {
		t.Fatalf("another model is told on its own: %v %v", first, err)
	}
	if _, err := st.TellModel(store.CallFacts{Session: "sess-a"}, "a\nb"); err == nil {
		t.Fatal("a subject that is no id was recorded")
	}
}

// A decide that named a claim or a session which happens to wear a model's id
// was about that claim or session.
func TestADecideOnANamesakeAnswersNothing(t *testing.T) {
	boundedParallel(t)
	const id = "acme-big-5-6"
	for _, tc := range []struct {
		name     string
		namesake func(t *testing.T, f *fixture)
		says     string
	}{
		{"none (the control)", func(t *testing.T, f *fixture) {}, "a model:"},
		{"a claim", func(t *testing.T, f *fixture) {
			f.must(t, "sess-b", "claim", id, "--desc", "d", "--scope", "pkg/n")
		}, "the claim " + id},
		{"a session", func(t *testing.T, f *fixture) {
			if _, errw, code := f.run(t, f.repo, hookJSON("sess-d", f.repo, "", ""), "hello", "--label", id); code != 0 {
				t.Fatal(errw)
			}
		}, "the session " + id},
	} {
		f := callsFixture(t)
		f.observeModel(t, "sess-b", f.wtB, "acme-big-5-5")
		f.observeModel(t, "sess-c", f.repo, id)
		f.must(t, "sess-b", "claim", "item", "--desc", "d", "--scope", "pkg/b")
		orc := []string{"claim", f.orcSlug(), "--desc", "x", "--scope", ".buddy/slot/" + f.orcSlug()}
		if got := modelLines(f.must(t, "sess-a", orc...)); len(got) != 1 {
			t.Fatalf("%s: control: told once, got %q", tc.name, got)
		}
		tc.namesake(t, f)
		if tc.says == "a model:" {
			// The same id under another kind, and a model seen whose id has no
			// family and version, are not answers either, and say so.
			if out := f.must(t, "sess-a", "decide", "extra-review", "--for", id, "--why", "w"); !strings.Contains(out, "not resolved") {
				t.Fatalf("another kind: %q", out)
			}
			// (A session of its own: sess-b's row is the lane evidence.)
			if _, errw, code := f.run(t, f.repo, hookJSON("sess-e", f.repo, "", ""), "hello", "--label", "echo"); code != 0 {
				t.Fatal(errw)
			}
			f.observeModel(t, "sess-e", f.repo, "acme-9-big")
			if out := f.must(t, "sess-a", "decide", "model-pick", "--for", "acme-9-big", "--why", "w"); !strings.Contains(out, "not resolved") {
				t.Fatalf("an unparsed id: %q", out)
			}
		}
		if out := f.must(t, "sess-a", "decide", "model-pick", "--for", id, "--why", "w"); !strings.Contains(out, tc.says) {
			t.Fatalf("%s: decide: %q", tc.name, out)
		}
		f.must(t, "sess-a", "release", f.orcSlug(), "--to", "charlie")
		want := 1
		if tc.says == "a model:" {
			want = 0
		}
		if got := modelLines(f.must(t, "sess-c", orc...)); len(got) != want {
			t.Fatalf("%s: want %d lines, got %q", tc.name, want, got)
		}
	}
}

// One sighting per model, naming the session that ran it last.
func TestModelsSeenNamesTheLatestSession(t *testing.T) {
	boundedParallel(t)
	f := callsFixture(t)
	for _, o := range []struct{ session, cwd, model string }{
		{"sess-a", f.repo, "acme-big-5-6"}, {"sess-c", f.repo, "acme-big-5-6"}, {"sess-b", f.wtB, "acme-big-5-5"}} {
		f.observeModel(t, o.session, o.cwd, o.model)
		f.clock = f.clock.Add(time.Minute)
	}
	f.observeModel(t, "sess-a", f.repo, "acme-big-5-6")
	st, err := store.Open(filepath.Join(f.repo, ".git", "buddy.db"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	got, err := st.ModelsSeen()
	want := []store.ModelSighting{{Model: "acme-big-5-5", Label: "bravo"}, {Model: "acme-big-5-6", Label: "alpha"}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v %v, want %+v", got, err, want)
	}
}

// Claims of one coordinator racing: each reads "not told" before any writes,
// and still one line comes out. (Correct code prints one whatever the timing;
// only how surely a broken one is caught depends on it, hence eight.)
func TestRacingClaimsPrintTheLineOnce(t *testing.T) {
	boundedParallel(t)
	f := callsFixture(t)
	f.observeModel(t, "sess-b", f.wtB, "acme-big-5-5")
	f.observeModel(t, "sess-c", f.repo, "acme-big-5-6")
	f.must(t, "sess-b", "claim", "item", "--desc", "d", "--scope", "pkg/b")
	const n = 8
	outs := make([]strings.Builder, n)
	start, done := make(chan struct{}), make(chan struct{})
	for i := range outs {
		st, err := store.Open(filepath.Join(f.repo, ".git", "buddy.db"), nil)
		if err != nil {
			t.Fatal(err)
		}
		defer st.Close()
		si, err := st.ResolveTarget("alpha")
		if err != nil {
			t.Fatal(err)
		}
		pre := &callsPre{verb: callsClaim, coordSlug: f.orcSlug(), slugs: []string{f.orcSlug()},
			me: store.CallFacts{Session: si.ID, Incarnation: si.Incarnation}}
		go func() {
			<-start
			modelNotice(st, pre, Env{Stdout: &outs[i]})
			done <- struct{}{}
		}()
	}
	close(start)
	for range outs {
		<-done
	}
	lines := 0
	for i := range outs {
		lines += len(modelLines(outs[i].String()))
	}
	if lines != 1 {
		t.Fatalf("%d lines from %d racing claims, want 1", lines, n)
	}
}
