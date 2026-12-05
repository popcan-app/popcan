package deviceapitest

import (
	"bufio"
	"encoding/binary"
	"encoding/json"
	"net"

	"github.com/popcan-app/popcan/internal/deviceapi"
)

var OpusHead = []byte("OpusHead\x01\x02\x38\x01\x80\xbb\x00\x00\x00\x00\x00")

func (s *Server) serveAudio(c net.Conn) {
	r := bufio.NewReader(c)
	line, err := r.ReadBytes('\n')
	if err != nil {
		return
	}
	var q deviceapi.AudioRequest
	if json.Unmarshal(line, &q) != nil || q.Validate() != nil || q.Format != deviceapi.AudioOpus || !s.has(deviceapi.FeatureAudioOut) {
		_, _ = c.Write([]byte(`{"ok":false,"error":{"code":"bad_params"}}` + "\n"))
		return
	}
	head, _ := json.Marshal(map[string]any{"ok": true, "format": "opus", "sampleRate": 48000, "channels": 2, "framing": "length-pts", "preSkip": 312, "opusHead": OpusHead})
	if _, err := c.Write(append(head, '\n')); err != nil {
		return
	}
	for i := range s.audioPackets() {
		pkt := []byte{0xfc, byte(i), 0xff, 0xfe}
		var hdr [12]byte
		binary.BigEndian.PutUint32(hdr[:4], uint32(len(pkt)))
		binary.BigEndian.PutUint64(hdr[4:], uint64(i*20_000))
		if _, err := c.Write(append(hdr[:], pkt...)); err != nil {
			return
		}
	}
	_, _ = r.ReadByte()
}

func (s *Server) audioPackets() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.st.AudioPackets > 0 {
		return s.st.AudioPackets
	}
	return 5
}
