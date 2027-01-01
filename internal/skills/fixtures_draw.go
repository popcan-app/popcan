package skills

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"time"

	"github.com/popcan-app/popcan/internal/agentdata"
	"github.com/popcan-app/popcan/internal/pagedef"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/widgetdef"
	"github.com/popcan-app/popcan/internal/widgets"
)

const (
	MaxFixtureBytes = 256 << 10
	maxFixtureSQL   = 50
	maxDrawnWidgets = 4
	maxDrawnPages   = 4
	maxPageParams   = 8
	maxParamText    = 64
)

// fixtureSQLTime is how long all statements of a fixture may run together.
var fixtureSQLTime = 15 * time.Second

// Fixture is what a module is drawn with when nothing live may run: the values its sources answer, settings, and
// statements that fill a scratch copy of its databases. It is the shape of fixture.json of the examples and of
// testWidget's options.
type Fixture struct {
	Config  json.RawMessage              `json:"config,omitempty"`
	Sources map[string]json.RawMessage   `json:"sources,omitempty"`
	Clock   *Clock                       `json:"clock,omitempty"`
	Weather json.RawMessage              `json:"weather,omitempty"`
	State   widgetdef.States             `json:"state,omitempty" doc:"What the owner's taps made of the values read with useState, by key"`
	SQL     []string                     `json:"sql,omitempty" doc:"Statements run in order on a scratch copy of the module's first database"`
	Params  map[string]map[string]string `json:"params,omitempty" doc:"What each page is opened with, by the page's name"`
}

// DrawnWidget is one widget of a module drawn from a fixture, in every size it declares, as the kit draws it.
type DrawnWidget struct {
	Name  string                                `json:"name"`
	Title string                                `json:"title"`
	Sizes map[string]widgetdef.WidgetDefinition `json:"sizes"`
}

// DrawnPage is one page of a module drawn from a fixture, as the panel draws it.
type DrawnPage struct {
	Name  string       `json:"name"`
	Title string       `json:"title"`
	Page  pagedef.Page `json:"page"`
}

// Drawing is every widget and page of a module drawn from a fixture.
type Drawing struct {
	Widgets []DrawnWidget `json:"widgets"`
	Pages   []DrawnPage   `json:"pages"`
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
	if len(fx.Params) > maxDrawnPages {
		return Fixture{}, fmt.Errorf("%w: a fixture opens at most %d pages", ErrInvalid, maxDrawnPages)
	}
	for page, params := range fx.Params {
		if len(params) > maxPageParams {
			return Fixture{}, fmt.Errorf("%w: page %s: at most %d params", ErrInvalid, truncate(page, 64), maxPageParams)
		}
		for k, v := range params {
			if k == "" || len(k) > maxParamText || len(v) > maxParamText {
				return Fixture{}, fmt.Errorf("%w: page %s: a param and its value are 1 to %d characters", ErrInvalid, truncate(page, 64), maxParamText)
			}
		}
	}
	if len(fx.Config) > 0 && string(fx.Config) != "null" {
		var c map[string]json.RawMessage
		if json.Unmarshal(fx.Config, &c) != nil || len(fx.Config) > maxConfig {
			return Fixture{}, fmt.Errorf("%w: a fixture's config is an object of at most %d KiB", ErrInvalid, maxConfig>>10)
		}
	}
	return fx, nil
}

// DrawFixture describes a module and draws each of its widgets and pages from the fixture alone: no source runs,
// nothing is fetched, and the databases are scratch ones that go away with the call. Views run as on the server, pure
// and within the limits of a view, one after another.
func (s *Service) DrawFixture(ctx context.Context, slug string, files scripthost.Files, fx Fixture) (Drawing, error) {
	return s.drawFixtureIn(ctx, slug, files, fx, nil)
}

// drawFixtureIn takes a place of lane only while the views are drawn.
func (s *Service) drawFixtureIn(ctx context.Context, slug string, files scripthost.Files, fx Fixture, lane DrawLane) (Drawing, error) {
	meta, fns, err := s.Check(ctx, files)
	if err != nil {
		return Drawing{}, err
	}
	dir, err := s.scratch("popcan-fixture-")
	if err != nil {
		return Drawing{}, ErrStorage
	}
	defer func() { _ = os.RemoveAll(dir) }()
	st := agentdata.New(dir, s.now)
	defer func() { _ = st.Close() }()
	owner := agentdata.Owner{Kind: "skill", ID: slug}
	for _, d := range meta.Databases {
		if _, err := st.Migrate(ctx, owner, d.File, d.Migrations); err != nil {
			return Drawing{}, fmt.Errorf("%w: database %s: %w", ErrInvalid, d.File, toolErr(err))
		}
	}
	if err := fillFixture(ctx, st, owner, meta, fx); err != nil {
		return Drawing{}, err
	}
	var views []scripthost.FnSpec
	widgetsLeft, pagesLeft := maxDrawnWidgets, maxDrawnPages
	for _, f := range fns {
		switch {
		case f.View == nil:
		case f.View.Kind == scripthost.ViewWidget && widgetsLeft > 0:
			views, widgetsLeft = append(views, f), widgetsLeft-1
		case f.View.Kind == scripthost.ViewPage && pagesLeft > 0:
			views, pagesLeft = append(views, f), pagesLeft-1
		}
	}
	if len(views) == 0 {
		return Drawing{}, fmt.Errorf("%w: the module draws no widget and no page", ErrInvalid)
	}
	if lane != nil {
		if err := lane.Acquire(ctx); err != nil {
			return Drawing{}, err
		}
		defer lane.Release()
	}
	data := (&skillData{st: st, owner: owner, granted: []string{"db"}}).viewModule()
	out := Drawing{Widgets: []DrawnWidget{}, Pages: []DrawnPage{}}
	for _, f := range views {
		raw, err := s.callFixture(ctx, slug, files, f, data, fx)
		if err != nil {
			return Drawing{}, fmt.Errorf("%s: %w", f.Name, err)
		}
		if f.View.Kind == scripthost.ViewPage {
			p, err := drawnPage(slug, f, raw)
			if err != nil {
				return Drawing{}, fmt.Errorf("%s: %w", f.Name, err)
			}
			out.Pages = append(out.Pages, p)
			continue
		}
		w, err := drawnWidget(f, raw)
		if err != nil {
			return Drawing{}, fmt.Errorf("%s: %w", f.Name, err)
		}
		out.Widgets = append(out.Widgets, w)
	}
	return out, nil
}

func fillFixture(ctx context.Context, st *agentdata.Store, owner agentdata.Owner, meta Meta, fx Fixture) error {
	if len(fx.SQL) == 0 {
		return nil
	}
	if len(meta.Databases) == 0 {
		return fmt.Errorf("%w: the fixture has statements and the module no database", ErrInvalid)
	}
	ctx, cancel := context.WithTimeout(ctx, fixtureSQLTime)
	defer cancel()
	file := meta.Databases[0].File
	for i, q := range fx.SQL {
		if _, err := st.Exec(ctx, owner, file, q, nil, agentdata.ModeWrite); err != nil {
			if ctx.Err() != nil {
				return fmt.Errorf("%w: the fixture's statements ran past %s", ErrInvalid, fixtureSQLTime)
			}
			return fmt.Errorf("%w: statement %d of the fixture: %w", ErrInvalid, i+1, toolErr(err))
		}
	}
	return nil
}

func (s *Service) callFixture(ctx context.Context, slug string, files scripthost.Files, f scripthost.FnSpec, data scripthost.Module, fx Fixture) (json.RawMessage, error) {
	params := struct {
		Config  json.RawMessage            `json:"config,omitempty"`
		Clock   *Clock                     `json:"clock,omitempty"`
		Weather json.RawMessage            `json:"weather,omitempty"`
		Params  map[string]string          `json:"params,omitempty"`
		Sources map[string]json.RawMessage `json:"sources,omitempty"`
		State   widgetdef.States           `json:"state,omitempty"`
	}{State: fx.State, Config: fx.Config, Sources: fx.Sources}
	if f.View.Kind == scripthost.ViewPage {
		params.Params = fx.Params[f.Name]
	}
	if f.View.Clock > 0 {
		params.Clock = fx.Clock
		if params.Clock == nil {
			params.Clock = ClockAt(s.now().In(s.location(ctx)).Truncate(time.Minute))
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
		return nil, ErrStorage
	}
	lim := s.limits
	lim.Timeout, lim.MaxHostCalls, lim.MaxValueBytes = ViewTimeout, maxViewCalls, maxViewBytes
	raw, err := s.host.Call(ctx, files, "index.ts", f.Name, in, false, scripthost.Env{
		Modules: nameCalls(map[string]scripthost.Module{"db": data}, true), Granted: []string{"db", "widgets"}, Now: s.now, Limits: lim, Slug: slug,
	})
	if err != nil {
		return nil, err
	}
	if s.deps.Hide != nil {
		raw = s.deps.Hide(raw)
		if f.View.Kind == scripthost.ViewPage {
			raw = hideEscaped(raw, s.deps.Hide)
		}
	}
	return raw, nil
}

func drawnPage(slug string, f scripthost.FnSpec, raw json.RawMessage) (DrawnPage, error) {
	p, _, err := pagedef.Decode(raw, slug)
	if err != nil {
		return DrawnPage{}, err
	}
	shown, _, err := p.Show(slug, nil)
	if err != nil {
		return DrawnPage{}, err
	}
	return DrawnPage{Name: f.Name, Title: shown.Title, Page: shown}, nil
}

func drawnWidget(f scripthost.FnSpec, raw json.RawMessage) (DrawnWidget, error) {
	var list []struct {
		Size       string          `json:"size"`
		Definition json.RawMessage `json:"definition"`
		State      json.RawMessage `json:"state"`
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
		states, err := widgetdef.ParseStates(d.State)
		if err == nil {
			err = states.CheckStates(widgetdef.Actions(def.Face, def.Blocks))
		}
		if err != nil {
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
