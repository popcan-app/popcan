package phonefit

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

type at struct {
	name string
	kind byte
	val  any
}

func start(tag string, attrs ...at) []token {
	out := []token{{event: eventStart, kind: typeInterned, value: []byte(tag)}}
	for _, a := range attrs {
		t := token{event: eventAttr, kind: a.kind, name: a.name}
		switch v := a.val.(type) {
		case string:
			t.value = []byte(v)
		case int32:
			t.value = binary.BigEndian.AppendUint32(nil, uint32(v))
		case int64:
			t.value = binary.BigEndian.AppendUint64(nil, uint64(v))
		}
		out = append(out, t)
	}
	return out
}

func end(tag string) []token {
	return []token{{event: eventEnd, kind: typeInterned, value: []byte(tag)}}
}

func apk(t *testing.T, libs ...string) []byte {
	t.Helper()
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for _, n := range append([]string{"AndroidManifest.xml"}, libs...) {
		w, err := z.Create(n)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte("made of " + n)); err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func sum(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

type made struct {
	t   *testing.T
	dir string
}

func (m made) put(name string, b []byte) {
	m.t.Helper()
	p := filepath.Join(m.dir, name)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		m.t.Fatal(err)
	}
	if err := os.WriteFile(p, b, 0o640); err != nil {
		m.t.Fatal(err)
	}
}

func (m made) has(name string) bool {
	_, err := os.Lstat(filepath.Join(m.dir, name))
	return err == nil
}

func (m made) read(name string) []byte {
	m.t.Helper()
	b, err := os.ReadFile(filepath.Join(m.dir, name))
	if err != nil {
		m.t.Fatal(err)
	}
	return b
}

func (m made) enabled() map[string]int64 {
	m.t.Helper()
	list, err := decodeABX(m.read("system/users/0/package-restrictions.xml"))
	if err != nil {
		m.t.Fatal(err)
	}
	out := map[string]int64{}
	for i, x := range list {
		if x.tag(eventStart, "pkg") {
			has := list[i+1 : attrs(list, i)]
			n, _ := attrOf(has, "name")
			e, _ := attrOf(has, "enabled")
			out[string(n.value)] = e.number()
		}
	}
	return out
}

// phone is data of an x86 phone: "both" and "plain" run anywhere, "swap" and "grey" do not.
func phone(t *testing.T) made {
	t.Helper()
	m := made{t, t.TempDir()}
	list := []token{{event: 0, kind: typeNull}}
	list = append(list, start("packages")...)
	list = append(list, start("version", at{"fingerprint", typeString, "popcan/phone:16/x"})...)
	list = append(list, end("version")...)
	for i, p := range []string{"both", "plain", "swap", "grey"} {
		list = append(list, start("package", at{"name", typeString, "org." + p}, at{"codePath", typeString, "/data/app/~~x==/org." + p}, at{"primaryCpuAbi", typeString, "x86_64"}, at{"version", typeLong, int64(10 + i)})...)
		list = append(list, start("sigs", at{"count", typeInt, int32(1)})...)
		cert := []at{{"index", typeInt, int32(7)}}
		if i == 0 {
			cert = append(cert, at{"key", typeHex, "certificate"})
		}
		list = append(append(append(list, start("cert", cert...)...), end("cert")...), end("sigs")...)
		list = append(list, end("package")...)
	}
	list = append(list, start("package", at{"name", typeString, "com.android.image"}, at{"codePath", typeString, "/system/app/Image"})...)
	list = append(append(list, end("package")...), end("packages")...)
	m.put("system/packages.xml", encodeABX(list))
	m.put("system/packages.xml.reservecopy", []byte("old"))
	limits := start("package-restrictions")
	for _, p := range []string{"both", "plain", "swap", "grey"} {
		has := []at{{"name", typeString, "org." + p}}
		if p == "grey" {
			has = append(has, at{"enabled", typeInt, int32(1)})
		}
		limits = append(append(limits, start("pkg", has...)...), end("pkg")...)
	}
	m.put("system/users/0/package-restrictions.xml", encodeABX(append(limits, end("package-restrictions")...)))
	m.put("app/~~x==/org.both/base.apk", apk(t, "lib/x86_64/liba.so", "lib/arm64-v8a/liba.so"))
	m.put("app/~~x==/org.both/lib/x86_64/liba.so", []byte("old"))
	m.put("app/~~x==/org.both/oat/x86_64/base.odex", []byte("old"))
	m.put("app/~~x==/org.plain/base.apk", apk(t))
	m.put("app/~~x==/org.swap/base.apk", apk(t, "lib/x86_64/libb.so"))
	m.put("app/~~x==/org.swap/split_config.x86_64.apk", apk(t, "lib/x86_64/libb.so"))
	m.put("app/~~x==/org.grey/base.apk", apk(t, "lib/x86_64/libc.so"))
	m.put("app/~~x==/org.grey/lib/x86_64/libc.so", []byte("old"))
	m.put("data/org.grey/files/note", []byte("kept"))
	m.put("data/org.grey/code_cache/x", []byte("old"))
	m.put("user_de/0/org.grey/code_cache/x", []byte("old"))
	m.put("dalvik-cache/x86_64/boot", []byte("old"))
	m.put("system/package_cache/x", []byte("old"))
	return m
}

func fates(r Report) map[string]Fate {
	out := map[string]Fate{}
	for _, a := range r.Apps {
		out[a.Package] = a.Fate
	}
	return out
}

func TestALookSaysWhatHappensAndChangesNothing(t *testing.T) {
	m := phone(t)
	before := m.read("system/packages.xml")
	r := Run(m.dir, "", Job{Look: true, Arch: "arm64"})
	if r.Fault() != nil || !r.Changed || r.Was != "amd64" || len(r.Apps) != 4 {
		t.Fatalf("%+v", r)
	}
	if f := fates(r); f["org.both"] != Runs || f["org.plain"] != Runs || f["org.swap"] != Off || f["org.grey"] != Off {
		t.Fatal(f)
	}
	for _, a := range r.Apps {
		if !slices.Equal(a.Signers, []string{sum([]byte("certificate"))}) {
			t.Fatalf("%s is signed by %v", a.Package, a.Signers)
		}
	}
	if r.Apps[2].Package != "org.plain" || r.Apps[2].Code != 11 {
		t.Fatalf("%+v", r.Apps[2])
	}
	if !bytes.Equal(before, m.read("system/packages.xml")) || !m.has("dalvik-cache/x86_64/boot") {
		t.Fatal("a look changed the data")
	}
}

func TestTheDataFitsTheOtherProcessor(t *testing.T) {
	m := phone(t)
	file := apk(t, "lib/arm64-v8a/libb.so")
	m.put(dropDir+"/"+sum(file)+".apk", file)
	job := Job{Arch: "arm64", Swaps: []Swap{{"org.swap", 12, sum(file)}}}
	r := Run(m.dir, "", job)
	if r.Fault() != nil || !r.Changed || fates(r)["org.swap"] != Swapped {
		t.Fatalf("%+v", r)
	}
	list, err := decodeABX(m.read("system/packages.xml"))
	if err != nil {
		t.Fatal(err)
	}
	kept := false
	for _, x := range list {
		if x.attr("primaryCpuAbi") && string(x.value) != "arm64-v8a" {
			t.Fatalf("still for %s", x.value)
		}
		kept = kept || x.attr("fingerprint") && string(x.value) == "popcan/phone:16/x"
	}
	if !kept {
		t.Fatal("the fingerprint changed, Android would look at every app again")
	}
	if got := m.enabled(); got["org.grey"] != 3 || got["org.swap"] != 0 || got["org.both"] != 0 {
		t.Fatal(got)
	}
	if !bytes.Equal(m.read("app/~~x==/org.swap/base.apk"), file) {
		t.Fatal("the app has its old file")
	}
	if string(m.read("app/~~x==/org.both/lib/arm64/liba.so")) != "made of lib/arm64-v8a/liba.so" {
		t.Fatal("the library is of the other processor")
	}
	for _, gone := range []string{
		"system/packages.xml.reservecopy", "app/~~x==/org.swap/split_config.x86_64.apk", "app/~~x==/org.both/lib/x86_64", "app/~~x==/org.both/oat",
		"dalvik-cache/x86_64", "system/package_cache", "data/org.grey/code_cache/x", "user_de/0/org.grey/code_cache/x", dropDir,
	} {
		if m.has(gone) {
			t.Error(gone, "is still there")
		}
	}
	if string(m.read("data/org.grey/files/note")) != "kept" || !m.has("app/~~x==/org.grey/base.apk") {
		t.Fatal("a switched off app lost something")
	}
	if again := Run(m.dir, "", job); again.Fault() != nil || !bytes.Equal(m.read("app/~~x==/org.swap/base.apk"), file) || !m.has("app/~~x==/org.both/lib/arm64/liba.so") {
		t.Fatalf("the answer was lost and the job comes again: %+v", again)
	}
	if again := Run(m.dir, "", Job{Arch: "arm64"}); again.Fault() != nil || m.enabled()["org.grey"] != 3 {
		t.Fatalf("%+v", again)
	}
	if back := Run(m.dir, "", Job{Arch: "amd64"}); back.Fault() != nil || fates(back)["org.swap"] != Off {
		t.Fatalf("%+v", back)
	}
	if got := m.enabled(); got["org.grey"] != 1 || got["org.swap"] != 3 {
		t.Fatal("the way back did not switch the app on as it was", got)
	}
}

func TestAWrongFileChangesNoApp(t *testing.T) {
	good := apk(t, "lib/arm64-v8a/libb.so")
	for name, file := range map[string][]byte{"other": []byte("other"), "none": nil, "old processor": apk(t, "lib/x86_64/libb.so")} {
		m := phone(t)
		want := sum(good)
		if name == "old processor" {
			want = sum(file)
		}
		if file != nil {
			m.put(dropDir+"/"+want+".apk", file)
		}
		before := m.read("app/~~x==/org.swap/base.apk")
		r := Run(m.dir, "", Job{Arch: "arm64", Swaps: []Swap{{"org.swap", 12, want}}})
		if !errors.Is(r.Fault(), ErrSwap) || r.Changed {
			t.Errorf("%s: %+v", name, r)
		}
		if !bytes.Equal(before, m.read("app/~~x==/org.swap/base.apk")) || m.has("app/~~x==/org.swap/base.apk.new") {
			t.Errorf("%s: the app was touched", name)
		}
		if again := Run(m.dir, "", Job{Arch: "arm64"}); again.Fault() != nil || !again.Changed {
			t.Errorf("%s: a run after it: %+v", name, again)
		}
	}
}

func TestAnAppThatWasUpdatedMeanwhileGetsNoOlderFile(t *testing.T) {
	m := phone(t)
	file := apk(t, "lib/arm64-v8a/libb.so")
	m.put(dropDir+"/"+sum(file)+".apk", file)
	before := m.read("app/~~x==/org.swap/base.apk")
	r := Run(m.dir, "", Job{Arch: "arm64", Swaps: []Swap{{"org.swap", 10, sum(file)}}})
	if r.Fault() != nil || fates(r)["org.swap"] != Off || !bytes.Equal(before, m.read("app/~~x==/org.swap/base.apk")) {
		t.Fatalf("%+v", r)
	}
}

func TestAListOfAUserThatCannotBeReadChangesNothing(t *testing.T) {
	m := phone(t)
	m.put("system/users/10/package-restrictions.xml", []byte("<package-restrictions/>"))
	if r := Run(m.dir, "", Job{Arch: "arm64"}); !errors.Is(r.Fault(), ErrFormat) || !m.has("app/~~x==/org.both/lib/x86_64/liba.so") || m.enabled()["org.grey"] != 1 {
		t.Fatalf("%+v", r)
	}
}

func TestALinkLeadsNowhere(t *testing.T) {
	m := phone(t)
	out := t.TempDir()
	if err := os.WriteFile(filepath.Join(out, "mine"), []byte("mine"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, link := range []string{"data/org.evil/code_cache", "misc/apexdata/com.android.art/dalvik-cache", "app/~~x==/org.both/oat/x"} {
		m.put(link+".d/x", nil)
		if err := os.Symlink(out, filepath.Join(m.dir, link)); err != nil {
			t.Fatal(err)
		}
	}
	if r := Run(m.dir, "", Job{Arch: "arm64"}); r.Fault() != nil {
		t.Fatalf("%+v", r)
	}
	if _, err := os.Stat(filepath.Join(out, "mine")); err != nil {
		t.Fatal("a file behind a link is gone")
	}
	if err := os.RemoveAll(filepath.Join(m.dir, "app/~~x==/org.both/lib")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(out, filepath.Join(m.dir, "app/~~x==/org.both/lib")); err != nil {
		t.Fatal(err)
	}
	if r := Run(m.dir, "", Job{Arch: "amd64"}); r.Fault() == nil {
		t.Fatal("libraries were unpacked behind a link")
	}
	if list, err := os.ReadDir(out); err != nil || len(list) != 1 {
		t.Fatal(list, err)
	}
}

func TestADamagedListChangesNothing(t *testing.T) {
	m := phone(t)
	m.put("system/packages.xml", []byte("<packages/>"))
	if r := Run(m.dir, "", Job{Arch: "arm64"}); !errors.Is(r.Fault(), ErrFormat) || !m.has("dalvik-cache/x86_64/boot") {
		t.Fatalf("%+v", r)
	}
}

func TestAJobIsReadStrictly(t *testing.T) {
	ok := sum(nil)
	for in, want := range map[string]error{
		`{"arch":"arm64"}`:          nil,
		`{"arch":"riscv64"}`:        ErrArch,
		`{"arch":"arm64","more":1}`: ErrJob,
		`{"arch":"arm64","swaps":[{"package":"../x","sha256":"` + ok + `"}]}`:        ErrJob,
		`{"arch":"arm64","swaps":[{"package":"org.x","sha256":"../../etc/passwd"}]}`: ErrJob,
	} {
		if _, err := Decode(in); !errors.Is(err, want) {
			t.Errorf("%s: %v", in, err)
		}
	}
	if _, err := Read([]byte(`{"apps":[{"package":"org.x","fate":"gone"}]}`)); !errors.Is(err, ErrFormat) {
		t.Error(err)
	}
}

func FuzzDecodeABX(f *testing.F) {
	f.Add(encodeABX(append(start("package", at{"name", typeString, "org.x"}, at{"version", typeLong, int64(1)}), end("package")...)))
	f.Add([]byte(magic + "\x3f\xff\xff"))
	f.Fuzz(func(t *testing.T, b []byte) {
		list, err := decodeABX(b)
		if err != nil {
			return
		}
		again, err := decodeABX(encodeABX(list))
		if err != nil || len(again) != len(list) {
			t.Fatalf("%d became %d: %v", len(list), len(again), err)
		}
	})
}
