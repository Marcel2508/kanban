package writer

import (
	"archive/zip"
	"bytes"
	"strings"
	"testing"
)

// A ZIP that unpacks to far more than its size (a "zip bomb") or holds an oversized project.json
// is refused before anything is read.
func TestBundleInLimits(t *testing.T) {
	build := func(name string, size int) []byte {
		var buf bytes.Buffer
		zw := zip.NewWriter(&buf)
		w, _ := zw.Create(name)
		zeros := make([]byte, 1<<20)
		for n := 0; n < size; n += len(zeros) {
			w.Write(zeros[:min(len(zeros), size-n)])
		}
		zw.Close()
		return buf.Bytes()
	}
	check := func(data []byte) error {
		zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
		if err != nil {
			t.Fatal(err)
		}
		_, err = bundleIn(zr, int64(len(data)))
		return err
	}
	if err := check(build("attachments/1_zeros.bin", int(maxArchiveJSONBytes)+(64<<20))); err == nil || !strings.Contains(err.Error(), "unpacks") {
		t.Fatalf("bomb: %v", err)
	}
	if err := check(build("project.json", int(maxArchiveJSONBytes)+1)); err == nil || !strings.Contains(err.Error(), "at most") {
		t.Fatalf("big bundle: %v", err)
	}
	if err := check(build("a/b/project.json", 10)); err == nil || !strings.Contains(err.Error(), "no project.json") {
		t.Fatalf("deep bundle: %v", err)
	}
}
