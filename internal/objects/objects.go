// Package objects is the contract of the storages, buckets and keys that apps keep their files with.
package objects

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"time"

	"github.com/popcan-app/popcan/internal/backup/engine"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

// Built says that the parts behind this contract work. The panel shows no section while it is false.
const Built = true

const (
	StoragePrefix = "sto_"
	MovePrefix    = "mov_"
	TrialPrefix   = "try_"
	KeyPrefix     = "PC"

	// Region is the one every app is told.
	Region = "us-east-1"
	// Mark is what a move leaves on the side it left, with the id of the bucket's move behind it.
	Mark = "popcan-moved-"
	// TryFolder is the only folder a test of a storage writes below, with random letters behind it.
	TryFolder = "popcan-test-"
)

var (
	ErrNotBuilt = errors.New("objects: not built yet")
	ErrNotFound = errors.New("objects: no such storage, bucket, file, upload or move")
	ErrInvalid  = errors.New("objects: this cannot be used")
	// ErrExists: the name is taken.
	ErrExists = errors.New("objects: the name is taken")
	// ErrCondition: a condition of the write does not hold, so nothing was written.
	ErrCondition = errors.New("objects: the condition does not hold")
	// ErrUnsupported: the storage cannot do this, or did not pass the test for it.
	ErrUnsupported = errors.New("objects: the storage cannot do this")
	// ErrDenied: the key is unknown there or lacks the right.
	ErrDenied = errors.New("objects: the storage refuses the key")
	// ErrClock: the clocks are too far apart, so every signature is refused.
	ErrClock = errors.New("objects: the clocks of the server and the storage differ too much")
	// ErrAway: the storage was not reached, so nothing happened there.
	ErrAway = errors.New("objects: the storage does not answer")
	// ErrDiskAway: the disk of an own storage, or the one chosen for it, is not connected.
	ErrDiskAway = errors.New("objects: the disk is not connected")
	// ErrUnclear: the storage did not answer after it was asked. What was asked for may still happen.
	ErrUnclear = errors.New("objects: the storage gave no answer, so it may have happened or not")
	// ErrSlow: a write waited too long, or a hold was not granted in time.
	ErrSlow = errors.New("objects: too much is going on; try again")
	// ErrFull: the limit of the bucket or the floor of the disk.
	ErrFull = errors.New("objects: there is no room")
	// ErrClosed: the bucket is closed, or takes no writes for now.
	ErrClosed = errors.New("objects: the bucket is closed")
	// ErrChanged: a bucket is no longer where the caller saw it.
	ErrChanged = errors.New("objects: it changed meanwhile")
	// ErrInUse: buckets or old files are still in the storage, or an app still uses the bucket.
	ErrInUse = errors.New("objects: it is still in use")
	// ErrState: not possible in the state it is in.
	ErrState = errors.New("objects: not possible in this state")
	// ErrStorage: any other refusal of a storage. Its own words are in the log alone.
	ErrStorage = errors.New("objects: the storage refused")
)

// Secret never prints itself.
type Secret = engine.Secret

func NewSecret(text string) Secret { return engine.NewSecret(text) }

type Kind string

const (
	Own     Kind = "own"
	Outside Kind = "outside"
)

type Storage struct {
	ID   string
	Name string
	Kind Kind
	// Machine is the one of an own storage, empty for the main one. Disk is the seat of its
	// hidden app, empty for the disk the server starts from.
	Machine string
	Disk    string
	// Provider, Address, Region and AccessKey are those of an outside storage.
	Provider  string
	Address   string
	Region    string
	AccessKey string
	Secret    Secret `json:"-"`
	// Only is the one bucket the key opens, or empty.
	Only string
	Can  Can
}

type Answer string

const (
	Yes     Answer = "yes"
	No      Answer = "no"
	Unknown Answer = "unknown"
)

// Can is what the last test of a storage said. The gate refuses what is not a Yes, it never imitates it.
type Can struct {
	ListBuckets Answer `json:"listBuckets" enum:"yes,no,unknown"`
	MakeBuckets Answer `json:"makeBuckets" enum:"yes,no,unknown"`
	IfNoneMatch Answer `json:"ifNoneMatch" enum:"yes,no,unknown"`
	IfMatch     Answer `json:"ifMatch" enum:"yes,no,unknown"`
	Parts       Answer `json:"parts" enum:"yes,no,unknown"`
	CopyParts   Answer `json:"copyParts" enum:"yes,no,unknown"`
	Tags        Answer `json:"tags" enum:"yes,no,unknown"`
	RefusesHalf Answer `json:"refusesHalf" enum:"yes,no,unknown"`
	Tried       int64  `json:"tried" doc:"When, in Unix seconds"`
}

// Side is where the files of a bucket lie. Bucket is the real name there, Gen grows with every switch.
type Side struct {
	Storage string
	Bucket  string
	Gen     int64
}

// Why a bucket is closed: neither reads nor writes. After a restore on another server every bucket is ClosedUnseen until
// somebody looked for Mark in it, and ClosedMoved when it is there: then the owner says what holds.
const (
	ClosedUnseen = "unseen"
	ClosedMoved  = "moved"
	ClosedGone   = "gone"
	ClosedMaking = "making"
)

type Bucket struct {
	// Name is what apps and people call it.
	Name string
	// App is the id of the app, not its name, or empty. Slot is the name in x-popcan.storage.
	App  string
	Slot string
	At   Side
	Most int64
	// Public are folders everybody reads, "" is all of it.
	Public  []string
	Origins []string
	// Full takes no writes: its limit or the floor of the disk is reached.
	Full   bool
	Closed string
	// Moving is a move or its 7 days: no write before a Watch is there.
	Moving bool
	// Asked says that it once got a write with a condition.
	Asked bool
}

// Right opens a bucket or a folder of it. A folder ends with a slash.
type Right struct {
	Bucket string
	Folder string
	Write  bool
}

type KeyKind string

const (
	KeyApp     KeyKind = "app"
	KeyProgram KeyKind = "program"
	KeyPerson  KeyKind = "person"
	KeyLink    KeyKind = "link"
)

type Key struct {
	// ID is the public half.
	ID     string
	Secret Secret `json:"-"`
	Kind   KeyKind
	App    string
	Rights []Right
	Ends   int64
}

// Table is what the gate knows. It answers from memory.
type Table interface {
	Key(id string) (Key, bool)
	Bucket(name string) (Bucket, bool)
	Used(key string, from netip.Addr)
	Wrote(bucket string, bytes int64, conditional bool)
}

// Dialer opens a connection to a storage: plain HTTP over the pipe or the tunnel for an own one, TCP for an outside one,
// where TLS is the client's.
type Dialer interface {
	Dial(ctx context.Context, storage string) (net.Conn, error)
}

type Storages interface {
	Storage(id string) (Storage, bool)
}

// From is what a listener knows of a request. App is set by the pipe, else empty. Hosts are all addresses of ours a
// signature may be made for.
type From struct {
	App     string
	Outside bool
	Hosts   []string
}

type Gate interface {
	Serve(from From, w http.ResponseWriter, r *http.Request)
	// Watch tells j every name a write touches, before and after it, until stop.
	Watch(bucket string, j Journal) (stop func())
	// Busy are running single writes, and uploads in parts active in the last 10 minutes.
	Busy(bucket string) (writes, uploads int)
	// Hold lets no new write begin and answers when the running ones have ended. After most it fails with ErrSlow and lets go.
	Hold(ctx context.Context, bucket string, most time.Duration) (Held, error)
	// Inside is the way of the panel and of cleaning: names of ours, with limits, Hold and Watch as for an app.
	Inside() Client
}

// Held ends by Switch or Release alone, never by time. A write that waits longer than most gets 503.
type Held interface {
	// Switch runs commit while nothing writes, then reads the table anew. While nobody can tell what commit did, writes stay
	// refused.
	Switch(ctx context.Context, commit func(context.Context) error) error
	Release()
}

type Journal interface {
	Begin(key string)
	// End says with clear whether the storage answered. Without an answer the write may still happen.
	End(key string, clear bool)
}

// Object is a file of a bucket. List fills only Key, Size, ETag and Changed.
type Object struct {
	Key     string
	Size    int64
	ETag    string
	Changed time.Time
	Type    string
	// Headers are Cache-Control, Content-Disposition, Content-Encoding, Content-Language and Expires, by those names.
	Headers map[string]string
	// Meta is the app's own, without x-amz-meta-, in small letters.
	Meta map[string]string
	// Tags are written by Put and Upload. Only Client.Tags reads them.
	Tags map[string]string
	// Class is the storage class where it is not the usual one, Cold one that has to be fetched back before it is read.
	Class string
	Cold  bool
}

// Page is a part of a list. Next is empty at its end.
type Page struct {
	Objects []Object
	Folders []string
	Next    string
}

// Range is a part of a file. A Length of 0 goes to the end, so the zero value is all of it.
type Range struct {
	From   int64
	Length int64
}

// Condition of a write: IfMatch holds while the file has this fingerprint, IfNone while there is no file.
type Condition struct {
	IfMatch string
	IfNone  bool
}

// Upload is one in parts. ID is the storage's own, or that of the gate for Gate.Inside.
type Upload struct {
	Bucket string
	Key    string
	ID     string
	Began  time.Time
}

type Part struct {
	Number int
	Size   int64
	ETag   string
}

// Keeps is what a bucket keeps besides its files. Older is how many old versions there are, and -1 when nobody counted.
type Keeps struct {
	Versions bool
	Locked   bool
	Older    int64
}

// Client is an S3 client. One of Clients asks the storage itself, past Hold and Watch: only for the move, tests, sizes and
// health. Errors are those of this package.
type Client interface {
	List(ctx context.Context, bucket, prefix, delimiter, next string, most int) (Page, error)
	Head(ctx context.Context, bucket, key string) (Object, error)
	Get(ctx context.Context, bucket, key string, r Range) (io.ReadCloser, Object, error)
	// Put sends exactly size bytes. A body that ends before leaves what was there as it was.
	Put(ctx context.Context, bucket, key string, body io.Reader, size int64, o Object, c Condition) (etag string, err error)
	Delete(ctx context.Context, bucket string, keys []string) (failed []string, err error)
	Tags(ctx context.Context, bucket, key string) (map[string]string, error)

	Upload(ctx context.Context, bucket, key string, o Object) (Upload, error)
	Uploads(ctx context.Context, bucket string) ([]Upload, error)
	PutPart(ctx context.Context, u Upload, number int, body io.Reader, size int64) (Part, error)
	// CopyPart takes a part from a file of the same storage.
	CopyPart(ctx context.Context, u Upload, number int, bucket, key string, r Range) (Part, error)
	Parts(ctx context.Context, u Upload) ([]Part, error)
	// Complete answers only when the file is there with the fingerprint it names.
	Complete(ctx context.Context, u Upload, parts []Part, c Condition) (etag string, err error)
	Abort(ctx context.Context, u Upload) error

	MakeBucket(ctx context.Context, bucket string) error
	RemoveBucket(ctx context.Context, bucket string) error
	Buckets(ctx context.Context) ([]string, error)
	Keeps(ctx context.Context, bucket string) (Keeps, error)
	// Clock is what the storage last said the time is, zero before its first answer.
	Clock() time.Time
}

type Clients interface {
	Client(ctx context.Context, storage string) (Client, error)
}

// Desk changes what the table shows. Everything is committed and flushed to the disk before it answers.
type Desk interface {
	Buckets(ctx context.Context) ([]Bucket, error)
	Make(ctx context.Context, b Bucket) (Bucket, error)
	Remove(ctx context.Context, name string, files bool) error
	Give(ctx context.Context, k Key) (Key, error)
	Take(ctx context.Context, key string) error
	// Claim keeps every other real bucket from being chosen until done is called.
	Claim(ctx context.Context) (done func(), err error)
	// Switch points a bucket to another side if it is still at from, in one transaction with what also does.
	Switch(ctx context.Context, bucket string, from, to Side, also func(tx *sql.Tx) error) error
}

// Values are what an app gets. Buckets are names by slot.
type Values struct {
	Address string
	Host    string
	Port    string
	Region  string
	Key     string
	Browser string
	Secret  Secret
	Buckets map[string]string
}

// Given are the values by the names of the variables of a compose file, for run.Slot.Given.
func (v Values) Given() map[string]string {
	out := map[string]string{
		"PopcanS3Address": v.Address, "PopcanS3Host": v.Host, "PopcanS3Port": v.Port, "PopcanS3Region": v.Region,
		"PopcanS3Key": v.Key, "PopcanS3Secret": v.Secret.Open(),
	}
	if v.Browser != "" {
		out["PopcanS3Browser"] = v.Browser
	}
	for slot, name := range v.Buckets {
		out["PopcanBucket_"+slot] = name
	}
	return out
}

type ForApps interface {
	// Give makes buckets and key once, and answers the same again. at is a storage.
	Give(ctx context.Context, app string, want []spec.Storage, at string) (Values, error)
	// End takes the key of an app that was removed with its data, and its buckets on servers of the owner. Those outside go
	// only with outside.
	End(ctx context.Context, app string, outside bool) error
}

// Inward takes a connection an app opened to spec.Host. service is the name of a spec.Way; one it does not know is closed.
// The end of the connection may be a reset of the app: only a length says that a body is whole.
type Inward interface {
	Take(ctx context.Context, app, service string, c net.Conn)
}

// Inwards leads each service to its own taker.
type Inwards map[string]Inward

func (m Inwards) Take(ctx context.Context, app, service string, c net.Conn) {
	if to := m[service]; to != nil {
		to.Take(ctx, app, service, c)
		return
	}
	_ = c.Close()
}
