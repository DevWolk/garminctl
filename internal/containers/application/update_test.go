package application

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/base64"
	"errors"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/DevWolk/garminctl/internal/ship/testdump"
)

const (
	installed = "v1.2.0"
	newer     = "v1.3.0"
	old       = "old program"
	older     = "still older program"
	archive   = testdump.ReleaseArchive
)

// program is an installed program in a folder of its own.
func program(t *testing.T) string {
	t.Helper()

	file := filepath.Join(t.TempDir(), "garminctl")
	if err := os.WriteFile(file, []byte(old), 0o755); err != nil {
		t.Fatal(err)
	}

	return file
}

// update runs an update of file, the program of installed. change may be nil.
func update(t *testing.T, release *testdump.Release, file string, change func(*Build)) (result *Update, announced []string, err error) {
	t.Helper()

	build := Build{Version: installed, Key: release.Key, OS: "linux", Arch: "amd64", File: func() (string, error) { return file, nil }}
	if change != nil {
		change(&build)
	}

	action := New(Releases{Client: &http.Client{Transport: release}, Newest: testdump.ReleaseNewest, Files: testdump.ReleaseFiles}, build).Update
	result, err = action.Run(t.Context(), func(version string) { announced = append(announced, version) })

	return result, announced, err
}

// folderOf returns the files beside a program with their content.
func folderOf(t *testing.T, file string) map[string]string {
	t.Helper()

	entries, err := os.ReadDir(filepath.Dir(file))
	if err != nil {
		t.Fatal(err)
	}

	files := map[string]string{}

	for _, entry := range entries {
		data, err := os.ReadFile(filepath.Join(filepath.Dir(file), entry.Name()))
		if err != nil {
			t.Fatal(err)
		}

		files[entry.Name()] = string(data)
	}

	return files
}

func TestUpdateReplacesTheProgramAndKeepsTheOldOne(t *testing.T) {
	t.Parallel()

	for name, beside := range map[string]func(file string) error{
		"first update":         func(string) error { return nil },
		"after another update": func(file string) error { return os.WriteFile(file+".previous", []byte(older), 0o600) },
		"after one that was killed": func(file string) error {
			return os.WriteFile(file+".previous.new", []byte(older), 0o600)
		},
		"after one that failed at the last step": func(file string) error { return os.Link(file, file+".previous") },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			file := program(t)
			if err := beside(file); err != nil {
				t.Fatal(err)
			}

			got, announced, err := update(t, testdump.NewRelease(t, "new program"), file, nil)
			if err != nil {
				t.Fatal(err)
			}

			if want := (Update{Version: installed, Newest: newer, File: file, Previous: file + ".previous"}); *got != want || !slices.Equal(announced, []string{newer}) {
				t.Errorf("update = %+v, announced %q", *got, announced)
			}

			if files := folderOf(t, file); len(files) != 2 || files["garminctl"] != "new program" || files["garminctl.previous"] != old {
				t.Errorf("files = %q", files)
			}
		})
	}
}

func TestUpdateChangesNothingWithoutANewerRelease(t *testing.T) {
	t.Parallel()

	for _, newest := range []string{installed, "v1.1.9", "v1.2.0-rc.1"} {
		release, file := testdump.NewRelease(t, "new program"), program(t)
		release.Offered[testdump.ReleaseNewest] = []byte(`{"tag_name":"` + newest + `"}`)

		got, announced, err := update(t, release, file, nil)
		if err != nil || *got != (Update{Version: installed, Newest: newest}) || announced != nil {
			t.Errorf("%s: update = %+v, %v, announced %q", newest, got, err, announced)
		}

		if files := folderOf(t, file); len(files) != 1 || files["garminctl"] != old || !slices.Equal(release.Asked, []string{testdump.ReleaseNewest}) {
			t.Errorf("%s: files = %q, asked for %q", newest, files, release.Asked)
		}
	}
}

// Every offer here is refused before anything is written.
func TestUpdateRefusesWhatTheReleaseKeyDoesNotProve(t *testing.T) {
	t.Parallel()

	stranger := testdump.NewRelease(t, "")

	for name, tt := range map[string]struct {
		change func(r *testdump.Release)
		want   string
	}{
		"changed archive": {
			change: func(r *testdump.Release) { r.Offered[archive][20] ^= 1 },
			want:   "the signature of v1.3.0 is wrong",
		},
		"signature of a stranger": {
			change: func(r *testdump.Release) { r.Offered[archive+".sig"] = stranger.Sign(r.Offered[archive]) },
			want:   "the signature of v1.3.0 is wrong",
		},
		"older release under the newest name": {
			change: func(r *testdump.Release) { r.Offer(r.Pack("garminctl_1.0.0_linux_amd64", "older program")) },
			want:   "v1.3.0: its archive has no garminctl_1.3.0_linux_amd64/garminctl",
		},
		"no archive at all": {
			change: func(r *testdump.Release) { r.Offer([]byte("text")) },
			want:   "v1.3.0: ",
		},
		"cut archive": {
			change: func(r *testdump.Release) { r.Offer(r.Offered[archive][:len(r.Offered[archive])/2]) },
			want:   "v1.3.0: ",
		},
		"missing archive": {
			change: func(r *testdump.Release) { delete(r.Offered, archive) },
			want:   ".tar.gz: 404 Not Found",
		},
		"missing signature": {
			change: func(r *testdump.Release) { delete(r.Offered, archive+".sig") },
			want:   ".tar.gz.sig: 404 Not Found",
		},
		"no release": {
			change: func(r *testdump.Release) { delete(r.Offered, testdump.ReleaseNewest) },
			want:   "/newest: 404 Not Found",
		},
		"answer that is no JSON": {
			change: func(r *testdump.Release) { r.Offered[testdump.ReleaseNewest] = []byte("<html>") },
			want:   "the newest release: ",
		},
		"version that is none": {
			change: func(r *testdump.Release) {
				r.Offered[testdump.ReleaseNewest] = []byte(`{"tag_name":"../v9"}`)
			},
			want: `the newest release has the version "../v9"`,
		},
		"endless answer": {
			change: func(r *testdump.Release) { r.Offered[archive] = make([]byte, maxDownload+1) },
			want:   "is larger than 64 MB",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			release, file := testdump.NewRelease(t, "new program"), program(t)
			tt.change(release)

			if _, _, err := update(t, release, file, nil); err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("error = %v", err)
			}

			if files := folderOf(t, file); len(files) != 1 || files["garminctl"] != old {
				t.Errorf("files = %q", files)
			}
		})
	}
}

func TestUpdateRefusesAProgramNoReleaseCanReplace(t *testing.T) {
	t.Parallel()

	other, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}

	otherKey, err := x509.MarshalPKIXPublicKey(&other.PublicKey)
	if err != nil {
		t.Fatal(err)
	}

	for name, tt := range map[string]struct {
		change func(*Build)
		want   string
	}{
		"Windows":                             {change: func(b *Build) { b.OS = "windows" }, want: "replaces the Linux program only"},
		"source build":                        {change: func(b *Build) { b.Version = "dev" }, want: "this program (dev) is not from the archive of a release"},
		"no key":                              {change: func(b *Build) { b.Key = "" }, want: "this program (v1.2.0) is not from the archive of a release"},
		"key in no base64":                    {change: func(b *Build) { b.Key = "?" }, want: "the key of the releases: "},
		"key in no DER":                       {change: func(b *Build) { b.Key = "AAAA" }, want: "the key of the releases: "},
		"key of a kind that signs no release": {change: func(b *Build) { b.Key = base64.StdEncoding.EncodeToString(otherKey) }, want: "the key of the releases is not an RSA key"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			release := testdump.NewRelease(t, "new program")
			if _, _, err := update(t, release, program(t), tt.change); err == nil || !strings.Contains(err.Error(), tt.want) || release.Asked != nil {
				t.Errorf("error = %v, asked for %q", err, release.Asked)
			}
		})
	}
}

// Without the new file, without a place for the old one or without knowing where
// the program is, everything stays as it was.
func TestUpdateLeavesTheProgramWhenItCannotReplaceIt(t *testing.T) {
	t.Parallel()

	for name, find := range map[string]func(file string) (string, error){
		"unknown file":         func(string) (string, error) { return "", errors.New("synthetic: no such program") },
		"missing folder":       func(file string) (string, error) { return filepath.Join(file+"-gone", "garminctl"), nil },
		"program that is gone": func(file string) (string, error) { return file + "-gone", nil },
		"old program that cannot go": func(file string) (string, error) {
			return file, os.MkdirAll(filepath.Join(file+".previous", "folder"), 0o700)
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			file := program(t)

			got, _, err := update(t, testdump.NewRelease(t, "new program"), file, func(build *Build) {
				build.File = func() (string, error) { return find(file) }
			})
			if err == nil || got != nil {
				t.Errorf("update = %+v, %v", got, err)
			}

			data, err := os.ReadFile(file)
			if err != nil || string(data) != old {
				t.Errorf("program = %q, %v", data, err)
			}

			if left, err := filepath.Glob(file + "*.new*"); err != nil || left != nil {
				t.Errorf("left over: %q, %v", left, err)
			}
		})
	}
}

// The version kept from the last update stays until there is another one to keep.
func TestAFailedUpdateLeavesTheVersionKeptBefore(t *testing.T) {
	t.Parallel()

	file := program(t)
	if err := os.WriteFile(file+"-gone.previous", []byte(older), 0o600); err != nil {
		t.Fatal(err)
	}

	_, _, err := update(t, testdump.NewRelease(t, "new program"), file, func(build *Build) {
		build.File = func() (string, error) { return file + "-gone", nil }
	})
	if !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("error = %v", err)
	}

	if files := folderOf(t, file); !maps.Equal(files, map[string]string{"garminctl": old, "garminctl-gone.previous": older}) {
		t.Fatalf("files = %q", files)
	}
}

func TestUpdateEndsWithItsCaller(t *testing.T) {
	t.Parallel()

	for name, during := range map[string]string{
		"looking for the newest release": testdump.ReleaseNewest,
		"download of the archive":        archive,
		"download of the signature":      archive + ".sig",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			release, file := testdump.NewRelease(t, "new program"), program(t)
			ctx, cancel := context.WithCancel(t.Context())
			client := &http.Client{Transport: leaving{Release: release, url: during, leave: cancel}}
			build := Build{Version: installed, Key: release.Key, OS: "linux", Arch: "amd64", File: func() (string, error) { return file, nil }}

			_, err := New(Releases{Client: client, Newest: testdump.ReleaseNewest, Files: testdump.ReleaseFiles}, build).Update.Run(ctx, func(string) {})
			if !errors.Is(err, context.Canceled) || release.Asked[len(release.Asked)-1] != during {
				t.Errorf("error = %v, asked for %q", err, release.Asked)
			}

			if files := folderOf(t, file); len(files) != 1 || files["garminctl"] != old {
				t.Errorf("files = %q", files)
			}
		})
	}
}

// leaving is a release whose caller leaves during the request for one URL.
type leaving struct {
	*testdump.Release

	url   string
	leave context.CancelFunc
}

func (l leaving) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := l.Release.RoundTrip(req)

	if req.URL.String() == l.url {
		l.leave()

		if req.Context().Err() != nil { // as a real transport does
			return nil, req.Context().Err()
		}
	}

	return resp, err
}
