package netdata

import (
	"bufio"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"io"
	"net/netip"
	"os"
	"strconv"
	"strings"
)

const (
	overflowUID = 65534
	maxProcFile = 8 << 20
	maxProcLine = 512
)

type Owners interface {
	TCP(peer, dst netip.AddrPort) (int, bool)
	UDP(peer netip.AddrPort) (int, bool)
}

const maxLookups = 16

type sysOwners struct {
	proc string
	slot chan struct{}
}

func newSysOwners(proc string) *sysOwners {
	if proc == "" {
		proc = "/proc"
	}
	return &sysOwners{proc: proc, slot: make(chan struct{}, maxLookups)}
}

func validUID(uid int, ok bool) (int, bool) {
	if !ok || uid < 0 || uid == overflowUID {
		return -1, false
	}
	return uid, true
}

// sole is the one uid that all matching sockets have, or none once two differ.
type sole struct {
	uid         int
	seen, mixed bool
}

func (s *sole) add(uid int) {
	s.mixed = s.mixed || s.seen && uid != s.uid
	s.uid, s.seen = uid, true
}

func (s *sole) owner() (int, bool) { return s.uid, s.seen && !s.mixed }

func (o *sysOwners) TCP(peer, dst netip.AddrPort) (int, bool) {
	if !dst.IsValid() {
		return -1, false
	}
	o.slot <- struct{}{}
	defer func() { <-o.slot }()
	uid, ok := validUID(diagTCP(peer, dst))
	if !ok {
		uid, ok = validUID(o.procLookup(peer, dst, "tcp"))
	}
	return uid, ok
}

func (o *sysOwners) UDP(peer netip.AddrPort) (int, bool) {
	o.slot <- struct{}{}
	defer func() { <-o.slot }()
	if s := diagUDP(peer); s.seen {
		return validUID(s.owner())
	}
	return validUID(o.procLookup(peer, netip.AddrPort{}, "udp"))
}

func (o *sysOwners) procLookup(peer, dst netip.AddrPort, proto string) (int, bool) {
	names := []string{proto + "6"}
	if peer.Addr().Unmap().Is4() {
		names = []string{proto, proto + "6"}
	}
	var s sole
	for _, name := range names {
		o.procFile(o.proc+"/net/"+name, peer, dst, &s)
	}
	return s.owner()
}

func (o *sysOwners) procFile(path string, peer, dst netip.AddrPort, into *sole) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()
	procOwner(io.LimitReader(f, maxProcFile), peer, dst, into)
}

var errProc = errors.New("netdata: bad proc line")

func procOwner(r io.Reader, local, remote netip.AddrPort, into *sole) {
	s := bufio.NewScanner(r)
	s.Buffer(make([]byte, maxProcLine), maxProcLine)
	first := true
	for s.Scan() {
		if first {
			first = false
			continue
		}
		f := strings.Fields(s.Text())
		if len(f) < 8 {
			continue
		}
		l, err := procAddr(f[1])
		if err != nil || l.Port() != local.Port() {
			continue
		}
		if remote.IsValid() && l.Addr().Unmap() != local.Addr().Unmap() || !remote.IsValid() && !localMatch(l.Addr(), local.Addr()) {
			continue
		}
		if remote.IsValid() {
			r, err := procAddr(f[2])
			if err != nil || !sameAddrPort(r, remote) {
				continue
			}
		}
		uid, err := strconv.Atoi(f[7])
		if err != nil {
			into.seen, into.mixed = true, true
			continue
		}
		if uid == 0 && (len(f) < 10 || f[9] == "0") {
			continue
		}
		into.add(uid)
	}
}

func localMatch(sock, peer netip.Addr) bool {
	return sock.Unmap() == peer.Unmap() || sock.IsUnspecified()
}

func sameAddrPort(a, b netip.AddrPort) bool {
	return a.Port() == b.Port() && a.Addr().Unmap() == b.Addr().Unmap()
}

func procAddr(s string) (netip.AddrPort, error) {
	host, port, ok := strings.Cut(s, ":")
	if !ok || len(port) != 4 || (len(host) != 8 && len(host) != 32) {
		return netip.AddrPort{}, errProc
	}
	raw, err := hex.DecodeString(host)
	if err != nil {
		return netip.AddrPort{}, errProc
	}
	p, err := strconv.ParseUint(port, 16, 16)
	if err != nil {
		return netip.AddrPort{}, errProc
	}
	for i := 0; i < len(raw); i += 4 {
		binary.NativeEndian.PutUint32(raw[i:], binary.BigEndian.Uint32(raw[i:]))
	}
	var a netip.Addr
	if len(raw) == 4 {
		a = netip.AddrFrom4([4]byte(raw))
	} else {
		a = netip.AddrFrom16([16]byte(raw))
	}
	return netip.AddrPortFrom(a, uint16(p)), nil
}

const (
	diagReqLen = 16 + 56
	diagMsgUID = 16 + 64
	diagMsgIno = diagMsgUID + 4
	diagMsgLen = diagMsgIno + 4
	diagV6Only = 11
)

func diagRequest(proto uint8, peer, dst netip.AddrPort, dump bool, seq uint32) []byte {
	b := make([]byte, diagReqLen)
	binary.NativeEndian.PutUint32(b[0:], diagReqLen)
	binary.NativeEndian.PutUint16(b[4:], 20)
	flags := uint16(1)
	if dump {
		flags |= 0x300
	}
	binary.NativeEndian.PutUint16(b[6:], flags)
	binary.NativeEndian.PutUint32(b[8:], seq)
	r := b[16:]
	family := uint8(2)
	if !peer.Addr().Unmap().Is4() {
		family = 10
	}
	r[0], r[1] = family, proto
	binary.NativeEndian.PutUint32(r[4:], 0xffffffff)
	id := r[8:]
	binary.BigEndian.PutUint16(id[0:], peer.Port())
	if !dump {
		binary.BigEndian.PutUint16(id[2:], dst.Port())
		putDiagAddr(id[4:20], peer.Addr())
		putDiagAddr(id[20:36], dst.Addr())
		binary.NativeEndian.PutUint32(id[40:], 0xffffffff)
		binary.NativeEndian.PutUint32(id[44:], 0xffffffff)
	}
	return b
}

func putDiagAddr(b []byte, a netip.Addr) {
	a = a.Unmap()
	if a.Is4() {
		v := a.As4()
		copy(b, v[:])
		return
	}
	v := a.As16()
	copy(b, v[:])
}

func diagAddr(b []byte, v4 bool) netip.Addr {
	if v4 {
		return netip.AddrFrom4([4]byte(b[:4]))
	}
	return netip.AddrFrom16([16]byte(b[:16]))
}

type diagResult int

const (
	diagMore diagResult = iota
	diagDone
	diagFailed
)

func diagParse(buf []byte, seq uint32, local netip.AddrPort, into *sole) diagResult {
	for len(buf) >= 16 {
		n := int(binary.NativeEndian.Uint32(buf[0:]))
		typ := binary.NativeEndian.Uint16(buf[4:])
		if n < 16 || n > len(buf) {
			return diagFailed
		}
		msg := buf[:n]
		buf = buf[min((n+3)&^3, len(buf)):]
		if binary.NativeEndian.Uint32(msg[8:]) != seq {
			continue
		}
		switch typ {
		case 3:
			return diagDone
		case 2:
			return diagFailed
		case 20:
		default:
			continue
		}
		if n < diagMsgLen {
			continue
		}
		body := msg[16:]
		v4 := body[0] == 2
		sport := binary.BigEndian.Uint16(body[4:])
		src := diagAddr(body[8:24], v4)
		if local.IsValid() && (sport != local.Port() || !localMatch(src, local.Addr()) || local.Addr().Unmap().Is4() && !v4 && v6Only(msg[diagMsgLen:])) {
			continue
		}
		uid := int(binary.NativeEndian.Uint32(msg[diagMsgUID:]))
		if uid == 0 && binary.NativeEndian.Uint32(msg[diagMsgIno:]) == 0 {
			continue
		}
		into.add(uid)
	}
	return diagMore
}

func v6Only(attrs []byte) bool {
	for len(attrs) >= 5 {
		n := int(binary.NativeEndian.Uint16(attrs))
		if n < 5 || n > len(attrs) {
			return false
		}
		if binary.NativeEndian.Uint16(attrs[2:]) == diagV6Only {
			return attrs[4] != 0
		}
		attrs = attrs[min((n+3)&^3, len(attrs)):]
	}
	return false
}
