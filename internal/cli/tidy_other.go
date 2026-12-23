//go:build !darwin

package cli

import "errors"

// Tidy is macOS only: whether a process still holds a file, and when a folder
// was made, are read from interfaces nobody has measured elsewhere, and a check
// that cannot be made is a reason to keep. The verb refuses before any of these
// is asked; the hooks' halves find no config.json, because init refuses too.
var errTidyDarwin = errors.New("not read on this platform")

func readTidyClock() (string, int64, bool)              { return "", 0, false }
func readTidyProcs() ([]tidyProcRow, bool)              { return nil, false }
func readTidyProcText(int) (tidyProcText, bool)         { return tidyProcText{}, false }
func readOpenFiles(int, int) (tidyOpenFiles, error)     { return tidyOpenFiles{}, errTidyDarwin }
func readDiskFree(string) (free, total uint64, _ error) { return 0, 0, errTidyDarwin }
func tidyRenameExcl(string, string) error               { return errTidyDarwin }
func tidyStat(string) (tidyInode, error)                { return tidyInode{}, errTidyDarwin }
