//go:build darwin

package cli

import (
	"slices"
	"testing"
)

// harnessMatch reads the LAST name as argv[0] (D-282), so the order execNames
// returns is part of the rule: the exec path first, argv[0] after it, one
// string whatever spaces it holds, and nothing of argv[1..] (a --bg lane's
// argv[1] is `--bg-spare`). The bytes are procargs2's layout after argc: the
// path, NUL padding, then the NUL-separated arguments.
func TestExecNamesPutsArgv0Last(t *testing.T) {
	boundedParallel(t)
	for _, tc := range []struct {
		name, raw string
		want      []string
	}{
		{"a --bg lane", bundled + "\x00\x00\x00\x00claude bg-spare\x00--bg-spare\x00/tmp/x.sock\x00HERDR_PANE_ID=w2Q:p87\x00",
			[]string{bundled, "claude bg-spare"}},
		{"an interactive session", launcher + "\x00\x00claude\x00--resume\x00", []string{launcher, "claude"}},
		{"no exec path: argv[0] is the last name still", "\x00\x00claude bg-spare\x00", []string{"claude bg-spare"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := execNames([]byte(tc.raw)); !slices.Equal(got, tc.want) {
				t.Fatalf("execNames = %q, want %q", got, tc.want)
			}
		})
	}
}
