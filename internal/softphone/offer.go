package softphone

import (
	"strconv"
	"strings"

	"github.com/pion/webrtc/v4"

	"github.com/popcan-app/popcan/internal/voice"
)

const (
	MaxOfferSize = 64 << 10
	maxMedia     = 16
	maxFormats   = 64
)

func inspectOffer(offer string, prefer voice.Codec) (voice.Codec, error) {
	if offer == "" || len(offer) > MaxOfferSize {
		return "", voice.ErrInvalid
	}
	desc := webrtc.SessionDescription{Type: webrtc.SDPTypeOffer, SDP: offer}
	sd, err := desc.Unmarshal()
	if err != nil || sd == nil {
		return "", voice.ErrInvalid
	}
	if len(sd.MediaDescriptions) > maxMedia {
		return "", voice.ErrInvalid
	}
	var offered map[voice.Codec]bool
	audio := 0
	for _, md := range sd.MediaDescriptions {
		if md == nil || md.MediaName.Media != "audio" || md.MediaName.Port.Value == 0 {
			continue
		}
		audio++
		if audio > 1 {
			return "", voice.ErrInvalid
		}
		if len(md.MediaName.Formats) > maxFormats || len(md.Attributes) > 4*maxFormats+64 {
			return "", voice.ErrInvalid
		}
		names := map[string]string{}
		for _, a := range md.Attributes {
			if a.Key != "rtpmap" {
				continue
			}
			if pt, name, ok := parseRtpmap(a.Value); ok {
				names[pt] = name
			}
		}
		offered = map[voice.Codec]bool{}
		for _, f := range md.MediaName.Formats {
			name, ok := names[f]
			if !ok {
				switch f {
				case "0":
					name = "PCMU/8000"
				case "8":
					name = "PCMA/8000"
				}
			}
			switch strings.ToUpper(name) {
			case "PCMU/8000", "PCMU/8000/1":
				offered[voice.PCMU] = true
			case "PCMA/8000", "PCMA/8000/1":
				offered[voice.PCMA] = true
			}
		}
	}
	if audio == 0 {
		return "", voice.ErrCodec
	}
	if prefer != voice.PCMA {
		prefer = voice.PCMU
	}
	other := voice.PCMA
	if prefer == voice.PCMA {
		other = voice.PCMU
	}
	switch {
	case offered[prefer]:
		return prefer, nil
	case offered[other]:
		return other, nil
	}
	return "", voice.ErrCodec
}

func parseRtpmap(v string) (string, string, bool) {
	pt, name, ok := strings.Cut(strings.TrimSpace(v), " ")
	if !ok {
		return "", "", false
	}
	n, err := strconv.Atoi(pt)
	if err != nil || n < 0 || n > 127 {
		return "", "", false
	}
	return strconv.Itoa(n), strings.TrimSpace(name), true
}
