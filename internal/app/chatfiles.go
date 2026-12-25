package app

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/agent"
	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/api/filesapi"
	"github.com/popcan-app/popcan/internal/toolbox"
)

const phoneDownloads = "/Download"

// chatFiles reaches the agent, which is made after the tools that call it.
type chatFiles struct{ a *App }

func (x chatFiles) Read(ctx context.Context, chat, id string, offset int64) (toolbox.Attachment, error) {
	return x.a.Agents.Agent.ReadFile(ctx, chat, id, offset)
}

func (x chatFiles) ToPhone(ctx context.Context, chat, id string) (string, error) {
	f, data, err := x.a.Agents.Agent.File(ctx, chat, id)
	if errors.Is(err, agent.ErrNotFound) {
		return "", toolbox.ErrNoAttachment
	}
	if err != nil {
		return "", err
	}
	if x.a.Files == nil || x.a.Fleet == nil || !x.a.Fleet.Ready() {
		return "", fmt.Errorf("%w: the phone is off; attachment_read works without it", agenttools.ErrUnavailable)
	}
	path, err := x.a.Files.Put(ctx, phoneDownloads, f.Name, f.Size, bytes.NewReader(data))
	if err == nil || ctx.Err() != nil {
		return path, err
	}
	why := "the phone did not take the file"
	if se, ok := errors.AsType[huma.StatusError](filesapi.Err(err)); ok && se.GetStatus() == http.StatusInsufficientStorage {
		why = "the phone is out of space"
	}
	return "", fmt.Errorf("%w: %s", agenttools.ErrUnavailable, why)
}
