package toolbox

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/disks"
)

func TestAnAgentReadsNoWordsOfADisk(t *testing.T) {
	t.Parallel()
	b, err := os.ReadFile("../disks/testdata/list.json")
	if err != nil {
		t.Fatal(err)
	}
	var list disks.DiskList
	if err := json.Unmarshal(b, &list); err != nil {
		t.Fatal(err)
	}
	res, err := disksTool(Deps{Disks: func(context.Context) (disks.DiskList, error) { return list, nil }}).Call(t.Context(), Caller{}, json.RawMessage(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"name":"Main disk"`, `"name":"Big"`, `"title":"Notes"`, `"state":"away"`} {
		if !strings.Contains(res.Text, want) {
			t.Errorf("no %s in %s", want, res.Text)
		}
	}
	words, n := []string{"backupOn", "print"}, 0
	for _, s := range list.Servers {
		drives := s.New
		for _, d := range s.Disks {
			drives, words = append(drives, d.Drives...), append(words, d.Damaged...)
		}
		if s.Guest != nil {
			for _, f := range s.Guest.Folders {
				// An app of the example has this name too.
				if f != "Photos" {
					words = append(words, f)
				}
			}
		}
		for _, d := range drives {
			n++
			words = append(words, d.Print, d.Maker, d.Model, d.Serial)
			for _, p := range d.Parts {
				if len(p.Label) > 6 {
					words = append(words, p.Label)
				}
			}
		}
	}
	if n < 4 || len(words) < 15 {
		t.Fatalf("the example has only %d drives and %d words", n, len(words))
	}
	for _, w := range words {
		if w != "" && strings.Contains(res.Text, w) {
			t.Errorf("an agent reads %q", w)
		}
	}
}

func TestAgentsOrderNothingForADisk(t *testing.T) {
	t.Parallel()
	box, err := Default(Deps{Disks: func(context.Context) (disks.DiskList, error) { return disks.DiskList{}, nil }})
	if err != nil {
		t.Fatal(err)
	}
	var found []string
	for _, tool := range box.tools {
		if strings.Contains(tool.Name, "disk") {
			found = append(found, tool.Name+" "+tool.Scope)
		}
	}
	if strings.Join(found, ",") != "disks server.read" {
		t.Error(found)
	}
}
