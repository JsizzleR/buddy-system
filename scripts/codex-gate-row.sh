# codex-gate-row.sh — sourced, never run: the ONE Codex row that install.sh's
# report and env-check.sh both print (Codex report B1).
#
# WHY. A plain Codex session on this machine is gated only if the operator
# hand-wired buddy's gate into Codex's hooks.json (USAGE "Opt-in wiring"). An
# absent hook is a silent allow: nothing in buddy can see a gate that was never
# called, so a Codex patch to a peer-held file went through and no report said
# so. Measured on the developing machine 2026-11-10: ~/.codex existed, no
# hooks.json, a config.toml trust entry for that missing file, and five
# non-review Codex rollouts in the repo in 30 days.
#
# WHAT IT READS. `${CODEX_HOME:-$HOME/.codex}`: no directory, no row (Codex is
# not on this machine, and a row would be noise). Its hooks.json is judged by
# `buddy diagnose --codex-hooks`, the one reader of that file (marker, matcher,
# absolute path, the fail-closed wrapper, async; D-107's continuation), so the
# two reports and diagnose cannot drift apart. diagnose runs with cwd `/`, so
# it judges no repository and reads no ledger. A gate counts as wired only when
# diagnose lists it clean: `{"event":"PreToolUse","verb":"gate","marker":"codex"}`
# and no finding (Go's encoder writes that object byte-for-byte, a finding adds
# a field). config.toml is grepped for a hooks table other than `hooks.state`
# (trust state): Codex can declare hooks there too, and this reads only
# hooks.json, so a file-less machine with such a table CANNOT ASSESS rather
# than NOT WIRED.
#
# ONFAILURE (#208). Codex reads a hook's `"onFailure": "block"` since 0.173.0
# (read in its source at rust-v0.178.0, openai/codex PR 62831 and its
# failure_policy_tests.rs; not driven here): a timeout, a failed start, a
# non-zero exit or invalid output then blocks. Without it a gate that times
# out, or whose shell never starts, lets the patch through, the one hole the
# exit-2 wrapper cannot close. diagnose does not read the key, so a gate it
# lists clean is read a second time, through scripts/gate-hook.py's decode
# and gate_hooks (the reading env-check's gate-onfailure gives Claude Code's
# key), and a gate hook without it is `wired without onFailure`: reported,
# never refused (D-121). Unread (no python3, no gate-hook.py, a decode
# refusal, or no gate hook that reading finds) is CANNOT ASSESS, never wired.
# Adding the key changes the hook's trust hash, so Codex skips it until it is
# trusted again in /hooks: the fix is the operator's, and says so.
#
# WHAT IT NEVER DOES. Write, edit, trust or wire anything (D-135's shape:
# report only; `install.sh --wire-hooks` is Claude Code's settings only). It
# says nothing about trust or what Codex loaded: an edited line is skipped
# until it is trusted again in Codex's /hooks, and only a real Codex patch
# against a peer-held scope shows enforcement.
#
# codex_gate_row <buddy binary> <gate-hook.py> [<python>] — sets cgr_state
# (wired | wired without onFailure | NOT WIRED | CANNOT ASSESS) and
# cgr_detail; returns 1, setting neither, when there is no Codex directory.
# <python> defaults to python3.
codex_gate_row() {
	cgr_bin=$1 cgr_gh=${2:-} cgr_py=${3:-python3}
	cgr_dir=${CODEX_HOME:-$HOME/.codex}
	cgr_state="" cgr_detail=""
	[ -d "$cgr_dir" ] || return 1
	# diagnose runs from / and wants an absolute file: a relative bin dir
	# (install.sh's QA-11) or CODEX_HOME would otherwise read CANNOT ASSESS.
	case $cgr_bin in ''|/*) ;; *) cgr_bin=$PWD/$cgr_bin ;; esac
	case $cgr_dir in /*) ;; *) cgr_dir=$PWD/$cgr_dir ;; esac
	cgr_file=$cgr_dir/hooks.json
	cgr_toml=$cgr_dir/config.toml
	# Paths are SHOWN on one line (invariant 9's register): a newline in
	# CODEX_HOME would otherwise print a second, forged row (Codex code pass).
	# The raw paths are used only for the filesystem.
	cgr_sfile=$(cgr_line "$cgr_file") cgr_stoml=$(cgr_line "$cgr_toml")
	# A directory that cannot be searched hides its files: absence is not
	# knowable, so it is no NOT WIRED (Codex code pass).
	if [ ! -x "$cgr_dir" ]; then
		cgr_state="CANNOT ASSESS" cgr_detail="cannot search $(cgr_line "$cgr_dir")"
		return 0
	fi
	cgr_more=""
	# config.toml is SCANNED, not parsed: any table header naming hooks, other
	# than the trust state's `[hooks.state...]`, counts, whatever its key
	# quoting (`["hooks".PreToolUse]`, Codex code pass). A dotted key or an
	# inline table outside a header is not seen; that stays open.
	if [ -e "$cgr_toml" ] && [ ! -r "$cgr_toml" ]; then
		cgr_more="cannot read $cgr_stoml, which can declare hooks too"
	elif [ -f "$cgr_toml" ] && grep -E '^[[:space:]]*\[.*hooks' "$cgr_toml" 2>/dev/null | grep -Eqv '^[[:space:]]*\[[[:space:]]*hooks[[:space:]]*\.[[:space:]]*state([].[:space:]]|$)'; then
		cgr_more="$cgr_stoml declares hooks too, and this reads only hooks.json"
	fi
	if [ ! -e "$cgr_file" ] && [ ! -L "$cgr_file" ]; then
		if [ -n "$cgr_more" ]; then
			cgr_state="CANNOT ASSESS" cgr_detail="no $cgr_sfile; $cgr_more"
		else
			cgr_state="NOT WIRED" cgr_detail="no $cgr_sfile: a Codex session here patches peer-held files unrefused (USAGE \"Opt-in wiring\")"
		fi
		return 0
	fi
	if [ ! -r "$cgr_file" ]; then
		cgr_state="CANNOT ASSESS" cgr_detail="cannot read $cgr_sfile"
		return 0
	fi
	if [ -z "$cgr_bin" ] || [ ! -x "$cgr_bin" ]; then
		cgr_state="CANNOT ASSESS" cgr_detail="no buddy to read $cgr_sfile with (buddy diagnose --codex-hooks)"
		return 0
	fi
	# Status kept apart from the output: a refusal (a symlink, over 1 MiB, not
	# JSON) is not a verdict about the gate.
	if ! cgr_out=$(cd / && "$cgr_bin" diagnose --codex-hooks "$cgr_file" 2>/dev/null); then
		cgr_state="CANNOT ASSESS" cgr_detail="buddy diagnose --codex-hooks $cgr_sfile refused it (a symlink, over 1 MiB or not a hooks layer)"
		return 0
	fi
	case $cgr_out in
	*'{"event":"PreToolUse","verb":"gate","marker":"codex"}'*)
		cgr_onfailure "$cgr_file" ;;
	*'"event":"PreToolUse","verb":"gate"'*)
		cgr_state="NOT WIRED" cgr_detail="the gate in $cgr_sfile draws findings (marker, matcher, path, fail-closed wrapper or async): buddy diagnose --codex-hooks $cgr_sfile lists them" ;;
	*)
		cgr_state="NOT WIRED" cgr_detail="$cgr_sfile runs no buddy gate on PreToolUse (USAGE \"Opt-in wiring\")" ;;
	esac
	return 0
}

# cgr_onfailure <hooks.json> — the state of a gate diagnose lists clean, by
# its gate hooks' onFailure (ONFAILURE above). The reader is passed with -c,
# never a heredoc (macOS sh writes one to a temporary file, and env-check
# promises no write), so it holds no single quote; it prints its own words,
# never a value from the file: `ok <gate hooks> <without the key>` or
# `unread <why>`. Only command hooks count, as in diagnose.
CGR_ONFAILURE_PY='import importlib.util
import sys

path, gate_hook = sys.argv[1:]
spec = importlib.util.spec_from_file_location("gate_hook", gate_hook)
gh = importlib.util.module_from_spec(spec)
spec.loader.exec_module(gh)
try:
    with open(path, encoding="utf-8") as f:
        s = gh.decode(f.read())
except gh.NotChecked as e:
    print("unread it " + e.said)
    sys.exit(0)
except (OSError, ValueError, RecursionError) as e:
    print("unread it is not JSON this check can read (%s)" % type(e).__name__)
    sys.exit(0)
found = [h for _, h in gh.gate_hooks(s) if h.get("type") == "command"] if isinstance(s, dict) else []
print("ok %d %d" % (len(found), sum(1 for h in found if h.get("onFailure") != "block")))
'
cgr_onfailure() {
	cgr_wired="the gate in $cgr_sfile is wired fail-closed, but whether its hooks carry \"onFailure\": \"block\" is unknown"
	if [ -z "$cgr_gh" ] || [ ! -r "$cgr_gh" ]; then
		cgr_state="CANNOT ASSESS" cgr_detail="$cgr_wired: no scripts/gate-hook.py to read it with"
		return 0
	fi
	if ! command -v "$cgr_py" >/dev/null 2>&1; then
		cgr_state="CANNOT ASSESS" cgr_detail="$cgr_wired: no $(cgr_line "$cgr_py") to read it with"
		return 0
	fi
	cgr_of=$("$cgr_py" -I -B -c "$CGR_ONFAILURE_PY" "$1" "$cgr_gh" 2>/dev/null || true)
	case $cgr_of in
	"ok 0 "*)
		cgr_state="CANNOT ASSESS" cgr_detail="$cgr_wired: scripts/gate-hook.py's reading finds no gate hook in it" ;;
	"ok "*" 0")
		cgr_of=${cgr_of#ok }
		cgr_state="wired" cgr_detail="gate wired fail-closed in $cgr_sfile, each of its ${cgr_of% *} gate hook(s) with \"onFailure\": \"block\" (the file only: trust is Codex's /hooks', enforcement a real patch's)" ;;
	"ok "*)
		cgr_of=${cgr_of#ok }
		cgr_state="wired without onFailure" cgr_detail="${cgr_of#* } of ${cgr_of% *} PreToolUse gate hook(s) in $cgr_sfile lack \"onFailure\": \"block\": on Codex 0.173.0 or later a gate that times out or whose shell cannot start lets the patch through (read in Codex's source, not measured here)" ;;
	unread\ *)
		cgr_state="CANNOT ASSESS" cgr_detail="$cgr_wired: $(cgr_line "${cgr_of#unread }")" ;;
	*)
		cgr_state="CANNOT ASSESS" cgr_detail="$cgr_wired: $(cgr_line "$cgr_py") could not run scripts/gate-hook.py's decode on it" ;;
	esac
}

# cgr_line <s> — s on one line: every byte that is not printable ASCII, a
# newline included, shown as `?`.
cgr_line() {
	printf '%s' "$1" | LC_ALL=C awk 'BEGIN { ORS = "" } { if (NR > 1) print "?"; gsub(/[^ -~]/, "?"); print }'
}
