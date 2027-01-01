package disks

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func TestOthersGetNoWordsOfADisk(t *testing.T) {
	t.Parallel()
	b, err := os.ReadFile("testdata/list.json")
	if err != nil {
		t.Fatal(err)
	}
	var l DiskList
	if err := json.Unmarshal(b, &l); err != nil {
		t.Fatal(err)
	}
	got, err := json.Marshal(l.forOthers())
	if err != nil {
		t.Fatal(err)
	}
	for _, word := range []string{"ZTT01234", "Seagate", "Expansion", "FAMILY", "Documents", "summer party", strings.Repeat("c", 64)} {
		if !strings.Contains(string(b), word) {
			t.Errorf("the example has no %q", word)
		}
		if strings.Contains(string(got), word) {
			t.Errorf("others get %q", word)
		}
	}
	if again, err := json.Marshal(l); err != nil || string(again) != compact(t, b) {
		t.Error("the owner's list was changed on the way", err)
	}
}
