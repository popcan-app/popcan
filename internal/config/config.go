package config

import (
	"errors"
	"fmt"
	"net"
	"path/filepath"
	"strconv"
	"strings"
)

const (
	EnvData   = "POPCAN_DATA"
	EnvListen = "POPCAN_LISTEN"
	// EnvAppLink says on, as without it, no-statistics, or off: then nothing is asked of popcan.app.
	EnvAppLink = "POPCAN_APP_LINK"

	DefaultData   = "/var/lib/popcan"
	DefaultListen = ":8080"

	// SettingsFile is what the installer and the owner set for the container.
	SettingsFile = "/etc/conf.d/popcan"
	// AddressFile holds the address and port the panel has in the home network. popcan-server writes it on the machine,
	// and popcan-addresses mends it when the router gave another one.
	AddressFile = "/etc/conf.d/popcan.address"
	// AddressesFile holds the addresses the machine has itself, one in a line. popcan-addresses writes it.
	AddressesFile = "/etc/conf.d/popcan.addresses"
)

var ErrInvalid = errors.New("config: invalid")

type Config struct {
	DataDir string
	Listen  string
	// AppLinkOff turns off all of popcan.app; the panel has no switch for it.
	AppLinkOff bool
	// StatisticsOff turns off statistics alone, over the owner's switch.
	StatisticsOff bool
}

// PagesListen is where published pages are served: the panel's address, one port up.
func (c Config) PagesListen() (string, error) { return c.above(1) }

// AppsListen is where the pages of server apps are served, one port above that.
func (c Config) AppsListen() (string, error) { return c.above(2) }

func (c Config) above(by int) (string, error) {
	host, port, err := net.SplitHostPort(c.Listen)
	if err != nil {
		return "", ErrInvalid
	}
	n, err := strconv.Atoi(port)
	if err != nil || n < 0 || n > 65535-by {
		return "", ErrInvalid
	}
	if n != 0 {
		n += by
	}
	return net.JoinHostPort(host, strconv.Itoa(n)), nil
}

func Load(getenv func(string) string) (Config, error) {
	c := Config{DataDir: DefaultData, Listen: DefaultListen}
	if v := strings.TrimSpace(getenv(EnvData)); v != "" {
		c.DataDir = v
	}
	if v := strings.TrimSpace(getenv(EnvListen)); v != "" {
		c.Listen = v
	}
	switch strings.TrimSpace(getenv(EnvAppLink)) {
	case "", "on":
	case "no-statistics":
		c.StatisticsOff = true
	case "off":
		c.AppLinkOff, c.StatisticsOff = true, true
	default:
		return Config{}, fmt.Errorf("%w: %s takes on, no-statistics or off", ErrInvalid, EnvAppLink)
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
