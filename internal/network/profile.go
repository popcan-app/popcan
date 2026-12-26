package network

import (
	"context"
	"slices"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/routing"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/traffic"
)

// ForgetProfile drops the exits, the traffic choices, the pins and the rules of the copies in a removed profile. A rule goes as a
// whole: without its app it would hold for more than the owner chose.
func (s *Service) ForgetProfile(ctx context.Context, user int) error {
	if user <= 0 {
		return nil
	}
	of := func(target string) bool {
		_, u, ok := deviceapi.ParseAppTarget(target)
		return ok && u == user
	}
	exits, err := s.AppExits(ctx)
	if err != nil {
		return err
	}
	for target := range exits {
		if !of(target) {
			continue
		}
		if err := s.q.DeleteAppExit(ctx, db.DeleteAppExitParams{Device: fleet.PhoneID, Package: target}); err != nil {
			return err
		}
	}
	for _, w := range s.Pol.Windows() {
		if of(w.Package) {
			_ = s.Pol.Close(w.ID)
		}
	}
	for _, p := range s.Pol.List() {
		if !of(p.Package) {
			continue
		}
		if err := s.q.DeleteTrafficPolicy(ctx, db.DeleteTrafficPolicyParams{Device: fleet.PhoneID, Package: p.Package}); err != nil {
			return err
		}
		if err := s.Pol.Set(traffic.AppPolicy{Package: p.Package, Mode: traffic.Inherit}); err != nil {
			return err
		}
	}
	s.Pins.ForgetApps(of)
	if err := s.dropRules(ctx, func(r routing.Rule) bool {
		return slices.ContainsFunc(r.Conditions, func(c routing.Condition) bool { return c.Kind == "app" && of(c.Value) })
	}); err != nil {
		return err
	}
	s.changed()
	return nil
}

func (s *Service) dropRules(ctx context.Context, gone func(routing.Rule) bool) error {
	s.np.rulesMu.Lock()
	defer s.np.rulesMu.Unlock()
	r, err := s.storedRules(ctx)
	if err != nil {
		return err
	}
	n := len(r.Rules)
	if r.Rules = slices.DeleteFunc(r.Rules, gone); len(r.Rules) == n {
		return nil
	}
	version, err := getJSON(ctx, s.q, "rulesVersion", int64(0))
	if err != nil {
		return err
	}
	if err := s.putJSON(ctx, "rules", r); err != nil {
		return err
	}
	return s.putJSON(ctx, "rulesVersion", version+1)
}
