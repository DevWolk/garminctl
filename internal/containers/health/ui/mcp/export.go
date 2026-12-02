package mcp

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/DevWolk/garminctl/internal/containers/health"
	"github.com/DevWolk/garminctl/internal/ship/mcpx"
	"github.com/DevWolk/garminctl/internal/ship/paths"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

type (
	exportIn struct {
		File   string `json:"file" jsonschema:"activity file name from activities_list"`
		Format string `json:"format,omitempty" jsonschema:"gpx (default; needs GPS positions), tcx or csv"`
	}
	exportResult struct {
		Path   string `json:"path" jsonschema:"the file written on this computer"`
		Format string `json:"format"`
		Points int    `json:"points" jsonschema:"track points written"`
		Bytes  int    `json:"bytes"`
	}
)

// maxExportCopies bounds the _2, _3 … names tried for one activity.
const maxExportCopies = 99

// registerExport adds activity_export.
func (t *Tools) registerExport(srv *mcpx.Server) {
	mcpx.AddTool(srv, &mcp.Tool{
		Name:        "activity_export",
		Description: "Write every record of one activity to a file on this computer as GPX 1.1, TCX or CSV, and return its path. Files go to the garminctl/exports folder of the cache; an existing file is never replaced.",
		Annotations: mcpx.ReadOnly("Export activity", false),
	}, mcpx.WithWatch(t.Manager, t.BindContext, func(ctx context.Context, lease *watchsession.Lease, in exportIn) (exportResult, error) {
		exp, err := (health.ExportActivityAction{Profile: t.Profile}).Run(ctx, lease.Session(), in.File, in.Format)
		if err != nil {
			return exportResult{}, err
		}

		path, err := saveExport(filepath.Join(paths.Cache(), "exports"), exp)
		if err != nil {
			return exportResult{}, err
		}

		return exportResult{Path: path, Format: strings.TrimPrefix(filepath.Ext(exp.Name), "."), Points: exp.Points, Bytes: len(exp.Data)}, nil
	}))
}

// saveExport writes the export into dir under its own name, or name_2,
// name_3 … when that is taken. The directory is chosen here, never by the
// caller, and the name comes from a listed activity file.
func saveExport(dir string, exp *health.ExportedActivity) (string, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}

	root, err := os.OpenRoot(dir)
	if err != nil {
		return "", err
	}
	defer root.Close()

	ext := filepath.Ext(exp.Name)
	base := strings.TrimSuffix(exp.Name, ext)

	for i := 1; i <= maxExportCopies; i++ {
		name := exp.Name
		if i > 1 {
			name = fmt.Sprintf("%s_%d%s", base, i, ext)
		}

		f, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if errors.Is(err, fs.ErrExist) {
			continue
		}

		if err != nil {
			return "", err
		}

		_, err = f.Write(exp.Data)
		if err = errors.Join(err, f.Close()); err != nil {
			return "", errors.Join(err, root.Remove(name))
		}

		return filepath.Join(dir, name), nil
	}

	return "", fmt.Errorf("%s already has %d copies of %s; remove some", dir, maxExportCopies, exp.Name)
}
