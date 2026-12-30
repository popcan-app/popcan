package serverapps

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

type (
	// VersionPath and UploadPath are exported because the reader of requests passes over embedded types that are not.
	VersionPath struct {
		AppPath
		Version string `query:"version" maxLength:"64" doc:"Empty for the newest"`
	}
	UploadPath struct {
		AppPath
		ID string `path:"id" maxLength:"40"`
	}
	rawOut struct {
		ContentType string `header:"Content-Type"`
		Disposition string `header:"Content-Disposition"`
		NoSniff     string `header:"X-Content-Type-Options"`
		Body        []byte
	}
)

func rawAnswer(kind string, data []byte, err error) (*rawOut, error) {
	if err != nil {
		return nil, errHTTP(err)
	}
	return &rawOut{kind, "attachment", "nosniff", data}, nil
}

func gives(o huma.Operation, kind string) huma.Operation {
	o.Responses = map[string]*huma.Response{"200": {Description: "Raw bytes", Content: map[string]*huma.MediaType{kind: {}}}}
	return o
}

func upTo(o huma.Operation, n int64) huma.Operation {
	o.MaxBodyBytes = n
	return o
}

func registerFiles(s *api.Server, svc FileService, op operation) {
	const (
		bytes = "application/octet-stream"
		zip   = "application/zip"
	)
	api.Register(s, op("server-apps-files-list", http.MethodGet, "/{app}/files", "The owner's own files beside the compose file of an app", ScopeRead),
		func(ctx context.Context, in *VersionPath) (*body[ServerAppOwnFiles], error) {
			return answer(svc.OwnFiles(ctx, in.App, in.Version))
		})
	api.Register(s, gives(op("server-apps-files-read", http.MethodGet, "/{app}/files/content", "What is in one of them", ScopeRead), bytes),
		func(ctx context.Context, in *struct {
			VersionPath
			Path string `query:"path" required:"true" maxLength:"200"`
		},
		) (*rawOut, error) {
			data, err := svc.OwnFile(ctx, in.App, in.Version, in.Path)
			return rawAnswer(bytes, data, err)
		})
	api.Register(s, upTo(op("server-apps-files-upload", http.MethodPost, "/{app}/files/uploads", "Send a file for a change to come; the body is its bytes, up to 2 MiB. It goes after a day when no change names it", ScopeDraft), spec.MaxFile),
		func(ctx context.Context, in *struct {
			AppPath
			RawBody []byte
		},
		) (*body[ServerAppUpload], error) {
			return answer(svc.Upload(ctx, in.App, in.RawBody, byOf(ctx)))
		})
	type edit struct {
		AppPath
		Body ServerAppEdit
	}
	const editBytes = 2 * spec.MaxFilesBytes
	api.Register(s, upTo(op("server-apps-files-check", http.MethodPost, "/{app}/files/check", "Say what would become of a change of the files; nothing is kept", ScopeDraft), editBytes),
		func(ctx context.Context, in *edit) (*body[ServerAppCheck], error) {
			return checked(ctx)(svc.CheckEdit(ctx, in.App, in.Body, byOf(ctx)))
		})
	api.Register(s, upTo(op("server-apps-files-change", http.MethodPost, "/{app}/files/change", "Put, mark, rename and remove files, and change the compose file with them, as one version with its plan. Nothing that runs changes", ScopeDraft), editBytes),
		func(ctx context.Context, in *edit) (*body[ServerAppCheck], error) {
			return checked(ctx)(svc.Edit(ctx, in.App, in.Body, byOf(ctx)))
		})

	api.Register(s, op("server-apps-history", http.MethodGet, "/{app}/history", "The versions of the files of an app, the newest first", ScopeRead),
		func(ctx context.Context, in *struct {
			AppPath
			Before string `query:"before" maxLength:"64"`
		},
		) (*body[ServerAppHistory], error) {
			return answer(svc.History(ctx, in.App, in.Before))
		})
	api.Register(s, op("server-apps-history-diff", http.MethodGet, "/{app}/history/diff", "What differs between two versions of the files", ScopeRead),
		func(ctx context.Context, in *struct {
			AppPath
			From string `query:"from" maxLength:"64" doc:"Empty for the version before, runs for the one the app runs from"`
			To   string `query:"to" maxLength:"64" doc:"Empty for the newest"`
		},
		) (*body[ServerAppDiff], error) {
			return answer(svc.Differences(ctx, in.App, in.From, in.To))
		})
	api.Register(s, op("server-apps-history-back", http.MethodPost, "/{app}/history/back", "Make the files of an older version the newest draft. Nothing that runs changes, and data stays as it is", ScopeDraft),
		func(ctx context.Context, in *struct {
			AppPath
			Body struct {
				Version string `json:"version" minLength:"1" maxLength:"64"`
			}
		},
		) (*body[ServerAppCheck], error) {
			return checked(ctx)(svc.PutBack(ctx, in.App, in.Body.Version, byOf(ctx)))
		})

	api.Register(s, op("server-apps-data", http.MethodGet, "/{app}/data", "What is in a folder of the app's own data (owner only)", ""),
		func(ctx context.Context, in *struct {
			AppPath
			Path string `query:"path" maxLength:"1000"`
		},
		) (*body[ServerAppData], error) {
			return answer(svc.Data(ctx, in.App, in.Path))
		})
	api.Register(s, op("server-apps-data-upload", http.MethodPost, "/{app}/data/uploads", "Begin to send a large file into the app's own folder (owner only)", ""),
		func(ctx context.Context, in *struct {
			AppPath
			Body ServerAppDataStart
		},
		) (*body[ServerAppDataUpload], error) {
			return answer(svc.StartData(ctx, in.App, in.Body))
		})
	api.Register(s, op("server-apps-data-upload-get", http.MethodGet, "/{app}/data/uploads/{id}", "How much of it is there, to go on after a break (owner only)", ""),
		func(ctx context.Context, in *UploadPath) (*body[ServerAppDataUpload], error) {
			return answer(svc.DataUpload(ctx, in.App, in.ID))
		})
	api.Register(s, upTo(op("server-apps-data-upload-part", http.MethodPatch, "/{app}/data/uploads/{id}", "Send the next part, up to 16 MiB; the body is its bytes (owner only)", ""), MaxDataPart),
		func(ctx context.Context, in *struct {
			UploadPath
			At      int64 `query:"at" minimum:"0" doc:"Where in the file it begins; 409 changed when that is not where the last one ended"`
			RawBody []byte
		},
		) (*body[ServerAppDataUpload], error) {
			return answer(svc.PutData(ctx, in.App, in.ID, in.At, in.RawBody))
		})
	api.Register(s, op("server-apps-data-upload-finish", http.MethodPost, "/{app}/data/uploads/{id}/finish", "Give the whole file its name and answer the folder it is in (owner only)", ""),
		func(ctx context.Context, in *UploadPath) (*body[ServerAppData], error) {
			return answer(svc.FinishData(ctx, in.App, in.ID))
		})
	api.Register(s, op("server-apps-data-upload-stop", http.MethodDelete, "/{app}/data/uploads/{id}", "Stop sending and drop what is there (owner only)", ""),
		func(ctx context.Context, in *UploadPath) (*none, error) {
			return nil, errHTTP(svc.StopData(ctx, in.App, in.ID))
		})

	api.Register(s, gives(op("server-apps-export", http.MethodGet, "/{app}/export", "The compose file of an app and the files beside it, packed. No password and no data (owner only)", ""), zip),
		func(ctx context.Context, in *struct {
			VersionPath
			Answers bool `query:"answers" doc:"With the values the owner gave for what the file leaves open"`
		},
		) (*rawOut, error) {
			data, err := svc.Export(ctx, in.App, in.Version, in.Answers)
			return rawAnswer(zip, data, err)
		})
	api.Register(s, upTo(op("server-apps-import", http.MethodPost, "/{app}/import", "Make a draft of a packed app; the body is the zip, up to 12 MiB. Nothing runs from it (owner only)", ""), MaxPackage),
		func(ctx context.Context, in *struct {
			AppPath
			RawBody []byte
		},
		) (*body[ServerAppPackage], error) {
			return answer(svc.Import(ctx, in.App, in.RawBody, byOf(ctx)))
		})
}
