//go:build darwin

package cli

import (
	"bytes"
	"errors"

	"golang.org/x/sys/unix"
)

// procInfo answers from two sysctls, no fork: kern.proc.pid for the parent
// and the start time, kern.procargs2 for the name. Both are what `ps` reads.
//
// The names come from procargs2, KinfoProc.Proc.P_comm only when it gives none:
// P_comm is the basename of the file the kernel exec'd, never what the process
// calls itself, and the claude launcher is a symlink — measured 2026-09-20:
// P_comm `2.1.278`, exec path `/Users/.../.local/bin/claude`, argv[0]
// `claude`. Both are returned, the exec path first, because a name the exec
// path cannot give (a hard link, a renamed copy) argv[0] usually can; and
// harnessMatch judges argv[0] first, since a background lane's exec path can
// be an interactive session's (D-282).
//
// A pid that does not exist draws EIO from kern.proc.pid and EINVAL from
// procargs2 (measured); either is "not ok". The start time is the process's
// own, in microseconds — compared for equality only, never as a clock.
//
// procGone is the set of errors that mean "no such process" and nothing
// else; any other error from the kernel is "cannot say", which procAlive
// must read as ALIVE (its failure direction), not as dead (Codex code
// pass: an indeterminate lookup pruning a live registration is the
// defect). EIO is what this kernel returns for an absent pid — measured,
// not ESRCH — so it is in the set by measurement.
func procGone(err error) bool {
	return errors.Is(err, unix.ESRCH) || errors.Is(err, unix.EIO) || errors.Is(err, unix.ENOENT)
}

func procInfo(pid int) (ppid int, names []string, born int64, ok bool) {
	kp, err := unix.SysctlKinfoProc("kern.proc.pid", pid)
	if err != nil {
		lastProcErr = err
		return 0, nil, 0, false
	}
	born = kp.Proc.P_starttime.Sec*1_000_000 + int64(kp.Proc.P_starttime.Usec)
	ppid = int(kp.Eproc.Ppid)
	if raw, err := unix.SysctlRaw("kern.procargs2", pid); err == nil && len(raw) > 4 {
		names = execNames(raw[4:])
	}
	if len(names) == 0 {
		// procargs2 is refused for a process this user may not inspect;
		// kern.proc.pid still answers. P_comm is a last resort. For the
		// launcher it was the version string, so the walk went on past such
		// a process; since the app-bundle layout it is `claude` (measured
		// 2026-12-22, ten of ten) and matches exactly. A background lane read
		// this way anchors at its own pid but not as a retitle, so its row
		// could name a pane (D-282, recorded open; no trigger is known: a
		// hook and its lane run as one user).
		comm := kp.Proc.P_comm[:]
		if i := bytes.IndexByte(comm, 0); i >= 0 {
			comm = comm[:i]
		}
		names = []string{string(comm)}
	}
	return ppid, names, born, true
}

// execNames parses the procargs2 block after its 4-byte argc: the exec path,
// NUL-terminated and NUL-padded, then argv[0]. Both are returned, because a
// harness started by its versioned path has a version string for one and
// `claude` for the other.
func execNames(rest []byte) []string {
	i := bytes.IndexByte(rest, 0)
	if i < 0 {
		return nil
	}
	var out []string
	if exe := string(rest[:i]); exe != "" {
		out = append(out, exe)
	}
	rest = rest[i:]
	for len(rest) > 0 && rest[0] == 0 {
		rest = rest[1:]
	}
	if j := bytes.IndexByte(rest, 0); j > 0 {
		out = append(out, string(rest[:j]))
	}
	return out
}

// readProcTable reads every process in one sysctl, kern.proc.all — what `ps
// -ax` reads. P_comm is right here where the anchor walk could not use it:
// a shell is exec'd by its own name, and the basename is all JOBS compares.
func readProcTable() ([]procEntry, bool) {
	kps, err := unix.SysctlKinfoProcSlice("kern.proc.all")
	if err != nil {
		return nil, false
	}
	out := make([]procEntry, 0, len(kps))
	for _, kp := range kps {
		comm := kp.Proc.P_comm[:]
		if i := bytes.IndexByte(comm, 0); i >= 0 {
			comm = comm[:i]
		}
		out = append(out, procEntry{
			PID:  int(kp.Proc.P_pid),
			PPID: int(kp.Eproc.Ppid),
			Comm: string(comm),
			Born: kp.Proc.P_starttime.Sec*1_000_000 + int64(kp.Proc.P_starttime.Usec),
		})
	}
	return out, true
}

// sZomb is <sys/proc.h>'s SZOMB, the p_stat of a process that has exited and
// that its parent has not reaped. x/sys has no name for it.
const sZomb = 5

// readJobProcess is what a declared job's reading needs (job.go): the pid's
// state and start time, from the same sysctl as procInfo. It is apart from
// procInfo because a zombie still answers kern.proc.pid, with its start time,
// so procInfo calls it alive: right for bye's fence, wrong for a job that a
// parent has not reaped yet. Measured: a killed child not yet waited for
// answers here with this p_stat.
func readJobProcess(pid int) jobProcess {
	kp, err := unix.SysctlKinfoProc("kern.proc.pid", pid)
	if err != nil {
		if procGone(err) {
			return jobProcess{State: procAbsent}
		}
		return jobProcess{State: procUnknown}
	}
	state := procRunning
	if kp.Proc.P_stat == sZomb {
		state = procZombie
	}
	return jobProcess{State: state, Born: kp.Proc.P_starttime.Sec*1_000_000 + int64(kp.Proc.P_starttime.Usec)}
}

// readBootID is this boot's id: kern.bootsessionuuid, a string the kernel mints
// each boot. Not kern.boottime, which XNU moves when the clock is stepped
// (source reading), and an id that shifted within a boot would call a live job
// GONE.
func readBootID() (string, bool) {
	id, err := unix.Sysctl("kern.bootsessionuuid")
	if err != nil || id == "" {
		return "", false
	}
	return id, true
}
