package fdroid

import (
	"cmp"
	"encoding/json"
	"maps"
	"path"
	"slices"
	"strings"

	"github.com/popcan-app/popcan/internal/appupdates"
	"github.com/popcan-app/popcan/internal/catalogue"
	"github.com/popcan-app/popcan/internal/catalogue/storetext"
	"github.com/popcan-app/popcan/internal/textcap"
)

const (
	maxName        = 120
	maxSummary     = 300
	maxDescription = 20_000
	maxWhatsNew    = 2_000
	maxNotes       = 10
	maxCategories  = 16
	maxWarnings    = 24
	maxWarning     = 300
	maxTerms       = 400
	deviceSDK      = 36
)

type (
	texts map[string]string
	file  struct {
		Name string `json:"name"`
	}
)

// best picks English, or the first language there is, so that the same index always gives the same text.
func best[T any](m map[string]T) (T, bool) {
	var zero T
	for _, k := range []string{"en-US", "en", "en-GB"} {
		if v, ok := m[k]; ok {
			return v, true
		}
	}
	for _, k := range slices.Sorted(maps.Keys(m)) {
		return m[k], true
	}
	return zero, false
}

func (t texts) line(most int) string {
	v, _ := best(t)
	return textcap.Line(v, most)
}

type term struct {
	Name texts `json:"name"`
}

// terms are the names of anti-features and categories the repository explains.
type terms struct {
	Warnings   map[string]string `json:"warnings"`
	Categories map[string]string `json:"categories"`
	Name       string            `json:"name"`
}

func decodeRepo(raw []byte) (terms, error) {
	var in struct {
		Name         texts           `json:"name"`
		AntiFeatures map[string]term `json:"antiFeatures"`
		Categories   map[string]term `json:"categories"`
	}
	if json.Unmarshal(raw, &in) != nil {
		return terms{}, appupdates.ErrIndex
	}
	return terms{Name: in.Name.line(maxName), Warnings: named(in.AntiFeatures), Categories: named(in.Categories)}, nil
}

func named(in map[string]term) map[string]string {
	out := map[string]string{}
	for _, k := range slices.Sorted(maps.Keys(in)) {
		if len(out) == maxTerms {
			break
		}
		if id := word(k); id != "" {
			out[id] = cmp.Or(in[k].Name.line(80), id)
		}
	}
	return out
}

func word(s string) string {
	return textcap.Line(strings.Map(func(r rune) rune {
		if r == '<' || r == '>' {
			return -1
		}
		return r
	}, s), 60)
}

type rawApp struct {
	Metadata struct {
		Name         texts                        `json:"name"`
		Summary      texts                        `json:"summary"`
		Description  texts                        `json:"description"`
		Icon         map[string]file              `json:"icon"`
		Screenshots  map[string]map[string][]file `json:"screenshots"`
		Categories   []string                     `json:"categories"`
		Added        int64                        `json:"added"`
		LastUpdated  int64                        `json:"lastUpdated"`
		License      string                       `json:"license"`
		WebSite      string                       `json:"webSite"`
		SourceCode   string                       `json:"sourceCode"`
		IssueTracker string                       `json:"issueTracker"`
		Changelog    string                       `json:"changelog"`
		Donate       []string                     `json:"donate"`
		AuthorName   string                       `json:"authorName"`
		AuthorEmail  string                       `json:"authorEmail"`
		AuthorSite   string                       `json:"authorWebSite"`
		Preferred    string                       `json:"preferredSigner"`
	} `json:"metadata"`
	Versions map[string]struct {
		Added int64 `json:"added"`
		File  struct {
			SHA256 string `json:"sha256"`
		} `json:"file"`
		Manifest struct {
			UsesSdk *struct {
				Min    int `json:"minSdkVersion"`
				Target int `json:"targetSdkVersion"`
			} `json:"usesSdk"`
			VersionCode int64 `json:"versionCode"`
		} `json:"manifest"`
		AntiFeatures    map[string]texts `json:"antiFeatures"`
		ReleaseChannels []string         `json:"releaseChannels"`
		WhatsNew        texts            `json:"whatsNew"`
	} `json:"versions"`
}

// record is one package as it is kept on disk. Addresses are relative to the repository.
type record struct {
	App   catalogue.App `json:"app"`
	Icon  string        `json:"icon,omitempty"`
	Shots []string      `json:"shots,omitempty"`
	Files []build       `json:"files"`
}

type build struct {
	File   string `json:"file"`
	SHA256 string `json:"sha256"`
}

func picture(name string) string {
	if len(name) > 512 || !strings.HasPrefix(name, "/") || path.Clean(name) != name || strings.ContainsAny(name, "?#\\%") || !textcap.Valid(name, 512) {
		return ""
	}
	return name
}

// decodePackage reads one entry of the index. ok is false for an entry without a build, and for one whose fields are not what
// they should be: one odd app does not take the others away.
func decodePackage(pkg string, raw []byte, arch string) (record, bool) {
	var in rawApp
	if json.Unmarshal(raw, &in) != nil {
		return record{}, false
	}
	vs, err := appupdates.Versions(pkg, raw)
	if err != nil || len(vs) == 0 {
		return record{}, false
	}
	if len(vs) > catalogue.MaxVersions {
		vs = vs[:catalogue.MaxVersions]
	}
	m := in.Metadata
	r := record{App: catalogue.App{
		Entry: catalogue.Entry{
			Package: pkg, Name: cmp.Or(m.Name.line(maxName), pkg), Summary: m.Summary.line(maxSummary), Developer: textcap.Line(m.AuthorName, maxName), Warnings: []string{},
			License: textcap.Line(m.License, 120),
		},
		Screenshots: []catalogue.Picture{}, AntiFeatures: []catalogue.AntiFeature{}, Categories: []string{}, DataSafety: []catalogue.DataUse{}, WhatsNew: []catalogue.Block{},
		Added: seconds(m.Added), Updated: seconds(m.LastUpdated),
		Links: catalogue.Links{
			Website: storetext.Link(m.WebSite), Source: storetext.Link(m.SourceCode), Issues: storetext.Link(m.IssueTracker), Changelog: storetext.Link(m.Changelog),
		},
		By: catalogue.Developer{Name: textcap.Line(m.AuthorName, maxName), Email: textcap.Line(m.AuthorEmail, 200), Website: storetext.Link(m.AuthorSite)},
	}}
	for _, d := range m.Donate {
		if r.App.Links.Donate = storetext.Link(d); r.App.Links.Donate != "" {
			break
		}
	}
	description, _ := best(m.Description)
	r.App.Description = storetext.Blocks(description, maxDescription)
	if f, ok := best(m.Icon); ok {
		r.Icon = picture(f.Name)
	}
	for _, kind := range []string{"phone", "sevenInch", "tenInch"} {
		list, _ := best(m.Screenshots[kind])
		for _, f := range list {
			if p := picture(f.Name); p != "" && len(r.Shots) < catalogue.MaxScreenshots {
				r.Shots = append(r.Shots, p)
			}
		}
		if len(r.Shots) > 0 {
			break
		}
	}
	for _, c := range m.Categories {
		if w := word(c); w != "" && len(r.App.Categories) < maxCategories {
			r.App.Categories = append(r.App.Categories, w)
		}
	}
	extra := map[string]string{}
	for _, k := range slices.Sorted(maps.Keys(in.Versions)) {
		v := in.Versions[k]
		extra[versionKey(v.Manifest.VersionCode, v.File.SHA256)] = k
	}
	suggested := -1
	for i, v := range vs {
		x := in.Versions[extra[versionKey(v.VersionCode, v.SHA256)]]
		out := catalogue.Version{
			Code: v.VersionCode, Name: v.VersionName, Added: seconds(x.Added), Size: v.Size, ABIs: v.ABIs, Signers: v.Signers, Permissions: v.Permissions,
			Beta: len(x.ReleaseChannels) > 0, Fits: appupdates.Runs(arch, v.ABIs), WhatsNew: []catalogue.Block{},
		}
		if out.ABIs == nil {
			out.ABIs = []string{}
		}
		if u := x.Manifest.UsesSdk; u != nil {
			out.MinSDK, out.TargetSDK = max(u.Min, 0), max(u.Target, 0)
		}
		if i < maxNotes {
			notes, _ := best(x.WhatsNew)
			out.WhatsNew = storetext.Blocks(notes, maxWhatsNew)
		}
		preferred := m.Preferred == "" || len(out.Signers) == 0 || slices.Contains(out.Signers, strings.ToLower(m.Preferred))
		if out.Fits && preferred && (suggested < 0 || r.App.Versions[suggested].Beta && !out.Beta) {
			suggested = i
		}
		r.App.Versions = append(r.App.Versions, out)
		r.Files = append(r.Files, build{File: v.File, SHA256: v.SHA256})
	}
	if suggested < 0 {
		r.App.NotInstallable = "device"
		suggested = 0
	} else {
		r.App.Installable = true
		r.App.Versions[suggested].Suggested = true
	}
	r.App.WhatsNew, r.App.Size = r.App.Versions[suggested].WhatsNew, r.App.Versions[suggested].Size
	for _, f := range warnings(in.Versions[extra[versionKey(vs[suggested].VersionCode, vs[suggested].SHA256)]].AntiFeatures) {
		r.App.AntiFeatures = append(r.App.AntiFeatures, f)
		r.App.Warnings = append(r.App.Warnings, f.ID)
	}
	return r, true
}

func warnings(in map[string]texts) []catalogue.AntiFeature {
	out := []catalogue.AntiFeature{}
	for _, k := range slices.Sorted(maps.Keys(in)) {
		if id := word(k); id != "" && len(out) < maxWarnings {
			out = append(out, catalogue.AntiFeature{ID: id, Name: id, Reason: in[k].line(maxWarning)})
		}
	}
	return out
}

func versionKey(code int64, sha string) string {
	b, _ := json.Marshal([]any{code, strings.ToLower(sha)})
	return string(b)
}

func seconds(ms int64) int64 {
	if ms <= 0 || ms > 1<<50 {
		return 0
	}
	return ms / 1000
}
