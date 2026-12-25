package app

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
)

func TestThePhoneIsToldWhoReadsItsScreen(t *testing.T) {
	for _, tc := range []struct {
		reading, panel string
		modes          bool
		want           string
	}{
		{"", "off", true, "hidden"},
		{"", "on", true, "hidden"},
		{"visible", "off", true, "visible"},
		{"off", "on", true, "off"},
		{"", "on", false, "off"},
		{"visible", "off", false, "device"},
	} {
		features := []string{deviceapi.FeatureA11yMode, deviceapi.FeatureAgentCalls}
		if tc.modes {
			features = append(features, deviceapi.FeatureReadingModes)
		}
		ad, y, dev, _ := keptPhone(t, features...)
		var told string
		dev.Handle("a11y.set", func(c *deviceapitest.Call) (any, error) {
			var p struct {
				Mode string `json:"mode"`
			}
			err := json.Unmarshal(c.Params, &p)
			told = p.Mode
			return deviceapi.A11yState{Mode: p.Mode}, err
		})
		if tc.reading != "" {
			if err := y.s.Set(t.Context(), "a11y.reading", tc.reading); err != nil {
				t.Fatal(err)
			}
		}
		if err := y.s.Set(t.Context(), "a11y.mode", tc.panel); err != nil {
			t.Fatal(err)
		}
		if _, err := ad.Apps(t.Context(), 0); err != nil || told != tc.want {
			t.Errorf("reading %q, panel %s, a phone that knows the modes %v: told %q, want %q (%v)", tc.reading, tc.panel, tc.modes, told, tc.want, err)
		}
	}
}

func TestAnOlderPhoneRefusesAgentsWhileReadingIsOff(t *testing.T) {
	ad, y, _, log := keptPhone(t, deviceapi.FeatureA11yMode, deviceapi.FeatureAgentCalls)
	if err := y.s.Set(t.Context(), "a11y.reading", "off"); err != nil {
		t.Fatal(err)
	}
	if _, err := ad.UITree(t.Context(), 0); !errors.Is(err, agenttools.ErrDenied) {
		t.Fatal(err)
	}
	if slices.ContainsFunc(log.take(), func(c phoneCall) bool { return c.method == "ui.tree" }) {
		t.Fatal("the screen was read")
	}
}

func TestReadingOffIsSaidToAgentsAndTheOwner(t *testing.T) {
	ad, _, dev, _ := keptPhone(t, deviceapi.FeatureA11yMode, deviceapi.FeatureAgentCalls, deviceapi.FeatureReadingModes)
	refuse := func(*deviceapitest.Call) (any, error) { return nil, &deviceapi.Error{Code: "reading_off"} }
	dev.Handle("ui.tree", refuse)
	if _, err := ad.UITree(t.Context(), 0); !errors.Is(err, agenttools.ErrReadingOff) || !errors.Is(err, agenttools.ErrDenied) {
		t.Fatal(err)
	}
	if err := phoneErr(&deviceapi.Error{Code: "reading_off"}); err == nil || !strings.Contains(err.Error(), "reading the screen is off") {
		t.Fatalf("a sign-in: %v", err)
	}
	if err := phoneErr(&deviceapi.Error{Code: "excluded"}); err == nil || !strings.Contains(err.Error(), "not to be read") {
		t.Fatalf("a sign-in in a kept app: %v", err)
	}
	e := newSignInEnv(t)
	e.dev.Handle("ui.tree", refuse)
	if code, body := e.ask(e.owner, http.MethodGet, "/api/v1/device/ui", ""); code != http.StatusForbidden || !strings.Contains(body, "reading the screen is off") {
		t.Fatalf("the owner: %d", code)
	}
}
