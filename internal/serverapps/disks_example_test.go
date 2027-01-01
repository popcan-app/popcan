package serverapps_test

import (
	"bytes"
	"encoding/json"
	"os"
	"reflect"
	"testing"

	"github.com/popcan-app/popcan/internal/disks/rooms"
	"github.com/popcan-app/popcan/internal/objects"
	"github.com/popcan-app/popcan/internal/serverapps"
)

// The tests of the panel read the same example.
func TestTheExampleOfSeveralDisksIsOne(t *testing.T) {
	t.Parallel()
	b, err := os.ReadFile("testdata/disks.json")
	if err != nil {
		t.Fatal(err)
	}
	var x struct {
		Seats      []rooms.DiskRoom     `json:"seats"`
		SeatsOfTwo []rooms.DiskRoom     `json:"seatsOfTwo"`
		App        serverapps.ServerApp `json:"app"`
		Storages   objects.StoragesPage `json:"storages"`
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if err := d.Decode(&x); err != nil {
		t.Fatal(err)
	}
	var was bytes.Buffer
	if err := json.Compact(&was, b); err != nil {
		t.Fatal(err)
	}
	if got, err := json.Marshal(x); err != nil || string(got) != was.String() {
		t.Errorf("%v\n%s\n%s", err, got, was.String())
	}
	for _, all := range [][]rooms.DiskRoom{x.Seats, x.SeatsOfTwo} {
		if !reflect.DeepEqual(rooms.Offer(all, rooms.App), all) {
			t.Errorf("another disk is suggested for an app: %+v", all)
		}
	}
	if !reflect.DeepEqual(rooms.Offer(x.Storages.Disks, rooms.Files), x.Storages.Disks) {
		t.Errorf("another disk is suggested for a storage: %+v", x.Storages.Disks)
	}
	if x.App.Code != serverapps.CodeDiskAway {
		t.Error(x.App.Code)
	}
	if others, err := json.Marshal(x.Storages.ForOthers()); err != nil || bytes.Contains(others, []byte(`"disks"`)) {
		t.Errorf("others get the disks to choose from: %s %v", others, err)
	}
}
