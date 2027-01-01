package objects

import (
	"context"
	"io"

	"github.com/popcan-app/popcan/internal/disks/rooms"
)

// Warning is the first that is true: no backup, a backup on the same disk, one in the same account.
type Warning string

const (
	NoBackup    Warning = "no-backup"
	SameDisk    Warning = "same-disk"
	SameAccount Warning = "same-account"
)

type StorageState string

const (
	Works      StorageState = "works"
	Making     StorageState = "making"
	NearlyFull StorageState = "nearly-full"
	// NoWrites is below the floor of its disk: reading and deleting go on.
	NoWrites StorageState = "no-writes"
	Away     StorageState = "away"
	Refused  StorageState = "refused"
	// DiskAway is an own storage whose disk is not connected.
	DiskAway StorageState = "disk-away"
)

// StorageCan is Can by a name that says enough in the client of the panel.
type StorageCan Can

type StorageCard struct {
	ID        string         `json:"id"`
	Name      string         `json:"name"`
	Kind      Kind           `json:"kind" enum:"own,outside"`
	Server    string         `json:"server,omitempty" doc:"The owner's word for the server of an own storage; absent on the main one"`
	Disk      string         `json:"disk,omitempty" doc:"The id of the disk of an own storage; absent on the one its server starts from"`
	DiskName  string         `json:"diskName,omitempty" doc:"The owner's word for that disk"`
	Provider  string         `json:"provider,omitempty" doc:"One of the providers, or other"`
	Address   string         `json:"address,omitempty" doc:"Only for the owner"`
	Region    string         `json:"region,omitempty" doc:"Only for the owner"`
	AccessKey string         `json:"accessKey,omitempty" doc:"The public half of the key; only for the owner"`
	Only      string         `json:"only,omitempty" doc:"The one bucket the key opens; only for the owner"`
	Usual     bool           `json:"usual" doc:"New apps are offered this one first"`
	State     StorageState   `json:"state" enum:"works,making,nearly-full,no-writes,away,refused,disk-away" doc:"no-writes: reading and deleting go on. refused: it answers and does not take the key. disk-away: its disk is not connected"`
	Since     int64          `json:"since"`
	Making    *StorageTry    `json:"making,omitempty" doc:"How far an own storage is while it is made, or why that failed"`
	Warning   Warning        `json:"warning,omitempty" enum:"no-backup,same-disk,same-account" doc:"The first that is true"`
	Backup    int64          `json:"backup,omitempty" doc:"When the last backup of its buckets was made, that of the bucket whose last one is the oldest; absent when there is none"`
	Used      int64          `json:"used" doc:"What its buckets and old files take, in bytes, as last measured"`
	Free      int64          `json:"free" doc:"0 for an outside storage"`
	Total     int64          `json:"total" doc:"0 for an outside storage"`
	Measured  int64          `json:"measured" doc:"When, 0 when never"`
	Buckets   int            `json:"buckets"`
	Affected  []BucketUser   `json:"affected" doc:"The apps that cannot save or read their files now"`
	Can       StorageCan     `json:"can"`
	Plain     bool           `json:"plain" doc:"Its address begins with http, so everyone in between can read the files"`
	Follows   *StorageFollow `json:"follows,omitempty" doc:"It takes over everything from another storage, which the owner moves to this disk"`
}

// StorageFollow is how far a storage is that takes the place of another one. Its buckets go over one after the other, each
// with a move of its own.
type StorageFollow struct {
	Storage string `json:"storage" doc:"The one that is left. It has the same buckets until each went over"`
	Done    int    `json:"done" doc:"How many buckets went over"`
	All     int    `json:"all"`
	Bucket  string `json:"bucket,omitempty" doc:"The one that goes over now. Its own move says why it stands still"`
	Until   int64  `json:"until,omitempty" doc:"When the storage that was left is removed, in Unix seconds; absent while buckets are in it"`
}

type BucketUser struct {
	App   string `json:"app"`
	Title string `json:"title"`
}

// StorageProvider is what is known of one: the form of its address with {account} or {region}, and its pages.
type StorageProvider struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Needs  string `json:"needs" enum:"account,region,address"`
	Form   string `json:"form"`
	Keys   string `json:"keys"`
	Prices string `json:"prices"`
}

// StorageOldFiles are left by a move, also when the app is gone.
type StorageOldFiles struct {
	Move        string `json:"move"`
	Bucket      string `json:"bucket"`
	Storage     string `json:"storage"`
	StorageName string `json:"storageName"`
	Bytes       int64  `json:"bytes"`
	Files       int64  `json:"files"`
	Since       int64  `json:"since"`
	Until       int64  `json:"until" doc:"Until when the move can go back; 0 once it cannot"`
	Kept        bool   `json:"kept" doc:"The owner chose to keep them"`
	Lossy       bool   `json:"lossy" doc:"The bucket went back without them, so its newest files are only among these"`
	Given       bool   `json:"given" doc:"They are in the one bucket a key opens, so files of others may be there too"`
}

// StorageRoom is the bucket whose move makes enough room.
type StorageRoom struct {
	Bucket string `json:"bucket"`
	Frees  int64  `json:"frees"`
	To     string `json:"to"`
	ToName string `json:"toName"`
}

type StoragesPage struct {
	Storages  []StorageCard     `json:"storages"`
	Old       []StorageOldFiles `json:"old"`
	Room      *StorageRoom      `json:"room,omitempty" doc:"What to move when a storage is nearly full"`
	FreeHere  int64             `json:"freeHere" doc:"What is free for a storage on this server, in bytes"`
	Providers []StorageProvider `json:"providers"`
	Disks     []rooms.DiskRoom  `json:"disks,omitempty" doc:"The disks of this server a storage can be made on or moved to. Absent while there is only the one it starts from, and for everybody but the owner"`
}

// ForOthers leaves out addresses and keys.
func (p StoragesPage) ForOthers() any {
	list := make([]StorageCard, 0, len(p.Storages))
	for _, s := range p.Storages {
		list = append(list, s.bare())
	}
	p.Storages, p.Disks = list, nil
	return p
}

func (s StorageCard) bare() StorageCard {
	s.Address, s.Region, s.AccessKey, s.Only, s.Making = "", "", "", "", nil
	return s
}

// StorageAsk is what the owner typed. With ID it is about a storage that is there, whose secret stays unless one is given.
type StorageAsk struct {
	ID       string `json:"id,omitempty" maxLength:"40"`
	Kind     Kind   `json:"kind" enum:"own,outside"`
	Machine  string `json:"machine,omitempty" maxLength:"40"`
	Disk     string `json:"disk,omitempty" maxLength:"200"`
	Provider string `json:"provider,omitempty" maxLength:"40"`
	Address  string `json:"address,omitempty" maxLength:"300"`
	Account  string `json:"account,omitempty" maxLength:"100"`
	Region   string `json:"region,omitempty" maxLength:"60"`
	Key      string `json:"key,omitempty" maxLength:"200"`
	Secret   string `json:"secret,omitempty" maxLength:"400"`
	Bucket   string `json:"bucket,omitempty" maxLength:"63" doc:"The one bucket the key opens, when it may not list them"`
}

type StorageTried struct {
	What   string `json:"what" enum:"reach,list,make,write,delete,changes,if-none-match,if-match,parts,copy-parts,tags,half,clock"`
	Answer string `json:"answer" enum:"yes,no,failed,open" doc:"no is a limit one can live with, failed stops the test, open was not tried"`
}

// StorageTry is a test, or the making of an own storage. It outlives the page.
type StorageTry struct {
	ID      string         `json:"id"`
	Storage string         `json:"storage,omitempty" doc:"The storage it is about, when that is there"`
	Steps   []string       `json:"steps" doc:"All steps in their order: reach, write, change and large for an outside storage; pull, start and write for an own one"`
	Step    string         `json:"step" enum:"reach,write,change,large,pull,start"`
	Status  string         `json:"status" enum:"running,done,failed,stopped"`
	Code    string         `json:"code,omitempty" enum:"unreachable,address,unknown-key,may-not-list,may-not-write,may-not-delete,late,clock,not-empty,backups,download,no-start,disk,disk-away,stopped,other" doc:"Why it failed. backups: a backup place uses this bucket"`
	Results []StorageTried `json:"results"`
	Can     StorageCan     `json:"can"`
	Minutes int            `json:"minutes,omitempty" doc:"With the code clock: how far the clock of this server is ahead, below 0 behind"`
	Left    []string       `json:"left" doc:"What the test wrote and could not delete, by name"`
	Buckets []string       `json:"buckets" doc:"The empty buckets there, when Popcan may not make any"`
}

type StorageAdd struct {
	Try   string `json:"try" maxLength:"40" doc:"The test that passed; empty for an own storage, which is made now"`
	Name  string `json:"name" minLength:"1" maxLength:"60"`
	Usual bool   `json:"usual,omitempty"`
	// Own goes with an empty Try.
	Machine string `json:"machine,omitempty" maxLength:"40" doc:"The server; empty for the one Popcan runs on, and no other can have one yet"`
	Disk    string `json:"disk,omitempty" maxLength:"36" doc:"One of the disks of the list; empty for the one the server starts from"`
}

// StorageTo is where an own storage goes with all it has.
type StorageTo struct {
	Machine string `json:"machine,omitempty" maxLength:"40" doc:"As when one is made"`
	Disk    string `json:"disk" maxLength:"36" doc:"One of the disks of the list; empty for the one the server starts from"`
}

// StorageChange changes what is there. Try is a test with new keys that passed.
type StorageChange struct {
	Name  *string `json:"name,omitempty" minLength:"1" maxLength:"60"`
	Usual *bool   `json:"usual,omitempty"`
	Try   string  `json:"try,omitempty" maxLength:"40"`
}

type BucketState string

const (
	BucketWorks    BucketState = "works"
	BucketMaking   BucketState = "making"
	BucketNoWrites BucketState = "no-writes"
	BucketAway     BucketState = "away"
	// BucketGone and BucketWaits are closed: its files are gone, or an old backup named the side it left.
	BucketGone  BucketState = "gone"
	BucketWaits BucketState = "waits"
)

type BucketCard struct {
	Name        string      `json:"name"`
	App         string      `json:"app,omitempty" doc:"The app it belongs to"`
	Title       string      `json:"title,omitempty" doc:"The name of that app, also when it is gone"`
	Gone        int64       `json:"gone,omitempty" doc:"Since when the app is gone"`
	PutAway     bool        `json:"putAway,omitempty" doc:"The app was put away. Its files wait here until it comes back or is deleted for good"`
	For         string      `json:"for,omitempty" doc:"Which files of the app these are, in the words of its file"`
	Storage     string      `json:"storage"`
	StorageName string      `json:"storageName"`
	Kind        Kind        `json:"kind" enum:"own,outside"`
	State       BucketState `json:"state" enum:"works,making,no-writes,away,gone,waits" doc:"waits: a backup from before a move was restored, and the owner says what holds"`
	Bytes       int64       `json:"bytes"`
	Files       int64       `json:"files"`
	Measured    int64       `json:"measured" doc:"When, 0 when never"`
	Warning     Warning     `json:"warning,omitempty" enum:"no-backup,same-disk,same-account"`
	Move        *BucketMove `json:"move,omitempty" doc:"The move that runs, or that can still go back or has old files"`
}

type BucketAccess struct {
	Kind  KeyKind `json:"kind" enum:"app,program,person,link"`
	Name  string  `json:"name"`
	Write bool    `json:"write"`
	Used  int64   `json:"used" doc:"When the key was last used, 0 when never"`
	From  string  `json:"from,omitempty"`
}

type BucketBackup struct {
	Possible bool  `json:"possible" doc:"false at a provider"`
	On       bool  `json:"on"`
	Last     int64 `json:"last" doc:"When the last one was made, 0 when never"`
}

type BucketDetail struct {
	BucketCard
	Access     []BucketAccess `json:"access"`
	Backup     BucketBackup   `json:"backup"`
	AskedOpen  bool           `json:"askedOpen" doc:"The app asked for files everybody can read. They are not open"`
	CanMoveTo  []StorageOffer `json:"canMoveTo"`
	Removeable bool           `json:"removeable" doc:"No app uses it and no move runs"`
}

// StorageOffer is a storage to choose. Why says what is against it.
type StorageOffer struct {
	ID       string  `json:"id"`
	Name     string  `json:"name"`
	Kind     Kind    `json:"kind" enum:"own,outside"`
	Free     int64   `json:"free" doc:"0 for an outside storage"`
	Usual    bool    `json:"usual"`
	Warning  Warning `json:"warning,omitempty" enum:"no-backup,same-disk,same-account"`
	Why      string  `json:"why,omitempty" enum:"away,room,conditions,parts,one-bucket" doc:"Why it cannot be chosen. conditions: the app needs what this storage does not do. one-bucket: its only bucket is taken or not empty"`
	Provider string  `json:"provider,omitempty"`
}

// BucketChange gets more with keys and limits of the owner's own.
type BucketChange struct {
	Backup *bool `json:"backup,omitempty"`
	// Side answers a bucket that waits: new points it to where it was moved to, old keeps it where the backup says.
	Side string `json:"side,omitempty" enum:"new,old"`
}

type BucketFile struct {
	Name    string `json:"name" doc:"The whole name in the bucket"`
	Size    int64  `json:"size"`
	Changed int64  `json:"changed"`
}

type BucketFiles struct {
	Folders []string     `json:"folders" doc:"Whole names with a slash at the end"`
	Files   []BucketFile `json:"files"`
	Next    string       `json:"next,omitempty"`
}

type BucketFilesAsk struct {
	Folder string
	Begins string
	Next   string
	Most   int
}

// BucketNames are files and whole folders, which end with a slash.
type BucketNames struct {
	Files   []string `json:"files,omitempty" maxItems:"1000"`
	Folders []string `json:"folders,omitempty" maxItems:"1000"`
}

type BucketCount struct {
	Files int64 `json:"files"`
	Bytes int64 `json:"bytes"`
	More  bool  `json:"more" doc:"There are more than were counted"`
}

type BucketDelete struct {
	BucketNames
	Large bool `json:"large,omitempty" doc:"The owner knows that a folder has more than 10,000 files"`
}

type BucketDeleted struct {
	Files  int64    `json:"files"`
	Failed []string `json:"failed"`
}

type BucketUploadStart struct {
	Name string `json:"name" minLength:"1" maxLength:"1024"`
	Size int64  `json:"size" minimum:"0"`
	Type string `json:"type,omitempty" maxLength:"200"`
	Over bool   `json:"over,omitempty" doc:"Replace a file of this name"`
}

// BucketUpload goes on at Done after a cut. Every part but the last has Part bytes.
type BucketUpload struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Size int64  `json:"size"`
	Part int64  `json:"part"`
	Done int64  `json:"done"`
}

const (
	// MaxPart is the most one request of the panel brings of a file.
	MaxPart = 16 << 20
	// LargeFolder asks once more before it is deleted.
	LargeFolder = 10_000
)

type MoveStep string

const (
	MoveLook    MoveStep = "look"
	MovePlanned MoveStep = "planned"
	MoveCopy    MoveStep = "copy"
	MoveCompare MoveStep = "compare"
	// MoveWait has all copied and looks for a quiet moment.
	MoveWait   MoveStep = "wait"
	MoveSwitch MoveStep = "switch"
	// MoveOpen can go back, MoveOver has only old files, MoveEnded nothing any more.
	MoveOpen  MoveStep = "open"
	MoveOver  MoveStep = "over"
	MoveEnded MoveStep = "ended"
)

type BucketMoveSide struct {
	Storage string `json:"storage"`
	Name    string `json:"name"`
	Kind    Kind   `json:"kind" enum:"own,outside"`
	Dead    bool   `json:"dead" doc:"It does not answer"`
	Given   bool   `json:"given" doc:"The key opens this one bucket, so files of others may be in it"`
}

type BucketMoveBad struct {
	Name string `json:"name"`
	Why  string `json:"why" enum:"folder,slashes,long,cold"`
}

// BucketMovePlan is what the look found. The move can start when No is empty.
type BucketMovePlan struct {
	No         string          `json:"no,omitempty" enum:"names,room,locked,cold,conditions,not-empty,test" doc:"Why it cannot move"`
	Files      int64           `json:"files"`
	Bytes      int64           `json:"bytes"`
	Largest    int64           `json:"largest"`
	Seconds    int64           `json:"seconds" doc:"How long copying takes, from the first 200 files; 0 when not known"`
	Requests   int64           `json:"requests" doc:"At the new side"`
	Reads      int64           `json:"reads" doc:"Bytes read from the old side"`
	Needs      int64           `json:"needs" doc:"The room it needs, with some to spare"`
	Free       int64           `json:"free" doc:"0 when not known"`
	Bad        []BucketMoveBad `json:"bad" doc:"The first 100 names that cannot lie there"`
	BadCount   int64           `json:"badCount"`
	Marks      int64           `json:"marks" doc:"Files sent in parts, whose fingerprint changes"`
	Older      int64           `json:"older" doc:"Old versions that stay behind; -1 when there are some and nobody counted"`
	Tags       bool            `json:"tags" doc:"There are tags and the new side has none"`
	EndsBackup bool            `json:"endsBackup" doc:"Afterwards these files are in no backup"`
	Prices     string          `json:"prices,omitempty"`
}

// BucketMoveBusy is what keeps the app from being quiet.
type BucketMoveBusy struct {
	Writes  int   `json:"writes"`
	Uploads int   `json:"uploads"`
	Since   int64 `json:"since" doc:"When the oldest of them began"`
	Bytes   int64 `json:"bytes" doc:"The size of the largest upload so far"`
}

type BucketMove struct {
	ID         string          `json:"id"`
	Bucket     string          `json:"bucket"`
	From       BucketMoveSide  `json:"from"`
	To         BucketMoveSide  `json:"to"`
	Uses       string          `json:"uses" enum:"from,to" doc:"The side the app works with now"`
	Back       bool            `json:"back" doc:"It is on its way back: from is the side it was moved to"`
	Step       MoveStep        `json:"step" enum:"look,planned,copy,compare,wait,switch,open,over,ended"`
	Look       string          `json:"look,omitempty" enum:"test,count,names,speed" doc:"Where the look is"`
	Paused     bool            `json:"paused"`
	Code       string          `json:"code,omitempty" enum:"away,refused,full,room,names,not-trusted,test,other" doc:"Why it stands still. It goes on by itself when that is over, or when the owner says so"`
	Side       string          `json:"side,omitempty" enum:"from,to" doc:"The side the code is about"`
	File       string          `json:"file,omitempty" doc:"The file of the new side that is in the way and that nobody knows"`
	Since      int64           `json:"since" doc:"When this step, or the standstill, began"`
	Plan       *BucketMovePlan `json:"plan,omitempty"`
	Files      int64           `json:"files"`
	Bytes      int64           `json:"bytes"`
	DoneFiles  int64           `json:"doneFiles"`
	DoneBytes  int64           `json:"doneBytes"`
	Again      int64           `json:"again" doc:"Files that changed meanwhile and are copied once more"`
	Left       int64           `json:"left" doc:"Seconds left, 0 when not known"`
	Busy       *BucketMoveBusy `json:"busy,omitempty"`
	CanNow     bool            `json:"canNow" doc:"An hour passed without a quiet moment, so the owner may switch now"`
	Switched   int64           `json:"switched" doc:"When, 0 before"`
	Waited     int64           `json:"waited" doc:"Milliseconds a write had to wait at the switch"`
	Until      int64           `json:"until" doc:"Until when it can go back"`
	NoBackup   bool            `json:"noBackup" doc:"The files were in a backup and no longer are"`
	OldFiles   bool            `json:"oldFiles" doc:"The files of the other side are still there"`
	OldRemoves bool            `json:"oldRemoves" doc:"They are being deleted"`
	Lossy      bool            `json:"lossy" doc:"It went back without the files of the other side, so the newest ones are only there"`
}

// BucketMoveBack is what going back means, before the question.
type BucketMoveBack struct {
	New     int64 `json:"new" doc:"Files from after the move"`
	Changed int64 `json:"changed"`
	Deleted int64 `json:"deleted"`
	Bytes   int64 `json:"bytes" doc:"What has to be copied back"`
	Free    int64 `json:"free" doc:"0 when not known"`
	Room    bool  `json:"room"`
	Dead    bool  `json:"dead" doc:"The side it is on does not answer: new files will be missing, changed ones as they were"`
}

// StorageService is what the panel asks about storages.
type StorageService interface {
	Page(ctx context.Context) (StoragesPage, error)
	Card(ctx context.Context, id string) (StorageCard, error)
	// Try begins a test and answers at once.
	Try(ctx context.Context, in StorageAsk) (StorageTry, error)
	Tried(ctx context.Context, id string) (StorageTry, error)
	StopTry(ctx context.Context, id string) (StorageTry, error)
	Add(ctx context.Context, in StorageAdd) (StorageCard, error)
	Change(ctx context.Context, id string, in StorageChange) (StorageCard, error)
	RemoveStorage(ctx context.Context, id string) error
	// MoveStorage makes a storage of the same name on another disk and has every bucket go over. It answers the new one.
	MoveStorage(ctx context.Context, id string, to StorageTo) (StorageCard, error)
}

type BucketService interface {
	Cards(ctx context.Context) ([]BucketCard, error)
	Detail(ctx context.Context, name string) (BucketDetail, error)
	ChangeBucket(ctx context.Context, name string, in BucketChange) (BucketDetail, error)
	// RemoveBucket deletes a bucket no app uses, with its files.
	RemoveBucket(ctx context.Context, name string) error
}

// FileService goes through Gate.Inside.
type FileService interface {
	Files(ctx context.Context, bucket string, in BucketFilesAsk) (BucketFiles, error)
	Count(ctx context.Context, bucket string, in BucketNames) (BucketCount, error)
	// Open answers a file, or with small a little picture of one that is a picture.
	Open(ctx context.Context, bucket, name string, small bool) (io.ReadCloser, Object, error)
	Put(ctx context.Context, bucket string, in BucketUploadStart, data []byte) (BucketFile, error)
	Delete(ctx context.Context, bucket string, in BucketDelete) (BucketDeleted, error)
	StartUpload(ctx context.Context, bucket string, in BucketUploadStart) (BucketUpload, error)
	Uploading(ctx context.Context, bucket, id string) (BucketUpload, error)
	// PutPart answers ErrChanged when at is not where the last part ended.
	PutPart(ctx context.Context, bucket, id string, at int64, data []byte) (BucketUpload, error)
	FinishUpload(ctx context.Context, bucket, id string) (BucketFile, error)
	StopUpload(ctx context.Context, bucket, id string) error
}

// MoveService answers before anything is done. Get tells how far it is.
type MoveService interface {
	// Look tests, counts and measures. The move it answers is planned once that is over.
	Look(ctx context.Context, bucket, to string) (BucketMove, error)
	Start(ctx context.Context, bucket, move string) (BucketMove, error)
	Get(ctx context.Context, bucket string) (BucketMove, error)
	Pause(ctx context.Context, bucket string, paused bool) (BucketMove, error)
	// Now switches although the app is not quiet.
	Now(ctx context.Context, bucket string) (BucketMove, error)
	Stop(ctx context.Context, bucket string) (BucketMove, error)
	LookBack(ctx context.Context, bucket string) (BucketMoveBack, error)
	// Lost writes the names LookBack counts, one on a line with new, changed or deleted before it.
	Lost(ctx context.Context, bucket string, w io.Writer) error
	// Back needs lossy while the side the bucket is on is dead.
	Back(ctx context.Context, bucket string, lossy bool) (BucketMove, error)
	// Clean deletes the old files of this move, or keeps them and does not ask again.
	Clean(ctx context.Context, bucket, move string, remove bool) (BucketMove, error)
}

type Services struct {
	Storages StorageService
	Buckets  BucketService
	Files    FileService
	Moves    MoveService
}
