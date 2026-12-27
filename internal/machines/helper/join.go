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
	"strconv"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/machines/link"
	"github.com/popcan-app/popcan/internal/machines/wire"
)

const (
	tryLasts  = 10 * time.Second
	tryPauses = 2 * time.Second
	// emptyWait is for a phone of before with all its data.
	emptyWait = 10 * time.Minute
)

var (
	ErrAddress = errors.New("helper: the address must look like https://panel.example.com")
	ErrPanel   = errors.New("helper: nobody at this address answers with an open code; make a new one in the panel")
	// ErrStranger is an answer from a machine that did not make the code.
	ErrStranger = errors.New("helper: the machine at this address did not make this code")
	ErrLine     = errors.New("helper: the panel answers, but the tunnel to it does not open")
	// ErrPhone is a phone from before that nobody would command after the join.
	ErrPhone = errors.New("helper: a phone from before is still on this machine; add --delete-phone at the end of the command to delete it with all its data and join")
	// ErrSecond is an older phone here while the Popcan has its phone on another machine. The code is used by then.
	ErrSecond = errors.New("helper: the phone of this Popcan is on another server, and an older one is still here; look in the panel whether the phone there has everything, then make a new code and add --delete-phone at the end of the command to delete the older one with all its data")
)

type Joining struct {
	// Dir and Wishes are those of Options.
	Dir, Wishes string

	// Phone runs phones on this machine. A phone of before is deleted only with DeletePhone.
	Phone       devices.Provider
	DeletePhone bool

	Open  Open
	Facts func(ctx context.Context) wire.Facts
	HTTP  *http.Client
}

// Join makes this machine one of the Popcan at address. One that belongs there already, or did before it was the main
// server itself, keeps its key, its place and its phone, unless the Popcan has its phone elsewhere; else any bond of before
// ends. Cut off anywhere, it can be run again with the same code.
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
	tun, err := o.Open(ctx, Line{Key: c.Key(hello.Main), Address: c.Address(hello.Main), Main: hello.Main, Addresses: wire.Addresses{UDP: hello.UDP, Panel: address}})
	if err != nil {
		return wire.Joined{}, err
	}
	defer func() { _ = tun.Close() }()
	facts := o.Facts(ctx)
	facts.Moves = moves(o.Phone)
	join := func(k wire.PrivateKey, back string) (wire.Joined, error) {
		got, err := ask(ctx, tun, wire.Join{Protocol: wire.Protocol, Key: k.Public(), Facts: facts, Back: back})
		if err == nil && got.Main != hello.Main {
			err = ErrStranger
		}
		return got, err
	}
	for _, file := range []string{bondFile, EarlierFile} {
		var was bond
		if own.read(file, &was) != nil || was.check() != nil || was.Joined.Main != hello.Main {
			continue
		}
		k, err := wire.ParsePrivateKey(was.Key)
		if err != nil {
			return wire.Joined{}, err
		}
		got, err := join(k, was.Joined.Machine)
		if errors.Is(err, wire.ErrClosed) {
			continue
		}
		if err == nil && file == EarlierFile && got.PhoneElsewhere {
			err = o.alone(ctx)
		}
		if err != nil {
			return wire.Joined{}, err
		}
		got.PhoneElsewhere = false
		if err := own.write(bondFile, bond{Key: was.Key, Joined: got, Last: wire.Addresses{Panel: address}}); err != nil {
			return wire.Joined{}, err
		}
		return got, own.remove(EarlierFile)
	}
	phone, err := o.before(ctx)
	if err != nil {
		return wire.Joined{}, err
	}
	key, err := own.joiningKey(c)
	if err != nil {
		return wire.Joined{}, err
	}
	got, err := join(key, "")
	if err != nil {
		return wire.Joined{}, err
	}
	if err := o.empty(ctx, phone); err != nil {
		return wire.Joined{}, err
	}
	if err := errors.Join(own.remove(placedFile, ordersFile, heardFile, removedFile), files(o.Wishes).remove(wishApps, wishAddresses, wishImage)); err != nil {
		return wire.Joined{}, err
	}
	got.PhoneElsewhere = false
	if err := own.write(bondFile, bond{Key: key.Open(), Joined: got, Last: wire.Addresses{Panel: address}}); err != nil {
		return wire.Joined{}, err
	}
	return got, own.remove(joiningFile, EarlierFile)
}

// alone sees to it that no second phone stays here.
func (o Joining) alone(ctx context.Context) error {
	phone, err := o.before(ctx)
	if errors.Is(err, ErrPhone) {
		return ErrSecond
	}
	if err != nil {
		return err
	}
	return o.empty(ctx, phone)
}

func (o Joining) empty(ctx context.Context, phone string) error {
	if !o.DeletePhone {
		return nil
	}
	ctx, stop := context.WithTimeout(context.WithoutCancel(ctx), emptyWait)
	defer stop()
	return emptied(ctx, o.Phone, phone, true)
}

// before is the phone the last order named. ErrPhone when one is here and may not go.
func (o Joining) before(ctx context.Context) (string, error) {
	var at placed
	if err := files(o.Dir).read(placedFile, &at); err != nil && !errors.Is(err, os.ErrNotExist) && !errors.Is(err, errBroken) {
		return "", err
	}
	if o.DeletePhone {
		return at.Phone, nil
	}
	list, err := o.Phone.List(ctx)
	if err == nil && len(list) > 0 {
		err = ErrPhone
	}
	return at.Phone, err
}

func panelAt(address string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimRight(address, "/"))
	if err != nil || u.Scheme != "http" && u.Scheme != "https" || u.Hostname() == "" || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || u.User != nil {
		return nil, ErrAddress
	}
	return u, nil
}

// Address changes where a machine looks for its Popcan, and nothing else: whoever answers there still needs the main key.
// The helper must not run meanwhile, because it writes its bond itself.
func Address(dir, address string, port uint16) error {
	u, err := panelAt(address)
	if err != nil {
		return err
	}
	var b bond
	if err := files(dir).read(bondFile, &b); errors.Is(err, os.ErrNotExist) {
		return ErrNotJoined
	} else if err != nil {
		return err
	}
	b.Last = link.Before(b.Last, wire.Addresses{UDP: b.Joined.UDP, Panel: b.Joined.Panel})
	b.Former = link.Remember(b.Former, b.Last)
	b.Joined.UDP, b.Joined.Panel = []string{net.JoinHostPort(u.Hostname(), strconv.Itoa(int(port)))}, u.String()
	if err := b.check(); err != nil {
		return ErrAddress
	}
	return files(dir).write(bondFile, b)
}

func greet(ctx context.Context, client *http.Client, address string) (wire.Hello, error) {
	u, err := panelAt(address)
	if err != nil {
		return wire.Hello{}, err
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
