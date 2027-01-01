package backup

import (
	"context"
	"errors"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/backup/engine"
	"github.com/popcan-app/popcan/internal/backup/export"
	"github.com/popcan-app/popcan/internal/backup/places"
	"github.com/popcan-app/popcan/internal/machines/wire"
	"github.com/popcan-app/popcan/internal/store/db"
)

// ThingPopcan names Popcan's own backups in the tables and the areas.
const ThingPopcan = "popcan"

// ThingPhone names the backups of the phone.
const ThingPhone = "phone"

// things are Popcan itself, the phone and every server app that was copied once or has a plan.
func thingsOf(ctx context.Context, q *db.Queries) ([]string, error) {
	rows, err := q.BackupThings(ctx)
	out := []string{ThingPopcan, ThingPhone}
	for _, thing := range rows {
		if isApp(thing) {
			out = append(out, thing)
		}
	}
	return out, err
}

func (p *Popcan) things(ctx context.Context) ([]string, error) { return thingsOf(ctx, p.q) }

// BackupTrouble is why something with a backup or a place did not work, one word for each thing the owner can be told.
type BackupTrouble string

const (
	TroubleAway        BackupTrouble = "away"
	TroublePhoneAway   BackupTrouble = "phone-away"
	TroubleSlow        BackupTrouble = "slow"
	TroubleAddress     BackupTrouble = "address"
	TroubleProtocol    BackupTrouble = "protocol"
	TroubleCertificate BackupTrouble = "certificate"
	TroubleHostKey     BackupTrouble = "host-key"
	TroubleSignIn      BackupTrouble = "sign-in"
	TroubleNoSFTP      BackupTrouble = "no-sftp"
	TroubleRefused     BackupTrouble = "refused"
	TroubleNoSpace     BackupTrouble = "no-space"
	TroubleKey         BackupTrouble = "key"
	TroubleBegun       BackupTrouble = "begun"
	TroubleTaken       BackupTrouble = "taken"
	TroubleLocked      BackupTrouble = "locked"
	TroubleDamaged     BackupTrouble = "damaged"
	TroubleGone        BackupTrouble = "gone"
	TroubleEngine      BackupTrouble = "engine"
	TroublePlaces      BackupTrouble = "places"
	TroubleInterrupted BackupTrouble = "interrupted"
	TroubleTooLarge    BackupTrouble = "too-large"
	TroubleOlder       BackupTrouble = "older"
	TroubleNewer       BackupTrouble = "newer"
	TroubleOther       BackupTrouble = "other"
	TroubleCut         BackupTrouble = "cut"
	TroubleNone        BackupTrouble = "none"
	TroubleFailed      BackupTrouble = "failed"
	TroubleSignedOut   BackupTrouble = "signed-out"
	TroubleLimited     BackupTrouble = "limited"
)

var troubles = []BackupTrouble{
	TroubleAway, TroublePhoneAway, TroubleSlow, TroubleAddress, TroubleProtocol, TroubleCertificate, TroubleHostKey, TroubleSignIn, TroubleNoSFTP,
	TroubleRefused, TroubleNoSpace, TroubleKey, TroubleBegun, TroubleTaken, TroubleLocked, TroubleDamaged, TroubleGone, TroubleEngine, TroublePlaces,
	TroubleInterrupted, TroubleTooLarge, TroubleOlder, TroubleNewer, TroubleOther, TroubleCut, TroubleNone, TroubleFailed,
	TroubleSignedOut, TroubleLimited,
}

func (BackupTrouble) Schema(huma.Registry) *huma.Schema {
	s := &huma.Schema{Type: huma.TypeString}
	for _, t := range troubles {
		s.Enum = append(s.Enum, string(t))
	}
	return s
}

// TroubleOf finds the word for an error of the engine, of a place or of this package.
func TroubleOf(err error) BackupTrouble {
	for _, k := range []struct {
		err error
		is  BackupTrouble
	}{
		{engine.ErrInterrupted, TroubleInterrupted},
		{engine.ErrSignedOut, TroubleSignedOut},
		{engine.ErrLimited, TroubleLimited},
		{places.ErrSlow, TroubleSlow},
		{places.ErrAddress, TroubleAddress},
		{places.ErrProtocol, TroubleProtocol},
		{places.ErrCertificate, TroubleCertificate},
		{engine.ErrHostKey, TroubleHostKey},
		{places.ErrSignIn, TroubleSignIn},
		{places.ErrNoSFTP, TroubleNoSFTP},
		{places.ErrTaken, TroubleTaken},
		{engine.ErrLocked, TroubleLocked},
		{places.ErrFile, TroublePlaces},
		{engine.ErrRefused, TroubleRefused},
		{engine.ErrNoSpace, TroubleNoSpace},
		{engine.ErrKey, TroubleKey},
		{engine.ErrBegun, TroubleBegun},
		{engine.ErrDamaged, TroubleDamaged},
		{engine.ErrNoArea, TroubleGone},
		{engine.ErrNotFound, TroubleGone},
		{engine.ErrPlaceGone, TroubleAway},
		{engine.ErrCannotRun, TroubleEngine},
		{engine.ErrTooLarge, TroubleTooLarge},
		{ErrTooLarge, TroubleTooLarge},
		{ErrKeyFile, TroubleKey},
		{ErrKey, TroubleKey},
		{ErrOlder, TroubleOlder},
		{ErrNewer, TroubleNewer},
		{ErrArchive, TroubleDamaged},
		{export.ErrOther, TroubleOther},
		{export.ErrCut, TroubleCut},
		{errNoneThere, TroubleNone},
		{errPhoneAway, TroublePhoneAway},
		{wire.ErrUnknown, TroubleInterrupted},
		{wire.ErrAway, TroubleInterrupted},
	} {
		if errors.Is(err, k.err) {
			return k.is
		}
	}
	if noRoom(err) {
		return TroubleNoSpace
	}
	return TroubleFailed
}

type OwnBackup struct {
	ID       string          `json:"id"`
	Trigger  string          `json:"trigger" enum:"manual,schedule,before-restore"`
	Label    string          `json:"-"`
	Status   string          `json:"status" enum:"running,done,failed,deleting" doc:"done: at least one place has it. deleting: it goes from each place as soon as that answers"`
	Created  int64           `json:"created"`
	Finished int64           `json:"finished,omitempty"`
	Size     int64           `json:"size" doc:"Bytes of what was backed up"`
	Added    int64           `json:"added" doc:"Bytes the backups grew by"`
	Unread   int             `json:"unread,omitempty" doc:"Files that could not be read and are missing in it"`
	Parts    []string        `json:"parts"`
	Contents []BackupContent `json:"contents" doc:"What the skills declared for backups, with sizes, and what could not be taken"`
	Error    BackupTrouble   `json:"error,omitempty"`
	Pinned   bool            `json:"pinned"`
	Places   []BackupSpot    `json:"places" doc:"Where it lies or should lie, this server first"`
}

type BackupSpot struct {
	Place string        `json:"place" doc:"The id of a place; here is this server"`
	State string        `json:"state" enum:"waiting,done,failed,damaged,kept" doc:"waiting: it is copied there later. damaged: a check found that it would not come back whole. kept: the place lets nothing be deleted"`
	Error BackupTrouble `json:"error,omitempty"`
	At    int64         `json:"at,omitempty"`
}

type OwnBackups struct {
	Items []OwnBackup `json:"items"`
	Next  string      `json:"next,omitempty"`
}

type OwnBackupStatus struct {
	Blocked     BackupTrouble  `json:"blocked,omitempty" doc:"Why no backup can be made now: key, engine or places"`
	Work        *BackupWork    `json:"work,omitempty" doc:"What goes on on this server; each place elsewhere has its own"`
	Next        int64          `json:"next,omitempty" doc:"When the next planned backup is made; absent when none is planned"`
	First       First          `json:"first,omitempty" enum:"now,phone,key" doc:"What the first backup waits for; absent when there is one or none is planned. now: it begins within minutes. phone: until the phone is ready. key: until the owner says that the key is saved or adds a place, and otherwise until next"`
	Last        *OwnBackup     `json:"last,omitempty" doc:"The newest backup, also one that failed or runs"`
	LastGood    int64          `json:"lastGood,omitempty" doc:"When the newest finished backup was made"`
	Count       int            `json:"count" doc:"Finished backups"`
	Bytes       int64          `json:"bytes" doc:"What all of them take on this server together"`
	Free        int64          `json:"free,omitempty" doc:"Free bytes on the disk of this server"`
	Needed      int64          `json:"needed,omitempty" doc:"About how many free bytes the next backup needs"`
	Light       int64          `json:"light,omitempty" doc:"About how many bytes the backups of the preset light take, by what there is now"`
	Full        int64          `json:"full,omitempty" doc:"The same for full"`
	Sound       int64          `json:"soundBytes,omitempty" doc:"What the recordings of calls take now"`
	Places      int            `json:"places" doc:"How many places the plan uses, this server included"`
	PlacesGood  int            `json:"placesGood" doc:"How many of them are well"`
	OneDisk     bool           `json:"oneDisk" doc:"Every place lies on the disk the backups protect"`
	KeySaved    bool           `json:"keySaved" doc:"The owner showed that the present key is saved, or said so"`
	Pending     string         `json:"pendingRestore,omitempty" doc:"The backup that takes its place at the next start"`
	Restoring   *OwnRestoring  `json:"restoring,omitempty"`
	LastRestore *OwnRestore    `json:"lastRestore,omitempty"`
	Copied      *BackupsCopied `json:"copied,omitempty" doc:"Popcan, the phone, the apps and the shared folders together; absent while that is not known"`
	AppFiles    int            `json:"appFiles,omitempty" doc:"Apps whose restored files wait for the phone"`
}

type BackupWork struct {
	Thing    string `json:"thing,omitempty" enum:"popcan,phone,app" doc:"Whose backups; absent for Popcan's"`
	Kind     string `json:"kind" enum:"backup,copy,check,trial,repair,clean,delete,key,start-over,restore,move" doc:"move: a file for another server is made. copy: new backups go to another place. trial: a backup is restored to look at it and dropped again. clean: room of deleted backups is freed"`
	Backup   string `json:"backup,omitempty"`
	Place    string `json:"place,omitempty"`
	Progress *int   `json:"progress,omitempty" doc:"Percent; absent while it is not known"`
}

type OwnRestoring struct {
	ID       string `json:"id"`
	Place    string `json:"place"`
	Step     string `json:"step" enum:"copy,read,check" doc:"copy: what is here now is backed up first. read: the backup is brought here. check: it is looked at before anything is replaced"`
	Progress *int   `json:"progress,omitempty"`
}

type OwnRestore struct {
	ID           string        `json:"id"`
	NeedsRestart bool          `json:"needsRestart"`
	Copy         string        `json:"copy,omitempty" doc:"The backup of what was here before"`
	CopySkipped  BackupTrouble `json:"copySkipped,omitempty" doc:"Why there is no such backup"`
	Error        BackupTrouble `json:"error,omitempty"`
	Finished     int64         `json:"finished,omitempty"`
	Readable     int64         `json:"readableUntil,omitempty" doc:"Until when the database and the Stash key from before the restore lie on this server without encryption; absent when they are gone"`
}

type BackupKeep struct {
	Last    int `json:"last" minimum:"0" maximum:"365"`
	Daily   int `json:"daily" minimum:"0" maximum:"365"`
	Weekly  int `json:"weekly" minimum:"0" maximum:"260"`
	Monthly int `json:"monthly" minimum:"0" maximum:"120"`
}

type BackupRules struct {
	Keep       BackupKeep `json:"keep" doc:"The newest ones, and the newest of so many days, weeks and months; a backup that any of them keeps stays"`
	CheckEvery string     `json:"checkEvery,omitempty" enum:"week,month" doc:"How often a part of the backups is read back; absent for never"`
	CheckParts int        `json:"checkParts,omitempty" minimum:"0" maximum:"256" doc:"After how many checks everything was read"`
	TrialEvery string     `json:"trialEvery,omitempty" enum:"week,month" doc:"How often the newest backup is restored to look at it; absent for never"`
}

type BackupPlanChange struct {
	Preset   string       `json:"preset" enum:"light,full,off,own"`
	Schedule string       `json:"schedule" maxLength:"100" doc:"A cron expression in the server's time zone; it stays while the preset is off"`
	Places   []string     `json:"places" minItems:"1" maxItems:"21" doc:"Ids of the places new backups go to"`
	Rules    *BackupRules `json:"rules,omitempty" doc:"Only with the preset own"`
	Sound    *bool        `json:"sound,omitempty" doc:"Recordings of calls are backed up too; absent leaves it as it is. Only in the plan of Popcan itself"`
}

type BackupPlan struct {
	Preset   string      `json:"preset" enum:"light,full,off,own"`
	Schedule string      `json:"schedule"`
	Places   []string    `json:"places"`
	Sound    bool        `json:"sound" doc:"Recordings of calls are backed up too. They then stay as long as the backups, also after they were deleted here"`
	Rules    BackupRules `json:"rules" doc:"What applies now"`
	Light    BackupRules `json:"light"`
	Full     BackupRules `json:"full"`
}

// Rules of the presets for the phone. A copy before an update is not counted: it goes by itself after a week.
var (
	PhoneLight = BackupRules{Keep: BackupKeep{Last: 1}, CheckEvery: "month", CheckParts: 4}
	PhoneFull  = BackupRules{Keep: BackupKeep{Weekly: 4, Monthly: 3}, CheckEvery: "month", CheckParts: 4}
)

// Rules of the presets.
var (
	RulesLight = BackupRules{Keep: BackupKeep{Daily: 7}, CheckEvery: "month", CheckParts: 4}
	RulesFull  = BackupRules{Keep: BackupKeep{Daily: 7, Weekly: 4, Monthly: 6}, CheckEvery: "week", CheckParts: 8, TrialEvery: "month"}
)

type BackupKeyFacts struct {
	ID      string           `json:"id,omitempty" doc:"Tells one key from another and opens nothing; absent when there is none that can be read"`
	Created int64            `json:"created,omitempty"`
	Saved   bool             `json:"saved" doc:"The owner showed that this key is saved, or said so"`
	Broken  bool             `json:"broken" doc:"The key is gone or cannot be read. No backup is made until the saved one is put back or the owner starts over"`
	Change  *BackupKeyChange `json:"change,omitempty" doc:"A change that is not finished; until then both keys are needed"`
}

type BackupKeyChange struct {
	Started int64            `json:"started"`
	Places  []BackupKeyPlace `json:"places"`
}

type BackupKeyPlace struct {
	Place string        `json:"place"`
	Done  bool          `json:"done" doc:"The backups there open with the new key alone"`
	Error BackupTrouble `json:"error,omitempty"`
}

type BackupKeyText struct {
	ID  string   `json:"id"`
	Key string   `json:"key"`
	Old []string `json:"old" doc:"Earlier keys that still open backups, the last one first"`
}

type BackupStartOver struct {
	Stolen bool `json:"stolen,omitempty" doc:"Somebody else has the key: earlier backups go everywhere as soon as there is one new backup, else in each place once that has a new one"`
}

type BackupKeyTyped struct {
	Key string `json:"key" maxLength:"256"`
}

type BackupKeyAnswer struct {
	Result string `json:"result" enum:"incomplete,current,old,none" doc:"incomplete: a part is missing or changed. old: the key before, which a place still needs. none: whole, and of no use here"`
}

type BackupPlace struct {
	ID        string `json:"id"`
	Kind      string `json:"kind" enum:"here,disk,sftp,s3,google,dropbox,onedrive,webdav,machine"`
	Name      string `json:"name,omitempty" doc:"Absent for this server"`
	Folder    string `json:"folder,omitempty"`
	Disk      string `json:"disk,omitempty" doc:"With disk, the id of the disk in disks-list"`
	Host      string `json:"host,omitempty"`
	Port      int    `json:"port,omitempty"`
	User      string `json:"user,omitempty"`
	HostKey   string `json:"hostKey,omitempty"`
	Print     string `json:"fingerprint,omitempty" doc:"Of the host key the owner accepted"`
	ByKey     bool   `json:"byKey,omitempty" doc:"Signs in with the key pair Popcan made, else with a password"`
	PublicKey string `json:"publicKey,omitempty" doc:"The line for the SFTP server"`
	Address   string `json:"address,omitempty"`
	Region    string `json:"region,omitempty"`
	Bucket    string `json:"bucket,omitempty"`
	AccessKey string `json:"accessKey,omitempty"`
	Account   string `json:"account,omitempty" doc:"Whose cloud it is, as the cloud names it"`
	Client    string `json:"client,omitempty" doc:"The owner's own registration at the cloud; absent for Popcan's"`
	Machine   string `json:"machine,omitempty" doc:"The machine of this Popcan that keeps it"`

	Room *BackupRoom `json:"room,omitempty" doc:"Of the whole account, where the place says so"`

	Used     bool          `json:"used" doc:"The plan sends new backups there"`
	SameDisk bool          `json:"sameDisk" doc:"It is lost together with the disk of this server"`
	KeepsAll bool          `json:"keepsAll" doc:"It lets nothing be deleted, so old backups stay there"`
	Error    BackupTrouble `json:"error,omitempty" doc:"What is wrong there now, or why a suggested place is not used yet; absent when it is well"`
	Looks    bool          `json:"looks,omitempty" doc:"A suggested place is being taken over, which takes a while"`
	Since    int64         `json:"since,omitempty" doc:"Since when"`
	LastOK   int64         `json:"lastOk,omitempty" doc:"When it last took a backup or passed the test"`
	Count    int           `json:"count" doc:"Whole backups there"`
	Waiting  int           `json:"waiting" doc:"Backups that still have to be copied there"`
	Lost     int           `json:"lost" doc:"Backups there that would not come back whole, also after a repair"`
	Bytes    int64         `json:"bytes" doc:"What they take there"`
	Checked  int64         `json:"checked,omitempty" doc:"When a part was last read back"`
	Part     int           `json:"part,omitempty" doc:"Which part that was"`
	Parts    int           `json:"parts,omitempty" doc:"Of how many"`
	Whole    int64         `json:"whole,omitempty" doc:"When all parts had been read"`
	Trial    *BackupTrial  `json:"trial,omitempty"`
	Work     *BackupWork   `json:"work,omitempty" doc:"What goes on there; absent for this server, whose work the status has"`
}

type BackupRoom struct {
	Used  int64 `json:"used"`
	Total int64 `json:"total"`
}

type BackupTrial struct {
	At     int64         `json:"at"`
	Backup string        `json:"backup"`
	Error  BackupTrouble `json:"error,omitempty"`
}

type BackupPlaces struct {
	Items  []BackupPlace `json:"items" doc:"This server first"`
	Broken bool          `json:"broken" doc:"The list cannot be read; only this server is used and nothing can be changed"`
	// Suggested are not used before the owner says so.
	Suggested []BackupPlace   `json:"suggested" doc:"Places of the server this one was restored from, which may still write there. Nothing goes there until backups-places-accept"`
	Phone     *BackupPhoneToo `json:"phone,omitempty" doc:"There when a new place may get the phone's backups too, which the owner is asked"`
}

// BackupPhoneToo is what a new place gets when the phone's backups go there too.
type BackupPhoneToo struct {
	Bytes int64 `json:"bytes,omitempty" doc:"Of the newest backup of the phone; absent while there is none"`
}

type BackupPlaceInput struct {
	Kind      string `json:"kind" enum:"disk,sftp,s3,google,dropbox,onedrive,webdav,machine"`
	Name      string `json:"name" maxLength:"240"`
	Folder    string `json:"folder,omitempty" maxLength:"800"`
	Disk      string `json:"disk,omitempty" pattern:"^[0-9a-f-]{36}$" doc:"With disk, the id of one in disks-list that is connected"`
	Host      string `json:"host,omitempty" maxLength:"255"`
	Port      int    `json:"port,omitempty" minimum:"0" maximum:"65535"`
	User      string `json:"user,omitempty" maxLength:"64"`
	HostKey   string `json:"hostKey,omitempty" maxLength:"16384" doc:"The line of backups-places-look the owner accepted"`
	ByKey     bool   `json:"byKey,omitempty"`
	Password  string `json:"password,omitempty" maxLength:"1024" doc:"Empty keeps the old one while the address and the user stay"`
	Address   string `json:"address,omitempty" maxLength:"300"`
	Region    string `json:"region,omitempty" maxLength:"64"`
	Bucket    string `json:"bucket,omitempty" maxLength:"64"`
	AccessKey string `json:"accessKey,omitempty" maxLength:"256"`
	Secret    string `json:"secret,omitempty" maxLength:"1024" doc:"Empty keeps the old one while the address and the access key stay"`
	SignIn    string `json:"signIn,omitempty" maxLength:"40" doc:"The id of a sign-in at the cloud that is ready. Absent keeps the one there is"`
	Machine   string `json:"machine,omitempty" maxLength:"40"`
	Phone     bool   `json:"phone,omitempty" doc:"The phone's backups go to the new place too. A place that is there already changes with backups-plan of the phone"`
}

// BackupPlaceTest is the answer of whatever tries a place: Place when it passed, else Step and Error.
type BackupPlaceTest struct {
	Place *BackupPlace  `json:"place,omitempty" doc:"The place as it is kept now; absent when the test failed and nothing was kept or changed"`
	Step  string        `json:"step,omitempty" enum:"reach,make,open,write,clean" doc:"Where the test failed"`
	Error BackupTrouble `json:"error,omitempty"`
}

type BackupHost struct {
	HostKey   string        `json:"hostKey,omitempty"`
	Print     string        `json:"fingerprint,omitempty"`
	PublicKey string        `json:"publicKey,omitempty" doc:"The line for the server when Popcan signs in with its own key"`
	Error     BackupTrouble `json:"error,omitempty"`
}

// Own is Popcan's own backup with its places, plan and key. What takes long goes on in the background: the answer comes
// at once, and Status says how it goes. One piece of work runs at a time on this server
// and one in each other place; whatever cannot wait for it is ErrBusy.
type Own interface {
	Status(ctx context.Context) (OwnBackupStatus, error)
	List(ctx context.Context, cursor string, limit int) (OwnBackups, error)
	Get(ctx context.Context, id string) (OwnBackup, error)
	Create(ctx context.Context) (OwnBackup, error)
	Pin(ctx context.Context, id string, pinned bool) (OwnBackup, error)
	Delete(ctx context.Context, id string) (OwnBackup, error)
	// Restore takes the backup from the given place, or from the nearest that has it whole when place is empty.
	Restore(ctx context.Context, id, place string) (OwnRestoring, error)
	CancelRestore(ctx context.Context) error

	// Check reads the next part of a place back, or everything there with all.
	Check(ctx context.Context, place string, all bool) error
	// Trial restores the newest backup of a place to look at it.
	Trial(ctx context.Context, place string) error

	Plan(ctx context.Context) (BackupPlan, error)
	SetPlan(ctx context.Context, in BackupPlanChange) (BackupPlan, error)

	Places(ctx context.Context) (BackupPlaces, error)
	// LookPlace answers a host that cannot be asked in BackupHost.Error.
	LookPlace(ctx context.Context, host string, port int) (BackupHost, error)
	// SavePlace adds a place when id is empty, and puts it into the plan. A test that failed is no error; a field that
	// cannot be used is places.Wrong.
	SavePlace(ctx context.Context, id string, in BackupPlaceInput) (BackupPlaceTest, error)
	TestPlace(ctx context.Context, id string) (BackupPlaceTest, error)
	RemovePlace(ctx context.Context, id string) error
	// AcceptPlace goes on in a suggested place where the other server stopped, which can write there no more. A lock another
	// server left there goes only when the owner said that it is off.
	AcceptPlace(ctx context.Context, id string, off places.Off) (BackupPlaceTest, error)
	DismissPlaces(ctx context.Context) error

	Move(ctx context.Context) (BackupMove, error)
	// StartMove makes a file of a backup, or of the newest when id is empty, and of the phone.
	StartMove(ctx context.Context, id string, phone bool) (BackupMove, error)
	DropMove(ctx context.Context) error
	OpenMove(id string) (MoveFile, error)

	Key(ctx context.Context) (BackupKeyFacts, error)
	ShowKey(ctx context.Context) (BackupKeyText, error)
	// CheckKey also notes the present key as saved when it is the one typed.
	CheckKey(ctx context.Context, typed string) (BackupKeyAnswer, error)
	// KeySaved is the owner's word for the key with this id.
	KeySaved(ctx context.Context, id string) error
	// PutKey puts the saved key back where the one on this server is broken; ErrKey when it does not open the backups.
	PutKey(ctx context.Context, typed string) (BackupKeyFacts, error)
	ChangeKey(ctx context.Context) (BackupKeyFacts, error)
	// StartOver makes a new key and new areas, backs up into them and then deletes the old ones, each once its place has a new backup; at once when the key was stolen.
	StartOver(ctx context.Context, stolen bool) (BackupKeyFacts, error)
}
