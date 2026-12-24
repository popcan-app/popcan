package link

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/contracts/contractstest"
	"github.com/popcan-app/contracts/dns"
	"github.com/popcan-app/contracts/id"

	"github.com/popcan-app/popcan/internal/api/apitest"
	"github.com/popcan-app/popcan/internal/secrets"
	"github.com/popcan-app/popcan/internal/secrets/memory"
	"github.com/popcan-app/popcan/internal/secrets/stash"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/store/storetest"
	"github.com/popcan-app/popcan/internal/vault"
)

func openStore(t *testing.T) *store.Store {
	t.Helper()
	st, err := store.Open(t.Context(), storetest.File(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

func fixturePhrase(t *testing.T, n int) (string, string) {
	t.Helper()
	ident, err := contractstest.Identity(n)
	if err != nil {
		t.Fatal(err)
	}
	return ident.Mnemonic(), ident.ID()
}

func TestKeeperCreateRestoreForget(t *testing.T) {
	ctx := t.Context()
	st := openStore(t)
	mem := memory.New()
	k := NewKeeper(st.Q, mem, nil, contractstest.Epoch)
	if _, err := k.Signer(ctx); !errors.Is(err, ErrNoIdentity) {
		t.Fatalf("empty keeper signed: %v", err)
	}
	phrase, popID, err := k.Create(ctx, false)
	if err != nil {
		t.Fatal(err)
	}
	if n := len(strings.Fields(phrase)); n != 12 || id.Words != 12 {
		t.Fatalf("phrase has %d words", n)
	}
	if s, err := k.Signer(ctx); err != nil || s.ID() != popID {
		t.Fatalf("signer %v", err)
	}
	if _, _, err := k.Create(ctx, false); !errors.Is(err, ErrHasIdentity) {
		t.Fatalf("second create without replace: %v", err)
	}
	other, otherID := fixturePhrase(t, 2)
	if _, err := k.Restore(ctx, other, false); !errors.Is(err, ErrHasIdentity) {
		t.Fatalf("restore over an ID without replace: %v", err)
	}
	got, err := k.Restore(ctx, "  "+strings.ToUpper(other)+"\n", true)
	if err != nil || got != otherID {
		t.Fatalf("restore %q %v", got, err)
	}
	if mem.Len() != 1 {
		t.Fatalf("replaced phrase kept: %d secrets", mem.Len())
	}
	fresh := NewKeeper(st.Q, mem, nil, contractstest.Epoch)
	if s, err := fresh.Signer(ctx); err != nil || s.ID() != otherID {
		t.Fatalf("restart lost the ID: %v", err)
	}
	if err := k.Forget(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := k.Signer(ctx); !errors.Is(err, ErrNoIdentity) {
		t.Fatalf("forgotten ID still signs: %v", err)
	}
	if mem.Len() != 0 {
		t.Fatal("forget left the phrase in the store")
	}
	if err := k.Forget(ctx); err != nil {
		t.Fatalf("forget twice: %v", err)
	}
}

func TestKeeperRefusesBadPhrases(t *testing.T) {
	ctx := t.Context()
	st := openStore(t)
	mem := memory.New()
	k := NewKeeper(st.Q, mem, nil, contractstest.Epoch)
	good, _ := fixturePhrase(t, 1)
	words := strings.Fields(good)
	swapped := badChecksum(t, words)
	cases := map[string]struct {
		phrase, reason string
		position       int
	}{
		"empty":          {"", PhraseWordCount, 0},
		"eleven":         {strings.Join(words[:11], " "), PhraseWordCount, 0},
		"thirteen":       {good + " " + words[0], PhraseWordCount, 0},
		"twenty-four":    {good + " " + good, PhraseWordCount, 0},
		"oversized":      {strings.Repeat("abandon ", 200), PhraseWordCount, 0},
		"giant":          {strings.Repeat("a", 1<<20), PhraseWordCount, 0},
		"unknown":        {strings.Join(append(append([]string{}, words[:4]...), append([]string{"popcanx"}, words[5:]...)...), " "), PhraseUnknownWord, 5},
		"checksum":       {strings.Join(swapped, " "), PhraseChecksum, 0},
		"nul":            {strings.Replace(good, " ", "\x00", 1), PhraseWordCount, 0},
		"bidi":           {"\u202e" + good, PhraseUnknownWord, 1},
		"sql":            {"'; DROP TABLE link_identity; --", PhraseWordCount, 0},
		"zero-width":     {strings.Replace(good, " ", " \u200b", 1), PhraseUnknownWord, 2},
		"fullwidth word": {strings.Replace(good, words[0], "\uff41\uff42\uff41\uff4e\uff44\uff4f\uff4e", 1), PhraseUnknownWord, 1},
	}
	for name, c := range cases {
		_, err := k.Restore(ctx, c.phrase, true)
		pe, ok := errors.AsType[*PhraseError](err)
		if !ok {
			t.Fatalf("%s: %v", name, err)
		}
		if pe.Reason != c.reason || pe.Position != c.position {
			t.Fatalf("%s: got %+v want %s/%d", name, pe, c.reason, c.position)
		}
		if strings.Contains(err.Error(), words[2]) {
			t.Fatalf("%s: the error echoes the phrase", name)
		}
	}
	if mem.Len() != 0 {
		t.Fatal("a refused phrase was stored")
	}
	if _, err := st.Q.LinkIdentityGet(ctx); err == nil {
		t.Fatal("a refused phrase left an ID")
	}
}

func badChecksum(t *testing.T, words []string) []string {
	t.Helper()
	for _, w := range []string{"abandon", "ability", "able", "about", "above", "absent", "absorb", "abstract"} {
		out := append([]string{}, words...)
		out[len(out)-1] = w
		if _, err := id.ParseMnemonic(strings.Join(out, " ")); errors.Is(err, id.ErrChecksum) {
			return out
		}
	}
	t.Fatal("no checksum-breaking word found")
	return nil
}

func TestKeeperRefusesTamperedStash(t *testing.T) {
	ctx := t.Context()
	st := openStore(t)
	mem := memory.New()
	k := NewKeeper(st.Q, mem, nil, contractstest.Epoch)
	if _, _, err := k.Create(ctx, false); err != nil {
		t.Fatal(err)
	}
	row, err := st.Q.LinkIdentityGet(ctx)
	if err != nil {
		t.Fatal(err)
	}
	other, _ := fixturePhrase(t, 3)
	if _, err := mem.Put(ctx, row.SecretID, secrets.Secret{Name: keeperName, Value: other}); err != nil {
		t.Fatal(err)
	}
	if _, err := NewKeeper(st.Q, mem, nil, contractstest.Epoch).Signer(ctx); !errors.Is(err, ErrNoIdentity) {
		t.Fatalf("a swapped phrase signed as another ID: %v", err)
	}
	if _, err := mem.Put(ctx, row.SecretID, secrets.Secret{Name: keeperName, Value: "not a phrase"}); err != nil {
		t.Fatal(err)
	}
	if _, err := NewKeeper(st.Q, mem, nil, contractstest.Epoch).Signer(ctx); !errors.Is(err, ErrNoIdentity) {
		t.Fatalf("a broken phrase signed: %v", err)
	}
	_ = mem.Delete(ctx, row.SecretID)
	if _, err := NewKeeper(st.Q, mem, nil, contractstest.Epoch).Signer(ctx); !errors.Is(err, ErrNoIdentity) {
		t.Fatalf("a deleted phrase signed: %v", err)
	}
	if err := st.Q.LinkIdentityPut(ctx, db.LinkIdentityPutParams{SecretID: row.SecretID, PopID: "pop1garbage", CreatedAt: 1}); err != nil {
		t.Fatal(err)
	}
	if _, err := NewKeeper(st.Q, mem, nil, contractstest.Epoch).Signer(ctx); !errors.Is(err, ErrNoIdentity) {
		t.Fatalf("garbage row signed: %v", err)
	}
}

func TestKeeperRefusesShortEntropy(t *testing.T) {
	st := openStore(t)
	k := NewKeeper(st.Q, memory.New(), bytes.NewReader([]byte{1, 2, 3}), contractstest.Epoch)
	if _, _, err := k.Create(t.Context(), false); err == nil {
		t.Fatal("created an ID from 3 bytes of entropy")
	}
}

func TestKeeperSealsThePhraseInStash(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	dbPath := storetest.In(t, dir)
	st, err := store.Open(ctx, dbPath)
	if err != nil {
		t.Fatal(err)
	}
	keyPath := filepath.Join(dir, "stash.key")
	v := vault.New(st, vault.NewKeyring(keyPath), time.Now, func(string) string { return "" })
	k := NewKeeper(st.Q, stash.New(v), nil, contractstest.Epoch)
	phrase, popID, err := k.Create(ctx, false)
	if err != nil {
		t.Fatal(err)
	}
	if s, err := NewKeeper(st.Q, stash.New(v), nil, contractstest.Epoch).Signer(ctx); err != nil || s.ID() != popID {
		t.Fatalf("reopen from stash: %v", err)
	}
	info, err := os.Stat(keyPath)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("stash key mode %v %v", info.Mode(), err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{dbPath, dbPath + "-wal"} {
		raw, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		if bytes.Contains(raw, []byte(phrase)) || bytes.Contains(raw, []byte(strings.Join(strings.Fields(phrase)[:3], " "))) {
			t.Fatalf("%s holds the phrase in the clear", filepath.Base(f))
		}
	}
}

func TestServiceIDChangeDropsOldState(t *testing.T) {
	r := setup(t, true)
	k := NewKeeper(r.st.Q, memory.New(), nil, contractstest.Epoch)
	r.svc.opt.Identity = k
	ctx := t.Context()
	phrase, _ := fixturePhrase(t, 1)
	if _, err := r.svc.RestoreID(ctx, phrase, false); err != nil {
		t.Fatal(err)
	}
	r.fetch.bundle, r.fetch.state = seal(t, sampleBundle(3)), r.state(t, 1)
	if err := r.svc.Refresh(ctx); err != nil {
		t.Fatal(err)
	}
	if _, st := r.svc.current(ctx); st == nil {
		t.Fatal("no state after refresh")
	}
	created, err := r.svc.CreateID(ctx, true)
	if err != nil {
		t.Fatal(err)
	}
	if _, st := r.svc.current(ctx); st != nil {
		t.Fatal("the old ID's state survived a new ID")
	}
	if got := r.svc.Status(ctx); !got.Identity || got.ID != created.ID || got.ShortID != id.Short(created.ID) {
		t.Fatalf("status %+v", got)
	}
	if err := r.svc.ForgetID(ctx); err != nil {
		t.Fatal(err)
	}
	if got := r.svc.Status(ctx); got.Identity || got.ID != "" {
		t.Fatalf("status after forget %+v", got)
	}
}

type recentSignIns struct{ at time.Time }

func (s *recentSignIns) SignedInAt(context.Context, string) (time.Time, error) { return s.at, nil }

func TestIDAPI(t *testing.T) {
	var logs bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(prev) })

	r := setup(t, true)
	r.svc.opt.Log = slog.Default()
	r.svc.opt.Identity = NewKeeper(r.st.Q, memory.New(), nil, contractstest.Epoch)
	now := contractstest.Epoch()
	si := &recentSignIns{at: now.Add(-time.Minute)}
	e := apitest.New(t)
	Register(e.API, r.svc, Auth{SignIns: si, Window: func(context.Context) time.Duration { return 10 * time.Minute }})
	e.Start()

	if code, _ := e.Do(http.MethodPost, "/api/v1/link/id/create", ""); code != http.StatusUnauthorized {
		t.Fatalf("anonymous create: %d", code)
	}
	e.Owner()
	code, body := e.Do(http.MethodPost, "/api/v1/link/id/create", "")
	if code != http.StatusOK {
		t.Fatalf("create %d %s", code, body)
	}
	var created LinkCreatedID
	if err := json.Unmarshal([]byte(body), &created); err != nil || len(strings.Fields(created.Phrase)) != 12 || created.ShortID == "" {
		t.Fatalf("create body %v", err)
	}
	phrase := created.Phrase
	if code, _ := e.Do(http.MethodPost, "/api/v1/link/id/create", "{}"); code != http.StatusConflict {
		t.Fatalf("second create: %d", code)
	}
	_, status := e.Do(http.MethodGet, "/api/v1/link", "")
	if !strings.Contains(status, created.ID) || strings.Contains(status, phrase) {
		t.Fatalf("status %s", status)
	}
	words := strings.Fields(phrase)
	short := strings.Join(words[:11], " ")
	code, body = e.Do(http.MethodPost, "/api/v1/link/id/restore", `{"phrase":"`+short+`","replace":true}`)
	if code != http.StatusUnprocessableEntity || !strings.Contains(body, PhraseWordCount) || strings.Contains(body, words[2]+" "+words[3]) {
		t.Fatalf("eleven words %d %s", code, body)
	}
	swapped := append([]string{}, words...)
	swapped[len(swapped)-1] = "zzzz"
	code, body = e.Do(http.MethodPost, "/api/v1/link/id/restore", `{"phrase":"`+strings.Join(swapped, " ")+`","replace":true}`)
	if code != http.StatusUnprocessableEntity || !strings.Contains(body, PhraseUnknownWord+":12") || strings.Contains(body, "zzzz") {
		t.Fatalf("unknown word %d %s", code, body)
	}
	if code, _ := e.Do(http.MethodPost, "/api/v1/link/id/restore", `{"phrase":"`+strings.Repeat("a", 1025)+`"}`); code != http.StatusUnprocessableEntity {
		t.Fatalf("oversized phrase: %d", code)
	}
	if code, _ := e.Do(http.MethodPost, "/api/v1/link/id/restore", `{"phrase":"`+phrase+`"}`); code != http.StatusConflict {
		t.Fatalf("restore over an ID without replace: %d", code)
	}
	other, otherID := fixturePhrase(t, 2)
	code, body = e.Do(http.MethodPost, "/api/v1/link/id/restore", `{"phrase":"`+other+`","replace":true}`)
	if code != http.StatusOK || !strings.Contains(body, otherID) || strings.Contains(body, other) {
		t.Fatalf("restore %d %s", code, body)
	}

	si.at = now.Add(-time.Hour)
	for _, p := range []string{"/api/v1/link/id/create", "/api/v1/link/id/forget"} {
		if code, _ := e.Do(http.MethodPost, p, `{"replace":true}`); code != http.StatusPreconditionRequired {
			t.Fatalf("stale session %s: %d", p, code)
		}
	}
	if code, _ := e.Do(http.MethodPost, "/api/v1/link/id/restore", `{"phrase":"`+phrase+`","replace":true}`); code != http.StatusPreconditionRequired {
		t.Fatalf("stale session restore: %d", code)
	}
	si.at = now
	_, tok, _ := e.Auth.CreateAPIToken(t.Context(), "mcp", []string{"link.*"})
	owner := e.Token
	e.Token = tok
	if code, _ := e.Do(http.MethodPost, "/api/v1/link/id/create", `{"replace":true}`); code != http.StatusForbidden {
		t.Fatalf("token create: %d", code)
	}
	e.Token = owner
	if code, _ := e.Do(http.MethodPost, "/api/v1/link/id/forget", ""); code != http.StatusNoContent {
		t.Fatalf("forget: %d", code)
	}
	if _, status := e.Do(http.MethodGet, "/api/v1/link", ""); strings.Contains(status, otherID) {
		t.Fatal("forgotten ID still shown")
	}
	for _, secret := range []string{phrase, other, words[0] + " " + words[1]} {
		if strings.Contains(logs.String(), secret) {
			t.Fatal("a phrase reached the logs")
		}
	}
}

func TestKeeperDNSKeyFollowsTheID(t *testing.T) {
	ctx := t.Context()
	k := NewKeeper(openStore(t).Q, memory.New(), nil, contractstest.Epoch)
	if _, err := k.DNSKey(ctx); !errors.Is(err, ErrNoIdentity) {
		t.Fatalf("no ID gave a DNS key: %v", err)
	}
	phrase, _ := fixturePhrase(t, 1)
	if _, err := k.Restore(ctx, phrase, false); err != nil {
		t.Fatal(err)
	}
	got, err := k.DNSKey(ctx)
	if err != nil {
		t.Fatal(err)
	}
	want, _ := dns.DeriveKey(phrase)
	if !got.Equal(want) {
		t.Fatal("DNS key is not derived from the ID phrase")
	}
	ident, _ := id.FromMnemonic(phrase)
	if pub, _ := got.Public().(ed25519.PublicKey); pub.Equal(ident.PublicKey()) {
		t.Fatal("DNS key equals the ID key")
	}
	other, _ := fixturePhrase(t, 2)
	if _, err := k.Restore(ctx, other, true); err != nil {
		t.Fatal(err)
	}
	again, _ := k.DNSKey(ctx)
	if again.Equal(got) {
		t.Fatal("DNS key kept after the ID changed")
	}
	if err := k.Forget(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := k.DNSKey(ctx); !errors.Is(err, ErrNoIdentity) {
		t.Fatal("DNS key outlived the ID")
	}
}
