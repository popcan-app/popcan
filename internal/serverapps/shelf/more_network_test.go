//go:build network

package shelf_test

import (
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/serverapps/compose"
	"github.com/popcan-app/popcan/internal/serverapps/shelf"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

const mostMemory = 7 << 30

func TestTheRealListCanBeInstalled(t *testing.T) {
	s, err := shelf.Embedded()
	if err != nil {
		t.Fatal(err)
	}
	limit := make(chan struct{}, 8)
	for _, o := range s.Others() {
		t.Run(o.Name, func(t *testing.T) {
			t.Parallel()
			limit <- struct{}{}
			defer func() { <-limit }()
			app, file, _ := strings.Cut(o.Path, "/")
			req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, s.Source().Files+url.PathEscape(app)+"/"+file, nil)
			if err != nil {
				t.Fatal(err)
			}
			res, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer res.Body.Close()
			b, err := io.ReadAll(io.LimitReader(res.Body, compose.MaxFile+1))
			if err != nil || shelf.Sum(string(b)) != o.Sum {
				t.Fatal("another file", res.StatusCode, err)
			}
			_, mend, mended := s.Mend(string(b))
			read := func(mend string, answers map[string]string) (spec.Plan, []spec.Line) {
				return compose.Read(compose.Files{Compose: compose.Visible(b), Override: []byte(mend)},
					compose.Vars{PUID: "1000", PGID: "1000", TZ: "UTC", Answers: answers})
			}
			answers := map[string]string{}
			_, lines := read(mend, answers)
			for _, name := range spec.Unanswered(lines) {
				answers[name] = ""
			}
			p, lines := read(mend, answers)
			if o.Why == "" && spec.Blocked(lines) || mended && (spec.Blocked(lines) || p.Web == nil) {
				t.Errorf("not accepted: %v", lines)
			}
			if o.Why == "" && p.Memory() > mostMemory {
				t.Errorf("wants %d MiB, more than most servers have", p.Memory()>>20)
			}
			if !spec.Blocked(lines) && p.App != o.Name {
				t.Errorf("the file calls it %s", p.App)
			}
		})
	}
}
