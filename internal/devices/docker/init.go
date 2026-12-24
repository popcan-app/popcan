package docker

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strings"
)

// LacksInit says that the engine is a Podman without the program it runs as init in agents' and runners' containers.
// Podman tells only when a container is created, and looks for the program before it looks at the name: with the name of
// the server's own container it always refuses, so nothing is made. self is that container; outside one nothing is asked.
func LacksInit(ctx context.Context, socket, self string) bool {
	e := newEngine(socket)
	if self == "" {
		return false
	}
	if _, err := e.base(ctx); err != nil || e.libpod == "" {
		return false
	}
	var own containerInfo
	if e.do(ctx, http.MethodGet, "/containers/"+url.PathEscape(self)+"/json", nil, nil, &own) != nil || own.Name == "" {
		return false
	}
	var made struct {
		ID string `json:"Id"`
	}
	err := e.do(ctx, http.MethodPost, "/containers/create", url.Values{"name": {strings.TrimPrefix(own.Name, "/")}},
		containerConfig{Image: own.ImageID, HostConfig: hostConfig{Init: true}}, &made)
	if err == nil && made.ID != "" {
		_ = e.do(context.WithoutCancel(ctx), http.MethodDelete, "/containers/"+url.PathEscape(made.ID), url.Values{"force": {"1"}, "v": {"1"}}, nil, nil)
	}
	var ee *engineError
	return errors.As(err, &ee) && strings.Contains(ee.message, "lookup init binary")
}

// KeepsProcesses says that the engine is a Podman that runs crun on a host with AppArmor. Debian's and Ubuntu's profile of
// crun keeps the processes of a container from ending each other (DECISIONS 240).
func KeepsProcesses(ctx context.Context, socket string) bool {
	e := newEngine(socket)
	if _, err := e.base(ctx); err != nil || e.libpod == "" {
		return false
	}
	var info struct {
		DefaultRuntime  string
		SecurityOptions []string
	}
	return e.do(ctx, http.MethodGet, "/info", nil, nil, &info) == nil && info.DefaultRuntime == "crun" && slices.Contains(info.SecurityOptions, "name=apparmor")
}
