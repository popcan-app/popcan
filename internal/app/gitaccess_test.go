package app

import (
	"bufio"
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	"github.com/go-git/go-git/v5/plumbing/format/packfile"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/storage/memory"
	"golang.org/x/crypto/ssh"

	"github.com/popcan-app/popcan/internal/gitssh"
	"github.com/popcan-app/popcan/internal/gitssh/gitpack"
)

// pushNote pushes a note with text as a git client does and answers what it is told. The push must be refused.
func (e *signInEnv) pushNote(text string) []string {
	e.t.Helper()
	ctx, clone := e.t.Context(), e.a.Agents.Skills.Clone()
	head, err := clone.Head(ctx)
	if err != nil {
		e.t.Fatal(err)
	}
	st := memory.NewStorage()
	decode := func(h plumbing.Hash, into interface {
		Decode(o plumbing.EncodedObject) error
	},
	) {
		o, err := clone.Object(h)
		if err != nil {
			e.t.Fatal(err)
		}
		m := &plumbing.MemoryObject{}
		m.SetType(o.Type)
		_, _ = m.Write(o.Data)
		if err := into.Decode(m); err != nil {
			e.t.Fatal(err)
		}
	}
	store := func(t plumbing.ObjectType, write func(o plumbing.EncodedObject) error) plumbing.Hash {
		o := st.NewEncodedObject()
		o.SetType(t)
		if err := write(o); err != nil {
			e.t.Fatal(err)
		}
		h, _ := st.SetEncodedObject(o)
		return h
	}
	var c object.Commit
	var tree object.Tree
	decode(head, &c)
	decode(c.TreeHash, &tree)
	blob := store(plumbing.BlobObject, func(o plumbing.EncodedObject) error {
		w, err := o.Writer()
		if err != nil {
			return err
		}
		_, err = io.WriteString(w, text)
		return err
	})
	tree.Entries = append(tree.Entries, object.TreeEntry{Name: "AGENTS.local.md", Mode: filemode.Regular, Hash: blob})
	slices.SortFunc(tree.Entries, func(a, b object.TreeEntry) int { return strings.Compare(a.Name, b.Name) })
	root := store(plumbing.TreeObject, tree.Encode)
	by := object.Signature{Name: "Ada", Email: "ada@example.com", When: time.Now()}
	next := store(plumbing.CommitObject, (&object.Commit{Author: by, Committer: by, Message: "Note", TreeHash: root, ParentHashes: []plumbing.Hash{head}}).Encode)
	var b bytes.Buffer
	if _, err := packfile.NewEncoder(&b, st, false).Encode([]plumbing.Hash{blob, root, next}, 0); err != nil {
		e.t.Fatal(err)
	}
	pack, err := gitpack.Read(bufio.NewReader(&b), clone.Object, gitpack.Limits{})
	if err != nil {
		e.t.Fatal(err)
	}
	var said []string
	err = clone.Take(ctx, "Git (laptop)", head, next, pack, func(line string) { said = append(said, line) })
	refusal, ok := errors.AsType[gitssh.Refusal](err)
	if !ok {
		e.t.Fatalf("the push was not refused: %v", err)
	}
	status, lines := refusal.Refusal()
	if !strings.Contains(strings.Join(lines, "\n"), "a value from the Stash") {
		e.t.Errorf("refused for another reason: %s %v", status, lines)
	}
	return append(append(said, status), lines...)
}

func (e *signInEnv) send(token, method, path, body string) (int, string) {
	e.t.Helper()
	req, _ := http.NewRequestWithContext(e.t.Context(), method, e.srv.URL+path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	res, err := (&http.Client{Transport: wiretap{token, e.wire}}).Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(b)
}

func TestGitAccess(t *testing.T) {
	t.Parallel()
	e := newSignInEnv(t)
	ctx := t.Context()
	_, token, err := e.a.Auth.CreateAPIToken(ctx, "Dev", []string{"*"})
	if err != nil {
		t.Fatal(err)
	}
	state := func() gitssh.GitState {
		var st gitssh.GitState
		if err := json.Unmarshal([]byte(e.get(e.owner, "/api/v1/git-access")), &st); err != nil {
			t.Fatal(err)
		}
		return st
	}
	if st := state(); st.Enabled || st.Listening || st.Fingerprint != "" || len(st.Keys) != 0 {
		t.Fatalf("git over ssh is on from the start: %+v", st)
	}
	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	signer, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	key, _ := json.Marshal(map[string]string{"name": "Laptop", "key": string(ssh.MarshalAuthorizedKey(signer.PublicKey()))})
	for _, c := range [][2]string{{http.MethodGet, "/api/v1/git-access"}, {http.MethodPost, "/api/v1/git-access/keys"}, {http.MethodDelete, "/api/v1/git-access/keys/x"}} {
		if code, _ := e.send(token, c[0], c[1], string(key)); code != http.StatusForbidden {
			t.Errorf("%s %s with a token: %d", c[0], c[1], code)
		}
	}
	for _, name := range []string{gitssh.KeyEnabled, gitssh.KeyPort} {
		if code, _ := e.send(token, http.MethodPut, "/api/v1/settings/"+name, `{"value":"true"}`); code != http.StatusForbidden {
			t.Errorf("a token changed %s: %d", name, code)
		}
	}
	code, body := e.send(e.owner, http.MethodPost, "/api/v1/git-access/keys", string(key))
	var added gitssh.GitKey
	if code != http.StatusOK || json.Unmarshal([]byte(body), &added) != nil || added.Name != "Laptop" {
		t.Fatal(code, body)
	}
	if code, _ := e.send(e.owner, http.MethodPost, "/api/v1/git-access/keys", string(key)); code != http.StatusConflict {
		t.Error("the same key twice:", code)
	}
	if code, body := e.send(e.owner, http.MethodPost, "/api/v1/git-access/keys", `{"key":"-----BEGIN OPENSSH PRIVATE KEY-----"}`); code != http.StatusUnprocessableEntity || !strings.Contains(body, "private key") {
		t.Error(code, body)
	}

	ln, err := (&net.ListenConfig{}).Listen(ctx, "tcp", ":0")
	if err != nil {
		t.Fatal(err)
	}
	_, port, _ := net.SplitHostPort(ln.Addr().String())
	_ = ln.Close()
	for name, v := range map[string]string{gitssh.KeyPort: port, gitssh.KeyEnabled: "true"} {
		if code, body := e.send(e.owner, http.MethodPut, "/api/v1/settings/"+name, `{"value":"`+v+`"}`); code >= 300 {
			t.Fatal(name, code, body)
		}
	}
	for end := time.Now().Add(30 * time.Second); e.a.GitAccess.Addr() == nil || !strings.HasSuffix(e.a.GitAccess.Addr().String(), ":"+port); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("the port did not open: %+v", state())
		}
	}
	st := state()
	c, err := ssh.Dial("tcp", "127.0.0.1:"+port, &ssh.ClientConfig{User: st.User, Auth: []ssh.AuthMethod{ssh.PublicKeys(signer)}, HostKeyCallback: func(_ string, _ net.Addr, k ssh.PublicKey) error {
		if ssh.FingerprintSHA256(k) != st.Fingerprint {
			return errors.New("another host key than the panel shows")
		}
		return nil
	}})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	s, err := c.NewSession()
	if err != nil {
		t.Fatal(err)
	}
	s.Stdin = strings.NewReader("0000")
	if out, err := s.Output("git-upload-pack '" + st.Path + "'"); err != nil || !strings.Contains(string(out), "refs/heads/main") {
		t.Errorf("%q %v", out, err)
	}
	if secrets := e.get(e.owner, "/api/v1/stash"); strings.Contains(secrets, "Git over SSH, host key") {
		t.Error("a key of Popcan itself is in the owner's list")
	}
	if code, _ := e.send(e.owner, http.MethodDelete, "/api/v1/git-access/keys/"+added.ID, ""); code >= 300 {
		t.Error(code)
	}
	waited := make(chan struct{})
	go func() {
		_ = c.Wait()
		close(waited)
	}()
	select {
	case <-waited:
	case <-time.After(30 * time.Second):
		t.Error("a removed key stays connected")
	}
	if err := e.a.Settings.Set(context.WithoutCancel(ctx), gitssh.KeyEnabled, "false"); err != nil {
		t.Fatal(err)
	}
	for end := time.Now().Add(30 * time.Second); e.a.GitAccess.Addr() != nil; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the port stays open")
		}
	}
}
