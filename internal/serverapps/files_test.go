package serverapps_test

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/serverapps/compose"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

func TestOwnFilesStayWhenNobodyNamesThem(t *testing.T) {
	t.Parallel()
	r := started(t)
	own := map[string]serverapps.OwnFile{"a.conf": {Own: compose.Own{Sum: strings.Repeat("a", 64), Size: 1, Text: "a"}, Data: []byte("a")}}
	c := did[serverapps.ServerAppCheck](t)(r.m.PutDraft(t.Context(), app, serverapps.ServerAppFiles{Compose: version("1"), Own: own}, owner))
	unused := func(c serverapps.ServerAppCheck) bool {
		return slices.ContainsFunc(c.Lines, func(l spec.Line) bool { return l.Code == spec.FileUnused })
	}
	if c.Plan == nil || !unused(c) {
		t.Fatalf("%+v", c.Lines)
	}
	c = did[serverapps.ServerAppCheck](t)(r.m.PutDraft(t.Context(), app, serverapps.ServerAppFiles{Compose: version("2")}, agent))
	if !unused(c) {
		t.Fatal("a draft without them dropped them")
	}
	with := strings.Replace(version("3"), "deploy:", "volumes: [\"./files/a.conf:/etc/a.conf\"]\n    deploy:", 1)
	c = did[serverapps.ServerAppCheck](t)(r.m.Check(t.Context(), app, serverapps.ServerAppFiles{Compose: with}, owner))
	if c.Plan != nil || !slices.ContainsFunc(c.Lines, func(l spec.Line) bool { return l.Code == spec.FilesLater && l.Answer == spec.Refused }) {
		t.Fatalf("a plan no machine can carry out: %+v", c.Lines)
	}
	b, err := json.Marshal(serverapps.ServerAppFiles{Own: own})
	if err != nil || strings.Contains(string(b), "conf") {
		t.Fatal(string(b), err)
	}
}
