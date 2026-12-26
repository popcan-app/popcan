package compose

import (
	"testing"

	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

func TestTheSecondFileOfThePanelIsJSON(t *testing.T) {
	base := `name: notes
services:
  web:
    image: example.com/web:1
    mem_limit: 256m
    ports: ["8080:80"]
  db:
    image: example.com/db:1
    deploy:
      resources:
        limits:
          memory: 128M
`
	over := `{
  "services": {
    "web": { "mem_limit": "1073741824b", "deploy": { "resources": { "limits": { "memory": "1073741824b" } } } },
    "db": { "mem_limit": "268435456b", "deploy": { "resources": { "limits": { "memory": "268435456b" } } } }
  },
  "x-popcan": { "version": 1, "web": { "service": "web", "port": 80, "name": "my-notes", "outside": true, "signin": "app" } }
}`
	p, lines := Read(Files{Compose: []byte(base), Override: []byte(over)}, Vars{App: "notes"})
	if spec.Blocked(lines) || p.Web == nil {
		t.Fatalf("the file was not read: %+v", lines)
	}
	if p.Web.Name != "my-notes" || !p.Web.Outside || p.Web.SignIn != spec.SignInApp || p.Web.Port != 80 {
		t.Errorf("the page is %+v", p.Web)
	}
	if got := p.Memory(); got != 1<<30+256<<20 {
		t.Errorf("the memory is %d", got)
	}
	if p, lines := Read(Files{Compose: []byte("services: { web: { image: example.com/web } }"), Override: []byte(`{"name":"other"}`)}, Vars{App: "other"}); p.App != "other" {
		t.Errorf("the name was not taken: %+v", lines)
	}
}
