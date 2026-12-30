package agent

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"math"
	"mime"
	"net/http"
	"path"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/agenttools/images"
	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/assets"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/ids"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/textcap"
	"github.com/popcan-app/popcan/internal/toolbox"
)

const (
	MaxFileBytes     = 20 << 20
	MaxMessageFiles  = 10
	MaxChatFiles     = 50
	MaxChatFileBytes = 100 << 20
	// MaxFilesBytes is what the files of all chats may take together.
	MaxFilesBytes = 2 << 30
	// MaxUnsentFiles is how many uploads that are in no message yet one uploader keeps; the oldest go first.
	MaxUnsentFiles = 30
	unsentTTL      = 24 * time.Hour
	maxFileUploads = 4
	maxFileName    = 200

	pictureSide     = 1568
	maxPictureBytes = 1 << 20
	// The newest pictures of a chat go to the model with every request, up to these; it can read the others again.
	maxShownPictures = 12
	maxShownBytes    = 10 << 20

	FilePicture = "picture"
	FileText    = "text"
	FileOther   = "other"
)

// ChatFile is a file attached to a message.
type ChatFile struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Type string `json:"type" doc:"The media type its bytes have"`
	Kind string `json:"kind" enum:"picture,text,other"`
	Size int64  `json:"size"`
}

// Attached are uploaded files for a message; only who uploaded them can send them.
type Attached struct {
	By  string
	IDs []string
}

func fileName(name string) string {
	name = strings.Map(func(r rune) rune {
		if r == '/' || deviceapi.HostileRune(r) {
			return '_'
		}
		return r
	}, textcap.Line(name, 1000))
	if strings.Trim(name, ". ") == "" {
		return "file"
	}
	ext := path.Ext(name)
	if len(ext) > 20 {
		ext = ""
	}
	stem := strings.TrimSuffix(name, ext)
	for len(stem)+len(ext) > maxFileName {
		_, n := utf8.DecodeLastRuneInString(stem)
		stem = stem[:len(stem)-n]
	}
	return stem + ext
}

func isText(data []byte) bool {
	return utf8.Valid(data) && bytes.IndexFunc(data, func(r rune) bool {
		return unicode.IsControl(r) && !strings.ContainsRune("\t\n\r\f", r)
	}) < 0
}

// picture is an upload as models take it: decoded, turned upright, no larger than they look at.
func picture(data []byte) ([]byte, string, bool) {
	clean, kind, _, err := assets.Normalize(data)
	if err != nil {
		return nil, "", false
	}
	img, info, err := images.Decode(clean)
	if err != nil {
		return nil, "", false
	}
	if max(info.Width, info.Height) > pictureSide {
		if img, err = images.Thumb(img, pictureSide); err != nil {
			return nil, "", false
		}
		if clean, err = images.Encode(img, info.Format, 85); err != nil {
			return nil, "", false
		}
	}
	if len(clean) > maxPictureBytes {
		if clean, err = images.Encode(img, "jpeg", 80); err != nil {
			return nil, "", false
		}
		kind = "image/jpeg"
	}
	return clean, kind, true
}

func (s *Service) dropUnsent(ctx context.Context) {
	_ = s.d.Q.DropOldUnsentAgentFiles(ctx, s.d.Now().Add(-unsentTTL).Unix())
}

func (s *Service) sweepUnsent(ctx context.Context) {
	t := time.NewTicker(time.Hour)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			s.dropUnsent(ctx)
		}
	}
}

// ForgetUploads drops every file that is in no message yet.
func (s *Service) ForgetUploads(ctx context.Context) error {
	if s.d.Q.DropOldUnsentAgentFiles(ctx, math.MaxInt64) != nil {
		return ErrStorage
	}
	return nil
}

// Upload keeps a file for a message that is still being written.
func (s *Service) Upload(ctx context.Context, by, name string, data []byte) (ChatFile, error) {
	if by == "" {
		return ChatFile{}, ErrInvalid
	}
	if len(data) == 0 {
		return ChatFile{}, ErrFileEmpty
	}
	if len(data) > MaxFileBytes {
		return ChatFile{}, ErrFileSize
	}
	s.dropUnsent(ctx)
	f := ChatFile{ID: ids.New("att_"), Name: fileName(name), Kind: FileOther, Size: int64(len(data))}
	f.Type, _, _ = strings.Cut(http.DetectContentType(data), ";")
	row := db.InsertAgentFileParams{ID: f.ID, Uploader: by, Name: f.Name, Size: f.Size, CreatedAt: s.d.Now().Unix(), Data: data}
	if pic, kind, ok := picture(data); ok {
		f.Kind, row.Picture, row.PictureMime = FilePicture, pic, kind
	} else if isText(data) {
		f.Kind, f.Type = FileText, "text/plain"
	}
	row.Kind, row.Mime = f.Kind, f.Type
	s.uploading.Lock()
	defer s.uploading.Unlock()
	if used, err := s.d.Q.AgentFilesSize(ctx); err != nil {
		return ChatFile{}, ErrStorage
	} else if used+f.Size > MaxFilesBytes {
		return ChatFile{}, ErrFilesSpace
	}
	if s.d.Q.InsertAgentFile(ctx, row) != nil {
		return ChatFile{}, ErrStorage
	}
	_ = s.d.Q.KeepNewestUnsentAgentFiles(ctx, db.KeepNewestUnsentAgentFilesParams{Uploader: by, Keep: MaxUnsentFiles})
	return f, nil
}

// DropUpload forgets a file that is in no message yet.
func (s *Service) DropUpload(ctx context.Context, by, id string) error {
	n, err := s.d.Q.DeleteUnsentAgentFile(ctx, db.DeleteUnsentAgentFileParams{ID: id, Uploader: by})
	switch {
	case err != nil:
		return ErrStorage
	case n == 0:
		return ErrFileGone
	}
	return nil
}

// checkFiles says whether a chat takes these files; chat is empty for one that is not made yet.
func (s *Service) checkFiles(ctx context.Context, chat string, att Attached) ([]ChatFile, error) {
	if len(att.IDs) == 0 {
		return nil, nil
	}
	if len(att.IDs) > MaxMessageFiles {
		return nil, ErrFilesFull
	}
	out := make([]ChatFile, 0, len(att.IDs))
	size := int64(0)
	for i, id := range att.IDs {
		if slices.Contains(att.IDs[:i], id) {
			return nil, ErrInvalid
		}
		r, err := s.d.Q.UnsentAgentFile(ctx, db.UnsentAgentFileParams{ID: id, Uploader: att.By})
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrFileGone
		}
		if err != nil {
			return nil, ErrStorage
		}
		size += r.Size
		out = append(out, ChatFile{ID: r.ID, Name: r.Name, Type: r.Mime, Kind: r.Kind, Size: r.Size})
	}
	has, err := s.d.Q.AgentFilesOfChat(ctx, chat)
	if err != nil {
		return nil, ErrStorage
	}
	if has.Files+int64(len(out)) > MaxChatFiles || has.Bytes+size > MaxChatFileBytes {
		return nil, ErrFilesFull
	}
	return out, nil
}

func (s *Service) claimFiles(ctx context.Context, chat string, att Attached, files []ChatFile) error {
	for i, f := range files {
		n, err := s.d.Q.ClaimAgentFile(ctx, db.ClaimAgentFileParams{Chat: chat, ID: f.ID, Uploader: att.By})
		if err != nil || n == 0 {
			s.releaseFiles(ctx, chat, files[:i])
			if err != nil {
				return ErrStorage
			}
			return ErrFileGone
		}
	}
	return nil
}

func (s *Service) releaseFiles(ctx context.Context, chat string, files []ChatFile) {
	for _, f := range files {
		_ = s.d.Q.ReleaseAgentFile(context.WithoutCancel(ctx), db.ReleaseAgentFileParams{At: s.d.Now().Unix(), ID: f.ID, Chat: chat})
	}
}

func (s *Service) chatFile(ctx context.Context, chat, id string) (db.ChatAgentFileRow, error) {
	r, err := s.d.Q.ChatAgentFile(ctx, db.ChatAgentFileParams{ID: id, Chat: chat})
	if errors.Is(err, sql.ErrNoRows) {
		return r, ErrNotFound
	}
	if err != nil {
		return r, ErrStorage
	}
	return r, nil
}

// File is a file of a chat with its bytes.
func (s *Service) File(ctx context.Context, chat, id string) (ChatFile, []byte, error) {
	r, err := s.chatFile(ctx, chat, id)
	if err != nil {
		return ChatFile{}, nil, err
	}
	data, err := s.d.Q.ChatAgentFileData(ctx, db.ChatAgentFileDataParams{ID: id, Chat: chat})
	if err != nil {
		return ChatFile{}, nil, ErrStorage
	}
	return ChatFile{ID: r.ID, Name: r.Name, Type: r.Mime, Kind: r.Kind, Size: r.Size}, data, nil
}

// FilePicture is a picture of a chat as models get it.
func (s *Service) FilePicture(ctx context.Context, chat, id string) ([]byte, string, error) {
	r, err := s.chatFile(ctx, chat, id)
	if err != nil {
		return nil, "", err
	}
	if r.Kind != FilePicture {
		return nil, "", ErrNotFound
	}
	data, err := s.d.Q.ChatAgentFilePicture(ctx, db.ChatAgentFilePictureParams{ID: id, Chat: chat})
	if err != nil {
		return nil, "", ErrStorage
	}
	return data, r.PictureMime, nil
}

// ReadFile is a file as the agent of its chat reads it, a text from offset on.
func (s *Service) ReadFile(ctx context.Context, chat, id string, offset int64) (toolbox.Attachment, error) {
	r, err := s.chatFile(ctx, chat, id)
	if errors.Is(err, ErrNotFound) {
		return toolbox.Attachment{}, toolbox.ErrNoAttachment
	}
	if err != nil {
		return toolbox.Attachment{}, err
	}
	out := toolbox.Attachment{Name: r.Name, Type: r.Mime, Size: r.Size}
	switch r.Kind {
	case FilePicture:
		data, kind, err := s.FilePicture(ctx, chat, id)
		if err != nil {
			return toolbox.Attachment{}, err
		}
		out.Picture = &toolbox.Image{MIME: kind, Data: data}
	case FileText:
		if offset < 0 || offset >= r.Size {
			return toolbox.Attachment{}, toolbox.ErrArgs
		}
		part, err := s.d.Q.ChatAgentFilePart(ctx, db.ChatAgentFilePartParams{Start: offset + 1, Length: toolbox.MaxAttachmentPiece, ID: id, Chat: chat})
		if err != nil {
			return toolbox.Attachment{}, ErrStorage
		}
		end := offset + int64(len(part))
		if end < r.Size {
			cut := len(part)
			for i := 1; i < utf8.UTFMax && i <= len(part); i++ {
				if at := len(part) - i; utf8.RuneStart(part[at]) {
					if !utf8.FullRune(part[at:]) {
						cut = at
					}
					break
				}
			}
			end, part = offset+int64(cut), part[:cut]
			out.Next = end
		}
		out.Text = strings.ToValidUTF8(string(part), "�")
	}
	return out, nil
}

func fileLine(f ChatFile) string {
	b, _ := json.Marshal(f)
	return string(b)
}

// fileText tells the agent about an attached file. shown says that its picture follows.
func fileText(f ChatFile, shown bool) string {
	next := "It is neither text nor a picture Popcan can show you. attachment_to_phone puts it on the phone, where an app may open it."
	switch {
	case shown:
		next = "The picture follows and belongs to this data."
	case f.Kind == FilePicture:
		next = "Look at it with attachment_read."
	case f.Kind == FileText:
		next = "Read it with attachment_read."
	}
	return toolbox.FramedAttachment(fileLine(f)) + "\n" + next
}

// withFiles gives the model the attached files of a history: what they are, and the newest pictures themselves.
func (s *Service) withFiles(ctx context.Context, chat string, history []Message) []Message {
	pictures, size := 0, 0
	for m := len(history) - 1; m >= 0; m-- {
		if !slices.ContainsFunc(history[m].Content, func(b Block) bool { return b.Type == BlockFile }) {
			continue
		}
		var out []Block
		for _, b := range slices.Backward(history[m].Content) {
			if b.Type != BlockFile {
				out = append(out, b)
				continue
			}
			if b.File == nil {
				continue
			}
			shown := false
			if b.File.Kind == FilePicture && pictures < maxShownPictures {
				if data, kind, err := s.FilePicture(ctx, chat, b.File.ID); err == nil && size+len(data) <= maxShownBytes {
					pictures, size, shown = pictures+1, size+len(data), true
					out = append(out, Block{Type: BlockImage, MIME: kind, Data: data})
				}
			}
			out = append(out, Block{Type: BlockText, Text: fileText(*b.File, shown)})
		}
		slices.Reverse(out)
		history[m].Content = out
	}
	return history
}

// withoutPictures takes the pictures out of a history a model refused, and says whether there were any.
func withoutPictures(history []Message) bool {
	found := false
	drop := func(blocks []Block) {
		for i, b := range blocks {
			if b.Type == BlockImage {
				blocks[i] = Block{Type: BlockText, Text: "(This model does not take the picture. Tell the owner so if the task needs it.)"}
				found = true
			}
		}
	}
	for _, m := range history {
		drop(m.Content)
		for _, b := range m.Content {
			drop(b.Content)
		}
	}
	return found
}

func uploader(ctx context.Context) string {
	p, ok := api.PrincipalFrom(ctx)
	switch {
	case !ok:
		return ""
	case p.Kind == "owner":
		return "owner"
	case p.TokenID == "":
		return ""
	}
	return "token:" + p.TokenID
}

func attached(ctx context.Context, ids []string) Attached {
	return Attached{By: uploader(ctx), IDs: ids}
}

func fileErr(w http.ResponseWriter, err error) {
	status, msg := http.StatusInternalServerError, "internal error"
	if se, ok := errors.AsType[huma.StatusError](err); ok {
		status, msg = se.GetStatus(), se.Error()
	}
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"status": status, "title": http.StatusText(status), "detail": msg})
}

func (s *Service) upload(w http.ResponseWriter, r *http.Request) {
	if r.ContentLength < 0 {
		fileErr(w, huma.Error411LengthRequired("Content-Length is required"))
		return
	}
	if r.ContentLength > MaxFileBytes {
		fileErr(w, errHTTP(ErrFileSize))
		return
	}
	select {
	case s.uploads <- struct{}{}:
		defer func() { <-s.uploads }()
	default:
		fileErr(w, huma.Error503ServiceUnavailable("too many transfers"))
		return
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, MaxFileBytes))
	if err != nil || int64(len(data)) != r.ContentLength {
		fileErr(w, huma.Error400BadRequest("the body was cut off"))
		return
	}
	f, err := s.Upload(r.Context(), uploader(r.Context()), r.URL.Query().Get("name"), data)
	if err != nil {
		fileErr(w, errHTTP(err))
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(f)
}

func (s *Service) download(w http.ResponseWriter, r *http.Request) {
	chat, id := r.PathValue("id"), r.PathValue("file")
	h := w.Header()
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Security-Policy", "default-src 'none'; sandbox")
	h.Set("Cross-Origin-Resource-Policy", "same-origin")
	h.Set("Cache-Control", "private, no-store")
	if r.URL.Query().Get("picture") == "true" {
		data, kind, err := s.FilePicture(r.Context(), chat, id)
		if err != nil {
			fileHTTP(w, err)
			return
		}
		h.Set("Content-Type", kind)
		h.Set("Content-Length", strconv.Itoa(len(data)))
		_, _ = w.Write(data)
		return
	}
	f, data, err := s.File(r.Context(), chat, id)
	if err != nil {
		fileHTTP(w, err)
		return
	}
	h.Set("Content-Type", "application/octet-stream")
	h.Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": f.Name}))
	h.Set("Content-Length", strconv.Itoa(len(data)))
	_, _ = w.Write(data)
}

func fileHTTP(w http.ResponseWriter, err error) {
	if errors.Is(err, ErrNotFound) {
		fileErr(w, huma.Error404NotFound("no such file in this chat"))
		return
	}
	fileErr(w, errHTTP(err))
}

func registerFiles(s *api.Server, svc *Service) {
	const path = "/api/v1/agent/files"
	tags := []string{"Agent"}
	up := api.Scoped(huma.Operation{OperationID: "agent-file-upload", Method: http.MethodPost, Path: path, Summary: "Upload a file for a message to an agent; the body is the raw bytes, up to 20 MiB, and Content-Length is required", Description: "The answer's id goes into files of agent-chat-create or agent-chat-send. A file that is in no message is forgotten after a day.", Tags: tags}, "agent.chat")
	up.Parameters = []*huma.Param{{Name: "name", In: "query", Required: true, Schema: &huma.Schema{Type: "string", MaxLength: new(1000)}}}
	up.RequestBody = &huma.RequestBody{Required: true, Content: map[string]*huma.MediaType{"application/octet-stream": {}}}
	up.Responses = map[string]*huma.Response{"200": {Description: "Kept", Content: map[string]*huma.MediaType{"application/json": {Schema: s.API.OpenAPI().Components.Schemas.Schema(reflect.TypeFor[ChatFile](), true, "")}}}}
	s.API.OpenAPI().AddOperation(&up)
	s.Mux.Handle("POST "+path, s.Raw("agent.chat", svc.upload))
	s.Mux.Handle("GET /api/v1/agent/chats/{id}/files/{file}", s.Raw("agent.read", svc.download))
	api.Register(s, api.Scoped(huma.Operation{OperationID: "agent-file-delete", Method: http.MethodDelete, Path: path + "/{id}", Summary: "Forget an uploaded file that is in no message yet", Tags: tags}, "agent.chat"),
		func(ctx context.Context, in *struct {
			ID string `path:"id" maxLength:"40"`
		},
		) (*struct{}, error) {
			return &struct{}{}, errHTTP(svc.DropUpload(ctx, uploader(ctx), in.ID))
		})
}
