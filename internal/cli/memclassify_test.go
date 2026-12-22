package cli

// The memory slot's classifier (memclassify.go, D-238): what each command
// books. Every "books nothing" row is a light call the slot must never touch
// (a report, a commit message, a prompt heredoc), and each sits beside a row
// that books the same words where they RUN, so a classifier that read nothing
// would fail the second rather than pass the first.

import (
	"strings"
	"testing"
)

func TestMemClassifyBooksWhatRuns(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		cmd        string
		total, det float64
	}{
		// One package, the brief's own spelling, and its heavier forms.
		{"go test ./internal/cli/ -run X -count=1 -p 4", 3, 0},
		{"go test -p 4 -count=1 ./internal/cli", 3, 0},
		{"go test ./...", 6, 0},
		{"go vet ./...", 6, 0},
		{"go test -race ./internal/cli", 5, 0},
		{"go test -race -count=1 ./internal/cli", 5, 0},
		{"go test -race ./...", 6, 0},
		{"go test ./internal/cli ./internal/store", 6, 0},
		{"GOFLAGS=-race go test ./internal/cli", 5, 0},
		{"env GOFLAGS=-race go test ./internal/cli", 5, 0},
		{"go -C sub test ./x", 3, 0},
		{"go run ./cmd/buddy status ./a ./b", 3, 0},
		{"go version", 0, 0},
		{"go env GOMODCACHE", 0, 0},
		{"golangci-lint run ./...", 3, 0},
		{"go test $pkgs", 3, 0},
		// Wrappers and compound shapes an agent writes.
		{"cd x && go test ./...", 6, 0},
		{"timeout 600 go test ./x", 3, 0},
		{"nice -n 5 go test ./x", 3, 0},
		{"time go test ./...", 6, 0},
		{"( cd x; go test ./... ) 2>&1 | tail", 6, 0},
		{"out=$(go test ./... 2>&1); echo \"$out\" | tail", 6, 0},
		{"echo \"$(go test ./x | tail -3)\"", 3, 0},
		{"echo `go test ./x`", 3, 0},
		{"until go test -run T ./x; do :; done", 3, 0},
		{"if go test ./x; then go test ./...; fi", 6, 0},
		{"export R=$(go test ./x)", 3, 0},
		{"go build ./...; go test -race ./...", 6, 0},
		{"for p in a b c; do go test ./$p; done", 3, 0},
		// Codex code pass: process substitutions run at once; a `wait $!`
		// collects one job, not the test, which stays detached (the bare
		// `wait` is the control); update's help and dry run build nothing.
		{"diff <(go test ./a) <(go test ./b)", 6, 0},
		{"cat <(go test ./a)", 3, 0},
		{"go test ./... > log 2>&1 & sleep 1 & wait $!", 6, 6},
		{"go test ./... > log 2>&1 & sleep 1 & wait", 6, 0},
		{"buddy update --help", 0, 0},
		{"buddy update --dry-run", 0, 0},
		{"buddy update --wire-hooks", 3, 0},
		// Fable cross-check: a brace range or a glob is several items or
		// packages, though it decodes as one literal word (the literal list
		// is the control).
		{"for i in {1..12}; do claude --bg -n l$i x; sleep 3; done", 3, 3},
		{"for b in briefs/*.md; do herdr agent start a; done", 3, 3},
		{"for i in 1 2; do claude --bg -n l$i x; done", 2, 2},
		{"go test ./internal/{cli,store}", 6, 0},
		{"go test ./internal/*/", 6, 0},
		// Codex re-verify 1: a QUOTED item is one word, however it reads (the
		// unquoted glob above is the control). The `wait` after the loop is
		// outside the body's list, so its jobs stay detached: they fade, the
		// safe side (waitsLater).
		{"for p in '^Test[A-Z]' '^TestB' '^TestC' '^TestD'; do go test ./internal/cli -run \"$p\" & done; wait", 12, 12},
		// Re-verify 2: a process substitution inside `$(...)` may outlive it
		// (printf does not wait), so it is read as beside the command; the
		// consuming `cat` over-books, the side that refuses.
		{"go test -run \"$(printf %s <(go test ./internal/cli -count=1 >/dev/null))\" ./...", 9, 0},
		{"go test -run \"$(cat <(go test ./internal/cli -list .))\" ./...", 9, 0},
		// Scripts by name.
		{"sh scripts/check.sh hermetic", 8, 0},
		{"sh scripts/check.sh", 8, 0},
		{"./scripts/check.sh live", 8, 0},
		{"bash scripts/check-all.sh", 8, 0},
		{"sh -n scripts/check.sh", 0, 0},
		{"sh scripts/check-env-check.sh", 3, 0},
		{"./scripts/check-pre-push.sh", 3, 0},
		{"sh scripts/codex-review.sh p.md out.md", 0.5, 0},
		{"sh scripts/install.sh", 3, 0},
		{"buddy update", 3, 0},
		{"codex exec --json x", 0.5, 0},
		// Text that does not run books nothing.
		{"git commit -m 'go test ./... passed; sh scripts/check.sh green'", 0, 0},
		{"buddy msg orc-11 \"READY: go test ./... green, check.sh hermetic green\"", 0, 0},
		{"cat > p.md <<'EOF'\ngo test ./...\nsh scripts/check.sh\nEOF", 0, 0},
		{"ssh host 'go test ./...'", 0, 0},
		{"echo go test ./...", 0, 0},
		{"grep -rn \"go test\" .", 0, 0},
		{"git add scripts/check.sh scripts/check-env-check.sh", 0, 0},
		{"command -v go", 0, 0},
		{"make test", 0, 0},
		{"time", 0, 0},
		{"if then fi ((", 0, 0},
		// What a shell is fed does run.
		{"bash <<'SH'\ngo test ./...\nSH", 6, 0},
		{"bash -lc 'go test ./...'", 6, 0},
		{"sh -c \"go test -race ./x\"", 5, 0},
		{"bash <<< 'go test ./x'", 3, 0},
		{"cat <<EOF\n$(go test ./x)\nEOF", 3, 0},
		// At once: sums. Detached: outlives the call.
		{"go test ./a/... & go test ./b/... & wait", 12, 0},
		{"go test ./... | tee log", 6, 0},
		{"go test ./... > /tmp/log 2>&1 &", 6, 6},
		{"coproc go test ./x", 3, 3},
		{"herdr agent start lane-a", 1, 1},
		{"claude --bg --resume abc", 1, 1},
		{"claude -n lane-a --bg", 1, 1},
		{"claude -p hello", 1, 0},
		{"claude --version", 0, 0},
		{"podman machine start", 4, 4},
		{"herdr agent start a; herdr agent start b", 2, 2},
		{"for s in a b c d; do herdr agent start $s; sleep 3; done", 4, 4},
		{"for s in $L; do claude --resume $s --bg; done", 3, 3},
		{"for p in a b; do go test ./$p & done; wait", 6, 6},
		{"printf '%s\\n' a b | xargs -n 1 -P 0 go test", 9, 0},
		{"xargs -P 2 go test", 6, 0},
		{"xargs -P2 go test", 6, 0},
		{"xargs go test", 3, 0},
	} {
		c, _ := classifyMem(tc.cmd)
		if c.total() != tc.total || c.det != tc.det {
			t.Errorf("%q books %v GB (%v detached, kinds %v), want %v (%v detached)", tc.cmd, c.total(), c.det, c.kinds(), tc.total, tc.det)
		}
	}
}

// `codex exec` is a pass behind Codex's own options too (#226): each option, in
// each form 0.179.0 reads, with the bare form as the control. A light row
// differs from a booked one in the one thing that stops the pass.
func TestMemClassifyCodexOptions(t *testing.T) {
	t.Parallel()
	check := func(pass bool, cmd string) {
		t.Helper()
		gb, n := 0.0, 0
		if pass {
			gb, n = 0.5, 1
		}
		if c, w := classifyMem(cmd); c.total() != gb || w.codex != n {
			t.Errorf("%q books %v GB and counts %d passes, want %v and %d", cmd, c.total(), w.codex, gb, n)
		}
	}
	check(true, "codex exec p")
	check(true, "codex e p")
	valued := []string{"-c", "--config", "--enable", "--disable", "--remote", "--remote-auth-token-env", "--env", "-m",
		"--model", "--local-provider", "-p", "--profile", "-s", "--sandbox", "-C", "--cd", "--add-dir", "-a", "--ask-for-approval"}
	for _, o := range append([]string{"-i", "--image"}, valued...) {
		check(true, "codex "+o+"=v exec p")
		check(true, "codex "+o+"=\"$V\" exec p")
		check(false, "codex "+o+" exec")            // the value
		check(false, "codex "+o+"=v")               // no subcommand
		check(false, "codex "+o+"=v exe p")         // another word
		check(false, "codex "+o+" --search exec p") // no value: an error in Codex
		check(false, "codex "+o+" -- exec p")
		check(true, "codex "+o+" - --search exec p")
		if !strings.HasPrefix(o, "--") {
			check(true, "codex "+o+"v exec p")
			check(true, "codex "+o+"k=v exec p")
			check(true, "codex "+o+"\"k=$V\" exec p")
			check(true, "codex "+o+"v\"$V\" exec p")
			check(false, "codex "+o+"\"$V\" exec exec p") // V empty: exec is the value
		}
	}
	for _, o := range valued {
		check(true, "codex "+o+" v exec p")
		check(true, "codex "+o+" \"$V\" e p")
		check(true, "codex "+o+" exec exec p")
		check(false, "codex "+o+" v p exec")
	}
	for _, o := range []string{"-i", "--image"} { // takes every word up to an option
		check(false, "codex "+o+" a.png exec p")
		check(false, "codex "+o+" a.png \"$B\" exec p")
		check(true, "codex "+o+" a.png b.png --search exec p")
		check(true, "codex "+o+" a.png \"$B\" --search exec p")
		check(true, "codex "+o+" a.png --model=\"$M\" exec p")
	}
	for _, o := range []string{"--strict-config", "--cloud", "--oss", "--approve-for-me", "--not-so-yolo", "--yolo", "--worktree", "--search",
		"--dangerously-bypass-approvals-and-sandbox", "--dangerously-bypass-hook-trust", "--no-alt-screen", "--no-daemon"} {
		check(true, "codex "+o+" exec p")
		check(false, "codex "+o)
		check(false, "codex "+o+"=v exec p") // an error in Codex: it takes no value
	}
	// Called bare: classifyMem recovers a panic, which books nothing too.
	for _, text := range []string{"", "-m", "-i", "-i a.png exec p"} {
		var words []shellWord
		for _, w := range strings.Fields(text) {
			words = append(words, shellWord{text: w, known: true})
		}
		if codexExec(words) {
			t.Errorf("codexExec(%q) reads a pass", text)
		}
	}
	check(true, "timeout 60 codex -m x -c 'k=\"v\"' --search -C \"$PWD\" exec p")
	check(true, "codex '--model='\"$M\" exec p")
	check(true, "codex \"--model=$M\" exec p")
	check(true, "codex -c\"model=\\\"$M\\\"\" exec p")
	check(true, "codex \"--model\"=\"$M\" exec p")
	for _, cmd := range []string{"codex", "codex -m", "codex -m x", "codex --help", "codex --help exec", "codex -h exec",
		"codex -m x --version exec", "codex -V exec", "codex -- exec p", "codex -m x -- exec p", "codex 'fix it' exec", "codex - exec",
		"codex -m x review", "codex resume exec", "codex --nosuch exec p", "codex --nosuch=v exec p", "codex -z exec p", "codex -zv exec p",
		"codex $OPTS exec p", "codex \"$PROMPT\"", "codex -m x \"$PROMPT\" exec", "codex --$O exec p", "codex --search\"$O\" exec p", "codex -m --cd=\"$D\" exec p",
		"codex \"$O\"--model=v exec p", "codex \"\"$O exec p", "codex --model\"$O=\" exec exec p", "codex --nosuch=\"$V\" exec p"} {
		check(false, cmd)
	}
}

// The self-gated form: the commands chained after `buddy mem admit` by && are
// not booked again, and nothing else is exempt. Each exempt row is a booked
// row without its admit.
func TestMemClassifySelfGated(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		cmd   string
		total float64
		under bool
	}{
		{"buddy mem admit goall --wait 900 && go test ./...", 0, false},
		{"cd /r && buddy mem admit goall --wait 900 && go test ./...", 0, false},
		{"buddy mem admit goall --wait 900 && go test ./... || echo FAIL", 0, false},
		{"bash -lc 'buddy mem admit goall --wait 900 && go test ./...'", 0, false},
		{"env -u CLAUDE_CODE_SESSION_ID buddy mem admit goall --wait 900 && go test ./...", 0, false},
		{"~/bin/buddy mem admit tier --wait 1800 && sh scripts/check.sh", 0, false},
		{"$HOME/bin/buddy mem admit tier && sh scripts/check.sh", 6 + 2, false}, // a dynamic path is not recognized
		{"buddy mem admit goall goall && { go test ./a/... & go test ./b/... & wait; }", 0, false},
		{"buddy mem admit lane lane && herdr agent start a && herdr agent start b", 0, false},
		// Fable cross-check: a redirection on the admit still gates its tail,
		// and the refusal's braced form keeps a multi-statement command behind
		// it (the unbraced one is the control).
		{"buddy mem admit goall --wait 900 2>/dev/null && go test ./...", 0, false},
		// Codex re-verify 1: what the admit's own redirection runs runs before
		// the admit, so it is judged (the plain redirection above is the control).
		{"buddy mem admit goall >\"$(go test ./... >/dev/null; printf /tmp/mem.log)\" && go test ./...", 6, false},
		{"X=\"$(go test ./...)\" buddy mem admit goall && go test ./...", 6, false},
		{"buddy mem admit goall --wait 900 && { cd /r; go test ./...; }", 0, false},
		{"buddy mem admit goall --wait 900 && cd /r; go test ./...", 6, false},
		// One admit per start (Codex code pass): each admit covers its own tail.
		{"buddy mem admit lane --wait 900 && herdr agent start a && buddy mem admit lane --wait 900 && herdr agent start b", 0, false},
		{"buddy mem admit lane && herdr agent start a && buddy mem admit codex && herdr agent start b", 1, true},
		// Not exempt: a `;`, an `||` before the chain, a wrong kind, a negation.
		{"buddy mem admit codex; go test -race ./...", 6, false},
		{"buddy mem admit lane || true && go test ./...", 6, false},
		{"buddy mem admit nosuch && go test ./...", 6, false},
		{"! buddy mem admit goall && go test ./...", 6, false},
		{"buddy mem admit gotest --wait 9 && go test ./x & go test ./...", 6, false},
		// Under-covering: refused, naming what covers it.
		{"buddy mem admit codex && go test -race ./...", 6, true},
		{"buddy mem admit lane && herdr agent start a && herdr agent start b", 2, true},
		{"buddy mem admit goall && { go test ./a/... & go test ./b/... & wait; }", 12, true},
	} {
		c, w := classifyMem(tc.cmd)
		if c.total() != tc.total || (w.under != "") != tc.under {
			t.Errorf("%q books %v GB, under-covered %v (%q); want %v GB, under-covered %v", tc.cmd, c.total(), w.under != "", w.under, tc.total, tc.under)
		}
	}
	_, w := classifyMem("buddy mem admit codex && go test -race ./...")
	if !strings.Contains(w.under, "buddy mem admit goall --wait 900") {
		t.Errorf("an under-covering admit names the kinds that cover it: %q", w.under)
	}
}

func TestMemClassifyOverride(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ cmd, want string }{
		{"BUDDY_MEM_OK='operator 14:02' sh scripts/check.sh", "operator 14:02"},
		{"cd x && BUDDY_MEM_OK=op go test ./...", "op"},
		{"BUDDY_MEM_OK= go test ./...", ""},
		{"BUDDY_MEM_OK=' ' go test ./...", ""},
		{"BUDDY_MEM_OK=$why go test ./...", ""},
		{"export BUDDY_MEM_OK=op; go test ./...", ""},
		{"echo BUDDY_MEM_OK=op go test", ""},
	} {
		if _, w := classifyMem(tc.cmd); w.override != tc.want {
			t.Errorf("%q: override %q, want %q", tc.cmd, w.override, tc.want)
		}
	}
}

// The fitted slot's cap (D-239) applies where a cost is made, at each start,
// never to a call's total: parts still take the max or sum as the tree says,
// and a kind under the cap is the table's. Each row is priced uncapped beside
// it, so a cap that reached nothing would fail the first column.
func TestMemClassifyCapIsPerStart(t *testing.T) {
	t.Parallel()
	const third8 = 2730.0 / 1024 // one start's cap on an 8 GB machine, whole MiB
	for _, tc := range []struct {
		cmd           string
		limit         float64
		capped, table float64
	}{
		{"sh scripts/check.sh", third8, third8, 8},
		{"go test ./...", third8, third8, 6},
		{"go test -race ./x", third8, third8, 5},
		{"go test ./x", third8, third8, 3},
		{"herdr agent start a", third8, 1, 1},
		{"codex exec x", third8, 0.5, 0.5},
		{"go build ./...; go test -race ./...", third8, third8, 6},           // one after another: the max
		{"go test ./a/... & go test ./b/... & wait", third8, 2 * third8, 12}, // at once: the sum of capped starts
		{"go test ./... | tee log", third8, third8, 6},
		{"printf '%s\\n' a b | xargs -n 1 -P 0 go test", third8, 3 * third8, 9},
		// Twelve lanes in a loop still book twelve: capping a call's total at a
		// third of the machine would book #144's own burst as one start.
		{"for i in 1 2 3 4 5 6 7 8 9 10 11 12; do claude --bg -n l$i x; done", third8, 12, 12},
		{"for s in a b c d; do herdr agent start $s; sleep 3; done", 1, 4, 4},
		{"sh scripts/check.sh", 8, 8, 8},    // a 24 GB machine: nothing in the table is over the cap
		{"sh scripts/check.sh", 1, 1, 8},    // the cap's least, on a machine of 3 GB or less
		{"herdr agent start a", 1, 1, 1},    // and a lane is still a lane there
		{"git status", third8, 0, 0},        // what books nothing has no cap to meet
		{"sh scripts/check.sh", 0, 8, 8},    // no cap (a version-1 config)
		{"sh scripts/check.sh", -1, 8, 8},   // nor a nonsense one
		{"sh scripts/check.sh", 64, 8, 8},   // a cap over the table changes nothing
		{"go test ./x & wait", 2.5, 2.5, 3}, // any cap under the kind's figure is the figure
	} {
		c, _, ok := classifyMemCapped(tc.cmd, tc.limit)
		if !ok || c.total() != tc.capped {
			t.Errorf("%q under a %v GB cap books %v GB, want %v", tc.cmd, tc.limit, c.total(), tc.capped)
		}
		if u, _ := classifyMem(tc.cmd); u.total() != tc.table {
			t.Errorf("control: %q books %v GB by the table, want %v", tc.cmd, u.total(), tc.table)
		}
	}
}

// What makes a call LIGHT is that the walk met no kind, not that it books
// nothing (D-239): a covered admit books nothing and has a kind in its tail,
// and whether it is covered is a question the cap changes. The gate reads
// leaves; these are the three states it tells apart.
func TestMemClassifyLeavesCountKindsMet(t *testing.T) {
	t.Parallel()
	const third8 = 2730.0 / 1024
	for _, tc := range []struct {
		cmd    string
		limit  float64
		leaves int
		total  float64
		under  bool
	}{
		{"git commit -m 'go test ./... green'", 0, 0, 0, false},
		{"buddy mem admit tier --wait 900 && echo ok", 0, 0, 0, false}, // an admit with nothing heavy after it
		{"buddy mem admit goall --wait 900 && go test ./...", 0, 1, 0, false},
		{"go test ./x", 0, 1, 3, false},
		{"go test ./a & go test ./b & wait", 0, 2, 6, false},
		// The 8 GB shapes: covered by the table and not at the cap, and the reverse.
		{"buddy mem admit tier --wait 900 && { go test ./a & go test ./b & wait; }", 0, 2, 0, false},
		{"buddy mem admit tier --wait 900 && { go test ./a & go test ./b & wait; }", third8, 2, 2 * third8, true},
		{"buddy mem admit gotest --wait 900 && go test ./...", 0, 1, 6, true},
		{"buddy mem admit gotest --wait 900 && go test ./...", third8, 1, 0, false},
	} {
		c, w, ok := classifyMemCapped(tc.cmd, tc.limit)
		if !ok || w.leaves != tc.leaves || c.total() != tc.total || (w.under != "") != tc.under {
			t.Errorf("%q under a %v GB cap: %d kinds met, books %v GB, under-covered %v (%q); want %d, %v, %v",
				tc.cmd, tc.limit, w.leaves, c.total(), w.under != "", w.under, tc.leaves, tc.total, tc.under)
		}
	}
}

// A panic in the classifier books nothing; these node shapes are the ones the
// design review named as easy to dereference wrong.
func FuzzClassifyMem(f *testing.F) {
	for _, seed := range []string{"time", "coproc x", "declare -a a=($(go test ./x))", "f() { go test ./...; }; f",
		"case $x in a) go test ./...;; esac", "((x++))", "[[ $(go test ./x) ]]", "let x=1", "select x in a; do :; done",
		"for ((i=0;i<3;i++)); do herdr agent start $i; done", "a=(1 2) go test ./x", "<<<x", "go", "xargs", "env", "sh -c"} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, cmd string) {
		classifyMem(cmd) // recovers by design; must not crash the test binary either
	})
}

// A panic in the walk books nothing and leaves no refusal text: under D-107
// a panic in the gate exits 2 and blocks the call, light ones included. The
// control: the same wrapper hands a walk's cost through untouched.
func TestMemClassifyPanicBooksNothing(t *testing.T) {
	t.Parallel()
	c, w, ok := classifyRecovered(0, func(w *memWalker) memCost {
		w.under = "half-written"
		return w.kindCost("tier", false)
	})
	if !ok || c.total() != memKindCost["tier"] || w.under != "half-written" || w.leaves != 1 {
		t.Fatalf("control: a walk's cost passes through: %+v %+v", c, w)
	}
	c, w, ok = classifyRecovered(0, func(w *memWalker) memCost {
		w.under = "half-written"
		w.kindCost("tier", false)
		panic("a walker bug")
	})
	// leaves 0 too: the gate reads a walk that met no kind as LIGHT, which is
	// what a panicked first walk must be (and ok false is what tells its
	// second walk to fall back to the first, D-239).
	if ok || c.total() != 0 || w == nil || w.under != "" || w.override != "" || w.leaves != 0 {
		t.Fatalf("a panic books nothing, refuses nothing and says it panicked: %v %+v %+v", ok, c, w)
	}
}
