package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/popcan-app/popcan/internal/packs/packfile"
	"github.com/popcan-app/popcan/internal/serverapps/shelf"
)

func TestEveryAppOfTheShelfIsAPack(t *testing.T) {
	t.Parallel()
	from := os.DirFS(filepath.Join("..", "..", "internal", "serverapps", "shelf"))
	all, err := packs(from)
	if err != nil {
		t.Fatal(err)
	}
	s, err := shelf.Embedded()
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != len(s.Apps()) || len(all) == 0 {
		t.Fatalf("%d packs of %d apps", len(all), len(s.Apps()))
	}
	for _, a := range s.Apps() {
		files := all[a.Name]
		p, problems := packfile.Read(a.Name, files, true)
		if len(problems) > 0 {
			t.Errorf("%s: %v", a.Name, problems)
		}
		if string(p.Installed()["server/"+a.Name+"/compose.yaml"]) != a.Compose {
			t.Errorf("%s: another compose file", a.Name)
		}
		test, _ := os.ReadFile(filepath.Join("..", "..", "internal", "serverapps", "shelf", "apps", a.Name, "test.json"))
		icon, ok := s.Icon(a.Name)
		if !bytes.Equal(files["test.json"], test) || !ok || !bytes.Equal(files["icon.webp"], icon) {
			t.Errorf("%s: another test or icon", a.Name)
		}
		if p.Server.Download != a.Download || p.Server.Disk != a.Disk || p.Text != a.Text || p.Server.Purpose != string(a.Purpose) || len(p.Server.Pictures) != len(s.Facts(a.Name).Pictures) {
			t.Errorf("%s: something of the header was lost: %+v", a.Name, p.Server)
		}
	}
}

func TestPacksAreWrittenToAFolder(t *testing.T) {
	t.Parallel()
	to := t.TempDir()
	if err := write(os.DirFS(filepath.Join("..", "..", "internal", "serverapps", "shelf")), to); err != nil {
		t.Fatal(err)
	}
	found, err := filepath.Glob(filepath.Join(to, "*", "files", "server", "*", "compose.yaml"))
	if err != nil || len(found) != 12 {
		t.Errorf("%d files, %v", len(found), err)
	}
}
