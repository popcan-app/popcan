package link

import (
	"encoding/binary"
	"net/netip"
	"testing"

	"golang.zx2c4.com/wireguard/conn"
	"golang.zx2c4.com/wireguard/device"

	"github.com/popcan-app/popcan/internal/machines/machinetest"
)

func TestAHandshakeIsAnsweredTheWayItCame(t *testing.T) {
	t.Parallel()
	n := machinetest.NewNet(1)
	helper, main := n.Bind(netip.MustParseAddrPort("203.0.113.5:1")), newWays(n.Bind(mainAt))
	heard, _, err := helper.Open(0)
	if err != nil {
		t.Fatal(err)
	}
	fns, _, err := main.Open(0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = helper.Close(), main.Close() })
	at, err := helper.ParseEndpoint(mainAt.String())
	if err != nil {
		t.Fatal(err)
	}
	ask := make([]byte, device.MessageInitiationSize)
	ask[0] = device.MessageInitiationType
	binary.LittleEndian.PutUint32(ask[4:], 77)
	if err := helper.Send([][]byte{ask}, at); err != nil {
		t.Fatal(err)
	}
	bufs, sizes, eps := [][]byte{make([]byte, largest)}, make([]int, 1), make([]conn.Endpoint, 1)
	if _, err := fns[1](bufs, sizes, eps); err != nil {
		t.Fatal(err)
	}
	web := &socket{wake: make(chan struct{}, 1)}
	answer := make([]byte, device.MessageResponseSize)
	answer[0] = device.MessageResponseType
	for number, over := range map[uint32]int{77: 1, 78: 0} {
		binary.LittleEndian.PutUint32(answer[8:], number)
		before, _ := n.Count()
		_ = main.Send([][]byte{answer}, web)
		if after, _ := n.Count(); after-before != over {
			t.Errorf("the answer to %d went over UDP %d times", number, after-before)
		}
	}
	if t.Failed() {
		return
	}
	if _, err := heard[0](bufs, sizes, eps); err != nil || kind(bufs[0][:sizes[0]]) != device.MessageResponseType {
		t.Fatal(err, sizes[0])
	}
}
