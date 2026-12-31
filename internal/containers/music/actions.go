package music

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"path"
	"slices"
	"sort"
	"strings"

	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/refusal"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// Actions are the operations of the music feature, ready to call.
type Actions struct {
	List          ListAction
	AddTrack      AddTrackAction
	RemoveTrack   RemoveTrackAction
	WritePlaylist WritePlaylistAction
}

// New builds the actions; they need nothing but the watch session.
func New() Actions {
	return Actions{
		List:          ListAction{},
		AddTrack:      AddTrackAction{},
		RemoveTrack:   RemoveTrackAction{},
		WritePlaylist: WritePlaylistAction{},
	}
}

// ListAction lists local files, playlists and XML-reported provider caches.
type ListAction struct{}

// Run leaves out a playlist or the providers when they cannot be read; a lost
// watch is an error.
func (ListAction) Run(ctx context.Context, sess *watchsession.Session) (*Library, error) {
	lib := &Library{Tracks: []Track{}, Playlists: []Playlist{}, Providers: []AudioProvider{}}

	playlistFiles, err := collectTracks(ctx, sess, lib)
	if err != nil {
		return nil, err
	}

	sort.Slice(lib.Tracks, func(i, j int) bool { return lib.Tracks[i].Path < lib.Tracks[j].Path })

	for _, pf := range playlistFiles {
		pl, err := readPlaylist(ctx, sess, pf)
		if lost := device.Lost(ctx, err); lost != nil {
			return nil, lost
		}

		if err == nil {
			lib.Playlists = append(lib.Playlists, pl)
		}
	}

	d, err := sess.DeviceXML(ctx)
	if lost := device.Lost(ctx, err); lost != nil {
		return nil, lost
	}

	if err == nil {
		lib.Providers = append(lib.Providers, audioProviders(d)...)
	}

	return lib, nil
}

// AddTrackAction writes audio to its tag-derived media location. It refuses
// a location that already holds a file.
type AddTrackAction struct{}

// Run validates the extension, resolves tags/folders and writes unchanged bytes.
func (AddTrackAction) Run(ctx context.Context, sess *watchsession.Session, folder, filename string, data []byte) (*Track, error) {
	ext := strings.ToLower(path.Ext(filename))
	if !audioExt[ext] {
		return nil, refusal.Invalidf("%s is not an audio format the watch plays (mp3, m4a, aac, wav, flac)", filename)
	}

	folder = titleCase(cmp.Or(folder, MusicFolders[0]))
	if !slices.Contains(MusicFolders, folder) {
		return nil, refusal.Invalidf("folder is one of %s", strings.Join(MusicFolders, ", "))
	}

	tags := ReadTags(data)
	base := strings.TrimSuffix(path.Base(filename), path.Ext(filename))
	title := safeName(tags.Title, safeName(base, "track"))

	var target string

	if tags.Artist != "" {
		album := safeName(tags.Album, "Unknown Album")
		target = fmt.Sprintf("%s/%s/%s/%s%s", folder, safeName(tags.Artist, "Unknown Artist"), album, title, ext)
	} else {
		target = fmt.Sprintf("%s/%s%s", folder, title, ext)
	}

	switch _, err := sess.Stat(ctx, target); {
	case err == nil:
		return nil, refusal.Conflictf("%s is already on the watch; remove it first to replace it", target)
	case !errors.Is(err, device.ErrNotFound):
		return nil, fmt.Errorf("check %s: %w", target, err)
	}

	if err := sess.EnsureDir(ctx, path.Dir(target)); err != nil {
		return nil, err
	}

	if err := sess.WriteFile(ctx, target, data); err != nil {
		return nil, err
	}

	return &Track{Path: target, Folder: folder, Artist: tags.Artist, Album: tags.Album, Title: title, Size: int64(len(data))}, nil
}

// RemoveTrackAction removes an audio file or playlist within a media root.
type RemoveTrackAction struct{}

// Run retains the existing media-path check before deletion.
func (RemoveTrackAction) Run(ctx context.Context, sess *watchsession.Session, p string) error {
	if err := musicPath(p); err != nil {
		return err
	}

	return sess.DeleteFile(ctx, p)
}

// Preview checks the path as Run does and returns the file, deleting nothing.
func (RemoveTrackAction) Preview(ctx context.Context, sess *watchsession.Session, p string) (device.Entry, error) {
	if err := musicPath(p); err != nil {
		return device.Entry{}, err
	}

	return sess.DeletableFile(ctx, p)
}

// WritePlaylistAction writes an M3U file from existing watch paths.
type WritePlaylistAction struct{}

// Run preserves sanitization, relative Music paths and caller track order.
func (WritePlaylistAction) Run(ctx context.Context, sess *watchsession.Session, name string, tracks []string) (*Playlist, error) {
	name = safeName(name, "")
	if name == "" {
		return nil, refusal.Invalidf("playlist needs a name")
	}

	if len(tracks) == 0 {
		return nil, refusal.Invalidf("playlist needs tracks")
	}

	var b strings.Builder
	b.WriteString("#EXTM3U\n")

	for _, t := range tracks {
		if err := musicPath(t); err != nil {
			return nil, err
		}

		b.WriteString(strings.TrimPrefix(t, "Music/") + "\n")
	}

	p := "Music/" + name + ".m3u"

	if err := sess.EnsureDir(ctx, "Music"); err != nil {
		return nil, err
	}

	if err := sess.WriteFile(ctx, p, []byte(b.String())); err != nil {
		return nil, err
	}

	return &Playlist{Name: name, Path: p, Tracks: tracks}, nil
}
