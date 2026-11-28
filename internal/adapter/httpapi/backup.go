package httpapi

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"
)

// BackupService exports the whole database and replaces it from a file.
type BackupService interface {
	Export(ctx context.Context, w io.Writer) error
	Restore(ctx context.Context, r io.Reader) error
}

// maxRestoreBytes is the biggest backup the restore accepts.
const maxRestoreBytes = 256 << 20

// RestoreInput is the request of PUT /backup: the database file as the raw body.
type RestoreInput struct {
	RawBody []byte `contentType:"application/octet-stream"`
}

func registerBackup(api huma.API, svc BackupService) {
	huma.Register(api, huma.Operation{
		OperationID: "export-backup",
		Method:      http.MethodGet,
		Path:        "/backup",
		Summary:     "Download a copy of the whole database",
		Description: "A single SQLite file with everything: restore it here or on another installation.",
		Tags:        []string{tagBackup},
		Responses: map[string]*huma.Response{
			"200": {
				Description: "The database file",
				Headers:     map[string]*huma.Param{"Content-Disposition": {Schema: &huma.Schema{Type: "string"}}},
				Content:     map[string]*huma.MediaType{"application/octet-stream": {Schema: &huma.Schema{Type: "string", Format: "binary"}}},
			},
		},
	}, func(ctx context.Context, _ *struct{}) (*huma.StreamResponse, error) {
		return &huma.StreamResponse{Body: func(hctx huma.Context) {
			hctx.SetHeader("Content-Type", "application/octet-stream")
			hctx.SetHeader("Content-Disposition", `attachment; filename="quri-`+time.Now().Format("2006-01-02")+`.db"`)
			hctx.SetHeader("Cache-Control", "no-store")
			if err := svc.Export(ctx, hctx.BodyWriter()); err != nil {
				// The status line is already out; the broken download is the signal.
				slog.ErrorContext(ctx, "export backup", "error", err)
			}
		}}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID:   "restore-backup",
		Method:        http.MethodPut,
		Path:          "/backup",
		Summary:       "Replace all the data with a copy",
		Description:   "Everything currently stored is replaced by the contents of the uploaded database (a file from GET /backup, from this or another installation). The previous data is kept as income.db.before-restore next to the database.",
		Tags:          []string{tagBackup},
		DefaultStatus: http.StatusNoContent,
		MaxBodyBytes:  maxRestoreBytes,
		Errors:        []int{http.StatusUnprocessableEntity},
	}, func(ctx context.Context, in *RestoreInput) (*struct{}, error) {
		if err := svc.Restore(ctx, bytes.NewReader(in.RawBody)); err != nil {
			return nil, toHTTPError(ctx, "restore backup", err)
		}
		return nil, nil
	})
}
