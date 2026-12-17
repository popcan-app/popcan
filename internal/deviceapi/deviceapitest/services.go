package deviceapitest

import (
	"slices"
	"strings"

	"github.com/popcan-app/popcan/internal/deviceapi"
)

const SignInComponent = deviceapi.PackageGoogleServices + "/org.microg.gms.auth.login.LoginActivity"

type ServicesState struct {
	MicroG     bool
	Store      bool
	Push       string
	Accounts   []string
	Configured int
}

func (s *Server) servicesState() deviceapi.ServicesState {
	out := deviceapi.ServicesState{MicroG: s.st.Services.MicroG, Store: s.st.Services.Store, Push: "off", Versions: map[string]string{
		deviceapi.PackageGoogleServices: "0.3.18.252432-r2", deviceapi.PackagePlayStandIn: "0.3.18.40226-r2", deviceapi.PackageStore: "0.1.0",
	}}
	if out.MicroG {
		out.Push = "real"
		if s.st.Services.Push != "" {
			out.Push = s.st.Services.Push
		}
	}
	return out
}

func (s *Server) googleAccounts() map[string]any {
	out := []map[string]string{}
	for _, e := range s.st.Services.Accounts {
		out = append(out, map[string]string{"email": e})
	}
	return map[string]any{"accounts": out}
}

func (s *Server) serviceHandlers() {
	unsupported := func() error { return &deviceapi.Error{Code: "unsupported"} }
	gate := func(feature string, f func(c *Call) (any, error)) Handler {
		return func(c *Call) (any, error) {
			s.mu.Lock()
			defer s.mu.Unlock()
			if !slices.Contains(s.st.Features, feature) {
				return nil, unsupported()
			}
			if feature == deviceapi.FeatureGoogleAccounts && !s.st.Services.MicroG {
				return nil, &deviceapi.Error{Code: "rejected"}
			}
			return f(c)
		}
	}
	s.handlers["services.state"] = gate(deviceapi.FeatureServices, func(*Call) (any, error) { return s.servicesState(), nil })
	s.handlers["services.configure"] = gate(deviceapi.FeatureServices, func(c *Call) (any, error) {
		var p deviceapi.ServicesConfigure
		if err := decode(c, &p); err != nil {
			return nil, err
		}
		if p.MicroG == nil && p.Store == nil {
			return nil, bad()
		}
		before := s.servicesState()
		if p.MicroG != nil {
			s.st.Services.MicroG = *p.MicroG
		}
		if p.Store != nil {
			s.st.Services.Store = *p.Store
		}
		s.st.Services.Configured++
		now := s.servicesState()
		if now.MicroG != before.MicroG || now.Store != before.Store {
			c.After(func() { s.Emit(deviceapi.EventServicesChanged, now) })
		}
		return now, nil
	})
	s.handlers["accounts.google.list"] = gate(deviceapi.FeatureGoogleAccounts, func(*Call) (any, error) { return s.googleAccounts(), nil })
	s.handlers["accounts.google.add"] = gate(deviceapi.FeatureGoogleAccounts, func(c *Call) (any, error) {
		var p struct {
			Display int `json:"display"`
		}
		if err := decode(c, &p); err != nil {
			return nil, err
		}
		if !slices.ContainsFunc(s.st.Displays, func(d deviceapi.Display) bool { return d.ID == p.Display }) {
			return nil, notFound()
		}
		if s.servicesState().Push == "off" {
			return nil, &deviceapi.Error{Code: "rejected"}
		}
		s.st.Tasks = append(s.st.Tasks, deviceapi.Task{TaskID: 900 + p.Display, Display: p.Display, Package: deviceapi.PackageGoogleServices, Top: SignInComponent})
		return deviceapi.GoogleSignIn{Display: p.Display, Component: SignInComponent}, nil
	})
	s.handlers["accounts.google.remove"] = gate(deviceapi.FeatureGoogleAccounts, func(c *Call) (any, error) {
		var p struct {
			Email string `json:"email"`
		}
		if err := decode(c, &p); err != nil {
			return nil, err
		}
		i := slices.IndexFunc(s.st.Services.Accounts, func(e string) bool { return strings.EqualFold(e, p.Email) })
		if i < 0 {
			return nil, notFound()
		}
		s.st.Services.Accounts = slices.Delete(s.st.Services.Accounts, i, i+1)
		return s.googleAccounts(), nil
	})
}
