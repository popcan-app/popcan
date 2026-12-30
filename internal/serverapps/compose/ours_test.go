package compose

import (
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

func TestWhatBelongsToPopcanIsTakenByNoFile(t *testing.T) {
	t.Parallel()
	for name, want := range map[string]bool{"notes": true, "popcanny": true, "popcan": false, "popcan-storage-a1": false} {
		if ValidName(name) != want {
			t.Error(name)
		}
	}
	const file = "name: demo\nservices:\n  web:\n    image: docker.io/example/web:1\n    environment:\n      A: ${PopcanS3Key}\n"
	p, _ := Read(Files{Compose: []byte(file)}, Vars{Answers: map[string]string{"PopcanS3Key": "mine"}})
	for _, s := range p.Services {
		for _, v := range s.Env {
			if strings.Contains(v.Value.String(), "mine") {
				t.Error(v)
			}
		}
	}
	_, lines := Read(Files{Compose: []byte(file + "x-popcan:\n  storage:\n    files: {ask: Pictures}\n")}, berlin)
	later := false
	for _, l := range lines {
		later = later || l.Answer == spec.Refused && l.Path == "x-popcan.storage"
	}
	if !later {
		t.Errorf("%+v", lines)
	}
}
