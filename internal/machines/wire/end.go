package wire

import "net/netip"

// End is what a connection to a machine leads to: exactly one of the phone's sidecar, a port of an app, and a public address.
type End struct {
	Phone  bool
	App    AppPort
	Public netip.AddrPort
}

type AppPort struct {
	App, Service string
	Port         int
}

func (e End) Check() error {
	n := 0
	if e.Phone {
		n++
	}
	if a := e.App; a != (AppPort{}) {
		if a.App == "" || a.Service == "" || !word(a.App, 64) || !word(a.Service, 64) || a.Port < 1 || a.Port > 65535 {
			return ErrMessage
		}
		n++
	}
	if e.Public != (netip.AddrPort{}) {
		if !e.Public.IsValid() || e.Public.Port() == 0 || e.Public.Addr().Zone() != "" {
			return ErrMessage
		}
		n++
	}
	if n != 1 {
		return ErrMessage
	}
	return nil
}
