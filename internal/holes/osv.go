package holes

import (
	"bytes"
	"cmp"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/dialguard"
	"github.com/popcan-app/popcan/internal/textcap"
)

const (
	osvAddress     = "https://api.osv.dev"
	attacksAddress = "https://www.cisa.gov/sites/default/files/feeds/known_exploited_vulnerabilities.json"

	maxAsked    = 500
	maxBatch    = 16 << 20
	maxHole     = 16 << 20
	maxAttacks  = 32 << 20
	maxPages    = 20
	maxFound    = 500
	maxAliases  = 32
	maxAffected = 64
	maxEvents   = 200
	maxTitle    = 200
	maxText     = 256

	requestTimeout = 60 * time.Second
)

var (
	idRe  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{2,99}$`)
	cveRe = regexp.MustCompile(`^CVE-[0-9]{4}-[0-9]{4,12}$`)

	errPrivate = errors.New("holes: not a public address")
)

// found is one hole an answer names, and when its text changed last.
type found struct {
	ID       string `json:"id"`
	Modified string `json:"modified"`
}

// known is what is kept of the text of a hole.
type known struct {
	ID        string     `json:"id"`
	Aliases   []string   `json:"aliases,omitempty"`
	Title     string     `json:"title,omitempty"`
	Severity  string     `json:"severity,omitempty"`
	Withdrawn bool       `json:"withdrawn,omitempty"`
	Affected  []affected `json:"affected,omitempty"`
}

type affected struct {
	Ecosystem string `json:"ecosystem"`
	Name      string `json:"name"`
	Spans     []span `json:"spans,omitempty"`
	Severity  string `json:"severity,omitempty"`
}

// span is a stretch of versions with the hole, from From up to Fixed or, without one that is known, Last.
type span struct {
	From  string `json:"from"`
	Fixed string `json:"fixed,omitempty"`
	Last  string `json:"last,omitempty"`
}

type event struct {
	Introduced   string `json:"introduced"`
	Fixed        string `json:"fixed"`
	LastAffected string `json:"last_affected"`
}

func (k known) malicious() bool { return strings.HasPrefix(k.ID, "MAL-") }

func (k known) covers(p Package) bool {
	return slices.ContainsFunc(k.Affected, func(a affected) bool { return a.Ecosystem == p.Ecosystem && a.Name == p.Name })
}

type asker struct {
	client       *http.Client
	osv, attacks string
}

func newAsker(o Options) asker {
	a := asker{client: o.Client, osv: cmp.Or(o.OSV, osvAddress), attacks: cmp.Or(o.Attacks, attacksAddress)}
	if a.client == nil {
		d := &net.Dialer{Timeout: 10 * time.Second, Control: dialguard.Public.Control(errPrivate)}
		a.client = &http.Client{Transport: &http.Transport{
			DialContext: d.DialContext, Proxy: nil, TLSHandshakeTimeout: 10 * time.Second, IdleConnTimeout: 30 * time.Second,
			TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12}, MaxResponseHeaderBytes: 64 << 10, ForceAttemptHTTP2: true,
		}}
	}
	c := *a.client
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	a.client = &c
	return a
}

// get reads an answer whole. Its request has no name of Popcan, no cookie and no key.
func (a asker) get(ctx context.Context, method, address string, body []byte, most int64) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, address, bytes.NewReader(body))
	if err != nil {
		return nil, errWords
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := a.client.Do(req)
	if err != nil {
		return nil, errAway
	}
	defer func() { _ = resp.Body.Close() }()
	switch {
	case resp.StatusCode >= 500 || resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode == http.StatusRequestTimeout:
		return nil, errAway
	case resp.StatusCode != http.StatusOK:
		return nil, errWords
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, most+1))
	switch {
	case err != nil:
		return nil, errAway
	case int64(len(b)) > most:
		return nil, errWords
	}
	return b, nil
}

type question struct {
	Package struct {
		Name      string `json:"name"`
		Ecosystem string `json:"ecosystem"`
	} `json:"package"`
	Version string `json:"version"`
	Page    string `json:"page_token,omitempty"`
}

// batch asks which holes each of at most maxAsked packages has.
func (a asker) batch(ctx context.Context, ps []Package) ([][]found, error) {
	out := make([][]found, len(ps))
	left := make([]int, len(ps))
	pages := make([]string, len(ps))
	for i := range ps {
		left[i] = i
	}
	for range maxPages {
		qs := make([]question, len(left))
		for i, at := range left {
			qs[i].Package.Name, qs[i].Package.Ecosystem, qs[i].Version, qs[i].Page = ps[at].Name, ps[at].Ecosystem, ps[at].Version, pages[at]
		}
		body, err := json.Marshal(map[string]any{"queries": qs})
		if err != nil {
			return nil, err
		}
		b, err := a.get(ctx, http.MethodPost, a.osv+"/v1/querybatch", body, maxBatch)
		if err != nil {
			return nil, err
		}
		got, next, err := decodeBatch(b, len(left))
		if err != nil {
			return nil, err
		}
		var again []int
		for i, at := range left {
			out[at] = append(out[at], got[i]...)
			if len(out[at]) > maxFound {
				return nil, errWords
			}
			if pages[at] = next[i]; next[i] != "" {
				again = append(again, at)
			}
		}
		if left = again; len(left) == 0 {
			for i := range out {
				slices.SortFunc(out[i], func(x, y found) int { return strings.Compare(x.ID, y.ID) })
				out[i] = slices.CompactFunc(out[i], func(x, y found) bool { return x.ID == y.ID })
			}
			return out, nil
		}
	}
	return nil, errWords
}

func decodeBatch(b []byte, asked int) (holes [][]found, next []string, err error) {
	var in struct {
		Results []struct {
			Vulns []found `json:"vulns"`
			Next  string  `json:"next_page_token"`
		} `json:"results"`
	}
	if json.Unmarshal(b, &in) != nil || len(in.Results) != asked {
		return nil, nil, errWords
	}
	for _, r := range in.Results {
		if len(r.Vulns) > maxFound || len(r.Next) > 4096 {
			return nil, nil, errWords
		}
		for _, v := range r.Vulns {
			if !idRe.MatchString(v.ID) || len(v.Modified) > 64 {
				return nil, nil, errWords
			}
		}
		holes, next = append(holes, r.Vulns), append(next, r.Next)
	}
	return holes, next, nil
}

// text reads one hole and keeps what it says of the packages that wanted names.
func (a asker) text(ctx context.Context, id string, wanted func(ecosystem, name string) bool) (known, error) {
	b, err := a.get(ctx, http.MethodGet, a.osv+"/v1/vulns/"+url.PathEscape(id), nil, maxHole)
	if err != nil {
		return known{}, err
	}
	return decodeHole(b, id, wanted)
}

func decodeHole(b []byte, id string, wanted func(ecosystem, name string) bool) (known, error) {
	type words struct {
		Severity any `json:"severity"`
	}
	var in struct {
		ID        string   `json:"id"`
		Aliases   []string `json:"aliases"`
		Summary   string   `json:"summary"`
		Withdrawn string   `json:"withdrawn"`
		Words     words    `json:"database_specific"`
		Affected  []struct {
			Package struct {
				Ecosystem string `json:"ecosystem"`
				Name      string `json:"name"`
			} `json:"package"`
			Ranges []struct {
				Type   string  `json:"type"`
				Events []event `json:"events"`
			} `json:"ranges"`
			Words words `json:"database_specific"`
		} `json:"affected"`
	}
	if json.Unmarshal(b, &in) != nil || in.ID != id || !idRe.MatchString(id) {
		return known{}, errWords
	}
	k := known{ID: id, Title: textcap.Line(in.Summary, maxTitle), Withdrawn: in.Withdrawn != "", Severity: severity(in.Words.Severity)}
	for _, x := range in.Aliases {
		if idRe.MatchString(x) && len(k.Aliases) < maxAliases {
			k.Aliases = append(k.Aliases, x)
		}
	}
	slices.Sort(k.Aliases)
	for _, x := range in.Affected {
		if !wanted(x.Package.Ecosystem, x.Package.Name) || len(k.Affected) == maxAffected {
			continue
		}
		f := affected{Ecosystem: x.Package.Ecosystem, Name: x.Package.Name, Severity: severity(x.Words.Severity)}
		for _, r := range x.Ranges {
			if r.Type == "SEMVER" || r.Type == "ECOSYSTEM" {
				f.Spans = append(f.Spans, spans(r.Events)...)
			}
		}
		if len(f.Spans) > maxEvents {
			f.Spans = f.Spans[:maxEvents]
		}
		k.Affected = append(k.Affected, f)
	}
	return k, nil
}

func spans(events []event) []span {
	var out []span
	var open *span
	for _, e := range events {
		if len(e.Introduced) > maxText || len(e.Fixed) > maxText || len(e.LastAffected) > maxText {
			continue
		}
		switch {
		case e.Introduced != "":
			if open != nil {
				out = append(out, *open)
			}
			open = &span{From: e.Introduced}
		case open == nil:
		case e.Fixed != "":
			open.Fixed = e.Fixed
			out, open = append(out, *open), nil
		case e.LastAffected != "":
			open.Last = e.LastAffected
			out, open = append(out, *open), nil
		}
	}
	if open != nil {
		out = append(out, *open)
	}
	return out
}

func severity(v any) string {
	s, _ := v.(string)
	switch strings.ToUpper(s) {
	case "CRITICAL":
		return SeverityCritical
	case "HIGH", "IMPORTANT":
		return SeverityHigh
	case "MODERATE", "MEDIUM":
		return SeverityMedium
	case "LOW":
		return SeverityLow
	}
	return ""
}

// attacked reads CISA's list of holes that are used in attacks and answers those of names.
func (a asker) attacked(ctx context.Context, names map[string]bool) ([]string, error) {
	b, err := a.get(ctx, http.MethodGet, a.attacks, nil, maxAttacks)
	if err != nil {
		return nil, err
	}
	return decodeAttacks(b, names)
}

func decodeAttacks(b []byte, names map[string]bool) ([]string, error) {
	var in struct {
		List []struct {
			ID string `json:"cveID"`
		} `json:"vulnerabilities"`
	}
	if json.Unmarshal(b, &in) != nil || len(in.List) == 0 {
		return nil, errWords
	}
	out := []string{}
	for _, x := range in.List {
		if cveRe.MatchString(x.ID) && names[x.ID] {
			out = append(out, x.ID)
		}
	}
	slices.Sort(out)
	return slices.Compact(out), nil
}
