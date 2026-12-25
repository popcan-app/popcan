package tasks

import (
	"context"
	"errors"
	"strings"

	"github.com/popcan-app/popcan/internal/auth"
	"github.com/popcan-app/popcan/internal/deviceapi"
)

// ForgetProfile deletes the hooks on copies in a removed profile and turns off what else worked there. A hook a skill
// declares is turned off too: deleted, it would come back with the skill.
func (s *Service) ForgetProfile(ctx context.Context, user int) error {
	if user <= 0 {
		return nil
	}
	list, err := s.List(ctx)
	if err != nil {
		return err
	}
	var failed []error
	for _, t := range list {
		hooked := false
		if t.Hook != nil {
			_, u, ok := deviceapi.ParseAppTarget(t.Hook.App)
			hooked = ok && u == user
		}
		switch {
		case hooked && !strings.HasPrefix(t.Source, SourceSkill):
			err = s.Delete(ctx, t.ID)
		case t.Enabled && (hooked || t.Profile == user):
			_, err = s.SetEnabled(ctx, auth.Principal{Kind: "owner"}, t.ID, false)
		default:
			continue
		}
		if err != nil && !errors.Is(err, ErrNotFound) {
			failed = append(failed, err)
		}
	}
	return errors.Join(failed...)
}
