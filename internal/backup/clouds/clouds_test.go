package clouds

import "testing"

func TestOnlyCloudsWithAClientAreOffered(t *testing.T) {
	got := read([]byte(`{"google":{"id":"g","secret":"s"},"dropbox":{"id":""},"other":{"id":"x"}}`))
	if len(got) != 1 || got[Google].ID != "g" || got[Google].Secret.Open() != "s" {
		t.Errorf("read %v", got)
	}
	if n := len(read([]byte("{"))); n != 0 {
		t.Errorf("%d clients out of a broken file", n)
	}
	if n := len(Clients()); n != 0 {
		t.Errorf("the repository has %d clients", n)
	}
}
