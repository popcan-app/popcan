package shelf_test

import (
	"bytes"
	"reflect"
	"testing"

	"github.com/popcan-app/popcan/internal/packs/first"
	"github.com/popcan-app/popcan/internal/serverapps/compose"
	"github.com/popcan-app/popcan/internal/serverapps/shelf"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

func TestThePacksGiveWhatTheShelfGave(t *testing.T) {
	t.Parallel()
	old := did[*shelf.Shelf](t)(shelf.Embedded())
	packs := did[[]shelf.Packed](t)(shelf.FromPacks(first.Packs()))
	if len(packs) != 12 || len(old.Apps()) != 12 {
		t.Fatalf("%d packs for %d apps", len(packs), len(old.Apps()))
	}
	plan := func(file string) (spec.Plan, string) {
		vars := compose.Vars{PUID: "1000", PGID: "1000", TZ: "Europe/Vilnius", Answers: map[string]string{}}
		_, lines := compose.Read(compose.Files{Compose: []byte(file)}, vars)
		for _, name := range spec.Unanswered(lines) {
			vars.Answers[name] = "x"
		}
		p, lines := compose.Read(compose.Files{Compose: []byte(file)}, vars)
		if spec.Blocked(lines) {
			t.Error(lines)
		}
		return p, did[string](t)(spec.Hash(p))
	}
	for i, was := range old.Apps() {
		is := packs[i].App
		now, hash := plan(is.Compose)
		if before, h := plan(was.Compose); hash != h || !reflect.DeepEqual(before, now) || is.Compose != was.Compose || is.Title != now.Title {
			t.Errorf("%s: another plan", was.Name)
		}
		if !reflect.DeepEqual(packs[i].Test, old.Test(was.Name)) {
			t.Errorf("%s: another test", was.Name)
		}
		icon, _ := old.Icon(was.Name)
		facts := old.Facts(was.Name)
		if !bytes.Equal(icon, is.Icon) || is.About.Maker != facts.Maker || len(is.Pictures) != len(facts.Pictures) {
			t.Errorf("%s: another icon, maker or number of pictures", was.Name)
		}
		for n, p := range facts.Pictures {
			if q := is.Pictures[n]; q.Address(shelf.Source{}) != p.Address(old.Source()) || q.Sum != p.Sum || q.Width != p.Width || q.Height != p.Height {
				t.Errorf("%s: another picture %+v", was.Name, q)
			}
		}
		is.Title, is.Icon, is.Pictures, is.About.Maker, was.Earlier = "", nil, nil, "", nil
		if !reflect.DeepEqual(is, was) {
			t.Errorf("%s:\n%+v\n%+v", was.Name, is, was)
		}
	}
}
