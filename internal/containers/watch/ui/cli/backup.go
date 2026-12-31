package cli

import (
	"context"
	"strings"

	"github.com/DevWolk/garminctl/internal/containers/watch"
	"github.com/DevWolk/garminctl/internal/ship/clix"
)

func (c *Commands) backup(ctx context.Context, line *clix.Line) error {
	skip := line.String("skip", "Music,Podcasts,Audiobooks", "comma-separated top-level `FOLDERS` to leave out")

	words, err := line.Read(1, 1)
	if err != nil {
		return err
	}

	observer := watch.BackupObserver{
		Copied: func(path string, bytes int) {
			if !c.JSON {
				c.Out.Printf("  %s (%d bytes)\n", path, bytes)
			}
		},
		Skipped: func(path string, err error) { c.ErrOut.Printf("skip %s: %v\n", path, err) },
	}

	request := watch.BackupRequest{Destination: words[0], Skip: strings.Split(*skip, ",")}

	result, err := c.Actions.Backup.Run(ctx, request, observer)
	if err != nil {
		return err
	}

	c.Out.Printf("backed up %d files, %.1f MB, to %s\n", result.Files, float64(result.Bytes)/1e6, words[0])

	return nil
}
