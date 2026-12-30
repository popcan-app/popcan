package attest

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"
	"time"
)

type known struct{ digest, ref, file, id string }

var real = map[string]known{
	"popcan": {"sha256:575950969266ee1305442f640b3211129c2ef370dd27b991f7ad5295708d1dc5", "refs/heads/main", "image.yml", "1484310265"},
	"device": {"sha256:7d10aed6f6b159e56849096da3ed4bb1d446e15f1ef7f4fc4534ebe7d19c1d13", "refs/heads/main", "release.yml", "1483868922"},
	"agents": {"sha256:7f9d5f176d8468912421fa1a8a7f75bbbf04c3284ecb1caeb71739ba5fbbb69e", "refs/heads/main", "image.yml", "1499844240"},
	"voice":  {"sha256:08d9e7346b515a0fe82eef09caf476ebf2e81ffb9a5ac0464525b8b9ca9e003c", "refs/tags/v0.2.0", "release.yml", "1517963297"},
}

func (k known) by(name string) Workflow {
	return Workflow{Repo: "popcan-app/" + name, RepoID: k.id, OwnerID: "364925383", File: k.file}
}

func read(t testing.TB, name string) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name + ".json")
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestTheImagesOfTodayAreProven(t *testing.T) {
	t.Parallel()
	for name, k := range real {
		got, err := Check(read(t, name), "ghcr.io/popcan-app/"+name, k.digest, k.by(name))
		if err != nil || got.Ref != k.ref || len(got.Commit) != 40 || got.At.Year() != 2026 {
			t.Errorf("%s: %+v %v", name, got, err)
		}
	}
}

func TestWhatWasAskedHasToFit(t *testing.T) {
	t.Parallel()
	k, raw, source := real["popcan"], read(t, "popcan"), "ghcr.io/popcan-app/popcan"
	refused := func(name, source, digest string, by Workflow) {
		if got, err := Check(raw, source, digest, by); !errors.Is(err, ErrRefused) || got != (Built{}) {
			t.Errorf("%s: %+v %v", name, got, err)
		}
	}
	by := k.by("popcan")
	refused("another image", source, real["device"].digest, by)
	refused("no digest", source, "", by)
	refused("another name", "ghcr.io/popcan-app/device", k.digest, by)
	for name, change := range map[string]func(*Workflow){
		"another repository":     func(w *Workflow) { w.Repo = "popcan-app/popca" },
		"a repository made anew": func(w *Workflow) { w.RepoID = "1" },
		"another owner":          func(w *Workflow) { w.OwnerID = "1" },
		"another workflow":       func(w *Workflow) { w.File = "ci.yml" },
		"nobody":                 func(w *Workflow) { *w = Workflow{} },
		"no number":              func(w *Workflow) { w.RepoID = "" },
	} {
		w := by
		change(&w)
		refused(name, source, k.digest, w)
	}
}

func change(t *testing.T, raw []byte, at string, f func(any) any) []byte {
	t.Helper()
	var whole any
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	if err := d.Decode(&whole); err != nil {
		t.Fatal(err)
	}
	path := strings.Split(at, ".")
	in := whole
	for _, p := range path[:len(path)-1] {
		if l, ok := in.([]any); ok {
			in = l[0]
		}
		in = in.(map[string]any)[p]
	}
	if l, ok := in.([]any); ok {
		in = l[0]
	}
	last := path[len(path)-1]
	m := in.(map[string]any)
	if _, ok := m[last]; !ok {
		t.Fatalf("no %s", at)
	}
	m[last] = f(m[last])
	out, err := json.Marshal(whole)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func flip(t *testing.T) func(any) any {
	return func(v any) any {
		b, err := base64.StdEncoding.DecodeString(v.(string))
		if err != nil {
			t.Fatal(err)
		}
		b[len(b)/2] ^= 1
		return base64.StdEncoding.EncodeToString(b)
	}
}

func TestNothingInItCanBeChanged(t *testing.T) {
	t.Parallel()
	k, raw := real["popcan"], read(t, "popcan")
	other := read(t, "device")
	const m, e = "verificationMaterial.", "verificationMaterial.tlogEntries."
	set := func(s any) func(any) any { return func(any) any { return s } }
	cases := map[string][]byte{"nothing": nil, "no object": []byte("[]"), "too long": bytes.Repeat([]byte(" "), MaxBundle+1)}
	for _, at := range []string{
		"dsseEnvelope.payload", "dsseEnvelope.signatures.sig", m + "certificate.rawBytes", e + "canonicalizedBody", e + "logId.keyId",
		e + "inclusionPromise.signedEntryTimestamp", e + "inclusionProof.rootHash",
	} {
		cases[at] = change(t, raw, at, flip(t))
	}
	cases["time"] = change(t, raw, e+"integratedTime", set("1798652312"))
	cases["index"] = change(t, raw, e+"logIndex", set("7"))
	cases["index in the tree"] = change(t, raw, e+"inclusionProof.logIndex", set("7"))
	cases["size"] = change(t, raw, e+"inclusionProof.treeSize", set("307425364"))
	cases["checkpoint"] = change(t, raw, e+"inclusionProof.checkpoint.envelope", func(v any) any { return strings.Replace(v.(string), "\n", "x\n", 1) })
	cases["no path"] = change(t, raw, e+"inclusionProof.hashes", set([]string{}))
	cases["type"] = change(t, raw, "dsseEnvelope.payloadType", set("text/plain"))
	cases["kind"] = change(t, raw, e+"kindVersion.version", set("0.0.2"))
	cases["no log"] = change(t, raw, m+"tlogEntries", set([]any{}))
	var from map[string]any
	if err := json.Unmarshal(other, &from); err != nil {
		t.Fatal(err)
	}
	cases["the envelope of another image"] = change(t, raw, "dsseEnvelope", set(from["dsseEnvelope"]))
	cases["the log of another image"] = change(t, raw, m+"tlogEntries", set(from["verificationMaterial"].(map[string]any)["tlogEntries"]))
	cases["the certificate of another image"] = change(t, raw, m+"certificate", set(from["verificationMaterial"].(map[string]any)["certificate"]))
	for name, b := range cases {
		if got, err := Check(b, "ghcr.io/popcan-app/popcan", k.digest, k.by("popcan")); !errors.Is(err, ErrRefused) {
			t.Errorf("%s: %+v %v", name, got, err)
		}
	}
}

func TestEachPartOfTheTrustIsNeeded(t *testing.T) {
	t.Parallel()
	k, raw := real["popcan"], read(t, "popcan")
	for name, change := range map[string]func(*trust){
		"no authority":                           func(r *trust) { r.authorities = nil },
		"an old authority":                       func(r *trust) { r.authorities = r.authorities[:1] },
		"no log":                                 func(r *trust) { r.logs = nil },
		"no log of certificates":                 func(r *trust) { r.certLogs = nil },
		"another key of the log":                 func(r *trust) { r.logs[0].key = r.certLogs[0].key },
		"another key of the log of certificates": func(r *trust) { r.certLogs[1].key = r.logs[0].key },
		"a log that ended":                       func(r *trust) { r.logs[0].when.End = time.Unix(1_700_000_000, 0) },
	} {
		r, err := parseTrust(root)
		if err != nil {
			t.Fatal(err)
		}
		change(r)
		if _, err := r.check(raw, "ghcr.io/popcan-app/popcan", k.digest, k.by("popcan")); !errors.Is(err, ErrRefused) {
			t.Errorf("%s: %v", name, err)
		}
	}
	for _, b := range []string{"", "{}", `{"tlogs":[{}],"ctlogs":[{}],"certificateAuthorities":[{}]}`} {
		if _, err := parseTrust([]byte(b)); err == nil {
			t.Errorf("%q is a root of trust", b)
		}
	}
}

func FuzzCheck(f *testing.F) {
	for name := range real {
		f.Add(read(f, name))
	}
	k := real["popcan"]
	good := read(f, "popcan")
	want, err := Check(good, "ghcr.io/popcan-app/popcan", k.digest, k.by("popcan"))
	if err != nil {
		f.Fatal(err)
	}
	f.Fuzz(func(t *testing.T, raw []byte) {
		if got, err := Check(raw, "ghcr.io/popcan-app/popcan", k.digest, k.by("popcan")); err == nil && got != want {
			t.Errorf("%+v", got)
		}
	})
}
