package testguard

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Each way to write a limit is found, by line; reading it, declaring it, and a
// test file's write are not.
func TestWritesTo(t *testing.T) {
	dir := t.TempDir()
	const src = `package p

var limit, other = 1, 2

func f() int {
	other = limit
	limit = 3
	other, (limit) = 4, 5
	limit++
	p := &limit
	for limit = range 3 {
	}
	return limit + *p
}

func g() { var limit = 2 * f(); _ = limit }
`
	for name, s := range map[string]string{"p.go": src, "p_test.go": "package p\n\nfunc init() { limit = 9 }\n"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	got, err := WritesTo(dir, "limit")
	if err != nil {
		t.Fatal(err)
	}
	if s := strings.Join(got, ", "); s != "p.go:7 limit, p.go:8 limit, p.go:9 limit, p.go:10 limit, p.go:11 limit, p.go:16 limit" {
		t.Fatalf("found %s", s)
	}
}
