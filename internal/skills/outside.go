package skills

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/popcan-app/popcan/internal/scripthost"
)

const (
	// CallerService is a program that holds the key of one service.
	CallerService = "service"
	// CallerVisitor is a stranger on a shared page.
	CallerVisitor = "visitor"

	riskSignsIn = "signsIn"
)

// ErrNewRights stops a listed function that may do more now than the owner accepted for the list.
var ErrNewRights = errors.New("skills: the function may do more now than the owner accepted here")

// Outside says whether callers of this kind have only the functions on their list.
func Outside(kind string) bool { return kind == CallerService || kind == CallerVisitor }

// FunctionRights are what a function may do, as the owner accepted it for a caller from outside.
type FunctionRights struct {
	Needs   []string `json:"needs" maxItems:"64"`
	Hosts   []string `json:"hosts" maxItems:"64"`
	Risk    []string `json:"risk" maxItems:"8"`
	Mutates bool     `json:"mutates"`
}

// Beyond names what now has and r does not.
func (r FunctionRights) Beyond(now FunctionRights) []string {
	out := slices.Concat(minus(now.Needs, r.Needs), minus(now.Hosts, r.Hosts), minus(now.Risk, r.Risk))
	if now.Mutates && !r.Mutates {
		out = append(out, "mutates")
	}
	return out
}

// Rights are what the granted function may do now.
func (g Grant) Rights() FunctionRights {
	return FunctionRights{Needs: sortedSet(g.Needs), Hosts: sortedSet(g.Hosts), Risk: sortedSet(g.Function.Risk), Mutates: g.Function.Mutates}
}

// NeverOutside says whether no caller from outside may have a need, whatever the owner accepts: it reads one-time codes or opens a shell.
func NeverOutside(need string) bool {
	return need == "codes" || need == "notifications" || need == "devices.shell" || strings.HasPrefix(need, "stash.otp:")
}

func (c Caller) listed(slug, name string) bool {
	_, ok := c.List[slug+"#"+name]
	return ok || !Outside(c.Kind)
}

func (c Caller) accepts(slug string, g Grant) error {
	if !Outside(c.Kind) {
		return nil
	}
	if i := slices.IndexFunc(g.Needs, NeverOutside); i >= 0 {
		return fmt.Errorf("%w: needs %s", ErrDenied, g.Needs[i])
	}
	if more := c.List[slug+"#"+g.Function.Name].Beyond(g.Rights()); len(more) > 0 {
		return fmt.Errorf("%w: %s", ErrNewRights, strings.Join(more, ", "))
	}
	return nil
}

// Offer is the approved function a list may name, with what it may do now.
func (s *Service) Offer(ctx context.Context, ref string) (Grant, error) {
	slug, name, err := ParseRef(ref)
	if err != nil {
		return Grant{}, err
	}
	g, err := s.Authorize(ctx, Caller{Kind: "offer", Allow: func(need string) bool { return !NeverOutside(need) }}, slug, name)
	if err == nil && g.Function.Source != nil {
		return Grant{}, fmt.Errorf("%w: %s is a source, which Popcan runs by itself", ErrInvalid, name)
	}
	return g, err
}

// closeSignIn keeps a run for a caller from outside from signing in unless its function says that it does.
func closeSignIn(m scripthost.Module) scripthost.Module {
	for name, f := range m {
		f.Call = func(context.Context, []any) (any, error) {
			return nil, askErr(`signing in for this caller needs the risk "signsIn" on the function`)
		}
		m[name] = f
	}
	return m
}
