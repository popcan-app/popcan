package serverapps

import (
	"context"
	"errors"

	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

// filesReachMachines is false until a runtime can take the owner's own files. Until then a file that uses one makes no
// plan: a container without them would start with the settings of its image.
const filesReachMachines = false

var (
	// ErrFilesFull: more own files, or larger ones, than are kept for one app or for all.
	ErrFilesFull = errors.New("serverapps: these are more or larger files than Popcan keeps for an app; put large things into the app's own folder")
	// ErrName: a file cannot have this name.
	ErrName = errors.New("serverapps: a file cannot have this name")
	// ErrFileThere: a file would take the place of another one, and nobody said it may.
	ErrFileThere = errors.New("serverapps: a file of this name is there already")
)

const (
	CodeFilesFull = "files-full"
	CodeName      = "name"
	CodeFileThere = "there"

	// MaxDataPart is one piece of an upload into the app's own folder. Proxies and tunnels take no body over 100 MB.
	MaxDataPart = 16 << 20
	// MaxFileChanges is how many changes one request brings, enough for every file of an app.
	MaxFileChanges = 2 * spec.MaxFiles
	// MaxPackage is the largest file of an app that is brought in, packed.
	MaxPackage = 12 << 20
	// MaxAgentBytesAnHour holds everybody but the owner: each version of a file stays in git for good.
	MaxAgentBytesAnHour = 20 << 20
	maxVersions         = 100
)

// ServerAppOwnFile is one of the owner's own files beside the compose file.
type ServerAppOwnFile struct {
	Path string `json:"path" doc:"Its name below ./files/, with the folders it is in"`
	Size int64  `json:"size"`
	Text bool   `json:"text" doc:"It can be shown and changed as text"`
	Run  bool   `json:"run" doc:"It is marked as a program, as scripts have to be"`
	Used bool   `json:"used" doc:"The compose file of this version uses it"`
	Fill bool   `json:"fill" doc:"Values are put into it on the server"`
}

type ServerAppOwnFiles struct {
	Version string             `json:"version" doc:"Which version of the app's files this is, the base of a change"`
	Files   []ServerAppOwnFile `json:"files"`
	// Size and Most are of all of them together.
	Size int64 `json:"size"`
	Most int64 `json:"most" doc:"How many bytes Popcan keeps for one app"`
	// MostOne and MostFiles are for one file, and how many there may be.
	MostOne   int64 `json:"mostOne"`
	MostFiles int   `json:"mostFiles"`
}

type FileDo string

const (
	FilePut    FileDo = "put"
	FileMark   FileDo = "mark"
	FileRename FileDo = "rename"
	FileRemove FileDo = "remove"
)

// ServerAppFileChange is one change. All of a request are made in their order, or none.
type ServerAppFileChange struct {
	Do     FileDo  `json:"do" enum:"put,mark,rename,remove" doc:"rename and remove take a folder too, with all that is in it"`
	Path   string  `json:"path" minLength:"1" maxLength:"200"`
	To     string  `json:"to,omitempty" maxLength:"200" doc:"The new name, for rename. A name that is taken is an error"`
	Text   *string `json:"text,omitempty" maxLength:"2097152" doc:"What stands in it now, for put"`
	Upload string  `json:"upload,omitempty" maxLength:"40" doc:"What was sent with server-apps-files-upload, for put, in place of text"`
	Run    *bool   `json:"run,omitempty" doc:"Marks it as a program. Without it a file keeps its mark, and a new one gets it when it begins with #!"`
}

// ServerAppEdit is what an editor sends: all it changed, so that one version has the file and what lies beside it.
type ServerAppEdit struct {
	Base string `json:"base,omitempty" maxLength:"64" doc:"The version it was made from; 409 changed when it is no longer the newest. Empty for a new app"`
	// Files is nil when only files beside it change.
	Files   *ServerAppFiles       `json:"files,omitempty" doc:"The compose file, its changes and its answers; without it they stay"`
	Changes []ServerAppFileChange `json:"changes,omitempty" maxItems:"1000"`
}

// ServerAppUpload is a file on its way. It belongs to no version until a change names it, and goes after a day.
type ServerAppUpload struct {
	ID   string `json:"id"`
	Size int64  `json:"size"`
	Text bool   `json:"text"`
}

// ServerAppVersionOf is one version of the files of an app. Versions of its programs are ServerAppVersion.
type ServerAppVersionOf struct {
	Version string `json:"version"`
	At      int64  `json:"at"`
	By      string `json:"by" doc:"Who made it, as git has it"`
	Says    string `json:"says" doc:"The message of the commit"`
	// Files are the names that changed: compose.yaml, compose.override.yaml, answers.json, files/<name>.
	Files  []string `json:"files"`
	Newest bool     `json:"newest"`
	Runs   bool     `json:"runs" doc:"The app runs from it now"`
	Ran    bool     `json:"ran" doc:"The app ran from it once, so its plan is still known"`
}

type ServerAppHistory struct {
	Versions []ServerAppVersionOf `json:"versions" doc:"The newest first"`
	More     string               `json:"more,omitempty" doc:"The before of the next page; absent at the end"`
}

type ServerAppFileDiff struct {
	Path   string `json:"path"`
	Status string `json:"status" enum:"added,modified,deleted"`
	Patch  string `json:"patch" doc:"As git writes it; empty for a file that is not text"`
	Cut    bool   `json:"cut,omitempty" doc:"The patch was longer than what is here"`
	Text   bool   `json:"text"`
	Old    int64  `json:"old" doc:"Its size before"`
	New    int64  `json:"new" doc:"Its size after"`
	OldRun bool   `json:"oldRun,omitempty"`
	NewRun bool   `json:"newRun,omitempty"`
}

type ServerAppDiff struct {
	From  string              `json:"from"`
	To    string              `json:"to"`
	Files []ServerAppFileDiff `json:"files"`
}

// ServerAppDataEntry is something in the app's own folder.
type ServerAppDataEntry struct {
	Name   string `json:"name"`
	Folder bool   `json:"folder"`
	Size   int64  `json:"size"`
	At     int64  `json:"at"`
}

type ServerAppData struct {
	Path    string               `json:"path"`
	Entries []ServerAppDataEntry `json:"entries"`
	More    bool                 `json:"more,omitempty" doc:"The folder has more than is listed"`
	Free    int64                `json:"free" doc:"Room on the disk of its server, 0 when that is not known"`
}

type ServerAppDataStart struct {
	Path string `json:"path" minLength:"1" maxLength:"1000" doc:"Where it goes in the app's own folder. Folders that are missing are made"`
	Size int64  `json:"size" minimum:"0"`
	Over bool   `json:"over,omitempty" doc:"Take the place of a file that is there; otherwise that is 409 with the code there"`
}

// ServerAppDataUpload is a large file on its way into the app's own folder. It shows there under its name only when it is whole.
type ServerAppDataUpload struct {
	ID   string `json:"id"`
	Path string `json:"path"`
	Size int64  `json:"size"`
	Done int64  `json:"done" doc:"How much is there, where the next part begins"`
	Part int64  `json:"part" doc:"The largest part to send at once"`
}

type ServerAppPackage struct {
	// Kept is the draft the package became.
	Kept ServerAppCheck `json:"kept"`
	// Answers says that values the owner gave came along.
	Answers bool `json:"answers"`
}

// FileService is the files beside a compose file, their history, large things in the app's own folder, and the way of an
// app's files out and in.
type FileService interface {
	// OwnFiles lists a version, the newest for an empty one.
	OwnFiles(ctx context.Context, app, version string) (ServerAppOwnFiles, error)
	OwnFile(ctx context.Context, app, version, path string) ([]byte, error)
	Upload(ctx context.Context, app string, data []byte, by By) (ServerAppUpload, error)
	// CheckEdit says what would become of a change, Edit keeps it as one version with its plan, as PutDraft does.
	CheckEdit(ctx context.Context, app string, in ServerAppEdit, by By) (ServerAppCheck, error)
	Edit(ctx context.Context, app string, in ServerAppEdit, by By) (ServerAppCheck, error)

	History(ctx context.Context, app, before string) (ServerAppHistory, error)
	Differences(ctx context.Context, app, from, to string) (ServerAppDiff, error)
	// PutBack makes the files of an older version the newest draft. Nothing that runs changes, and no data goes back.
	PutBack(ctx context.Context, app, version string, by By) (ServerAppCheck, error)

	Data(ctx context.Context, app, path string) (ServerAppData, error)
	StartData(ctx context.Context, app string, in ServerAppDataStart) (ServerAppDataUpload, error)
	DataUpload(ctx context.Context, app, id string) (ServerAppDataUpload, error)
	// PutData adds a part. One that begins elsewhere than at Done is ErrChanged.
	PutData(ctx context.Context, app, id string, at int64, part []byte) (ServerAppDataUpload, error)
	FinishData(ctx context.Context, app, id string) (ServerAppData, error)
	StopData(ctx context.Context, app, id string) error

	Export(ctx context.Context, app, version string, answers bool) ([]byte, error)
	Import(ctx context.Context, app string, zip []byte, by By) (ServerAppPackage, error)
}

// withOwn gives files that say nothing of those beside them the ones of the newest version.
func (m *Manager) withOwn(ctx context.Context, app string, f ServerAppFiles) (ServerAppFiles, error) {
	if f.Own != nil || app == "" {
		return f, nil
	}
	now, err := m.o.Files.Get(ctx, app, "")
	if err != nil && !errors.Is(err, ErrNotFound) {
		return f, err
	}
	f.Own = now.Own
	return f, nil
}

func (m *Manager) OwnFiles(context.Context, string, string) (ServerAppOwnFiles, error) {
	return ServerAppOwnFiles{}, ErrNotBuilt
}

func (m *Manager) OwnFile(context.Context, string, string, string) ([]byte, error) {
	return nil, ErrNotBuilt
}

func (m *Manager) Upload(context.Context, string, []byte, By) (ServerAppUpload, error) {
	return ServerAppUpload{}, ErrNotBuilt
}

func (m *Manager) CheckEdit(context.Context, string, ServerAppEdit, By) (ServerAppCheck, error) {
	return ServerAppCheck{}, ErrNotBuilt
}

func (m *Manager) Edit(context.Context, string, ServerAppEdit, By) (ServerAppCheck, error) {
	return ServerAppCheck{}, ErrNotBuilt
}

func (m *Manager) History(context.Context, string, string) (ServerAppHistory, error) {
	return ServerAppHistory{}, ErrNotBuilt
}

func (m *Manager) Differences(context.Context, string, string, string) (ServerAppDiff, error) {
	return ServerAppDiff{}, ErrNotBuilt
}

func (m *Manager) PutBack(context.Context, string, string, By) (ServerAppCheck, error) {
	return ServerAppCheck{}, ErrNotBuilt
}

func (m *Manager) Data(context.Context, string, string) (ServerAppData, error) {
	return ServerAppData{}, ErrNotBuilt
}

func (m *Manager) StartData(context.Context, string, ServerAppDataStart) (ServerAppDataUpload, error) {
	return ServerAppDataUpload{}, ErrNotBuilt
}

func (m *Manager) DataUpload(context.Context, string, string) (ServerAppDataUpload, error) {
	return ServerAppDataUpload{}, ErrNotBuilt
}

func (m *Manager) PutData(context.Context, string, string, int64, []byte) (ServerAppDataUpload, error) {
	return ServerAppDataUpload{}, ErrNotBuilt
}

func (m *Manager) FinishData(context.Context, string, string) (ServerAppData, error) {
	return ServerAppData{}, ErrNotBuilt
}

func (m *Manager) StopData(context.Context, string, string) error { return ErrNotBuilt }

func (m *Manager) Export(context.Context, string, string, bool) ([]byte, error) {
	return nil, ErrNotBuilt
}

func (m *Manager) Import(context.Context, string, []byte, By) (ServerAppPackage, error) {
	return ServerAppPackage{}, ErrNotBuilt
}
