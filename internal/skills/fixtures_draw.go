package skills

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"time"

	"github.com/popcan-app/popcan/internal/agentdata"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/widgetdef"
	"github.com/popcan-app/popcan/internal/widgets"
)

const (
	MaxFixtureBytes = 256 << 10
	maxFixtureSQL   = 50
	maxDrawnWidgets = 4
)

// Fixture is what a module is drawn with when nothing live may run: the values its sources answer, settings, and
// statements that fill a scratch copy of its databases. It is the shape of fixture.json of the examples and of
// testWidget's options.
type Fixture struct {
	Config  json.RawMessage            `json:"config,omitempty"`
	Sources map[string]json.RawMessage `json:"sources,omitempty"`
	Clock   *Clock                     `json:"clock,omitempty"`
	Weather json.RawMessage            `json:"weather,omitempty"`
	SQL     []string                   `json:"sql,omitempty" doc:"Statements run in order on a scratch copy of the module's first database"`
}

// DrawnWidget is one widget of a module drawn from a fixture, in every size it declares, as the kit draws it.
type DrawnWidget struct {
	Name  string                                `json:"name"`
	Title string                                `json:"title"`
	Sizes map[string]widgetdef.WidgetDefinition `json:"sizes"`
}

// ParseFixture reads a fixture an agent or an example gives.
func ParseFixture(raw json.RawMessage) (Fixture, error) {
	var fx Fixture
	if len(raw) == 0 || string(raw) == "null" {
		return fx, nil
	}
	if len(raw) > MaxFixtureBytes {
		return Fixture{}, fmt.Errorf("%w: a fixture is at most %d KiB", ErrInvalid, MaxFixtureBytes>>10)
	}
	if err := json.Unmarshal(raw, &fx); err != nil {
		return Fixture{}, fmt.Errorf("%w: fixture: %w", ErrInvalid, err)
	}
	if len(fx.SQL) > maxFixtureSQL {
		return Fixture{}, fmt.Errorf("%w: a fixture runs at most %d statements", ErrInvalid, maxFixtureSQL)
	}
	if len(fx.Config) > 0 && string(fx.Config) != "null" {
		var c map[string]json.RawMessage
		if json.Unmarshal(fx.Config, &c) != nil || len(fx.Config) > maxConfig {
			return Fixture{}, fmt.Errorf("%w: a fixture's config is an object of at most %d KiB", ErrInvalid, maxConfig>>10)
		}
	}
	return fx, nil
}

// DrawFixture describes a module and draws each of its widgets from the fixture alone: no source runs, nothing is
// fetched, and the databases are scratch ones that go away with the call. Views run as on the server, pure and within
// the limits of a view, one after another.
func (s *Service) DrawFixture(ctx context.Context, slug string, files scripthost.Files, fx Fixture) ([]DrawnWidget, error) {
	meta, fns, err := s.Check(ctx, files)
	if err != nil {
		return nil, err
	}
	dir, err := os.MkdirTemp("", "popcan-fixture-")
	if err != nil {
		return nil, ErrStorage
	}
	defer func() { _ = os.RemoveAll(dir) }()
	st := agentdata.New(dir, s.now)
	defer func() { _ = st.Close() }()
	owner := agentdata.Owner{Kind: "skill", ID: slug}
	for _, d := range meta.Databases {
		if _, err := st.Migrate(ctx, owner, d.File, d.Migrations); err != nil {
			return nil, fmt.Errorf("%w: database %s: %w", ErrInvalid, d.File, toolErr(err))
		}
	}
	if len(fx.SQL) > 0 {
		if len(meta.Databases) == 0 {
			return nil, fmt.Errorf("%w: the fixture has statements and the module no database", ErrInvalid)
		}
		file := meta.Databases[0].File
		for i, q := range fx.SQL {
			if _, err := st.Exec(ctx, owner, file, q, nil, agentdata.ModeWrite); err != nil {
				return nil, fmt.Errorf("%w: statement %d of the fixture: %w", ErrInvalid, i+1, toolErr(err))
			}
		}
	}
	data := (&skillData{st: st, owner: owner, granted: []string{"db"}}).viewModule()
	var out []DrawnWidget
	for _, f := range fns {
		if f.View == nil || f.View.Kind != scripthost.ViewWidget {
			continue
		}
		if len(out) == maxDrawnWidgets {
			break
		}
		w, err := s.drawFixture(ctx, slug, files, f, data, fx)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", f.Name, err)
		}
		out = append(out, w)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("%w: the module draws no widget", ErrInvalid)
	}
	return out, nil
}

func (s *Service) drawFixture(ctx context.Context, slug string, files scripthost.Files, f scripthost.FnSpec, data scripthost.Module, fx Fixture) (DrawnWidget, error) {
	params := struct {
		Config  json.RawMessage            `json:"config,omitempty"`
		Clock   *Clock                     `json:"clock,omitempty"`
		Weather json.RawMessage            `json:"weather,omitempty"`
		Sources map[string]json.RawMessage `json:"sources,omitempty"`
	}{Config: fx.Config, Sources: fx.Sources}
	if f.View.Clock > 0 {
		params.Clock = fx.Clock
		if params.Clock == nil {
			params.Clock = ClockAt(s.now().UTC().Truncate(time.Minute))
		}
	}
	if f.View.Weather {
		params.Weather = fx.Weather
		if len(params.Weather) == 0 {
			params.Weather = json.RawMessage("null")
		}
	}
	in, err := json.Marshal(params)
	if err != nil {
		return DrawnWidget{}, ErrStorage
	}
	lim := s.limits
	lim.Timeout, lim.MaxHostCalls, lim.MaxValueBytes = ViewTimeout, maxViewCalls, maxViewBytes
	raw, err := s.host.Call(ctx, files, "index.ts", f.Name, in, false, scripthost.Env{
		Modules: map[string]scripthost.Module{"db": data}, Granted: []string{"db", "widgets"}, Now: s.now, Limits: lim, Slug: slug,
	})
	if err != nil {
		return DrawnWidget{}, err
	}
	var list []struct {
		Size       string          `json:"size"`
		Definition json.RawMessage `json:"definition"`
	}
	if err := json.Unmarshal(raw, &list); err != nil {
		return DrawnWidget{}, fmt.Errorf("%w: the widget answered no sizes", ErrInvalid)
	}
	out := DrawnWidget{Name: f.Name, Sizes: map[string]widgetdef.WidgetDefinition{}}
	for _, d := range list {
		if !slices.Contains(f.View.Sizes, d.Size) {
			return DrawnWidget{}, fmt.Errorf("%w: the widget answered size %s it does not declare", ErrInvalid, truncate(d.Size, 8))
		}
		var def widgets.Definition
		if err := widgetdef.Decode(d.Definition, &def); err != nil {
			return DrawnWidget{}, fmt.Errorf("size %s: %w", d.Size, err)
		}
		v, err := def.View()
		if err != nil {
			return DrawnWidget{}, fmt.Errorf("size %s: %w", d.Size, err)
		}
		v.Size = d.Size
		out.Title = def.Title
		out.Sizes[d.Size] = v
	}
	if len(out.Sizes) != len(f.View.Sizes) {
		return DrawnWidget{}, fmt.Errorf("%w: the widget answered %d sizes and declares %d", ErrInvalid, len(out.Sizes), len(f.View.Sizes))
	}
	return out, nil
}
