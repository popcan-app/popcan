package shelftest_test

import (
	"testing"

	"github.com/popcan-app/popcan/internal/serverapps/compose"
	"github.com/popcan-app/popcan/internal/serverapps/shelf/shelftest"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

func TestTheMendedFileIsAccepted(t *testing.T) {
	t.Parallel()
	o, override, ok := shelftest.New(t).Mend(shelftest.Album)
	if !ok || o.Name != "album" || o.Lost == "" {
		t.Fatal(o, ok)
	}
	if _, lines := compose.Read(compose.Files{Compose: []byte(shelftest.Album)}, compose.Vars{}); !spec.Blocked(lines) {
		t.Error("the file needs no mend")
	}
	if _, lines := compose.Read(compose.Files{Compose: []byte(shelftest.Album), Override: []byte(override)}, compose.Vars{}); spec.Blocked(lines) {
		t.Error(lines)
	}
}
