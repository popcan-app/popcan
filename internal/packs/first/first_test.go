package first

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"slices"
	"strings"
	"testing"
)

func TestTheCopyIsTheOneThatWasVendored(t *testing.T) {
	t.Parallel()
	version, err := fs.ReadFile(Packs(), "COMMUNITY_VERSION")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	err = fs.WalkDir(Packs(), ".", func(at string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && at != "COMMUNITY_VERSION" {
			names = append(names, "./"+at)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	got := "none"
	if len(names) > 0 {
		slices.Sort(names)
		var lines strings.Builder
		for _, n := range names {
			b, err := fs.ReadFile(Packs(), n[2:])
			if err != nil {
				t.Fatal(err)
			}
			sum := sha256.Sum256(b)
			lines.WriteString(hex.EncodeToString(sum[:]) + "  " + n + "\n")
		}
		sum := sha256.Sum256([]byte(lines.String()))
		got = hex.EncodeToString(sum[:])
	}
	if _, want, _ := strings.Cut(strings.TrimSpace(string(version)), "\ntree "); want != got {
		t.Fatalf("want %q, got %q: run scripts/community.sh vendor", want, got)
	}
	if _, err := fs.Stat(Packs(), "packs"); got == "none" != errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
}
