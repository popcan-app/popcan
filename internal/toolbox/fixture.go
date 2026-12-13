package toolbox

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/traffic"
	"github.com/popcan-app/popcan/internal/traffic/sketch"
)

const (
	maxFixtureBytes  = 64 << 10
	maxFixtureString = 2000
	trafficFixture   = "fixtures/traffic.json"
)

var fixtureName = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,39}$`)

type fixtureTrim struct {
	items, lists, strs int
}

func (t *fixtureTrim) value(v any, depth int) any {
	if depth > 64 {
		return nil
	}
	switch x := v.(type) {
	case map[string]any:
		for k, e := range x {
			x[k] = t.value(e, depth+1)
		}
	case []any:
		if len(x) > t.items {
			x = x[:t.items]
			t.lists++
		}
		for i, e := range x {
			x[i] = t.value(e, depth+1)
		}
		return x
	case string:
		if len(x) > maxFixtureString {
			n := maxFixtureString
			for n > 0 && !utf8.RuneStart(x[n]) {
				n--
			}
			t.strs++
			return x[:n] + "…"
		}
	}
	return v
}

type trafficRecord struct {
	Method  string          `json:"method"`
	URL     string          `json:"url"`
	ReqBody *string         `json:"reqBody,omitempty"`
	Status  int             `json:"status"`
	Body    json.RawMessage `json:"body"`
}

func withTrafficRecord(current string, add []trafficRecord) (string, error) {
	var recs []trafficRecord
	if strings.TrimSpace(current) != "" {
		if err := json.Unmarshal([]byte(current), &recs); err != nil {
			return "", fmt.Errorf("%w: %s is not a list of { method, url, reqBody?, status, body }; fix it with skills_save first", ErrArgs, trafficFixture)
		}
	}
	old := len(recs)
	touched := map[int]bool{}
	for _, rec := range add {
		at := slices.IndexFunc(recs, func(r trafficRecord) bool { return r.same(rec) && sameBody(r.ReqBody, rec.ReqBody) })
		if at < 0 && rec.ReqBody != nil {
			at = slices.IndexFunc(recs[:old], func(r trafficRecord) bool { return r.same(rec) && r.ReqBody == nil })
			if at >= 0 && touched[at] {
				at = -1
			}
		}
		if at < 0 {
			recs, at = append(recs, rec), len(recs)
		}
		recs[at], touched[at] = rec, true
	}
	b, err := json.MarshalIndent(recs, "", "  ")
	return string(b) + "\n", err
}

func (r trafficRecord) same(o trafficRecord) bool { return r.Method == o.Method && r.URL == o.URL }

func sameBody(a, b *string) bool { return a == nil && b == nil || a != nil && b != nil && *a == *b }

// fixtureReqBody is a request body as traffic.* filters see it, with credentials redacted; empty when it is neither JSON nor a form, or too long.
func fixtureReqBody(f traffic.Flow) *string {
	if f.ReqSize == 0 && len(f.ReqBody) == 0 && (f.Method == http.MethodGet || f.Method == http.MethodHead) {
		return nil
	}
	b := reqBodyText(f)
	return &b
}

func reqBodyText(f traffic.Flow) string {
	p := sketch.Decoded(f, false)
	if p.Err != nil || len(p.Body) == 0 || len(p.Body) > maxFixtureString {
		return ""
	}
	if v, ok := sketch.JSON(p); ok {
		masked, err := json.Marshal(sketch.Masked(v))
		raw, err2 := json.Marshal(v)
		switch {
		case err != nil || err2 != nil:
			return ""
		case bytes.Equal(masked, raw) && utf8.Valid(p.Body):
			return string(p.Body)
		}
		return string(masked)
	}
	if strings.Contains(strings.ToLower(p.ContentType), "x-www-form-urlencoded") {
		return sketch.MaskForm(string(p.Body))
	}
	return ""
}

type fixtureSpec struct {
	Flow  uint64 `json:"flow"`
	Name  string `json:"name"`
	Part  string `json:"part"`
	Path  string `json:"path"`
	Items int    `json:"items"`
}

type fixtureSaved struct {
	Path       string `json:"path"`
	Flow       uint64 `json:"flow"`
	Bytes      int    `json:"bytes"`
	ListsCut   int    `json:"listsCut"`
	StringsCut int    `json:"stringsCut"`
}

const maxFixturesPerCall = 20

func (d Deps) buildFixture(ctx context.Context, in fixtureSpec, withTraffic bool) (fixtureSaved, string, *trafficRecord, error) {
	at := fmt.Sprintf("fixture %q (flow %d)", in.Name, in.Flow)
	if !fixtureName.MatchString(in.Name) || in.Name == "traffic" {
		return fixtureSaved{}, "", nil, fmt.Errorf("%w: %s: name is 1-40 characters a-z, 0-9, _ and -, not traffic", ErrArgs, at)
	}
	f, err := d.workFlow(ctx, in.Flow)
	if err != nil {
		return fixtureSaved{}, "", nil, fmt.Errorf("%s: %w", at, err)
	}
	v, ok := sketch.JSON(sketch.Decoded(f, in.Part != "req"))
	if !ok {
		return fixtureSaved{}, "", nil, fmt.Errorf("%w: %s: the body is not JSON; write other fixtures with skills_save", ErrArgs, at)
	}
	if in.Path != "" {
		if v, ok = sketch.Select(v, in.Path); !ok {
			return fixtureSaved{}, "", nil, fmt.Errorf("%w: %s: nothing at that path", ErrArgs, at)
		}
	}
	trim := fixtureTrim{items: in.Items}
	if trim.items <= 0 {
		trim.items = 3
	}
	v = trim.value(sketch.Masked(v), 0)
	body, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return fixtureSaved{}, "", nil, err
	}
	if len(body) > maxFixtureBytes {
		return fixtureSaved{}, "", nil, fmt.Errorf("%w: %s: the fixture is %d bytes, at most %d; pick a path or fewer items", ErrArgs, at, len(body), maxFixtureBytes)
	}
	content := string(body) + "\n"
	saved := fixtureSaved{Path: "fixtures/" + in.Name + ".json", Flow: in.Flow, Bytes: len(content), ListsCut: trim.lists, StringsCut: trim.strs}
	if !withTraffic {
		return saved, content, nil, nil
	}
	full := v
	if in.Path != "" || in.Part == "req" {
		resp, ok := sketch.JSON(sketch.Decoded(f, true))
		if !ok {
			return fixtureSaved{}, "", nil, fmt.Errorf("%w: %s: the response is not JSON, so it can't go into %s", ErrArgs, at, trafficFixture)
		}
		full = (&fixtureTrim{items: trim.items}).value(sketch.Masked(resp), 0)
	}
	compact, _ := json.Marshal(full)
	return saved, content, &trafficRecord{Method: f.Method, URL: sketch.MaskURL(f.URL), ReqBody: fixtureReqBody(f), Status: f.Status, Body: compact}, nil
}

func fixtureTool(d Deps) Tool {
	return Tool{
		Name: "skills_fixture", Scope: draftScope, Leased: true, Group: GroupSkill,
		Description: "Save the decoded JSON of flows of your work as test fixtures of your draft, fixtures/<name>.json, with credentials redacted, lists cut to a few items and long strings cut, in one commit: one flow with flow and name, or up to 20 with fixtures. With traffic it also adds each flow's whole response and its request body (path and part apply only to the fixture) to fixtures/traffic.json, which feeds traffic.* in skill tests. Import a fixture in a test with import x from \"./fixtures/<name>.json\".",
		Schema: obj(map[string]prop{
			"slug":  slugProp(),
			"flow":  integer("Flow id (f7 is 7)", 1, 1<<62),
			"name":  str("Fixture name: a-z, 0-9, _ and -, e.g. order", 40),
			"part":  enum("resp by default", "resp", "req"),
			"path":  str("Only the part at a JSON path, e.g. $.items", 200),
			"items": integer("Items kept per list, 3 by default", 1, 50),
			"fixtures": array("Several fixtures at once, instead of flow and name", object("", map[string]prop{
				"flow":  integer("Flow id (f7 is 7)", 1, 1<<62),
				"name":  str("Fixture name: a-z, 0-9, _ and -, e.g. order", 40),
				"part":  enum("resp by default", "resp", "req"),
				"path":  str("Only the part at a JSON path, e.g. $.items", 200),
				"items": integer("Items kept per list, 3 by default", 1, 50),
			}, "flow", "name"), maxFixturesPerCall),
			"traffic": {"type": "boolean", "description": "Also add the flows to fixtures/traffic.json"},
		}, "slug"),
		Call: func(ctx context.Context, c Caller, args json.RawMessage) (Result, error) {
			in, err := decode[struct {
				fixtureSpec
				Slug     string        `json:"slug"`
				Fixtures []fixtureSpec `json:"fixtures"`
				Traffic  bool          `json:"traffic"`
			}](args)
			if err != nil {
				return Result{}, err
			}
			if !c.can("devices.read") {
				return Result{}, fmt.Errorf("%w: devices.read", ErrDenied)
			}
			specs := in.Fixtures
			switch {
			case len(specs) > 0 && (in.Flow != 0 || in.Name != ""):
				return Result{}, fmt.Errorf("%w: give flow and name, or fixtures, not both", ErrArgs)
			case len(specs) == 0 && (in.Flow == 0 || in.Name == ""):
				return Result{}, fmt.Errorf("%w: give flow and name, or fixtures", ErrArgs)
			case len(specs) == 0:
				specs = []fixtureSpec{in.fixtureSpec}
			}
			var (
				changes []skills.FileChange
				saved   []fixtureSaved
				recs    []trafficRecord
				names   = map[string]bool{}
			)
			for _, sp := range specs {
				if names[sp.Name] {
					return Result{}, fmt.Errorf("%w: fixture %q is named twice", ErrArgs, sp.Name)
				}
				names[sp.Name] = true
				s, content, rec, err := d.buildFixture(ctx, sp, in.Traffic)
				if err != nil {
					return Result{}, err
				}
				changes = append(changes, skills.FileChange{Path: s.Path, Content: &content})
				saved = append(saved, s)
				if rec != nil {
					recs = append(recs, *rec)
				}
			}
			if len(recs) > 0 {
				files, _, _, err := d.Skills.Working(c.Skills(), in.Slug)
				if err != nil && !errors.Is(err, skills.ErrNotFound) {
					return Result{}, err
				}
				tr, err := withTrafficRecord(files[trafficFixture], recs)
				if err != nil {
					return Result{}, err
				}
				changes = append(changes, skills.FileChange{Path: trafficFixture, Content: &tr})
			}
			msg := fmt.Sprintf("Fixture %s from flow %d", specs[0].Name, specs[0].Flow)
			if len(specs) > 1 {
				msg = fmt.Sprintf("%d fixtures from flows", len(specs))
			}
			dr, problems, err := d.Skills.SaveDraft(ctx, c.Skills(), label(c), in.Slug, changes, false, msg)
			if err != nil && problems == nil {
				return Result{}, err
			}
			if len(saved) == 1 {
				return jsonText(struct {
					Saved bool `json:"saved"`
					fixtureSaved
					Traffic  bool                 `json:"traffic,omitempty"`
					TreeHash string               `json:"treeHash,omitempty"`
					Problems []skills.CodeProblem `json:"problems"`
				}{err == nil, saved[0], in.Traffic, dr.Tree, problems})
			}
			return jsonText(struct {
				Saved    bool                 `json:"saved"`
				Fixtures []fixtureSaved       `json:"fixtures"`
				Traffic  bool                 `json:"traffic,omitempty"`
				TreeHash string               `json:"treeHash,omitempty"`
				Problems []skills.CodeProblem `json:"problems"`
			}{err == nil, saved, in.Traffic, dr.Tree, problems})
		},
	}
}
