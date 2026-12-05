package peers

import (
	"io"

	"github.com/popcan-app/contracts/join"
)

func writeMsg(w io.Writer, msg []byte) error {
	f, err := join.EncodeFrame(msg)
	if err != nil {
		return err
	}
	_, err = w.Write(f)
	return err
}

func readMsg(r io.Reader) ([]byte, error) {
	var h [4]byte
	if _, err := io.ReadFull(r, h[:]); err != nil {
		return nil, err
	}
	n, err := join.FrameSize(h[:])
	if err != nil {
		return nil, err
	}
	body := make([]byte, n)
	if _, err := io.ReadFull(r, body); err != nil {
		return nil, err
	}
	return body, nil
}
