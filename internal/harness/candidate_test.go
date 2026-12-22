package harness

// D-080: the qualification candidate route. Each refusal has a positive
// control in the same table, so "refused" and "the guard never ran" read
// differently.

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The fixture check reads the whole environment, so one proxy variable in the
// shell that runs these tests would fail every positive control and satisfy
// every candidate_outside_fixture row for the wrong reason (#229's code pass).
func init() {
	for _, entry := range os.Environ() {
		if fixtureEnvironment("claude", []string{entry}) != nil {
			name, _, _ := strings.Cut(entry, "=")
			os.Unsetenv(name)
		}
	}
}

// withCandidate binds c for one test and undoes the binding and the record
// set it replaced.
func withCandidate(t *testing.T, c QualificationCandidate) error {
	t.Helper()
	previous := admissionRecords
	t.Cleanup(func() {
		admissionRecords = previous
		candidateState.mu.Lock()
		candidateState.active = nil
		candidateState.mu.Unlock()
	})
	_, err := EnableQualificationCandidate(c)
	return err
}

func sha(t *testing.T, name string) string {
	t.Helper()
	sum, _, err := hashFile(name)
	if err != nil {
		t.Fatal(err)
	}
	return sum
}

// A Claude candidate with no record: refused without the binding, admitted
// with it inside a loopback fixture, and refused for every way the binding or
// the fixture can be wrong, with nothing executed.
func TestCandidateClaudeBinding(t *testing.T) {
	for _, tc := range []struct {
		name, base, want string
		mutate           func(t *testing.T, exe string, c *QualificationCandidate, launch *Launch)
	}{
		{name: "control", base: "http://127.0.0.1:9/"},
		{name: "control-ipv6", base: "http://[::1]:9"},
		{name: "remote-provider", base: "https://api.anthropic.com", want: "candidate_outside_fixture"},
		{name: "no-provider", base: "", want: "candidate_outside_fixture"},
		{name: "localhost-name", base: "http://localhost:9", want: "candidate_outside_fixture"},
		{name: "https-loopback", base: "https://127.0.0.1:9", want: "candidate_outside_fixture"},
		// The candidate record set holds only the bound version, so another
		// declared version has no record at all.
		{name: "other-version", base: "http://127.0.0.1:9", want: "admission_missing",
			mutate: func(t *testing.T, exe string, c *QualificationCandidate, l *Launch) { c.Version = "2.1.290" }},
		// The file is rewritten after binding, below: the typed digest
		// still governs.
		{name: "rewritten-after-bind", base: "http://127.0.0.1:9", want: "artifact_mismatch"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b, launch, ctx := claudeFixture(t)
			exe := b.(*claudeBackend).executable
			marker := filepath.Join(t.TempDir(), "runs")
			countingClaude(t, b, marker)
			withAdmissions(t)
			t.Setenv("ANTHROPIC_BASE_URL", tc.base)
			c := QualificationCandidate{Harness: "claude", Version: claudeContractVersion, Artifact: exe, SHA256: sha(t, exe)}
			if tc.mutate != nil {
				tc.mutate(t, exe, &c, &launch)
			}
			if err := withCandidate(t, c); err != nil {
				t.Fatal(err)
			}
			if tc.name == "rewritten-after-bind" {
				if err := os.WriteFile(exe, []byte(strings.Replace(mustRead(t, exe), "flush=True", "flush=1==1", 1)), 0700); err != nil {
					t.Fatal(err)
				}
			}
			_, err := b.Start(ctx, launch, testAuthorization(t))
			if tc.want == "" {
				if err != nil || executions(t, marker) < 2 {
					t.Fatalf("positive control: %v runs=%d", err, executions(t, marker))
				}
				if !admissionVersionGrants("claude", claudeContractVersion, TierResume) {
					t.Fatal("candidate record must answer the version-keyed tier checks")
				}
				return
			}
			if AdmissionCode(err) != tc.want || executions(t, marker) != 0 {
				t.Fatalf("got %v with %d runs, want %s and none", err, executions(t, marker), tc.want)
			}
		})
	}
}

// The binding is checked when it is made: a wrong digest, a link and a
// relative path refuse; a second binding in one process refuses.
func TestCandidateEnableRefusals(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "claude")
	if err := os.WriteFile(exe, []byte("#!/bin/sh\n"), 0700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link")
	if err := os.Symlink(exe, link); err != nil {
		t.Fatal(err)
	}
	good := QualificationCandidate{Harness: "claude", Version: "9.9.9", Artifact: exe, SHA256: sha(t, exe)}
	for name, c := range map[string]QualificationCandidate{
		"wrong-digest": {Harness: "claude", Version: "9.9.9", Artifact: exe, SHA256: strings.Repeat("0", 64)},
		"link":         {Harness: "claude", Version: "9.9.9", Artifact: link, SHA256: sha(t, exe)},
		// candidate.go exists relative to the test's cwd, with its own digest:
		// only the absolute-path rule refuses it.
		"relative":    {Harness: "claude", Version: "9.9.9", Artifact: "candidate.go", SHA256: sha(t, "candidate.go")},
		"unclean":     {Harness: "claude", Version: "9.9.9", Artifact: dir + "/./claude", SHA256: sha(t, exe)},
		"codex-shape": {Harness: "codex", Version: "9.9.9", Artifact: exe, SHA256: sha(t, exe)},
		"bad-harness": {Harness: "gemini", Version: "9.9.9", Artifact: exe, SHA256: sha(t, exe)},
	} {
		t.Run(name, func(t *testing.T) {
			if err := withCandidate(t, c); AdmissionCode(err) != "candidate_mismatch" || ActiveQualificationCandidate() != nil {
				t.Fatalf("got %v", err)
			}
		})
	}
	t.Run("once", func(t *testing.T) {
		if err := withCandidate(t, good); err != nil {
			t.Fatalf("positive control: %v", err)
		}
		if _, err := EnableQualificationCandidate(good); AdmissionCode(err) != "candidate_mismatch" {
			t.Fatalf("second binding: %v", err)
		}
	})
}

// A bound observer runs in place of the candidate and must be unchanged; any
// other executable refuses. The record binds the candidate's bytes.
func TestCandidateObserver(t *testing.T) {
	for _, fault := range []string{"", "observer-changed", "unbound-executable"} {
		t.Run(fault, func(t *testing.T) {
			b, launch, ctx := claudeFixture(t)
			native := b.(*claudeBackend).executable
			dir := t.TempDir()
			observer := filepath.Join(dir, "observer")
			if err := os.WriteFile(observer, []byte("#!/bin/sh\nexec "+native+" \"$@\"\n"), 0700); err != nil {
				t.Fatal(err)
			}
			withAdmissions(t)
			t.Setenv("ANTHROPIC_BASE_URL", "http://127.0.0.1:9")
			bound := observer
			if fault == "unbound-executable" {
				bound = ""
			}
			if err := withCandidate(t, QualificationCandidate{Harness: "claude", Version: claudeContractVersion, Artifact: native,
				SHA256: sha(t, native), Executable: bound}); err != nil {
				t.Fatal(err)
			}
			if fault == "observer-changed" {
				if err := os.WriteFile(observer, []byte("#!/bin/sh\nexec "+native+" \"$@\" #\n"), 0700); err != nil {
					t.Fatal(err)
				}
			}
			ob, err := NewClaude(observer)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = ob.Close() })
			_, err = ob.Start(ctx, launch, testAuthorization(t))
			if fault == "" {
				if err != nil {
					t.Fatalf("positive control: %v", err)
				}
				return
			}
			if AdmissionCode(err) != "candidate_mismatch" {
				t.Fatalf("got %v", err)
			}
		})
	}
}

func codexCandidateTree(t *testing.T) (exe, hooks string) {
	t.Helper()
	root := t.TempDir()
	for name, body := range map[string]string{"bin/codex": "#!/bin/sh\nexit 1\n", "bin/codex-code-mode-host": "host", "codex-path/rg": "rg"} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(root, name)), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, name), []byte(body), 0755); err != nil {
			t.Fatal(err)
		}
	}
	return filepath.Join(root, "bin", "codex"), filepath.Join(t.TempDir(), "hooks.json")
}

const codexFixtureConfig = `model_provider = "buddy_fixture"
model = "gpt-6.1-sol"
[model_providers.buddy_fixture]
name = "Buddy deterministic local fixture"
base_url = "http://127.0.0.1:4242/v1"
wire_api = "responses"
[features]
apps = false
`

// codexFixtureHooks is the hook block qualify-mixed-fleet.py and
// qualify-adapters.py write after the provider (shape copied from a
// 2026-10-13 fixture; paths shortened).
const codexFixtureHooks = `[[hooks.PreToolUse]]
matcher = "^(apply_patch|Bash)$"
[[hooks.PreToolUse.hooks]]
type = "command"
command = "'/x/bin/buddy-adapter' hook --receipt '/x/worker.json' --buddy '/x/bin/buddy'"
timeout = 10

[hooks.state."/x/codex/config.toml:pre_tool_use:0:0"]
trusted_hash = "sha256:7d6fdf152a45adf1d11244536e349049538a9955cbe4acb6ee8e67182c2a1e76"
`

// Codex reads its provider from CODEX_HOME/config.toml (the hook config's
// directory); only a provider on a loopback IP is a fixture, and anything
// that could select a provider another way refuses. The package is the
// candidate's tree as bound: an addition after binding refuses.
func TestCandidateCodexFixture(t *testing.T) {
	for _, tc := range []struct{ name, config, want string }{
		{"control", codexFixtureConfig, ""},
		{"remote", strings.Replace(codexFixtureConfig, "http://127.0.0.1:4242/v1", "https://api.openai.com/v1", 1), "candidate_outside_fixture"},
		{"other-provider", strings.Replace(codexFixtureConfig, `model_provider = "buddy_fixture"`, `model_provider = "openai"`, 1), "candidate_outside_fixture"},
		{"profile", "profile = \"real\"\n" + codexFixtureConfig, "candidate_outside_fixture"},
		{"profiles-table", codexFixtureConfig + "[profiles.real]\nmodel_provider = \"openai\"\n", "candidate_outside_fixture"},
		{"dotted-top", "model_providers.buddy_fixture.base_url = \"https://x\"\n" + codexFixtureConfig, "candidate_outside_fixture"},
		{"no-config", "", "candidate_outside_fixture"},
		// The hook block every Codex qualification fixture writes into the
		// same config.toml: array tables for the hooks, a quoted state key.
		// The first native release run (0.162.1, 2026-10-13) refused every
		// adapter suite on it, because an array table refused whole.
		{"fixture-hooks", codexFixtureConfig + codexFixtureHooks, ""},
		{"provider-array-table", codexFixtureConfig + "[[model_providers.buddy_fixture.extra]]\nbase_url = \"https://api.openai.com/v1\"\n", "candidate_outside_fixture"},
		{"providers-array-table", codexFixtureConfig + "[[model_providers]]\nbase_url = \"https://api.openai.com/v1\"\n", "candidate_outside_fixture"},
		{"profiles-array-table", codexFixtureConfig + "[[profiles]]\nmodel_provider = \"openai\"\n", "candidate_outside_fixture"},
		{"quoted-array-table", codexFixtureConfig + "[[\"model_providers\".buddy_fixture]]\nbase_url = \"https://api.openai.com/v1\"\n", "candidate_outside_fixture"},
		{"spaced-array-table", codexFixtureConfig + "[[model_providers . buddy_fixture]]\nbase_url = \"https://api.openai.com/v1\"\n", "candidate_outside_fixture"},
		// Keys inside a hook array element are not the provider's.
		{"hook-element-base-url", codexFixtureConfig + "[[hooks.PreToolUse]]\nbase_url = \"https://api.openai.com/v1\"\n", ""},
		// ... even right after the provider's own table: the array header
		// ends that table, so the provider keeps its loopback base_url.
		{"hook-element-after-provider", strings.Replace(codexFixtureConfig, "wire_api = \"responses\"\n",
			"wire_api = \"responses\"\n[[hooks.PreToolUse]]\nbase_url = \"https://api.openai.com/v1\"\n", 1), ""},
		{"multi-line-string", codexFixtureConfig + codexFixtureHooks + "[notes]\nx = \"\"\"\n[model_providers.buddy_fixture]\nbase_url = \"https://x\"\n\"\"\"\n", "candidate_outside_fixture"},
		// #229: names a TOML reader takes for profile, profiles or
		// model_providers, spelled so the scan did not.
		{"quoted-profile-key", "\"profile\" = \"live\"\n" + codexFixtureConfig, "candidate_outside_fixture"},
		{"literal-quoted-profile-key", "'profile' = \"live\"\n" + codexFixtureConfig, "candidate_outside_fixture"},
		{"spaced-profiles-table", codexFixtureConfig + "[profiles . live]\nmodel_provider = \"openai\"\n", "candidate_outside_fixture"},
		{"quoted-profiles-table", codexFixtureConfig + "[\"profiles\".live]\nmodel_provider = \"openai\"\n", "candidate_outside_fixture"},
		// TOML reads the first table as live's, and selects the second.
		{"quoted-provider-table", strings.NewReplacer(`"buddy_fixture"`, `"'live'"`, "[model_providers.buddy_fixture]", "[model_providers.'live']").Replace(codexFixtureConfig) +
			"[model_providers.\"'live'\"]\nbase_url = \"https://example.org/v1\"\n", "candidate_outside_fixture"},
		// Shapes by which the selected provider's real table, or a header or
		// key after them, was not where the scan looked (#229's panel).
		{"dotted-provider-id", strings.NewReplacer(`"buddy_fixture"`, `"a.b"`, "[model_providers.buddy_fixture]", "[model_providers.a.b]").Replace(codexFixtureConfig), "candidate_outside_fixture"},
		{"key-under-model-providers", codexFixtureConfig + "[model_providers]\nreal = 1\n", "candidate_outside_fixture"},
		{"quoted-provider-key", codexFixtureConfig[:strings.Index(codexFixtureConfig, "[features]")] + "\"base_url\" = \"https://x\"\n", "candidate_outside_fixture"},
		{"multi-line-inline-table", strings.Replace(codexFixtureConfig, "wire_api", "http_headers = {\nwire_api", 1), "candidate_outside_fixture"},
		{"multi-line-array", strings.Replace(codexFixtureConfig, "model = ", "x = [\n[1.5]]\nmodel = ", 1), "candidate_outside_fixture"},
		{"quoted-key-holding-equals", codexFixtureConfig + "\"x=y\" = [\n[1.5]]\n", "candidate_outside_fixture"},
		{"dotenv", codexFixtureConfig, "candidate_outside_fixture"},
		{"inline-profiles", "profiles = { live = { model_provider = \"openai\" } }\n" + codexFixtureConfig, "candidate_outside_fixture"},
		{"inline-providers", "model_providers = { x = { base_url = \"https://x\" } }\n" + codexFixtureConfig, "candidate_outside_fixture"},
		{"package-addition", codexFixtureConfig, "package_mismatch"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			exe, hooks := codexCandidateTree(t)
			if tc.config != "" {
				if err := os.WriteFile(filepath.Join(filepath.Dir(hooks), "config.toml"), []byte(tc.config), 0600); err != nil {
					t.Fatal(err)
				}
			}
			withAdmissions(t)
			if err := withCandidate(t, QualificationCandidate{Harness: "codex", Version: "0.170.0", Artifact: exe, SHA256: sha(t, exe)}); err != nil {
				t.Fatal(err)
			}
			if tc.name == "dotenv" {
				if err := os.WriteFile(filepath.Join(filepath.Dir(hooks), ".env"), []byte("HTTP_PROXY=http://x\n"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			if tc.name == "package-addition" {
				if err := os.WriteFile(filepath.Join(filepath.Dir(exe), "extra"), []byte("x"), 0755); err != nil {
					t.Fatal(err)
				}
			}
			_, err := admitExecutable("codex", exe, statOf(t, exe), Launch{HarnessVersion: "0.170.0", HookConfig: hooks}, TierResume)
			if tc.want == "" {
				if err != nil {
					t.Fatalf("positive control: %v", err)
				}
				return
			}
			if AdmissionCode(err) != tc.want {
				t.Fatalf("got %v, want %s", err, tc.want)
			}
		})
	}
}

// #229: Codex reserves its own provider ids, so a loopback base_url in a table
// under one need not be where the requests go. The control is the
// same config under an id Codex does not reserve.
func TestCandidateCodexBuiltinProviderRefuses(t *testing.T) {
	for id, want := range map[string]string{"buddy_fixture": "", "openai-fixture": "",
		"openai": "candidate_outside_fixture", "ollama": "candidate_outside_fixture", "lmstudio": "candidate_outside_fixture",
		"amazon-bedrock": "candidate_outside_fixture", "amazon-bedrock-runtime": "candidate_outside_fixture", "gcp": "candidate_outside_fixture"} {
		t.Run(id, func(t *testing.T) {
			hooks := filepath.Join(t.TempDir(), "hooks.json")
			config := strings.ReplaceAll(codexFixtureConfig, "buddy_fixture", id)
			if err := os.WriteFile(filepath.Join(filepath.Dir(hooks), "config.toml"), []byte(config), 0600); err != nil {
				t.Fatal(err)
			}
			err := qualificationFixture("codex", Launch{HookConfig: hooks})
			if AdmissionCode(err) != want || want == "" && err != nil {
				t.Fatalf("got %v, want %q", err, want)
			}
		})
	}
}

// Codex reaches the environment check too: a good config, then one proxy.
func TestCandidateCodexEnvironmentRefuses(t *testing.T) {
	hooks := filepath.Join(t.TempDir(), "hooks.json")
	if err := os.WriteFile(filepath.Join(filepath.Dir(hooks), "config.toml"), []byte(codexFixtureConfig), 0600); err != nil {
		t.Fatal(err)
	}
	if err := qualificationFixture("codex", Launch{HookConfig: hooks}); err != nil {
		t.Fatalf("positive control: %v", err)
	}
	t.Setenv("HTTPS_PROXY", "http://sentinel:1")
	err := qualificationFixture("codex", Launch{HookConfig: hooks})
	if AdmissionCode(err) != "candidate_outside_fixture" || !strings.Contains(err.Error(), "inherited HTTPS_PROXY:") || strings.Contains(err.Error(), "sentinel") {
		t.Fatalf("got %v", err)
	}
}

// The refusal quotes the config's own key: one bounded line, no bidi override.
func TestCandidateCodexRefusalIsBounded(t *testing.T) {
	hooks := filepath.Join(t.TempDir(), "hooks.json")
	config := "\"\u202e" + strings.Repeat("x", 60000) + "\" = 1\n" + codexFixtureConfig
	if err := os.WriteFile(filepath.Join(filepath.Dir(hooks), "config.toml"), []byte(config), 0600); err != nil {
		t.Fatal(err)
	}
	err := qualificationFixture("codex", Launch{HookConfig: hooks})
	if err == nil || !strings.Contains(err.Error(), "Codex fixture config sets") ||
		len(err.Error()) > nativeErrorCap+128 || strings.Contains(err.Error(), "\u202e") {
		t.Fatalf("%d bytes: %.200v", len(err.Error()), err)
	}
}

// #229: a variable that can send the native's requests past the loopback
// fixture refuses before anything runs, on start and resume, naming the
// variable and never its value. The empty row is the control: the same launch
// starts. CLAUDE_CODE_USE_NEXT is no real name: a candidate's release may add
// one no list here holds.
func TestCandidateEnvironmentRefuses(t *testing.T) {
	names := []string{"CLAUDE_CODE_USE_ANTHROPIC_AWS", "CLAUDE_CODE_USE_ANTHROPIC_GOOGLE_CLOUD", "CLAUDE_CODE_USE_BEDROCK",
		"CLAUDE_CODE_USE_FOUNDRY", "CLAUDE_CODE_USE_MANTLE", "CLAUDE_CODE_USE_VERTEX", "CLAUDE_CODE_USE_GATEWAY", "CLAUDE_CODE_USE_NEXT",
		"ANTHROPIC_UNIX_SOCKET", "ANTHROPIC_PROFILE", "ANTHROPIC_CONFIG_DIR", "HTTP_PROXY", "https_proxy", "ALL_PROXY"}
	for _, name := range names {
		for _, value := range []string{"", "0", "sentinel-7f3a"} {
			for _, mode := range []string{"start", "resume"} {
				t.Run(name+"="+value+"/"+mode, func(t *testing.T) {
					b, launch, ctx := claudeFixture(t)
					exe := b.(*claudeBackend).executable
					marker := filepath.Join(t.TempDir(), "runs")
					countingClaude(t, b, marker)
					if mode == "resume" {
						if err := os.WriteFile(exe, []byte(strings.ReplaceAll(mustRead(t, exe), "--session-id", "--resume")), 0700); err != nil {
							t.Fatal(err)
						}
					}
					withAdmissions(t)
					t.Setenv("ANTHROPIC_BASE_URL", "http://127.0.0.1:9")
					t.Setenv(name, value)
					if err := withCandidate(t, QualificationCandidate{Harness: "claude", Version: claudeContractVersion, Artifact: exe, SHA256: sha(t, exe)}); err != nil {
						t.Fatal(err)
					}
					var err error
					if mode == "resume" {
						_, err = b.Resume(ctx, launch, launch.NativeSessionID, testAuthorization(t))
					} else {
						_, err = b.Start(ctx, launch, testAuthorization(t))
					}
					if value == "" {
						if err != nil || executions(t, marker) < 2 {
							t.Fatalf("positive control: %v runs=%d", err, executions(t, marker))
						}
						return
					}
					if AdmissionCode(err) != "candidate_outside_fixture" || !strings.Contains(err.Error(), "refuses inherited "+name+":") ||
						strings.Contains(err.Error(), "sentinel") || executions(t, marker) != 0 {
						t.Fatalf("got %v with %d runs", err, executions(t, marker))
					}
				})
			}
		}
	}
	// Outside the candidate route the provider is the operator's business.
	t.Run("production", func(t *testing.T) {
		b, launch, ctx := claudeFixture(t)
		t.Setenv("CLAUDE_CODE_USE_BEDROCK", "1")
		if _, err := b.Start(ctx, launch, testAuthorization(t)); err != nil {
			t.Fatalf("a production launch was refused for its provider: %v", err)
		}
	})
}

func TestFixtureEnvironment(t *testing.T) {
	for _, tc := range []struct {
		harness, entry string
		refused        bool
	}{
		{"claude", "CLAUDE_CODE_USE_BEDROCK=1", true},
		{"claude", "CLAUDE_CODE_USE_BEDROCK=", false},
		{"claude", "ANTHROPIC_BEDROCK_BASE_URL=https://x", false}, // inert without its switch
		{"claude", "CLAUDE_CODE_USEFUL=1", false},
		{"claude", "NO_PROXY=127.0.0.1", false},
		{"codex", "CLAUDE_CODE_USE_BEDROCK=1", false}, // not Codex's
		{"codex", "HTTPS_PROXY=http://x", true},
		{"codex", "http_proxy=http://x", true},
		{"codex", "PATH=/bin", false},
	} {
		if err := fixtureEnvironment(tc.harness, []string{"HOME=/x", tc.entry}); (err != nil) != tc.refused {
			t.Errorf("%s %s: %v", tc.harness, tc.entry, err)
		}
	}
	// A name is untrusted text: a newline in one must not start a line.
	err := fixtureEnvironment("claude", []string{"CLAUDE_CODE_USE_X\nbuddy-adapter: forged=sentinel"})
	if err == nil || strings.ContainsAny(err.Error(), "\n") || strings.Contains(err.Error(), "sentinel") {
		t.Errorf("name not fenced, or value shown: %v", err)
	}
}

// Every control receipt names the candidate, and a candidate's captured
// receipt resumes only under the same candidate; a production receipt never
// resumes under one. The positive controls pass this check and fail later
// (an empty journal), so the refusal is the candidate rule and nothing else.
func TestCandidateResumeAndReceipts(t *testing.T) {
	for _, tc := range []struct {
		name          string
		saved, active bool
		otherSum      bool
		want          string
	}{
		{"production-control", false, false, false, ""},
		{"candidate-control", true, true, false, ""},
		{"candidate-receipt-production-resume", true, false, false, "candidate_mismatch"},
		{"production-receipt-candidate-resume", false, true, false, "candidate_mismatch"},
		{"other-candidate", true, true, true, "candidate_mismatch"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b, launch, _ := claudeFixture(t)
			exe := b.(*claudeBackend).executable
			t.Setenv("ANTHROPIC_BASE_URL", "http://127.0.0.1:9")
			bound := QualificationCandidate{Harness: "claude", Version: claudeContractVersion, Artifact: exe, SHA256: sha(t, exe)}
			saved := Saved{Schema: Schema, Identity: Identity{"buddy.lifecycle.v1", "claude", "00000000-0000-4000-8000-000000000001", "captured"}, Launch: launch}
			if tc.saved {
				s := bound
				if tc.otherSum {
					s.SHA256 = strings.Repeat("a", 64)
				}
				saved.Candidate = &s
			}
			if tc.active {
				if err := withCandidate(t, bound); err != nil {
					t.Fatal(err)
				}
			}
			receipt := filepath.Join(t.TempDir(), "receipt.json")
			data, _ := json.Marshal(saved)
			if err := os.WriteFile(receipt, data, 0600); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(receipt+".events", nil, 0600); err != nil {
				t.Fatal(err)
			}
			ledger := &fakeLedger{}
			c, err := NewController(b, ledger, receipt)
			if err != nil {
				t.Fatal(err)
			}
			r, err := c.Resume(context.Background())
			c.Close()
			if got, want := r.QualificationCandidate, map[bool]string{true: bound.SHA256, false: ""}[tc.active]; got != want {
				t.Fatalf("receipt names candidate %q, want %q", got, want)
			}
			if tc.want == "" {
				if err == nil || AdmissionCode(err) != "" {
					t.Fatalf("positive control should pass the candidate rule and fail later: %v", err)
				}
				return
			}
			if AdmissionCode(err) != tc.want || len(ledger.events) != 0 {
				t.Fatalf("got %v, ledger events %v", err, ledger.events)
			}
		})
	}
}

// The binding REPLACES the record set: a build that a record admits in an
// ordinary adapter is refused by a candidate adapter, so no launch from it
// can be a production launch wearing a candidate receipt.
func TestCandidateReplacesRecords(t *testing.T) {
	recorded, _ := codexCandidateTree(t)
	cand, hooks := codexCandidateTree(t)
	if err := os.WriteFile(cand, []byte("#!/bin/sh\nexit 2\n"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(filepath.Dir(hooks), "config.toml"), []byte(codexFixtureConfig), 0600); err != nil {
		t.Fatal(err)
	}
	r := testRecord(t, "codex", "0.160.0", recorded, TierStart)
	r.Executable.Path = "bin/codex"
	var err error
	if r.Package, err = buildPackageManifest(filepath.Dir(filepath.Dir(recorded))); err != nil {
		t.Fatal(err)
	}
	withAdmissions(t, r)
	launch := Launch{HarnessVersion: "0.160.0", HookConfig: hooks}
	if _, err := admitExecutable("codex", recorded, statOf(t, recorded), launch, TierStart); err != nil {
		t.Fatalf("positive control: the record admits its build: %v", err)
	}
	if err := withCandidate(t, QualificationCandidate{Harness: "codex", Version: "0.160.0", Artifact: cand, SHA256: sha(t, cand)}); err != nil {
		t.Fatal(err)
	}
	if _, err := admitExecutable("codex", recorded, statOf(t, recorded), launch, TierStart); err == nil {
		t.Fatal("a candidate adapter admitted a recorded build")
	}
	if records, _ := admissionRecords("codex", ""); len(records) != 1 || records[0].Executable.SHA256 != sha(t, cand) {
		t.Fatalf("record set under a candidate: %d records", len(records))
	}
}

// D-235: the candidate's synthesized record grants own_claim_warn for a
// Claude candidate, so the suite that earns the tier can launch the posture
// it measures, and never for Codex, which has no such tier (a Codex warn is
// refused at launch). Positive control: start is granted to both.
func TestCandidateOwnClaimWarnTier(t *testing.T) {
	b, _, _ := claudeFixture(t)
	exe := b.(*claudeBackend).executable
	withAdmissions(t)
	if err := withCandidate(t, QualificationCandidate{Harness: "claude", Version: claudeContractVersion, Artifact: exe, SHA256: sha(t, exe)}); err != nil {
		t.Fatal(err)
	}
	if !admissionVersionGrants("claude", claudeContractVersion, TierStart) || !admissionVersionGrants("claude", claudeContractVersion, TierOwnClaimWarn) {
		t.Fatal("a Claude candidate must grant start and own_claim_warn")
	}
	if rec, err := admissionRecords("claude", ""); err != nil || len(rec) != 1 {
		t.Fatalf("candidate records: %v %v", rec, err)
	}
}

// A REAL Codex candidate through the same factory, not a record edited by
// hand: an append moved outside its Claude guard must fail here (Codex code
// pass, finding 1). Its own test: a process binds one candidate.
func TestCandidateCodexNoOwnClaimWarnTier(t *testing.T) {
	withAdmissions(t)
	cand, _ := codexCandidateTree(t)
	if err := withCandidate(t, QualificationCandidate{Harness: "codex", Version: "0.160.0", Artifact: cand, SHA256: sha(t, cand)}); err != nil {
		t.Fatal(err)
	}
	if !admissionVersionGrants("codex", "0.160.0", TierStart) {
		t.Fatal("positive control: a Codex candidate grants start")
	}
	if admissionVersionGrants("codex", "0.160.0", TierOwnClaimWarn) {
		t.Fatal("a Codex candidate must never grant own_claim_warn")
	}
}

// #225: a candidate whose exact bytes a committed record names must report
// that record's built-ins, not the code's longer known list: two Codex
// suites run a Claude peer on such a build. The match is the sha256 alone: other
// bytes under the same version get the known list, and recorded bytes typed
// under another version refuse. A record set that cannot be read refuses.
func TestCandidateBuiltinsOfRecordedBytes(t *testing.T) {
	two := []string{"cc-plugin-agents-md", "cc-plugin-plugin-authoring"}
	for _, tc := range []struct {
		name, version string
		recorded      bool
		want          []string
		code          string
	}{
		{"recorded", claudeContractVersion, true, two, ""},
		{"other-bytes-same-version", claudeContractVersion, false, claudeKnownBuiltins, ""},
		{"recorded-other-version", "2.1.290", true, nil, "candidate_mismatch"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b, _, _ := claudeFixture(t)
			exe := b.(*claudeBackend).executable
			r := testRecord(t, "claude", claudeContractVersion, exe, TierStart)
			r.Claude = &ClaudeAdmission{ModProfile: r.Claude.ModProfile, Builtins: two}
			if !tc.recorded {
				r.Executable.SHA256 = strings.Repeat("a", 64)
			}
			withAdmissions(t, r)
			err := withCandidate(t, QualificationCandidate{Harness: "claude", Version: tc.version, Artifact: exe, SHA256: sha(t, exe)})
			if AdmissionCode(err) != tc.code || (err != nil) != (tc.code != "") {
				t.Fatalf("got %v, want %q", err, tc.code)
			}
			if err != nil {
				return
			}
			got, err := admissionRecords("claude", "")
			if err != nil || len(got) != 1 || !slices.Equal(got[0].Claude.Builtins, tc.want) {
				t.Fatalf("candidate built-ins %+v %v, want %q", got, err, tc.want)
			}
			// Nothing else comes from the record, which grants start alone.
			if !got[0].grants(TierResume) {
				t.Fatal("the candidate took the record's tiers")
			}
		})
	}
	t.Run("unreadable-records", func(t *testing.T) {
		b, _, _ := claudeFixture(t)
		exe := b.(*claudeBackend).executable
		withAdmissions(t)
		admissionRecords = func(string, string) ([]AdmissionRecord, error) {
			return nil, refuse("admission_unreadable", "test")
		}
		if err := withCandidate(t, QualificationCandidate{Harness: "claude", Version: claudeContractVersion, Artifact: exe, SHA256: sha(t, exe)}); AdmissionCode(err) != "admission_unreadable" {
			t.Fatalf("got %v", err)
		}
	})
}
