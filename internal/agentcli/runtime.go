package agentcli

import (
	"context"
	"io"
	"net/netip"
)

type Role string

const (
	// RoleHome is the idle container that answers whether the owner is signed in.
	RoleHome    Role = "home"
	RoleRun     Role = "run"
	RoleInstall Role = "install"
	RoleSignIn  Role = "sign-in"
	// RoleShell is the container beside a run where the agent's commands run. It never has a sign-in.
	RoleShell Role = "shell"
)

// Container is one container of an agent. The runtime adds the hardening, the same for every agent.
type Container struct {
	Agent string
	Role  Role
	Name  string
	Image string
	User  string
	Cmd   []string
	Env   map[string]string
	// Program is the volume with the installed CLI, Home the one with its sign-in. Each is mounted at its path when set.
	Program, ProgramPath string
	ProgramWritable      bool
	Home, HomePath       string
	// Files are written to InputDir, readable and never writable for the agent.
	Files map[string][]byte
	// Dir is the working directory, /tmp when empty.
	Dir string
	// Workspace is a tar that fills WorkspaceDir before the start; nil leaves the folder out.
	Workspace []byte
	// Empty are folders with an empty volume each, which goes with the container.
	Empty []string
	// Owner is the uid:gid that owns WorkspaceDir itself and the folders of Empty before the start, root when left out.
	Owner string
	// After is called by Run with a tar of WorkspaceDir once the container has stopped, also when ctx ended it.
	After func(files io.Reader)
	// Input is the standard input of Run, when set.
	Input io.Reader
	// Stamp tells a container made from the same recipe and settings.
	Stamp string
}

// Exec is a command in a kept container. Its standard error is thrown away.
type Exec struct {
	User string
	Argv []string
}

type Runtime interface {
	// Addr makes the agents' network, joins the server to it and returns the server's address on it.
	Addr(ctx context.Context) (netip.Addr, error)
	// Keep starts a container that stays, replacing the one with its name.
	Keep(ctx context.Context, c Container) error
	// Stamp returns a container's stamp, and "" when there is none.
	Stamp(ctx context.Context, name string) (string, error)
	// Run starts a container, copies its standard output to out, and removes it when it ends or ctx does.
	Run(ctx context.Context, c Container, out io.Writer) (exit int, err error)
	// Exchange freezes a running container, gives swap a tar of WorkspaceDir and writes the tar it answers there.
	Exchange(ctx context.Context, name string, swap func(files io.Reader) ([]byte, error)) error
	// Exec runs a command in a kept container and returns only its exit code.
	Exec(ctx context.Context, name string, argv []string) (exit int, err error)
	// Output runs a command in a kept container and copies its standard output to out. The end of ctx or an error of out
	// ends the copying, not the command.
	Output(ctx context.Context, name string, x Exec, out io.Writer) (exit int, err error)
	// Fill unpacks a tar as root into a folder of a kept container.
	Fill(ctx context.Context, name, dir string, files io.Reader) error
	Remove(ctx context.Context, name string) error
	RemoveVolume(ctx context.Context, name string) error
	// Sweep removes the containers of the roles, or everything an agent ever had when there is no role.
	Sweep(ctx context.Context, roles ...Role) error
}
