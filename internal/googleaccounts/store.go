package googleaccounts

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/agreements"
	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/deviceapi"
)

const (
	selectWait = 110 * time.Second
	maxAgain   = 2
)

var errNoStore = errors.New("googleaccounts: the store is not running")

// choice is a way into Google the owner chose and still has to confirm on the display.
type choice struct {
	p      deviceapi.StoreSelect
	action string
	tries  int
	asked  time.Time
}

// StoreAccess is how Popcan Store speaks to Google.
type StoreAccess struct {
	Mode     string   `json:"mode" enum:"none,anonymous,microg,manual"`
	Account  string   `json:"account,omitempty"`
	Accounts []string `json:"accounts" doc:"Google accounts of the phone that can be chosen for microg"`
	SignIn   *SignIn  `json:"signIn,omitempty" doc:"A page that waits for the owner on a display of its own"`
	Failed   string   `json:"failed,omitempty" doc:"Why the last sign-in did not work, as a code"`
}

func (s *Service) storeRuns(ctx context.Context) error {
	if s.o.Store == nil || s.o.Store(ctx) != nil {
		return errNoStore
	}
	return nil
}

// mayStay says whether the open sign-in still has the owner's word.
func (s *Service) mayStay(ctx context.Context) error {
	s.mu.Lock()
	c := s.store
	s.mu.Unlock()
	if c == nil {
		return s.o.Allowed(ctx)
	}
	return s.mayChoose(ctx, c.p.Mode)
}

func (s *Service) mayChoose(ctx context.Context, mode string) error {
	if err := s.storeRuns(ctx); err != nil {
		return err
	}
	if mode == deviceapi.StoreMicroG {
		return s.o.Allowed(ctx)
	}
	return nil
}

func (s *Service) Access(ctx context.Context) (StoreAccess, error) {
	s.work.Lock()
	defer s.work.Unlock()
	if err := s.storeRuns(ctx); err != nil {
		return StoreAccess{}, err
	}
	s.sweep(ctx)
	s.follow(ctx)
	return s.access(ctx)
}

func (s *Service) access(ctx context.Context) (StoreAccess, error) {
	st, err := s.auth(ctx)
	if err != nil {
		return StoreAccess{}, err
	}
	s.mu.Lock()
	failed := s.failed
	s.mu.Unlock()
	return StoreAccess{Mode: st.Mode, Account: st.Account, Accounts: st.Accounts, SignIn: s.current(true), Failed: failed}, nil
}

func (s *Service) auth(ctx context.Context) (deviceapi.StoreAuth, error) {
	var st deviceapi.StoreAuth
	err := s.do(ctx, func(ctx context.Context, c *deviceapi.Client) error {
		var err error
		st, err = c.StoreAuth(ctx)
		return err
	})
	return st, err
}

// choose asks the store, which may have to ask Google and so has a connection of its own.
func (s *Service) choose(ctx context.Context, p deviceapi.StoreSelect) (deviceapi.StoreSelected, error) {
	ctx, cancel := context.WithTimeout(ctx, selectWait)
	defer cancel()
	var out deviceapi.StoreSelected
	err := s.o.Phone.Apart(ctx, func(c *deviceapi.Client) error {
		var err error
		out, err = c.StoreSelect(ctx, p)
		return err
	})
	return out, err
}

// Choose changes how the store speaks to Google. What needs the owner's eyes opens on a private display, made before the
// store is asked, so that its page is never anywhere else.
func (s *Service) Choose(ctx context.Context, mode, account string) (StoreAccess, error) {
	s.work.Lock()
	defer s.work.Unlock()
	if err := s.mayChoose(ctx, mode); err != nil {
		return StoreAccess{}, err
	}
	s.end(ctx)
	c := &choice{p: deviceapi.StoreSelect{Mode: mode, Account: account, SignIn: mode == deviceapi.StoreManual}}
	after := context.WithoutCancel(ctx)
	if mode == deviceapi.StoreMicroG || mode == deviceapi.StoreManual {
		in, err := s.place(ctx, c)
		if err != nil {
			return StoreAccess{}, err
		}
		c.p.Display = in.Display
	}
	got, err := s.choose(ctx, c.p)
	if err == nil {
		err = s.mayChoose(ctx, mode)
	}
	if code := deviceapi.Code(err); code != "" && code != "unsupported" && code != "rejected" {
		s.settle(after, code)
		return s.access(ctx)
	}
	if err != nil {
		s.end(after)
		return StoreAccess{}, err
	}
	s.mu.Lock()
	c.action, c.asked, s.failed = got.Action, s.o.Now(), ""
	s.mu.Unlock()
	if got.Action == "" {
		s.settle(after, "")
	}
	return s.access(ctx)
}

// settle closes the sign-in of the store and remembers how it ended.
func (s *Service) settle(ctx context.Context, failed string) {
	s.end(ctx)
	s.mu.Lock()
	s.failed = failed
	s.mu.Unlock()
	if failed == "" && s.o.Chosen != nil {
		s.o.Chosen()
	}
}

// follow finishes a sign-in of the store once the owner did their part.
func (s *Service) follow(ctx context.Context) {
	s.mu.Lock()
	c, open := s.store, s.open
	s.mu.Unlock()
	if c == nil || open == nil {
		return
	}
	switch c.action {
	case deviceapi.StoreSignIn:
		st, err := s.auth(ctx)
		if err != nil {
			return
		}
		switch st.SignIn {
		case deviceapi.SignInDone:
			s.settle(ctx, "")
		case deviceapi.SignInFailed:
			s.settle(ctx, orCode(st.Error, "sign_in_failed"))
		case deviceapi.SignInIdle:
			if st.Mode == deviceapi.StoreManual {
				s.settle(ctx, "")
			} else {
				s.settle(ctx, "sign_in_failed")
			}
		}
	case deviceapi.StoreConsent:
		if s.answering(ctx, open.Display) || s.o.Now().Sub(c.asked) < 2*time.Second {
			return
		}
		if c.tries++; c.tries > maxAgain {
			s.settle(ctx, "consent_required")
			return
		}
		got, err := s.choose(ctx, c.p)
		switch {
		case err != nil:
			s.settle(ctx, orCode(deviceapi.Code(err), "timeout"))
		case got.Action == "":
			s.settle(ctx, "")
		default:
			s.mu.Lock()
			c.action, c.asked = got.Action, s.o.Now()
			s.mu.Unlock()
		}
	}
}

func orCode(code, other string) string {
	if code == "" {
		return other
	}
	return code
}

// answering says whether microG's question is still on the display.
func (s *Service) answering(ctx context.Context, display int) bool {
	var tasks []deviceapi.Task
	err := s.do(ctx, func(ctx context.Context, c *deviceapi.Client) error {
		var err error
		tasks, err = c.Tasks(ctx, &display)
		return err
	})
	return err != nil || slices.ContainsFunc(tasks, func(t deviceapi.Task) bool {
		return t.Display == display && (t.Package == deviceapi.PackageGoogleServices || strings.HasPrefix(t.Top, deviceapi.PackageGoogleServices+"/"))
	})
}

// registerStore adds the store's way into Google. Like the accounts it is the owner's alone and its addresses stay in bodies.
func registerStore(s *api.Server, g *Service) {
	const path = "/api/v1/device/store-access"
	op := func(id, method, summary string) huma.Operation {
		return huma.Operation{OperationID: id, Method: method, Path: path, Summary: summary, Tags: []string{"Devices"}}
	}
	answer := func(a StoreAccess, err error) (*struct{ Body StoreAccess }, error) {
		if err != nil {
			return nil, apiErr(err)
		}
		return &struct{ Body StoreAccess }{a}, nil
	}
	api.Register(s, op("store-access-get", http.MethodGet, "How Popcan Store speaks to Google (owner only)"),
		func(ctx context.Context, _ *struct{}) (*struct{ Body StoreAccess }, error) {
			if _, err := agreements.Owner(ctx); err != nil {
				return nil, err
			}
			return answer(g.Access(ctx))
		})
	api.Register(s, op("store-access-set", http.MethodPost, "Choose how Popcan Store speaks to Google; a page it needs opens on a display only the owner sees (owner only)"),
		func(ctx context.Context, in *struct {
			Body struct {
				Mode    string `json:"mode" enum:"none,anonymous,microg,manual" doc:"Without Google, with an anonymous account, with a Google account of the phone, or with the store's own sign-in"`
				Account string `json:"account,omitempty" maxLength:"320" doc:"Which Google account of the phone, for microg"`
			}
		},
		) (*struct{ Body StoreAccess }, error) {
			if _, err := agreements.Owner(ctx); err != nil {
				return nil, err
			}
			return answer(g.Choose(ctx, in.Body.Mode, in.Body.Account))
		})
	api.Register(s, huma.Operation{OperationID: "store-access-sign-in-end", Method: http.MethodDelete, Path: path + "/sign-in", Summary: "Close the page the store opened for a sign-in (owner only)", Tags: []string{"Devices"}},
		func(ctx context.Context, _ *struct{}) (*struct{}, error) {
			if _, err := agreements.Owner(ctx); err != nil {
				return nil, err
			}
			g.End(ctx)
			return &struct{}{}, nil
		})
}
