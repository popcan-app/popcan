package housekeeping

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestAFileWithTwoNamesCountsOnce(t *testing.T) {
	dir := t.TempDir()
	at := func(n string) string { return filepath.Join(dir, n) }
	if err := errors.Join(os.WriteFile(at("a"), []byte("abc"), 0o600), os.Link(at("a"), at("b")), os.WriteFile(at("c"), []byte("xyz"), 0o600)); err != nil {
		t.Fatal(err)
	}
	if w := walk(dir, nil); w.bytes != 6 || w.files != 2 {
		t.Fatalf("%+v", w)
	}
}
