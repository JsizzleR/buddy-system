package harness

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/JsizzleR/buddy-system/internal/fence"
)

// The global config file's env map (D-293).
//
// Claude Code keeps a file of its own, ~/.claude.json, and copies a legacy
// top-level `env` map in it over its process environment. Read in 2.1.312's
// source, not run; no documentation page read mentions it. --setting-sources "" does not leave it
// out and get_settings does not show it, so nothing else here could see it. It
// lands over what the adapter inherited AND over claudeWorkerEnv: it can put
// back the CLAUDE_CODE_SHELL_PREFIX launch refuses (a wrapper that loses the
// gate's denial), and turn telemetry on.
//
// So any key refuses. Refusing only the names launch already refuses was the
// alternative: BASH_ENV, PATH, NODE_OPTIONS and a proxy reach the gate hook's
// shell too, the list would never be complete, and the settings contract
// already refuses `env` whole.

// Real files run to a few megabytes. The ceiling only stops an unbounded read.
const claudeGlobalConfigMax = 64 << 20

// claudeGlobalConfigFiles names every file the worker may read as its global
// config. The native picks ONE: .config.json in the config directory where that
// is a non-empty file (or an empty one it can write, with no other), else .claude.json in CLAUDE_CONFIG_DIR or, without one,
// in the home directory; CLAUDE_CODE_CUSTOM_OAUTH_URL turns that name into
// .claude-custom-oauth.json. The rule was read in one build, so every candidate
// is checked and none is picked here.
//
// An EMPTY CLAUDE_CONFIG_DIR is two answers in the native: the working
// directory for .config.json (`??`), the home directory for the rest (`||`).
func claudeGlobalConfigFiles(worktree string) ([]string, error) {
	dir, set := os.LookupEnv("CLAUDE_CONFIG_DIR")
	legacy, main := dir, dir
	if dir == "" {
		home := os.Getenv("HOME")
		if home == "" {
			return nil, errors.New("HOME is not set, so Claude Code's global config file cannot be named")
		}
		main = home
		if !set {
			legacy = filepath.Join(home, ".claude")
		}
	}
	files := []string{filepath.Join(legacy, ".config.json"), filepath.Join(main, ".claude.json"), filepath.Join(main, ".claude-custom-oauth.json")}
	for i, name := range files {
		if filepath.IsAbs(name) {
			continue
		}
		// The worker resolves it from its working directory, which the kernel
		// holds physically: "../cfg" from a symlinked worktree is beside the
		// link's target, not beside the link.
		physical, err := filepath.EvalSymlinks(worktree)
		if err != nil {
			return nil, fmt.Errorf("resolve the worktree for a relative config directory: %w", err)
		}
		files[i] = filepath.Join(physical, name)
	}
	return files, nil
}

// claudeGlobalConfigEnv refuses a launch while a file the worker may read as
// its global config carries an env map. It only reads. launch looks twice:
// before the executable runs at all, and again right before the worker starts,
// since hashing the executable and its --version probe can take seconds. An
// edit after that, until the native has read the file, is not guarded
// (cooperative, D-005); a later one changes nothing in a running worker of
// 2.1.312, which keeps the map it started with.
//
// The refusal names the file and the keys, never a value, and is fenced and
// bounded here, since a key or a path may hold a newline. It is an admission
// error, because no worker exists yet: the controller then takes back its
// `.start` intent, and the operator can fix the file and start again.
func claudeGlobalConfigEnv(worktree string) error {
	files, err := claudeGlobalConfigFiles(worktree)
	for i := 0; err == nil && i < len(files); i++ {
		err = claudeConfigFileEnv(files[i])
	}
	if err != nil {
		return refuse("global_config_env", "%s", fence.Line(err.Error(), nativeErrorCap))
	}
	return nil
}

func claudeConfigFileEnv(path string) error {
	name := path
	if len(name) > 256 { // so a long path cannot push the keys out of the cap; its end names the file
		name = "..." + strings.ToValidUTF8(name[len(name)-256:], "")
	}
	// Before the open, which would block on a FIFO.
	fi, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("Claude Code's global config cannot be checked for an env map: %w", err)
	}
	if !fi.Mode().IsRegular() {
		return fmt.Errorf("Claude Code's global config %s is not a regular file", name)
	}
	f, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("Claude Code's global config cannot be checked for an env map: %w", err)
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, claudeGlobalConfigMax+1))
	if err != nil {
		return fmt.Errorf("Claude Code's global config cannot be checked for an env map: %w", err)
	}
	if len(data) > claudeGlobalConfigMax {
		return fmt.Errorf("Claude Code's global config %s is too large to check for an env map", name)
	}
	data = bytes.TrimPrefix(data, []byte("\ufeff")) // the native strips one
	if len(bytes.TrimSpace(data)) == 0 {
		// Not "no map": 2.1.354's strings say it starts from defaults only when
		// no backup holds anything, so it may fill an empty file from one.
		return fmt.Errorf("Claude Code's global config %s is empty, and Claude Code may restore a backup over it: remove it", name)
	}
	// Strict, because the native's reader keeps the LAST of two "env" keys and
	// may take what this one cannot: a file it reads and this does not could
	// hide the map.
	config, err := strictJSONObject(data)
	if err != nil {
		// Not err's own text: it quotes a doubled key, which may hold a value.
		return fmt.Errorf("Claude Code's global config %s cannot be checked for an env map: it is not one JSON object with each key once", name)
	}
	raw := bytes.TrimSpace(config["env"])
	if len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	env, err := strictJSONObject(raw)
	if err != nil {
		return fmt.Errorf("the env in Claude Code's global config %s is not a plain map", name)
	}
	if len(env) == 0 {
		return nil
	}
	// Shortened, not fenced: the caller fences the whole, and a second pass
	// would escape the marks of the first.
	keys := make([]string, 0, len(env))
	for key := range env {
		// {"API_KEY=secret": ""} is a value written in the wrong place.
		key, _, _ = strings.Cut(key, "=")
		if len(key) > 64 {
			key = strings.ToValidUTF8(key[:64], "") + "..."
		}
		keys = append(keys, key)
	}
	slices.Sort(keys)
	more := ""
	if len(keys) > 4 {
		keys, more = keys[:4], fmt.Sprintf(" and %d more", len(keys)-4)
	}
	// The remedy first: the cap may cut the end.
	return fmt.Errorf("take the env map out of %s: it sets %s%s, and Claude Code puts it over the worker's environment, past the adapter's checks", name, strings.Join(keys, ", "), more)
}
