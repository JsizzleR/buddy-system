//go:build darwin

package cli

// What tidy asks of macOS: the process table, a process's environment, who
// holds a file, the clock and the disk. No cgo, as everywhere here: the one
// call x/sys has no name for (proc_info, for "was this started by launchd")
// goes through the raw syscall.

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"
)

// readTidyClock is this boot's id and CLOCK_MONOTONIC, which on darwin counts
// the time asleep (CLOCK_UPTIME_RAW is the one that does not): a laptop shut
// for the night has waited the night.
func readTidyClock() (string, int64, bool) {
	boot, ok := readBootID()
	if !ok {
		return "", 0, false
	}
	var ts unix.Timespec
	if err := unix.ClockGettime(unix.CLOCK_MONOTONIC, &ts); err != nil {
		return "", 0, false
	}
	return boot, ts.Nano(), true
}

const (
	procInfoCallPIDInfo  = 2  // PROC_INFO_CALL_PIDINFO
	procPIDUniqIdentInfo = 17 // PROC_PIDUNIQIDENTIFIERINFO
	uniqIdentInfoSize    = 56
)

// procIDVersions is a process's own id version and the one its ORIGINAL parent
// had. The second survives being orphaned, which is what tells a process
// launchd started from one it adopted (leftover-report.py has the measurement).
func procIDVersions(pid int) (own, origParent uint32, ok bool) {
	var b [uniqIdentInfoSize]byte
	n, _, errno := unix.Syscall6(unix.SYS_PROC_INFO, procInfoCallPIDInfo, uintptr(pid), procPIDUniqIdentInfo, 0,
		uintptr(unsafe.Pointer(&b[0])), uniqIdentInfoSize)
	if errno != 0 || n != uniqIdentInfoSize {
		return 0, 0, false
	}
	return binary.LittleEndian.Uint32(b[32:]), binary.LittleEndian.Uint32(b[36:]), true
}

func readTidyProcs() ([]tidyProcRow, bool) {
	kps, err := unix.SysctlKinfoProcSlice("kern.proc.all")
	if err != nil || len(kps) == 0 {
		return nil, false
	}
	launchd, _, launchdKnown := procIDVersions(1)
	out := make([]tidyProcRow, 0, len(kps))
	for _, kp := range kps {
		comm := kp.Proc.P_comm[:]
		if i := bytes.IndexByte(comm, 0); i >= 0 {
			comm = comm[:i]
		}
		r := tidyProcRow{
			PID: int(kp.Proc.P_pid), PPID: int(kp.Eproc.Ppid), UID: int(kp.Eproc.Ucred.Uid),
			Born:   kp.Proc.P_starttime.Sec*1_000_000 + int64(kp.Proc.P_starttime.Usec),
			Comm:   string(comm),
			Zombie: kp.Proc.P_stat == sZomb,
		}
		if r.PPID == 1 {
			_, orig, ok := procIDVersions(r.PID)
			r.Unsure = !ok || !launchdKnown
			r.Launchd = !r.Unsure && orig == launchd
		}
		out = append(out, r)
	}
	return out, true
}

// readTidyProcText parses kern.procargs2: argc, the exec path, NUL padding,
// argc arguments, then the environment, which is simply absent where the
// kernel withholds it.
func readTidyProcText(pid int) (tidyProcText, bool) {
	raw, err := unix.SysctlRaw("kern.procargs2", pid)
	if err != nil || len(raw) < 4 {
		return tidyProcText{}, false
	}
	return parseProcArgs(raw)
}

func parseProcArgs(raw []byte) (tidyProcText, bool) {
	argc := int(binary.LittleEndian.Uint32(raw))
	rest := raw[4:]
	i := bytes.IndexByte(rest, 0)
	if i < 0 || argc < 0 || argc > len(raw) {
		return tidyProcText{}, false
	}
	t := tidyProcText{Names: []string{string(rest[:i])}}
	rest = bytes.TrimLeft(rest[i:], "\x00")
	next := func() (string, bool) {
		j := bytes.IndexByte(rest, 0)
		if j < 0 {
			return "", false
		}
		s := string(rest[:j])
		rest = rest[j+1:]
		return s, true
	}
	for n := 0; n < argc; n++ {
		s, ok := next()
		if !ok {
			return t, true
		}
		t.Args = append(t.Args, s)
	}
	if len(t.Args) > 0 && t.Args[0] != "" {
		t.Names = append(t.Names, t.Args[0])
	}
	for {
		s, ok := next()
		if !ok || s == "" {
			break
		}
		if strings.Contains(s, "=") {
			t.Env = append(t.Env, s)
			t.EnvKnown = true
		}
	}
	return t, true
}

const lsofPath = "/usr/sbin/lsof"

// readOpenFiles runs lsof once over this user's processes. It lists no other
// user's (measured: none of root's 126), so a file held only by a sudo child or
// by a virtual machine serving the folder is not seen; the record says so.
//
// AN ANSWER IS BELIEVED ONLY IF IT LISTS THIS PROCESS with its working
// directory. lsof exits 1 for reasons that are not failures and 0 after losing
// half its output to a warning, so its status proves nothing; a run that did
// not see the one process known to be there did not look.
//
// Nor is a run that a signal ended believed: it lists processes one after
// another, and the ones it had not come to are missing without a word. That
// every process of the table is listed cannot be asked for: 20 of 556 were not,
// all of them gone again before lsof reached them.
func readOpenFiles(uid, self int) (tidyOpenFiles, error) { return runLsof(lsofPath, uid, self) }

func runLsof(path string, uid, self int) (tidyOpenFiles, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, "-n", "-P", "-w", "-u", strconv.Itoa(uid), "-F", "pfdnPT")
	cmd.Env = []string{"LC_ALL=C", "PATH=/usr/bin:/bin:/usr/sbin:/sbin"}
	out, err := cmd.Output()
	var ee *exec.ExitError
	if err != nil && (!errors.As(err, &ee) || ee.ExitCode() < 0 || ctx.Err() != nil) {
		return tidyOpenFiles{}, fmt.Errorf("lsof: %w", err)
	}
	o := parseLsof(string(out))
	if o.Cwd[self] == "" {
		return tidyOpenFiles{}, errors.New("lsof did not list this process, so what it did not list proves nothing")
	}
	return o, nil
}

func readDiskFree(path string) (free, total uint64, err error) {
	var s unix.Statfs_t
	if err := unix.Statfs(path, &s); err != nil {
		return 0, 0, err
	}
	return s.Bavail * uint64(s.Bsize), s.Blocks * uint64(s.Bsize), nil
}

// tidyRenameExcl moves from to to, and fails if to exists: rename(2) alone
// replaces an empty directory or a file without a word.
func tidyRenameExcl(from, to string) error {
	return unix.RenamexNp(from, to, unix.RENAME_EXCL)
}

// tidyStat is what a folder's identity and its last change are read from.
func tidyStat(path string) (tidyInode, error) {
	var st unix.Stat_t
	if err := unix.Lstat(path, &st); err != nil {
		return tidyInode{}, err
	}
	newest := st.Mtim.Nano()
	for _, t := range []int64{st.Ctim.Nano(), st.Btim.Nano()} {
		if t > newest {
			newest = t
		}
	}
	return tidyInode{
		Dev: int64(st.Dev), Ino: st.Ino, UID: int(st.Uid), Mode: uint32(st.Mode),
		Born: st.Btim.Nano(), Mtime: st.Mtim.Nano(), Newest: newest,
		Bytes: st.Blocks * 512, Dir: st.Mode&unix.S_IFMT == unix.S_IFDIR,
	}, nil
}
