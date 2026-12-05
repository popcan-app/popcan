package mail

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"net/http"

	"github.com/popcan-app/popcan/internal/mailparse"
	"github.com/popcan-app/popcan/internal/store/db"
)

const maxHookBody = mailparse.MaxRaw + 512<<10

var (
	ErrHookUnknown = errors.New("mail: unknown hook")
	ErrHookAuth    = errors.New("mail: hook signature rejected")
)

func (s *Service) Receive(ctx context.Context, hookID string, h mailparse.Hook) (bool, error) {
	if hookID == "" || len(hookID) > 64 {
		return false, ErrHookUnknown
	}
	r, err := s.st.Q.MailAccountByHook(ctx, hookID)
	if errors.Is(err, sql.ErrNoRows) {
		return false, ErrHookUnknown
	}
	if err != nil {
		return false, err
	}
	if r.Enabled != 1 || r.Kind != KindWebhook {
		return false, ErrHookUnknown
	}
	var raw []byte
	var raws [][]byte
	switch r.HookProvider {
	case "raw":
		raw, err = mailparse.Raw(h)
	case "sendgrid":
		raw, err = mailparse.SendGrid(h)
	case "postmark":
		raw, err = mailparse.Postmark(h)
	case "mailjet":
		raw, err = mailparse.Mailjet(h)
	case "brevo":
		raws, err = mailparse.Brevo(h)
	case "mailgun":
		key, kerr := s.secrets.Value(ctx, r.HookSecretID, readerName)
		if kerr != nil {
			return false, ErrHookAuth
		}
		raw, err = mailparse.Mailgun(h, []byte(key), s.now())
	default:
		return false, ErrHookUnknown
	}
	if errors.Is(err, mailparse.ErrSignature) {
		s.log.Warn("mail hook signature rejected", "account", r.ID)
		return false, ErrHookAuth
	}
	if err != nil {
		return false, err
	}
	if raws == nil {
		raws = [][]byte{raw}
	}
	n, err := s.receiveMany(ctx, r, raws)
	if err != nil {
		return false, err
	}
	_ = s.st.Q.MailAccountSetError(ctx, db.MailAccountSetErrorParams{Error: "", SyncedAt: s.now().Unix(), ID: r.ID})
	if n > 0 {
		s.prune(ctx)
		s.notify(ctx, n)
		s.log.Info("mail received", "account", r.ID, "source", r.HookProvider, "count", n)
	}
	return n > 0, nil
}

func (s *Service) HookHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(io.LimitReader(r.Body, maxHookBody+1))
		if err != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		if len(body) > maxHookBody {
			http.Error(w, "too large", http.StatusRequestEntityTooLarge)
			return
		}
		_, err = s.Receive(r.Context(), r.PathValue("hook"), mailparse.Hook{ContentType: r.Header.Get("Content-Type"), Body: body})
		switch {
		case err == nil:
			w.WriteHeader(http.StatusOK)
		case errors.Is(err, ErrHookUnknown):
			http.Error(w, "not found", http.StatusNotFound)
		case errors.Is(err, ErrHookAuth):
			http.Error(w, "unauthorized", http.StatusUnauthorized)
		case errors.Is(err, mailparse.ErrTooLarge):
			http.Error(w, "too large", http.StatusRequestEntityTooLarge)
		case errors.Is(err, mailparse.ErrMalformed):
			http.Error(w, "not acceptable", http.StatusNotAcceptable)
		default:
			http.Error(w, "unavailable", http.StatusServiceUnavailable)
		}
	})
}
