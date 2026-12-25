package peopletest

import (
	"testing"

	"github.com/popcan-app/popcan/internal/people"
)

func TestAppsLeavesOutWhatItDoesNotKnow(t *testing.T) {
	got, err := Apps{{ID: "a"}, {ID: "b"}}.ForPeople(t.Context(), []string{"b", "c"})
	if err != nil || len(got) != 1 || got[0] != (people.MyApp{ID: "b"}) {
		t.Fatal(got, err)
	}
}
