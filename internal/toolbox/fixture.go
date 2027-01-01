package toolbox

import (
	"bytes"
	"cmp"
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
	maxFixturesBytes = 640 << 10
	minFixtureBytes  = 2 << 10
	maxFixtureString = 2000
	trafficFixture   = "fixtures/traffic.json"
)

var fixtureName = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,39}$`)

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
	Path  string `json:"path"`
	Flow  uint64 `json:"flow"`
	Bytes int    `json:"bytes"`
	Cut   string `json:"cut,omitempty"`
	Shape string `json:"shape"`
}

type fixtureFailed struct {
	Name string `json:"name"`
	Flow uint64 `json:"flow"`
	Why  string `json:"why"`
}

const (
	maxFixturesPerCall = 20
	maxFixtureShape    = 600
	maxFixtureShapes   = 6000
)

type builtFixture struct {
	spec    fixtureSpec
	flow    traffic.Flow
	value   any
	whole   any
	content string
	cut     string
}

func (d Deps) buildFixture(ctx context.Context, in fixtureSpec, withTraffic bool, limit int) (builtFixture, error) {
	if !fixtureName.MatchString(in.Name) || in.Name == "traffic" {
		return builtFixture{}, fmt.Errorf("%w: name is 1-40 characters a-z, 0-9, _ and -, not traffic", ErrArgs)
	}
	f, err := d.workFlow(ctx, in.Flow)
	if err != nil {
		return builtFixture{}, err
	}
	p := sketch.Decoded(f, in.Part != "req")
	v, ok := sketch.JSON(p)
	switch {
	case !ok && p.Truncated:
		return builtFixture{}, fmt.Errorf("%w: the body was too long to be captured whole; write a fixture with skills_save", ErrArgs)
	case !ok:
		return builtFixture{}, fmt.Errorf("%w: the body is not JSON; write other fixtures with skills_save", ErrArgs)
	}
	out := builtFixture{spec: in, flow: f, value: sketch.Masked(v)}
	out.whole = out.value
	if in.Path != "" {
		if out.value, err = jsonAt(p, in.Path); err != nil {
			return builtFixture{}, err
		}
	}
	if withTraffic && in.Part == "req" {
		resp, ok := sketch.JSON(sketch.Decoded(f, true))
		if !ok {
			return builtFixture{}, fmt.Errorf("%w: the response is not JSON, so it can't go into %s", ErrArgs, trafficFixture)
		}
		out.whole = sketch.Masked(resp)
	}
	if out.value, out.content, out.cut, ok = fitFixture(out.value, in.Items, limit); !ok {
		return builtFixture{}, fmt.Errorf("%w: it cannot be cut to %d bytes; pick a path", ErrArgs, limit)
	}
	return out, nil
}

func (b builtFixture) saved(shape int) fixtureSaved {
	return fixtureSaved{
		Path: "fixtures/" + b.spec.Name + ".json", Flow: b.spec.Flow, Bytes: len(b.content), Cut: b.cut,
		Shape: sketch.OfValue(b.value, sketch.Options{Samples: true, Max: shape}).Text,
	}
}

// trafficFile is fixtures/traffic.json with the whole responses in it, each cut until the file fits, and what was cut.
func trafficFile(current string, all []builtFixture) (content string, cuts []string, err error) {
	for each := maxFixtureBytes; each >= minFixtureBytes; each /= 2 {
		recs := make([]trafficRecord, 0, len(all))
		cuts = nil
		for _, b := range all {
			v, _, cut, ok := fitFixture(b.whole, b.spec.Items, each)
			if !ok {
				return "", nil, fmt.Errorf("%w: the response of f%d cannot be cut to %d bytes", ErrArgs, b.spec.Flow, each)
			}
			if cut != "" {
				cuts = append(cuts, fmt.Sprintf("f%d: %s", b.spec.Flow, cut))
			}
			body, err := json.Marshal(v)
			if err != nil {
				return "", nil, err
			}
			recs = append(recs, trafficRecord{Method: b.flow.Method, URL: sketch.MaskURL(b.flow.URL), ReqBody: fixtureReqBody(b.flow), Status: b.flow.Status, Body: body})
		}
		if content, err = withTrafficRecord(current, recs); err != nil || len(content) <= skills.MaxFileBytes {
			return content, cuts, err
		}
	}
	return "", nil, fmt.Errorf("%w: %s would be over %d bytes; take old entries out with skills_save", ErrArgs, trafficFixture, skills.MaxFileBytes)
}

// starter is the smallest skill, so that a draft can hold fixtures before its code is written.
func starter(slug string, all []builtFixture) string {
	meta := fmt.Sprintf("name: %q", slug)
	for _, b := range all {
		if b.flow.Package != "" && skills.AppSlug(b.flow.Package) == slug {
			meta += fmt.Sprintf(", app: %q", b.flow.Package)
			break
		}
	}
	return "export const meta = { " + meta + " }\n"
}

func fixtureTool(d Deps) Tool {
	return Tool{
		Name: "skills_fixture", Scope: draftScope, Leased: true, Group: GroupSkill,
		Description: "Save the decoded JSON of flows of your work as test fixtures of your draft, fixtures/<name>.json, credentials redacted, lists and long strings cut to fit 64 KB: one flow with flow and name, or up to 20 with fixtures. Answers what was cut, the shape of each, and the ones that failed. With traffic each flow's whole response and request body (path and part apply only to the fixture) also go to fixtures/traffic.json, which feeds traffic.* in skill tests. Import one in a test with import x from \"./fixtures/<name>.json\".",
		Schema: obj(map[string]prop{
			"slug":  slugProp(),
			"flow":  integer("Flow id (f7 is 7)", 1, 1<<62),
			"name":  str("Fixture name: a-z, 0-9, _ and -, e.g. order", 40),
			"part":  enum("resp by default", "resp", "req"),
			"path":  str("Only the part at a JSON path, e.g. $.items", 200),
			"items": integer("Items per list, 3 by default, more when shapes differ", 1, 50),
			"fixtures": array("Several fixtures at once, instead of flow and name", object("", map[string]prop{
				"flow":  integer("Flow id (f7 is 7)", 1, 1<<62),
				"name":  str("Fixture name: a-z, 0-9, _ and -, e.g. order", 40),
				"part":  enum("resp by default", "resp", "req"),
				"path":  str("Only the part at a JSON path, e.g. $.items", 200),
				"items": integer("Items per list, 3 by default, more when shapes differ", 1, 50),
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
			out := struct {
				Saved    bool                 `json:"saved"`
				Note     string               `json:"note,omitempty"`
				Fixtures []fixtureSaved       `json:"fixtures"`
				Failed   []fixtureFailed      `json:"failed,omitempty"`
				Traffic  string               `json:"traffic,omitempty"`
				TreeHash string               `json:"treeHash,omitempty"`
				Problems []skills.CodeProblem `json:"problems"`
			}{}
			var (
				built []builtFixture
				first error
				names = map[string]bool{}
			)
			for _, sp := range specs {
				b, err := d.buildFixture(ctx, sp, in.Traffic, min(maxFixtureBytes, maxFixturesBytes/len(specs)))
				if err == nil && names[sp.Name] {
					err = fmt.Errorf("%w: the name is taken by another fixture of this call", ErrArgs)
				}
				if err != nil {
					first = cmp.Or(first, fmt.Errorf("fixture %q (flow %d): %w", sp.Name, sp.Flow, err))
					out.Failed = append(out.Failed, fixtureFailed{sp.Name, sp.Flow, Message(err)})
					continue
				}
				names[sp.Name] = true
				built = append(built, b)
			}
			if len(built) == 0 {
				return Result{}, first
			}
			var changes []skills.FileChange
			for _, b := range built {
				out.Fixtures = append(out.Fixtures, b.saved(min(maxFixtureShape, maxFixtureShapes/len(built))))
				changes = append(changes, skills.FileChange{Path: "fixtures/" + b.spec.Name + ".json", Content: &b.content})
			}
			files, _, _, err := d.Skills.Working(c.Skills(), in.Slug)
			if errors.Is(err, skills.ErrNotFound) {
				code := starter(in.Slug, built)
				changes = append(changes, skills.FileChange{Path: "index.ts", Content: &code})
				out.Note = "There was no draft yet: this began one with a one-line index.ts. Write yours over it with skills_save (for a widget, index.tsx, and delete this one)."
			} else if err != nil {
				return Result{}, err
			}
			if in.Traffic {
				tr, cuts, err := trafficFile(files[trafficFixture], built)
				if err != nil {
					out.Traffic = "not changed: " + Message(err)
				} else {
					changes = append(changes, skills.FileChange{Path: trafficFixture, Content: &tr})
					out.Traffic = trafficFixture
					if len(cuts) > 0 {
						out.Traffic += ", cut in " + strings.Join(cuts, "; ")
					}
				}
			}
			msg := fmt.Sprintf("Fixture %s from flow %d", built[0].spec.Name, built[0].spec.Flow)
			if len(built) > 1 {
				msg = fmt.Sprintf("%d fixtures from flows", len(built))
			}
			dr, problems, err := d.Skills.SaveDraft(ctx, c.Skills(), label(c), in.Slug, changes, false, msg)
			if err != nil && problems == nil {
				return Result{}, err
			}
			out.Saved, out.TreeHash, out.Problems = dr.Tree != "", dr.Tree, problems
			if !out.Saved {
				out.Note = "Nothing was saved and none of these files exist: see problems, then call this again."
				out.Traffic = ""
			}
			return plainText(out)
		},
	}
}
