package osupdates

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/dialguard"
	"github.com/popcan-app/popcan/internal/machines/wire"
)

const (
	listAddress = "https://secdb.alpinelinux.org"
	maxList     = 16 << 20
	maxOrigins  = 20000
	maxHoles    = 50
	listWait    = time.Minute
)

var (
	errList    = errors.New("osupdates: Alpine's list of closed holes cannot be read")
	errPrivate = errors.New("osupdates: the address is not on the internet")

	branchForm = regexp.MustCompile(`^([0-9]{1,3}\.[0-9]{1,3})(?:[._].*)?$`)
	holeForm   = regexp.MustCompile(`^[A-Z][A-Z0-9]{1,15}-[A-Za-z0-9-]{1,40}$`)
	repos      = []string{"main", "community"}
)

// closed are the holes each version of a package closed, by what the package is built from.
type closed map[string]map[string][]string

func newClient() *http.Client {
	d := &net.Dialer{Timeout: 15 * time.Second, Control: dialguard.Public.Control(errPrivate)}
	return &http.Client{
		Timeout:       listWait,
		Transport:     &http.Transport{DialContext: d.DialContext, ForceAttemptHTTP2: true, TLSHandshakeTimeout: 15 * time.Second, IdleConnTimeout: 30 * time.Second},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

// branchOf is the branch of a release, 3.25 for 3.25.1, and empty for anything else.
func branchOf(alpine string) string {
	m := branchForm.FindStringSubmatch(alpine)
	if m == nil {
		return ""
	}
	return m[1]
}

func fetchClosed(ctx context.Context, c *http.Client, address, branch string) (closed, error) {
	out := closed{}
	for _, repo := range repos {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, address+"/v"+branch+"/"+repo+".json", nil)
		if err != nil {
			return nil, err
		}
		res, err := c.Do(req)
		if err != nil {
			return nil, err
		}
		b, err := io.ReadAll(io.LimitReader(res.Body, maxList+1))
		_ = res.Body.Close()
		if err != nil {
			return nil, err
		}
		if res.StatusCode != http.StatusOK || len(b) > maxList {
			return nil, fmt.Errorf("%w: %s", errList, res.Status)
		}
		if err := readClosed(b, out); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func readClosed(b []byte, into closed) error {
	var list struct {
		Packages []struct {
			Pkg struct {
				Name     string              `json:"name"`
				Secfixes map[string][]string `json:"secfixes"`
			} `json:"pkg"`
		} `json:"packages"`
	}
	if err := json.Unmarshal(b, &list); err != nil || len(list.Packages) == 0 {
		return errors.Join(errList, err)
	}
	for _, p := range list.Packages {
		if !token.MatchString(p.Pkg.Name) || len(into) >= maxOrigins {
			continue
		}
		at := into[p.Pkg.Name]
		if at == nil {
			at = map[string][]string{}
			into[p.Pkg.Name] = at
		}
		for v, holes := range p.Pkg.Secfixes {
			// "0" is for holes the package never had.
			if v == "0" || !validVersion(v) {
				continue
			}
			for _, h := range holes {
				// A line may name one hole several ways: "CVE-2019-1 XSA-2".
				if f := strings.Fields(h); len(f) > 0 && holeForm.MatchString(f[0]) && len(at[v]) < maxHoles {
					at[v] = append(at[v], f[0])
				}
			}
		}
	}
	return nil
}

// closes are the holes that are open in the version here and closed in the one that waits.
func (c closed) closes(p wire.SystemPackage) []string {
	out := []string{}
	if !validVersion(p.From) || !validVersion(p.To) {
		return out
	}
	for v, holes := range c[p.Origin] {
		if compareVersions(p.From, v) < 0 && compareVersions(v, p.To) <= 0 {
			out = append(out, holes...)
		}
	}
	slices.Sort(out)
	out = slices.Compact(out)
	return out[:min(len(out), maxHoles)]
}
