package config

import (
	"errors"
	"net"
	"path/filepath"
	"strings"
)

const (
	EnvData   = "POPCAN_DATA"
	EnvListen = "POPCAN_LISTEN"

	DefaultData   = "/var/lib/popcan"
	DefaultListen = ":8080"
)

var ErrInvalid = errors.New("config: invalid")

type Config struct {
	DataDir      string
	Listen       string
	ScriptWorker []string
	ScriptEnv    []string
}

func Load(getenv func(string) string) (Config, error) {
	c := Config{DataDir: DefaultData, Listen: DefaultListen}
	if v := strings.TrimSpace(getenv(EnvData)); v != "" {
		c.DataDir = v
	}
	if v := strings.TrimSpace(getenv(EnvListen)); v != "" {
		c.Listen = v
	}
	if !filepath.IsAbs(c.DataDir) {
		abs, err := filepath.Abs(c.DataDir)
		if err != nil {
			return Config{}, ErrInvalid
		}
		c.DataDir = abs
	}
	if _, _, err := net.SplitHostPort(c.Listen); err != nil {
		return Config{}, ErrInvalid
	}
	return c, nil
}

func (c Config) DatabasePath() string { return filepath.Join(c.DataDir, "popcan.db") }

func (c Config) Path(parts ...string) string {
	return filepath.Join(append([]string{c.DataDir}, parts...)...)
}
