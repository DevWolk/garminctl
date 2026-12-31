// Package cli offers the music on the watch on the command line.
package cli

import (
	"context"
	"os"
	"path/filepath"

	"github.com/DevWolk/garminctl/internal/containers/music"
	"github.com/DevWolk/garminctl/internal/ship/clix"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// Commands has a method for every command of the table.
type Commands struct {
	clix.Output

	Manager *watchsession.Manager
	Actions music.Actions
}

// Table lists the commands.
func Table() []clix.Command[*Commands] {
	return []clix.Command[*Commands]{
		{Name: "music ls", Help: "list tracks, playlists and streaming-app cache sizes", Run: (*Commands).list},
		{Name: "music add", Args: "[-folder FOLDER] FILE...", Help: "copy tracks to the watch", Run: (*Commands).add},
		{Name: "music rm", Args: "PATH...", Help: "delete tracks", Run: (*Commands).remove},
		{Name: "music playlist", Args: "NAME TRACK...", Help: "write a playlist", Run: (*Commands).playlist},
	}
}

func (c *Commands) list(ctx context.Context, line *clix.Line) error {
	if _, err := line.Read(0, 0); err != nil {
		return err
	}

	lib, err := c.Manager.Use(ctx, c.Actions.List.Run)
	if err != nil {
		return err
	}

	return c.Print(lib, func() {
		for _, t := range lib.Tracks {
			c.Out.Printf("%-60s %6.1f MB\n", t.Path, float64(t.Size)/1e6)
		}

		c.Out.Printf("%d tracks, %.1f MB\n", len(lib.Tracks), float64(lib.Bytes)/1e6)

		for _, p := range lib.Playlists {
			c.Out.Printf("playlist %s: %d tracks\n", p.Name, len(p.Tracks))
		}

		for _, p := range lib.Providers {
			c.Out.Printf("%s v%d: %.1f MB download cache\n", p.Name, p.Version, float64(p.CacheBytes)/1e6)
		}
	})
}

// add borrows the watch for one track at a time and reads each file before that.
func (c *Commands) add(ctx context.Context, line *clix.Line) error {
	folder := line.String("folder", "Music", "`FOLDER` on the watch: Music, Podcasts or Audiobooks")

	files, err := line.Read(1, clix.Any)
	if err != nil {
		return err
	}

	return c.eachTrack(ctx, files, func(ctx context.Context, epoch watchsession.ConnectionEpoch, file string) error {
		data, err := os.ReadFile(file) //nolint:gosec // the files are named by the user on the command line
		if err != nil {
			return err
		}

		track, err := c.Manager.UseAt(ctx, epoch, func(ctx context.Context, sess *watchsession.Session) (*music.Track, error) {
			return c.Actions.AddTrack.Run(ctx, sess, *folder, filepath.Base(file), data)
		})
		if err != nil {
			return err
		}

		c.Out.Println("added", track.Path)

		return nil
	})
}

func (c *Commands) remove(ctx context.Context, line *clix.Line) error {
	paths, err := line.Read(1, clix.Any)
	if err != nil {
		return err
	}

	return c.eachTrack(ctx, paths, func(ctx context.Context, epoch watchsession.ConnectionEpoch, path string) error {
		_, err := c.Manager.UseAt(ctx, epoch, func(ctx context.Context, sess *watchsession.Session) (any, error) {
			return nil, c.Actions.RemoveTrack.Run(ctx, sess, path)
		})
		if err != nil {
			return err
		}

		c.Out.Println("removed", path)

		return nil
	})
}

// eachTrack is one job on one connection: it stops at the first error, and many
// tracks may take longer than one lease lasts.
func (c *Commands) eachTrack(ctx context.Context, tracks []string, do func(context.Context, watchsession.ConnectionEpoch, string) error) error {
	_, err := c.Manager.Job(ctx, func(ctx context.Context, epoch watchsession.ConnectionEpoch) (any, error) {
		for _, track := range tracks {
			if err := do(ctx, epoch, track); err != nil {
				return nil, err
			}
		}

		return nil, nil
	})

	return err
}

func (c *Commands) playlist(ctx context.Context, line *clix.Line) error {
	words, err := line.Read(2, clix.Any)
	if err != nil {
		return err
	}

	pl, err := c.Manager.Use(ctx, func(ctx context.Context, sess *watchsession.Session) (*music.Playlist, error) {
		return c.Actions.WritePlaylist.Run(ctx, sess, words[0], words[1:])
	})
	if err != nil {
		return err
	}

	c.Out.Println("written", pl.Path)

	return nil
}
