package backup

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"io"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/api/apitest"
	"github.com/popcan-app/popcan/internal/backup/export"
	"github.com/popcan-app/popcan/internal/backup/places"
	"github.com/popcan-app/popcan/internal/fleet"
)

func (o *ownStub) AcceptPlace(_ context.Context, id string, _ places.Off) (BackupPlaceTest, error) {
	return BackupPlaceTest{}, o.did("accept", id)
}
func (o *ownStub) DismissPlaces(context.Context) error      { return o.did("dismiss") }
func (o *ownStub) Move(context.Context) (BackupMove, error) { return BackupMove{}, o.did("move") }
func (o *ownStub) StartMove(_ context.Context, id string, _ bool) (BackupMove, error) {
	return BackupMove{}, o.did("start-move", id)
}
func (o *ownStub) DropMove(context.Context) error { return o.did("drop-move") }
func (o *ownStub) OpenMove(id string) (MoveFile, error) {
	if id != "mv" {
		return MoveFile{}, ErrNotFound
	}
	return MoveFile{strings.NewReader("0123456789"), "a.popcan", func() {}}, nil
}

func (r *rig) wants(state string) BackupArrival {
	r.t.Helper()
	r.svc.Wait()
	x := r.Arrival(r.t.Context())
	if x.State != state {
		r.t.Fatalf("%+v, want %s", x, state)
	}
	return x
}

func (r *rig) fileOf(id string, phone ...bool) (string, []byte) {
	r.t.Helper()
	packed := 0
	r.o.Packed = func() { packed++ }
	if _, err := r.StartMove(r.t.Context(), id, slices.Contains(phone, true)); err != nil {
		r.t.Fatal(err)
	}
	r.svc.Wait()
	x, err := r.Move(r.t.Context())
	if err != nil || x.State != "ready" || !export.Valid(x.Name) || packed != 1 {
		r.t.Fatalf("%+v %d %v", x, packed, err)
	}
	f, err := r.OpenMove(x.ID)
	if err != nil {
		r.t.Fatal(err)
	}
	b, err := io.ReadAll(f)
	if err != nil || f.Close() != nil || int64(len(b)) != x.Bytes {
		r.t.Fatal(len(b), x.Bytes, err)
	}
	return x.Name, b
}

func (r *rig) keyText() string { return r.keyNow().Key }

func (r *rig) next() *rig {
	n := rigged(r.t)
	n.real, n.c.t = r.real, r.c.t
	n.wire()
	return n
}

func (r *rig) opened(key string) BackupArrival {
	r.t.Helper()
	if _, err := r.OpenArrival(r.t.Context(), key); err != nil {
		r.t.Fatal(err)
	}
	return r.wants("found")
}

func TestResticMovesWithOneFile(t *testing.T) {
	t.Parallel()
	r := realRig(t)
	usb := r.disk("usb")
	first := r.firstReal()
	r.pumped()
	r.number("after")
	name, b := r.fileOf(first.ID)
	key := r.keyText()
	if bytes.Contains(b, []byte(key)) {
		t.Fatal("the file has the key in it")
	}

	n := r.next()
	n.number("fresh")
	if _, err := n.StartUpload(t.Context(), name, int64(len(b))); err != nil {
		t.Fatal(err)
	}
	half := int64(len(b) / 2)
	broken := io.MultiReader(bytes.NewReader(b[:half]), brokenLine{})
	if got, err := n.Upload(t.Context(), 0, broken); err == nil || got.Got != half {
		t.Fatalf("%+v %v", got, err)
	}
	if got, err := n.Upload(t.Context(), 0, bytes.NewReader(b)); !errors.Is(err, ErrOffset) || got.Got != half {
		t.Fatalf("%+v %v", got, err)
	}
	n.wire()
	if x, err := n.StartUpload(t.Context(), name, int64(len(b))); err != nil || x.Upload == nil || x.Upload.Got != half {
		t.Fatalf("%+v %v", x, err)
	}
	if _, err := n.Upload(t.Context(), half, bytes.NewReader(b[half:])); err != nil {
		t.Fatal(err)
	}
	n.wants("locked")
	n.wire()
	other, err := newKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := n.OpenArrival(t.Context(), other); err != nil {
		t.Fatal(err)
	}
	if x := n.wants("locked"); x.Error != TroubleKey {
		t.Fatalf("%+v", x)
	}
	if x := n.opened(key); len(x.Found) != 1 || x.Found[0].ID != first.ID {
		t.Fatalf("%+v", x)
	}
	if x, err := n.ShowArrival(t.Context(), first.ID); err != nil || len(x.Parts) == 0 {
		t.Fatalf("%+v %v", x, err)
	}
	if n.keyText() == key || n.numbered() != "fresh" {
		t.Fatal("something was written before the yes")
	}
	if _, err := n.TakeArrival(t.Context(), first.ID, false); err != nil {
		t.Fatal(err)
	}
	n.wants("ready")
	n.restart()
	if n.numbered() != "before" || n.keyText() != key {
		t.Fatal(n.numbered())
	}
	pl, err := n.Places(t.Context())
	if err != nil || len(pl.Suggested) != 1 || pl.Suggested[0].ID != usb || len(pl.Items) != 1 {
		t.Fatalf("%+v %v", pl, err)
	}
	n.disks = r.disks
	n.wire()
	if x, err := n.AcceptPlace(t.Context(), usb, places.OffUnsaid); err != nil || x.Place == nil {
		t.Fatalf("%+v %v", x, err)
	}
	n.pumped()
	if n.state(first.ID, usb) != spotDone {
		t.Fatalf("%+v", n.items())
	}
	n.firstReal()
}

type brokenLine struct{}

func (brokenLine) Read([]byte) (int, error) { return 0, io.ErrUnexpectedEOF }

// besides is a new server that can see the disk of one with a backup, and looks at it.
func besides(t *testing.T) (next *rig, first OwnBackup, key string) {
	t.Helper()
	r := rigged(t)
	usb := r.disk("usb")
	put(t, filepath.Join(r.data, nameKey), strings.Repeat("k", 32))
	r.number("before")
	first = r.made()
	r.pumped()
	if err := os.MkdirAll(r.area(usb).Reach.Folder, 0o700); err != nil {
		t.Fatal(err)
	}
	next = rigged(t)
	next.number("fresh")
	next.fake, next.disks, next.c.t = r.fake, r.disks, r.c.t
	next.wire()
	if _, err := next.UsePlace(t.Context(), BackupPlaceInput{Kind: "disk", Name: "usb", Folder: "usb"}); err != nil {
		t.Fatal(err)
	}
	next.wants("locked")
	next.opened(r.keyText())
	return next, first, r.keyText()
}

func TestABackupNobodyWaitsForGoes(t *testing.T) {
	t.Parallel()
	n, first, key := besides(t)
	mine := n.keyText()
	if _, err := n.TakeArrival(t.Context(), first.ID, false); err != nil {
		t.Fatal(err)
	}
	n.wants("ready")
	if n.keyText() != key {
		t.Fatal("the key of the backup is not here for the restart")
	}
	if err := n.StopArrival(t.Context(), false); err != nil {
		t.Fatal(err)
	}
	if n.keyText() != mine || there(filepath.Join(KeysDir(n.data), fileKept)) {
		t.Fatal("the typed key stays as the one of this server")
	}
	n.restart()
	if n.numbered() != "fresh" || n.keyText() != mine {
		t.Fatal("a backup nobody waits for took its place")
	}
}

func TestWhatIsNoBackupDoesNotComeIn(t *testing.T) {
	t.Parallel()
	r := rigged(t)
	if err := os.MkdirAll(filepath.Join(r.disks, "empty"), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := r.UsePlace(t.Context(), BackupPlaceInput{Kind: "disk", Name: "n", Folder: "empty"}); err != nil {
		t.Fatal(err)
	}
	if x := r.wants("none"); x.Error != TroubleNone {
		t.Fatalf("%+v", x)
	}
	if left, err := os.ReadDir(filepath.Join(r.disks, "empty")); err != nil || len(left) != 0 {
		t.Fatal(left, err)
	}
	if _, err := r.StartUpload(t.Context(), "photo.jpg", 5000); !errors.Is(err, export.ErrOther) {
		t.Fatal(err)
	}
	if _, err := r.StartUpload(t.Context(), "a.popcan", 5000); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Upload(t.Context(), 0, strings.NewReader(strings.Repeat("x", 5000))); !errors.Is(err, export.ErrOther) {
		t.Fatal(err)
	}
	r.wants("none")

	from := rigged(t)
	from.made()
	_, b := from.fileOf("")
	put(t, filepath.Join(r.data, dirBackups, "cut.popcan"), string(b[:len(b)-1024]))
	if _, err := r.UseFile(t.Context(), "cut.popcan"); err != nil {
		t.Fatal(err)
	}
	if x := r.wants("none"); x.Error != TroubleCut || len(x.Files) != 1 {
		t.Fatalf("%+v", x)
	}
	if _, err := r.UseFile(t.Context(), "../popcan.db"); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
}

func TestAMoveStoppedAnywhereLeavesOneWholeServer(t *testing.T) {
	t.Parallel()
	seen := map[string]bool{}
	for n := 1; ; n++ {
		next, first, key := besides(t)
		mine := next.keyText()
		name := next.cutAt(n, func(r *rig) {
			_, _ = r.TakeArrival(context.Background(), first.ID, false)
			r.svc.Wait()
		})
		if name == "" {
			break
		}
		seen[name] = true
		next.restart()
		switch next.numbered() {
		case "fresh":
			if next.keyText() != mine {
				t.Errorf("%s: the typed key stays without its backup", name)
			}
		case "before":
			if next.keyText() != key {
				t.Errorf("%s: the key of the backup did not come", name)
			}
		default:
			t.Errorf("%s: %q", name, next.numbered())
		}
		if there(filepath.Join(KeysDir(next.data), fileKept)) {
			t.Errorf("%s: an earlier key is left", name)
		}
		next.made()
	}
	if !seen["key taken"] || !seen["places suggested"] {
		t.Fatal(seen)
	}
}

func TestTheFileForMovingGoes(t *testing.T) {
	t.Parallel()
	r := rigged(t)
	r.made()
	r.fileOf("")
	x, _ := r.Move(t.Context())
	r.c.t = r.c.t.Add(moveKeep + time.Minute)
	r.dropOldMove()
	if _, err := r.OpenMove(x.ID); !errors.Is(err, ErrNotFound) || there(filepath.Join(r.data, dirBackups, dirMove)) {
		t.Fatal("an old file stays")
	}
	r = rigged(t)
	r.made()
	r.fileOf("")
	if err := r.DropMove(t.Context()); err != nil || there(filepath.Join(r.data, dirBackups, dirMove)) {
		t.Fatal(err)
	}
}

func TestTheFileForMovingIsReadInRanges(t *testing.T) {
	t.Parallel()
	e := ownAPI(t, &ownStub{}, &signIns{})
	for _, c := range []struct {
		path, token string
		code        int
	}{{"mv", e.Token, http.StatusPartialContent}, {"other", e.Token, http.StatusNotFound}, {"mv", "", http.StatusUnauthorized}} {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, e.Server.URL+"/api/v1/backups-move/"+c.path+"/file", nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Range", "bytes=4-")
		if c.token != "" {
			req.Header.Set("Authorization", "Bearer "+c.token)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(res.Body)
		_ = res.Body.Close()
		if res.StatusCode != c.code || c.code == http.StatusPartialContent && string(b) != "456789" {
			t.Errorf("%s: %d %q", c.path, res.StatusCode, b)
		}
	}
}

func TestOnlyTheSetupLinkBringsABackupIn(t *testing.T) {
	t.Parallel()
	r := rigged(t)
	e := apitest.New(t)
	restarts := 0
	RegisterArrival(e.API, r.Popcan, ArrivalOptions{
		Check: func(_ context.Context, token string) error {
			if token != "link" {
				return errors.New("no")
			}
			return nil
		},
		CanRestart: func(context.Context) bool { return false }, Restart: func() { restarts++ },
	})
	e.Start()
	for _, c := range []struct{ path, body string }{
		{"", ""},
		{"/upload", `,"name":"a.popcan","size":5000`},
		{"/file", `,"name":"a.popcan"`},
		{"/look", `,"host":"nas"`},
		{"/place", `,"place":{"kind":"disk","name":"n","folder":"f"}`},
		{"/key", `,"key":"x"`},
		{"/show", `,"id":"x"`},
		{"/start", `,"id":"x"`},
		{"/restart", ""},
		{"/stop", ""},
	} {
		if code, body := e.Do(http.MethodPost, arrivalPath+c.path, `{"token":"guess"`+c.body+`}`); code < 400 || code == http.StatusUnprocessableEntity {
			t.Errorf("%s: %d %s", c.path, code, body)
		}
	}
	if x := r.wants("none"); x.Upload != nil {
		t.Fatalf("%+v", x)
	}
	if code, body := e.Do(http.MethodPost, arrivalPath+"/upload", `{"token":"link","name":"a.popcan","size":5000}`); code != http.StatusOK || !strings.Contains(body, `"canRestart":false`) {
		t.Fatal(code, body)
	}
	for _, c := range []struct {
		token, from string
		code        int
	}{{"guess", "0", http.StatusForbidden}, {"link", "x", http.StatusUnprocessableEntity}, {"link", "7", http.StatusConflict}, {"link", "0", http.StatusUnsupportedMediaType}} {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodPut, e.Server.URL+arrivalPath+"/upload?from="+c.from, strings.NewReader(strings.Repeat("x", 5000)))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set(TokenHeader, c.token)
		req.Header.Set(api.CSRFHeader, "1")
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		if res.StatusCode != c.code {
			t.Errorf("%+v: %d", c, res.StatusCode)
		}
	}
	if code, _ := e.Do(http.MethodPost, arrivalPath+"/restart", `{"token":"link"}`); code != http.StatusConflict || restarts != 0 {
		t.Fatal(code, restarts)
	}
}

func TestAFileThatIsHereWholeIsLookedAtAgain(t *testing.T) {
	t.Parallel()
	const name = "a.popcan"
	dir := t.TempDir()
	put(t, filepath.Join(dir, ThingPopcan, "config"), strings.Repeat("c", 155))
	f, err := export.Pack(dir, ThingPopcan)
	if err != nil {
		t.Fatal(err)
	}
	b, err := io.ReadAll(io.NewSectionReader(f, 0, f.Size()))
	if err != nil {
		t.Fatal(err)
	}
	r := rigged(t)
	if _, err := r.StartUpload(t.Context(), name, int64(len(b))); err != nil {
		t.Fatal(err)
	}
	put(t, r.arrivalAt(fileUpload), string(b))
	put(t, filepath.Join(r.arrivalAt(dirInPart), "left"), "x")
	r.wire()
	r.wants("none")
	if _, err := r.StartUpload(t.Context(), name, int64(len(b))); err != nil {
		t.Fatal(err)
	}
	if x := r.wants("locked"); x.Upload != nil {
		t.Fatalf("%+v", x)
	}
	if err := r.StopArrival(t.Context(), true); err != nil {
		t.Fatal(err)
	}
	r.wants("locked")
	if err := r.StopArrival(t.Context(), false); err != nil {
		t.Fatal(err)
	}
	r.wants("none")
	if _, err := r.StartUpload(t.Context(), name, 1<<62); err == nil && r.svc.freeBytes() > 0 {
		t.Fatal("a file larger than any disk was let in")
	}
}

func TestABackupThatWaitedNeverReplacesANewOwner(t *testing.T) {
	t.Parallel()
	n, first, _ := besides(t)
	n.Popcan.step = func(name string) {
		if name != "places suggested" {
			return
		}
		if _, err := n.st.DB.ExecContext(context.Background(), "INSERT INTO owner (id, name, webauthn_id, created_at) VALUES (1, 'Me', x'00', 1)"); err != nil {
			t.Error(err)
		}
	}
	if _, err := n.TakeArrival(t.Context(), first.ID, false); err != nil {
		t.Fatal(err)
	}
	n.wants("found")
	if n.pendingID() != "" {
		t.Fatal("it waits for the restart")
	}
}

func TestAChangedKeyDropsTheFileForMoving(t *testing.T) {
	t.Parallel()
	r := rigged(t)
	r.made()
	r.fileOf("")
	if _, err := r.ChangeKey(t.Context()); err != nil {
		t.Fatal(err)
	}
	if x, _ := r.Move(t.Context()); x.State != "none" || there(filepath.Join(r.data, dirBackups, dirMove)) {
		t.Fatalf("%+v", x)
	}
}

func TestTheFileForMovingHasWhatChangedAMomentAgo(t *testing.T) {
	t.Parallel()
	r, h, _, _, _ := leaving(t)
	h.write("now")
	r.number("now")
	_, b := r.fileOf("", true)
	x, _ := r.Move(t.Context())
	phones := slices.SortedFunc(maps.Values(r.phones()), func(a, b BackupItem) int { return int(b.Created - a.Created) })
	if len(b) == 0 || x.Made < r.c.t.Unix() || phones[0].Created < r.c.t.Unix() {
		t.Fatalf("an earlier backup went: %+v %+v", x, phones)
	}
}

func TestAPhoneThatCannotBeReadMovesWithTheBackupTheOwnerWants(t *testing.T) {
	t.Parallel()
	r, _, _, _, phone := leaving(t)
	if res := r.phoneBack(phone.ID); res.Error != "" || res.Copy == "" {
		t.Fatalf("%+v", res)
	}
	r.ph.last.Half = true
	if id, err := r.newest(t.Context(), ThingPhone); err != nil || id != phone.ID {
		t.Fatalf("%q %v, not the one before the restore", id, err)
	}
	if _, err := r.StartPhone(t.Context()); !errors.Is(err, fleet.ErrHalf) {
		t.Fatal(err)
	}
	var said huma.StatusError
	if _, err := r.StartPhone(t.Context()); !errors.As(apiErr(err), &said) || said.GetStatus() != 409 {
		t.Fatalf("the API answered %v", said)
	}
	r.SetPhone(nil)
	if id, err := r.newest(t.Context(), ThingPhone); err != nil || id != phone.ID {
		t.Fatalf("%q %v", id, err)
	}
}

func TestThePhoneFromBeforeARestoreDoesNotCome(t *testing.T) {
	t.Parallel()
	r, h, usb, _, phone := leaving(t)
	h.write("thrown away")
	r.c.t = r.c.t.Add(time.Hour)
	res := r.phoneBack(phone.ID)
	r.pumped()
	if res.Copy == "" || r.state(res.Copy, usb) != spotDone {
		t.Fatalf("%+v %+v", res, r.phones())
	}
	n, h2 := reaching(t, r)
	if _, err := n.TakeArrival(t.Context(), n.Arrival(t.Context()).Found[0].ID, true); err != nil {
		t.Fatal(err)
	}
	n.wants("ready")
	n.landed(h2)
	n.settles(h2)
	if h2.says() != "before" {
		t.Fatalf("%q came", h2.says())
	}
}

func TestABrokenBackupHidesNoOther(t *testing.T) {
	t.Parallel()
	r := rigged(t)
	usb := r.disk("usb")
	first, lost := r.made(), r.made()
	r.pumped()
	if err := os.MkdirAll(r.area(usb).Reach.Folder, 0o700); err != nil {
		t.Fatal(err)
	}
	spots, err := r.q.BackupSpotsIn(t.Context(), r.row(usb).ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range spots {
		if s.BackupID == lost.ID {
			r.fake.Spoil(r.area(usb), s.Snapshot)
		}
	}
	n := rigged(t)
	n.fake, n.disks, n.c.t = r.fake, r.disks, r.c.t
	n.wire()
	if _, err := n.UsePlace(t.Context(), BackupPlaceInput{Kind: "disk", Name: "usb", Folder: "usb"}); err != nil {
		t.Fatal(err)
	}
	n.wants("locked")
	if x := n.opened(r.keyText()); len(x.Found) != 1 || x.Found[0].ID != first.ID || !x.Partly {
		t.Fatalf("%+v", x)
	}
	if err := r.Check(t.Context(), usb, true); err != nil {
		t.Fatal(err)
	}
	r.svc.Wait()
	r.pumped()
	if r.errorOf(usb) != "" || r.state(lost.ID, usb) != spotDone || r.state(first.ID, usb) != spotDone {
		t.Fatalf("%q %+v", r.errorOf(usb), r.items())
	}
	if x := n.opened(r.keyText()); len(x.Found) != 2 || x.Partly {
		t.Fatalf("%+v", x)
	}
}

func TestAnUploadIsOnTheDiskNowAndThen(t *testing.T) {
	t.Parallel()
	r := rigged(t)
	synced := 0
	r.svc.sync = func(at string) error {
		if at == r.arrivalAt(fileUpload) {
			synced++
		}
		return syncPath(at)
	}
	if _, err := r.StartUpload(t.Context(), "a.popcan", 3*syncEach); err != nil {
		t.Skip(err)
	}
	if err := os.Truncate(r.arrivalAt(fileUpload), syncEach-10); err != nil {
		t.Fatal(err)
	}
	for i, want := range []int{0, 1, 1} {
		if _, err := r.Upload(t.Context(), int64(syncEach-10+i*6), strings.NewReader("123456")); err != nil || synced != want {
			t.Fatal(i, synced, err)
		}
	}
}

func TestOtherWorkIsNamedInTheAnswer(t *testing.T) {
	t.Parallel()
	if c, ok := errors.AsType[*api.CodedError](apiErr(ErrBusy)); !ok || c.Code != "busy" || c.Status != http.StatusConflict {
		t.Fatalf("%+v", c)
	}
}
