package blob

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func stores(t *testing.T) map[string]Store {
	return map[string]Store{"dir": Dir{Root: filepath.Join(t.TempDir(), "blobs")}, "memory": NewMemory()}
}

func read(t *testing.T, s Store, name string) string {
	t.Helper()
	f, err := s.Open(name)
	if err != nil {
		t.Fatalf("open %s: %v", name, err)
	}
	defer f.Close()
	b, err := io.ReadAll(f)
	if err != nil {
		t.Fatal(err)
	}
	st, err := f.Stat()
	if err != nil || st.Size() != int64(len(b)) {
		t.Fatalf("stat size %v / %d: %v", st, len(b), err)
	}
	return string(b)
}

func TestStores(t *testing.T) {
	for name, s := range stores(t) {
		t.Run(name, func(t *testing.T) {
			n, err := s.Create("a", strings.NewReader("hello"), 10)
			if err != nil || n != 5 {
				t.Fatalf("create: %d %v", n, err)
			}
			if got := read(t, s, "a"); got != "hello" {
				t.Fatalf("read %q", got)
			}
			if _, err := s.Create("a", strings.NewReader("again"), 10); err == nil {
				t.Fatal("create must not overwrite")
			}
			if _, err := s.Create("big", strings.NewReader("0123456789x"), 10); !errors.Is(err, ErrTooLarge) {
				t.Fatalf("limit: %v", err)
			}
			if _, err := s.Open("big"); err == nil {
				t.Fatal("too-large blob must not be stored")
			}
			if _, err := s.Create("exact", strings.NewReader("0123456789"), 10); err != nil {
				t.Fatalf("exactly at limit: %v", err)
			}
			if _, err := s.Replace("a", strings.NewReader("world!"), 0); err != nil {
				t.Fatal(err)
			}
			if got := read(t, s, "a"); got != "world!" {
				t.Fatalf("replace: %q", got)
			}
			if _, err := s.Replace("a", strings.NewReader("way too long"), 3); !errors.Is(err, ErrTooLarge) {
				t.Fatalf("replace limit: %v", err)
			}
			if got := read(t, s, "a"); got != "world!" {
				t.Fatalf("failed replace must keep the old blob, got %q", got)
			}
			if err := s.Remove("a"); err != nil {
				t.Fatal(err)
			}
			if err := s.Remove("a"); err != nil {
				t.Fatalf("removing twice: %v", err)
			}
			if _, err := s.Open("a"); err == nil {
				t.Fatal("removed blob still opens")
			}
			for _, bad := range []string{"", ".", "..", "../x", "a/b", `a\b`} {
				if _, err := s.Create(bad, strings.NewReader("x"), 0); err == nil {
					t.Errorf("name %q accepted", bad)
				}
				if _, err := s.Open(bad); err == nil {
					t.Errorf("open %q succeeded", bad)
				}
			}
		})
	}
}

func TestDirLeavesNoTempFiles(t *testing.T) {
	root := filepath.Join(t.TempDir(), "b")
	d := Dir{Root: root}
	if _, err := d.Replace("logo", strings.NewReader("1234"), 2); !errors.Is(err, ErrTooLarge) {
		t.Fatal(err)
	}
	entries, _ := os.ReadDir(root)
	if len(entries) != 0 {
		t.Fatalf("leftovers: %v", entries)
	}
}
