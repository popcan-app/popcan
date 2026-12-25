package helper

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/machines/wire"
)

const (
	tryLasts  = 10 * time.Second
	tryPauses = 2 * time.Second
)

var (
	ErrAddress = errors.New("helper: the address must look like https://panel.example.com")
	ErrPanel   = errors.New("helper: nobody at this address answers with an open code; make a new one in the panel")
	// ErrStranger is an answer from a machine that did not make the code.
	ErrStranger = errors.New("helper: the machine at this address did not make this code")
	ErrLine     = errors.New("helper: the panel answers, but the tunnel to it does not open")
)

type Joining struct {
	// Dir and Wishes are those of Options.
	Dir, Wishes string

	Open  Open
	Facts func(ctx context.Context) wire.Facts
	HTTP  *http.Client
}

// Join makes this machine one of the Popcan at address. It ends any bond of before. Cut off anywhere, it can be run
// again with the same code.
func Join(ctx context.Context, o Joining, address, code string) (wire.Joined, error) {
	c, err := wire.ParseCode(code)
	if err != nil {
		return wire.Joined{}, err
	}
	hello, err := greet(ctx, o.HTTP, address)
	if err != nil {
		return wire.Joined{}, err
	}
	if !c.Fits(hello.Main) {
		return wire.Joined{}, ErrStranger
	}
	if hello.Protocol != wire.Protocol {
		return wire.Joined{}, wire.ErrProtocol
	}
	own := files(o.Dir)
	key, err := own.joiningKey(c)
	if err != nil {
		return wire.Joined{}, err
	}
	tun, err := o.Open(ctx, Line{Key: c.Key(hello.Main), Address: c.Address(hello.Main), Main: hello.Main, Addresses: wire.Addresses{UDP: hello.UDP, Panel: address}})
	if err != nil {
		return wire.Joined{}, err
	}
	defer func() { _ = tun.Close() }()
	got, err := ask(ctx, tun, wire.Join{Protocol: wire.Protocol, Key: key.Public(), Facts: o.Facts(ctx)})
	if err != nil {
		return wire.Joined{}, err
	}
	if got.Main != hello.Main {
		return wire.Joined{}, ErrStranger
	}
	if err := errors.Join(own.remove(placedFile, ordersFile), files(o.Wishes).remove(wishApps, wishAddresses, wishImage)); err != nil {
		return wire.Joined{}, err
	}
	if err := own.write(bondFile, bond{Key: key.Open(), Joined: got}); err != nil {
		return wire.Joined{}, err
	}
	return got, own.remove(joiningFile)
}

func greet(ctx context.Context, client *http.Client, address string) (wire.Hello, error) {
	u, err := url.Parse(strings.TrimRight(address, "/"))
	if err != nil || u.Scheme != "http" && u.Scheme != "https" || u.Host == "" || u.Path != "" || u.RawQuery != "" || u.User != nil {
		return wire.Hello{}, ErrAddress
	}
	ctx, stop := context.WithTimeout(ctx, tryLasts)
	defer stop()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String()+wire.HelloPath, nil)
	if err != nil {
		return wire.Hello{}, ErrAddress
	}
	res, err := client.Do(req)
	if err != nil {
		return wire.Hello{}, ErrPanel
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		return wire.Hello{}, ErrPanel
	}
	var h wire.Hello
	return h, wire.Decode(res.Body, wire.MaxMessage, &h)
}

type joining struct {
	Code string `json:"code"`
	Key  string `json:"key"`
}

// joiningKey is the same one for the same code, so that a lost answer can be asked for again.
func (f files) joiningKey(c wire.Code) (wire.PrivateKey, error) {
	var was joining
	err := f.read(joiningFile, &was)
	if err == nil && was.Code == c.Hash() {
		if k, err := wire.ParsePrivateKey(was.Key); err == nil {
			return k, nil
		}
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) && !errors.Is(err, errBroken) {
		return wire.PrivateKey{}, err
	}
	k, err := wire.NewPrivateKey(rand.Reader)
	if err != nil {
		return wire.PrivateKey{}, err
	}
	return k, f.write(joiningFile, joining{Code: c.Hash(), Key: k.Open()})
}

func ask(ctx context.Context, tun wire.Net, j wire.Join) (wire.Joined, error) {
	body, err := json.Marshal(j)
	if err != nil {
		return wire.Joined{}, err
	}
	t := &http.Transport{DisableKeepAlives: true, DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return tun.Dial(ctx, netip.AddrPortFrom(wire.Main, wire.PortOrders))
	}}
	defer t.CloseIdleConnections()
	client := &http.Client{Transport: t}
	for {
		got, err := askOnce(ctx, client, body)
		if err == nil || !errors.Is(err, devices.ErrUnavailable) {
			return got, err
		}
		pause := time.NewTimer(tryPauses)
		select {
		case <-ctx.Done():
			pause.Stop()
			return wire.Joined{}, ErrLine
		case <-pause.C:
		}
	}
}

func askOnce(ctx context.Context, client *http.Client, body []byte) (wire.Joined, error) {
	ctx, stop := context.WithTimeout(ctx, tryLasts)
	defer stop()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://main"+wire.JoinPath, bytes.NewReader(body))
	if err != nil {
		return wire.Joined{}, err
	}
	res, err := client.Do(req)
	if err != nil {
		return wire.Joined{}, devices.ErrUnavailable
	}
	defer func() { _ = res.Body.Close() }()
	var a wire.Answer
	if err := wire.Decode(res.Body, wire.MaxMessage, &a); err != nil {
		return wire.Joined{}, err
	}
	got, err := wire.Hear[wire.Joined](a)
	if err != nil {
		return wire.Joined{}, err
	}
	return got, got.Check()
}
