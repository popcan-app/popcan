package agreements

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"slices"
	"strconv"

	_ "modernc.org/sqlite"

	"github.com/popcan-app/popcan/internal/store/db"
)

// Answers is what the owner said on this server, carried over a restore so that a backup never brings an older answer back.
type Answers struct {
	Acceptances []db.AgreementAcceptance
	Choices     []db.AgreementChoice
}

// SaveAnswers writes the answers in a database to file before another database takes its place. A database without any, or
// one that cannot be read any more, leaves file as it is.
func SaveAnswers(ctx context.Context, database, file string) error {
	if _, err := os.Stat(database); err != nil {
		return nil
	}
	conn, err := sql.Open("sqlite", "file:"+(&url.URL{Path: database}).EscapedPath()+"?mode=ro&_pragma=busy_timeout(5000)")
	if err != nil {
		return nil
	}
	defer func() { _ = conn.Close() }()
	q := db.New(conn)
	var a Answers
	if a.Choices, err = q.AgreementChoices(ctx); err != nil {
		return nil
	}
	if a.Acceptances, err = q.AgreementAcceptances(ctx); err != nil || len(a.Choices)+len(a.Acceptances) == 0 {
		return nil
	}
	b, err := json.Marshal(a)
	if err != nil {
		return err
	}
	if err := os.WriteFile(file+".new", b, 0o600); err != nil {
		return err
	}
	return os.Rename(file+".new", file)
}

// KeepSaved puts the answers of SaveAnswers over the restored ones and forgets the file.
func (s *Service) KeepSaved(ctx context.Context, file string) error {
	b, err := os.ReadFile(file)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var a Answers
	if err := json.Unmarshal(b, &a); err != nil {
		return err
	}
	if err := s.Keep(ctx, a); err != nil {
		return err
	}
	return os.Remove(file)
}

func (s *Service) Keep(ctx context.Context, a Answers) error {
	return s.o.Store.Tx(ctx, func(q *db.Queries) error {
		have, err := q.AgreementAcceptances(ctx)
		if err != nil {
			return err
		}
		chosen, err := q.AgreementChoices(ctx)
		if err != nil {
			return err
		}
		note := func(action, service string) (int64, error) {
			return q.AddAuditID(ctx, db.AddAuditIDParams{At: s.o.Now().Unix(), Actor: "restore", Action: action, Target: service, Detail: "200"})
		}
		for _, x := range a.Acceptances {
			if slices.ContainsFunc(have, func(h db.AgreementAcceptance) bool { return h.Service == x.Service && h.Version == x.Version }) {
				continue
			}
			id, err := note("agreement-kept.v"+strconv.FormatInt(x.Version, 10), x.Service)
			if err != nil {
				return err
			}
			if err := q.AgreementAccept(ctx, db.AgreementAcceptParams{Service: x.Service, Version: x.Version, Text: x.Text, AcceptedAt: x.AcceptedAt, AuditID: id}); err != nil {
				return err
			}
		}
		for _, x := range a.Choices {
			i := slices.IndexFunc(chosen, func(c db.AgreementChoice) bool { return c.Service == x.Service })
			if i >= 0 && chosen[i].Wanted == x.Wanted {
				continue
			}
			action := "service-off"
			if x.Wanted == 1 {
				action = "service-on"
			}
			if _, err := note(action, x.Service); err != nil {
				return err
			}
			if err := q.AgreementChoose(ctx, db.AgreementChooseParams(x)); err != nil {
				return err
			}
		}
		return nil
	})
}
