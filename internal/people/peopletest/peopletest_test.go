package peopletest

import (
	"testing"
)

func TestAppsLeavesOutWhatItDoesNotKnow(t *testing.T) {
	got, err := Apps{{ID: "a"}, {ID: "b"}}.ForPeople(t.Context(), []string{"b", "c"})
	if err != nil || len(got) != 1 || got[0].ID != "b" {
		t.Fatal(got, err)
	}
}
