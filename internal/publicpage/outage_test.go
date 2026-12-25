package publicpage

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/popcan-app/popcan/internal/npmget"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/scripthost/runner"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/storetest"
)

type fake struct {
	builds   int
	build    error
	describe error
}

func (f *fake) Tree(context.Context, npmget.Pins) (npmget.Tree, error) { return npmget.Tree{}, nil }

func (f *fake) BuildPage(context.Context, string, map[string]string, map[string][]byte) (runner.Page, error) {
	f.builds++
	return runner.Page{Meta: json.RawMessage(`{"title":"A page"}`), Browser: "b", Server: "s"}, f.build
}

func (f *fake) Check(context.Context, scripthost.Files) (skills.Meta, []scripthost.FnSpec, error) {
	return skills.Meta{}, nil, f.describe
}

func service(t *testing.T, f *fake) *Service {
	t.Helper()
	st, err := store.Open(t.Context(), storetest.File(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return New(Options{Q: st.Q, Builder: f, Packages: f, Skills: f})
}

func TestABuildThatWasLostSaysThePageCouldNotBeChecked(t *testing.T) {
	t.Parallel()
	for _, lost := range []error{scripthost.ErrTimeout, scripthost.ErrPanic} {
		if _, _, err := service(t, &fake{build: lost}).Check(t.Context(), "a", "a"); !errors.Is(err, scripthost.ErrUnavailable) || !errors.Is(err, lost) {
			t.Errorf("%v", err)
		}
	}
}

func TestATimeoutOfTheServerHalfIsNotRemembered(t *testing.T) {
	t.Parallel()
	f := &fake{describe: scripthost.ErrTimeout}
	s := service(t, f)
	if _, ps, err := s.Check(t.Context(), "a", "a"); err != nil || !broken(ps) {
		t.Fatalf("%+v, %v", ps, err)
	}
	f.describe = nil
	if _, ps, err := s.Check(t.Context(), "a", "a"); err != nil || len(ps) != 0 {
		t.Fatalf("%+v, %v", ps, err)
	}
}

func TestKeepStopsWhereNothingCanBeBuilt(t *testing.T) {
	t.Parallel()
	for lost, builds := range map[error]int{scripthost.ErrUnavailable: 1, scripthost.ErrTimeout: 3} {
		f := &fake{build: lost}
		if err := service(t, f).Keep(t.Context(), map[string]string{"a": "a", "b": "b", "c": "c"}); !errors.Is(err, lost) || f.builds != builds {
			t.Errorf("%v: %d builds, %v", lost, f.builds, err)
		}
	}
}

func FuzzHeading(f *testing.F) {
	f.Add([]byte(`{"title":"A page","description":"For visitors"}`))
	f.Add([]byte(`{"title":1}`))
	f.Add([]byte(`null`))
	f.Fuzz(func(t *testing.T, raw []byte) {
		title, description, why := heading(raw)
		if why != "" {
			if title != "" || description != "" {
				t.Fatal("a refused heading is given")
			}
			return
		}
		if title == "" || strings.TrimSpace(title) != title || utf8.RuneCountInString(title) > maxTitle || utf8.RuneCountInString(description) > maxDescription {
			t.Fatal("a heading past its limits")
		}
	})
}

func (f *fake) AnalyzePage(context.Context, string, skills.Meta, []scripthost.FnSpec) ([]scripthost.Problem, error) {
	return nil, nil
}
