package push

import (
	"bytes"
	"crypto/ecdh"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/push/pushtest"
)

func raw(t *testing.T, s string) []byte {
	t.Helper()
	b, err := b64.DecodeString(s)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// The example of RFC 8291, section 5.
func TestANoticeIsEncryptedAsTheStandardSays(t *testing.T) {
	t.Parallel()
	own, err := ecdh.P256().NewPrivateKey(raw(t, "yfWPiYE-n46HLnH0KqZOF1fJJU3MYrct3AELtAQ-oRw"))
	if err != nil {
		t.Fatal(err)
	}
	to, err := ecdh.P256().NewPublicKey(raw(t, "BCVxsr7N_eNgVRqvHtD0zTZsEc6-VV-JvLexhqUzORcxaOzi6-AYWXvTBHm4bjyPjs7Vd8pZGH6SRpkNtoIAiw4"))
	if err != nil {
		t.Fatal(err)
	}
	got, err := sealWith(own, raw(t, "DGv6ra1nlYgDCS1FRnbzlw"), to, raw(t, "BTBZMqHH6r4Tts7J_aSIgg"), []byte("When I grow up, I want to be a watermelon"), 1)
	if err != nil {
		t.Fatal(err)
	}
	want := "DGv6ra1nlYgDCS1FRnbzlwAAEABBBP4z9KsN6nGRTbVYI_c7VJSPQTBtkgcy27mlmlMoZIIgDll6e3vCYLocInmYWAmS6TlzAC8wEqKK6PBru3jl7A_yl95bQpu6cVPTpK4Mqgkf1CXztLVBSt2Ks3oZwbuwXPXLWyouBWLVWGNWQexSgSxsj_Qulcy4a-fN"
	if b64.EncodeToString(got) != want {
		t.Errorf("%s", b64.EncodeToString(got))
	}
}

func TestTheLengthOfANoticeTellsLittle(t *testing.T) {
	t.Parallel()
	s := pushtest.New(t)
	b := s.Subscribe("")
	to, err := ecdh.P256().NewPublicKey(raw(t, b.Key))
	if err != nil {
		t.Fatal(err)
	}
	sizes := map[int]bool{}
	for _, n := range []int{1, 17, 300, 511, 512, maxPlain} {
		plain := bytes.Repeat([]byte("a"), n)
		sealed, err := seal(to, raw(t, b.Secret), plain)
		if err != nil {
			t.Fatal(err)
		}
		if got, err := b.Open(sealed); err != nil || !bytes.Equal(got, plain) {
			t.Fatalf("%d: %v", n, err)
		}
		if len(sealed) > recordSize {
			t.Errorf("%d bytes become %d", n, len(sealed))
		}
		sizes[len(sealed)] = true
	}
	if len(sizes) != 3 {
		t.Errorf("%d lengths", len(sizes))
	}
	if _, err := seal(to, raw(t, b.Secret), make([]byte, maxPlain+1)); err == nil {
		t.Error("a notice no push service takes")
	}
	long := payload{Tag: topic("x"), Title: strings.Repeat("\U0001F600", 5000), Text: strings.Repeat("\"\U0001F600", 5000), Path: "/inbox/inb_1"}
	if n := len(long.bytes()); n > maxPlain {
		t.Errorf("the longest notice has %d bytes", n)
	}
}

func TestOnlyPushServicesOfTheInternetAreTaken(t *testing.T) {
	t.Parallel()
	good := pushtest.New(t).Subscribe("")
	with := func(endpoint string) Subscription {
		return Subscription{Endpoint: endpoint, Key: good.Key, Secret: good.Secret}
	}
	for _, at := range []string{good.Endpoint, "https://push.example.com:443/a?b=c"} {
		if _, err := parse(with(at)); err != nil {
			t.Errorf("%s: %v", at, err)
		}
	}
	for _, at := range []string{
		"", "http://push.example.com/a", "https://127.0.0.1/a", "https://[::1]/a", "https://192.168.1.4/a", "https://localhost/a", "https://localhost./a", "https://router/a",
		"https://push.example.com:8443/a", "https://push.example.com:/a", "https://me:secret@push.example.com/a", "https://push.example.com/a#b", "ftp://push.example.com/a", "https:push.example.com",
		"https://push.example.com/" + strings.Repeat("a", maxEndpoint),
	} {
		if _, err := parse(with(at)); err == nil {
			t.Errorf("%s was taken", at)
		}
	}
	for _, s := range []Subscription{
		{Endpoint: good.Endpoint, Secret: good.Secret},
		{Endpoint: good.Endpoint, Key: good.Key[:20], Secret: good.Secret},
		{Endpoint: good.Endpoint, Key: b64.EncodeToString(append([]byte{4}, make([]byte, 64)...)), Secret: good.Secret},
		{Endpoint: good.Endpoint, Key: good.Key},
		{Endpoint: good.Endpoint, Key: good.Key, Secret: good.Secret + "AAAA"},
	} {
		if _, err := parse(s); err == nil {
			t.Errorf("%+v was taken", s)
		}
	}
}

func FuzzParse(f *testing.F) {
	f.Add("https://push.example.com/a", "BCVxsr7N_eNgVRqvHtD0zTZsEc6-VV-JvLexhqUzORcxaOzi6-AYWXvTBHm4bjyPjs7Vd8pZGH6SRpkNtoIAiw4", "BTBZMqHH6r4Tts7J_aSIgg")
	f.Add("https://[::1%25a]:443/", "BA==", "")
	f.Fuzz(func(t *testing.T, endpoint, key, secret string) {
		got, err := parse(Subscription{Endpoint: endpoint, Key: key, Secret: secret})
		if err != nil {
			return
		}
		if len(got.key) != pointSize || len(got.secret) != authSize || !strings.HasPrefix(got.endpoint, "https://") {
			t.Errorf("%q", got.endpoint)
		}
		if again, err := parse(Subscription{Endpoint: got.endpoint, Key: key, Secret: secret}); err != nil || again.endpoint != got.endpoint {
			t.Errorf("%q changes to %q: %v", got.endpoint, again.endpoint, err)
		}
	})
}
