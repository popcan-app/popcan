package wire

import "slices"

const maxPackages = 500

type SystemDo string

const (
	SystemLook    SystemDo = "look"
	SystemUpdate  SystemDo = "update"
	SystemRestart SystemDo = "restart"
)

// System is what root of a machine says of its Alpine: what waits, what it does now and how the last wish ended.
type System struct {
	Alpine string `json:"alpine"`
	Kernel string `json:"kernel"`
	// Checked is when Alpine answered last, Failed when it did not since.
	Checked int64 `json:"checked"`
	Failed  int64 `json:"failed,omitempty"`
	// Restart is kernel when the running one has lost its modules, programs when some still run with replaced files.
	Restart  string          `json:"restart,omitempty"`
	Doing    string          `json:"doing,omitempty"`
	Did      SystemDo        `json:"did,omitempty"`
	Number   int64           `json:"number,omitempty"`
	Ended    string          `json:"ended,omitempty"`
	EndedAt  int64           `json:"endedAt,omitempty"`
	Back     string          `json:"back,omitempty"`
	BackAt   int64           `json:"backAt,omitempty"`
	Packages []SystemPackage `json:"packages"`
}

type SystemPackage struct {
	Name string `json:"name"`
	From string `json:"from"`
	To   string `json:"to"`
	// Origin is what the package is built from, the name Alpine lists closed holes under.
	Origin string `json:"origin"`
}

func (s *System) ok() bool {
	if s == nil {
		return true
	}
	for _, w := range []string{s.Alpine, s.Kernel, s.Restart, s.Doing, string(s.Did), s.Ended, s.Back} {
		if !word(w, 100) {
			return false
		}
	}
	return len(s.Packages) <= maxPackages && !slices.ContainsFunc(s.Packages, func(p SystemPackage) bool {
		return p.Name == "" || !word(p.Name, 100) || !word(p.From, 100) || !word(p.To, 100) || !word(p.Origin, 100)
	})
}

// SystemWish is a word for root and a number it does once.
type SystemWish struct {
	Do     SystemDo `json:"do"`
	Number int64    `json:"number"`
}

func (w SystemWish) Check() error {
	if w.Number <= 0 || w.Number >= 1e16 || !slices.Contains([]SystemDo{SystemLook, SystemUpdate, SystemRestart}, w.Do) {
		return ErrMessage
	}
	return nil
}
