package devices

import (
	"maps"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	MaxName          = 64
	MaxIdentityValue = 128
	MinTokenLen      = 32
)

type identityKind int

const (
	freeText identityKind = iota
	codename
	mac
)

var identityKeys = map[string]identityKind{
	"manufacturer": freeText, "brand": codename, "model": freeText, "device": codename, "product": codename,
	"board": codename, "device_name": freeText, "build_id": codename, "incremental": codename,
	"build_type": codename, "build_tags": codename, "build_user": codename, "build_host": codename,
	"fingerprint": freeText, "serial": codename, "wifi_mac": mac, "bt_mac": mac, "wifi_ssid": freeText,
}

func IdentityKeys() []string { return slices.Sorted(maps.Keys(identityKeys)) }

func ValidID(id string) bool {
	if len(id) < 2 || len(id) > 32 || id[0] < 'a' || id[0] > 'z' {
		return false
	}
	for i := range len(id) {
		c := id[i]
		if (c < 'a' || c > 'z') && (c < '0' || c > '9') {
			return false
		}
	}
	return true
}

func ValidName(name string) bool {
	if strings.TrimSpace(name) == "" || utf8.RuneCountInString(name) > MaxName || !utf8.ValidString(name) {
		return false
	}
	for _, r := range name {
		if unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r) {
			return false
		}
	}
	return true
}

func ValidKind(k Kind) bool { return k == Phone || k == Tablet }

func (r Resources) Valid() bool {
	return r.CPUMillis >= 0 && r.CPUMillis <= 256000 && r.MemoryMiB >= 0 && r.MemoryMiB <= 1<<20 && (r.MemoryMiB == 0 || r.MemoryMiB >= 1024)
}

func ValidIdentity(id map[string]string) bool {
	if len(id) > len(identityKeys) {
		return false
	}
	for k, v := range id {
		kind, ok := identityKeys[k]
		if !ok || v == "" || len(v) > MaxIdentityValue || !utf8.ValidString(v) {
			return false
		}
		switch kind {
		case codename:
			for i := range len(v) {
				c := v[i]
				if (c < 'a' || c > 'z') && (c < 'A' || c > 'Z') && (c < '0' || c > '9') && c != '.' && c != '_' && c != '-' {
					return false
				}
			}
		case mac:
			if !validMAC(v) {
				return false
			}
		default:
			for _, r := range v {
				if unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r) {
					return false
				}
			}
		}
	}
	return true
}

func validMAC(v string) bool {
	if len(v) != 17 {
		return false
	}
	for i := range len(v) {
		c := v[i]
		if i%3 == 2 {
			if c != ':' {
				return false
			}
			continue
		}
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') && (c < 'A' || c > 'F') {
			return false
		}
	}
	return true
}

func IdentityEnv(id map[string]string) []string {
	out := make([]string, 0, len(id))
	for _, k := range slices.Sorted(maps.Keys(id)) {
		out = append(out, "POPCAN_"+strings.ToUpper(k)+"="+id[k])
	}
	return out
}

func (s Spec) Validate() error {
	if !ValidID(s.ID) || !ValidName(s.Name) || !ValidKind(s.Kind) || !s.Resources.Valid() || !ValidIdentity(s.Identity) || len(s.SidecarToken) < MinTokenLen {
		return ErrInvalid
	}
	return nil
}

func ValidSnapshotName(name string) bool { return ValidName(name) }
