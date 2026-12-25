package signin

import (
	"context"
	"strconv"
)

// ForgetProfile ends what was given for the apps of a removed profile, whose number the phone may use again. The requests
// themselves stay, since what was typed stays hidden.
func (s *Service) ForgetProfile(ctx context.Context, user int) error {
	if user <= 0 {
		return nil
	}
	return s.d.Q.SignInForget(ctx, "%@"+strconv.Itoa(user))
}
