package wire

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/ids"
	"github.com/popcan-app/popcan/internal/phonefit"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/runtest"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

type fixed byte

func (f fixed) Read(b []byte) (int, error) {
	for i := range b {
		b[i] = byte(f)
	}
	return len(b), nil
}

func key(t testing.TB, b byte) PrivateKey {
	t.Helper()
	k, err := NewPrivateKey(fixed(b))
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func code(t testing.TB, main Key) Code {
	t.Helper()
	c, err := NewCode(fixed(7), main)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestACodeIsReadAsPeopleTypeIt(t *testing.T) {
	t.Parallel()
	main := key(t, 1).Public()
	c := code(t, main)
	text := c.Open()
	if len(text) != 44 || !strings.HasPrefix(text, "PCJ1-") {
		t.Fatal("the form of the code changed")
	}
	for _, typed := range []string{text, strings.ToLower(text), " " + text + "\n", "PCJ1-" + strings.ReplaceAll(text[5:], "-", ""), strings.NewReplacer("0", "O", "1", "L").Replace(text[5:])} {
		if !strings.Contains(strings.ToUpper(typed), "PCJ1-") {
			typed = "PCJ1-" + typed
		}
		got, err := ParseCode(typed)
		if err != nil || got.Open() != text {
			t.Errorf("%d characters are not read: %v", len(typed), err)
		}
	}
	for _, bad := range []string{"", "PCJ1-", text[:len(text)-1], text + "0", "PCJ2" + text[4:], text[5:], strings.Repeat("A", 1000), text[:20] + "U" + text[21:]} {
		if _, err := ParseCode(bad); !errors.Is(err, ErrCode) {
			t.Errorf("%d characters are a code", len(bad))
		}
	}
}

func TestACodeBelongsToOneMainMachine(t *testing.T) {
	t.Parallel()
	main, other := key(t, 1).Public(), key(t, 2).Public()
	c := code(t, main)
	if !c.Fits(main) || c.Fits(other) || (Code{}).Fits(main) {
		t.Fatal("the code does not tell the machines apart")
	}
	again, err := ParseCode(c.Open())
	if err != nil {
		t.Fatal(err)
	}
	if again.Key(main).Open() != c.Key(main).Open() || again.Address(main) != c.Address(main) || again.Hash() != c.Hash() {
		t.Fatal("both sides make different things of one code")
	}
	if c.Key(main).Open() == c.Key(other).Open() {
		t.Fatal("two main machines make the same key")
	}
	second, err := NewCode(fixed(8), main)
	if err != nil {
		t.Fatal(err)
	}
	if second.Key(main).Open() == c.Key(main).Open() || second.Hash() == c.Hash() {
		t.Fatal("two codes are one")
	}
	if a := c.Address(main); !Joining(a) || Helper(a) || !Range.Contains(a) {
		t.Fatal(a)
	}
}

func TestSecretsDoNotPrintThemselves(t *testing.T) {
	t.Parallel()
	k := key(t, 1)
	c := code(t, k.Public())
	b, err := json.Marshal([]any{k, c})
	if err != nil {
		t.Fatal(err)
	}
	all := string(b) + fmt.Sprintf("%v %+v %#v %s %x %v", k, struct{ k PrivateKey }{k}, c, c, k, struct{ c *Code }{&c})
	for _, secret := range []string{k.Open(), k.OpenHex(), c.Open(), c.Open()[5:9]} {
		if strings.Contains(all, secret) {
			t.Fatal("a secret is printed")
		}
	}
}

func TestKeys(t *testing.T) {
	t.Parallel()
	k := key(t, 1)
	again, err := ParsePrivateKey(k.Open())
	if err != nil || again.Public() != k.Public() || k.Public().IsZero() {
		t.Fatal(err)
	}
	if _, err := NewPrivateKey(strings.NewReader("short")); err == nil {
		t.Fatal("a key of five bytes")
	}
	for _, bad := range []string{"", "AAAA", Key{}.String(), k.Public().String() + "\n", k.Public().Hex()} {
		if _, err := ParseKey(bad); !errors.Is(err, ErrMessage) {
			t.Errorf("%q is a key", bad)
		}
	}
	if (PrivateKey{}).Public() != (Key{}) || (PrivateKey{}).Open() != "" {
		t.Fatal("no key is a key")
	}
}

func TestAddresses(t *testing.T) {
	t.Parallel()
	for a, want := range map[string]bool{
		"10.77.0.0": false, "10.77.0.1": false, "10.77.0.2": true, "10.77.0.17": true, "10.77.0.255": false, "10.77.1.2": false, "10.77.128.2": false, "192.0.2.1": false, "::1": false,
	} {
		if Helper(netip.MustParseAddr(a)) != want {
			t.Error(a)
		}
	}
}

func phoneSpec() *devices.Spec {
	return &devices.Spec{ID: "phone", Name: "Phone", Kind: devices.Phone, SidecarToken: strings.Repeat("k", 43)}
}

func order(kind Kind, placement int64, args any) Order {
	b, _ := json.Marshal(args)
	return Order{Protocol: Protocol, ID: "o_aaaaaaaaaaaaaaaa", Term: Term{Number: 5}, Kind: kind, Placement: placement, Args: b}
}

func TestOrdersCarryWhatTheirKindNeeds(t *testing.T) {
	t.Parallel()
	id, token := "phone", strings.Repeat("k", 43)
	bring := Backup{Run: "r_aaaaaaaaaaaaaaaa", Password: strings.Repeat("p", 52), Hint: strings.Repeat("0a", 32), Snapshot: strings.Repeat("0b", 32)}
	save := bring
	save.Snapshot, save.Tags, save.At = "", []string{"popcan.format:3"}, time.Unix(1_800_000_000, 0).UTC()
	side := Carry{Job: "sjob_aaaaaaaaaaaaaaaa", Side: devices.Take, Deep: []string{}}
	good := map[Kind]any{
		PhoneCreate: Phone{Spec: phoneSpec()}, PhoneStart: Phone{ID: id}, PhoneStop: Phone{ID: id}, PhoneDelete: Phone{ID: id},
		PhoneResources: Phone{ID: id, Resources: &devices.Resources{CPUMillis: 1000}}, PhoneFetch: Phone{}, PhonePull: Phone{ID: id},
		PhoneImage: Phone{ID: id}, PhoneImageRemove: Phone{Image: "example/device:16"}, PhoneSidecarPull: Phone{}, PhoneSidecar: Phone{ID: id},
		PhoneToken: Phone{ID: id, Token: token}, PhoneCopy: Phone{ID: id, Name: "Before"}, PhoneCopyRemove: Phone{ID: id, Snapshot: "s1"},
		PhoneRestore: Phone{ID: id, Snapshot: "s1"}, PhoneCopyEmpty: Phone{ID: id, Name: "From elsewhere"},
		PhoneSave: Phone{ID: id, Snapshot: "s1", Backup: &save}, PhoneBring: Phone{ID: id, Snapshot: "s1", Backup: &bring},
		PhoneConfirm: Phone{ID: id}, PhoneCarry: Phone{ID: id, Carry: &side}, PhoneCarryEnd: Phone{ID: id, Carry: &side},
		PhoneWhole: Phone{ID: id, Carry: &side}, PhoneCarryDrop: Phone{ID: id}, PhoneUsed: Phone{ID: id},
		PhoneFit: Phone{ID: id, Fit: &phonefit.Job{Arch: "arm64"}},
	}
	if len(good) != len(phoneOrders) {
		t.Fatalf("%d kinds are tried, there are %d", len(good), len(phoneOrders))
	}
	for kind, args := range good {
		if err := order(kind, 1, args).Check(); err != nil {
			t.Errorf("%s: %v", kind, err)
		}
		if got, err := order(kind, 1, args).Read(); err != nil || !reflect.DeepEqual(got, args) {
			t.Errorf("%s reads %+v, %v", kind, got, err)
		}
		if err := order(kind, 0, args).Check(); err == nil {
			t.Errorf("%s has no placement", kind)
		}
		if phoneOrders[kind] != 0 && order(kind, 1, Phone{}).Check() == nil {
			t.Errorf("%s goes without what it needs", kind)
		}
	}
	digest := "sha256:" + strings.Repeat("0a", 32)
	for kind, args := range map[Kind]any{
		MachineAddresses: Addresses{UDP: []string{"192.0.2.1:20001", "main.example.com:20001"}}, MachineWants: Wants{Apps: true, Public: []netip.Addr{netip.MustParseAddr("192.0.2.1")}},
		MachineUpdate: Update{Digest: digest}, MachineLeave: Leave{Data: true}, MachineSystem: SystemWish{Do: SystemRestart, Number: 1},
		MachineDisks: DiskWish{Do: DiskErase, Number: 1, Print: strings.Repeat("0a", 32), Expect: ExpectFiles},
	} {
		if err := order(kind, 0, args).Check(); err != nil {
			t.Errorf("%s: %v", kind, err)
		}
		if order(kind, 1, args).Check() == nil {
			t.Errorf("%s has a placement", kind)
		}
	}
}

func TestOrdersAboutAppsCarryWhatTheirKindNeeds(t *testing.T) {
	t.Parallel()
	slot := run.Slot{Plan: runtest.Bench{Image: fixedImage}.Plan("demo", "1"), Placement: 3}
	side := Carry{Job: "sjob_aaaaaaaaaaaaaaaa", Side: run.Give, Deep: []string{"db/data"}}
	save := Backup{Run: "r_aaaaaaaaaaaaaaaa", Password: strings.Repeat("p", 40), Hint: strings.Repeat("a", 64), Tags: []string{"a=b"}, At: time.Unix(1, 0).UTC()}
	bring := save
	bring.Snapshot = strings.Repeat("b", 64)
	good := map[Kind]App{
		AppPull: {Images: []spec.Image{fixedImage}}, AppPrepare: {Slot: &slot}, AppFile: {App: "demo", Sum: strings.Repeat("0a", 32), Content: []byte("x")}, AppData: {App: "demo", Order: &run.DataOrder{Do: run.DataList, Path: "."}}, AppDo: {App: "demo", Command: &run.Command{Service: "web", User: "www-data", Args: []string{"php", "occ"}, Input: "x\n"}}, AppStart: {App: "demo", Trial: time.Minute}, AppConfirm: {App: "demo"}, AppStop: {App: "demo"},
		AppRemove: {App: "demo", Data: true}, AppDump: {App: "demo", Database: &spec.Database{Service: "web", Kind: "sqlite"}}, AppSweep: {}, AppErase: {},
		AppCarry: {App: "demo", Carry: &side}, AppCarryEnd: {App: "demo", Carry: &side}, AppSave: {App: "demo", Backup: &save}, AppBring: {App: "demo", Job: side.Job, Backup: &bring},
		AppSwap: {App: "demo", Job: side.Job, Back: true}, AppDrop: {App: "demo", Job: side.Job},
		AppSettle: {App: spec.SharedOf(""), Job: side.Job, Settle: &run.Settling{Into: "."}},
	}
	if len(good) != len(appOrders) {
		t.Fatalf("%d kinds are tried, there are %d", len(good), len(appOrders))
	}
	for kind, args := range good {
		placement := int64(0)
		if appOrders[kind]&needPlace != 0 {
			placement = 3
		}
		if got, err := order(kind, placement, args).Read(); err != nil || !reflect.DeepEqual(got, args) {
			t.Errorf("%s reads %+v, %v", kind, got, err)
		}
		if order(kind, 3-placement, args).Check() == nil {
			t.Errorf("%s has the wrong placement", kind)
		}
	}
	for name, o := range map[string]Order{
		"a tag alone":            order(AppPull, 0, App{Images: []spec.Image{{Source: "docker.io/example/web", Tag: "1"}}}),
		"an address in a name":   order(AppStop, 3, App{App: "../demo"}),
		"another placement":      order(AppPrepare, 4, App{Slot: &slot}),
		"a trial without end":    order(AppStart, 3, App{App: "demo", Trial: run.MaxTrial + 1}),
		"a slot beside the app":  order(AppStart, 3, App{App: "demo", Slot: &slot}),
		"no slot":                order(AppPrepare, 3, App{}),
		"a carry without a side": order(AppCarry, 3, App{App: "demo", Carry: &Carry{Job: side.Job}}),
		"a folder outside":       order(AppCarry, 3, App{App: "demo", Carry: &Carry{Job: side.Job, Side: run.Take, Deep: []string{"../other"}}}),
		"an option as a folder":  order(AppCarry, 3, App{App: "demo", Carry: &Carry{Job: side.Job, Side: run.Take, Deep: []string{"--delete"}}}),
		"a start the other way":  order(AppStart, 3, App{App: "demo", Back: true}),
		"a stop with a command":  order(AppStop, 3, App{App: "demo", Command: &run.Command{Service: "web", Args: []string{"true"}}}),
		"no command":             order(AppDo, 3, App{App: "demo"}),
		"no program":             order(AppDo, 3, App{App: "demo", Command: &run.Command{Service: "web"}}),
		"a user as an option":    order(AppDo, 3, App{App: "demo", Command: &run.Command{Service: "web", User: "--privileged", Args: []string{"true"}}}),
		"a stop with a password": order(AppStop, 3, App{App: "demo", Backup: &save}),
	} {
		if !errors.Is(o.Check(), ErrMessage) {
			t.Errorf("%s: %v", name, o.Check())
		}
	}
	slot.Plan.Services[0].Limits.Memory = 0
	if order(AppPrepare, 3, App{Slot: &slot}).Check() == nil {
		t.Error("a service without limits")
	}
}

func TestAPortOfAnAppIsOneLine(t *testing.T) {
	t.Parallel()
	a := AppPort{App: "demo", Service: "web.1", Port: 80}
	if got, err := ParseAppPort(a.Line()); err != nil || got != a {
		t.Fatal(got, err)
	}
	for _, bad := range []string{"", "demo", "demo/web", "demo/web:0", "demo/web:080", "demo/web:+80", "demo/a/b:80", "demo/web:80:80", "Demo/web:80", "demo/web:80 "} {
		if _, err := ParseAppPort(bad); !errors.Is(err, ErrMessage) {
			t.Errorf("%q: %v", bad, err)
		}
	}
}

var fixedImage = spec.Image{Source: "docker.io/example/web", Tag: "1", Digest: "sha256:" + strings.Repeat("0a", 32)}

func TestOrdersThatAreRefused(t *testing.T) {
	t.Parallel()
	for name, o := range map[string]Order{
		"a question":        order(AskPhone, 1, Phone{ID: "phone"}),
		"an unknown kind":   order("shell", 0, Leave{}),
		"an unknown field":  order(MachineLeave, 0, map[string]any{"data": true, "command": "rm"}),
		"a private key":     order(PhoneStart, 1, Phone{ID: "phone", Settings: PhoneSettings{CA: "-----BEGIN PRIVATE KEY-----"}}),
		"a path as an id":   order(PhoneStart, 1, Phone{ID: "../x"}),
		"an image":          order(MachineUpdate, 0, Update{Digest: "ghcr.io/example/other:1"}),
		"a long digest":     order(MachineUpdate, 0, Update{Digest: "sha256:" + strings.Repeat("a", 65)}),
		"a short token":     order(PhoneToken, 1, Phone{ID: "phone", Token: "short"}),
		"an address":        order(MachineAddresses, 0, Addresses{UDP: []string{"user@example.com:1"}}),
		"too many":          order(MachineAddresses, 0, Addresses{UDP: strings.Split(strings.Repeat("192.0.2.1:1,", 9)+"192.0.2.1:1", ",")}),
		"another command":   order(MachineSystem, 0, SystemWish{Do: "restart; reboot", Number: 1}),
		"no number":         order(MachineSystem, 0, SystemWish{Do: SystemLook}),
		"an erase unseen":   order(MachineDisks, 0, DiskWish{Do: DiskErase, Number: 1, Print: strings.Repeat("0a", 32)}),
		"no arguments":      {Protocol: Protocol, ID: "o_aaaaaaaaaaaaaaaa", Term: Term{Number: 1}, Kind: MachineLeave},
		"a direction mark":  order(MachineAddresses, 0, Addresses{Panel: "https://\u202eexample.com"}),
		"two sets of words": {Protocol: Protocol, ID: "o_aaaaaaaaaaaaaaaa", Term: Term{Number: 1}, Kind: MachineLeave, Args: []byte(`{"data":true}{"data":true}`)},
	} {
		if err := o.Check(); !errors.Is(err, ErrMessage) {
			t.Errorf("%s: %v", name, err)
		}
	}
	o := order(MachineLeave, 0, Leave{})
	o.Term = Term{}
	if o.Check() == nil {
		t.Error("an order without a term")
	}
	o = order(PhoneToken, 1, Phone{ID: "phone", Token: strings.Repeat("k", 43)})
	if b, err := json.Marshal(o.Kept()); err != nil || strings.Contains(string(b), "kkkk") {
		t.Error("what a machine writes down holds the token")
	}
}

func TestQuestions(t *testing.T) {
	t.Parallel()
	for kind, n := range phoneQuestions {
		q := Question{Protocol: Protocol, Kind: kind, Phone: Phone{ID: "phone"}}
		if err := q.Check(); err != nil {
			t.Errorf("%s: %v", kind, err)
		}
		q.Phone.ID = ""
		if (q.Check() == nil) != (n == 0) {
			t.Errorf("%s without an id: %v", kind, q.Check())
		}
		if _, ok := phoneOrders[kind]; ok {
			t.Errorf("%s is an order as well", kind)
		}
	}
	if (Question{Protocol: Protocol, Kind: PhoneStop, Phone: Phone{ID: "phone"}}).Check() == nil {
		t.Error("an order is asked as a question")
	}
}

func TestErrorsCrossTheLine(t *testing.T) {
	t.Parallel()
	for _, k := range refusals {
		b, err := json.Marshal(Say(nil, fmt.Errorf("with words: %w", k.err)))
		if err != nil || strings.Contains(string(b), "words") {
			t.Fatal(string(b), err)
		}
		var a Answer
		if err := Decode(bytes.NewReader(b), MaxAnswer, &a); err != nil {
			t.Fatal(err)
		}
		if _, err := Hear[bool](a); !errors.Is(err, k.err) || err.Error() != k.err.Error() {
			t.Errorf("%s arrives as %v", k.code, err)
		}
	}
	if err := Refuse(errors.New("anything")).Err(); !errors.Is(err, devices.ErrUnavailable) {
		t.Error(err)
	}
	if !errors.Is(ErrAway, devices.ErrUnavailable) || Refuse(context.Canceled).Err() != context.Canceled { //nolint:errorlint // the very same error
		t.Error("an error changed on its way")
	}
	if (Refusal{Code: "made-up"}).Check() == nil {
		t.Error("a code nobody knows")
	}
}

func TestResultsCrossTheLine(t *testing.T) {
	t.Parallel()
	peer := uint32(10_050)
	at := time.Date(2027, 1, 2, 3, 4, 5, 6, time.UTC)
	same(t, devices.Device{ID: "phone", Kind: devices.Phone, State: devices.Running, Identity: map[string]string{"model": "Test"}, Created: at})
	same(t, []devices.Snapshot{{ID: "s1", DeviceID: "phone", Created: at, Peer: &peer}})
	same(t, devices.ImageChange{From: "a", To: "b", Changed: true})
	same(t, devices.Fault{Exit: 137, Memory: true, Lines: []string{"end"}})
	same(t, devices.DiskUsage{Devices: []devices.DeviceDisk{{ID: "phone", Data: 5}}, Images: []devices.ImageDisk{{Role: devices.ImageDevice, Bytes: 7}}})
	same(t, netip.MustParseAddr("192.0.2.1"))
	same(t, true)
	same(t, Saved{Snapshot: strings.Repeat("0b", 32), Files: 1, Size: 2, Unread: 3})
	same(t, int64(1)<<40)
}

func TestAnotherVersionIsToldApart(t *testing.T) {
	t.Parallel()
	for name, text := range map[string]string{
		"hello": `{"protocol":999,"main":"","new":true}`, "facts": `{"protocol":999,"new":{}}`, "join": `{"protocol":999,"key":[]}`,
		"order":    `{"protocol":999,"id":"o_aaaaaaaaaaaaaaaa","term":{"number":1,"proof":""},"kind":"phone.new","placement":1,"args":{}}`,
		"question": `{"protocol":999,"kind":"phone.new","phone":{}}`,
	} {
		if err := Decode(strings.NewReader(text), MaxMessage, messages()[name]()); !errors.Is(err, ErrProtocol) {
			t.Errorf("%s: %v", name, err)
		}
		if err := Decode(strings.NewReader(strings.Replace(text, "999", strconv.Itoa(Protocol), 1)), MaxMessage, messages()[name]()); !errors.Is(err, ErrMessage) {
			t.Errorf("%s of this version: %v", name, err)
		}
	}
	for _, args := range []struct {
		kind Kind
		args any
	}{{MachineUpdate, Update{Digest: "sha256:" + strings.Repeat("0a", 32)}}, {MachineLeave, Leave{}}} {
		o := order(args.kind, 0, args.args)
		o.Protocol = Protocol + 1
		b, err := json.Marshal(o)
		if err != nil {
			t.Fatal(err)
		}
		if err := Decode(bytes.NewReader(b), MaxMessage, &Order{}); err != nil {
			t.Errorf("%s of another version: %v", args.kind, err)
		}
	}
}

func TestAReportWithoutAnEndIsNoSuccess(t *testing.T) {
	t.Parallel()
	id, unknown := "o_aaaaaaaaaaaaaaaa", Say(nil, ErrUnknown)
	for _, r := range []Report{{ID: id, State: Running}, {ID: id, State: Done}, {ID: id, State: Done, Answer: Say(true, nil)}, {ID: id, State: Done, Answer: Say(nil, devices.ErrState)}, {ID: id, State: Cut, Answer: unknown}} {
		if err := r.Check(); err != nil {
			t.Errorf("%+v: %v", r, err)
		}
	}
	for _, r := range []Report{{ID: id, State: Cut}, {ID: id, State: Cut, Answer: Say(true, nil)}, {ID: id, State: Cut, Answer: Say(nil, devices.ErrState)}, {ID: id, State: Running, Answer: Say(true, nil)}, {ID: id, State: Running, Answer: unknown}} {
		if r.Check() == nil {
			t.Errorf("%+v is a report", r)
		}
	}
	if _, err := Hear[struct{}](Say(nil, nil)); err != nil {
		t.Error(err)
	}
}

func same[T any](t *testing.T, v T) {
	t.Helper()
	if got, err := Hear[T](Say(v, nil)); err != nil || !reflect.DeepEqual(got, v) {
		t.Errorf("%+v arrives as %+v, %v", v, got, err)
	}
}

func TestEnds(t *testing.T) {
	t.Parallel()
	app, public := AppPort{App: "demo", Service: "web", Port: 80}, netip.MustParseAddrPort("192.0.2.1:443")
	for _, e := range []End{{Phone: true}, {App: app}, {Public: public}} {
		if err := e.Check(); err != nil {
			t.Errorf("%+v: %v", e, err)
		}
	}
	for _, e := range []End{{}, {Phone: true, App: app}, {App: app, Public: public}, {App: AppPort{App: "demo", Port: 80}}, {App: AppPort{App: "demo", Service: "web"}}, {Public: netip.AddrPortFrom(public.Addr(), 0)}} {
		if e.Check() == nil {
			t.Errorf("%+v leads somewhere", e)
		}
	}
}

func TestTermsGrow(t *testing.T) {
	t.Parallel()
	now := time.Unix(1_800_000_000, 0)
	if NextTerm(0, now) != now.Unix() || NextTerm(now.Unix(), now) != now.Unix()+1 || NextTerm(now.Unix()+100, now) != now.Unix()+101 {
		t.Fatal("a new term is not above the last one")
	}
}

func messages() map[string]func() Message {
	return map[string]func() Message{
		"hello": func() Message { return &Hello{} }, "join": func() Message { return &Join{} }, "joined": func() Message { return &Joined{} },
		"order": func() Message { return &Order{} }, "question": func() Message { return &Question{} }, "report": func() Message { return &Report{} },
		"answer": func() Message { return &Answer{} }, "facts": func() Message { return &Facts{} }, "event": func() Message { return &Event{} },
		"ask removed": func() Message { return &AskRemoved{} }, "removed": func() Message { return &Removed{} },
		"main list": func() Message { return &MainList{} }, "newer": func() Message { return &Newer{} }, "heard newer": func() Message { return &HeardNewer{} },
	}
}

func samples(t testing.TB) map[string]Message {
	main := key(t, 1).Public()
	o := order(PhoneCreate, 1, Phone{Spec: phoneSpec()})
	facts := Facts{
		Protocol: Protocol, Version: "1.0", Arch: "arm64", CPUs: 4, Memory: 8 << 30, MemoryFree: 4 << 30, Disk: 1 << 40, DiskFree: 1 << 39,
		Networks: Networks{Home: []netip.Prefix{netip.MustParsePrefix("192.168.1.0/24")}}, Checks: []Found{{ID: "binder", Status: "ok", Detail: "here"}},
	}
	return map[string]Message{
		"hello": Hello{Protocol: Protocol, Main: main, UDP: []string{"192.0.2.1:20001"}}, "join": Join{Protocol: Protocol, Key: main, Facts: facts}, "facts": facts,
		"joined": Joined{Machine: "m_aaaaaaaaaaaaaaaa", Name: "Home", Address: Main.Next(), Main: main, Term: Term{Number: 1, Proof: "00"}, Panel: "https://panel.example.com"},
		"order":  o, "question": Question{Protocol: Protocol, Kind: AskPhone, Phone: Phone{ID: "phone"}},
		"report": Report{ID: o.ID, State: Running, Progress: &devices.Fetched{Bytes: 1, Total: 2}}, "answer": Say(true, nil),
		"event":       Event{Phone: &devices.Event{DeviceID: "phone", State: devices.Running}},
		"ask removed": AskRemoved{Key: main, Nonce: "nonce", Proof: "proof"}, "removed": Removed{Term: 1, Proof: "proof"},
		"main list":   MainList{Files: []MainFile{{Name: "popcan.db", Size: 7}, {Name: "skills/a/SKILL.md", Size: 1, Sum: strings.Repeat("0a", 32)}}, More: true},
		"heard newer": HeardNewer{Proof: "abc"},
		"newer":       key(t, 1).SayNewer(key(t, 1).Prove(7, "m_aaaaaaaaaaaaaaaa"), "https://panel.example.com"),
	}
}

func TestMessagesAreReadStrictly(t *testing.T) {
	t.Parallel()
	for name, m := range samples(t) {
		b, err := json.Marshal(m)
		if err != nil {
			t.Fatal(err)
		}
		into := messages()[name]()
		if err := Decode(bytes.NewReader(b), int64(len(b)), into); err != nil {
			t.Errorf("%s: %v", name, err)
		}
		if again, err := json.Marshal(into); err != nil || !bytes.Equal(again, b) {
			t.Errorf("%s changed on its way", name)
		}
		for what, bad := range map[string][]byte{
			"longer than allowed": append(bytes.Clone(b), ' '), "an unknown field": append([]byte(`{"x":1,`), b[1:]...),
			"cut": b[:len(b)-1], "nothing": {}, "a list": []byte("[]"),
		} {
			limit := int64(MaxMessage)
			if what == "longer than allowed" {
				limit = int64(len(b))
			}
			if err := Decode(bytes.NewReader(bad), limit, messages()[name]()); !errors.Is(err, ErrMessage) {
				t.Errorf("%s, %s: %v", name, what, err)
			}
		}
		if name != "answer" {
			if err := Decode(strings.NewReader("null"), MaxMessage, messages()[name]()); !errors.Is(err, ErrMessage) {
				t.Errorf("%s: null is one", name)
			}
		}
	}
	if err := Decode(io.LimitReader(fixed('['), 100_000), MaxMessage, &Facts{}); !errors.Is(err, ErrMessage) {
		t.Error(err)
	}
}

func FuzzDecode(f *testing.F) {
	for _, m := range samples(f) {
		b, _ := json.Marshal(m)
		f.Add(b)
	}
	f.Fuzz(func(t *testing.T, b []byte) {
		for name, make := range messages() {
			m := make()
			if Decode(bytes.NewReader(b), MaxMessage, m) != nil {
				continue
			}
			out, err := json.Marshal(m)
			if err != nil {
				t.Fatalf("%s is read and not written: %v", name, err)
			}
			if err := Decode(bytes.NewReader(out), 8*MaxMessage, make()); err != nil {
				t.Fatalf("%s is written and not read: %v", name, err)
			}
		}
	})
}

func FuzzParseCode(f *testing.F) {
	f.Add(code(f, key(f, 1).Public()).Open())
	f.Add("PCJ1-")
	f.Fuzz(func(t *testing.T, s string) {
		c, err := ParseCode(s)
		if err != nil {
			return
		}
		if again, err := ParseCode(c.Open()); err != nil || again.Open() != c.Open() {
			t.Fatal("a code is read in two ways")
		}
	})
}

func TestOnlyTheMainKeyProvesATerm(t *testing.T) {
	t.Parallel()
	key := func() PrivateKey {
		k, err := NewPrivateKey(rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		return k
	}
	main, id := key(), ids.New(MachineID)
	good := main.Prove(7, id)
	if good.Check() != nil || !main.Proves(good) {
		t.Fatalf("%+v", good)
	}
	_, seal, _ := strings.Cut(good.Proof, ".")
	for name, bad := range map[string]Term{
		"another number":  {Number: 8, Proof: good.Proof},
		"another machine": {Number: 7, Proof: ids.New(MachineID) + "." + seal},
		"another key":     key().Prove(7, id),
		"no proof":        {Number: 7},
		"half a proof":    {Number: 7, Proof: good.Proof[:len(good.Proof)-4]},
		"nothing":         {},
	} {
		if main.Proves(bad) {
			t.Error(name)
		}
	}
	if (PrivateKey{}).Proves((PrivateKey{}).Prove(7, id)) {
		t.Error("no key proves something")
	}
}
