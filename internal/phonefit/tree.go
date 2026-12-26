package phonefit

import (
	"archive/zip"
	"cmp"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"slices"
	"strconv"
	"strings"
	"syscall"
)

const (
	packages = "system/packages.xml"
	usersDir = "system/users"
	// switched keeps how apps were set before they were switched off, by user and package.
	switched = "system/popcan-switched-off.json"
	dropDir  = "media/0/" + Drop

	disabledByUser = 3

	maxList    = 256 << 20
	maxApps    = 5000
	maxLibrary = 2 << 30
	maxEntries = 200_000
)

type installed struct {
	App
	// dir is below the data, libs says that Android had unpacked its libraries.
	dir  string
	libs bool
	apks []string
}

type tree struct {
	*os.Root
	job Job
	abi string
	// kept is where files that were put aside lie, had what lies there.
	kept string
	had  []saved
}

func run(dir, kept string, j Job) (Report, error) {
	if err := j.Check(); err != nil {
		return Report{}, err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return Report{}, err
	}
	defer func() { _ = root.Close() }()
	t := &tree{Root: root, job: j, abi: abiOf(j.Arch), kept: kept}
	if len(j.Kept) > 0 && !j.Save {
		t.had = readKept(kept)
	}
	list, err := t.xml(packages)
	if errors.Is(err, fs.ErrNotExist) {
		// A phone that never started has nothing that must fit.
		return Report{}, nil
	}
	if err != nil {
		return Report{}, err
	}
	apps, was, other, err := t.apps(list)
	if err != nil {
		return Report{}, err
	}
	r := Report{Was: was}
	for _, a := range apps {
		r.Apps = append(r.Apps, a.App)
	}
	if j.Save {
		return r, t.save(apps)
	}
	marks, err := t.marks()
	if err != nil {
		return r, err
	}
	if j.Look {
		r.Changed = other || len(marks) > 0
		return r, nil
	}
	if !other && len(j.Swaps) == 0 && len(marks) == 0 {
		return r, nil
	}
	return r, t.fit(&r, list, apps, marks)
}

// fit leaves the list of apps for the end: until it is written, another run does everything again.
func (t *tree) fit(r *Report, list []token, apps []installed, marks map[string]map[string]int32) error {
	if err := t.restrict(apps, marks); err != nil {
		return err
	}
	for _, a := range apps {
		if err := t.app(a); err != nil {
			return err
		}
	}
	if err := errors.Join(t.tidy(), t.sync()); err != nil {
		return err
	}
	for i := range list {
		if list[i].attr("primaryCpuAbi") {
			list[i].kind, list[i].value = typeString, []byte(t.abi)
		}
	}
	if err := t.put(packages, encodeABX(list)); err != nil {
		return err
	}
	r.Changed = true
	return errors.Join(t.drop(packages+".reservecopy", "system/packages-backup.xml"), t.RemoveAll(dropDir), t.sync())
}

func (t *tree) apps(list []token) (apps []installed, was string, other bool, err error) {
	certs := map[int64]string{}
	path := []string{}
	var now *installed
	for i, x := range list {
		switch x.event {
		case eventStart:
			path = append(path, string(x.value))
			has := list[i+1 : attrs(list, i)]
			if p, ok := attrOf(has, "primaryCpuAbi"); ok {
				was = cmp.Or(was, archOf(string(p.value)))
				other = other || string(p.value) != t.abi
			}
			switch {
			case string(x.value) == "package" && len(path) == 2:
				now = &installed{Signers: []string{}, ABIs: []string{}}
				if n, ok := attrOf(has, "name"); ok {
					now.Package = string(n.value)
				}
				if c, ok := attrOf(has, "codePath"); ok {
					now.dir = strings.TrimPrefix(string(c.value), "/data/")
				}
				if v, ok := attrOf(has, "version"); ok {
					now.Code = v.number()
				}
			case string(x.value) == "cert" && len(path) > 2:
				at, _ := attrOf(has, "index")
				if key, ok := attrOf(has, "key"); ok && key.kind == typeHex {
					sum := sha256.Sum256(key.value)
					certs[at.number()] = hex.EncodeToString(sum[:])
				}
				if s := certs[at.number()]; now != nil && len(path) == 4 && path[2] == "sigs" && s != "" {
					now.Signers = append(now.Signers, s)
				}
			}
		case eventEnd:
			if len(path) == 0 {
				return nil, "", false, ErrFormat
			}
			if len(path) == 2 && now != nil {
				if name(now.Package) && strings.HasPrefix(now.dir, "app/") && fs.ValidPath(now.dir) {
					apps = append(apps, *now)
				}
				now = nil
			}
			path = path[:len(path)-1]
		}
	}
	if len(apps) > maxApps {
		return nil, "", false, ErrFormat
	}
	slices.SortFunc(apps, func(a, b installed) int { return strings.Compare(a.Package, b.Package) })
	for i := range apps {
		if err := t.look(&apps[i]); err != nil {
			return nil, "", false, err
		}
	}
	return apps, was, other, nil
}

// look says what becomes of an app. One whose files cannot be read is switched off.
func (t *tree) look(a *installed) error {
	names, err := t.names(a.dir)
	if errors.Is(err, fs.ErrNotExist) {
		err = nil
	}
	if err != nil {
		return err
	}
	a.Fate = Runs
	abis := map[string]bool{}
	for _, n := range names {
		if !strings.HasSuffix(n, ".apk") {
			continue
		}
		a.apks = append(a.apks, n)
		if err := t.each(path.Join(a.dir, n), func(_ *zip.File, abi, _ string) error {
			abis[abi] = true
			return nil
		}); err != nil {
			a.Fate = Off
		}
	}
	for x := range abis {
		if abi(x) && len(a.ABIs) < 16 {
			a.ABIs = append(a.ABIs, x)
		}
	}
	slices.Sort(a.ABIs)
	dirs, err := t.names(a.dir + "/lib")
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	for _, d := range dirs {
		if in, err := t.names(path.Join(a.dir, "lib", d)); err == nil && len(in) > 0 {
			a.libs = true
		}
	}
	if len(abis) > 0 && !abis[t.abi] {
		a.Fate = Off
	}
	if slices.ContainsFunc(t.job.Swaps, func(s Swap) bool { return s.Package == a.Package && s.Code == a.Code }) {
		a.Fate = Swapped
	}
	if t.saved(*a) != nil {
		a.Fate = Swapped
	}
	return nil
}

// point is told before each change, and in the tests ends the run there.
var point = func() {}

func (t *tree) Remove(name string) error    { point(); return t.Root.Remove(name) }
func (t *tree) RemoveAll(name string) error { point(); return t.Root.RemoveAll(name) }
func (t *tree) Rename(from, to string) error {
	point()
	return t.Root.Rename(from, to)
}

func (t *tree) names(dir string) ([]string, error) {
	f, err := t.Open(dir)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	list, err := f.ReadDir(-1)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(list))
	for _, x := range list {
		out = append(out, x.Name())
	}
	slices.Sort(out)
	return out, nil
}

// each walks the libraries of one APK.
func (t *tree) each(apk string, do func(f *zip.File, abi, lib string) error) error {
	file, err := t.Open(apk)
	if err != nil {
		return err
	}
	defer func() { _ = file.Close() }()
	st, err := file.Stat()
	if err != nil {
		return err
	}
	if !st.Mode().IsRegular() {
		return fs.ErrInvalid
	}
	z, err := zip.NewReader(file, st.Size())
	if err != nil {
		return err
	}
	if len(z.File) > maxEntries {
		return zip.ErrFormat
	}
	for _, f := range z.File {
		p := strings.Split(f.Name, "/")
		if len(p) != 3 || p[0] != "lib" || !strings.HasSuffix(p[2], ".so") || !fs.ValidPath(f.Name) || strings.ContainsRune(p[2], '\\') {
			continue
		}
		if err := do(f, p[1], p[2]); err != nil {
			return err
		}
	}
	return nil
}

func (t *tree) app(a installed) error {
	st, err := t.Lstat(a.dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if a.Fate == Swapped {
		if a.apks, err = t.swap(a); err != nil {
			return err
		}
	}
	if err := t.RemoveAll(a.dir + "/oat"); err != nil {
		return err
	}
	if a.Fate == Off || len(a.ABIs) == 0 && a.Fate != Swapped {
		return nil
	}
	return t.unpack(a, st)
}

func (t *tree) swap(a installed) ([]string, error) {
	i := slices.IndexFunc(t.job.Swaps, func(s Swap) bool { return s.Package == a.Package })
	if i < 0 {
		return t.restore(a)
	}
	const fresh = "base.apk.new"
	// An app can write there too, and a pipe must not hold the job up.
	from, err := t.OpenFile(dropDir+"/"+t.job.Swaps[i].File(), os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if errors.Is(err, fs.ErrNotExist) {
		if t.placed(a, t.job.Swaps[i]) {
			return a.apks, nil
		}
		return nil, ErrSwap
	}
	if err != nil {
		return nil, err
	}
	defer func() { _ = from.Close() }()
	like := a.dir
	if len(a.apks) > 0 {
		like = path.Join(a.dir, a.apks[0])
	}
	st, err := t.Lstat(like)
	if err != nil {
		return nil, err
	}
	h := sha256.New()
	to := path.Join(a.dir, fresh)
	if err := t.write(to, io.TeeReader(from, h), st, st.Mode().Perm()&0o666); err != nil {
		return nil, err
	}
	fits := false
	any := false
	if err := t.each(to, func(_ *zip.File, abi, _ string) error {
		any, fits = true, fits || abi == t.abi
		return nil
	}); err != nil || any && !fits || hex.EncodeToString(h.Sum(nil)) != t.job.Swaps[i].SHA256 {
		return nil, errors.Join(ErrSwap, t.Remove(to))
	}
	for _, n := range a.apks {
		if err := t.Remove(path.Join(a.dir, n)); err != nil {
			return nil, err
		}
	}
	return []string{"base.apk"}, t.Rename(to, path.Join(a.dir, "base.apk"))
}

// placed says that an earlier run put the file there, which then went from Drop.
func (t *tree) placed(a installed, s Swap) bool {
	if !slices.Equal(a.apks, []string{"base.apk"}) {
		return false
	}
	f, err := t.Open(path.Join(a.dir, "base.apk"))
	if err != nil {
		return false
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	_, err = io.Copy(h, f)
	return err == nil && hex.EncodeToString(h.Sum(nil)) == s.SHA256
}

// unpack puts the libraries where Android had unpacked them for the other processor. An app that reads them from its APK
// gets the empty folder Android makes for it.
func (t *tree) unpack(a installed, like fs.FileInfo) error {
	lib := path.Join(a.dir, "lib")
	to := path.Join(lib, folder(t.job.Arch))
	for _, d := range []string{lib, to} {
		if err := t.Mkdir(d, 0o755); err != nil && !errors.Is(err, fs.ErrExist) {
			return err
		}
		if err := t.like(d, like, 0o755); err != nil {
			return err
		}
	}
	if a.libs {
		left := int64(maxLibrary)
		for _, apk := range a.apks {
			if err := t.each(path.Join(a.dir, apk), func(f *zip.File, abi, name string) error {
				if abi != t.abi {
					return nil
				}
				if left -= int64(min(f.UncompressedSize64, maxLibrary+1)); left < 0 {
					return ErrFormat
				}
				r, err := f.Open()
				if err != nil {
					return err
				}
				defer func() { _ = r.Close() }()
				return t.write(path.Join(to, name), io.LimitReader(r, int64(f.UncompressedSize64)), like, 0o755)
			}); err != nil {
				return err
			}
		}
	}
	dirs, err := t.names(lib)
	for _, d := range dirs {
		if d != folder(t.job.Arch) {
			err = errors.Join(err, t.RemoveAll(path.Join(lib, d)))
		}
	}
	return err
}

func (t *tree) marks() (map[string]map[string]int32, error) {
	b, err := t.read(switched)
	if errors.Is(err, fs.ErrNotExist) {
		return map[string]map[string]int32{}, nil
	}
	if err != nil {
		return nil, err
	}
	out := map[string]map[string]int32{}
	if json.Unmarshal(b, &out) != nil || out == nil {
		out = map[string]map[string]int32{}
	}
	return out, nil
}

// restrict switches off what cannot run, and on again what was switched off here before and can run now.
func (t *tree) restrict(apps []installed, was map[string]map[string]int32) error {
	fate := map[string]Fate{}
	for _, a := range apps {
		fate[a.Package] = a.Fate
	}
	users, err := t.names(usersDir)
	if err != nil {
		return err
	}
	type change struct {
		file string
		list []token
	}
	var files []change
	all := map[string]map[string]int32{}
	for _, u := range users {
		if _, err := strconv.ParseUint(u, 10, 31); err != nil {
			continue
		}
		file := path.Join(usersDir, u, "package-restrictions.xml")
		list, err := t.xml(file)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		off := map[string]int32{}
		out := make([]token, 0, len(list))
		for i := 0; i < len(list); i++ {
			out = append(out, list[i])
			if !list[i].tag(eventStart, "pkg") {
				continue
			}
			end := attrs(list, i)
			has := slices.Clone(list[i+1 : end])
			i = end - 1
			n, _ := attrOf(has, "name")
			pkg := string(n.value)
			e, _ := attrOf(has, "enabled")
			before, noted := was[u][pkg]
			switch is := int32(e.number()); fate[pkg] {
			case Off:
				if !noted || is != disabledByUser {
					before = is
				}
				off[pkg] = before
				has = enable(has, disabledByUser)
			case Runs, Swapped:
				if noted && is == disabledByUser {
					has = enable(has, before)
				}
			}
			out = append(out, has...)
		}
		if len(off) > 0 {
			all[u] = off
		}
		files = append(files, change{file, out})
	}
	b, err := json.Marshal(all)
	if err != nil {
		return err
	}
	// The way back is written first, and a run that is repeated keeps what stands in it.
	if len(all) > 0 {
		if err := t.put(switched, b); err != nil {
			return err
		}
	}
	for _, f := range files {
		if err := t.put(f.file, encodeABX(f.list)); err != nil {
			return err
		}
		if err := t.drop(f.file + ".reservecopy"); err != nil {
			return err
		}
	}
	if len(all) == 0 {
		return t.drop(switched)
	}
	return nil
}

func enable(has []token, to int32) []token {
	has = slices.DeleteFunc(has, func(x token) bool { return x.attr("enabled") })
	if to == 0 {
		return has
	}
	return append(has, token{event: eventAttr, kind: typeInt, name: "enabled", value: binary.BigEndian.AppendUint32(nil, uint32(to))})
}

// tidy removes what was compiled for the other processor. Nothing of it is needed for a start.
func (t *tree) tidy() error {
	errs := []error{t.RemoveAll("system/package_cache"), t.empty("dalvik-cache"), t.empty("misc/apexdata/com.android.art/dalvik-cache")}
	homes := []string{"data"}
	for _, d := range []string{"user", "user_de"} {
		users, err := t.names(d)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		for _, u := range users {
			homes = append(homes, path.Join(d, u))
		}
	}
	for _, h := range homes {
		if st, err := t.Lstat(h); err != nil || !st.IsDir() {
			continue
		}
		apps, err := t.names(h)
		errs = append(errs, err)
		for _, a := range apps {
			errs = append(errs, t.empty(path.Join(h, a, "code_cache")))
		}
	}
	return errors.Join(errs...)
}

// empty leaves a link and what is behind it alone.
func (t *tree) empty(dir string) error {
	st, err := t.Lstat(dir)
	if errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) || err == nil && !st.IsDir() {
		return nil
	}
	if err != nil {
		return err
	}
	names, err := t.names(dir)
	for _, n := range names {
		err = errors.Join(err, t.RemoveAll(path.Join(dir, n)))
	}
	return err
}

func (t *tree) read(name string) ([]byte, error) {
	f, err := t.Open(name)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	b, err := io.ReadAll(io.LimitReader(f, maxList+1))
	if err == nil && len(b) > maxList {
		err = ErrFormat
	}
	return b, err
}

func (t *tree) xml(name string) ([]token, error) {
	b, err := t.read(name)
	if err != nil {
		return nil, err
	}
	return decodeABX(b)
}

// put replaces a file whole or not at all, with the owner and the mode it had, or those of its neighbour.
func (t *tree) put(name string, b []byte) error {
	st, err := t.Lstat(name)
	if errors.Is(err, fs.ErrNotExist) {
		st, err = t.Lstat(packages)
	}
	if err != nil {
		return err
	}
	fresh := name + ".popcan-new"
	if err := t.write(fresh, strings.NewReader(string(b)), st, st.Mode().Perm()); err != nil {
		return err
	}
	return t.Rename(fresh, name)
}

func (t *tree) write(name string, from io.Reader, like fs.FileInfo, mode fs.FileMode) error {
	point()
	if err := t.drop(name); err != nil {
		return err
	}
	f, err := t.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, err = io.Copy(f, from)
	return errors.Join(err, f.Sync(), f.Close(), t.like(name, like, mode))
}

func (t *tree) like(name string, st fs.FileInfo, mode fs.FileMode) error {
	if own, ok := st.Sys().(*syscall.Stat_t); ok {
		if err := t.Lchown(name, int(own.Uid), int(own.Gid)); err != nil {
			return err
		}
	}
	return t.Chmod(name, mode)
}

func (t *tree) drop(names ...string) error {
	for _, n := range names {
		if err := t.Remove(n); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return nil
}

func (t *tree) sync() error {
	f, err := t.Open("system")
	if err != nil {
		return err
	}
	return errors.Join(syncAll(f), f.Close())
}
