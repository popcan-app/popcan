package serverapps

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/popcan-app/popcan/internal/packs/packfile"
	"github.com/popcan-app/popcan/internal/serverapps/compose"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/textcap"
	"github.com/popcan-app/popcan/internal/traffic/sketch"
	"github.com/popcan-app/popcan/internal/workspace"
)

const (
	uploadLives = 24 * time.Hour
	// maxUploads is what all files on their way take of the memory. The oldest go first.
	maxUploads = 64 << 20
	ownFolder  = "files/"
)

type upload struct {
	app, by string
	data    []byte
	at      time.Time
}

type portion struct {
	at time.Time
	n  int64
}

func (m *Manager) OwnFiles(ctx context.Context, app, version string) (ServerAppOwnFiles, error) {
	if version == "" {
		trees, err := m.o.Files.Newest(ctx)
		if err != nil {
			return ServerAppOwnFiles{}, err
		}
		if version = trees[app]; version == "" {
			return ServerAppOwnFiles{}, ErrNotFound
		}
	}
	f, err := m.o.Files.Get(ctx, app, version)
	if err != nil {
		return ServerAppOwnFiles{}, err
	}
	p, _ := m.parse(ctx, app, f)
	fill := map[string]bool{}
	for _, x := range p.Files {
		fill[x.Path] = len(x.Fill) > 0
	}
	out := ServerAppOwnFiles{Version: version, Files: []ServerAppOwnFile{}, Most: spec.MaxFilesBytes, MostOne: spec.MaxFile, MostFiles: spec.MaxFiles}
	for _, name := range slices.Sorted(maps.Keys(f.Own)) {
		x := f.Own[name]
		filled, used := fill[name]
		out.Files = append(out.Files, ServerAppOwnFile{Path: name, Size: x.Size, Text: !x.Binary, Run: x.Run, Used: used, Fill: filled})
		out.Size += x.Size
	}
	return out, nil
}

func (m *Manager) OwnFile(ctx context.Context, app, version, path string) ([]byte, error) {
	return m.o.Files.Data(ctx, app, version, path)
}

// Upload keeps a file in memory. One that is gone after a restart is sent again.
func (m *Manager) Upload(_ context.Context, app string, data []byte, by By) (ServerAppUpload, error) {
	if !compose.ValidName(app) {
		return ServerAppUpload{}, ErrInvalid
	}
	if len(data) > spec.MaxFile {
		return ServerAppUpload{}, ErrFilesFull
	}
	m.drafting.Lock()
	defer m.drafting.Unlock()
	if !by.Owner {
		if err := m.portion(&m.sent, int64(len(data))); err != nil {
			return ServerAppUpload{}, err
		}
	}
	now := m.o.Now()
	maps.DeleteFunc(m.uploads, func(_ string, u *upload) bool { return now.Sub(u.at) >= uploadLives })
	all := len(data)
	for _, u := range m.uploads {
		all += len(u.data)
	}
	for all > maxUploads {
		oldest := ""
		for id, u := range m.uploads {
			if oldest == "" || u.at.Before(m.uploads[oldest].at) {
				oldest = id
			}
		}
		all -= len(m.uploads[oldest].data)
		delete(m.uploads, oldest)
	}
	if m.uploads == nil {
		m.uploads = map[string]*upload{}
	}
	id := rand.Text()
	m.uploads[id] = &upload{app, by.Key, bytes.Clone(data), now}
	return ServerAppUpload{ID: id, Size: int64(len(data)), Text: isText(data)}, nil
}

func (m *Manager) CheckEdit(ctx context.Context, app string, in ServerAppEdit, by By) (ServerAppCheck, error) {
	f, _, err := m.edited(ctx, app, in, by)
	if err != nil {
		return ServerAppCheck{}, err
	}
	return m.Check(ctx, app, f, by)
}

func (m *Manager) Edit(ctx context.Context, app string, in ServerAppEdit, by By) (ServerAppCheck, error) {
	f, base, err := m.edited(ctx, app, in, by)
	if err != nil {
		return ServerAppCheck{}, err
	}
	out, err := m.putDraft(ctx, app, f, by, base)
	if err == nil && !unseen(out.Lines) && (by.Owner || !spec.Blocked(out.Lines)) {
		m.drafting.Lock()
		defer m.drafting.Unlock()
		for _, c := range in.Changes {
			delete(m.uploads, c.Upload)
		}
	}
	return out, err
}

// edited are the files of an app after a change, and the version it has to be the next one of.
func (m *Manager) edited(ctx context.Context, app string, in ServerAppEdit, by By) (ServerAppFiles, string, error) {
	if !compose.ValidName(app) || len(in.Changes) > MaxFileChanges || in.Files == nil && len(in.Changes) == 0 {
		return ServerAppFiles{}, "", ErrInvalid
	}
	trees, err := m.o.Files.Newest(ctx)
	if err != nil {
		return ServerAppFiles{}, "", err
	}
	if in.Base != trees[app] {
		return ServerAppFiles{}, "", ErrChanged
	}
	var f ServerAppFiles
	base := noVersion
	if in.Base != "" {
		base = in.Base
		if f, err = m.o.Files.Get(ctx, app, base); err != nil {
			return f, "", err
		}
	} else if in.Files == nil {
		return f, "", ErrInvalid
	}
	if in.Files != nil {
		// A compose file of a pack brings what lies beside it there.
		f = *in.Files
		f.Own = nil
		if f, err = m.withOwn(ctx, app, f); err != nil {
			return f, "", err
		}
	}
	own := maps.Clone(f.Own)
	if own == nil {
		own = map[string]OwnFile{}
	}
	for _, c := range in.Changes {
		if err := m.change(app, own, c, by); err != nil {
			return f, "", err
		}
	}
	f.Own = own
	return f, base, ownFits(own)
}

// ownFits says whether these are few and small enough for one app.
func ownFits(own map[string]OwnFile) error {
	var size int64
	for _, x := range own {
		if size += x.Size; x.Size > spec.MaxFile {
			return ErrFilesFull
		}
	}
	if len(own) > spec.MaxFiles || size > spec.MaxFilesBytes {
		return ErrFilesFull
	}
	return nil
}

func (m *Manager) change(app string, own map[string]OwnFile, c ServerAppFileChange, by By) error {
	switch c.Do {
	case FilePut:
		data, err := m.sentIn(app, c, by)
		if err != nil {
			return err
		}
		old, there := own[c.Path]
		run := bytes.HasPrefix(data, []byte("#!"))
		if there {
			run = old.Run
		}
		if c.Run != nil {
			run = *c.Run
		}
		delete(own, c.Path)
		return place(own, c.Path, newOwn(data, run))
	case FileMark:
		x, ok := own[c.Path]
		if !ok {
			return ErrNotFound
		}
		if c.Run == nil {
			return ErrInvalid
		}
		x.Run = *c.Run
		own[c.Path] = x
		return nil
	case FileRename:
		moved := take(own, c.Path)
		if len(moved) == 0 {
			return ErrNotFound
		}
		for _, name := range slices.Sorted(maps.Keys(moved)) {
			if err := place(own, c.To+strings.TrimPrefix(name, c.Path), moved[name]); err != nil {
				return err
			}
		}
		return nil
	case FileRemove:
		if len(take(own, c.Path)) == 0 {
			return ErrNotFound
		}
		return nil
	}
	return ErrInvalid
}

func (m *Manager) sentIn(app string, c ServerAppFileChange, by By) ([]byte, error) {
	if (c.Text == nil) == (c.Upload == "") {
		return nil, ErrInvalid
	}
	if c.Text != nil {
		return []byte(*c.Text), nil
	}
	m.drafting.Lock()
	defer m.drafting.Unlock()
	u := m.uploads[c.Upload]
	if u == nil || u.app != app || u.by != by.Key || m.o.Now().Sub(u.at) >= uploadLives {
		return nil, ErrNotFound
	}
	return u.data, nil
}

func newOwn(data []byte, run bool) OwnFile {
	x := OwnFile{Own: packfile.OwnFile(data), Data: data}
	if x.Run = run; data == nil {
		x.Data = []byte{}
	}
	return x
}

func isText(b []byte) bool { return utf8.Valid(b) && bytes.IndexByte(b, 0) < 0 }

// take removes a file, or a folder with all that is in it.
func take(own map[string]OwnFile, path string) map[string]OwnFile {
	out := map[string]OwnFile{}
	for name, x := range own {
		if name == path || strings.HasPrefix(name, path+"/") {
			out[name] = x
		}
	}
	for name := range out {
		delete(own, name)
	}
	return out
}

func place(own map[string]OwnFile, name string, x OwnFile) error {
	if err := workspace.CheckServerOwn(name); err != nil {
		return fmt.Errorf("%w: %w", ErrName, err)
	}
	names := make(workspace.Tree, len(own))
	for n := range own {
		names[n] = workspace.Blob{}
	}
	_, there := own[name]
	if _, clash := workspace.Clash(names, name); clash || there {
		return ErrFileThere
	}
	own[name] = x
	return nil
}

// examine is check with the characters nobody sees in own files: only said to the owner, refused in what others bring.
func (m *Manager) examine(ctx context.Context, r record, f ServerAppFiles, by By) (ServerAppCheck, *spec.Plan, error) {
	var was map[string]OwnFile
	if !by.Owner && len(f.Own) > 0 && r.ID != "" {
		now, err := m.withOwn(ctx, r.ID, ServerAppFiles{})
		if err != nil {
			return ServerAppCheck{}, nil, err
		}
		was = now.Own
	}
	var lines []spec.Line
	for _, name := range slices.Sorted(maps.Keys(f.Own)) {
		x := f.Own[name]
		if l := secretLine(name, x); l != nil {
			lines = append(lines, *l)
		}
		if !by.Owner && was[name].Sum == x.Sum {
			continue
		}
		if l := hiddenLine(name, x); l != nil {
			if l.Answer = spec.Said; !by.Owner {
				l.Answer = spec.Refused
			}
			lines = append(lines, *l)
		}
	}
	out, p, err := m.check(ctx, r, f)
	if err != nil {
		return out, nil, err
	}
	lines = slices.DeleteFunc(lines, func(l spec.Line) bool {
		return l.Code == spec.LooksSecret && slices.ContainsFunc(out.Lines, func(o spec.Line) bool { return o.Code == l.Code && o.File == l.File })
	})
	if out.Lines = append(out.Lines, lines...); unseen(lines) {
		out.Plan, p = nil, nil
	}
	return out, p, nil
}

func unseen(lines []spec.Line) bool {
	return slices.ContainsFunc(lines, func(l spec.Line) bool { return l.Code == spec.HiddenCharacter && l.Answer == spec.Refused })
}

// secretLine warns of a password in a file: every version of it stays in git and goes where the git goes.
func secretLine(name string, x OwnFile) *spec.Line {
	found := sketch.FindSecrets(x.Text, "")
	if len(found) == 0 {
		return nil
	}
	return &spec.Line{Answer: spec.Said, Code: spec.LooksSecret, File: ownFolder + name, Line: found[0].Line, Column: 1, Detail: ownFolder + name}
}

func hiddenLine(name string, x OwnFile) *spec.Line {
	text := x.Text
	if x.Data != nil {
		text = string(x.Data)
	}
	if x.Binary {
		return nil
	}
	line, column := 1, 1
	var prev rune
	for i, c := range text {
		if c == '\n' {
			line, column, prev = line+1, 1, c
			continue
		}
		if c >= utf8.RuneSelf && (c != 0xfeff || i > 0) {
			next, _ := utf8.DecodeRuneInString(text[i+utf8.RuneLen(c):])
			if textcap.Hidden(prev, c, next) {
				return &spec.Line{Code: spec.HiddenCharacter, File: ownFolder + name, Line: line, Column: column, Detail: fmt.Sprintf("U+%04X", c)}
			}
		}
		prev = c
		column++
	}
	return nil
}

// brings counts the bytes that no file of the newest version has.
func (m *Manager) brings(ctx context.Context, app string, own map[string]OwnFile) error {
	if len(own) == 0 {
		return nil
	}
	now, err := m.o.Files.Get(ctx, app, "")
	if err != nil && !errors.Is(err, ErrNotFound) {
		return err
	}
	known := map[string]bool{}
	for _, x := range now.Own {
		known[x.Sum] = true
	}
	var n int64
	for _, x := range own {
		if !known[x.Sum] {
			known[x.Sum] = true
			n += x.Size
		}
	}
	m.drafting.Lock()
	defer m.drafting.Unlock()
	return m.portion(&m.brought, n)
}

func (m *Manager) portion(of *[]portion, n int64) error {
	now := m.o.Now()
	*of = slices.DeleteFunc(*of, func(p portion) bool { return now.Sub(p.at) >= time.Hour })
	sum := n
	for _, p := range *of {
		sum += p.n
	}
	if sum > MaxAgentBytesAnHour {
		return ErrOften
	}
	if n > 0 {
		*of = append(*of, portion{now, n})
	}
	return nil
}
