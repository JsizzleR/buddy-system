package harness

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

const settingsGate = "/tmp/buddy-adapter hook --receipt /tmp/receipt --buddy /tmp/buddy"

// claudeSettingsCompatibility is claudeSettingsGate for a test of admission alone.
func claudeSettingsCompatibility(data []byte, expectedCommand string) error {
	_, err := claudeSettingsGate(data, expectedCommand)
	return err
}

// settingsWith renders one PreToolUse group around the exact gate hook. The
// group and hook members are raw JSON text so a test can write what Go's
// encoder never would: duplicate and case-variant keys.
func settingsWith(group, hook string) string {
	if hook == "" {
		hook = `"type":"command","command":"` + settingsGate + `"`
	}
	if group == "" {
		group = `"matcher":"Edit|Write|NotebookEdit"`
	}
	return `{"hooks":{"PreToolUse":[{` + group + `,"hooks":[{` + hook + `}]}]}}`
}

// F-09: native Claude reads a plain matcher as an EXACT '|'/',' list and
// anything else as a JS RegExp; the adapter read every matcher as an
// unanchored Go regexp. Admitted forms are the ones both read the same way.
func TestClaudeSettingsMatcherSemantics(t *testing.T) {
	for _, test := range []struct {
		matcher string
		admit   bool
	}{
		{`"matcher":""`, true},
		{`"matcher":"*"`, true},
		{`"matcher":".*"`, true},
		{`"matcher":"Edit|Write|NotebookEdit"`, true},
		{`"matcher":"NotebookEdit,Write,Edit"`, true},
		{`"matcher":"Edit|Write|NotebookEdit|Bash"`, true},
		{`"matcher":"^(Edit|Write|NotebookEdit)$"`, true}, // every native qualification fixture
		{`"matcher":"Edit|Write"`, false},                 // Go found Edit inside NotebookEdit
		{`"matcher":"dit|rite"`, false},                   // natively matches nothing
		{`"matcher":"edit|write|notebookedit"`, false},
		{`"matcher":"(?i)edit|write|notebookedit"`, false},
		{`"matcher":"Edit|Write|NotebookEdit.*"`, false},
		{`"matcher":"Edit | Write | NotebookEdit"`, false},
		{`"matcher":"Edit||Write|NotebookEdit"`, false},
		{`"matcher":"|Edit|Write|NotebookEdit"`, false},
		{`"matcher":"Edit|Write|NotebookEdit,"`, false},
		{`"matcher":"^Edit|Write|NotebookEdit$"`, false},
		{`"matcher":"^(Edit|Write|NotebookEdit)"`, false},
		{`"matcher":"^(Edit,Write,NotebookEdit)$"`, false},
		{`"matcher":"^(Edit|Write|Notebook.*)$"`, false},
		{`"matcher":".*Edit"`, false},
		{`"matcher":null`, false},
		{`"matcher":7`, false},
	} {
		t.Run(test.matcher, func(t *testing.T) {
			err := claudeSettingsCompatibility([]byte(settingsWith(test.matcher, "")), settingsGate)
			if (err == nil) != test.admit {
				t.Fatalf("admit=%v, got %v", test.admit, err)
			}
		})
	}
	t.Run("absent matcher", func(t *testing.T) {
		raw := `{"hooks":{"PreToolUse":[{"hooks":[{"type":"command","command":"` + settingsGate + `"}]}]}}`
		if err := claudeSettingsCompatibility([]byte(raw), settingsGate); err != nil {
			t.Fatalf("absent matcher (every tool) refused: %v", err)
		}
	})
	t.Run("coverage split across groups", func(t *testing.T) {
		hook := `"hooks":[{"type":"command","command":"` + settingsGate + `"}]`
		raw := `{"hooks":{"PreToolUse":[{"matcher":"Edit|Write",` + hook + `},{"matcher":"NotebookEdit",` + hook + `}]}}`
		if err := claudeSettingsCompatibility([]byte(raw), settingsGate); err == nil {
			t.Fatal("a matcher naming only some gated tools was admitted")
		}
	})
}

// F-21: Go folded key case and kept the last duplicate, while JSON.parse reads
// the exact key. {"command":"true","Command":"<gate>"} natively runs true.
func TestClaudeSettingsExactKeysAndBounds(t *testing.T) {
	gateHook := `"type":"command","command":"` + settingsGate + `"`
	for _, test := range []struct {
		name, raw string
		admit     bool
	}{
		{"positive control", settingsWith("", ""), true},
		{"timeout at floor", settingsWith("", gateHook+`,"timeout":10`), true},
		{"timeout at ceiling", settingsWith("", gateHook+`,"timeout":600`), true},
		{"explicit sync", settingsWith("", gateHook+`,"async":false`), true},
		{"plugins all off", `{"enabledPlugins":{"a@m":false},` + settingsWith("", "")[1:], true},
		// The four review probes.
		{"case-variant command", settingsWith("", `"type":"command","command":"true","Command":"`+settingsGate+`"`), false},
		{"case-variant async", settingsWith("", gateHook+`,"async":true,"Async":false`), false},
		{"case-variant matcher", settingsWith(`"matcher":"Bash","Matcher":".*"`, ""), false},
		{"case-variant hooks", `{"hooks":{"PreToolUse":[{"matcher":".*","hooks":[],"Hooks":[{` + gateHook + `}]}]}}`, false},
		// Exact duplicates at every level, and an escaped spelling of one.
		{"duplicate top-level hooks", `{"hooks":{},` + settingsWith("", "")[1:], false},
		{"duplicate event", `{"hooks":{"PreToolUse":[],"PreToolUse":[{"matcher":".*","hooks":[{` + gateHook + `}]}]}}`, false},
		{"duplicate matcher", settingsWith(`"matcher":"Bash","matcher":".*"`, ""), false},
		{"duplicate command", settingsWith("", `"type":"command","command":"true","command":"`+settingsGate+`"`), false},
		{"escaped duplicate command", settingsWith("", `"type":"command","command":"true","comm\u0061nd":"`+settingsGate+`"`), false},
		{"duplicate plugin", `{"enabledPlugins":{"a@m":false,"a@m":true},` + settingsWith("", "")[1:], false},
		{"case-variant top-level key", `{"Hooks":{}}`, false},
		{"case-variant type", settingsWith("", `"Type":"command","command":"`+settingsGate+`"`), false},
		{"onFailure block", settingsWith("", gateHook+`,"onFailure":"block"`), true},
		{"onFailure continue", settingsWith("", gateHook+`,"onFailure":"continue"`), false},
		{"onFailure other case", settingsWith("", gateHook+`,"onFailure":"Block"`), false},
		{"onFailure null", settingsWith("", gateHook+`,"onFailure":null`), false},
		{"onFailure true", settingsWith("", gateHook+`,"onFailure":true`), false},
		{"onFailure empty", settingsWith("", gateHook+`,"onFailure":""`), false},
		{"case-variant onFailure", settingsWith("", gateHook+`,"onfailure":"block"`), false},
		{"duplicate onFailure", settingsWith("", gateHook+`,"onFailure":"continue","onFailure":"block"`), false},
		{"onFailure on every entry", settingsWith("", gateHook+`,"onFailure":"block"},{`+gateHook+`,"onFailure":"block"`), true},
		{"onFailure on one entry of two", settingsWith("", gateHook+`,"onFailure":"block"},{`+gateHook), false},
		{"unknown hook key", settingsWith("", gateHook+`,"statusMessage":"x"`), false},
		{"unknown group key", settingsWith(`"matcher":".*","once":true`, ""), false},
		{"missing type", settingsWith("", `"command":"`+settingsGate+`"`), false},
		{"async null", settingsWith("", gateHook+`,"async":null`), false},
		{"async string", settingsWith("", gateHook+`,"async":"false"`), false},
		{"disable null", `{"disableAllHooks":null,` + settingsWith("", "")[1:], false},
		{"timeout tiny", settingsWith("", gateHook+`,"timeout":0.001`), false},
		{"timeout zero", settingsWith("", gateHook+`,"timeout":0`), false},
		{"timeout negative", settingsWith("", gateHook+`,"timeout":-5`), false},
		{"timeout under floor", settingsWith("", gateHook+`,"timeout":9.99`), false},
		{"timeout over ceiling", settingsWith("", gateHook+`,"timeout":601`), false},
		{"timeout overflowing setTimeout", settingsWith("", gateHook+`,"timeout":1e9`), false},
		{"timeout string", settingsWith("", gateHook+`,"timeout":"10"`), false},
		{"timeout null", settingsWith("", gateHook+`,"timeout":null`), false},
		{"hooks null", `{"hooks":{"PreToolUse":[{"matcher":".*","hooks":null}]}}`, false},
		{"trailing data", settingsWith("", "") + `{}`, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			err := claudeSettingsCompatibility([]byte(test.raw), settingsGate)
			if (err == nil) != test.admit {
				t.Fatalf("admit=%v, got %v for %s", test.admit, err, test.raw)
			}
		})
	}
}

// The timeout floor must stay above everything the wrapper can spend before
// it answers deny itself; otherwise native cancellation (not a deny) wins.
func TestClaudeHookTimeoutFloorExceedsWrapperBudget(t *testing.T) {
	worst := HookGateBudget + HookEndpointBudget + HookEndpointBudget // + endpoint WaitDelay
	if float64(claudeHookTimeoutMinSeconds) <= worst.Seconds()+2 {
		t.Fatalf("timeout floor %ds leaves no margin over the wrapper's %v worst case", claudeHookTimeoutMinSeconds, worst)
	}
}

// The native get_settings reply passes through the same strict admission as
// the supplied file (F-09/F-21 "apply identically to supplied and effective").
// The fake writes the effective object's raw bytes, so duplicate keys survive.
func TestClaudeEffectiveSettingsUseStrictAdmission(t *testing.T) {
	gateHook := `"type":"command","command":"` + settingsGate + `"`
	for _, test := range []struct{ name, effective, want string }{
		{"case-variant command", settingsWith("", `"type":"command","command":"true","Command":"`+settingsGate+`"`), `unsupported Claude gate hook key "Command"`},
		{"exact-list matcher missing NotebookEdit", settingsWith(`"matcher":"Edit|Write"`, ""), "does not name NotebookEdit exactly"},
		{"timeout below floor", settingsWith("", gateHook+`,"timeout":1`), "Claude gate timeout must be a number of seconds from 10 to 600"},
		{"duplicate event", `{"hooks":{"PreToolUse":[],"PreToolUse":[{"matcher":".*","hooks":[{` + gateHook + `}]}]}}`, `duplicate key "PreToolUse"`},
		{"positive control", "", ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			b, launch, ctx := claudeFixture(t)
			source := "open(sys.argv[sys.argv.index('--settings')+1]).read()"
			if test.effective != "" {
				path := filepath.Join(t.TempDir(), "effective.json")
				if err := os.WriteFile(path, []byte(test.effective), 0600); err != nil {
					t.Fatal(err)
				}
				source = "open(" + pyQuote(path) + ").read()"
			}
			needle := "  if m['request']['subtype']=='get_settings':\n   body={'effective':json.load(open(sys.argv[sys.argv.index('--settings')+1]))}\n"
			raw := "  if m['request']['subtype']=='get_settings':\n   sys.stdout.write('{\"type\":\"control_response\",\"response\":{\"subtype\":\"success\",\"request_id\":'+json.dumps(m['request_id'])+',\"response\":{\"effective\":'+" + source + ".strip()+'}}}\\n'); sys.stdout.flush(); continue\n"
			fake := strings.Replace(claudeFake, needle, raw, 1)
			if fake == claudeFake {
				t.Fatal("effective-settings fixture mutation did not apply")
			}
			if err := os.WriteFile(b.(*claudeBackend).executable, []byte(fake), 0700); err != nil {
				t.Fatal(err)
			}
			_, err := b.Start(ctx, launch, testAuthorization(t))
			if test.effective == "" {
				if err != nil {
					t.Fatalf("raw effective settings positive control refused: %v", err)
				}
				return
			}
			wantRefusal(t, err, test.want)
		})
	}
}

// #228: a launch file whose gate carries onFailure starts only where the
// native's own settings show it back, at both reads, on a measured build. The controls are the same launch with the key echoed, and with no
// key at all.
func TestClaudeOnFailureMustBeEffective(t *testing.T) {
	const version = "2.1.354"
	measuredOnFailure(t, version)
	gateHook := `"type":"command","command":"` + settingsGate + `"`
	blocking := settingsWith("", gateHook+`,"onFailure":"block"`)
	for _, test := range []struct {
		name, version, supplied string
		// The raw get_settings response bodies, first read then second;
		// FILE is the launch file.
		first, second, want string
	}{
		{"echoed", version, blocking, `{"effective":FILE}`, `{"effective":FILE}`, ""},
		{"absent", version, settingsWith("", ""), `{"effective":FILE}`, `{"effective":FILE}`, ""},
		{"absent on an unmeasured build", "2.1.312", settingsWith("", ""), `{"effective":FILE}`, `{"effective":FILE}`, ""},
		{"stricter than the file", version, settingsWith("", ""), `{"effective":` + blocking + `}`, `{"effective":` + blocking + `}`, ""},
		{"put there on an unmeasured build", "2.1.312", settingsWith("", ""), `{"effective":` + blocking + `}`, `{"effective":` + blocking + `}`, "not measured on this build"},
		{"on one effective entry of two", version, blocking, `{"effective":` + settingsWith("", gateHook+`,"onFailure":"block"},{`+gateHook) + `}`, `{"effective":FILE}`, "disagree on onFailure"},
		{"dropped at the first read", version, blocking, `{"effective":` + settingsWith("", "") + `}`, `{"effective":FILE}`, "do not show the gate's onFailure"},
		{"dropped at the second read", version, blocking, `{"effective":FILE}`, `{"effective":` + settingsWith("", "") + `}`, "do not show the gate's onFailure"},
		{"unmeasured build", "2.1.312", blocking, `{"effective":FILE}`, `{"effective":FILE}`, "onFailure is not measured on 2.1.312"},
		// Go's struct decoding took the last spelling, so each of these stood
		// in for the effective object the native meant.
		{"other spelling, first read", version, blocking, `{"effective":` + settingsWith("", "") + `,"Effective":FILE}`, `{"effective":FILE}`, "missing or malformed"},
		{"other spelling, second read", version, blocking, `{"effective":FILE}`, `{"effective":` + settingsWith("", "") + `,"Effective":FILE}`, "missing or malformed"},
		{"duplicate key", version, blocking, `{"effective":` + settingsWith("", "") + `,"effective":FILE}`, `{"effective":FILE}`, "missing or malformed"},
		{"errors in another spelling", version, blocking, `{"effective":FILE,"errors":["x"],"Errors":[]}`, `{"effective":FILE}`, "missing or malformed"},
	} {
		for _, mode := range []string{"start", "resume"} {
			t.Run(test.name+"/"+mode, func(t *testing.T) {
				b, launch, ctx := claudeFixture(t)
				exe := b.(*claudeBackend).executable
				launch.HarnessVersion, launch.Hooks.Mods = test.version, "builtin-only-"+test.version
				if err := os.WriteFile(launch.HookConfig, []byte(test.supplied), 0600); err != nil {
					t.Fatal(err)
				}
				marker := filepath.Join(t.TempDir(), "executions")
				needle := "  if m['request']['subtype']=='get_settings':\n   body={'effective':json.load(open(sys.argv[sys.argv.index('--settings')+1]))}\n"
				if !strings.Contains(claudeFake, needle) {
					t.Fatal("the fake's get_settings answer was respelled")
				}
				raw := "  if m['request']['subtype']=='get_settings':\n   reads=globals().get('reads',0)+1; body=[" + pyQuote(test.first) + "," + pyQuote(test.second) + "][reads-1].replace('FILE',open(sys.argv[sys.argv.index('--settings')+1]).read())\n" +
					"   sys.stdout.write('{\"type\":\"control_response\",\"response\":{\"subtype\":\"success\",\"request_id\":'+json.dumps(m['request_id'])+',\"response\":'+body+'}}\\n'); sys.stdout.flush(); continue\n"
				fake := strings.Replace(claudeFake, needle, raw, 1)
				fake = strings.ReplaceAll(fake, claudeContractVersion, test.version)
				fake = strings.Replace(fake, "import json,sys\n", "import json,sys\nopen("+strconvQuote(marker)+",'a').write('run\\n')\n", 1)
				if mode == "resume" {
					fake = strings.ReplaceAll(fake, "--session-id", "--resume")
				}
				if err := os.WriteFile(exe, []byte(fake), 0700); err != nil {
					t.Fatal(err)
				}
				r := testRecord(t, "claude", test.version, exe, TierStart, TierResume)
				r.Claude = &ClaudeAdmission{ModProfile: launch.Hooks.Mods, Builtins: claudeKnownBuiltins}
				withAdmissions(t, r)
				var err error
				if mode == "resume" {
					_, err = b.Resume(ctx, launch, launch.NativeSessionID, testAuthorization(t))
				} else {
					_, err = b.Start(ctx, launch, testAuthorization(t))
				}
				if test.want == "" {
					if err != nil || executions(t, marker) == 0 {
						t.Fatalf("positive control refused, or its runs not counted: %v", err)
					}
					return
				}
				wantRefusal(t, err, test.want)
				if n := executions(t, marker); test.name == "unmeasured build" && n != 0 {
					t.Fatalf("%d native executions before the refusal", n)
				}
			})
		}
	}
}

// The shipped list, held to its evidence (D-292): the version is named by one
// committed measurement whose last run passed every check, and that was made on
// the bytes the version's only admission record pins. A second record of the
// version, or a version listed because it is recorded, fails here.
func TestClaudeOnFailureVersionsShipped(t *testing.T) {
	if !slices.Equal(claudeOnFailureVersions, []string{"2.1.354"}) {
		t.Fatalf("the list holds %q", claudeOnFailureVersions)
	}
	for _, version := range claudeOnFailureVersions {
		onFailureEvidence(t, version)
	}
}

// onFailureEvidence holds one listed version to its own measurement file.
func onFailureEvidence(t *testing.T, version string) {
	t.Helper()
	files, err := filepath.Glob("../../docs/admissions/*-claude-" + version + "-onfailure.json")
	if err != nil || len(files) != 1 {
		t.Fatalf("%s is listed with %d measurements: %v", version, len(files), err)
	}
	var evidence struct {
		Harness, Version, SHA256 string
		Runs                     []struct {
			Success bool
			Checks  map[string]bool
			Gate    struct {
				Hooks []struct{ OnFailure string }
			} `json:"effective_gate_entry_both_reads"`
		}
	}
	if err := json.Unmarshal([]byte(mustRead(t, files[0])), &evidence); err != nil {
		t.Fatal(err)
	}
	if evidence.Harness != "claude" || evidence.Version != version || len(evidence.Runs) == 0 {
		t.Fatalf("evidence is for %s %s, %d runs", evidence.Harness, evidence.Version, len(evidence.Runs))
	}
	last := evidence.Runs[len(evidence.Runs)-1]
	for _, check := range []string{"get_settings_shows_onFailure_twice", "exit1.txt_refused_unasked", "garbage.txt_refused_unasked", "slow.txt_refused_unasked", "cut.txt_asked", "control_asked_then_ran", "native_success", "only_expected_provider_paths"} {
		if _, ran := last.Checks[check]; !ran {
			t.Errorf("the last run has no check %s", check)
		}
	}
	for check, passed := range last.Checks {
		if !last.Success || !passed {
			t.Errorf("the last run did not pass %s", check)
		}
	}
	if len(last.Gate.Hooks) != 1 || last.Gate.Hooks[0].OnFailure != "block" {
		t.Errorf("the settings read back were %+v", last.Gate)
	}
	records, err := embeddedAdmissions()
	if err != nil {
		t.Fatal(err)
	}
	pinned := []string{}
	for _, r := range records {
		if r.Harness == "claude" && r.Version == evidence.Version {
			pinned = append(pinned, r.Executable.SHA256)
		}
	}
	if !slices.Equal(pinned, []string{evidence.SHA256}) {
		t.Fatalf("measured on %s; the records of %s pin %q", evidence.SHA256, evidence.Version, pinned)
	}
}

// measuredOnFailure makes versions the measured builds for one test.
func measuredOnFailure(t *testing.T, versions ...string) {
	t.Helper()
	previous := claudeOnFailureVersions
	claudeOnFailureVersions = versions
	t.Cleanup(func() { claudeOnFailureVersions = previous })
}

func pyQuote(s string) string {
	return "'" + strings.ReplaceAll(strings.ReplaceAll(s, `\`, `\\`), "'", `\'`) + "'"
}

// Every native Claude runner writes the adapter's hook with an anchored
// matcher and a 10 s timeout, exactly at the floor. A runner whose settings
// admission refuses would surface only in an operator-authorized native run,
// so read what each runner writes, from its source, and admit it here
// (verification brief, adversarial item 9). The floor on the number of sites
// keeps a respelled runner from turning this into a check of nothing.
func TestClaudeSettingsAdmitWhatTheRunnersWrite(t *testing.T) {
	runners, err := filepath.Glob("../../scripts/qualify-*.py")
	if err != nil {
		t.Fatal(err)
	}
	site := regexp.MustCompile(`"PreToolUse":\s*\[\s*\{\s*"matcher":\s*"([^"\\]*)",\s*"hooks":\s*\[\{"type":\s*"command",\s*"command":\s*gate,\s*"timeout":\s*(\d+)\}\]`)
	found := 0
	for _, runner := range runners {
		src, err := os.ReadFile(runner)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range site.FindAllSubmatch(src, -1) {
			found++
			settings := `{"enabledPlugins":{},"hooks":{"PreToolUse":[{"matcher":"` + string(m[1]) + `","hooks":[{"type":"command","command":"` + settingsGate + `","timeout":` + string(m[2]) + `}]}]}}`
			if err := claudeSettingsCompatibility([]byte(settings), settingsGate); err != nil {
				t.Errorf("%s writes hook settings the adapter refuses: %v\n%s", filepath.Base(runner), err, settings)
			}
		}
	}
	if found < 6 {
		t.Fatalf("read %d runner hook sites, want at least 6: a runner was respelled and is no longer checked", found)
	}
}
