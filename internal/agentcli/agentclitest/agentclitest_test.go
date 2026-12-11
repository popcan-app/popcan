package agentclitest

import (
	"testing"

	"github.com/popcan-app/popcan/internal/agentcli"
)

func TestCarries(t *testing.T) {
	c := agentcli.Command{Argv: []string{"x", "--model", "m1"}, Files: map[string][]byte{"prompt": []byte("hello")}}
	if !carries(c, "m1") || !carries(c, "hello") || carries(c, "other") {
		t.Fatal(c)
	}
	for p, want := range map[string]bool{"bin/x": true, "": false, ".": false, "/x": false, "../x": false, "a/../../x": false} {
		if local(p) != want {
			t.Errorf("%q", p)
		}
	}
}
