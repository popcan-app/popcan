package local_test

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/api/apitest"
	"github.com/popcan-app/popcan/internal/speech/local"
)

type fake struct {
	local.NotBuilt
	err   error
	added local.Add
	code  string
}

func (f *fake) Change(_ context.Context, code string, _ local.Change) (local.LanguageDetail, error) {
	f.code = code
	return local.LanguageDetail{Voices: []local.Voice{}}, f.err
}

func (f *fake) Add(_ context.Context, a local.Add) (local.Job, error) {
	f.added = a
	return local.Job{ID: "j1", Kind: local.JobAdd, Status: local.Waiting, Languages: []string{"lt"}}, f.err
}

func (f *fake) Sample(context.Context, string) (local.Sample, error) {
	return local.Sample{Type: "audio/ogg", Data: []byte("OggS")}, f.err
}

func (f *fake) RemoveVoice(context.Context, string) error { return f.err }

var routes = [][3]string{
	{http.MethodGet, "/languages", ""},
	{http.MethodGet, "/languages/lt", ""},
	{http.MethodPost, "/plan", `{"browser":["lt-LT"]}`},
	{http.MethodPost, "/languages", `{"choices":[{"language":"lt"}]}`},
	{http.MethodPatch, "/languages/lt", `{"voice":"x"}`},
	{http.MethodDelete, "/languages/lt", ""},
	{http.MethodDelete, "/voices/x", ""},
	{http.MethodGet, "/voices/x/sample", ""},
	{http.MethodGet, "/terms/x", ""},
	{http.MethodGet, "/components", ""},
	{http.MethodPost, "/components/look", ""},
	{http.MethodPost, "/components/update", ""},
	{http.MethodDelete, "/components", ""},
	{http.MethodGet, "/jobs/x", ""},
	{http.MethodPost, "/jobs/x/stop", ""},
	{http.MethodGet, "/events", ""},
}

func TestOnlyTheOwnerGetsInAndNothingIsBuiltYet(t *testing.T) {
	t.Parallel()
	e := apitest.New(t)
	local.Register(e.API, local.NotBuilt{})
	e.Start()
	e.Owner()
	for _, r := range routes {
		if c, b := e.Do(r[0], "/api/v1/speech"+r[1], r[2]); c != http.StatusNotImplemented {
			t.Error(r, c, b)
		}
	}
	_, tok, err := e.Auth.CreateAPIToken(t.Context(), "all", []string{"*"})
	if err != nil {
		t.Fatal(err)
	}
	e.Token = tok
	for _, r := range routes {
		if c, b := e.Do(r[0], "/api/v1/speech"+r[1], r[2]); c != http.StatusForbidden {
			t.Error("a token:", r, c, b)
		}
	}
}

func TestAnswersAndCodes(t *testing.T) {
	t.Parallel()
	e := apitest.New(t)
	f := &fake{}
	local.Register(e.API, f)
	e.Start()
	e.Owner()
	const path = "/api/v1/speech"
	if c, b := e.Do(http.MethodPost, path+"/languages", `{"choices":[{"language":"lt","voice":""},{"language":"en"}],"terms":["T"]}`); c != http.StatusOK || !strings.Contains(b, `"status":"waiting"`) {
		t.Fatal(c, b)
	}
	if v := f.added.Choices; len(v) != 2 || v[0].Voice == nil || *v[0].Voice != "" || v[1].Voice != nil || v[1].Understand != nil || f.added.Terms[0] != "T" {
		t.Fatalf("no voice and the proposed voice are not told apart: %+v", f.added)
	}
	if c, b := e.Do(http.MethodPatch, path+"/languages/lt", `{"understand":false}`); c != http.StatusOK || f.code != "lt" {
		t.Fatal(c, b, f.code)
	}
	if c, b := e.Do(http.MethodGet, path+"/voices/x/sample", ""); c != http.StatusOK || b != "OggS" {
		t.Fatal(c, b)
	}
	if c, b := e.Do(http.MethodDelete, path+"/voices/x", ""); c != http.StatusNoContent {
		t.Fatal(c, b)
	}
	for err, want := range map[error]struct {
		status int
		code   string
	}{
		local.ErrNotFound:    {http.StatusNotFound, ""},
		local.ErrInvalid:     {http.StatusUnprocessableEntity, ""},
		local.ErrTerms:       {http.StatusConflict, local.CodeTerms},
		local.ErrSpace:       {http.StatusConflict, local.CodeSpace},
		local.ErrMissing:     {http.StatusConflict, local.CodeMissing},
		local.ErrUsed:        {http.StatusConflict, local.CodeUsed},
		local.ErrBusy:        {http.StatusConflict, local.CodeBusy},
		local.ErrNewest:      {http.StatusConflict, local.CodeNewest},
		local.ErrSource:      {http.StatusBadGateway, local.CodeSource},
		local.ErrUnavailable: {http.StatusServiceUnavailable, local.CodeUnavailable},
		errors.New("other"):  {http.StatusInternalServerError, ""},
	} {
		f.err = err
		c, b := e.Do(http.MethodDelete, path+"/voices/x", "")
		if c != want.status || want.code != "" && !strings.Contains(b, `"code":"`+want.code+`"`) {
			t.Error(err, c, b)
		}
	}
}
