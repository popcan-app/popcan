package own

import (
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/objects"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

const (
	// What is the first half of the name of the app behind a storage on a server.
	What = "storage"
	// Image is versitygw as its makers released it, for amd64 and arm64. A new one comes with a release of Popcan.
	Image = "ghcr.io/versity/versitygw:v1.12.0@sha256:6c597c8e9f7aa4ea25ebc1c414349949d1b385a08eac84705e1ec2a876bb8158"

	// Service and Port are where the program listens inside, Address is what its clients sign for.
	Service = "web"
	Port    = 7070
	Address = "http://web:7070"

	// AccessKey opens everything of one storage and nothing elsewhere. SecretRef is where its other half belongs.
	AccessKey = "popcan"
	SecretRef = "root"

	// Floor is what has to stay free on the disk a server starts from: below it nothing more is written. FloorOf is that of
	// any disk.
	Floor = 5 << 30

	memory = 1 << 30
	soft   = 512 << 20
	folder = "data"
)

// FloorOf is twice as much on every other disk, whose file system needs room even to delete.
func FloorOf(disk string) int64 {
	if disk == "" {
		return Floor
	}
	return 2 * Floor
}

// App is the name of the app behind a storage. It never goes through the manager of the apps, so it is in no list.
func App(storage string) string {
	return spec.HiddenApp(What, strings.TrimPrefix(storage, objects.StoragePrefix))
}

// Folder is where the files of a bucket lie in the folder of that app.
func Folder(bucket string) string { return folder + "/" + bucket }

// Plan is what runs for a storage.
func Plan(s objects.Storage) (spec.Plan, error) { return PlanOf(s, Image) }

// PlanOf is Plan with the image of an earlier release.
func PlanOf(s objects.Storage, image string) (spec.Plan, error) {
	name, digest, ok := strings.Cut(image, "@")
	at := strings.LastIndex(name, ":")
	if !ok || at < 0 || s.Kind != objects.Own {
		return spec.Plan{}, objects.ErrInvalid
	}
	p := spec.Plan{
		App: App(s.ID), Title: "Storage", Order: []string{Service},
		Services: []spec.Service{{
			Name: Service, Image: spec.Image{Source: name[:at], Tag: name[at+1:], Digest: digest}, User: "0:0",
			Entrypoint: []spec.Text{spec.Plain("/usr/local/bin/versitygw")},
			Command:    texts("--port", ":7070", "--region", objects.Region, "posix", "--fsync", "/"+folder),
			Env: []spec.Var{
				{Name: "ROOT_ACCESS_KEY", Value: spec.Plain(AccessKey)},
				{Name: "ROOT_SECRET_KEY", Value: spec.Text{{Secret: SecretRef}}},
			},
			Mounts:  []spec.Mount{{Kind: spec.FromOwn, Name: folder, Target: "/" + folder}},
			Restart: spec.Restart{When: spec.RestartUnasked},
			Limits:  spec.Limits{Memory: memory, MemoryAndSwap: memory, MemoryFrom: spec.MemoryLimit, Soft: soft, Processes: 1024},
			Stop:    spec.Stop{Grace: 30 * time.Second}, ReadOnly: true, Locked: true, DropCaps: []string{"ALL"},
		}},
		Folders: []spec.Folder{{Kind: spec.Own, Name: folder, User: "0:0", From: Service}},
		Secrets: []spec.Secret{{Name: SecretRef, Ref: SecretRef, Make: spec.MakeKey}},
		Network: spec.Network{Exit: spec.NoExit},
		Web:     &spec.Web{Service: Service, Port: Port, Path: "/", SignIn: spec.SignInApp},
	}
	return p, spec.Check(p)
}

func texts(words ...string) []spec.Text {
	out := []spec.Text{}
	for _, w := range words {
		out = append(out, spec.Plain(w))
	}
	return out
}
