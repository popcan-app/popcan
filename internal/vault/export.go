package vault

import (
	"context"
	"encoding/csv"
	"strings"

	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/vault/csvimport"
)

// StashExport is every login of the owner's list in the form other password managers read.
type StashExport struct {
	CSV      string `json:"csv"`
	Exported int    `json:"exported"`
	Passkeys int    `json:"passkeys" doc:"How many passkeys stayed behind: they cannot leave"`
	Failed   int    `json:"failed" doc:"Logins that could not be opened, or whose reference leads nowhere"`
}

// Export writes the logins with their values. Each of them notes it in its history.
func (s *Service) Export(ctx context.Context, by StashActor) (StashExport, error) {
	var out StashExport
	var b strings.Builder
	w := csv.NewWriter(&b)
	_ = w.Write([]string{"name", "url", "username", "password", "note", "totp", "email address"})
	err := s.st.Tx(ctx, func(q *db.Queries) error {
		rows, err := q.StashLogins(ctx)
		if err != nil {
			return err
		}
		for _, r := range rows {
			out.Passkeys += int(r.Passkeys)
			if r.HasPassword != 1 && r.HasCode != 1 {
				continue
			}
			password, seed, err := s.leaving(r)
			if err != nil {
				out.Failed++
				continue
			}
			urls := []string{}
			for _, x := range listOf(r.Sites) {
				if !strings.Contains(x, "://") {
					x = "https://" + x
				}
				urls = append(urls, x)
			}
			for _, a := range listOf(r.Apps) {
				urls = append(urls, csvimport.AppScheme+a)
			}
			_ = w.Write([]string{r.Name, strings.Join(urls, ","), r.Username, password, r.Note, seed, r.Email})
			out.Exported++
			if err := s.history(ctx, q, r.ID, by, "reveal", "Exported"); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return StashExport{}, err
	}
	w.Flush()
	out.CSV = b.String()
	return out, nil
}

func (s *Service) leaving(r db.StashEntry) (password, seed string, err error) {
	sec, err := s.openSecret(r.ID, r.Sealed)
	if err != nil {
		return "", "", err
	}
	password, seed = sec.Value, sec.Seed
	if r.Ref != "" {
		if password, err = s.resolve(r.Ref); err != nil {
			return "", "", err
		}
	}
	if sec.SeedRef != "" {
		seed, err = s.resolve(sec.SeedRef)
	}
	return password, seed, err
}
