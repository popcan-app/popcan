package backup

import (
	"bufio"
	"bytes"
	"crypto/rand"
	"errors"
	"io"
	"strings"
	"testing"
)

func seal(t testing.TB, pub PublicKey, plain []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	s, err := newSealer(&buf, pub, rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Write(plain); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func open(sealed, priv []byte) ([]byte, error) {
	o, err := newOpener(bytes.NewReader(sealed), priv)
	if err != nil {
		return nil, err
	}
	return io.ReadAll(o)
}

func TestSealRoundTrip(t *testing.T) {
	t.Parallel()
	rec, pub, err := GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	priv, pub2, err := ParseRecoveryKey(rec)
	if err != nil || pub2 != pub {
		t.Fatal("recovery key does not round-trip", err)
	}
	for _, n := range []int{0, 1, chunkSize - 1, chunkSize, chunkSize + 1, 3*chunkSize + 7} {
		plain := bytes.Repeat([]byte{byte(n)}, n)
		sealed := seal(t, pub, plain)
		id, ok := ReadKeyID(bufio.NewReader(bytes.NewReader(sealed)))
		if !ok || id != pub.ID() {
			t.Fatalf("%d: key id %q", n, id)
		}
		if bytes.Contains(sealed, bytes.Repeat([]byte{byte(n)}, 32)) && n >= 32 {
			t.Fatalf("%d: plaintext visible", n)
		}
		got, err := open(sealed, priv)
		if err != nil || !bytes.Equal(got, plain) {
			t.Fatalf("%d: %v", n, err)
		}
	}
}

func TestSealAttacks(t *testing.T) {
	t.Parallel()
	rec, _, _ := GenerateKey(rand.Reader)
	other, _, _ := ParseRecoveryKey(rec)
	recOwn, pubOwn, _ := GenerateKey(rand.Reader)
	priv, _, _ := ParseRecoveryKey(recOwn)
	plain := bytes.Repeat([]byte("popcan"), chunkSize/2)
	sealed := seal(t, pubOwn, plain)
	if _, err := open(sealed, other); !errors.Is(err, ErrKey) {
		t.Fatalf("wrong key %v", err)
	}
	flip := func(i int) []byte {
		b := bytes.Clone(sealed)
		b[i] ^= 1
		return b
	}
	cases := map[string][]byte{
		"tampered body":      flip(len(sealed) - 1),
		"tampered prefix":    flip(headerLen - 1),
		"tampered ephemeral": flip(len(cryptMagic) + 1 + keyIDLen),
		"cut at a chunk":     sealed[:headerLen+sealedChunk],
		"cut inside a chunk": sealed[:headerLen+sealedChunk+100],
		"header only":        sealed[:headerLen],
		"short header":       sealed[:10],
		"appended":           append(bytes.Clone(sealed), 0),
		"wrong magic":        append([]byte("XXXX"), sealed[4:]...),
	}
	swapped := bytes.Clone(sealed[:headerLen])
	swapped = append(swapped, sealed[headerLen+sealedChunk:headerLen+2*sealedChunk]...)
	swapped = append(swapped, sealed[headerLen:headerLen+sealedChunk]...)
	swapped = append(swapped, sealed[headerLen+2*sealedChunk:]...)
	cases["reordered"] = swapped
	for name, b := range cases {
		if got, err := open(b, priv); err == nil {
			t.Fatalf("%s opened (%d bytes)", name, len(got))
		}
	}
}

func TestRecoveryKeyParsing(t *testing.T) {
	t.Parallel()
	rec, pub, _ := GenerateKey(rand.Reader)
	if !strings.HasPrefix(rec, "PCBK1-") {
		t.Fatal(rec)
	}
	for _, v := range []string{strings.ToLower(rec), " " + strings.ReplaceAll(rec, "-", " ") + "\n", strings.ReplaceAll(rec, "-", "")} {
		if _, p, err := ParseRecoveryKey(v); err != nil || p != pub {
			t.Fatalf("%q %v", v, err)
		}
	}
	typo := []byte(rec)
	if typo[8] == 'A' {
		typo[8] = 'B'
	} else {
		typo[8] = 'A'
	}
	for _, v := range []string{"", "PCBK1", string(typo), rec + "AAAA", "PCBK2" + rec[5:], strings.Repeat("A", 300), rec[:len(rec)-4], "PCBK1-!!!!"} {
		if _, _, err := ParseRecoveryKey(v); !errors.Is(err, ErrKey) {
			t.Fatalf("accepted %q", v)
		}
	}
}

func FuzzOpen(f *testing.F) {
	rec, pub, _ := GenerateKey(rand.Reader)
	priv, _, _ := ParseRecoveryKey(rec)
	f.Add(seal(f, pub, []byte("hello")))
	f.Add([]byte("PCBK\x01"))
	f.Fuzz(func(t *testing.T, b []byte) {
		got, err := open(b, priv)
		if err == nil && len(got) > len(b) {
			t.Fatal("more plaintext than input")
		}
	})
}

func FuzzParseRecoveryKey(f *testing.F) {
	rec, _, _ := GenerateKey(rand.Reader)
	f.Add(rec)
	f.Add("PCBK1-AAAA")
	f.Fuzz(func(t *testing.T, s string) {
		priv, pub, err := ParseRecoveryKey(s)
		if err != nil {
			return
		}
		if p, _ := publicOf(priv); p != pub {
			t.Fatal("public key mismatch")
		}
	})
}

func TestDecrypt(t *testing.T) {
	t.Parallel()
	rec, pub, _ := GenerateKey(rand.Reader)
	plain := bytes.Repeat([]byte("x"), chunkSize+5)
	var out bytes.Buffer
	if err := Decrypt(&out, bytes.NewReader(seal(t, pub, plain)), rec); err != nil || !bytes.Equal(out.Bytes(), plain) {
		t.Fatal(err)
	}
	other, _, _ := GenerateKey(rand.Reader)
	if err := Decrypt(io.Discard, bytes.NewReader(seal(t, pub, plain)), other); !errors.Is(err, ErrKey) {
		t.Fatal(err)
	}
	if err := Decrypt(io.Discard, strings.NewReader("not a backup"), rec); !errors.Is(err, ErrArchive) {
		t.Fatal(err)
	}
}
