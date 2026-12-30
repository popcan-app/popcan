package check

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/takes"
)

const (
	maxTexts  = 200
	maxSets   = 60
	maxSearch = 30 * time.Second
)

var ErrMattered = errors.New("check: a replaced text mattered to the code")

// Mattered is a run that went another way over the cleaned answers. The author keeps one of the texts and tries again.
type Mattered struct {
	Why   string
	Texts []string
}

func (e *Mattered) Error() string { return ErrMattered.Error() + ": " + e.Why }

func (e *Mattered) Unwrap() error { return ErrMattered }

// MakeTake turns a real run into a take: cleaned, followed by the code, held against what the run returned, and replayed. Stand-ins
// are random, and code that compares numbers or days can like some and not others, so more than one set is tried.
// Take t with what the run really returned; stayed are the texts and numbers a person should read before they are public.
func MakeTake(ctx context.Context, s Skills, c *takes.Cleaner, files scripthost.Files, t takes.Take) (made takes.Take, stayed []string, err error) {
	began := time.Now()
	var first error
	for range maxSets {
		back := c.Save()
		made, stayed, err = makeOnce(ctx, s, c, files, t)
		if err == nil {
			return made, stayed, nil
		}
		back()
		if first == nil {
			first = err
		}
		if !errors.Is(err, ErrMattered) || ctx.Err() != nil || time.Since(began) > maxSearch {
			break
		}
	}
	if ctx.Err() != nil {
		return takes.Take{}, nil, ctx.Err()
	}
	return takes.Take{}, nil, first
}

func makeOnce(ctx context.Context, s Skills, c *takes.Cleaner, files scripthost.Files, t takes.Take) (made takes.Take, stayed []string, err error) {
	clean, stayed, err := c.Clean(t)
	if err != nil {
		return takes.Take{}, nil, err
	}
	res, made := s.PlayTake(ctx, files, clean, takes.Follow)
	if err := ctx.Err(); err != nil {
		return takes.Take{}, nil, err
	}
	if !res.OK {
		why := res.Diverged
		if why == "" {
			why = res.Error
		}
		return takes.Take{}, nil, &Mattered{Why: why, Texts: textsOf(t, max(0, res.Calls-1), res.Calls)}
	}
	if t.StoppedBefore == "" && !c.SameShape(t.Returns, made.Returns) {
		return takes.Take{}, nil, &Mattered{Why: "it returns something of another shape", Texts: textsOf(t, 0, res.Calls)}
	}
	if res, _ := s.PlayTake(ctx, files, made, takes.Loose); !res.OK {
		return takes.Take{}, nil, fmt.Errorf("check: the take does not replay: %s%s", res.Diverged, res.Error)
	}
	if b, err := json.Marshal(made); err != nil || len(b) > takes.MaxBytes {
		return takes.Take{}, nil, fmt.Errorf("%w: at most %d KiB", takes.ErrTake, takes.MaxBytes>>10)
	}
	return made, stayed, nil
}

// textsOf are the texts the run began with and those of the answers from one call to another, as they really were.
func textsOf(t takes.Take, from, to int) []string {
	out, n := []string{}, 0
	add := func(raw json.RawMessage) {
		for _, l := range takes.Leaves(raw) {
			if len(out) < maxTexts && !slices.Contains(out, l) {
				out = append(out, l)
			}
		}
	}
	add(t.Params)
	add(t.Settings)
	for _, call := range t.Calls {
		if call.Kind == "call" && takes.Local(call.Name) {
			continue
		}
		if n >= from && n < to {
			add(call.Result)
		}
		n++
	}
	return out
}
