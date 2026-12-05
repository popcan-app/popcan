package audit

import (
	"bufio"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"strconv"
	"time"

	"github.com/popcan-app/popcan/internal/store/db"
)

const (
	MaxPage     = 200
	KeepFor     = 365 * 24 * time.Hour
	maxField    = 100
	exportBatch = 500
	maxExport   = 1_000_000
)

var ErrBadCursor = errors.New("audit: bad cursor")

type AuditEntry struct {
	ID     int64  `json:"id"`
	At     int64  `json:"at"`
	Actor  string `json:"actor"`
	Action string `json:"action"`
	Target string `json:"target,omitempty"`
	Status int    `json:"status,omitempty"`
}

type Signer interface {
	PublicKey() ed25519.PublicKey
	Sign(msg []byte) []byte
}

type Log struct {
	q      *db.Queries
	now    func() time.Time
	signer Signer
}

func New(q *db.Queries, now func() time.Time, signer Signer) *Log {
	return &Log{q: q, now: now, signer: signer}
}

func safe(s string) string {
	if len(s) > maxField {
		return ""
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c < 'a' || c > 'z') && (c < 'A' || c > 'Z') && (c < '0' || c > '9') && c != '-' && c != '_' && c != '.' && c != ':' {
			return ""
		}
	}
	return s
}

func (l *Log) Record(ctx context.Context, actor, action, target string, status int) error {
	action = safe(action)
	if action == "" {
		return nil
	}
	return l.q.AddAudit(ctx, db.AddAuditParams{At: l.now().Unix(), Actor: safe(actor), Action: action, Target: safe(target), Detail: strconv.Itoa(status)})
}

func entry(r db.Audit) AuditEntry {
	st, _ := strconv.Atoi(r.Detail)
	return AuditEntry{ID: r.ID, At: r.At, Actor: r.Actor, Action: r.Action, Target: r.Target, Status: st}
}

func (l *Log) List(ctx context.Context, before int64, limit int) ([]AuditEntry, error) {
	if before < 0 {
		return nil, ErrBadCursor
	}
	if before == 0 {
		before = 1 << 62
	}
	if limit <= 0 || limit > MaxPage {
		limit = MaxPage
	}
	rows, err := l.q.ListAudit(ctx, db.ListAuditParams{ID: before, Limit: int64(limit)})
	if err != nil {
		return nil, err
	}
	out := make([]AuditEntry, 0, len(rows))
	for _, r := range rows {
		out = append(out, entry(r))
	}
	return out, nil
}

func (l *Log) Count(ctx context.Context) (int64, error) { return l.q.CountAudit(ctx) }

func (l *Log) Prune(ctx context.Context) (int64, error) {
	return l.q.PruneAudit(ctx, l.now().Add(-KeepFor).Unix())
}

type AuditTrailer struct {
	Entries   int    `json:"entries"`
	SHA256    string `json:"sha256"`
	PublicKey string `json:"publicKey"`
	Signature string `json:"signature"`
	At        int64  `json:"at"`
}

func (l *Log) Export(ctx context.Context, w io.Writer) error {
	bw := bufio.NewWriter(w)
	h := sha256.New()
	out := io.MultiWriter(bw, h)
	enc := json.NewEncoder(out)
	var after int64
	n := 0
	for n < maxExport {
		rows, err := l.q.ListAuditAfter(ctx, db.ListAuditAfterParams{ID: after, Limit: exportBatch})
		if err != nil {
			return err
		}
		for _, r := range rows {
			if err := enc.Encode(entry(r)); err != nil {
				return err
			}
			after = r.ID
			n++
		}
		if len(rows) < exportBatch {
			break
		}
	}
	sum := h.Sum(nil)
	t := AuditTrailer{Entries: n, SHA256: hex.EncodeToString(sum), At: l.now().Unix()}
	if l.signer != nil {
		t.PublicKey = base64.RawURLEncoding.EncodeToString(l.signer.PublicKey())
		t.Signature = base64.RawURLEncoding.EncodeToString(l.signer.Sign(sum))
	}
	if err := json.NewEncoder(bw).Encode(struct {
		Trailer AuditTrailer `json:"trailer"`
	}{t}); err != nil {
		return err
	}
	return bw.Flush()
}

func Verify(pub ed25519.PublicKey, t AuditTrailer) bool {
	sum, err := hex.DecodeString(t.SHA256)
	if err != nil {
		return false
	}
	sig, err := base64.RawURLEncoding.DecodeString(t.Signature)
	if err != nil {
		return false
	}
	return ed25519.Verify(pub, sum, sig)
}
