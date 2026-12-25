package signals

import "testing"

func TestAMainAppsCodeIsNotForAWorkInItsCopy(t *testing.T) {
	t.Parallel()
	inCopy := candidate{apps: []string{"com.example.shop@10"}}
	for name, c := range map[string]struct {
		r    rec
		want bool
	}{
		"the copy's own":                    {rec{channel: ChannelNotification, app: "com.example.shop@10", told: true}, true},
		"the main app's":                    {rec{channel: ChannelNotification, app: "com.example.shop", told: true}, false},
		"another copy's":                    {rec{channel: ChannelNotification, app: "com.example.shop@11", told: true}, false},
		"a phone that does not tell copies": {rec{channel: ChannelNotification, app: "com.example.shop"}, true},
	} {
		if got := eligible(inCopy, c.r); got != c.want {
			t.Errorf("%s: %v", name, got)
		}
	}
}
