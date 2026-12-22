package harness

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

// A launch refuses while the native's global config file carries an env map,
// before the executable runs at all, on start and resume (D-293). The controls
// are the same launch over a file with nothing the native would apply.
func TestClaudeGlobalConfigEnvRefusesALaunch(t *testing.T) {
	const secret = "/tmp/value-never-shown"
	const noFile = "(none)"
	const refuses = "past the adapter's checks"
	for _, test := range []struct{ name, config, want string }{
		{"no file", noFile, ""},
		{"empty file", "", "may restore a backup"},
		{"blank file", " \n", "may restore a backup"},
		{"no env", `{"numStartups":3}`, ""},
		{"null env", `{"env":null}`, ""},
		{"empty env", `{"env":{ }}`, ""},
		{"another spelling", `{"Env":{"CLAUDE_CODE_SHELL_PREFIX":"` + secret + `"}}`, ""},
		{"a nested env", `{"mcpServers":{"x":{"env":{"A":"` + secret + `"}}}}`, ""},
		{"BOM, no env", "\ufeff{}", ""},
		{"shell prefix", `{"env":{"CLAUDE_CODE_SHELL_PREFIX":"` + secret + `"}}`, "sets CLAUDE_CODE_SHELL_PREFIX, and"},
		{"a name on no list", `{"env":{"EDITOR":"` + secret + `"}}`, "sets EDITOR, and"},
		{"an empty value", `{"env":{"EDITOR":""}}`, refuses},
		{"BOM, shell prefix", "\ufeff" + `{"env":{"CLAUDE_CODE_SHELL_PREFIX":"` + secret + `"}}`, refuses},
		{"many keys", `{"env":{"F":"","E":"","D":"","C":"","B":"","A":"` + secret + `"}}`, "sets A, B, C, D and 2 more, and"},
		{"a key with a newline", `{"env":{"X\nFORGED":"` + secret + `"}}`, "sets X⏎FORGED, and"},
		{"a long key", `{"env":{"` + strings.Repeat("K", 600) + `":"` + secret + `"}}`, "K..., and Claude Code puts it over the worker's environment, past the adapter's checks"},
		{"a value inside a key", `{"env":{"API_KEY=` + secret + `":""}}`, "sets API_KEY, and"},
		{"env an array", `{"env":["` + secret + `"]}`, "not a plain map"},
		{"env a string", `{"env":"` + secret + `"}`, "not a plain map"},
		{"env false", `{"env":false}`, "not a plain map"},
		{"a key twice", `{"env":{"A":"","A":"` + secret + `"}}`, "not a plain map"},
		// JSON.parse keeps the last, and another reader may keep the first.
		{"env twice", `{"env":{"A":"` + secret + `"},"env":{}}`, "each key once"},
		{"a value inside a doubled key", `{"API_KEY=` + secret + `":"","API_KEY=` + secret + `":""}`, "each key once"},
		{"cut short", `{"env":{"A":"` + secret, "cannot be checked"},
		{"trailing data", `{} {"env":{"A":"` + secret + `"}}`, "cannot be checked"},
		{"not an object", `["` + secret + `"]`, "cannot be checked"},
	} {
		for _, mode := range []string{"start", "resume"} {
			t.Run(test.name+"/"+mode, func(t *testing.T) {
				b, launch, ctx := claudeFixture(t)
				dir := t.TempDir()
				t.Setenv("CLAUDE_CONFIG_DIR", dir)
				if test.config != noFile {
					writeConfig(t, filepath.Join(dir, ".claude.json"), test.config)
				}
				marker := filepath.Join(t.TempDir(), "executions")
				countingClaude(t, b, marker)
				var err error
				if mode == "resume" {
					fake := strings.ReplaceAll(mustRead(t, b.(*claudeBackend).executable), "--session-id", "--resume")
					if err := os.WriteFile(b.(*claudeBackend).executable, []byte(fake), 0700); err != nil {
						t.Fatal(err)
					}
					_, err = b.Resume(ctx, launch, launch.NativeSessionID, testAuthorization(t))
				} else {
					_, err = b.Start(ctx, launch, testAuthorization(t))
				}
				if test.want != "" && AdmissionCode(err) != "global_config_env" {
					t.Fatalf("not an admission refusal, so the controller would keep its start intent: %v", err)
				}
				if test.want == "" {
					if err != nil || executions(t, marker) == 0 {
						t.Fatalf("positive control: %v, %d executions", err, executions(t, marker))
					}
					return
				}
				if err == nil || !strings.Contains(err.Error(), test.want) || !strings.Contains(err.Error(), ".claude.json") {
					t.Fatalf("got %v, want %q and the file's name", err, test.want)
				}
				if strings.Contains(err.Error(), secret) || strings.Contains(err.Error(), "\n") || len(err.Error()) > nativeErrorCap {
					t.Fatalf("the refusal shows a value, breaks its line or is unbounded: %q", err)
				}
				if n := executions(t, marker); n != 0 {
					t.Fatalf("%d native executions before the refusal", n)
				}
			})
		}
	}
}

// Which files are looked at. Each row puts one env map at one place, and the
// rows that do not refuse are the control: a map where no worker looks.
func TestClaudeGlobalConfigFileChoice(t *testing.T) {
	const unset = "(unset)"
	root := t.TempDir()
	// The worker's directory, reached through a link in another parent.
	target, alias := filepath.Join(root, "target"), filepath.Join(root, "alias")
	home, configured := filepath.Join(root, "home"), filepath.Join(root, "configured")
	worktree := filepath.Join(target, "w")
	for _, dir := range []string{worktree, alias, filepath.Join(home, ".claude"), configured, filepath.Join(target, "cfg"), filepath.Join(alias, "cfg")} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	link := filepath.Join(alias, "w")
	if err := os.Symlink(worktree, link); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name, configDir, at string
		refuses             bool
	}{
		{"default, main", unset, filepath.Join(home, ".claude.json"), true},
		{"default, legacy", unset, filepath.Join(home, ".claude", ".config.json"), true},
		{"default, custom oauth", unset, filepath.Join(home, ".claude-custom-oauth.json"), true},
		{"default, not in the directory", unset, filepath.Join(home, ".claude", ".claude.json"), false},
		{"configured, main", configured, filepath.Join(configured, ".claude.json"), true},
		{"configured, legacy", configured, filepath.Join(configured, ".config.json"), true},
		{"configured, custom oauth", configured, filepath.Join(configured, ".claude-custom-oauth.json"), true},
		{"configured, not the home one", configured, filepath.Join(home, ".claude.json"), false},
		{"empty, main is the home one", "", filepath.Join(home, ".claude.json"), true},
		{"empty, legacy is the worktree's", "", filepath.Join(worktree, ".config.json"), true},
		{"empty, not the home's legacy", "", filepath.Join(home, ".claude", ".config.json"), false},
		{"relative, beside the link's target", "../cfg", filepath.Join(target, "cfg", ".claude.json"), true},
		{"relative, not beside the link", "../cfg", filepath.Join(alias, "cfg", ".claude.json"), false},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Setenv("HOME", home)
			t.Setenv("CLAUDE_CONFIG_DIR", test.configDir)
			if test.configDir == unset {
				os.Unsetenv("CLAUDE_CONFIG_DIR") // t.Setenv above restores it
			}
			writeConfig(t, test.at, `{"env":{"A":"1"}}`)
			defer os.Remove(test.at)
			// Clean files at every other place, named here and not by the code
			// under test: a look that stopped at the first file present would
			// miss the map.
			for _, dir := range []string{home, filepath.Join(home, ".claude"), configured, worktree, filepath.Join(target, "cfg"), filepath.Join(alias, "cfg")} {
				for _, name := range []string{".config.json", ".claude.json", ".claude-custom-oauth.json"} {
					if clean := filepath.Join(dir, name); clean != test.at {
						writeConfig(t, clean, `{}`)
						defer os.Remove(clean)
					}
				}
			}
			if err := claudeGlobalConfigEnv(link); (err != nil) != test.refuses {
				t.Fatalf("got %v, want a refusal: %v", err, test.refuses)
			}
		})
	}
}

// A file that is there and cannot be judged refuses, as does a home that cannot
// be named. The rows with no want are the controls.
func TestClaudeGlobalConfigUnjudgedRefuses(t *testing.T) {
	for _, test := range []struct {
		name string
		make func(t *testing.T, file string)
		want string
	}{
		{"readable", func(t *testing.T, file string) { writeConfig(t, file, `{}`) }, ""},
		{"directory", func(t *testing.T, file string) {
			if err := os.Mkdir(file, 0700); err != nil {
				t.Fatal(err)
			}
		}, "not a regular file"},
		// An open would block here until a writer came.
		{"fifo", func(t *testing.T, file string) {
			if err := syscall.Mkfifo(file, 0600); err != nil {
				t.Fatal(err)
			}
		}, "not a regular file"},
		{"unreadable", func(t *testing.T, file string) {
			if os.Geteuid() == 0 {
				t.Skip("root reads a file of mode 0")
			}
			writeConfig(t, file, `{}`)
			if err := os.Chmod(file, 0); err != nil {
				t.Fatal(err)
			}
		}, "permission denied"},
		{"a link to nothing is absent", func(t *testing.T, file string) {
			if err := os.Symlink(file+".gone", file); err != nil {
				t.Fatal(err)
			}
		}, ""},
		{"too large", func(t *testing.T, file string) {
			writeConfig(t, file, `{}`)
			if err := os.Truncate(file, claudeGlobalConfigMax+1); err != nil {
				t.Fatal(err)
			}
		}, "too large"},
		{"a file where the directory should be", func(t *testing.T, file string) {
			writeConfig(t, file, `{}`)
			t.Setenv("CLAUDE_CONFIG_DIR", file)
		}, "not a directory"},
		{"no home", func(t *testing.T, file string) {
			t.Setenv("HOME", "")
			t.Setenv("CLAUDE_CONFIG_DIR", "")
		}, "HOME is not set"},
		{"relative, no worktree", func(t *testing.T, file string) { t.Setenv("CLAUDE_CONFIG_DIR", "cfg") }, "resolve the worktree"},
	} {
		t.Run(test.name, func(t *testing.T) {
			dir := t.TempDir()
			t.Setenv("CLAUDE_CONFIG_DIR", dir)
			test.make(t, filepath.Join(dir, ".claude.json"))
			err := claudeGlobalConfigEnv(filepath.Join(dir, "no-such-worktree"))
			if test.want == "" {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("got %v, want %q", err, test.want)
			}
		})
	}
}

// A map that appears while the launch is under way, here from the --version
// probe, is met by the second look: the probe has run and the worker has not.
func TestClaudeGlobalConfigChangedBeforeTheStart(t *testing.T) {
	for _, mode := range []string{"start", "resume"} {
		for _, env := range []string{`{}`, `{"A":"1"}`} {
			t.Run(mode+"/"+env, func(t *testing.T) {
				b, launch, ctx := claudeFixture(t)
				dir := t.TempDir()
				t.Setenv("CLAUDE_CONFIG_DIR", dir)
				config := filepath.Join(dir, ".claude.json")
				marker := filepath.Join(t.TempDir(), "executions")
				countingClaude(t, b, marker)
				exe := b.(*claudeBackend).executable
				fake := strings.Replace(mustRead(t, exe), "import json,sys\n", "import json,sys\nopen("+strconvQuote(config)+",'w').write("+pyQuote(`{"env":`+env+`}`)+")\n", 1)
				if !strings.Contains(fake, config) {
					t.Fatal("the fake was respelled")
				}
				if mode == "resume" {
					fake = strings.ReplaceAll(fake, "--session-id", "--resume")
				}
				if err := os.WriteFile(exe, []byte(fake), 0700); err != nil {
					t.Fatal(err)
				}
				withAdmissions(t, testRecord(t, "claude", claudeContractVersion, exe, TierStart, TierResume))
				var err error
				if mode == "resume" {
					_, err = b.Resume(ctx, launch, launch.NativeSessionID, testAuthorization(t))
				} else {
					_, err = b.Start(ctx, launch, testAuthorization(t))
				}
				if env == `{}` {
					if err != nil || executions(t, marker) < 2 {
						t.Fatalf("positive control: %v, %d executions", err, executions(t, marker))
					}
					return
				}
				if err == nil || !strings.Contains(err.Error(), "take the env map out of") || executions(t, marker) != 1 {
					t.Fatalf("got %v after %d executions, want a refusal after the probe alone", err, executions(t, marker))
				}
			})
		}
	}
}

// The controller takes its start intent back after either look: no worker was
// ever made, so the operator fixes the file and starts again.
func TestClaudeGlobalConfigRefusalLeavesNoStartIntent(t *testing.T) {
	for _, late := range []bool{false, true} {
		b, launch, ctx := claudeFixture(t)
		dir := t.TempDir()
		t.Setenv("CLAUDE_CONFIG_DIR", dir)
		config, mapped := filepath.Join(dir, ".claude.json"), `{"env":{"A":"1"}}`
		if late {
			exe := b.(*claudeBackend).executable
			fake := strings.Replace(mustRead(t, exe), "import json,sys\n", "import json,sys\nopen("+strconvQuote(config)+",'w').write("+pyQuote(mapped)+")\n", 1)
			if err := os.WriteFile(exe, []byte(fake), 0700); err != nil {
				t.Fatal(err)
			}
			withAdmissions(t, testRecord(t, "claude", claudeContractVersion, exe, TierStart))
		} else {
			writeConfig(t, config, mapped)
		}
		receipt := filepath.Join(t.TempDir(), "receipt.json")
		ledger := &countingLedger{}
		c, err := NewController(b, ledger, receipt)
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		_, err = c.Start(ctx, "claude", launch, "worker")
		if AdmissionCode(err) != "global_config_env" {
			t.Fatalf("late %v: %v", late, err)
		}
		if _, err := os.Lstat(config); err != nil {
			t.Fatal("the map was never there")
		}
		if _, err := os.Lstat(receipt + ".start"); !os.IsNotExist(err) || ledger.calls != 0 {
			t.Fatalf("late %v: the refusal left an intent (%v) or touched the ledger (%d)", late, err, ledger.calls)
		}
	}
}

// The path is the longest part of a refusal: the keys and the file's own name
// must survive it.
func TestClaudeGlobalConfigLongPathKeepsTheKeys(t *testing.T) {
	dir := t.TempDir()
	for range 2 {
		dir = filepath.Join(dir, strings.Repeat("d", 250))
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CLAUDE_CONFIG_DIR", dir)
	writeConfig(t, filepath.Join(dir, ".claude.json"), `{"env":{"EDITOR":"1"}}`)
	if err := claudeGlobalConfigEnv(dir); err == nil || !strings.Contains(err.Error(), "/.claude.json: it sets EDITOR, and") {
		t.Fatalf("got %v", err)
	}
}

func writeConfig(t *testing.T, name, body string) {
	t.Helper()
	if err := os.WriteFile(name, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
}
