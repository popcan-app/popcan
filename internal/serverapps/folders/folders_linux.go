package folders

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"io/fs"
	"os"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"
)

const (
	maxUsers  = 4 << 20
	maxDepth  = 200
	maxGrants = 512
	atOnce    = 1000
)

// tree is where a job works. root is the number of who makes the folders.
type tree struct {
	apps, shared, doors, images, proc string
	root                              uint32
	// top holds apps and the owner's own files, filled their values.
	top, filled string
}

// Run does all a job names and stops at the first fault.
func Run(j Job) Result {
	return tree{Apps, Shared, Doors, Images, "/proc", 0, Root, Filled}.run(j)
}

func (t tree) run(j Job) Result {
	var r Result
	err := t.do(j, &r)
	r.Error = word(err)
	return r
}

func (t tree) do(j Job, r *Result) error {
	if j.Device != "" {
		here, err := os.ReadFile(t.proc + "/self/mountinfo")
		if err != nil {
			return err
		}
		if err := lieOn(j.Device, mounts(here)); err != nil {
			return err
		}
	}
	for _, f := range j.Make {
		if err := t.make(f); err != nil {
			return err
		}
	}
	for _, s := range j.Share {
		if err := t.share(s); err != nil {
			return err
		}
	}
	if j.Door != "" {
		if p, err := parts(j.Door); err != nil || len(p) != 1 {
			return ErrJob
		}
		fd, _, err := walk(t.doors, j.Door, 0o750)
		if err != nil {
			return err
		}
		_ = unix.Close(fd)
	}
	if len(j.Mounted) > 0 {
		here, err := os.ReadFile(t.proc + "/self/mountinfo")
		if err != nil {
			return err
		}
		there, err := os.ReadFile(t.proc + "/1/mountinfo")
		if err != nil {
			return err
		}
		if err := same(j.Mounted, mounts(here), mounts(there)); err != nil {
			return err
		}
	}
	if j.Remove != "" {
		if p, err := parts(j.Remove); err != nil || len(p) != 1 {
			return ErrJob
		}
		for _, base := range []string{t.apps, t.doors} {
			root, err := os.OpenRoot(base)
			if err != nil {
				return err
			}
			err = root.RemoveAll(j.Remove)
			if err == nil && base == t.apps {
				err = besides(root, j.Remove, "")
			}
			_ = root.Close()
			if err != nil {
				return err
			}
		}
	}
	if err := t.copies(j, r); err != nil {
		return err
	}
	if j.Look != nil {
		if err := t.look(*j.Look, r); err != nil {
			return err
		}
	}
	for _, s := range j.Seed {
		done, err := t.seed(s)
		if err != nil {
			return err
		}
		if done {
			r.Seeded = append(r.Seeded, s.To)
		}
	}
	if j.Own {
		if err := t.own(&chunks{in: os.Stdin}); err != nil {
			return err
		}
	}
	if j.Data != nil {
		in := &chunks{in: os.Stdin}
		a, err := t.data(*j.Data, in)
		if err != nil && j.Data.Length > 0 {
			_, _ = io.Copy(io.Discard, in)
		}
		if errors.Is(err, fs.ErrNotExist) {
			err = ErrNone
		}
		if err != nil {
			return err
		}
		r.Data = &a
	}
	for _, name := range j.Unshare {
		if _, err := parts(name); err != nil || name == "." {
			return ErrJob
		}
		root, err := os.OpenRoot(t.shared)
		if err != nil {
			return err
		}
		err = root.RemoveAll(name)
		_ = root.Close()
		if err != nil {
			return err
		}
	}
	if j.Erase {
		for _, base := range []string{t.apps, t.shared, t.doors} {
			if err := empty(base); err != nil {
				return err
			}
		}
	}
	if j.Measure {
		t.forget()
		var err error
		if r.Apps, err = sizes(t.apps); err != nil {
			return err
		}
		if r.Shared, err = sizes(t.shared); err != nil {
			return err
		}
	}
	return nil
}

// besides removes what copies left beside the folder of an app.
func besides(root *os.Root, app, spare string) error {
	d, err := root.Open(".")
	if err != nil {
		return err
	}
	names, err := d.Readdirnames(-1)
	_ = d.Close()
	for _, n := range names {
		if strings.HasPrefix(n, app+".") && n != spare {
			err = errors.Join(err, root.RemoveAll(n))
		}
	}
	return err
}

func empty(base string) error {
	root, err := os.OpenRoot(base)
	if err != nil {
		return err
	}
	defer root.Close()
	d, err := root.Open(".")
	if err != nil {
		return err
	}
	names, err := d.Readdirnames(-1)
	_ = d.Close()
	for _, n := range names {
		err = errors.Join(err, root.RemoveAll(n))
	}
	return err
}

func fault(err error) error {
	if errors.Is(err, unix.ELOOP) || errors.Is(err, unix.ENOTDIR) || errors.Is(err, unix.EXDEV) {
		return ErrLink
	}
	return err
}

func below(fd int, name string, flags int) (int, error) {
	got, err := unix.Openat2(fd, name, &unix.OpenHow{
		Flags: uint64(flags | unix.O_CLOEXEC | unix.O_NOFOLLOW), Resolve: unix.RESOLVE_BENEATH | unix.RESOLVE_NO_SYMLINKS | unix.RESOLVE_NO_MAGICLINKS,
	})
	return got, fault(err)
}

// walk opens a folder and makes what is missing of it when mode is set. made says that the last one is new.
func walk(base, path string, mode uint32) (fd int, made bool, err error) {
	names, err := parts(path)
	if err != nil {
		return -1, false, err
	}
	if fd, err = unix.Open(base, unix.O_PATH|unix.O_DIRECTORY|unix.O_CLOEXEC, 0); err != nil {
		return -1, false, err
	}
	for _, n := range names {
		made = false
		if mode != 0 {
			err := unix.Mkdirat(fd, n, mode)
			if err != nil && !errors.Is(err, unix.EEXIST) {
				_ = unix.Close(fd)
				return -1, false, err
			}
			made = err == nil
		}
		next, err := below(fd, n, unix.O_PATH|unix.O_DIRECTORY)
		_ = unix.Close(fd)
		if err != nil {
			return -1, false, err
		}
		fd = next
	}
	return fd, made, nil
}

func (t tree) numbers(u User) (uid, gid int, err error) {
	var files [2][]byte
	for i, name := range []string{"etc/passwd", "etc/group"} {
		if files[i], err = t.fromImage(u.Image, name); err != nil {
			return 0, 0, err
		}
	}
	return who(u.Name, files[0], files[1])
}

// inRoot opens a name whose links lead no further than root. The kernel answers EAGAIN to a ".." on the way while anything
// is renamed or mounted anywhere on the machine.
func inRoot(root int, name string, flags uint64) (int, error) {
	how := unix.OpenHow{Flags: flags | unix.O_CLOEXEC, Resolve: unix.RESOLVE_IN_ROOT | unix.RESOLVE_NO_MAGICLINKS}
	for {
		fd, err := unix.Openat2(root, name, &how)
		if !errors.Is(err, unix.EAGAIN) && !errors.Is(err, unix.EINTR) {
			return fd, err
		}
	}
}

func (t tree) fromImage(image int, name string) ([]byte, error) {
	root, err := unix.Open(t.images+"/"+strconv.Itoa(image), unix.O_PATH|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if errors.Is(err, unix.ENOENT) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer func() { _ = unix.Close(root) }()
	fd, err := inRoot(root, name, unix.O_RDONLY|unix.O_NONBLOCK)
	if err != nil {
		return nil, nil
	}
	f := os.NewFile(uintptr(fd), name)
	defer f.Close()
	if fi, err := f.Stat(); err != nil || !fi.Mode().IsRegular() {
		return nil, nil
	}
	b, err := io.ReadAll(io.LimitReader(f, maxUsers))
	if err != nil {
		return nil, nil
	}
	return b, nil
}

// make gives a folder its owner when it is new. One with content keeps what it has.
func (t tree) make(f Folder) error {
	if f.Shared {
		fd, err := t.makeShared(f.Path)
		if err == nil {
			_ = unix.Close(fd)
		}
		return err
	}
	fd, made, err := walk(t.apps, f.Path, 0o755)
	if err != nil {
		return err
	}
	defer func() { _ = unix.Close(fd) }()
	uid, gid, err := t.numbers(f.Owner)
	if err != nil {
		return err
	}
	if !made {
		var st unix.Stat_t
		if err := unix.Fstat(fd, &st); err != nil {
			return err
		}
		// A run that was cut off between making and giving leaves an empty folder of root.
		if st.Uid != 0 || uid == 0 {
			return nil
		}
		if names, err := list(fd, 1); err != nil || len(names) > 0 {
			return err
		}
	}
	return unix.Fchownat(fd, "", uid, gid, unix.AT_EMPTY_PATH)
}

// makeShared makes a shared folder and those above it. Each is as open as the one it lies in.
func (t tree) makeShared(path string) (int, error) {
	names, err := parts(path)
	if err != nil {
		return -1, err
	}
	at, _, err := walk(t.shared, ".", 0)
	if err != nil {
		return -1, err
	}
	for _, n := range names {
		err := unix.Mkdirat(at, n, 0o755)
		made := err == nil
		next := -1
		if made || errors.Is(err, unix.EEXIST) {
			next, err = below(at, n, unix.O_PATH|unix.O_DIRECTORY)
		}
		if err == nil {
			if err = t.follow(at, next, made); err != nil {
				_ = unix.Close(next)
			}
		}
		_ = unix.Close(at)
		if err != nil {
			return -1, err
		}
		at = next
	}
	return at, nil
}

// follow gives a folder the owner of the one it lies in and lets in whoever may use that one. One that was there before
// gets this only once and only while it is as Popcan makes them: what the owner of the server changed stays.
func (t tree) follow(above, fd int, made bool) error {
	var up, st unix.Stat_t
	if err := errors.Join(unix.Fstat(above, &up), unix.Fstat(fd, &st)); err != nil {
		return err
	}
	rules, err := getACL(t.handle(above), aclDefault, 0)
	if err != nil || !slices.ContainsFunc(rules, func(e entry) bool { return e.Tag == aclMask }) {
		return err
	}
	at := t.handle(fd)
	if !made {
		if _, err := unix.Getxattr(at, openedMark, nil); err == nil {
			return nil
		}
		a, err := getACL(at, aclAccess, st.Mode)
		if err != nil || st.Uid != t.root || !asMade(a, st.Mode) {
			return err
		}
	}
	for _, name := range []string{aclDefault, aclAccess} {
		a, err := getACL(at, name, st.Mode)
		if err != nil {
			return err
		}
		for _, e := range rules {
			if e.Tag == aclUser {
				a = a.with(e.ID, e.Perm|a.perm(e.ID))
			}
		}
		if err := unix.Setxattr(at, name, a.with(0, rules.others()).bytes(), 0); err != nil {
			return err
		}
	}
	if up.Uid != st.Uid || up.Gid != st.Gid {
		if err := unix.Fchownat(fd, "", int(up.Uid), int(up.Gid), unix.AT_EMPTY_PATH); err != nil {
			return err
		}
	}
	t.opened(fd)
	return nil
}

// openedMark says that a shared folder is open to whoever may write beside it, so later rights are somebody's own choice.
const openedMark = "user.popcan.opened"

func (t tree) handle(fd int) string { return t.proc + "/self/fd/" + strconv.Itoa(fd) }

// opened leaves the mark. It is lost where the file system has no such marks, which costs no more than another look.
func (t tree) opened(fd int) { _ = unix.Setxattr(t.handle(fd), openedMark, []byte("1"), 0) }

// asMade says that the rights are those of a new folder, or what reading apps made of them.
func asMade(a acl, mode uint32) bool {
	most := uint32(0)
	for _, e := range a {
		if e.Tag == aclUser || e.Tag == aclGroupObj || e.Tag == aclGroup {
			most |= uint32(e.Perm)
		}
	}
	group := mode >> 3 & 7
	return mode&0o7707 == 0o705 && (group == 5 || group == most)
}

func list(fd, most int) ([]string, error) {
	d, err := unix.Openat(fd, ".", unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	f := os.NewFile(uintptr(d), ".")
	defer f.Close()
	names, err := f.Readdirnames(most)
	if errors.Is(err, io.EOF) {
		err = nil
	}
	return names, err
}

// each visits a folder and all below it, by descriptor, and enters no other file system.
func each(fd int, visit func(fd int, st *unix.Stat_t) error) error {
	var top unix.Stat_t
	if err := unix.Fstat(fd, &top); err != nil {
		return err
	}
	return descend(fd, &top, top.Dev, 0, visit)
}

func descend(fd int, st *unix.Stat_t, dev uint64, depth int, visit func(int, *unix.Stat_t) error) error {
	if err := visit(fd, st); err != nil {
		return err
	}
	if st.Mode&unix.S_IFMT != unix.S_IFDIR || depth >= maxDepth {
		return nil
	}
	d, err := unix.Openat(fd, ".", unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if errors.Is(err, unix.ENOENT) {
		return nil
	}
	if err != nil {
		return err
	}
	f := os.NewFile(uintptr(d), ".")
	defer f.Close()
	for {
		names, err := f.Readdirnames(atOnce)
		if errors.Is(err, io.EOF) || errors.Is(err, unix.ENOENT) {
			return nil
		}
		if err != nil {
			return err
		}
		for _, n := range names {
			sub, err := below(fd, n, unix.O_PATH)
			if errors.Is(err, unix.ENOENT) || errors.Is(err, ErrLink) {
				continue
			}
			if err != nil {
				return err
			}
			var s unix.Stat_t
			if err = unix.Fstat(sub, &s); err == nil && s.Dev == dev {
				err = descend(sub, &s, dev, depth+1, visit)
			}
			_ = unix.Close(sub)
			if err != nil {
				return err
			}
		}
	}
}

func sizes(base string) (map[string]int64, error) {
	fd, _, err := walk(base, ".", 0)
	if err != nil {
		return nil, err
	}
	defer func() { _ = unix.Close(fd) }()
	names, err := list(fd, -1)
	if err != nil {
		return nil, err
	}
	out := map[string]int64{}
	for _, n := range names {
		sub, err := below(fd, n, unix.O_PATH|unix.O_DIRECTORY)
		if err != nil {
			continue
		}
		var sum int64
		// What one app does to its folder meanwhile is no reason not to know the others.
		_ = each(sub, func(_ int, st *unix.Stat_t) error {
			sum += st.Blocks * 512
			return nil
		})
		_ = unix.Close(sub)
		out[n] = sum
	}
	return out, nil
}

const (
	aclAccess  = "system.posix_acl_access"
	aclDefault = "system.posix_acl_default"

	aclUserObj, aclUser, aclGroupObj, aclGroup, aclMask, aclOther = 0x01, 0x02, 0x04, 0x08, 0x10, 0x20

	noID = 0xffffffff
)

type entry struct {
	Tag, Perm uint16
	ID        uint32
}

type acl []entry

func (a acl) bytes() []byte {
	var b bytes.Buffer
	_ = binary.Write(&b, binary.LittleEndian, uint32(2))
	_ = binary.Write(&b, binary.LittleEndian, []entry(a))
	return b.Bytes()
}

func readACL(b []byte) acl {
	if len(b) < 4 || (len(b)-4)%8 != 0 || binary.LittleEndian.Uint32(b) != 2 {
		return nil
	}
	a := make(acl, (len(b)-4)/8)
	_ = binary.Read(bytes.NewReader(b[4:]), binary.LittleEndian, a)
	return a
}

func fromMode(mode uint32) acl {
	return acl{{aclUserObj, uint16(mode >> 6 & 7), noID}, {aclGroupObj, uint16(mode >> 3 & 7), noID}, {aclOther, uint16(mode & 7), noID}}
}

func (a acl) lets(uid uint32, perm uint16) bool {
	return slices.ContainsFunc(a, func(e entry) bool { return e.Tag == aclUser && e.ID == uid && e.Perm&perm == perm })
}

func (a acl) perm(uid uint32) uint16 {
	for _, e := range a {
		if e.Tag == aclUser && e.ID == uid {
			return e.Perm
		}
	}
	return 0
}

func (a acl) others() uint16 {
	for _, e := range a {
		if e.Tag == aclOther {
			return e.Perm
		}
	}
	return 0
}

func (a acl) letsAll(perm uint16) bool {
	return slices.ContainsFunc(a, func(e entry) bool { return e.Tag == aclOther && e.Perm&perm == perm })
}

// with lets one more user in, and everybody else as far: many images begin as root and go on as a user nobody can know
// before. The apps' folders are closed to the machine, and an app has only those that are mounted, read-only where it may
// only look. The mask is what named users and the group can have at most.
func (a acl) with(uid uint32, perm uint16) acl {
	out, mask := acl{}, perm
	if uid != 0 {
		out = append(out, entry{aclUser, perm, uid})
	}
	for _, e := range a {
		switch {
		case e.Tag == aclOther:
			e.Perm |= perm
		case e.Tag == aclMask || e.Tag == aclUser && e.ID == uid:
			continue
		case e.Tag == aclUser || e.Tag == aclGroupObj || e.Tag == aclGroup:
			mask |= e.Perm
		}
		out = append(out, e)
	}
	out = append(out, entry{aclMask, mask, noID})
	slices.SortStableFunc(out, func(x, y entry) int {
		if x.Tag != y.Tag {
			return int(x.Tag) - int(y.Tag)
		}
		return int(int64(x.ID) - int64(y.ID))
	})
	return out
}

func getACL(at, name string, mode uint32) (acl, error) {
	b := make([]byte, 4+8*maxGrants)
	n, err := unix.Getxattr(at, name, b)
	if errors.Is(err, unix.ENODATA) {
		return fromMode(mode), nil
	}
	if err != nil {
		return nil, err
	}
	a := readACL(b[:n])
	if a == nil {
		return nil, ErrJob
	}
	return a, nil
}

// share names the user in the rules of the folder, so that what one app writes another can read. The numbers are those
// inside: the kernel turns them into the machine's.
func (t tree) share(s Share) error {
	uid, _, err := t.numbers(s.User)
	if err != nil {
		return err
	}
	fd, _, err := walk(t.shared, s.Path, 0)
	if err != nil {
		return err
	}
	defer func() { _ = unix.Close(fd) }()
	perm := uint16(5)
	if s.Write {
		perm = 7
	}
	var st unix.Stat_t
	if err := unix.Fstat(fd, &st); err != nil {
		return err
	}
	if a, err := getACL(t.handle(fd), aclDefault, st.Mode); err != nil || (uid == 0 || a.lets(uint32(uid), perm)) && a.letsAll(perm) {
		return err
	}
	set := func(fd int, st *unix.Stat_t) error {
		at := t.handle(fd)
		names, perm := []string{aclAccess}, perm
		switch st.Mode & unix.S_IFMT {
		case unix.S_IFDIR:
			names = []string{aclAccess, aclDefault}
		case unix.S_IFREG:
			if st.Mode&0o111 == 0 {
				perm &^= 1
			}
		default:
			return nil
		}
		for _, name := range names {
			a, err := getACL(at, name, st.Mode)
			if err != nil {
				return err
			}
			if err := unix.Setxattr(at, name, a.with(uint32(uid), perm).bytes(), 0); err != nil {
				return err
			}
		}
		if s.Write && len(names) > 1 {
			t.opened(fd)
		}
		return nil
	}
	// The folder itself comes last: a run that was cut off before it begins anew.
	if err := each(fd, func(f int, st *unix.Stat_t) error {
		if f == fd {
			return nil
		}
		return set(f, st)
	}); err != nil {
		return err
	}
	return set(fd, &st)
}
