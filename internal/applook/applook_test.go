package applook_test

import (
	"context"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/applook"
	"github.com/popcan-app/popcan/internal/assets"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
	"github.com/popcan-app/popcan/internal/store"
)

type fleet struct {
	devices map[string]*deviceapitest.Server
	order   []string
	calls   []string
}

func (f *fleet) Running(context.Context) []string { return f.order }

func (f *fleet) Do(ctx context.Context, id string, fn func(*deviceapi.Client) error) error {
	f.calls = append(f.calls, id)
	srv, ok := f.devices[id]
	if !ok {
		return deviceapi.ErrClosed
	}
	c, err := deviceapi.New(ctx, srv.Pipe(), deviceapi.Options{})
	if err != nil {
		return err
	}
	defer func() { _ = c.Close() }()
	return fn(c)
}

func device(colors bool, cols map[string]deviceapi.AppColors) *deviceapitest.Server {
	st := deviceapitest.Default()
	if colors {
		st.Features = append(st.Features, deviceapi.FeatureAppColors)
	}
	st.AppColors = cols
	return deviceapitest.New(st)
}

func setup(t *testing.T, f *fleet) (*applook.Service, *assets.Service, *time.Time) {
	t.Helper()
	st, err := store.Open(context.Background(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	now := time.Unix(1_800_000_000, 0)
	clock := func() time.Time { return now }
	a, err := assets.New(filepath.Join(t.TempDir(), "assets"), st.Q, clock)
	if err != nil {
		t.Fatal(err)
	}
	return applook.New(f, a, clock), a, &now
}

const notes = "com.example.notes"

func TestLookFromDeclaredColoursAndIcon(t *testing.T) {
	f := &fleet{devices: map[string]*deviceapitest.Server{
		"d1": device(true, map[string]deviceapi.AppColors{notes: {Primary: "#ffffff", Accent: "#0b6e4f"}}),
	}, order: []string{"d1"}}
	s, a, _ := setup(t, f)
	l, err := s.Look(t.Context(), "d1", notes)
	if err != nil || l.Color != "#0b6e4f" || l.From != "theme" {
		t.Fatalf("%+v %v", l, err)
	}
	id, ok := assets.ParseRef(l.Icon)
	if !ok {
		t.Fatalf("icon %q", l.Icon)
	}
	if got, err := a.Get(t.Context(), id); err != nil || got.Width != 48 {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestLookFallsBackToTheIconAndOtherDevices(t *testing.T) {
	bare := device(false, nil)
	bare.Update(func(st *deviceapitest.State) { st.Apps = nil })
	f := &fleet{devices: map[string]*deviceapitest.Server{"d1": bare, "d2": device(false, nil)}, order: []string{"d2", "d1"}}
	s, _, now := setup(t, f)
	l, err := s.Look(t.Context(), "d1", notes)
	if err != nil || l.From != "icon" || l.Color != "#a8efc8" {
		t.Fatalf("%+v %v", l, err)
	}
	if !slices.Equal(f.calls, []string{"d1", "d2"}) {
		t.Fatalf("calls %v", f.calls)
	}
	if _, err := s.Look(t.Context(), "", notes); err != nil || len(f.calls) != 2 {
		t.Fatalf("not cached: %v %v", f.calls, err)
	}
	*now = now.Add(2 * time.Hour)
	if _, err := s.Look(t.Context(), "", notes); err != nil || len(f.calls) != 3 {
		t.Fatalf("cache never expires: %v %v", f.calls, err)
	}
	if _, err := s.Look(t.Context(), "", "com.example.missing"); err == nil {
		t.Fatal("a missing app has a look")
	}
}

func TestLookRemembersAMissingAppBriefly(t *testing.T) {
	f := &fleet{devices: map[string]*deviceapitest.Server{"d2": device(false, nil)}, order: []string{"d2"}}
	s, _, now := setup(t, f)
	for range 2 {
		if _, err := s.Look(t.Context(), "d1", "com.example.missing"); err == nil {
			t.Fatal("a missing app has a look")
		}
	}
	if !slices.Equal(f.calls, []string{"d2"}) {
		t.Fatalf("a device that is not running was asked, or a failure was not kept: %v", f.calls)
	}
	*now = now.Add(2 * time.Minute)
	if _, err := s.Look(t.Context(), "", "com.example.missing"); err == nil || len(f.calls) != 2 {
		t.Fatalf("a failure is kept for too long: %v %v", f.calls, err)
	}
}

func TestLookWithoutDevices(t *testing.T) {
	s, _, _ := setup(t, &fleet{})
	if _, err := s.Look(t.Context(), "", notes); err == nil {
		t.Fatal("looked without a device")
	}
}

func TestPick(t *testing.T) {
	sw := func(c string, share float64) assets.Swatch { return assets.Swatch{Color: c, Share: share} }
	cases := []struct {
		name     string
		declared []string
		icon     []assets.Swatch
		color    string
		from     string
	}{
		{"primary first", []string{"#0b6e4f", "#e30613", ""}, []assets.Swatch{sw("#123456", 1)}, "#0b6e4f", "theme"},
		{"white primary skipped", []string{"#ffffff", "", "#e30613"}, nil, "#e30613", "theme"},
		{"grey theme, coloured icon", []string{"#f5f5f5", "#212121", ""}, []assets.Swatch{sw("#ffffff", 0.7), sw("#d81b60", 0.3)}, "#d81b60", "icon"},
		{"tiny icon cluster ignored", nil, []assets.Swatch{sw("#ffffff", 0.97), sw("#d81b60", 0.03)}, "#ffffff", "icon"},
		{"neutral theme kept over neutral icon", []string{"#212121"}, []assets.Swatch{sw("#ffffff", 1)}, "#212121", "theme"},
		{"bad values dropped", []string{"red", "#12345g", "#1234567"}, []assets.Swatch{sw("nope", 1)}, "", ""},
		{"nothing", nil, nil, "", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			color, from := applook.Pick(c.declared, c.icon)
			if color != c.color || from != c.from {
				t.Fatalf("got %s %s", color, from)
			}
		})
	}
}
