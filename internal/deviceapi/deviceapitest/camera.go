package deviceapitest

import (
	"bufio"
	"encoding/binary"
	"encoding/json"
	"io"
	"net"
	"slices"

	"github.com/popcan-app/popcan/internal/deviceapi"
)

func cameraNames(c string) []string {
	if c == "" || c == "both" {
		return []string{"back", "front"}
	}
	return []string{c}
}

func (s *Server) setCamera(camera, source string) {
	s.Update(func(st *State) {
		if st.Cameras == nil {
			st.Cameras = map[string]string{}
		}
		for _, n := range cameraNames(camera) {
			st.Cameras[n] = source
		}
	})
}

func (s *Server) cameraHandlers() {
	s.handlers["camera.status"] = func(*Call) (any, error) {
		s.mu.Lock()
		defer s.mu.Unlock()
		out := []deviceapi.Camera{}
		for _, n := range []string{"back", "front"} {
			src := s.st.Cameras[n]
			if src == "" {
				src = "none"
			}
			out = append(out, deviceapi.Camera{Camera: n, Source: src})
		}
		return map[string]any{"cameras": out}, nil
	}
	s.handlers["camera.image"] = func(c *Call) (any, error) {
		var p struct {
			Camera string `json:"camera"`
			Data   []byte `json:"data"`
		}
		if err := decode(c, &p); err != nil || len(p.Data) == 0 || (p.Camera != "" && !deviceapi.ValidCamera(p.Camera)) {
			return nil, bad()
		}
		if deviceapi.ImageKind(p.Data) == "" {
			return nil, &deviceapi.Error{Code: "bad_params"}
		}
		s.setCamera(p.Camera, "image")
		s.Update(func(st *State) { st.CameraImages++ })
		return map[string]int{"width": 1, "height": 1}, nil
	}
	s.handlers["camera.clear"] = func(c *Call) (any, error) {
		var p struct {
			Camera string `json:"camera"`
		}
		if err := decode(c, &p); err != nil || (p.Camera != "" && !deviceapi.ValidCamera(p.Camera)) {
			return nil, bad()
		}
		s.setCamera(p.Camera, "none")
		return nil, nil
	}
	s.handlers["ime.suppress"] = func(c *Call) (any, error) {
		if !s.has(deviceapi.FeatureSuppress) {
			return nil, &deviceapi.Error{Code: "unknown_method"}
		}
		var p struct {
			On bool `json:"on"`
		}
		if err := decode(c, &p); err != nil {
			return nil, bad()
		}
		s.Update(func(st *State) { st.Suppressed = &p.On })
		return map[string]bool{"suppressed": p.On}, nil
	}
	s.handlers["device.storage"] = func(*Call) (any, error) {
		s.mu.Lock()
		defer s.mu.Unlock()
		if !slices.Contains(s.st.Features, deviceapi.FeatureStorage) || s.st.Storage == nil {
			return nil, &deviceapi.Error{Code: "unknown_method"}
		}
		return *s.st.Storage, nil
	}
	s.handlers["packages.dexopt"] = func(*Call) (any, error) {
		s.mu.Lock()
		defer s.mu.Unlock()
		if !slices.Contains(s.st.Features, deviceapi.FeatureDexopt) {
			return nil, &deviceapi.Error{Code: "unknown_method"}
		}
		s.st.Dexopts++
		s.st.Dexopt = deviceapi.DexoptState{Running: true}
		return map[string]bool{"started": true, "running": true}, nil
	}
	s.handlers["packages.dexopt.state"] = func(*Call) (any, error) {
		s.mu.Lock()
		defer s.mu.Unlock()
		if !slices.Contains(s.st.Features, deviceapi.FeatureDexopt) {
			return nil, &deviceapi.Error{Code: "unknown_method"}
		}
		return s.st.Dexopt, nil
	}
	s.handlers["packages.dexopt.cancel"] = func(*Call) (any, error) {
		s.mu.Lock()
		defer s.mu.Unlock()
		if !slices.Contains(s.st.Features, deviceapi.FeatureDexopt) {
			return nil, &deviceapi.Error{Code: "unknown_method"}
		}
		if s.st.Dexopt.Running {
			s.st.Dexopt = deviceapi.DexoptState{Result: deviceapi.DexoptCancelled}
		}
		return s.st.Dexopt, nil
	}
	s.sockets["camera.feed"] = s.serveFeed
	s.sockets["audio"] = s.serveAudio
	s.sockets["microphone"] = s.serveMicrophone
}

// serveMicrophone counts the bytes of sound a client feeds, as the device plays them to the apps that record.
func (s *Server) serveMicrophone(c net.Conn) {
	r := bufio.NewReader(c)
	line, err := r.ReadBytes('\n')
	if err != nil {
		return
	}
	var h struct {
		Format   string `json:"format"`
		Rate     int    `json:"rate"`
		Channels int    `json:"channels"`
	}
	if json.Unmarshal(line, &h) != nil || h.Format != "s16le" || h.Rate != deviceapi.MicrophoneRate || h.Channels != 1 && h.Channels != 2 || !s.has(deviceapi.FeatureMicrophone) {
		_, _ = c.Write([]byte(`{"ok":false,"error":{"code":"bad_params"}}` + "\n"))
		return
	}
	if _, err := c.Write([]byte(`{"ok":true}` + "\n")); err != nil {
		return
	}
	buf := make([]byte, 32<<10)
	for {
		n, err := r.Read(buf)
		if n > 0 {
			s.Update(func(st *State) { st.MicrophoneBytes += n })
		}
		if err != nil {
			return
		}
	}
}

func (s *Server) has(feature string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Contains(s.st.Features, feature)
}

func (s *Server) serveFeed(c net.Conn) {
	r := bufio.NewReader(c)
	line, err := r.ReadBytes('\n')
	if err != nil {
		return
	}
	var h struct {
		Camera string `json:"camera"`
		Format string `json:"format"`
	}
	if json.Unmarshal(line, &h) != nil || !deviceapi.ValidCamera(h.Camera) || h.Format != "jpeg" {
		_, _ = c.Write([]byte(`{"ok":false,"error":{"code":"bad_params"}}` + "\n"))
		return
	}
	if _, err := c.Write([]byte(`{"ok":true}` + "\n")); err != nil {
		return
	}
	s.setCamera(h.Camera, "stream")
	defer s.setCamera(h.Camera, "none")
	for {
		var n [4]byte
		if _, err := io.ReadFull(r, n[:]); err != nil {
			return
		}
		size := binary.BigEndian.Uint32(n[:])
		if size == 0 || size > deviceapi.MaxCameraFrame {
			return
		}
		if _, err := io.CopyN(io.Discard, r, int64(size)); err != nil {
			return
		}
		s.Update(func(st *State) { st.FeedFrames++ })
	}
}
