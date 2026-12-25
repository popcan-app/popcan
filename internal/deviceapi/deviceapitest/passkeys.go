package deviceapitest

import (
	"encoding/base64"
	"encoding/json"
	"slices"

	"github.com/popcan-app/popcan/internal/deviceapi"
)

const maxItems = 500

func b64url(s string) bool {
	_, err := base64.RawURLEncoding.DecodeString(s)
	return s != "" && err == nil
}

func (s *Server) passkeys() {
	s.handlers["passkeys.sync"] = func(c *Call) (any, error) {
		var p struct {
			Passkeys []struct {
				deviceapi.Passkey
				Users json.RawMessage `json:"users"`
			} `json:"passkeys"`
		}
		if err := decode(c, &p); err != nil || p.Passkeys == nil || len(p.Passkeys) > maxItems {
			return nil, bad()
		}
		out := make([]deviceapi.Passkey, 0, len(p.Passkeys))
		for _, k := range p.Passkeys {
			if !b64url(k.ID) || !b64url(k.UserHandle) || k.RPID == "" {
				return nil, bad()
			}
			if k.Users != nil {
				if json.Unmarshal(k.Users, &k.Passkey.Users) != nil || k.Passkey.Users == nil || len(k.Passkey.Users) > maxItems ||
					slices.ContainsFunc(k.Passkey.Users, func(u int) bool { return !deviceapi.ValidProfileUser(u) }) {
					return nil, bad()
				}
			}
			out = append(out, k.Passkey)
		}
		s.Update(func(st *State) { st.Passkeys = out })
		return map[string]int{"count": len(out)}, nil
	}
	s.handlers["passkeys.list"] = func(*Call) (any, error) {
		s.mu.Lock()
		defer s.mu.Unlock()
		return deviceapi.Passkeys{Passkeys: append([]deviceapi.Passkey{}, s.st.Passkeys...)}, nil
	}
	s.handlers["passkey.respond"] = func(c *Call) (any, error) {
		if c.As == "agent" {
			return nil, &deviceapi.Error{Code: "rejected"}
		}
		var p deviceapi.PasskeyResponse
		if err := decode(c, &p); err != nil || p.RequestID == "" {
			return nil, bad()
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		if !s.passkeyAsks[p.RequestID] {
			return nil, &deviceapi.Error{Code: "nothing_pending"}
		}
		delete(s.passkeyAsks, p.RequestID)
		return map[string]bool{"answered": true}, nil
	}
}

// OfferedPasskeys are the passkeys of a site in the sheet of an app of an Android user.
func (s *Server) OfferedPasskeys(rpID string, user int) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	for _, k := range s.st.Passkeys {
		if k.RPID == rpID && (k.Users == nil || slices.Contains(k.Users, user)) {
			out = append(out, k.ID)
		}
	}
	return out
}

// AskPasskey is an app that asks for a passkey or a new one: the event goes out and its request waits for an answer.
func (s *Server) AskPasskey(event, requestID string, data map[string]any) {
	s.mu.Lock()
	if s.passkeyAsks == nil {
		s.passkeyAsks = map[string]bool{}
	}
	s.passkeyAsks[requestID] = true
	s.mu.Unlock()
	data["requestId"] = requestID
	s.Emit(event, data)
}

// EndPasskey is the app that asked going away: nobody waits any more, and the phone says so when it notices.
func (s *Server) EndPasskey(requestID string, say bool) {
	s.mu.Lock()
	delete(s.passkeyAsks, requestID)
	s.mu.Unlock()
	if say {
		s.Emit("passkey.cancel", map[string]string{"requestId": requestID})
	}
}
