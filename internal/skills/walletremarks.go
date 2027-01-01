package skills

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/popcan-app/popcan/internal/scripthost"
)

const (
	offersWithoutRemark = 12
	maxWalletRemarks    = 4
)

type remarkTable struct {
	Title   string            `json:"title"`
	Table   string            `json:"table"`
	Columns []json.RawMessage `json:"columns"`
	Row     json.RawMessage   `json:"row"`
}

func (t remarkTable) column(kinds ...string) string {
	for _, raw := range t.Columns {
		var c struct{ Name, Kind string }
		if json.Unmarshal(raw, &c) == nil && slices.Contains(kinds, c.Kind) {
			return c.Name
		}
	}
	return ""
}

// WalletRemarks says what the page of a card cannot show because the view that drew it left it out. They are no
// problems: some shops have no categories.
func WalletRemarks(drawn json.RawMessage) []string {
	var items []struct {
		Key    string `json:"key"`
		Offers []struct {
			Data struct {
				Category string `json:"category"`
			} `json:"data"`
		} `json:"offers"`
		Table *remarkTable `json:"table"`
	}
	if json.Unmarshal(drawn, &items) != nil {
		return nil
	}
	var out []string
	for _, it := range items {
		plain := 0
		for _, o := range it.Offers {
			if o.Data.Category == "" {
				plain++
			}
		}
		if plain == len(it.Offers) && plain > offersWithoutRemark {
			out = append(out, fmt.Sprintf("The card %s has %d offers and none has a category. If the shop has categories, put them in data.categories of the card and the id in data.category of each offer.", truncate(it.Key, 64), plain))
		}
		if t := it.Table; t != nil && (len(t.Row) == 0 || string(t.Row) == "null") {
			if date, sum := t.column("date", "time"), t.column("number"); date != "" && sum != "" {
				out = append(out, fmt.Sprintf("The table %s of %s has a date and a number but no row, so the page shows only a button for it. With row: { date: %q, title: ..., amount: ... } its last rows stand on the page.", truncate(cmp.Or(t.Title, t.Table), 64), truncate(it.Key, 64), truncate(date, 64)))
			}
		}
	}
	return out[:min(len(out), maxWalletRemarks)]
}

func hasWalletView(files scripthost.Files) bool {
	for p, src := range files {
		if isCode(p) && !isTestFile(files, p) && strings.Contains(src, "defineWallet") {
			return true
		}
	}
	return false
}

func walletViews(fns []scripthost.FnSpec) []scripthost.FnSpec {
	return slices.DeleteFunc(slices.Clone(fns), func(f scripthost.FnSpec) bool { return f.View == nil || f.View.Kind != scripthost.ViewWallet })
}

func addRemarks(out, more []string) []string {
	for _, r := range more {
		if len(out) < maxWalletRemarks && !slices.Contains(out, r) {
			out = append(out, r)
		}
	}
	return out
}

// testRemarks draws the Wallet from what a test left in its database.
func (s *Service) testRemarks(ctx context.Context, slug string, files scripthost.Files, views []scripthost.FnSpec, data scripthost.Module) []string {
	var out []string
	for _, f := range views {
		if raw, err := s.callFixture(ctx, slug, files, f, data, Fixture{}); err == nil {
			out = addRemarks(out, WalletRemarks(raw))
		}
	}
	return out
}

// LiveRemarks draws the Wallet views of the caller's draft from the skill's own data, with the rights of a dry run.
func (s *Service) LiveRemarks(ctx context.Context, c Caller, slug string, fns []scripthost.FnSpec) []string {
	var out []string
	for _, f := range walletViews(fns) {
		if raw, err := s.Call(ctx, c, slug+"#"+f.Name, nil, Hooks{Draft: true, DryRun: true}); err == nil {
			out = addRemarks(out, WalletRemarks(raw))
		}
	}
	return out
}
