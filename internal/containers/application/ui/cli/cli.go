// Package cli offers the manual recovery of the application on the command line.
package cli

import (
	"context"
	"encoding/hex"
	"strings"

	"github.com/DevWolk/garminctl/internal/containers/application"
	"github.com/DevWolk/garminctl/internal/ship/clix"
)

// Commands has a method for every command of the table. None needs a watch.
type Commands struct {
	clix.Output

	Actions application.Actions
}

// Table lists the commands.
func Table() []clix.Command[*Commands] {
	return []clix.Command[*Commands]{
		{Name: "application status", Help: "show the result of the last update installed from the app", Run: (*Commands).status},
		{Name: "application recovery list", Help: "list retained application packages (metadata only)", Run: (*Commands).list},
		{Name: "application recovery export", Args: "ID", Help: "verify and export a package for manual recovery", Run: (*Commands).export},
		{Name: "application recovery remove-package", Args: "ID", Help: "delete one saved application package", Run: (*Commands).removePackage},
		{Name: "application recovery snapshots", Help: "list local application backup metadata", Run: (*Commands).snapshots},
		{Name: "application recovery inspect", Args: "ID", Help: "verify a backup's files without restoring data", Run: (*Commands).inspect},
		{Name: "application recovery remove-snapshot", Args: "ID", Help: "delete one application data backup", Run: (*Commands).removeSnapshot},
	}
}

// readID reads the one id of a saved package or backup.
func readID(line *clix.Line) (string, error) {
	words, err := line.Read(1, 1)
	if err != nil {
		return "", err
	}

	id := words[0]
	if decoded, err := hex.DecodeString(id); err != nil || len(decoded) != 32 || strings.ToLower(id) != id {
		return "", clix.UsageErrorf("%q is not an id from application recovery list or snapshots", id)
	}

	return id, nil
}

func (c *Commands) export(ctx context.Context, line *clix.Line) error {
	id, err := readID(line)
	if err != nil {
		return err
	}

	result, err := c.Actions.ExportPackage.Run(ctx, id)
	if err != nil {
		return err
	}

	if c.JSON {
		return clix.PrintJSON(c.Out, exportResult{Verified: true, Package: recoveryInfo(result.Record), Directory: result.Directory, Path: result.Path, SignaturePath: result.SignaturePath, ManualInstallationRequired: true, DataCompatibility: "not_checked"})
	}

	c.Out.Printf("Verified recovery package for %s (%s/%s, %s).\nPackage: %q\nSignature: %q\n", result.Record.Tag, result.Record.OS, result.Record.Arch, result.Record.Installation, result.Path, result.SignaturePath)
	c.Out.Println("No installation was started and no data was restored. Data compatibility is not checked. Use the OS installer or package manager for manual recovery after stopping the application and its server.")

	return nil
}

func (c *Commands) removePackage(ctx context.Context, line *clix.Line) error {
	return c.remove(ctx, line, "saved package", c.Actions.RemovePackage.Run)
}

func (c *Commands) removeSnapshot(ctx context.Context, line *clix.Line) error {
	return c.remove(ctx, line, "data snapshot", c.Actions.RemoveBackup.Run)
}

func (c *Commands) remove(ctx context.Context, line *clix.Line, kind string, run func(context.Context, string) error) error {
	id, err := readID(line)
	if err != nil {
		return err
	}

	if err := run(ctx, id); err != nil {
		return err
	}

	removed := struct {
		Removed string `json:"removed"`
	}{id}

	return c.Print(removed, func() { c.Out.Printf("Removed %s %s.\n", kind, id) })
}

type packageInfo struct {
	CacheID      string `json:"cacheId"`
	Tag          string `json:"tag"`
	OS           string `json:"os"`
	Arch         string `json:"arch"`
	Installation string `json:"installation"`
	Bytes        int64  `json:"bytes"`
	Digest       string `json:"digest"`
	Prerelease   bool   `json:"prerelease"`
}

type exportResult struct {
	Verified                   bool        `json:"verified"`
	Package                    packageInfo `json:"package"`
	Directory                  string      `json:"directory"`
	Path                       string      `json:"path"`
	SignaturePath              string      `json:"signaturePath"`
	ManualInstallationRequired bool        `json:"manualInstallationRequired"`
	DataCompatibility          string      `json:"dataCompatibility"`
}

func recoveryInfo(row application.PackageRecord) packageInfo {
	return packageInfo{CacheID: row.ID, Tag: row.Tag, OS: row.OS, Arch: row.Arch, Installation: row.Installation, Bytes: row.Bytes, Digest: row.Digest, Prerelease: row.Prerelease}
}

func (c *Commands) list(ctx context.Context, line *clix.Line) error {
	if _, err := line.Read(0, 0); err != nil {
		return err
	}

	rows, unusable, err := c.Actions.ListPackages.Run(ctx)
	if err != nil {
		return err
	}

	values := make([]packageInfo, 0, len(rows))
	for _, row := range rows {
		values = append(values, recoveryInfo(row))
	}

	if c.JSON {
		return clix.PrintJSON(c.Out, struct {
			Verified bool           `json:"verified"`
			Packages []packageInfo  `json:"packages"`
			Unusable []unusableInfo `json:"unusable"`
		}{Packages: values, Unusable: unusableList(unusable)})
	}

	c.Out.Println("Retained metadata only; export a selected ID to verify its package and signature.")

	for _, row := range values {
		c.Out.Printf("%s  %s  %s/%s  %s\n", row.CacheID, row.Tag, row.OS, row.Arch, row.Installation)
	}

	c.warnUnusable("saved package", "remove-package", unusable)

	return nil
}

type unusableInfo struct {
	ID     string `json:"id"`
	Reason string `json:"reason"`
}

func unusableList(entries []application.UnusableEntry) []unusableInfo {
	result := make([]unusableInfo, 0, len(entries))
	for _, entry := range entries {
		result = append(result, unusableInfo{ID: entry.ID, Reason: entry.Reason})
	}

	return result
}

// warnUnusable keeps the listing readable by scripts: skipped entries go to
// the diagnostic stream together with the command that deletes them.
func (c *Commands) warnUnusable(kind, remove string, entries []application.UnusableEntry) {
	for _, entry := range entries {
		c.ErrOut.Printf("warning: %s %s was skipped: %s\n  remove it with: garminctl application recovery %s %s\n", kind, entry.ID, entry.Reason, remove, entry.ID)
	}
}
