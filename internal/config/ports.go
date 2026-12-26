package config

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"strconv"
	"strings"
)

const (
	// FirstAppPort to LastAppPort are the ports of server apps at the address of the panel, one for each app, the same
	// outside the server's container as in it.
	FirstAppPort = 8100
	LastAppPort  = 8163

	// AppPortsFile says what became of these ports. popcan-server writes it on the machine: "open", "closed", or "taken"
	// with the number that something else uses.
	AppPortsFile = "/etc/conf.d/popcan.app-ports"
)

// AppPorts is what the machine says about the ports of server apps. Taken is the number that keeps all of them shut.
type AppPorts struct {
	Open  bool
	Taken int
}

// ReadAppPorts answers open without a file: then no container stands between the server and its machine.
func ReadAppPorts(file string) AppPorts {
	f, err := os.Open(file)
	if errors.Is(err, fs.ErrNotExist) {
		return AppPorts{Open: true}
	}
	if err != nil {
		return AppPorts{}
	}
	defer func() { _ = f.Close() }()
	b, err := io.ReadAll(io.LimitReader(f, 64))
	if err != nil {
		return AppPorts{}
	}
	word, number, _ := strings.Cut(strings.TrimSpace(string(b)), " ")
	n, err := strconv.Atoi(number)
	switch {
	case word == "open" && number == "":
		return AppPorts{Open: true}
	case word == "taken" && err == nil && n >= FirstAppPort && n <= LastAppPort:
		return AppPorts{Taken: n}
	}
	return AppPorts{}
}
