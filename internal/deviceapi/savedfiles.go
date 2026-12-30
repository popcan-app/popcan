package deviceapi

import (
	"context"
	"encoding/json"
	"slices"
)

const (
	FeatureFilesSaved = "filesSaved"
	FeatureFileUsers  = "fileUsers"
	EventFilesSaved   = "files.saved"

	MaxFilesSaved  = 50
	MaxFilesRecent = 500

	SavedPrint    = "print"
	SavedDownload = "download"
	SavedByApp    = "saved"

	maxSavedType = 255
	maxSavedLine = 4 << 20
)

// SavedFile is a file that became whole in the shared storage of an Android profile. Path and Type come from apps and
// strangers. Package is empty when the phone does not know it.
type SavedFile struct {
	ID      int64  `json:"id"`
	User    int    `json:"user,omitempty"`
	Package string `json:"package,omitempty"`
	Kind    string `json:"kind"`
	Path    string `json:"path"`
	Type    string `json:"type,omitempty"`
	Size    int64  `json:"size"`
	Time    int64  `json:"time"`
	// Own is a file this server wrote itself.
	Own bool `json:"own,omitempty"`
}

// SavedFiles are the oldest first. Last is the newest id the phone gave, More says that others follow.
type SavedFiles struct {
	Files []SavedFile `json:"files"`
	Last  int64       `json:"last"`
	More  bool        `json:"more,omitempty"`
}

// DecodeSavedFiles reads the event and the answer of FilesRecent. A file with a path or an app there cannot be is left out.
func DecodeSavedFiles(data []byte, most int) (SavedFiles, error) {
	var w struct {
		Files []json.RawMessage `json:"files"`
		Last  int64             `json:"last"`
		More  bool              `json:"more"`
	}
	if len(data) > maxSavedLine || json.Unmarshal(data, &w) != nil || w.Last < 0 || w.Last > 1<<53 || len(w.Files) > most {
		return SavedFiles{}, ErrProtocol
	}
	out := SavedFiles{Files: []SavedFile{}, Last: w.Last, More: w.More}
	for _, raw := range w.Files {
		var f SavedFile
		if json.Unmarshal(raw, &f) != nil || f.ID <= 0 || f.ID > w.Last || !ValidProfileUser(f.User) || f.Package != "" && !ValidPackage(f.Package) ||
			!slices.Contains([]string{SavedPrint, SavedDownload, SavedByApp}, f.Kind) {
			continue
		}
		p, err := CleanPath(f.Path)
		if err != nil || p == "/" {
			continue
		}
		f.Path = p
		if len(f.Type) > maxSavedType {
			f.Type = ""
		}
		f.Size, f.Time = min(max(f.Size, 0), MaxFileSize), min(max(f.Time, 0), 1<<53)
		out.Files = append(out.Files, f)
	}
	slices.SortStableFunc(out.Files, func(a, b SavedFile) int { return int(min(max(a.ID-b.ID, -1), 1)) })
	return out, nil
}

// FilesRecent answers the files saved after the one with this id.
func (c *Client) FilesRecent(ctx context.Context, after int64) (SavedFiles, error) {
	if after < 0 {
		return SavedFiles{}, ErrInvalid
	}
	var raw json.RawMessage
	if err := c.Call(ctx, "files.recent", map[string]any{"after": after, "limit": MaxFilesRecent}, &raw); err != nil {
		return SavedFiles{}, err
	}
	return DecodeSavedFiles(raw, MaxFilesRecent)
}

// FilesOf is the same connection for the files of an Android profile.
func (c *Client) FilesOf(user int) *Client { return &Client{link: c.link, as: c.as, files: user} }

// filesCall is Call with the profile whose storage is meant.
func (c *Client) filesCall(ctx context.Context, method string, params map[string]any, out any) error {
	if c.files > 0 {
		if !c.hello.Has(FeatureFileUsers) {
			return &Error{Code: "unsupported"}
		}
		params["user"] = c.files
	}
	return c.Call(ctx, method, params, out)
}
