package app

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"golang.org/x/crypto/ssh"

	"github.com/popcan-app/popcan/internal/packs"
	"github.com/popcan-app/popcan/internal/packs/packfile"
	"github.com/popcan-app/popcan/internal/packs/sources"
)

// overSSH serves the repositories below root to one key.
func overSSH(t *testing.T, root string, let func() string) (address string) {
	t.Helper()
	_, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	host, err := ssh.NewSignerFromKey(private)
	if err != nil {
		t.Fatal(err)
	}
	cfg := &ssh.ServerConfig{PublicKeyCallback: func(_ ssh.ConnMetadata, k ssh.PublicKey) (*ssh.Permissions, error) {
		if want, _, _, _, err := ssh.ParseAuthorizedKey([]byte(let())); err != nil || string(want.Marshal()) != string(k.Marshal()) {
			return nil, errors.New("another key")
		}
		return &ssh.Permissions{}, nil
	}}
	cfg.AddHostKey(host)
	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var open sync.WaitGroup
	t.Cleanup(func() { _ = ln.Close(); open.Wait() })
	open.Go(func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			open.Go(func() { gitOverSSH(c, cfg, root) })
		}
	})
	return "ssh://git@" + ln.Addr().String() + "/"
}

func gitOverSSH(raw net.Conn, cfg *ssh.ServerConfig, root string) {
	defer func() { _ = raw.Close() }()
	conn, chans, reqs, err := ssh.NewServerConn(raw, cfg)
	if err != nil {
		return
	}
	defer func() { _ = conn.Close() }()
	go ssh.DiscardRequests(reqs)
	for nc := range chans {
		ch, creqs, err := nc.Accept()
		if err != nil {
			return
		}
		req := <-creqs
		if req == nil {
			return
		}
		_ = req.Reply(true, nil)
		go ssh.DiscardRequests(creqs)
		service, at, _ := strings.Cut(string(req.Payload[4:]), " ")
		cmd := exec.CommandContext(context.Background(), "git", strings.TrimPrefix(service, "git-"), filepath.Join(root, strings.Trim(at, "'")))
		cmd.Env, cmd.Stdout, cmd.Stderr = packGitEnv, ch, ch.Stderr()
		in, err := cmd.StdinPipe()
		if err == nil && cmd.Start() == nil {
			go func() {
				_, _ = io.Copy(in, ch)
				_ = in.Close()
			}()
			err = cmd.Wait()
		}
		status := []byte{0, 0, 0, 0}
		if err != nil {
			status[3] = 1
		}
		_, _ = ch.SendRequest("exit-status", false, status)
		_ = ch.Close()
	}
}

func TestAShareGoesToTheOwnersCopy(t *testing.T) {
	t.Parallel()
	host, with := newPackHost(t)
	first := filepath.Join("..", "packs", "first", "community", packfile.Folder, "memos")
	if err := errors.Join(
		os.CopyFS(filepath.Join(host.dir, packfile.Folder, "memos"), os.DirFS(first)),
		os.WriteFile(filepath.Join(host.dir, "CLA.md"), []byte("# Popcan Contributor License Agreement\n\nVersion 1\n"), 0o600),
	); err != nil {
		t.Fatal(err)
	}
	host.commit()
	root := t.TempDir()
	host.git("clone", "-q", "--bare", host.dir, filepath.Join(root, "fork.git"))

	e := newSignInEnv(t, with)
	e.plants(map[string]string{"index.ts": `import { devices, fn } from "popcan"
export const meta = { name: "Greenleaf", app: "com.greenleaf.example", description: "Looks at Greenleaf", needs: ["devices", "apps:com.greenleaf.example"] }
export const size = fn({ why: "Look", needs: ["devices", "apps:com.greenleaf.example"] }, () => JSON.stringify(devices.tree(0)).length > 0)
`})
	var src sources.Source
	e.do(http.MethodPost, packsAt+"/sources", sources.Add{Name: "Friends", Address: host.url, Access: sources.Public}, &src)
	var fork sources.Fork
	address := overSSH(t, root, func() string { return fork.PublicKey })
	e.do(http.MethodPut, packsAt+"/sources/"+src.ID+"/fork", map[string]any{"address": address + "fork.git", "login": "Ann"}, &fork)

	s := e.sets(e.shares(leaf), packs.ShareEdit{Source: src.ID, Try: []packs.ShareTry{{Function: leaf + "#size"}}})
	if !s.Ready || s.Fork == nil || s.Agree == "" || len(s.Header.Authors) != 1 || s.Header.Authors[0].GitHub != "Ann" {
		t.Fatalf("%+v", s)
	}
	at := packsAt + "/share/" + s.ID + "/send"
	if c, b := e.ask(e.owner, http.MethodPost, at, `{"agreed":false,"digest":"`+s.Digest+`"}`); c != http.StatusConflict || !strings.Contains(b, "agree") {
		t.Fatal(c, b)
	}
	var sent packs.Share
	e.do(http.MethodPost, at, packs.ShareSend{Agreed: true, Digest: s.Digest}, &sent)
	branch := "pack/" + leaf + "-1"
	if !strings.HasSuffix(sent.Compare, ":"+branch) {
		t.Fatal(sent.Compare)
	}
	host.git("fetch", "-q", filepath.Join(root, "fork.git"), branch+":sent")
	host.git("checkout", "-q", "sent")
	for _, p := range []string{"packs/memos/pack.yaml", "packs/" + leaf + "/pack.yaml", "packs/" + leaf + "/takes/" + leaf + "/size.81500.json", "cla/ann.md"} {
		if _, err := os.Stat(filepath.Join(host.dir, p)); err != nil {
			t.Error(err)
		}
	}
}
