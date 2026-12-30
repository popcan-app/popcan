package local

import (
	"context"
	"net/http"
)

// NotBuilt answers every operation with ErrNotBuilt.
type NotBuilt struct{}

var _ Service = NotBuilt{}

func (NotBuilt) Languages(context.Context) (Languages, error) { return Languages{}, ErrNotBuilt }

func (NotBuilt) Language(context.Context, string) (LanguageDetail, error) {
	return LanguageDetail{}, ErrNotBuilt
}

func (NotBuilt) Plan(context.Context, Wish) (Plan, error) { return Plan{}, ErrNotBuilt }

func (NotBuilt) Add(context.Context, Add) (Job, error) { return Job{}, ErrNotBuilt }

func (NotBuilt) Change(context.Context, string, Change) (LanguageDetail, error) {
	return LanguageDetail{}, ErrNotBuilt
}

func (NotBuilt) RemoveLanguage(context.Context, string) error { return ErrNotBuilt }

func (NotBuilt) RemoveVoice(context.Context, string) error { return ErrNotBuilt }

func (NotBuilt) Sample(context.Context, string) (Sample, error) { return Sample{}, ErrNotBuilt }

func (NotBuilt) Terms(context.Context, string) (TermsText, error) { return TermsText{}, ErrNotBuilt }

func (NotBuilt) Components(context.Context) (Components, error) { return Components{}, ErrNotBuilt }

func (NotBuilt) Look(context.Context) (Components, error) { return Components{}, ErrNotBuilt }

func (NotBuilt) Update(context.Context) (Job, error) { return Job{}, ErrNotBuilt }

func (NotBuilt) Remove(context.Context) error { return ErrNotBuilt }

func (NotBuilt) Job(context.Context, string) (Job, error) { return Job{}, ErrNotBuilt }

func (NotBuilt) StopJob(context.Context, string) (Job, error) { return Job{}, ErrNotBuilt }

func (NotBuilt) Events(w http.ResponseWriter, _ *http.Request) {
	http.Error(w, "this version of Popcan cannot do this yet", http.StatusNotImplemented)
}
