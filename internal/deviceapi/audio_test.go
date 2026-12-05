package deviceapi_test

import (
	"bytes"
	"encoding/binary"
	"errors"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
)

func TestAudioRequestValidate(t *testing.T) {
	for _, tc := range []struct {
		q  deviceapi.AudioRequest
		ok bool
	}{
		{deviceapi.AudioRequest{Format: "opus"}, true},
		{deviceapi.AudioRequest{Format: "pcm", SampleRate: 16000, Channels: 1}, true},
		{deviceapi.AudioRequest{Format: "mp3"}, false},
		{deviceapi.AudioRequest{Format: "opus", SampleRate: 44100}, false},
		{deviceapi.AudioRequest{Format: "opus", Channels: 3}, false},
		{deviceapi.AudioRequest{Format: "opus", Bitrate: -1}, false},
	} {
		if err := tc.q.Validate(); (err == nil) != tc.ok {
			t.Fatal(tc.q, err)
		}
	}
}

func TestDecodeAudioHeader(t *testing.T) {
	head := `"opusHead":"T3B1c0hlYWQBAjgBgLsAAAAAAA=="`
	for _, tc := range []struct {
		name, line string
		want       error
		code       string
	}{
		{"ok", `{"ok":true,"format":"opus","sampleRate":48000,"channels":2,"framing":"length-pts",` + head + `}`, nil, ""},
		{"busy", `{"ok":false,"error":{"code":"busy"}}`, nil, "busy"},
		{"refused", `{"ok":false,"error":{"code":"bad_params"}}`, deviceapi.ErrRefused, ""},
		{"wrong format", `{"ok":true,"format":"pcm","sampleRate":48000,"channels":2}`, deviceapi.ErrProtocol, ""},
		{"no head", `{"ok":true,"format":"opus","sampleRate":48000,"channels":2,"framing":"length-pts"}`, deviceapi.ErrProtocol, ""},
		{"bad framing", `{"ok":true,"format":"opus","sampleRate":48000,"channels":2,"framing":"ogg",` + head + `}`, deviceapi.ErrProtocol, ""},
		{"rate", `{"ok":true,"format":"opus","sampleRate":96000,"channels":2,"framing":"length-pts",` + head + `}`, deviceapi.ErrProtocol, ""},
		{"channels", `{"ok":true,"format":"opus","sampleRate":48000,"channels":6,"framing":"length-pts",` + head + `}`, deviceapi.ErrProtocol, ""},
		{"junk", `{`, deviceapi.ErrProtocol, ""},
		{"oversized", `{"ok":true,"x":"` + strings.Repeat("a", 9000) + `"}`, deviceapi.ErrTooLarge, ""},
	} {
		_, err := deviceapi.DecodeAudioHeader([]byte(tc.line), "opus")
		switch {
		case tc.code != "":
			if deviceapi.Code(err) != tc.code {
				t.Fatal(tc.name, err)
			}
		case !errors.Is(err, tc.want) && (tc.want != nil || err != nil):
			t.Fatal(tc.name, err)
		}
	}
}

func FuzzDecodeAudioHeader(f *testing.F) {
	for _, s := range []string{`{"ok":true,"format":"opus","sampleRate":48000,"channels":2,"framing":"length-pts","opusHead":"T3B1c0hlYWQBAjgBgLsAAAAAAA=="}`, `{"ok":false}`, `{`, ``} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, b []byte) {
		_, _ = deviceapi.DecodeAudioHeader(b, "opus")
	})
}

func packet(n uint32, pts int64, data []byte) []byte {
	var h [12]byte
	binary.BigEndian.PutUint32(h[:4], n)
	binary.BigEndian.PutUint64(h[4:], uint64(pts))
	return append(h[:], data...)
}

func TestReadAudioPacket(t *testing.T) {
	p, err := deviceapi.ReadAudioPacket(bytes.NewReader(packet(2, 40_000, []byte{1, 2})))
	if err != nil || p.PTS != 40*time.Millisecond || !bytes.Equal(p.Data, []byte{1, 2}) {
		t.Fatal(p, err)
	}
	for name, b := range map[string][]byte{
		"empty":     packet(0, 0, nil),
		"oversized": packet(deviceapi.MaxAudioPacket+1, 0, nil),
		"negative":  packet(1, -1, []byte{1}),
	} {
		if _, err := deviceapi.ReadAudioPacket(bytes.NewReader(b)); !errors.Is(err, deviceapi.ErrProtocol) {
			t.Fatal(name, err)
		}
	}
	for name, b := range map[string][]byte{"short header": {0, 0, 1}, "truncated": packet(4, 0, []byte{1})} {
		if _, err := deviceapi.ReadAudioPacket(bytes.NewReader(b)); !errors.Is(err, deviceapi.ErrClosed) {
			t.Fatal(name, err)
		}
	}
}

func FuzzReadAudioPacket(f *testing.F) {
	f.Add(packet(2, 0, []byte{1, 2}))
	f.Add([]byte{0xff, 0xff, 0xff, 0xff})
	f.Fuzz(func(t *testing.T, b []byte) {
		r := bytes.NewReader(b)
		for range 64 {
			if _, err := deviceapi.ReadAudioPacket(r); err != nil {
				return
			}
		}
	})
}

func TestAudioAgainstFake(t *testing.T) {
	st := deviceapitest.Default()
	st.Features = append(st.Features, deviceapi.FeatureAudioOut)
	srv := deviceapitest.New(st)
	conn, ok := srv.SidePipe("audio")
	if !ok {
		t.Fatal("no audio socket")
	}
	if _, err := deviceapi.OpenAudio(t.Context(), conn, deviceapi.AudioRequest{Format: "wav"}); !errors.Is(err, deviceapi.ErrInvalid) {
		t.Fatal(err)
	}
	a, err := deviceapi.OpenAudio(t.Context(), conn, deviceapi.AudioRequest{Format: deviceapi.AudioOpus})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	if a.Header.SampleRate != 48000 || a.Header.Channels != 2 || !bytes.Equal(a.Header.OpusHead, deviceapitest.OpusHead) {
		t.Fatal(a.Header)
	}
	var last time.Duration = -1
	for range 5 {
		p, err := a.Next()
		if err != nil || p.PTS <= last {
			t.Fatal(p, err)
		}
		last = p.PTS
	}
}

func TestAudioRefusedWithoutFeature(t *testing.T) {
	srv := deviceapitest.New(deviceapitest.Default())
	conn, _ := srv.SidePipe("audio")
	if _, err := deviceapi.OpenAudio(t.Context(), conn, deviceapi.AudioRequest{Format: deviceapi.AudioOpus}); !errors.Is(err, deviceapi.ErrRefused) {
		t.Fatal(err)
	}
	a, b := net.Pipe()
	go func() {
		buf := make([]byte, 256)
		_, _ = b.Read(buf)
		_ = b.Close()
	}()
	if _, err := deviceapi.OpenAudio(t.Context(), a, deviceapi.AudioRequest{Format: deviceapi.AudioOpus}); !errors.Is(err, deviceapi.ErrClosed) {
		t.Fatal(err)
	}
}
