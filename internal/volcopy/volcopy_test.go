package volcopy_test

import (
	"errors"
	"runtime"
	"testing"

	"github.com/popcan-app/popcan/internal/volcopy"
)

func TestPathsAreChecked(t *testing.T) {
	if runtime.GOOS != "linux" {
		if _, err := volcopy.Copy("/a", "/b", false); !errors.Is(err, volcopy.ErrUnsupported) {
			t.Fatal(err)
		}
		return
	}
	dir := t.TempDir()
	for _, c := range [][2]string{{"rel", dir}, {dir, dir}, {dir, dir + "/sub"}, {dir + "/missing", dir}} {
		if _, err := volcopy.Copy(c[0], c[1], false); !errors.Is(err, volcopy.ErrPath) {
			t.Fatalf("%v: %v", c, err)
		}
	}
}
