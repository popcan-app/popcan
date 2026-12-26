package openvpn

import (
	"fmt"
	"io"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"syscall"
	"testing"
	"time"

	"gvisor.dev/gvisor/pkg/tcpip"
	"gvisor.dev/gvisor/pkg/tcpip/adapters/gonet"
	"gvisor.dev/gvisor/pkg/tcpip/network/ipv4"
)

const (
	peerAddr  = "10.8.0.1"
	localAddr = "10.8.0.2"
	echoPort  = 7
	fakeUser  = "user@example.com"
	fakePass  = "correct horse"
)

func TestMain(m *testing.M) {
	if IsChild() {
		os.Exit(Child())
	}
	if len(os.Args) == 3 && os.Args[1] == "--config" {
		os.Exit(fakeOpenVPN(os.Args[2]))
	}
	os.Exit(m.Run())
}

type fakeConfig struct {
	devNode, auth string
	remotes       []string
}

func readFakeConfig(path string) (fakeConfig, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return fakeConfig{}, err
	}
	var c fakeConfig
	for l := range strings.SplitSeq(string(b), "\n") {
		f := strings.Fields(l)
		if len(f) < 2 {
			continue
		}
		v := strings.Trim(f[1], `"`)
		switch f[0] {
		case "dev-node":
			c.devNode = strings.TrimPrefix(v, "unix:")
		case "auth-user-pass":
			c.auth = v
		case "remote":
			c.remotes = append(c.remotes, v)
		}
	}
	return c, nil
}

func fakeOpenVPN(path string) int {
	c, err := readFakeConfig(path)
	if err != nil || c.devNode == "" || len(c.remotes) == 0 {
		fmt.Println("Options error: fake")
		return 1
	}
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGTERM, syscall.SIGINT)
	if c.auth != "" {
		b, err := os.ReadFile(c.auth)
		if err != nil || string(b) != fakeUser+"\n"+fakePass+"\n" {
			fmt.Println("AUTH: Received control message: AUTH_FAILED")
			return 1
		}
	}
	switch c.remotes[0] {
	case "dead.example":
		<-stop
		return 0
	case "exit.example":
		return 1
	}
	tun, child, err := spawnTun(c.devNode)
	if err != nil {
		return 1
	}
	if c.remotes[0] == "restart.example" {
		time.Sleep(300 * time.Millisecond)
		_ = child.Process.Signal(syscall.SIGINT)
		_ = child.Wait()
		tun.close()
		if tun, child, err = spawnTun(c.devNode); err != nil {
			return 1
		}
	}
	if c.remotes[0] == "drop.example" {
		time.Sleep(300 * time.Millisecond)
		_ = child.Process.Signal(syscall.SIGINT)
		_ = child.Wait()
		tun.close()
		<-stop
		return 0
	}
	if c.remotes[0] == "silent.example" {
		mute, heard := make(chan os.Signal, 1), make(chan os.Signal, 1)
		signal.Notify(mute, syscall.SIGUSR1)
		signal.Notify(heard, syscall.SIGUSR2)
		go func() {
			for {
				<-mute
				_ = tun.stack.DisableNIC(nicID)
				<-heard
				_ = tun.stack.EnableNIC(nicID)
			}
		}()
	}
	<-stop
	_ = child.Process.Signal(syscall.SIGINT)
	_ = child.Wait()
	tun.close()
	return 0
}

func spawnTun(program string) (*link, *exec.Cmd, error) {
	fds, err := syscall.Socketpair(syscall.AF_UNIX, syscall.SOCK_DGRAM, 0)
	if err != nil {
		return nil, nil, err
	}
	mine, theirs := os.NewFile(uintptr(fds[0]), "tun"), os.NewFile(uintptr(fds[1]), "child") //nolint:gosec // descriptors from socketpair
	cmd := exec.Command(program)
	cmd.ExtraFiles = []*os.File{theirs}
	cmd.Env = []string{
		"TUNTAP_SOCKET_FD=3", "TUNTAP_DEV_TYPE=tun", "TUNTAP_MTU=1500", "ifconfig_local=" + localAddr,
		"ifconfig_netmask=255.255.255.0", "foreign_option_1=dhcp-option DNS " + peerAddr, "HOME=/nonexistent",
	}
	if err := cmd.Start(); err != nil {
		return nil, nil, err
	}
	_ = theirs.Close()
	conn, err := net.FileConn(mine)
	_ = mine.Close()
	if err != nil {
		return nil, nil, err
	}
	l, err := newLink(conn, linkConfig{addrs: []netip.Prefix{netip.MustParsePrefix(peerAddr + "/24")}, mtu: 1500})
	if err != nil {
		return nil, nil, err
	}
	ln, err := gonet.ListenTCP(l.stack, tcpip.FullAddress{NIC: nicID, Addr: tcpip.AddrFromSlice(netip.MustParseAddr(peerAddr).AsSlice()), Port: echoPort}, ipv4.ProtocolNumber)
	if err != nil {
		return nil, nil, err
	}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer func() { _ = c.Close() }()
				_, _ = io.Copy(c, c)
			}()
		}
	}()
	return l, cmd, nil
}

func self(t *testing.T) string {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return exe
}
