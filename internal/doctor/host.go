package doctor

import "os"

type hostProbe struct{}

func Host() Probe { return hostProbe{} }

func (hostProbe) Exists(p string) bool { _, err := os.Stat(p); return err == nil }

func (hostProbe) ReadFile(p string) ([]byte, error) { return os.ReadFile(p) }
