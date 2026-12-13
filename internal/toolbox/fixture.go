package toolbox

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/popcan-app/popcan/internal/skills"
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
	Method string          `json:"method"`
	URL    string          `json:"url"`
	Status int             `json:"status"`
	Body   json.RawMessage `json:"body"`
}

func withTrafficRecord(current string, rec trafficRecord) (string, error) {
	var recs []trafficRecord
	if strings.TrimSpace(current) != "" {
		if err := json.Unmarshal([]byte(current), &recs); err != nil {
			return "", fmt.Errorf("%w: %s is not a list of { method, url, status, body }; fix it with skills_save first", ErrArgs, trafficFixture)
		}
	}
	replaced := false
	for i, r := range recs {
		if r.Method == rec.Method && r.URL == rec.URL {
			recs[i], replaced = rec, true
		}
	}
	if !replaced {
		recs = append(recs, rec)
	}
	b, err := json.MarshalIndent(recs, "", "  ")
	return string(b) + "\n", err
}

func fixtureTool(d Deps) Tool {
	return Tool{
		Name: "skills_fixture", Scope: draftScope, Leased: true, Group: GroupSkill,
		Description: "Save the decoded JSON of a flow of your work as a test fixture of your draft, fixtures/<name>.json, with credentials redacted, lists cut to a few items and long strings cut. With traffic it also adds the flow's whole response (path and part apply only to the fixture) to fixtures/traffic.json, which feeds traffic.* in skill tests. Import a fixture in a test with import x from \"./fixtures/<name>.json\".",
		Schema: obj(map[string]prop{
			"slug":    slugProp(),
			"flow":    integer("Flow id (f7 is 7)", 1, 1<<62),
			"name":    str("Fixture name: a-z, 0-9, _ and -, e.g. order", 40),
			"part":    enum("resp by default", "resp", "req"),
			"path":    str("Only the part at a JSON path, e.g. $.items", 200),
			"items":   integer("Items kept per list, 3 by default", 1, 50),
			"traffic": {"type": "boolean", "description": "Also add the flow to fixtures/traffic.json"},
		}, "slug", "flow", "name"),
		Call: func(ctx context.Context, c Caller, args json.RawMessage) (Result, error) {
			in, err := decode[struct {
				Slug    string `json:"slug"`
				Flow    uint64 `json:"flow"`
				Name    string `json:"name"`
				Part    string `json:"part"`
				Path    string `json:"path"`
				Items   int    `json:"items"`
				Traffic bool   `json:"traffic"`
			}](args)
			if err != nil {
				return Result{}, err
			}
			if !c.can("devices.read") {
				return Result{}, fmt.Errorf("%w: devices.read", ErrDenied)
			}
			if !fixtureName.MatchString(in.Name) || in.Name == "traffic" {
				return Result{}, fmt.Errorf("%w: name is 1-40 characters a-z, 0-9, _ and -, not traffic", ErrArgs)
			}
			f, err := d.workFlow(ctx, in.Flow)
			if err != nil {
				return Result{}, err
			}
			v, ok := sketch.JSON(sketch.Decoded(f, in.Part != "req"))
			if !ok {
				return Result{}, fmt.Errorf("%w: the body is not JSON; write other fixtures with skills_save", ErrArgs)
			}
			if in.Path != "" {
				if v, ok = sketch.Select(v, in.Path); !ok {
					return Result{}, fmt.Errorf("%w: nothing at that path", ErrArgs)
				}
			}
			trim := fixtureTrim{items: in.Items}
			if trim.items <= 0 {
				trim.items = 3
			}
			v = trim.value(sketch.Masked(v), 0)
			body, err := json.MarshalIndent(v, "", "  ")
			if err != nil {
				return Result{}, err
			}
			if len(body) > maxFixtureBytes {
				return Result{}, fmt.Errorf("%w: the fixture is %d bytes, at most %d; pick a path or fewer items", ErrArgs, len(body), maxFixtureBytes)
			}
			path := "fixtures/" + in.Name + ".json"
			content := string(body) + "\n"
			changes := []skills.FileChange{{Path: path, Content: &content}}
			if in.Traffic {
				files, _, _, err := d.Skills.Working(c.Skills(), in.Slug)
				if err != nil && !errors.Is(err, skills.ErrNotFound) {
					return Result{}, err
				}
				full := v
				if in.Path != "" || in.Part == "req" {
					resp, ok := sketch.JSON(sketch.Decoded(f, true))
					if !ok {
						return Result{}, fmt.Errorf("%w: the response is not JSON, so it can't go into %s", ErrArgs, trafficFixture)
					}
					full = (&fixtureTrim{items: trim.items}).value(sketch.Masked(resp), 0)
				}
				compact, _ := json.Marshal(full)
				rec, err := withTrafficRecord(files[trafficFixture], trafficRecord{Method: f.Method, URL: sketch.MaskURL(f.URL), Status: f.Status, Body: compact})
				if err != nil {
					return Result{}, err
				}
				changes = append(changes, skills.FileChange{Path: trafficFixture, Content: &rec})
			}
			dr, problems, err := d.Skills.SaveDraft(ctx, c.Skills(), label(c), in.Slug, changes, false, fmt.Sprintf("Fixture %s from flow %d", in.Name, in.Flow))
			if err != nil && problems == nil {
				return Result{}, err
			}
			return jsonText(struct {
				Saved      bool                 `json:"saved"`
				Path       string               `json:"path"`
				Bytes      int                  `json:"bytes"`
				ListsCut   int                  `json:"listsCut"`
				StringsCut int                  `json:"stringsCut"`
				Traffic    bool                 `json:"traffic,omitempty"`
				TreeHash   string               `json:"treeHash,omitempty"`
				Problems   []skills.CodeProblem `json:"problems"`
			}{err == nil, path, len(content), trim.lists, trim.strs, in.Traffic, dr.Tree, problems})
		},
	}
}
