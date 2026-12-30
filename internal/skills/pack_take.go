package skills

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/takes"
)

// emptied puts a database, a kv and a storage of their own, all empty, in the place of the skill's.
func (s *Service) emptied(mods map[string]scripthost.Module) func() {
	data, gone := s.testData()
	storage, cleared := s.testStorage()
	mods["db"], mods["storage"], mods["kv"] = data, storage, testModules(nil)["kv"]
	return func() { gone(); cleared() }
}

func (r *tapeRecorder) returned(out json.RawMessage) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.bytes+len(out) > MaxTapeBytes {
		r.tape.Truncated = true
		return
	}
	r.tape.Returns = slices.Clone(out)
}

// Take is what a run with Hooks.Scratch did, as a take. Nothing in it is cleaned yet.
func (s *Service) Take(ctx context.Context, work, run string) (takes.Take, error) {
	_, t, err := s.RunTape(ctx, work, run)
	if err != nil {
		return takes.Take{}, err
	}
	switch {
	case t.Failed:
		return takes.Take{}, fmt.Errorf("%w: the run failed; a take needs one that went well", ErrInvalid)
	case t.Truncated:
		return takes.Take{}, fmt.Errorf("%w: the run is too long to be kept whole", ErrInvalid)
	case !t.Scratch:
		return takes.Take{}, fmt.Errorf("%w: the run began with the data of the skill; a take needs one that begins with none", ErrInvalid)
	case strings.HasPrefix(t.Stopped, "the owner's"):
		return takes.Take{}, fmt.Errorf("%w: the run waits for the owner's answer", ErrInvalid)
	}
	out := takes.Take{Format: takes.Format, Ref: t.Ref, On: s.now().Format(time.DateOnly), Params: t.Params, Now: t.Now, StoppedBefore: stoppedCall(t.Stopped), Returns: t.Returns, Calls: []takes.Call{}}
	set := map[string]json.RawMessage{}
	for _, c := range t.Calls {
		if takes.Local(c.Name) {
			continue
		}
		if c.Kind == tapeCall && c.Name == "settings.get" {
			var args []string
			if json.Unmarshal(c.Args, &args) == nil && len(args) == 1 && len(c.Result) > 0 && string(c.Result) != "null" {
				set[args[0]] = c.Result
			}
			continue
		}
		to := takes.Call{Kind: c.Kind, Name: c.Name, Args: c.Args, Result: c.Result}
		if c.Error != nil {
			to.Error, _ = json.Marshal(c.Error)
		}
		out.Calls = append(out.Calls, to)
	}
	if len(set) > 0 {
		out.Settings, _ = json.Marshal(set)
	}
	slug, _, err := ParseRef(t.Ref)
	if err != nil {
		return takes.Take{}, ErrStorage
	}
	if b, ok := s.binding(ctx, slug); ok && s.deps.AppNow != nil {
		app, err := s.deps.AppNow(ctx, b.Package)
		if err != nil {
			return takes.Take{}, err
		}
		out.App = &app
	}
	return out, nil
}

// stoppedCall is the call a dry run stopped before, without the step it was in.
func stoppedCall(where string) string {
	call, _, _ := strings.Cut(where, " ")
	return call
}
