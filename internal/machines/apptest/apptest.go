// Package apptest is a helper and the main machine's side of it in one process, for whatever runs server apps. The line
// between them is TCP on this machine, without WireGuard.
package apptest

import (
	"context"
	"encoding/json"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/devices/fake"
	"github.com/popcan-app/popcan/internal/ids"
	"github.com/popcan-app/popcan/internal/machines/helper"
	"github.com/popcan-app/popcan/internal/machines/machinetest"
	"github.com/popcan-app/popcan/internal/machines/remote"
	"github.com/popcan-app/popcan/internal/machines/wire"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/runtest"
)

// Fake is runtest's runtime as a helper has it. Door answers its connections.
type Fake struct {
	*runtest.Fake
	Door         func(app, service string, port int) (net.Conn, error)
	Memory, Disk int64
	Off          bool
}

func (f *Fake) Run(ctx context.Context) { <-ctx.Done() }
func (f *Fake) Belong(string) error     { return nil }
func (f *Fake) Here() bool              { return !f.Off }

func (f *Fake) Known() bool {
	list, err := f.State(context.Background())
	return err != nil || len(list) > 0
}

func (f *Fake) Room(context.Context) (memory, disk int64) { return f.Memory, f.Disk }

func (f *Fake) Dial(_ context.Context, app, service string, port int) (net.Conn, error) {
	if f.Door == nil {
		return nil, run.ErrNotFound
	}
	return f.Door(app, service, port)
}

// Machine is one helper and the way to it.
type Machine struct {
	// Far is what the main machine has of it.
	Far *remote.Provider
	// Dir and Wishes are the helper's own folders.
	Dir, Wishes string

	t    *testing.T
	o    helper.Options
	line *line
	stop func()
}

func New(t *testing.T, apps helper.Apps) *Machine {
	t.Helper()
	root := t.TempDir()
	m := &Machine{t: t, Dir: filepath.Join(root, "machine"), Wishes: filepath.Join(root, "host"), line: &line{at: map[netip.AddrPort]net.Listener{}}}
	bond, err := json.Marshal(map[string]any{"key": machinetest.NewKey(t).Open(), "joined": wire.Joined{
		Machine: ids.New(wire.MachineID), Name: "Attic", Address: wire.Main.Next(), Main: machinetest.NewKey(t).Public(), Term: wire.Term{Number: 1},
	}})
	if err == nil {
		err = os.MkdirAll(m.Dir, 0o700)
	}
	if err == nil {
		err = os.WriteFile(filepath.Join(m.Dir, "main.json"), bond, 0o600)
	}
	if err != nil {
		t.Fatal(err)
	}
	phone := fake.New(nil)
	t.Cleanup(func() { _ = phone.Close() })
	m.o = helper.Options{
		Dir: m.Dir, Wishes: m.Wishes, Phone: devices.Fill(phone), Apps: apps,
		Open: func(context.Context, helper.Line) (helper.Tunnel, error) { return m.line, nil },
		Facts: func(context.Context) wire.Facts {
			return wire.Facts{Protocol: wire.Protocol, Version: "1", Arch: "amd64"}
		},
	}
	m.Start()
	t.Cleanup(func() { m.Stop() })
	m.Far = remote.New(remote.Options{
		Net: m.line, Address: wire.Main.Next(), Term: func() wire.Term { return wire.Term{Number: 1} }, Placement: func() int64 { return 1 },
		Settings: func(context.Context, string) wire.PhoneSettings { return wire.PhoneSettings{} },
	})
	t.Cleanup(func() { _ = m.Far.Close() })
	return m
}

// Start runs the helper's program, which Stop ends. What it runs goes on meanwhile.
func (m *Machine) Start() {
	ctx, stop := context.WithCancel(context.Background())
	ended := make(chan error, 1)
	go func() { ended <- helper.Run(ctx, m.o) }()
	m.stop = func() {
		stop()
		if err := <-ended; err != nil {
			m.t.Errorf("the helper ended: %v", err)
		}
		m.line.end()
	}
}

func (m *Machine) Stop() {
	if m.stop != nil {
		m.stop()
		m.stop = nil
	}
}

type line struct {
	mu sync.Mutex
	at map[netip.AddrPort]net.Listener
}

func (l *line) Look(wire.Addresses) error { return nil }
func (l *line) Close() error              { return nil }

func (l *line) end() {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, x := range l.at {
		_ = x.Close()
	}
	clear(l.at)
}

func (l *line) Dial(ctx context.Context, to netip.AddrPort) (net.Conn, error) {
	for {
		l.mu.Lock()
		x := l.at[to]
		l.mu.Unlock()
		if x != nil {
			return (&net.Dialer{}).DialContext(ctx, "tcp", x.Addr().String())
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(10 * time.Millisecond):
		}
	}
}

func (l *line) Listen(at netip.AddrPort) (net.Listener, error) {
	x, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.at[at] = x
	return fromMain{x}, nil
}

type fromMain struct{ net.Listener }

func (l fromMain) Accept() (net.Conn, error) {
	c, err := l.Listener.Accept()
	if err != nil {
		return nil, err
	}
	return caller{c.(*net.TCPConn)}, nil
}

type caller struct{ *net.TCPConn }

func (caller) RemoteAddr() net.Addr {
	return net.TCPAddrFromAddrPort(netip.AddrPortFrom(wire.Main, 40000))
}
