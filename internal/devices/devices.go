package devices

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"time"
)

type Kind string

const (
	Phone  Kind = "phone"
	Tablet Kind = "tablet"
)

type State string

const (
	Stopped  State = "stopped"
	Starting State = "starting"
	Running  State = "running"
	Failed   State = "failed"
	Missing  State = "missing"
)

var (
	ErrNotFound    = errors.New("devices: not found")
	ErrExists      = errors.New("devices: already exists")
	ErrInvalid     = errors.New("devices: invalid spec")
	ErrState       = errors.New("devices: not allowed in this state")
	ErrUnavailable = errors.New("devices: provider unavailable")
	ErrLimit       = errors.New("devices: limit reached")
	// ErrUnfinished is data a copy from another machine did not finish. Nothing starts on it, copies it or takes it for a phone.
	ErrUnfinished = errors.New("devices: this is a copy that was not finished")
	// ErrDownload is an ErrUnavailable: the image did not arrive.
	ErrDownload = fmt.Errorf("%w: the image did not arrive", ErrUnavailable)
	// ErrUnsigned is an ErrUnavailable: nobody of Popcan built the image, so it was not fetched.
	ErrUnsigned = fmt.Errorf("%w: the signature of the image does not fit", ErrUnavailable)
	// ErrDiskFull is an ErrUnavailable: the engine had no space for an image.
	ErrDiskFull = fmt.Errorf("%w: no space for the image", ErrUnavailable)
	// ErrHost is an ErrUnavailable: the host lacks the binder devices a phone needs.
	ErrHost = fmt.Errorf("%w: the host has no binder devices for a phone", ErrUnavailable)
)

type Resources struct {
	CPUMillis int `json:"cpuMillis" minimum:"0" maximum:"256000"`
	MemoryMiB int `json:"memoryMiB" minimum:"0" maximum:"1048576"`
}

type Spec struct {
	ID           string
	Name         string
	Kind         Kind
	Resources    Resources
	Identity     map[string]string
	SidecarToken string
	// DataID is the name of data from elsewhere the device is made for: data here has to have it, and data yet to come
	// gets it. Empty keeps what is here, whatever its name, and gives new data a new one.
	DataID string
}

type Device struct {
	ID        string
	Name      string
	Kind      Kind
	State     State
	Resources Resources
	Identity  map[string]string
	Image     string
	ImageID   string
	Endpoint  string
	Created   time.Time
}

type Snapshot struct {
	ID       string
	DeviceID string
	Name     string
	Created  time.Time
	// Size is known only right after the copy, and then only when the copier told it; 0 otherwise.
	Size int64
	// Peer is the uid of the helper app in the copied data, as the server knew it; nil when it did not.
	Peer *uint32
}

type Event struct {
	DeviceID string
	State    State
}

type Provider interface {
	Create(ctx context.Context, spec Spec) (Device, error)
	Get(ctx context.Context, id string) (Device, error)
	List(ctx context.Context) ([]Device, error)
	Start(ctx context.Context, id string) error
	Stop(ctx context.Context, id string) error
	Delete(ctx context.Context, id string) error
	Update(ctx context.Context, id string, r Resources) error
	// DataID names the device's data. It stays while the data does, whatever happens to the containers, and nothing in
	// the device can change it. Data from before there were names has none.
	DataID(ctx context.Context, id string) (string, error)
	CreateSnapshot(ctx context.Context, id, name string, peer *uint32) (Snapshot, error)
	ListSnapshots(ctx context.Context, id string) ([]Snapshot, error)
	RestoreSnapshot(ctx context.Context, id, snapshot string) error
	DeleteSnapshot(ctx context.Context, id, snapshot string) error
	Events(ctx context.Context) (<-chan Event, error)
}

// VolumeKeeper gives the volumes with a device's data to whoever reads or fills them in place of the provider.
type VolumeKeeper interface {
	// DataVolume is empty where the data can be read only through a snapshot of it.
	DataVolume(id string) string
	SnapshotVolume(id, snapshot string) string
	// EmptySnapshot makes a snapshot with nothing in it, for data that comes from elsewhere.
	EmptySnapshot(ctx context.Context, id, name string, peer *uint32) (Snapshot, error)
}

type ImageChange struct {
	From    string
	To      string
	Changed bool
}

type ImageUpdater interface {
	// UpdateImage puts a stopped device on an image that is here, the configured one when ref is empty. It downloads nothing.
	UpdateImage(ctx context.Context, id, ref string) (ImageChange, error)
	// PullImage downloads the configured image and says whether it differs from the device's, touching no container.
	PullImage(ctx context.Context, id string, said func(Fetched)) (ImageChange, error)
}

// Fetched is how far a download is. Total is the size of the parts the engine has named so far, so it can grow.
// Unpacking says that all of them are here and the engine writes them out, which can take a minute without news.
type Fetched struct {
	Bytes     int64
	Total     int64
	Unpacking bool
}

// ImageFetcher downloads the configured image before the phone is made.
type ImageFetcher interface {
	HasImage(ctx context.Context) (bool, error)
	// FetchImage answers ErrHost without a download on a host where no phone can run.
	FetchImage(ctx context.Context, said func(Fetched)) error
}

type ImageRemover interface {
	RemoveImage(ctx context.Context, ref string) error
}

type SidecarUpdater interface {
	PullSidecar(ctx context.Context) error
	UpdateSidecar(ctx context.Context, id string) (bool, error)
}

// TokenWriter puts the token the server knows into a stopped device's sidecar, which reads it when it starts.
type TokenWriter interface {
	WriteToken(ctx context.Context, id, token string) error
}

// StaleReader tells whether a running device was made for another boot of the host and cannot work until it is started again.
type StaleReader interface {
	Stale(ctx context.Context, id string) (bool, error)
}

// MaxFaultLines is how many of its last lines a Fault holds.
const MaxFaultLines = 20

// Fault is what the engine knows of a device that did not come up. Refused is why the engine did not start it.
type Fault struct {
	Running bool
	Exit    int
	Memory  bool
	Refused string
	Lines   []string
}

// FaultReader tells how a device ended. The lines are the device's own words: capped and cleaned, for display only.
type FaultReader interface {
	Fault(ctx context.Context, id string) (Fault, error)
}

// Own is what the engine knows of the container this server itself runs in.
type Own struct {
	// Restarts says that the engine starts the container again when the server ends.
	Restarts bool
	// HostNetwork says that the server listens on the host itself. Else Ports are the host's addresses of its TCP ports.
	HostNetwork bool
	Ports       map[int][]netip.AddrPort
}

// OwnReader answers ErrNotFound for a server that runs in no container.
type OwnReader interface {
	Own(ctx context.Context) (Own, error)
}

type StorageReader interface {
	DataUsage(ctx context.Context, id string) (int64, error)
}

// Reacher makes sure that the server is on the network of its devices, before it connects to one.
type Reacher interface {
	Reach(ctx context.Context) error
}

type ImageRole string

const (
	ImageDevice ImageRole = "device"
	ImageServer ImageRole = "server"
	ImageAgents ImageRole = "agents"
)

var ImageRoles = []ImageRole{ImageDevice, ImageServer, ImageAgents}

type DeviceDisk struct {
	ID         string
	Data       int64
	Snapshots  int64
	Containers int64
}

type ImageDisk struct {
	Role  ImageRole
	Bytes int64
}

type DiskUsage struct {
	Devices     []DeviceDisk
	MoreDevices int
	MoreBytes   int64
	Images      []ImageDisk
	Agents      int64
	// Backups is what the backups keep outside the data folder.
	Backups int64
}

type DiskReader interface {
	DiskUsage(ctx context.Context, keep string) (DiskUsage, error)
}
