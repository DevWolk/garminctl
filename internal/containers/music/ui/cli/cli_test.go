package cli

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
	"testing/synctest"

	"github.com/DevWolk/garminctl/internal/containers/music"
	"github.com/DevWolk/garminctl/internal/ship/clix"
	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/testdump"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// trackWatch calls written after every file it takes.
type trackWatch struct {
	device.Device

	written func()
}

func (d trackWatch) Write(ctx context.Context, path string, data []byte) error {
	defer d.written()

	return d.Device.Write(ctx, path, data)
}

type musicFixture struct {
	commands      *Commands
	opens, writes int
	afterWrite    func()
}

func newMusicFixture(t *testing.T) *musicFixture {
	t.Helper()

	root := testdump.MusicRoot(t)
	f := &musicFixture{afterWrite: func() {}}
	manager := watchsession.NewManager(func(context.Context) (device.Device, error) {
		f.opens++

		dev, err := device.NewDirFS(root)

		return trackWatch{Device: dev, written: func() {
			f.writes++

			f.afterWrite()
		}}, err
	})

	t.Cleanup(func() {
		if err := manager.Close(context.WithoutCancel(t.Context())); err != nil {
			t.Error(err)
		}
	})

	f.commands = &Commands{Out: clix.NewPrinter(io.Discard), Manager: manager, Actions: music.New()}

	return f
}

func (f *musicFixture) run(t *testing.T, args ...string) error {
	t.Helper()

	return clix.Dispatch(t.Context(), "garminctl", Table(), f.commands, append([]string{"music"}, args...), clix.NewPrinter(io.Discard))
}

// tracks writes two files to add.
func tracks(t *testing.T) []string {
	t.Helper()

	folder := t.TempDir()
	files := []string{filepath.Join(folder, "one.mp3"), filepath.Join(folder, "two.mp3")}

	for _, file := range files {
		if err := os.WriteFile(file, []byte("synthetic audio"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	return files
}

// writerFunc is called for every line of progress.
type writerFunc func(line string)

func (f writerFunc) Write(data []byte) (int, error) {
	f(string(data))

	return len(data), nil
}

func TestTracksLeaveTheWatchFreeInBetween(t *testing.T) {
	t.Parallel()

	for name, args := range map[string][]string{
		"add": append([]string{"add"}, tracks(t)...),
		"rm":  {"rm", testdump.MusicTrack, "Podcasts/episode.aac"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			f := newMusicFixture(t)
			gate := f.commands.Manager.Gate()
			lines := 0

			f.commands.Out = clix.NewPrinter(writerFunc(func(line string) {
				lines++

				if state := gate.Snapshot(); state.Operations != 0 || state.Jobs != 1 {
					t.Errorf("after %q = %+v", line, state)
				}
			}))

			if err := f.run(t, args...); err != nil || lines != 2 || f.opens != 1 {
				t.Fatalf("error=%v lines=%d openings=%d", err, lines, f.opens)
			}

			if state := gate.Snapshot(); state.Operations != 0 || state.Jobs != 0 {
				t.Fatalf("after the job = %+v", state)
			}
		})
	}
}

// A slow disk must not keep others from the watch.
func TestAddReadsAFileBeforeItBorrowsTheWatch(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		f := newMusicFixture(t)
		files := tracks(t)
		other := make(chan error, 1)

		f.commands.Out = clix.NewPrinter(writerFunc(func(line string) {
			if line != "added Music/one.mp3\n" {
				return
			}

			holds := make(chan struct{})

			go func() {
				_, err := f.commands.Manager.Use(t.Context(), func(context.Context, *watchsession.Session) (any, error) {
					close(holds)
					synctest.Wait() // until the command waits for the watch with the second file

					return nil, os.Remove(files[1])
				})
				other <- err
			}()

			<-holds
		}))

		if err := errors.Join(f.run(t, "add", files[0], files[1]), <-other); err != nil || f.writes != 2 {
			t.Fatalf("error=%v writes=%d", err, f.writes)
		}
	})
}

func TestTracksDoNotGoOnWithAnotherConnection(t *testing.T) {
	t.Parallel()

	f := newMusicFixture(t)
	f.afterWrite = f.commands.Manager.Drop

	err := f.run(t, append([]string{"add"}, tracks(t)...)...)
	if !errors.Is(err, watchsession.ErrSessionChanged) || f.writes != 1 || f.opens != 1 {
		t.Fatalf("error=%v writes=%d openings=%d", err, f.writes, f.opens)
	}
}

func TestAddStopsAtAMissingFile(t *testing.T) {
	t.Parallel()

	f := newMusicFixture(t)
	present := tracks(t)

	err := f.run(t, "add", present[0], filepath.Join(t.TempDir(), "missing.mp3"), present[1])
	if !errors.Is(err, os.ErrNotExist) || f.writes != 1 {
		t.Fatalf("error=%v writes=%d", err, f.writes)
	}
}
