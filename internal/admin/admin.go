package admin

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/auth"
	"github.com/popcan-app/popcan/internal/doctor"
	"github.com/popcan-app/popcan/internal/ids"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/textcap"
	"github.com/popcan-app/popcan/internal/widgetdef"
)

var (
	ErrNotFound = errors.New("admin: not found")
	ErrCurrent  = errors.New("admin: this is the current session")
	ErrConfirm  = errors.New("admin: the confirmation does not match")
)

const (
	maxSessions = 200
	maxTokens   = 200
	sessionID   = 16
	ResetPhrase = "reset"
)

type AdminSession struct {
	ID        string `json:"id"`
	Created   int64  `json:"created"`
	Expires   int64  `json:"expires"`
	UserAgent string `json:"userAgent"`
	Current   bool   `json:"current"`
}

type AdminToken struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Scopes   []string `json:"scopes"`
	Created  int64    `json:"created"`
	LastUsed int64    `json:"lastUsed,omitempty"`
	Expires  int64    `json:"expires,omitempty"`
	Revoked  int64    `json:"revoked,omitempty"`
	// WhileUsed says that every use moves the end on.
	WhileUsed bool `json:"whileUsed,omitempty"`
	// Autonomous clients run with nobody watching, so they never wait for the owner.
	Autonomous bool `json:"autonomous"`
	// Cards is the owner's word that the client shows cards.
	Cards bool `json:"cards"`
	// Mode is lite for everyday tools and dev for all its scopes give.
	Mode string `json:"mode" enum:"lite,dev"`
	// ChatRights is what the agent may do in a lite token's chats.
	ChatRights string `json:"chatRights" enum:"token,agent"`
	// Widget is the only widget the token opens, as a picture; such a token has no other rights.
	Widget string `json:"widget,omitempty"`
}

type AdminAbout struct {
	Version   string `json:"version"`
	Go        string `json:"go"`
	OS        string `json:"os"`
	Arch      string `json:"arch"`
	Started   int64  `json:"started"`
	DataDir   string `json:"dataDir"`
	DBBytes   int64  `json:"dbBytes"`
	Migration int64  `json:"migration"`
	// Versions tells since when Popcan and the phone run what they run.
	Versions []AdminVersion `json:"versions"`
}

type AdminVersion struct {
	Part    string `json:"part" enum:"popcan,phone"`
	Version string `json:"version" doc:"The version of Popcan, or the digest of the phone's image"`
	Since   int64  `json:"since"`
}

type AdminCheck struct {
	ID      string `json:"id"`
	Status  string `json:"status" enum:"ok,warn,fail"`
	Detail  string `json:"detail"`
	Short   bool   `json:"short,omitempty" doc:"Only of memory: it is short now. A machine that is small has a warning without this"`
	FreeMiB int    `json:"freeMiB,omitempty" doc:"With short: how much memory is available"`
}

type Service struct {
	db       *sql.DB
	q        *db.Queries
	data     string
	version  string
	now      func() time.Time
	started  time.Time
	probe    doctor.Probe
	phones   []func(context.Context) doctor.Result
	secrets  []string
	resets   []func(context.Context) error
	mayReset func(context.Context) error
	forget   func(context.Context) (Forgotten, error)
	ended    func(context.Context)
	restart  Restart
}

type Options struct {
	DB      *sql.DB
	Q       *db.Queries
	DataDir string
	Version string
	Now     func() time.Time
	Probe   doctor.Probe
	// Phone answers why the phone is not up; a result without a detail is left out.
	Phone func(context.Context) doctor.Result
	// PhoneBackup answers the same way when the phone has no backup elsewhere.
	PhoneBackup func(context.Context) doctor.Result
	// AppCopies answers the same way when a copy of a server app stays behind.
	AppCopies func(context.Context) doctor.Result
	// NoBackup answers the same way when something was never backed up.
	NoBackup func(context.Context) doctor.Result
	Secrets  []string
	Forget   func(ctx context.Context) (Forgotten, error)
	// Ended is told after sessions were ended.
	Ended func(ctx context.Context)
}

func New(o Options) *Service {
	sec := slices.Clone(o.Secrets)
	slices.Sort(sec)
	return &Service{db: o.DB, q: o.Q, data: o.DataDir, version: o.Version, now: o.Now, started: o.Now(), probe: o.Probe, phones: []func(context.Context) doctor.Result{o.Phone, o.PhoneBackup, o.AppCopies, o.NoBackup}, secrets: sec, forget: o.Forget, ended: o.Ended}
}

// MayReset sets what can still speak against a reset, before anything is erased.
func (s *Service) MayReset(f func(context.Context) error) { s.mayReset = f }

func (s *Service) OnReset(f func(context.Context) error) { s.resets = append(s.resets, f) }

func sessionKey(hash string) string { return hash[:min(len(hash), sessionID)] }

func (s *Service) Sessions(ctx context.Context, current string) ([]AdminSession, error) {
	rows, err := s.q.ListSessions(ctx, s.now().Unix())
	if err != nil {
		return nil, err
	}
	cur := ""
	if current != "" {
		cur = auth.HashToken(current)
	}
	out := make([]AdminSession, 0, min(len(rows), maxSessions))
	for _, r := range rows {
		if len(out) == maxSessions {
			break
		}
		out = append(out, AdminSession{ID: sessionKey(r.TokenHash), Created: r.CreatedAt, Expires: r.ExpiresAt, UserAgent: textcap.Line(r.UserAgent, 200), Current: r.TokenHash == cur})
	}
	slices.SortStableFunc(out, func(a, b AdminSession) int {
		switch {
		case a.Current != b.Current:
			if a.Current {
				return -1
			}
			return 1
		case a.Created != b.Created:
			return int(b.Created - a.Created)
		}
		return strings.Compare(a.ID, b.ID)
	})
	return out, nil
}

func (s *Service) sessionsEnded(ctx context.Context) {
	if s.ended != nil {
		s.ended(ctx)
	}
}

func (s *Service) RevokeSession(ctx context.Context, id, current string) error {
	if len(id) != sessionID {
		return ErrNotFound
	}
	rows, err := s.q.ListSessions(ctx, s.now().Unix())
	if err != nil {
		return err
	}
	for _, r := range rows {
		if sessionKey(r.TokenHash) != id {
			continue
		}
		if current != "" && r.TokenHash == auth.HashToken(current) {
			return ErrCurrent
		}
		defer s.sessionsEnded(ctx)
		return s.q.DeleteSession(ctx, r.TokenHash)
	}
	return ErrNotFound
}

func (s *Service) RevokeOtherSessions(ctx context.Context, current string) (int, error) {
	rows, err := s.q.ListSessions(ctx, s.now().Unix())
	if err != nil {
		return 0, err
	}
	defer s.sessionsEnded(ctx)
	cur := auth.HashToken(current)
	n := 0
	for _, r := range rows {
		if r.TokenHash == cur {
			continue
		}
		if err := s.q.DeleteSession(ctx, r.TokenHash); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}

func (s *Service) Tokens(ctx context.Context) ([]AdminToken, error) {
	rows, err := s.q.ListAPITokens(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]AdminToken, 0, min(len(rows), maxTokens))
	for _, r := range rows {
		if len(out) == maxTokens {
			break
		}
		t := AdminToken{ID: r.ID, Name: textcap.Line(r.Name, 80), Created: r.CreatedAt, LastUsed: r.LastUsedAt.Int64, Expires: r.ExpiresAt.Int64, WhileUsed: r.IdleSeconds > 0, Revoked: r.RevokedAt.Int64, Autonomous: r.Autonomous == 1, Cards: r.Cards == 1, Mode: r.Mode, ChatRights: r.ChatRights, Widget: r.Widget.String, Scopes: []string{}}
		_ = json.Unmarshal([]byte(r.Scopes), &t.Scopes)
		if t.Scopes == nil {
			t.Scopes = []string{}
		}
		slices.Sort(t.Scopes)
		out = append(out, t)
	}
	return out, nil
}

func (s *Service) About(ctx context.Context) AdminAbout {
	a := AdminAbout{Version: s.version, Go: runtime.Version(), OS: runtime.GOOS, Arch: runtime.GOARCH, Started: s.started.Unix(), DataDir: s.data}
	for _, suffix := range []string{"", "-wal"} {
		if st, err := os.Stat(filepath.Join(s.data, "popcan.db"+suffix)); err == nil {
			a.DBBytes += st.Size()
		}
	}
	_ = s.db.QueryRowContext(ctx, "SELECT COALESCE(MAX(version_id), 0) FROM goose_db_version").Scan(&a.Migration)
	a.Versions = []AdminVersion{}
	for _, part := range []string{"popcan", "phone"} {
		if v, err := s.q.VersionGet(ctx, part); err == nil {
			a.Versions = append(a.Versions, AdminVersion{Part: v.Part, Version: v.Version, Since: v.Since})
		}
	}
	return a
}

func (s *Service) Doctor(ctx context.Context) []AdminCheck {
	out := []AdminCheck{}
	for _, look := range s.phones {
		if look == nil {
			continue
		}
		if r := look(ctx); r.Detail != "" {
			out = append(out, AdminCheck{ID: r.ID, Status: string(r.Status), Detail: r.Detail})
		}
	}
	if s.probe == nil {
		return out
	}
	for _, r := range doctor.Evaluate(s.probe) {
		out = append(out, AdminCheck{ID: r.ID, Status: string(r.Status), Detail: r.Detail, Short: r.Short, FreeMiB: r.FreeMiB})
	}
	return out
}

func (s *Service) userTables(ctx context.Context, conn interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
},
) ([]string, error) {
	rows, err := conn.QueryContext(ctx, "SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%' AND name != 'goose_db_version' ORDER BY name")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

func quote(name string) string { return `"` + strings.ReplaceAll(name, `"`, `""`) + `"` }

func (s *Service) Export(ctx context.Context, w io.Writer) error {
	dir, err := os.MkdirTemp(s.data, ".export-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	snap := filepath.Join(dir, "popcan.db")
	if _, err := s.db.ExecContext(ctx, "VACUUM INTO ?", snap); err != nil {
		return err
	}
	if err := s.scrub(ctx, snap); err != nil {
		return err
	}
	at := s.now()
	manifest, _ := json.Marshal(map[string]any{
		"format":   1,
		"kind":     "export",
		"id":       ids.New("ex_"),
		"created":  at.Unix(),
		"version":  s.version,
		"contains": []string{"database"},
		"omits":    []string{"sessions", "api tokens", "setup links", "password hash", "passkeys", "recovery codes", "help links", "browsers that get push notifications", "secret settings", "secrets hidden in widgets", "the phone's certificate and network keys", "VPN configurations", "webhook addresses", "the key that signs the audit log", "the key that signs people in to server apps", "Stash key (Stash values stay sealed)", "backup keys", "device data"},
	})
	gz := gzip.NewWriter(w)
	tw := tar.NewWriter(gz)
	if err := addFile(tw, "popcan.db", snap, at); err != nil {
		return err
	}
	if err := tw.WriteHeader(&tar.Header{Name: "manifest.json", Mode: 0o600, Size: int64(len(manifest)), ModTime: at, Typeflag: tar.TypeReg}); err != nil {
		return err
	}
	if _, err := tw.Write(manifest); err != nil {
		return err
	}
	return errors.Join(tw.Close(), gz.Close())
}

func addFile(tw *tar.Writer, name, path string, at time.Time) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return err
	}
	if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o600, Size: st.Size(), ModTime: at, Typeflag: tar.TypeReg}); err != nil {
		return err
	}
	_, err = io.CopyN(tw, f, st.Size())
	return err
}

// scrubs take what gives access to anything out of an export. TestEveryKeyColumnIsKeptOrScrubbed names every column.
var scrubs = []string{
	"DELETE FROM sessions",
	"DELETE FROM setup_tokens",
	"DELETE FROM api_tokens",
	"DELETE FROM mcp_service_keys",
	"DELETE FROM passkeys",
	"DELETE FROM people_passkeys",
	"DELETE FROM people_sessions",
	"DELETE FROM people_invites",
	"DELETE FROM door_sessions",
	"DELETE FROM device_keys",
	"DELETE FROM door_key",
	"DELETE FROM oidc_keys",
	"DELETE FROM push_devices",
	"DELETE FROM push_notes",
	"DELETE FROM recovery_codes",
	"DELETE FROM help_links",
	"DELETE FROM page_links",
	"DELETE FROM published_pages",
	"DELETE FROM device_ca",
	"DELETE FROM device_net",
	"DELETE FROM endpoint",
	"DELETE FROM link_exports",
	"DELETE FROM rendered_views",
	"UPDATE owner SET password_hash = ''",
	"UPDATE devices SET sidecar_token = ''",
	"UPDATE vpn_exits SET config = '{}'",
	"UPDATE tel_accounts SET hook_id = id",
	"UPDATE signin_requests SET sealed_key = x'', nonce = ''",
	"DELETE FROM app_posts WHERE person != ''",
	"UPDATE app_posts SET code = '', link = ''",
}

func (s *Service) scrub(ctx context.Context, path string) error {
	x, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		return err
	}
	defer x.Close()
	for _, st := range scrubs {
		if _, err := x.ExecContext(ctx, st); err != nil {
			return err
		}
	}
	if err := scrubWidgets(ctx, x); err != nil {
		return err
	}
	for _, k := range s.secrets {
		if _, err := x.ExecContext(ctx, "DELETE FROM settings WHERE key = ?", k); err != nil {
			return err
		}
	}
	_, err = x.ExecContext(ctx, "VACUUM")
	return err
}

func scrubWidgets(ctx context.Context, x *sql.DB) error {
	rows, err := x.QueryContext(ctx, "SELECT id, blocks FROM widgets WHERE instr(blocks, 'reveal') > 0")
	if err != nil {
		return err
	}
	defer rows.Close()
	clean := map[string]string{}
	for rows.Next() {
		var id, raw string
		if err := rows.Scan(&id, &raw); err != nil {
			return err
		}
		clean[id] = "[]"
		var bs widgetdef.Blocks
		if json.Unmarshal([]byte(raw), &bs) == nil {
			if b, err := json.Marshal(widgetdef.WithoutSecrets(bs)); err == nil {
				clean[id] = string(b)
			}
		}
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return err
	}
	for id, blocks := range clean {
		if _, err := x.ExecContext(ctx, "UPDATE widgets SET blocks = ? WHERE id = ?", blocks, id); err != nil {
			return err
		}
	}
	return nil
}

// seeds put back what a new database starts with.
var seeds = []string{
	"DELETE FROM sqlite_sequence WHERE name != 'goose_db_version'",
	"INSERT INTO collection_counter (id, n) VALUES (1, 0)",
	"INSERT INTO holes_state (id) VALUES (1)",
	"INSERT INTO play_checks (id) VALUES (1)",
	"INSERT INTO speech_program (id) VALUES (1)",
	"INSERT INTO schedule_seed (id, seed) VALUES (1, lower(hex(randomblob(16))))",
}

func (s *Service) Reset(ctx context.Context, confirm string) error {
	if confirm != ResetPhrase {
		return ErrConfirm
	}
	if s.mayReset != nil {
		if err := s.mayReset(ctx); err != nil {
			return err
		}
	}
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, "PRAGMA defer_foreign_keys = ON"); err != nil {
		return err
	}
	tables, err := s.userTables(ctx, tx)
	if err != nil {
		return err
	}
	for _, t := range tables {
		if _, err := tx.ExecContext(ctx, "DELETE FROM "+quote(t)); err != nil {
			return err
		}
	}
	for _, st := range seeds {
		if _, err := tx.ExecContext(ctx, st); err != nil {
			return err
		}
	}
	if err := s.markReset(); err != nil {
		return err
	}
	if err := errors.Join(tx.Commit(), conn.Close()); err != nil {
		return err
	}
	// The database is empty: from here a request that ends early or a step that fails must not keep the rest.
	ctx = context.WithoutCancel(ctx)
	s.sessionsEnded(ctx)
	cut := s.cutLog(ctx)
	if err := s.runResets(ctx); err != nil || cut != nil {
		return errors.Join(cut, err)
	}
	return os.Remove(s.resetMark())
}

// cutLog empties the write-ahead log, where what was deleted still stands. SQLite tells a busy database in the row alone.
func (s *Service) cutLog(ctx context.Context) error {
	var busy, all, done int
	if err := s.db.QueryRowContext(ctx, "PRAGMA wal_checkpoint(TRUNCATE)").Scan(&busy, &all, &done); err != nil {
		return err
	}
	if busy != 0 {
		return errors.New("the log of the database is in use and was not emptied")
	}
	return nil
}

// ResetMark is there from the moment a reset empties the database until nothing of the former owner is left.
const ResetMark = "reset.begun"

func (s *Service) resetMark() string { return filepath.Join(s.data, ResetMark) }

func (s *Service) markReset() error {
	f, err := os.OpenFile(s.resetMark(), os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	if err := errors.Join(f.Sync(), f.Close()); err != nil {
		return err
	}
	dir, err := os.Open(s.data)
	if err != nil {
		return err
	}
	return errors.Join(dir.Sync(), dir.Close())
}

func (s *Service) runResets(ctx context.Context) error {
	var errs []error
	for _, f := range s.resets {
		errs = append(errs, f(ctx))
	}
	return errors.Join(errs...)
}

// ResetUnfinished says that a reset emptied the database and was cut off before the rest was gone. With an owner the
// database was never emptied, or somebody has set the server up since. It leaves the mark, since a reset of a running server
// may be about to empty the database.
func ResetUnfinished(ctx context.Context, q *db.Queries, data string) (bool, error) {
	mark := filepath.Join(data, ResetMark)
	if _, err := os.Stat(mark); errors.Is(err, os.ErrNotExist) {
		return false, nil
	} else if err != nil {
		return false, err
	}
	switch _, err := q.GetOwner(ctx); {
	case err == nil:
		return false, nil
	case !errors.Is(err, sql.ErrNoRows):
		return false, err
	}
	return true, nil
}

// FinishReset does at a start what a reset that was cut off left undone.
func (s *Service) FinishReset(ctx context.Context) error {
	left, err := ResetUnfinished(ctx, s.q, s.data)
	if err == nil && left {
		err = s.runResets(ctx)
	}
	if err != nil {
		return err
	}
	if err := os.Remove(s.resetMark()); !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}
