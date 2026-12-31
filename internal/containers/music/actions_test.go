package music

import (
	"bytes"
	"context"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/refusal"
	"github.com/DevWolk/garminctl/internal/ship/testdump"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// failingReads fails to read the files whose path ends in part.
type failingReads struct {
	device.Device

	part  string
	err   error
	reads int
}

func (d *failingReads) Read(ctx context.Context, p string) ([]byte, error) {
	if !strings.HasSuffix(p, d.part) {
		return d.Device.Read(ctx, p)
	}

	d.reads++

	return nil, d.err
}

func TestListReportsALostWatch(t *testing.T) {
	t.Parallel()

	dev, err := device.NewDirFS(testdump.MusicRoot(t))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = dev.Close() })

	for _, file := range []string{"Fixture.m3u", "GarminDevice.xml"} {
		lib, err := (ListAction{}).Run(t.Context(), watchsession.New(&failingReads{Device: dev, part: file, err: device.ErrDisconnected}))
		if !errors.Is(err, device.ErrDisconnected) {
			t.Errorf("%s: library=%+v error=%v", file, lib, err)
		}
	}
}

func TestListKeepsTracksWhenOptionalReadsFail(t *testing.T) {
	t.Parallel()

	dev, err := device.NewDirFS(testdump.MusicRoot(t))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = dev.Close() })

	failed := &failingReads{Device: dev, err: errors.New("optional file unavailable")}

	lib, err := (ListAction{}).Run(t.Context(), watchsession.New(failed))
	if err != nil || len(lib.Tracks) != 3 || lib.Playlists == nil || len(lib.Playlists) != 0 || lib.Providers == nil || len(lib.Providers) != 0 || failed.reads != 2 {
		t.Fatalf("library=%+v error=%v optional reads=%d", lib, err, failed.reads)
	}
}

func TestTrackAndPlaylistBytesRemainUnchanged(t *testing.T) {
	t.Parallel()

	dev, err := device.NewDirFS(testdump.MusicRoot(t))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = dev.Close() })

	sess := watchsession.New(dev)
	payload := testdump.MusicPayload()

	track, err := (AddTrackAction{}).Run(t.Context(), sess, "", "input.MP3", payload)
	if err != nil || track.Path != "Music/Artist Name/Album/Fixture Song.mp3" || track.Artist != "Artist/Name" {
		t.Fatalf("track=%+v error=%v", track, err)
	}

	written, err := dev.Read(t.Context(), track.Path)
	if err != nil || !bytes.Equal(written, payload) {
		t.Fatalf("audio bytes changed: %v", err)
	}

	tracks := []string{track.Path, "Podcasts/episode.aac"}

	pl, err := (WritePlaylistAction{}).Run(t.Context(), sess, "  Mix:/  ", tracks)
	if err != nil {
		t.Fatal(err)
	}

	before, err := dev.Read(t.Context(), pl.Path)
	if err != nil || string(before) != "#EXTM3U\nArtist Name/Album/Fixture Song.mp3\nPodcasts/episode.aac\n" {
		t.Fatalf("playlist=%q error=%v", before, err)
	}

	_, err = (WritePlaylistAction{}).Run(t.Context(), sess, "Mix", []string{track.Path, "GARMIN/other.fit"})
	if err == nil {
		t.Fatal("invalid second track was accepted")
	}

	after, err := dev.Read(t.Context(), pl.Path)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatalf("failed edit changed playlist: %v", err)
	}
}

func TestInvalidAudioIsNotWritten(t *testing.T) {
	t.Parallel()

	root := t.TempDir()

	dev, err := device.NewDirFS(root)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = dev.Close() })

	sess := watchsession.New(dev)
	_, err = (AddTrackAction{}).Run(t.Context(), sess, "Music", "input.txt", []byte("not audio"))

	written, readErr := os.ReadDir(root)
	if err == nil || !strings.Contains(err.Error(), "not an audio format") || readErr != nil || len(written) != 0 {
		t.Fatalf("error=%v written=%v %v", err, written, readErr)
	}
}

func TestAddTrackRefusesToReplaceAnExistingFile(t *testing.T) {
	t.Parallel()

	dev, err := device.NewDirFS(testdump.MusicRoot(t))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = dev.Close() })

	sess := watchsession.New(dev)

	// Untagged audio is named after its file, so both adds share a target.
	track, err := (AddTrackAction{}).Run(t.Context(), sess, "Music", "plain.mp3", []byte("first"))
	if err != nil || track.Path != "Music/plain.mp3" {
		t.Fatalf("track=%+v error=%v", track, err)
	}

	if _, err := (AddTrackAction{}).Run(t.Context(), sess, "Music", "plain.mp3", []byte("second")); refusal.KindOf(err) != refusal.Conflict || !strings.Contains(err.Error(), "already on the watch") {
		t.Fatalf("second add with the same name = %v, want a refusal", err)
	}

	written, err := dev.Read(t.Context(), track.Path)
	if err != nil || string(written) != "first" {
		t.Fatalf("existing track = %q (%v), want it unchanged", written, err)
	}
}

func TestRemoveTrackTakesAnyNameInsideTheMediaFolders(t *testing.T) {
	t.Parallel()

	dev, err := device.NewDirFS(testdump.MusicRoot(t))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = dev.Close() })

	sess := watchsession.New(dev)

	track, err := (AddTrackAction{}).Run(t.Context(), sess, "Music", "And... Go.mp3", []byte("audio"))
	if err != nil {
		t.Fatal(err)
	}

	if err := (RemoveTrackAction{}).Run(t.Context(), sess, track.Path); err != nil {
		t.Fatalf("remove %s: %v", track.Path, err)
	}

	if err := sess.WriteFile(t.Context(), "GARMIN/keep.txt", []byte("not music")); err != nil {
		t.Fatal(err)
	}

	for _, p := range []string{"GARMIN/keep.txt", "Music/../GARMIN/keep.txt"} {
		if err := (RemoveTrackAction{}).Run(t.Context(), sess, p); err == nil {
			t.Errorf("%s was deleted", p)
		}

		if pl, err := (WritePlaylistAction{}).Run(t.Context(), sess, "Outside", []string{p}); err == nil {
			t.Errorf("a playlist with %s was written: %+v", p, pl)
		}
	}
}
